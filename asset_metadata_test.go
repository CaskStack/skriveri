package skriveri_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri/content"
)

func TestAssetMetadata(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := assetSite(t, driver...)
		cms, ctx := s.cms, s.ctx()
		a, err := cms.StoreAsset(ctx, "docs", "intro.txt", strings.NewReader("example"))
		if err != nil {
			t.Fatal(err)
		}
		alt, caption := strings.Repeat("Å", 512), "Notes: first line\nsecond line"
		got, err := cms.SetAssetMetadata(ctx, a.Path, alt, caption)
		if err != nil || got.Alt != alt || got.Caption != caption {
			t.Fatalf("saved = %+v, %v", got, err)
		}
		for _, test := range []struct{ field, alt, caption string }{
			{"alt", alt + "a", ""}, {"caption", "", strings.Repeat("é", 4097)}, {"caption", "", "\x00"},
		} {
			_, err := cms.SetAssetMetadata(ctx, a.Path, test.alt, test.caption)
			var invalid *content.AssetError
			if !errors.As(err, &invalid) || invalid.Field != test.field || invalid.Code != "asset_metadata_invalid" {
				t.Fatalf("expected validation failure for %s, got %v", test.field, err)
			}
		}
		got, err = cms.Asset(ctx, a.Path)
		if err != nil || got.Alt != alt || got.Caption != caption {
			t.Fatalf("reloaded = %+v, %v", got, err)
		}
		if _, err := cms.SetAssetMetadata(ctx, a.Path, "", ""); err != nil {
			t.Fatal(err)
		}
		dir := filepath.Join(s.dir, "asset-metadata")
		if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
			t.Fatalf("cleared metadata = %v, %v", files, err)
		}
		if _, err := cms.SetAssetMetadata(ctx, a.Path, "old", ""); err != nil {
			t.Fatal(err)
		}
		if err := cms.DeleteAsset(ctx, a.Path); err != nil {
			t.Fatal(err)
		}
		if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
			t.Fatalf("deleted metadata = %v, %v", files, err)
		}
		if _, err := cms.SetAssetMetadata(ctx, a.Path, "gone", ""); err == nil {
			t.Fatal("accepted a missing asset")
		}
	})
}

func TestAssetMetadataPermissions(t *testing.T) {
	t.Parallel()
	s := rolesSite(t)
	a, err := s.cms.StoreAsset(s.ctx(), "", "demo.txt", strings.NewReader("text"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.cms.SetAssetMetadata(s.as("cleaner"), a.Path, "deny", "")
	wantForbidden(t, "edit metadata", err, "upload assets")
	_, err = s.cms.SetAssetMetadata(s.as("editor"), a.Path, "allow", "")
	wantAllowed(t, "edit metadata", err)
}
