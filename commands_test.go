package skriveri_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri"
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
	if len(got) != 2 || got[0]["status"] != "published" || got[0]["date"] == nil || got[0]["scheduled"] != false || got[0]["updated_at"] == "" {
		t.Fatalf("got %v", got)
	}

	// A published entry dated in the future is scheduled.
	s.save(t, &content.Entry{Collection: "blog", Slug: "later", Date: time.Now().AddDate(1, 0, 0), Data: map[string]any{"title": "Later"}})
	s.Command("skriveri:entries blog").AssertSuccessful().AssertOutputContains("scheduled")
	got = decode[[]map[string]any](t, s.Command("skriveri:entries blog --json").AssertSuccessful())
	if got[0]["slug"] != "later" || got[0]["scheduled"] != true || got[0]["status"] != "published" {
		t.Fatalf("got %v", got)
	}

	// An unknown collection lists those that exist.
	s.Command("skriveri:entries news").AssertExitCode(1).AssertErrorOutputContains(`there is no collection "news": use one of blog, pages`)
	s.Command("skriveri:entries blog --status=live").AssertExitCode(2)
	s.Command("skriveri:entries").AssertExitCode(2)
}

// With --json, every command's errors are a JSON object on standard
// output, and the command still fails.
func TestCommandErrorsAreJSONWithTheJSONFlag(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	type failure struct {
		Error map[string]any `json:"error"`
	}
	for _, tc := range []struct {
		line string
		code string
		exit int
	}{
		{"skriveri:entries news --json", "collection_not_found", 1},
		{"skriveri:entries blog --status=live --json", "invalid_arguments", 2},
		{"skriveri:entry 01HZY3N7Q8V9W0X1Y2Z3A4B5C6 --json", "entry_not_found", 1},
		{"skriveri:entry news hello --json", "collection_not_found", 1},
		{"skriveri:entry blog nope --json", "entry_not_found", 1},
		{"skriveri:schema news", "collection_not_found", 1},
		{"skriveri:make:collection blog --json", "exists", 1},
		{"skriveri:make:collection Bad --json", "invalid_arguments", 2},
		{"skriveri:export " + filepath.Join(s.dir, "blueprints", "blog.yaml") + " --json", "invalid_arguments", 2},
		{"skriveri:import no-such-dir --json", "invalid_arguments", 2},
		// A missing argument too: the commands check their own arguments.
		{"skriveri:entries --json", "invalid_arguments", 2},
		{"skriveri:entry --json", "invalid_arguments", 2},
		{"skriveri:schema", "invalid_arguments", 2},
		{"skriveri:make:collection --json", "invalid_arguments", 2},
		{"skriveri:export --json", "invalid_arguments", 2},
		{"skriveri:import --json", "invalid_arguments", 2},
	} {
		res := s.Command(tc.line).AssertExitCode(tc.exit)
		got := decode[failure](t, res)
		if got.Error["code"] != tc.code || got.Error["message"] == "" {
			t.Errorf("%s: got %v, want code %s", tc.line, got, tc.code)
		}
		if tc.code == "collection_not_found" {
			if list, _ := got.Error["collections"].([]any); len(list) != 2 {
				t.Errorf("%s: collections = %v", tc.line, got.Error["collections"])
			}
		}
	}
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

	s.Command("skriveri:entry 01HZY3N7Q8V9W0X1Y2Z3A4B5C6").AssertExitCode(1).AssertErrorOutputContains("there is no entry 01HZY3N7Q8V9W0X1Y2Z3A4B5C6")

	// The collection and slug name an entry too.
	bySlug := decode[map[string]any](t, s.Command("skriveri:entry blog hello --json").AssertSuccessful())
	if bySlug["id"] != e.ID || bySlug["scheduled"] != false {
		t.Fatalf("got %v", bySlug)
	}
	s.Command("skriveri:entry blog hello").AssertSuccessful().AssertOutputContains(e.ID)
	s.Command("skriveri:entry blog nope").AssertExitCode(1).AssertErrorOutputContains("there is no entry blog/nope")
	s.Command("skriveri:entry news hello").AssertExitCode(1).AssertErrorOutputContains("use one of blog, pages")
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
		AssertOutputContains("unreadable").
		AssertErrorOutputContains("Found 1 problem.")
	got := decode[[]map[string]string](t, s.Command("skriveri:doctor --json").AssertExitCode(1))
	if len(got) != 1 || !strings.HasSuffix(got[0]["path"], "broken.md") || !strings.Contains(got[0]["message"], "not a valid ID") || got[0]["kind"] != "unreadable" {
		t.Fatalf("got %v", got)
	}

	// An entry with a value its blueprint rejects is read, and invalid.
	writeFile(t, s.dir, "collections/blog/broken.md", "---\ntitle: Fine\nviews: lots\n---\n")
	reloadStore(t, s)
	s.Command("skriveri:doctor").AssertExitCode(1).AssertOutputContains("invalid (still in use)")
	got = decode[[]map[string]string](t, s.Command("skriveri:doctor --json").AssertExitCode(1))
	if len(got) != 1 || got[0]["kind"] != "invalid" {
		t.Fatalf("got %v", got)
	}
}

