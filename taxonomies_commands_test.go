package skriveri_test

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/caskstack/skriveri/content"
)

func TestTheTaxonomyCommands(t *testing.T) {
	t.Parallel()
	s := taxonomySite(t)
	day := time.Date(2024, 5, 1, 0, 0, 0, 0, time.UTC)
	first := s.tagged(t, "blog", "first", "", day, "golang", "cms")
	about := s.tagged(t, "pages", "about", "", time.Time{}, "golang", "go")
	if _, err := s.cms.SaveTerm(s.ctx(), &content.Term{Taxonomy: "tags", Slug: "go", Title: "Go"}); err != nil {
		t.Fatal(err)
	}

	// skriveri:taxonomies
	s.Command("skriveri:taxonomies").AssertSuccessful().AssertOutputContains("/tags/{slug}").AssertOutputContains("Tags")
	got := decode[[]map[string]any](t, s.Command("skriveri:taxonomies --json").AssertSuccessful())
	want := []map[string]any{{"handle": "tags", "title": "Tags", "route": "/tags/{slug}", "blueprint": "tag", "terms": float64(3)}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("skriveri:taxonomies --json = %v", got)
	}

	// skriveri:terms
	s.Command("skriveri:terms tags").AssertSuccessful().AssertOutputContains("golang").AssertOutputContains("Stored")
	terms := decode[[]map[string]any](t, s.Command("skriveri:terms tags --sort=count --desc --json").AssertSuccessful())
	if len(terms) != 3 || terms[0]["slug"] != "golang" || terms[0]["count"] != float64(2) || terms[0]["stored"] != false || terms[0]["updated_at"] != nil {
		t.Errorf("skriveri:terms --json = %v", terms)
	}
	tpage := decode[map[string]any](t, s.Command("skriveri:terms tags --limit=2 --offset=2 --with-total --json").AssertSuccessful())
	if pg, _ := tpage["pagination"].(map[string]any); pg["total"] != float64(3) || pg["offset"] != float64(2) || len(tpage["terms"].([]any)) != 1 {
		t.Errorf("terms page = %v", tpage)
	}
	s.Command("skriveri:terms tags --offset=9").AssertSuccessful().AssertErrorOutputContains("left past offset 9")
	s.Command("skriveri:terms tags --offset=-1").AssertExitCode(2)
	terms = decode[[]map[string]any](t, s.Command("skriveri:terms tags --search=GO --limit=1 --json").AssertSuccessful())
	if len(terms) != 1 || terms[0]["slug"] != "go" || terms[0]["title"] != "Go" || terms[0]["stored"] != true {
		t.Errorf("search and limit = %v", terms)
	}
	s.Command("skriveri:terms tags --search=zzz").AssertSuccessful().AssertErrorOutputContains("No terms of tags match")
	e := decode[map[string]map[string]any](t, s.Command("skriveri:terms nope --json").AssertExitCode(1))
	if e["error"]["code"] != "taxonomy_not_found" || !reflect.DeepEqual(e["error"]["taxonomies"], []any{"tags"}) {
		t.Errorf("unknown taxonomy = %v", e)
	}
	e = decode[map[string]map[string]any](t, s.Command("skriveri:terms tags --sort=date --json").AssertExitCode(2))
	if e["error"]["code"] != "invalid_arguments" || e["error"]["argument"] != "sort" {
		t.Errorf("bad sort = %v", e)
	}
	s.Command("skriveri:terms --json").AssertExitCode(2).AssertOutputContains(`"argument": "taxonomy"`)

	// skriveri:term:rename: taken, then merged, then plain.
	e = decode[map[string]map[string]any](t, s.Command("skriveri:term:rename tags golang go --json").AssertExitCode(1))
	if e["error"]["code"] != "term_exists" {
		t.Errorf("rename onto an existing term = %v", e)
	}
	renamed := decode[map[string]any](t, s.Command("skriveri:term:rename tags golang go --merge --json").AssertSuccessful())
	if !reflect.DeepEqual(renamed, map[string]any{"taxonomy": "tags", "from": "golang", "to": "go", "merged": true, "entries": float64(2)}) {
		t.Errorf("merge = %v", renamed)
	}
	s.Command("skriveri:term:rename tags go go-lang").AssertSuccessful().AssertErrorOutputContains(`Renamed term "go" of tags to "go-lang"; 2 entries changed.`)
	if e, _ := s.cms.Entry(s.ctx(), first.ID); !reflect.DeepEqual(e.Data["topics"], []string{"go-lang", "cms"}) {
		t.Errorf("first's topics = %#v", e.Data["topics"])
	}
	if e, _ := s.cms.Entry(s.ctx(), about.ID); !reflect.DeepEqual(e.Data["topics"], []string{"go-lang"}) {
		t.Errorf("about's topics = %#v", e.Data["topics"])
	}
	if _, err := os.Stat(filepath.Join(s.dir, "taxonomies", "tags", "go-lang.md")); err != nil {
		t.Errorf("the stored term didn't move: %v", err)
	}
	e = decode[map[string]map[string]any](t, s.Command("skriveri:term:rename tags missing other --json").AssertExitCode(1))
	if e["error"]["code"] != "term_not_found" {
		t.Errorf("rename of a missing term = %v", e)
	}
	e = decode[map[string]map[string]any](t, s.Command("skriveri:term:rename tags cms 'Not OK' --json").AssertExitCode(1))
	if e["error"]["code"] != "validation_failed" {
		t.Errorf("rename to an invalid slug = %v", e)
	}
	s.Command("skriveri:term:rename tags cms --json").AssertExitCode(2).AssertOutputContains(`"argument": "to"`)
}

func TestTheMakeTaxonomyCommand(t *testing.T) {
	t.Parallel()
	s := taxonomySite(t)

	s.Command("skriveri:make:taxonomy categories --route=/categories/{slug}").AssertSuccessful().AssertErrorOutputContains(`Created taxonomy "categories"`)
	data, err := os.ReadFile(filepath.Join(s.dir, "taxonomies", "categories.yaml"))
	if err != nil || string(data) != "title: Categories\nroute: /categories/{slug}\n" {
		t.Errorf("categories.yaml = %q, %v", data, err)
	}
	got := decode[map[string]any](t, s.Command("skriveri:make:taxonomy topics --title=Subjects --blueprint=tag --json").AssertSuccessful())
	if !reflect.DeepEqual(got, map[string]any{"handle": "topics", "title": "Subjects", "route": nil, "blueprint": "tag"}) {
		t.Errorf("--json = %v", got)
	}

	for cmd, code := range map[string]string{
		"skriveri:make:taxonomy tags --json":                    "exists",
		"skriveri:make:taxonomy colors --blueprint=nope --json": "invalid_config",
		"skriveri:make:taxonomy colors --route=/colors --json":  "invalid_config",
		"skriveri:make:taxonomy Bad-Handle --json":              "invalid_arguments",
		"skriveri:make:taxonomy --json":                         "invalid_arguments",
	} {
		e := decode[map[string]map[string]any](t, s.Command(cmd).AssertFailed())
		if e["error"]["code"] != code {
			t.Errorf("%s: %v, want %s", cmd, e, code)
		}
	}
	if _, err := os.Stat(filepath.Join(s.dir, "taxonomies", "colors.yaml")); !os.IsNotExist(err) {
		t.Errorf("a refused taxonomy was written: %v", err)
	}
}
