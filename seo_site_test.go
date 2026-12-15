package skriveri_test

import (
	"os"
	"path/filepath"
	"testing"

	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri"
)

func TestSEOHead(t *testing.T) {
	t.Parallel()
	fieldset, err := os.ReadFile("docs/examples/seo-redirects/fieldsets/seo.yaml")
	if err != nil {
		t.Fatal(err)
	}
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := publicSite(t, blogRoutes(skriveri.WithHead(skriveri.SEOHead)), append(driver,
			laraveltest.FakeDisk("public"),
			laraveltest.Env(map[string]string{"APP_URL": "http://example.com"}),
		)...)
		writeFile(t, s.dir, "fieldsets/seo.yaml", string(fieldset))
		bp, err := os.ReadFile(filepath.Join(s.dir, "blueprints/blog.yaml"))
		if err != nil {
			t.Fatal(err)
		}
		writeFile(t, s.dir, "blueprints/blog.yaml", "imports: [seo]\n"+string(bp))
		dated(s, t, "hello", "Original", "", day, map[string]any{
			"summary": "Ordinary summary",
			"seo": map[string]any{
				"title":       "Search & share",
				"description": "A <short> description",
				"canonical":   "https://example.org/original",
				"image":       []any{"images/share.png"},
				"noindex":     true,
			},
		})
		s.Get("/blog/hello").AssertOK().
			AssertTitle("Search & share · Acme").
			AssertSeeHTML("<h1>Original</h1>").
			AssertMeta("description", "A <short> description").
			AssertMeta("robots", "noindex, follow").
			AssertSeeHTML(`rel="canonical" href="https://example.org/original"`).
			AssertSeeHTML(`property="og:image" content="http://example.com/storage/assets/images/share.png"`).
			AssertMeta("twitter:card", "summary_large_image")
	})
}

func TestSEOHeadFallbacks(t *testing.T) {
	t.Parallel()
	e := &skriveri.SiteEntry{Title: "Heading", Data: map[string]any{"excerpt": "Teaser"}}
	for _, raw := range []string{"", "//example.com", "javascript:alert(1)", "https://", "https://u:p@example.com", "https://example.org/#top", "https://example.org/a b"} {
		if raw != "" {
			e.Data["seo"] = map[string]any{"title": " ", "description": " ", "canonical": raw, "noindex": false}
		}
		h := skriveri.SEOHead(nil, e)
		if h.Title != "Heading" || h.Description != "Teaser" || h.Canonical != nil || h.Robots != "" || len(h.Images) != 0 {
			t.Errorf("defaults changed for %q: %+v", raw, h)
		}
	}
}