// In an application run from the wrong directory, or one with no content
// yet, the content directory is missing: doctor says so, and fails.
func TestTheDoctorCommandReportsAMissingContentDirectory(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "content")
	client, cms := newCMS(t, dir, nil)

	client.Command("skriveri:doctor").
		AssertExitCode(1).
		AssertOutputContains("missing (no content)").
		AssertOutputContains("APP_BASE_PATH").
		AssertErrorOutputContains("Found 1 problem.")
	got := decode[[]map[string]string](t, client.Command("skriveri:doctor --json").AssertExitCode(1))
	if len(got) != 1 || got[0]["kind"] != "missing" || got[0]["path"] != dir || !strings.Contains(got[0]["message"], "not found at "+dir) || !strings.Contains(got[0]["message"], "SKRIVERI_CONTENT_PATH") {
		t.Fatalf("got %v", got)
	}
	problems := cms.Problems(client.Context())
	if len(problems) != 1 || problems[0].Kind != skriveri.ProblemMissing {
		t.Fatalf("problems = %v", problems)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("the content directory was created: %v", err)
	}
	client.Command("skriveri:collections --json").AssertSuccessful().AssertOutputContains("[]")
}

// make:collection works in a new application, which has no content
// directory yet, and --route gives the collection's entries URLs.
func TestTheMakeCollectionCommandInANewApplication(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "content")
	client, cms := newCMS(t, dir, nil)

	client.Command("skriveri:make:collection blog --dated --route=/blog/{slug}").
		AssertSuccessful().
		AssertErrorOutputContains(`Created collection "blog"`)
	col, err := content.LoadCollection(filepath.Join(dir, "collections", "blog.yaml"))
	if err != nil || col.Route != "/blog/{slug}" || !col.Dated {
		t.Fatalf("collection: %+v, %v", col, err)
	}
	client.Command("skriveri:doctor").AssertSuccessful()
	saved, err := cms.SaveEntry(client.Context(), &content.Entry{Collection: "blog", Slug: "first", Status: content.StatusPublished, Data: map[string]any{"title": "First"}})
	if err != nil {
		t.Fatal(err)
	}
	if url, err := cms.EntryURL(client.Context(), saved); err != nil || url != "/blog/first" {
		t.Fatalf("url = %q, %v", url, err)
	}

	got := decode[map[string]map[string]any](t, client.Command("skriveri:make:collection pages --route=/{slug} --json").AssertSuccessful())
	if got["collection"]["route"] != "/{slug}" {
		t.Fatalf("got %v", got)
	}
	// A route is checked as a collection file's is, and nothing is written.
	client.Command("skriveri:make:collection news --route=news/{slug}").
		AssertExitCode(1).
		AssertErrorOutputContains(`route "news/{slug}" must start with "/"`)
	errJSON := decode[map[string]map[string]any](t, client.Command("skriveri:make:collection news --route=news/{slug} --json").AssertExitCode(1))
	if errJSON["error"]["code"] != "invalid_config" {
		t.Fatalf("got %v", errJSON)
	}
	if _, err := os.Stat(filepath.Join(dir, "collections", "news.yaml")); !os.IsNotExist(err) {
		t.Fatalf("an invalid collection was written: %v", err)
	}
	// Without --route there is none: no default is invented.
	got = decode[map[string]map[string]any](t, client.Command("skriveri:make:collection notes --json").AssertSuccessful())
	if got["collection"]["route"] != nil {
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
	res := s.Command("skriveri:make:collection news --title=Other").AssertExitCode(1).AssertErrorOutputContains(`collection "news" already exists: choose another handle`)
	if strings.Count(res.Stderr, "already exists") != 1 {
		t.Errorf("the error repeats itself: %s", res.Stderr)
	}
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
