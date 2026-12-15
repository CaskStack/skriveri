package skriveri_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri/content"
)

func TestFieldsetTransfer(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		src, config, out := t.TempDir(), t.TempDir(), t.TempDir()
		writeFile(t, src, "fieldsets/seo.yaml", "fields: [{handle: description, type: text}]\n")
		writeFile(t, src, "fieldsets/byline.yaml", "fields: [{handle: author, type: text}]\n")
		writeFile(t, src, "blueprints/news.yaml", "imports: [seo, byline]\nfields: [{handle: title, type: text}]\n")
		writeFile(t, src, "collections/news.yaml", "title: News\n")
		writeFile(t, src, "collections/news/launch.md", "---\nid: "+content.NewID()+"\ntitle: Launch\ndescription: New release\nauthor: Alice\n---\n")

		client, cms := newCMS(t, config, nil, driver...)
		checkCounts := func(command string) {
			t.Helper()
			report := decode[struct{ Fieldsets, Blueprints int }](t, client.Command(command+" --json").AssertSuccessful())
			if report.Fieldsets != 2 || report.Blueprints != 1 {
				t.Fatalf("%s = %+v, want two fieldsets and one blueprint", command, report)
			}
		}
		checkCounts("skriveri:import " + src + " --dry-run")
		client.Command("skriveri:import " + src + " --dry-run").AssertSuccessful().AssertErrorOutputContains("Would import 2 fieldsets")
		for _, path := range []string{"fieldsets/seo.yaml", "fieldsets/byline.yaml", "blueprints/news.yaml"} {
			if _, err := os.Stat(filepath.Join(config, path)); !os.IsNotExist(err) {
				t.Fatalf("expected no %s after dry run, got %v", path, err)
			}
		}

		checkCounts("skriveri:import " + src)
		bp, err := cms.Blueprint(client.Context(), "news")
		if err != nil || len(bp.Fields) != 3 || bp.Fields[0].Handle != "description" || bp.Fields[1].Handle != "author" || bp.Fields[2].Handle != "title" {
			t.Fatalf("resolved blueprint = %+v, %v", bp, err)
		}
		checkCounts("skriveri:export " + out)
		for _, dir := range []string{config, out} {
			source, err := content.LoadBlueprint(filepath.Join(dir, "blueprints/news.yaml"))
			if err != nil || !slices.Equal(source.Imports, []string{"seo", "byline"}) || len(source.Fields) != 1 || source.Fields[0].Handle != "title" {
				t.Fatalf("source blueprint in %s = %+v, %v", dir, source, err)
			}
		}
		back, exported := newCMS(t, out, nil)
		back.Command("skriveri:doctor").AssertSuccessful()
		entry, err := exported.EntryBySlug(back.Context(), "news", "launch")
		if err != nil || entry.Data["description"] != "New release" || entry.Data["author"] != "Alice" {
			t.Fatalf("exported entry = %+v, %v", entry, err)
		}
	})
}

func TestFieldsetTransferSharedDirectory(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	files := map[string]string{
		"fieldsets/seo.yaml":   "# Keep this layout.\nfields: [{handle: description, type: text}]\n",
		"blueprints/news.yaml": "# Shared with the database.\nimports: [seo]\n",
	}
	for path, data := range files {
		writeFile(t, dir, path, data)
	}
	client, _ := newCMS(t, dir, nil, onDatabase()...)
	for _, command := range []string{"skriveri:import", "skriveri:export"} {
		got := decode[map[string]any](t, client.Command(command+" "+dir+" --json").AssertSuccessful())
		if _, ok := got["fieldsets"]; ok {
			t.Fatalf("%s reported a fieldset it did not copy: %v", command, got)
		}
		for path, want := range files {
			if data, err := os.ReadFile(filepath.Join(dir, path)); err != nil || string(data) != want {
				t.Fatalf("shared %s after %s = %q, %v", path, command, data, err)
			}
		}
	}
}
