package skriveri_test

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/caskstack/skriveri/content"
)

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

	page := decode[map[string]any](t, s.Command("skriveri:entries blog --limit=2 --offset=2 --with-total --json").AssertSuccessful())
	if pg, _ := page["pagination"].(map[string]any); pg["total"] != float64(3) || pg["limit"] != float64(2) || pg["offset"] != float64(2) || len(page["entries"].([]any)) != 1 {
		t.Fatalf("page = %v", page)
	}
	s.Command("skriveri:entries blog --offset=-1").AssertExitCode(2)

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

// articleBlueprintYAML has a group, a grid, and a replicator.
const articleBlueprintYAML = `title: Article
fields:
  - handle: title
    type: text
    required: true
  - handle: address
    type: group
    fields:
      - {handle: street, type: text}
      - {handle: city, type: text}
  - handle: cast
    type: grid
    fields:
      - {handle: actor, type: text, required: true}
      - {handle: character, type: text}
  - handle: blocks
    type: replicator
    sets:
      - handle: text
        fields:
          - {handle: body, type: text, required: true}
      - handle: image
        fields:
          - {handle: caption, type: text}
`

func TestTheEntryCommandShowsCompoundValues(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	st, err := s.cms.Store()
	if err != nil {
		t.Fatal(err)
	}
	bp, err := content.ParseBlueprint("article", []byte(articleBlueprintYAML))
	if err != nil {
		t.Fatal(err)
	}
	if err := bp.Check(content.NewFieldTypes()); err != nil {
		t.Fatal(err)
	}
	if err := st.Blueprints().Save(s.ctx(), bp); err != nil {
		t.Fatal(err)
	}
	if err := st.Collections().Save(s.ctx(), &content.Collection{Handle: "articles", Title: "Articles", Blueprint: "article"}); err != nil {
		t.Fatal(err)
	}
	e := s.save(t, &content.Entry{Collection: "articles", Slug: "hello", Data: map[string]any{
		"title":   "Hello",
		"address": map[string]any{"street": "123 Main Street", "city": "Oslo"},
		"cast": []any{
			map[string]any{"actor": "Mark Hamill", "character": "Luke Skywalker"},
			map[string]any{"actor": "Carrie Fisher"},
		},
		"blocks": []any{
			map[string]any{"type": "text", "body": "Let's talk about the show."},
			map[string]any{"type": "image", "caption": "The Night Manager"},
		},
	}})

	// The table shows a summary of each compound value; the YAML follows it.
	s.Command("skriveri:entry " + e.ID).
		AssertSuccessful().
		AssertOutputContains("address").
		AssertOutputContains("2 fields").
		AssertOutputContains("2 rows").
		AssertOutputContains("2 sets").
		AssertOutputMissing("items").
		AssertOutputContains("address:").
		// Keys come in the blueprint's order, a set's type first, as the
		// flat-file driver writes them: not sorted.
		AssertOutputContains("  street: 123 Main Street\n  city: Oslo").
		AssertOutputContains("  - actor: Mark Hamill\n    character: Luke Skywalker").
		AssertOutputContains("  - type: text\n    body: Let's talk about the show.").
		AssertOutputContains("caption: The Night Manager")

	// One row, one set: the singular.
	one := s.save(t, &content.Entry{Collection: "articles", Slug: "one", Data: map[string]any{
		"title":  "One",
		"cast":   []any{map[string]any{"actor": "Mark Hamill"}},
		"blocks": []any{map[string]any{"type": "text", "body": "Hi", "enabled": false}},
	}})
	s.Command("skriveri:entry " + one.ID).
		AssertSuccessful().
		AssertOutputContains("1 row").
		AssertOutputContains("1 set").
		AssertOutputMissing("1 rows").
		AssertOutputMissing("1 sets").
		AssertOutputContains("  - type: text\n    enabled: false\n    body: Hi")

	// --json keeps the nested values as stored.
	got := decode[map[string]any](t, s.Command("skriveri:entry "+e.ID+" --json").AssertSuccessful())
	data, _ := got["data"].(map[string]any)
	wantAddress := map[string]any{"street": "123 Main Street", "city": "Oslo"}
	wantCast := []any{
		map[string]any{"actor": "Mark Hamill", "character": "Luke Skywalker"},
		map[string]any{"actor": "Carrie Fisher"},
	}
	wantBlocks := []any{
		map[string]any{"type": "text", "body": "Let's talk about the show."},
		map[string]any{"type": "image", "caption": "The Night Manager"},
	}
	if !reflect.DeepEqual(data["address"], wantAddress) || !reflect.DeepEqual(data["cast"], wantCast) || !reflect.DeepEqual(data["blocks"], wantBlocks) {
		t.Fatalf("got %v", data)
	}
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
