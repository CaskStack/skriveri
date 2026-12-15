package skriveri_test

import (
	"os"
	"path/filepath"
	"testing"

	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri"
	"github.com/caskstack/skriveri/content"
)

// Exercise the published YAML itself so examples stay usable with either driver.
func TestRedirectsAndSEOEditorialWorkflow(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		dir := t.TempDir()
		for _, name := range []string{"globals/redirects.yaml", "blueprints/redirects.yaml", "fieldsets/seo.yaml"} {
			data, err := os.ReadFile(filepath.Join("docs/examples/seo-redirects", name))
			if err != nil {
				t.Fatal(err)
			}
			writeFile(t, dir, name, string(data))
		}
		writeFile(t, dir, "collections/pages.yaml", "title: Pages\n")
		writeFile(t, dir, "blueprints/pages.yaml", "imports: [seo]\nfields: [{handle: title, type: text}]\n")
		client, cms := newCMS(t, dir, func(cfg *skriveri.Config) {
			cfg.Redirects = true
			cfg.RevisionsPath = t.TempDir()
		}, driver...)
		ctx := client.Context()
		page, err := cms.SaveEntry(ctx, &content.Entry{
			Collection: "pages", Slug: "visit", Data: map[string]any{"title": "Visit"},
		})
		if err != nil {
			t.Fatal(err)
		}

		client.CommandArgs([]string{"skriveri:entry:patch", page.ID, "--if-version", skriveri.EntryVersion(page), "--json",
			"--op", `{"op":"set","path":"seo","value":{"title":"Plan a visit","noindex":true}}`,
			"--op", `{"op":"set","path":"seo.description","value":"Hours and directions"}`,
		}).AssertSuccessful()
		stored, err := cms.Entry(ctx, page.ID)
		if err != nil {
			t.Fatal(err)
		}
		for path, want := range map[string]any{
			"title": "Visit", "seo.title": "Plan a visit", "seo.description": "Hours and directions", "seo.noindex": true,
		} {
			if got, ok := stored.ValueAt(path); !ok || got != want {
				t.Errorf("%s = %v, want %v", path, got, want)
			}
		}

		version := func() string {
			t.Helper()
			set, err := cms.Global(ctx, "redirects")
			if err != nil {
				t.Fatal(err)
			}
			return skriveri.GlobalVersion(set)
		}
		client.CommandArgs([]string{"skriveri:global:set", "redirects", "rules", "--if-version", version(),
			`[{"from":"/hours","to":"/visit","status":"302"}]`, "--json",
		}).AssertSuccessful()
		client.CommandArgs([]string{"skriveri:global:patch", "redirects", "--if-version", version(), "--json",
			"--op", `{"op":"set","path":"rules.0.status","value":"301"}`,
		}).AssertSuccessful()
		client.CommandArgs([]string{"skriveri:global:patch", "redirects", "--if-version", version(), "--json",
			"--op", `{"op":"set","path":"rules.0.to","value":"//other.example"}`,
		}).AssertExitCode(1)
		set, err := cms.Global(ctx, "redirects")
		if err != nil {
			t.Fatal(err)
		}
		for path, want := range map[string]string{
			"rules.0.from": "/hours", "rules.0.to": "/visit", "rules.0.status": "301",
		} {
			if got, ok := content.ValueAt(set.Data, path); !ok || got != want {
				t.Errorf("%s after rejected patch = %v, want %s", path, got, want)
			}
		}
	})
}
