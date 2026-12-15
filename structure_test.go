package skriveri_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri"
	"github.com/caskstack/skriveri/content"
)

func TestStructureProtectsImportedValues(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := newSite(t, driver...)
		ctx := s.ctx()
		cat, err := s.cms.Structure(ctx)
		if err != nil {
			t.Fatal(err)
		}
		change := func(d skriveri.StructureDefinition, create bool, want string) {
			t.Helper()
			res, err := s.cms.SaveStructure(ctx, skriveri.StructureChange{Definition: d, Create: create, Version: cat.Version})
			if want != "" {
				var problem *skriveri.StructureError
				if !errors.As(err, &problem) || !strings.Contains(problem.Error(), want) {
					t.Fatalf("want %q, got %v", want, err)
				}
				current, err := s.cms.Structure(ctx)
				if err != nil || cat.Version != current.Version {
					t.Fatalf("invalid change modified catalog: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			cat = res
		}
		shared := skriveri.StructureDefinition{Kind: "fieldset", Handle: "common", Fields: []skriveri.StructureField{{Handle: "summary", Type: "text"}}}
		change(shared, true, "")
		bp := skriveri.StructureDefinition{Kind: "blueprint", Handle: "article", Imports: []string{"common"}}
		change(bp, true, "")
		col := skriveri.StructureDefinition{Kind: "collection", Handle: "news", Blueprint: "article", Route: "/news/{slug}"}
		change(col, true, "")
		g := skriveri.StructureDefinition{Kind: "global", Handle: "header", Blueprint: "article"}
		change(g, true, "")
		if _, err := s.cms.SaveGlobal(ctx, "header", obj{"summary": "Site headline"}); err != nil {
			t.Fatal(err)
		}
		shared.Fields[0].Handle = "renamed"
		change(shared, false, "global header")
		shared.Fields[0].Handle = "summary"
		s.save(t, &content.Entry{Collection: "news", Slug: "example", Data: obj{"summary": "A headline for this article"}})
		shared.Fields[0].Config = obj{"max_length": 14}
		change(shared, false, "entry news/example")
		shared.Fields[0].Config = nil
		shared.Fields[0].Display = "Summary"
		change(shared, false, "")
		bp.Fields = append(bp.Fields, skriveri.StructureField{Handle: "summary", Type: "integer"})
		change(bp, false, "more than once")
		col.Route = "/blog/{slug}"
		change(col, false, "already belongs")
		col.Route = "/news/{slug}"
		col.Blueprint = "page"
		change(col, false, "entry news/example")
		g.Blueprint = "missing"
		change(g, false, "create blueprint")
		actual, err := s.cms.Blueprint(ctx, "news")
		if err != nil || len(actual.Fields) != 1 || actual.Fields[0].Display != "Summary" {
			t.Fatalf("expanded fields = %+v: %v", actual, err)
		}
	})
}

func TestStructureVersionSerializesSimultaneousSaves(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ctx := s.ctx()
	cat, err := s.cms.Structure(ctx)
	if err != nil {
		t.Fatal(err)
	}
	errs := make(chan error, 2)
	for _, handle := range []string{"a", "b"} {
		go func() {
			_, err := s.cms.SaveStructure(ctx, skriveri.StructureChange{Version: cat.Version, Create: true, Definition: skriveri.StructureDefinition{Kind: "blueprint", Handle: handle}})
			errs <- err
		}()
	}
	var successes, conflicts int
	for range 2 {
		err := <-errs
		var problem *skriveri.StructureError
		if err == nil {
			successes++
		} else if errors.As(err, &problem) && problem.Code == "structure_conflict" {
			conflicts++
		} else {
			t.Fatal(err)
		}
	}
	if successes != 1 || conflicts != 1 {
		t.Fatalf("successes %d conflicts %d", successes, conflicts)
	}
}

func TestStructureKeepsNestedOptions(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	cat, err := s.cms.Structure(s.ctx())
	if err != nil {
		t.Fatal(err)
	}
	var def skriveri.StructureDefinition
	if err := json.Unmarshal([]byte(`{"kind":"blueprint","handle":"blocks","fields":[{"handle":"body","type":"replicator","sets":[{"handle":"price","fields":[{"handle":"cost","type":"integer","config":{"max":9007199254740993}}]}]}]}`), &def); err != nil {
		t.Fatal(err)
	}
	next, err := s.cms.SaveStructure(s.ctx(), skriveri.StructureChange{Version: cat.Version, Create: true, Definition: def})
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(next)
	if err != nil || !strings.Contains(string(data), `"max":9007199254740993`) {
		t.Fatalf("nested config changed: %s %v", data, err)
	}
}

func TestStructurePreservesMarkdownBody(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := newSite(t, driver...)
		ctx := s.ctx()
		entry := s.save(t, &content.Entry{Collection: "blog", Slug: "intro", Data: obj{"title": "Opening", "content": "Preserve this paragraph."}})
		cat, err := s.cms.Structure(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range cat.Definitions {
			if d.Kind != "blueprint" || d.Handle != "blog" {
				continue
			}
			for i, f := range d.Fields {
				if f.Handle == "content" {
					d.Fields[i].Type = "text"
					_, err = s.cms.SaveStructure(ctx, skriveri.StructureChange{Version: cat.Version, Definition: d})
					if err == nil || !strings.Contains(err.Error(), "Markdown body") {
						t.Fatalf("unsafe type change: %v", err)
					}
					got, err := s.cms.Entry(ctx, entry.ID)
					if err != nil || got.Data["content"] != "Preserve this paragraph." {
						t.Fatalf("body changed: %+v %v", got, err)
					}
					return
				}
			}
		}
		t.Fatal("fixture needs Markdown content")
	})
}

func TestStructureDoesNotReplaceUnresolvedSource(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	writeFile(t, s.dir, "blueprints/missing.yaml", "imports: [unavailable]\n")
	ctx := s.ctx()
	bp := &content.Blueprint{Handle: "missing"}
	if err := s.cms.CreateCollection(ctx, &content.Collection{Handle: "missing"}, bp); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("collection overwrite: %v", err)
	}
	if err := s.cms.CreateGlobal(ctx, &content.GlobalSet{Handle: "missing"}, bp); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("global overwrite: %v", err)
	}
}

func TestStructureRouteConflictWithTaxonomy(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ctx := s.ctx()
	if err := s.cms.CreateTaxonomy(ctx, &content.Taxonomy{Handle: "topics", Route: "/topics/{slug}"}); err != nil {
		t.Fatal(err)
	}
	cat, err := s.cms.Structure(ctx)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.cms.SaveStructure(ctx, skriveri.StructureChange{Version: cat.Version, Create: true, Definition: skriveri.StructureDefinition{Kind: "collection", Handle: "articles", Blueprint: "blog", Route: "/topics/{slug}"}})
	if err == nil || !strings.Contains(err.Error(), "taxonomy") {
		t.Fatalf("duplicate route: %v", err)
	}
}
