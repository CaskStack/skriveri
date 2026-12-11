package skriveri_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"testing/iotest"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri"
	"github.com/caskstack/skriveri/content"
)

func TestAssetReferencesAreFoundWithEitherDriver(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := assetSite(t, driver...)
		one := s.save(t, &content.Entry{Collection: "blog", Slug: "one", Data: map[string]any{"title": "Zebra", "images": []any{"images/a.png", "b.png"}}})
		two := s.save(t, &content.Entry{Collection: "blog", Slug: "two", Data: map[string]any{"title": "Apple", "images": []any{"images/a.png"}}})
		s.save(t, &content.Entry{Collection: "blog", Slug: "three", Data: map[string]any{"title": "Other", "images": []any{"images/a.png.bak", "images"}}})
		s.save(t, &content.Entry{Collection: "pages", Slug: "about", Data: map[string]any{"title": "About"}})

		refs, err := s.cms.AssetReferences(s.ctx(), "images/a.png")
		if err != nil {
			t.Fatal(err)
		}
		want := []skriveri.AssetReference{
			{Kind: skriveri.ReferenceEntry, Collection: "blog", CollectionTitle: "Blog", ID: two.ID, Slug: "two", Title: "Apple", Field: "images", FieldDisplay: "images"},
			{Kind: skriveri.ReferenceEntry, Collection: "blog", CollectionTitle: "Blog", ID: one.ID, Slug: "one", Title: "Zebra", Field: "images", FieldDisplay: "images"},
		}
		if len(refs) != len(want) || refs[0] != want[0] || refs[1] != want[1] {
			t.Fatalf("references = %+v, want %+v", refs, want)
		}
		// The file needn't exist; the panel answers in its shape.
		asJSON(s.Client).Get("/cp/assets/references?path=images/a.png").AssertOK().
			AssertJSONPath("references.0", map[string]any{
				"kind": "entry", "site": "", "collection": "blog", "collection_title": "Blog", "id": two.ID, "slug": "two", "title": "Apple", "field": "images", "field_display": "images",
				"edit_url": "/cp/collections/blog/" + two.ID,
			}).
			AssertJSONCount("references", 2)
		asJSON(s.Client).Get("/cp/assets/references?path=nothing.png").AssertOK().AssertJSON(map[string]any{"references": []any{}})
		asJSON(s.Client).Get("/cp/assets/references?path=../a.png").AssertUnprocessable().AssertJSONPath("code", content.AssetPathInvalid)
		asJSON(s.Client).Get("/cp/assets/references").AssertUnprocessable().AssertJSONPath("code", content.AssetPathInvalid)
	})
}

// Every service method refuses unsafe paths itself, not only the
// handlers, for files and folders alike.
func TestTheAssetServiceRefusesUnsafePaths(t *testing.T) {
	t.Parallel()
	s := assetSite(t)
	cms, ctx := s.cms, s.ctx()
	unsafe := map[string]string{
		"traversal":        "../secret.txt",
		"nested traversal": "images/../../secret.txt",
		"absolute":         "/etc/passwd",
		"backslash":        `images\secret.txt`,
		"dot segment":      "./secret.txt",
		"dot-file":         ".env",
		"dot-folder":       ".git/config",
		"nested dot-file":  "images/.htaccess",
		"empty segment":    "images//a.txt",
		"control char":     "images/a\x00.txt",
	}
	for name, p := range unsafe {
		t.Run(name, func(t *testing.T) {
			check := func(op string, err error) {
				t.Helper()
				var aerr *content.AssetError
				if !errors.As(err, &aerr) || aerr.Code != content.AssetPathInvalid {
					t.Errorf("%s(%q): got %v, want asset_path_invalid", op, p, err)
				}
			}
			_, err := cms.Asset(ctx, p)
			check("Asset", err)
			_, err = cms.Assets(ctx, p)
			check("Assets", err)
			_, err = cms.StoreAsset(ctx, p, "a.txt", strings.NewReader("x"))
			check("StoreAsset dir", err)
			_, err = cms.CreateAssetFolder(ctx, p, "a")
			check("CreateAssetFolder", err)
			check("DeleteAsset", cms.DeleteAsset(ctx, p))
			check("DeleteAssetFolder", cms.DeleteAssetFolder(ctx, p))
			_, err = cms.AssetReferences(ctx, p)
			check("AssetReferences", err)
			found, err := cms.LookupAssets(ctx, []string{p})
			if err != nil || found[p] != nil {
				t.Errorf("LookupAssets(%q) = %v, %v; want nil", p, found, err)
			}
		})
	}
	// A name with a path in it is refused too, for files and folders.
	for _, name := range []string{"../../etc/passwd.txt", "a/b.txt", `a\b.txt`, ".env", ".."} {
		var aerr *content.AssetError
		if _, err := cms.StoreAsset(ctx, "docs", name, strings.NewReader("x")); !errors.As(err, &aerr) || aerr.Code != content.AssetPathInvalid || aerr.Field != "file" {
			t.Errorf("StoreAsset(%q) = %v", name, err)
		}
		if _, err := cms.CreateAssetFolder(ctx, "", name); !errors.As(err, &aerr) || aerr.Code != content.AssetPathInvalid || aerr.Field != "name" {
			t.Errorf("CreateAssetFolder(%q) = %v", name, err)
		}
	}
	if l, _ := cms.Assets(ctx, ""); len(l.Folders) != 0 || len(l.Assets) != 0 {
		t.Errorf("something was stored: %+v", l)
	}
	if _, err := cms.Assets(ctx, ""); err != nil {
		t.Errorf("the root: %v", err)
	}
	if err := cms.DeleteAssetFolder(ctx, ""); err == nil {
		t.Error("the assets root was deleted")
	}
}

