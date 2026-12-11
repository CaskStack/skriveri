package feature_test

import (
	"bytes"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri"

	"app/tests"
)

// onePixelPNG is a valid image, which Skriveri checks an upload is.
var onePixelPNG, _ = base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR4nGP4z8DwHwAFAAH/q842iQAAAABJRU5ErkJggg==")

func TestThePageRendersItsBlocksInOrderAndSkipsADisabledOne(t *testing.T) {
	client := tests.New(t)

	client.Get("/building-blocks").
		AssertOK().
		AssertViewIs("pages.show").
		AssertSee("This page has some text of its own").
		AssertSee(`<section class="block block-text">`).
		AssertSee("Every section below this text is a").
		AssertSee(`<section class="block block-quote">`).
		AssertSee("Content should live in plain files").
		AssertSee("The Skriveri design notes").
		AssertSee(`<section class="block block-form">`).
		AssertSee("Say hello").
		AssertSee(`action="/skriveri/forms/contact"`).
		// A block switched off in the file never reaches the page.
		AssertDontSee("This block is switched off")
}

func TestAnImageBlockShowsItsPictureAndCaption(t *testing.T) {
	// A copy of the content, so the test never writes to content/.
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS("../../content")); err != nil {
		t.Fatal(err)
	}
	// The upload goes to a directory of its own on the public disk, removed
	// when the test ends.
	assets := "test-assets-" + filepath.Base(dir)
	t.Cleanup(func() { _ = os.RemoveAll(filepath.Join("../../storage/app/public", assets)) })
	client := tests.New(t, laraveltest.Env(map[string]string{
		"SKRIVERI_CONTENT_PATH": dir,
		"SKRIVERI_ASSETS_PATH":  assets,
	}))
	cms := skriveri.From(client.Context())

	asset, err := cms.StoreAsset(client.Context(), "images", "Harbour.png", bytes.NewReader(onePixelPNG))
	if err != nil {
		t.Fatal(err)
	}

	page, err := cms.EntryBySlug(client.Context(), "pages", "building-blocks")
	if err != nil {
		t.Fatal(err)
	}
	page.Data["blocks"] = []any{
		map[string]any{
			"type":    "image",
			"photo":   []any{asset.Path},
			"caption": "The harbour at dusk",
		},
	}
	if _, err := cms.SaveEntry(client.Context(), page); err != nil {
		t.Fatal(err)
	}

	client.Get("/building-blocks").
		AssertOK().
		AssertSee(`<section class="block block-image">`).
		AssertSee(`images/harbour.png" alt="The harbour at dusk">`).
		AssertSee("<figcaption>The harbour at dusk</figcaption>")
}

func TestTheBlocksFieldOffersTheStartersBlockTypes(t *testing.T) {
	client := tests.New(t)

	bp, err := skriveri.From(client.Context()).Blueprint(client.Context(), "pages")
	if err != nil {
		t.Fatal(err)
	}
	field, ok := bp.Field("blocks")
	if !ok {
		t.Fatal("the pages blueprint has no blocks field")
	}
	var handles []string
	for _, set := range field.Sets {
		handles = append(handles, set.Handle)
	}
	if got := strings.Join(handles, ","); got != "text,image,quote,form" {
		t.Errorf("block types = %s, want text,image,quote,form", got)
	}
}
