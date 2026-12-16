package skriveri_test

import (
	"context"
	"errors"
	"testing"

	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri"
	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// Write the same record between the rewrite's final read and its save.
// Earlier edits should be retained by the fresh read, later ones by CAS.
func TestReferenceRewriteConflicts(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		for _, op := range []string{"rename", "delete", "asset"} {
			t.Run(op, func(t *testing.T) {
				s := termDataSite(t, driver...)
				ctx := s.ctx()
				upload(s, "", file("a.txt", "original")).AssertCreated()
				e := s.save(t, &content.Entry{Collection: "blog", Slug: "article", Data: obj{
					"title": "Original", "images": []any{"a.txt"}, "blocks": []any{obj{"type": "text", "topics": []any{"go"}}},
				}})
				other := e.Clone()
				other.Data["title"] = "Edited"
				if err := skriveri.WrapStore(s.cms, func(st storage.Store) storage.Store {
					return storage.Compose(st, &racingEntries{EntryRepository: st.Entries(), other: other})
				}); err != nil {
					t.Fatal(err)
				}
				var err error
				switch op {
				case "rename":
					_, err = s.cms.RenameTerm(ctx, "tags", "go", "golang", false)
				case "delete":
					_, err = s.cms.DeleteTerm(ctx, "tags", "go", true)
				case "asset":
					_, err = s.cms.MoveAsset(ctx, "a.txt", "b.txt")
				}
				if !errors.Is(err, skriveri.ErrVersionConflict) {
					t.Fatalf("expected a conflict, got %v", err)
				}
				wantData(t, "concurrent edit", s.entryData(t, e.ID), other.Data)
				s.Disk("public").AssertContents("assets/a.txt", "original")
				s.Disk("public").AssertMissing("assets/b.txt")
			})
		}
	})
}

type racingGlobals struct{ storage.GlobalRepository }

func (r racingGlobals) SupportsVersionedWrites() bool { return true }
func (r racingGlobals) Save(ctx context.Context, g *content.GlobalValues) error {
	other := g.Clone()
	other.Data = obj{"summary": "Edited", "topics": []any{"go"}}
	if err := r.GlobalRepository.Save(storage.WithoutExpectedVersion(ctx), other); err != nil {
		return err
	}
	return r.GlobalRepository.Save(ctx, g)
}

type racingTerms struct{ storage.TermRepository }

func (r racingTerms) SupportsVersionedWrites() bool { return true }
func (r racingTerms) Save(ctx context.Context, v *content.Term) error {
	if v.Slug == "cms" {
		other := v.Clone()
		other.Data = obj{"summary": "Edited", "related": []any{"go"}}
		if err := r.TermRepository.Save(storage.WithoutExpectedVersion(ctx), other); err != nil {
			return err
		}
	}
	return r.TermRepository.Save(ctx, v)
}

func TestReferenceRewriteProtectsGlobalsAndTerms(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		for _, owner := range []string{"global", "term"} {
			t.Run(owner, func(t *testing.T) {
				s := termDataSite(t, driver...)
				ctx := s.ctx()
				writeFile(t, s.dir, "blueprints/banner.yaml", "fields:\n  - {handle: summary, type: text}\n  - {handle: topics, type: terms, config: {taxonomy: tags}}\n")
				writeFile(t, s.dir, "globals/banner.yaml", "title: Banner\n")
				s.saveTerm(t, "go", obj{"summary": "Go"})
				if owner == "global" {
					if _, err := s.cms.SaveGlobal(ctx, "banner", obj{"topics": []any{"go"}}); err != nil {
						t.Fatal(err)
					}
				} else {
					s.saveTerm(t, "cms", obj{"related": []any{"go"}})
				}
				if err := skriveri.WrapStore(s.cms, func(st storage.Store) storage.Store {
					return storage.Compose(st, st.Entries(), storage.WithGlobals(racingGlobals{st.Globals()}), storage.WithTerms(racingTerms{st.Terms()}))
				}); err != nil {
					t.Fatal(err)
				}
				if _, err := s.cms.RenameTerm(ctx, "tags", "go", "golang", false); !errors.Is(err, skriveri.ErrVersionConflict) {
					t.Fatalf("expected a conflict, got %v", err)
				}
				wantData(t, "source", s.termData(t, "go"), obj{"summary": "Go"})
				if owner == "global" {
					g, err := s.cms.Global(ctx, "banner")
					if err != nil {
						t.Fatal(err)
					}
					wantData(t, "global", g.Data, obj{"summary": "Edited", "topics": []any{"go"}})
				} else {
					wantData(t, "term", s.termData(t, "cms"), obj{"summary": "Edited", "related": []any{"go"}})
				}
			})
		}
	})
}

func TestTermRewriteSelfReference(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := termDataSite(t, driver...)
		s.saveTerm(t, "go", obj{"related": []any{"go"}})
		ctx := s.ctx()
		if _, err := s.cms.RenameTerm(ctx, "tags", "go", "golang", false); err != nil {
			t.Fatal(err)
		}
		wantData(t, "copied self-reference", s.termData(t, "golang"), obj{"related": []any{"golang"}})
		if _, err := s.cms.DeleteTerm(ctx, "tags", "golang", true); err != nil {
			t.Fatal(err)
		}
	})
}

func TestTermRewriteKeepsChangedSource(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := termDataSite(t, driver...)
		s.saveTerm(t, "go", obj{"summary": "Initial"})
		s.save(t, &content.Entry{Collection: "blog", Slug: "article", Data: obj{"title": "Article", "blocks": []any{obj{"type": "text", "topics": []any{"go"}}}}})
		spy := spied(t, s)
		spy.beforeSave = func(*content.Entry) {
			s.saveTerm(t, "go", obj{"summary": "Edited"})
		}
		_, err := s.cms.RenameTerm(s.ctx(), "tags", "go", "golang", false)
		if !errors.Is(err, storage.ErrVersionConflict) {
			t.Fatalf("expected a conflict, got %v", err)
		}
		wantData(t, "changed source", s.termData(t, "go"), obj{"summary": "Edited"})
		wantData(t, "initial copy", s.termData(t, "golang"), obj{"summary": "Initial"})
	})
}
