package skriveri_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri/content"
)

// decode decodes a command's JSON output.
func decode[T any](t *testing.T, res *laraveltest.CommandResult) T {
	t.Helper()
	var v T
	if err := json.Unmarshal([]byte(res.Stdout), &v); err != nil {
		t.Fatalf("output is not JSON: %v\n%s", err, res.Stdout)
	}

	return v
}

func TestTheCollectionsCommand(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	s.post(t, "hello", "Hello", "")

	s.Command("skriveri:collections").
		AssertSuccessful().
		AssertOutputContains("Handle").
		AssertOutputContains("blog").
		AssertOutputContains("pages")

	got := decode[[]map[string]any](t, s.Command("skriveri:collections --json").AssertSuccessful())
	if len(got) != 2 || got[0]["handle"] != "blog" || got[0]["count"] != float64(1) || got[1]["blueprint"] != "page" || got[1]["route"] != nil {
		t.Fatalf("got %v", got)
	}
}

func TestTheEntriesCommand(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	s.post(t, "one", "One", content.StatusDraft)
	s.post(t, "two", "Two", "")
	s.post(t, "three", "Three", "")

	s.Command("skriveri:entries blog --limit=2").
		AssertSuccessful().
		AssertOutputContains("Slug").
		AssertErrorOutputContains("Showing 2 of 3 entries.")

	got := decode[[]map[string]any](t, s.Command("skriveri:entries blog --status=published --json").AssertSuccessful())
	if len(got) != 2 || got[0]["status"] != "published" || got[0]["date"] != nil || got[0]["updated_at"] == "" {
		t.Fatalf("got %v", got)
	}

	s.Command("skriveri:entries news").AssertExitCode(1).AssertErrorOutputContains(`collection "news" not found`)
	s.Command("skriveri:entries blog --status=live").AssertExitCode(2)
	s.Command("skriveri:entries").AssertExitCode(2)
}

func TestTheEntryCommand(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	e := s.save(t, &content.Entry{Collection: "blog", Slug: "hello", Data: map[string]any{
		"title": "Hello", "views": 7, "published_on": "2024-05-01", "content": "Line one\nLine two",
	}})

	s.Command("skriveri:entry " + e.ID).
		AssertSuccessful().
		AssertOutputContains(e.ID).
		AssertOutputContains("published_on").
		AssertOutputContains("2024-05-01").
		AssertOutputContains("Line one\nLine two")

	got := decode[map[string]any](t, s.Command("skriveri:entry "+e.ID+" --json").AssertSuccessful())
	data, _ := got["data"].(map[string]any)
	if got["collection"] != "blog" || got["slug"] != "hello" || data["views"] != float64(7) || data["published_on"] != "2024-05-01" {
		t.Fatalf("got %v", got)
	}

	s.Command("skriveri:entry 01HZY3N7Q8V9W0X1Y2Z3A4B5C6").AssertExitCode(1).AssertErrorOutputContains("not found")
}

func TestTheSchemaCommand(t *testing.T) {
	t.Parallel()
	s := newSite(t)

	for _, line := range []string{"skriveri:schema blog", "skriveri:schema blog --json"} {
		got := decode[map[string]any](t, s.Command(line).AssertSuccessful())
		if got["$schema"] != content.JSONSchemaDialect || got["additionalProperties"] != false {
			t.Fatalf("%s: got %v", line, got)
		}
	}
	s.Command("skriveri:schema news").AssertExitCode(1)
}

func TestTheDoctorCommand(t *testing.T) {
	t.Parallel()
	s := newSite(t)

	s.Command("skriveri:doctor").AssertSuccessful().AssertErrorOutputContains("No problems found.")
	if got := decode[[]any](t, s.Command("skriveri:doctor --json").AssertSuccessful()); len(got) != 0 {
		t.Fatalf("got %v", got)
	}

	writeFile(t, s.dir, "collections/blog/broken.md", "---\nid: nope\n---\n")
	reloadStore(t, s)

	s.Command("skriveri:doctor").
		AssertExitCode(1).
		AssertOutputContains("broken.md").
		AssertErrorOutputContains("Found 1 problems.")
	got := decode[[]map[string]string](t, s.Command("skriveri:doctor --json").AssertExitCode(1))
	if len(got) != 1 || !strings.HasSuffix(got[0]["path"], "broken.md") || !strings.Contains(got[0]["message"], "not a valid ID") {
		t.Fatalf("got %v", got)
	}
}

func TestTheMakeCollectionCommand(t *testing.T) {
	t.Parallel()
	s := newSite(t)

	s.Command("skriveri:make:collection news --title=Newsroom --dated").
		AssertSuccessful().
		AssertErrorOutputContains(`Created collection "news"`)
	col, err := content.LoadCollection(filepath.Join(s.dir, "collections", "news.yaml"))
	if err != nil || col.Title != "Newsroom" || !col.Dated {
		t.Fatalf("collection: %+v, %v", col, err)
	}
	bp, err := content.LoadBlueprint(filepath.Join(s.dir, "blueprints", "news.yaml"))
	if err != nil || len(bp.Fields) != 2 || bp.Fields[0].Handle != "title" || !bp.Fields[0].Required || bp.Fields[1].Type != "markdown" {
		t.Fatalf("blueprint: %+v, %v", bp, err)
	}
	// The new collection works straight away.
	s.save(t, &content.Entry{Collection: "news", Slug: "first", Data: map[string]any{"title": "First", "content": "Hi"}})

	before, _ := os.ReadFile(filepath.Join(s.dir, "collections", "news.yaml"))
	s.Command("skriveri:make:collection news --title=Other").AssertExitCode(1).AssertErrorOutputContains("already exists")
	s.Command("skriveri:make:collection blog").AssertExitCode(1).AssertErrorOutputContains("already exists")
	after, _ := os.ReadFile(filepath.Join(s.dir, "collections", "news.yaml"))
	if string(before) != string(after) {
		t.Fatal("make:collection overwrote a collection")
	}
	s.Command("skriveri:make:collection Bad").AssertExitCode(2)

	got := decode[map[string]map[string]any](t, s.Command("skriveri:make:collection recipes --json").AssertSuccessful())
	if got["collection"]["title"] != "Recipes" || got["collection"]["dated"] != false || got["blueprint"]["handle"] != "recipes" {
		t.Fatalf("got %v", got)
	}
}

// reloadStore rereads the site's content directory.
func reloadStore(t *testing.T, s *site) {
	t.Helper()
	st, err := s.cms.Store()
	if err != nil {
		t.Fatal(err)
	}
	type reloader interface{ Reload() error }
	if err := st.(reloader).Reload(); err != nil {
		t.Fatal(err)
	}
}