func TestTheAssetServiceStoresFromAnyReader(t *testing.T) {
	t.Parallel()
	s := assetSite(t, laraveltest.Env(map[string]string{"SKRIVERI_ASSET_MAX_SIZE": "8"}))
	cms, ctx := s.cms, s.ctx()
	// A reader that isn't a ReadSeeker is copied first, and only up to the
	// limit.
	a, err := cms.StoreAsset(ctx, "", "a.txt", iotest.OneByteReader(strings.NewReader("12345678")))
	if err != nil || a.Size != 8 || a.Path != "a.txt" {
		t.Fatalf("StoreAsset = %+v, %v", a, err)
	}
	_, err = cms.StoreAsset(ctx, "", "b.txt", io.MultiReader(strings.NewReader("123456789")))
	var aerr *content.AssetError
	if !errors.As(err, &aerr) || aerr.Code != content.AssetTooLarge || aerr.MaxBytes != 8 || !strings.Contains(err.Error(), "SKRIVERI_ASSET_MAX_SIZE") {
		t.Fatalf("too large: %v", err)
	}
	// A ReadSeeker is read from where it is.
	r := bytes.NewReader([]byte("skip:data"))
	r.Seek(5, io.SeekStart)
	if a, err := cms.StoreAsset(ctx, "", "c.txt", r); err != nil || a.Size != 4 {
		t.Fatalf("StoreAsset from a seeker = %+v, %v", a, err)
	}
	s.Disk("public").AssertContents("assets/c.txt", "data")
	// Several files at once: all or nothing.
	_, err = cms.StoreAssets(ctx, "", []skriveri.AssetUpload{{Name: "d.txt", Content: strings.NewReader("ok")}, {Name: "e.png", Content: strings.NewReader("no")}})
	var upErr *content.AssetUploadError
	if !errors.As(err, &upErr) || len(upErr.Files) != 1 || upErr.Files[0].Index != 1 || upErr.Code() != content.AssetTypeNotAllowed {
		t.Fatalf("StoreAssets = %v", err)
	}
	s.Disk("public").AssertMissing("assets/d.txt")
	if _, err := cms.StoreAssets(ctx, "", nil); err == nil {
		t.Error("no uploads were accepted")
	}
}

func TestTheAssetServiceNeedsAnApplication(t *testing.T) {
	t.Parallel()
	s := assetSite(t)
	if _, err := s.cms.Assets(context.Background(), ""); err == nil || !strings.Contains(err.Error(), "carries no application") {
		t.Fatalf("got %v", err)
	}
	if p := s.cms.Problems(context.Background()); len(p) != 0 {
		t.Fatalf("problems = %v", p)
	}
	if err := s.cms.AssetsAvailable(s.ctx()); err != nil {
		t.Fatalf("AssetsAvailable = %v", err)
	}
}

func TestTheAssetSettingsAreChecked(t *testing.T) {
	t.Parallel()
	start := func(env map[string]string, configure func(*skriveri.Config)) error {
		cms := skriveri.New()
		if configure != nil {
			cms = skriveri.New(configure)
		}
		return newLaravel(env, cms)
	}
	for env, want := range map[string]string{
		"SKRIVERI_ASSETS_PATH=../up":  "SKRIVERI_ASSETS_PATH",
		"SKRIVERI_ASSET_MAX_SIZE=0":   "SKRIVERI_ASSET_MAX_SIZE is 0",
		"SKRIVERI_ASSET_MAX_SIZE=-10": "SKRIVERI_ASSET_MAX_SIZE is -10",
	} {
		k, v, _ := strings.Cut(env, "=")
		if err := start(map[string]string{k: v}, nil); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v, want %q", env, err, want)
		}
	}
	if err := start(nil, func(cfg *skriveri.Config) { cfg.AssetsDisk = " " }); err == nil || !strings.Contains(err.Error(), "SKRIVERI_ASSETS_DISK is empty") {
		t.Errorf("an empty disk: got %v", err)
	}
	if err := start(nil, func(cfg *skriveri.Config) { cfg.AssetExtensions = []string{"j pg"} }); err == nil {
		t.Error("an invalid extension was accepted")
	}
	if err := start(nil, func(cfg *skriveri.Config) { cfg.AssetExtensions = nil }); err == nil {
		t.Error("no extensions were accepted")
	}

	// Settings are made canonical, and Register is repeatable.
	cms := skriveri.New(func(cfg *skriveri.Config) { cfg.AssetExtensions = append(cfg.AssetExtensions, ".SVG", "svg") })
	for range 2 {
		if err := newLaravel(map[string]string{"SKRIVERI_ASSETS_PATH": "/media/"}, cms); err != nil {
			t.Fatal(err)
		}
		cfg := cms.Config()
		if cfg.AssetsPath != "media" || cfg.AssetsDisk != "public" || cfg.AssetMaxSize != 16<<20 {
			t.Errorf("config = %q %q %d", cfg.AssetsPath, cfg.AssetsDisk, cfg.AssetMaxSize)
		}
		if n := len(cfg.AssetExtensions); n != len(content.DefaultAssetExtensions)+1 || cfg.AssetExtensions[n-1] != "svg" {
			t.Errorf("extensions = %v", cfg.AssetExtensions)
		}
	}
}

// newLaravel starts an application with Skriveri and the environment.
func newLaravel(env map[string]string, cms *skriveri.CMS) error {
	_, err := laravel.New(laravel.Options{
		Config:   laraveltest.Config(),
		Env:      config.NewEnv(env),
		Packages: []laravel.Package{cms},
	})

	return err
}
