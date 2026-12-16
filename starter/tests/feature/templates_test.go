package feature_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/caskstack/skriveri"
	"go.laravel.com/laraveltest"

	"app/bootstrap"
	"app/database/factories"
	"app/tests"
)

func TestQuoteOverride(t *testing.T) {
	for _, debug := range []string{"true", "false"} {
		t.Run("debug="+debug, func(t *testing.T) {
			client := tests.New(t, laraveltest.Env(map[string]string{"APP_DEBUG": debug}))
			client.Get("/building-blocks").
				AssertOK().
				AssertSeeHTML(`<figcaption class="block-cite">`).
				AssertSee(`href="/about"`).
				AssertSee(`action="/skriveri/forms/contact"`).
				AssertTitle("Building blocks · Skriveri Starter").
				AssertLink("canonical", "http://example.com/building-blocks").
				AssertMeta("description", "A page made of blocks, as an example for your own pages.")
			ctx := client.Context()
			cms := skriveri.From(ctx)
			page, err := cms.EntryBySlug(ctx, "pages", "building-blocks")
			if err != nil {
				t.Fatal(err)
			}
			preview, err := cms.StartPreview(ctx, skriveri.PreviewInput{
				Collection: "pages", Entry: page.ID, Slug: page.Slug,
				Values: map[string]any{
					"title": "Preview quote",
					"blocks": []any{map[string]any{
						"type": "quote",
						"text": "<strong>Private</strong>",
						"cite": "<em>Writer</em>",
					}},
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			client.Get(preview.URL).
				AssertDontSee("Private")
			user := client.Create(factories.User)
			client.ActingAs(&user).Get(preview.URL).
				AssertOK().
				AssertHeader("Cache-Control", "no-store").
				AssertHeader("X-Robots-Tag", "noindex, nofollow").
				AssertSeeHTML(`<figcaption class="block-cite">`).
				AssertSeeHTML("&lt;strong&gt;Private&lt;/strong&gt;").
				AssertSeeHTML("&lt;em&gt;Writer&lt;/em&gt;").
				AssertDontSeeHTML("<strong>Private</strong>")
			client.Get("/building-blocks").
				AssertDontSee("Private")
		})
	}
}

func TestMissingQuoteOverrideUsesHostView(t *testing.T) {
	root := t.TempDir()
	if err := os.CopyFS(root, os.DirFS("../../resources/views")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(root, "overrides/blocks/quote.html")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(root, "blocks/text.html")); err != nil {
		t.Fatal(err)
	}
	opts := bootstrap.Options()
	opts.Views = os.DirFS(root)
	client := laraveltest.New(t, opts, laraveltest.Env(map[string]string{
		"APP_DEBUG":      "false",
		"APP_ENV":        "testing",
		"SKRIVERI_WATCH": "false",
		"SESSION_DRIVER": "memory",
		"CACHE_STORE":    "memory",
		"DATABASE_URL":   "sqlite:storage/database.sqlite",
	}), laraveltest.RefreshDatabase).TravelTo(tests.Now)
	client.Get("/building-blocks").
		AssertOK().
		AssertSeeHTML(`<p class="block-cite">`).
		AssertDontSeeHTML(`<figcaption class="block-cite">`).
		AssertDontSee("Every section below this text").
		AssertSee("Say hello")
}
