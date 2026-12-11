package feature_test

import (
	"maps"
	"os"
	"slices"
	"testing"

	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri"

	"app/tests"
)

func TestAPreviewOfTheAboutPageShowsAChangedBlockAndSavesNothing(t *testing.T) {
	// The control panel is open while APP_ENV is local, so its preview links
	// are shown to the person who opens them.
	client := tests.New(t, laraveltest.Env(map[string]string{"APP_ENV": "local"}))
	ctx := client.Context()
	cms := skriveri.From(ctx)

	about, err := cms.EntryBySlug(ctx, "pages", "about")
	if err != nil {
		t.Fatal(err)
	}
	const file = "../../content/collections/pages/about.md"
	saved, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}

	// The page's values as stored, with one block's quote changed.
	values := map[string]any{}
	maps.Copy(values, about.Data)
	blocks := slices.Clone(about.Data["blocks"].([]any))
	quote := maps.Clone(blocks[1].(map[string]any))
	quote["text"] = "A quote that only this preview shows."
	blocks[1] = quote
	values["blocks"] = blocks

	p, err := cms.StartPreview(ctx, skriveri.PreviewInput{
		Collection: "pages", Entry: about.ID, Slug: about.Slug, Status: about.Status, Values: values,
	})
	if err != nil {
		t.Fatal(err)
	}

	client.Get(p.URL).
		AssertOK().
		AssertSee("A quote that only this preview shows.").
		AssertSee("Skriveri at a glance")
	client.Get("/about").
		AssertOK().
		AssertSee("Content should live in plain files").
		AssertDontSee("A quote that only this preview shows.")

	if after, err := os.ReadFile(file); err != nil || string(after) != string(saved) {
		t.Fatalf("the saved about.md changed: %v", err)
	}
}
