package skriveri_test

import (
	"context"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri"
	"github.com/caskstack/skriveri/content"
)

func TestMoveAssetRewritesTypedReferences(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := termDataSite(t, driver...)
		writeFile(t, s.dir, "blueprints/banner.yaml", "fields:\n  - {handle: hero, type: assets}\n")
		writeFile(t, s.dir, "globals/banner.yaml", "title: Banner\n")
		ctx := s.ctx()
		upload(s, "", pngFile("x.png")).AssertCreated()
		if _, err := s.cms.SetAssetMetadata(ctx, "x.png", "Sunrise", "At dawn"); err != nil {
			t.Fatal(err)
		}
		if _, err := s.cms.SaveGlobal(ctx, "banner", obj{"hero": []any{"x.png"}}); err != nil {
			t.Fatal(err)
		}
		s.saveTerm(t, "cms", obj{"more": []any{obj{"photo": []any{"y.png", "x.png"}}}})
		data := func(p string) obj {
			return obj{
				"title":  "x.png",
				"images": []any{p},
				"meta":   obj{"images": []any{"y.png", p}},
				"blocks": []any{
					obj{"type": "text", "body": "x.png"},
					obj{"type": "gallery", "enabled": false, "photos": []any{"z.png", p}},
				},
			}
		}
		e := s.save(t, &content.Entry{Collection: "blog", Slug: "a", Data: data("x.png")})
		const target = "photos/dawn.png"
		a, err := s.cms.MoveAsset(ctx, "x.png", target)
		if err != nil || a.Path != target || a.Alt != "Sunrise" || a.Caption != "At dawn" {
			t.Fatalf("move = %+v, %v", a, err)
		}
		s.Disk("public").AssertMissing("assets/x.png")
		wantData(t, "entry", s.entryData(t, e.ID), data(target))
		wantData(t, "term", s.termData(t, "cms"), obj{"more": []any{obj{"photo": []any{"y.png", target}}}})
		g, err := s.cms.Global(ctx, "banner")
		if err != nil {
			t.Fatal(err)
		}
		wantData(t, "global", g.Data, obj{"hero": []any{target}})
		if refs, err := s.cms.AssetReferences(ctx, "x.png"); err != nil || len(refs) != 0 {
			t.Fatalf("old references = %+v, %v", refs, err)
		}
	})
}

func TestMoveAssetPreflight(t *testing.T) {
	t.Parallel()
	s := rolesSite(t)
	for _, p := range []string{"a.txt", "b.txt"} {
		if _, err := s.cms.StoreAsset(s.ctx(), "", p, strings.NewReader(p)); err != nil {
			t.Fatal(err)
		}
	}
	s.save(t, &content.Entry{Collection: "blog", Slug: "a", Status: content.StatusPublished, Data: obj{"title": "Hello", "images": []any{"a.txt", "missing.txt"}}})
	for _, to := range []string{"a.txt", "b.txt", "missing.txt", "a.png", "a.html", "../escape.txt", ".hidden/a.txt"} {
		if _, err := s.cms.MoveAsset(s.ctx(), "a.txt", to); err == nil {
			t.Errorf("accepted %q", to)
		}
	}
	_, err := s.cms.MoveAsset(s.as("editor"), "a.txt", "c.txt")
	wantForbidden(t, "move without delete", err, "delete assets")
	_, err = s.cms.MoveAsset(s.as("editor", "cleaner"), "a.txt", "c.txt")
	wantForbidden(t, "move published reference", err, "publish blog entries")
	s.Disk("public").AssertMissing("assets/c.txt")
	s.Disk("public").AssertContents("assets/b.txt", "b.txt")
	s.Disk("public").AssertContents("assets/a.txt", "a.txt")
	_, err = s.cms.MoveAsset(s.as("admin"), "a.txt", "c.txt")
	wantAllowed(t, "rename", err)
	s.Disk("public").AssertContents("assets/c.txt", "a.txt")
}

// Insert another reference at the second edit check, after preflight and
// immediately before the first rewrite, without depending on goroutine timing.
type editDuringMove struct {
	checks int
	edit   func()
}

func (*editDuringMove) ExtensionName() string { return "edit-during-move" }

func (m *editDuringMove) Authorize(_ context.Context, a skriveri.Ability) error {
	if m.edit != nil && a.String() == "edit blog entries" {
		m.checks++
		if m.checks == 2 {
			m.edit()
		}
	}
	return nil
}

func TestMoveAssetRollsBackWhenAnotherEntryStartsUsingTheFile(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		hook := &editDuringMove{}
		s := assetSiteWith(t, []skriveri.Extension{hook}, driver...)
		ctx := s.ctx()
		upload(s, "", file("a.txt", "hello")).AssertCreated()
		if _, err := s.cms.SetAssetMetadata(ctx, "a.txt", "Original", "Notes"); err != nil {
			t.Fatal(err)
		}
		add := func(slug string) {
			s.save(t, &content.Entry{Collection: "blog", Slug: slug, Data: obj{"title": slug, "images": []any{"a.txt"}}})
		}
		add("first")
		hook.edit = func() { add("second") }
		if _, err := s.cms.MoveAsset(ctx, "a.txt", "b.txt"); err == nil || !strings.Contains(err.Error(), "changed during the move") {
			t.Fatalf("expected a reference conflict, got %v", err)
		}
		s.Disk("public").AssertContents("assets/a.txt", "hello")
		s.Disk("public").AssertMissing("assets/b.txt")
		a, err := s.cms.Asset(ctx, "a.txt")
		if err != nil || a.Alt != "Original" || a.Caption != "Notes" {
			t.Fatalf("restored asset = %+v, %v", a, err)
		}
		if refs, err := s.cms.AssetReferences(ctx, "a.txt"); err != nil || len(refs) != 2 {
			t.Fatalf("references after rollback = %+v, %v", refs, err)
		}
		if _, err := s.cms.MoveAsset(ctx, "a.txt", "b.txt"); err != nil {
			t.Fatalf("retry failed: %v", err)
		}
	})
}
