package skriveri_test

import (
	"testing"

	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri"
)

func TestStructurePanelImportsAndConflicts(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := newSite(t, driver...)
		const path = "/cp/structure"
		catalog, err := s.cms.Structure(s.ctx())
		if err != nil {
			t.Fatal(err)
		}
		asInertia(s.Client).Get(path).AssertOK().AssertInertia("Structure/Index").
			AssertProp("nav.structure", true).
			AssertProp("structure.version", catalog.Version).
			AssertProp("structure.field_types", catalog.FieldTypes)

		create := func(def obj) {
			t.Helper()
			previous := catalog.Version
			res := s.PostJSON(path, obj{"version": previous, "create": true, "definition": def}).AssertOK()
			catalog = res.JSON[*skriveri.StructureCatalog]()
			if catalog == nil || catalog.Version == "" || catalog.Version == previous {
				t.Fatal("save did not return a fresh catalog version")
			}
		}
		seo := obj{"kind": "fieldset", "handle": "seo", "title": "Search", "fields": []obj{{"type": "text", "handle": "summary", "config": obj{"max_length": 150}}}}
		create(seo)
		old := catalog.Version
		create(obj{"kind": "blueprint", "handle": "article", "title": "Article", "imports": []string{"seo"},
			"fields": []obj{{"type": "text", "handle": "title"}}})
		create(obj{"kind": "collection", "handle": "articles", "title": "Articles", "blueprint": "article"})
		create(obj{"kind": "global", "handle": "featured", "title": "Featured", "blueprint": "article"})

		seo["title"] = "Metadata"
		s.PostJSON(path, obj{"version": old, "definition": seo}).AssertStatus(409).
			AssertJSONPath("code", "structure_conflict")
		s.Get(path).AssertOK().AssertProp("structure.version", catalog.Version)
		s.PostJSON(path, obj{"version": catalog.Version, "definition": seo}).AssertOK()
		bp, err := s.cms.Blueprint(s.ctx(), "articles")
		if err != nil || len(bp.Fields) != 2 || bp.Fields[0].Handle != "summary" || bp.Fields[1].Handle != "title" {
			t.Fatalf("resolved article fields = %+v, %v", bp, err)
		}
		if got := string(jsonBody(t, bp.Fields[0].Config["max_length"])); got != "150" {
			t.Errorf("max_length = %s, want the number 150", got)
		}
	})
}

func TestStructurePanelRejectsInvalidChanges(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	const path = "/cp/structure"
	catalog, err := s.cms.Structure(s.ctx())
	if err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{
		"null", "[]", "{} {}", `{"unexpected":true}`, `{"definition":{"unexpected":true}}`,
		`{"definition":{"fields":[{"unexpected":true}]}}`,
	} {
		s.PostBody(path, "application/json", []byte(body)).AssertStatus(400)
	}
	s.PostBody(path, "text/plain", []byte("{}")).AssertStatus(415)
	s.PostJSON(path, obj{"version": catalog.Version, "create": true, "definition": obj{
		"kind": "blueprint", "handle": "bad", "title": "Bad", "imports": []string{"missing"},
	}}).AssertUnprocessable()
	s.Get(path).AssertOK().AssertProp("structure.version", catalog.Version)
}

func TestStructurePanelRequiresManagement(t *testing.T) {
	t.Parallel()
	s := panelSite(t)
	const path = "/cp/structure"
	editor := s.with("editor")
	editor.Get("/cp").AssertOK().AssertProp("nav.structure", false)
	editor.Get(path).AssertForbidden().AssertInertia("Forbidden").AssertPropMissing("structure")
	editor.PostJSON(path, obj{}).AssertForbidden().
		AssertJSONPath("code", "forbidden").AssertJSONPath("permission", skriveri.StructureAbility().String())
	s.with("super").Get(path).AssertOK().AssertInertia("Structure/Index").AssertProp("nav.structure", true)
}

func TestStructurePanelUsesConfiguredPathAndCSRF(t *testing.T) {
	t.Parallel()
	s := newSite(t, laraveltest.Env(map[string]string{"SKRIVERI_CP_PATH": "/editor"}))
	const path = "/editor/structure"
	s.Get("/cp/structure").AssertNotFound()
	page := s.Get(path).AssertOK()
	token := metaContent(t, page, "csrf-token")
	browser := asJSON(s.Client).WithHeader("Sec-Fetch-Site", "cross-site")
	catalog, err := s.cms.Structure(s.ctx())
	if err != nil {
		t.Fatal(err)
	}
	body := obj{"version": catalog.Version, "create": true, "definition": obj{
		"kind": "blueprint", "handle": "notes", "title": "Notes", "fields": []obj{{"type": "text", "handle": "title"}},
	}}
	browser.PostJSON(path, body).AssertForbidden().AssertHeader("X-CSRF-Error", "token-mismatch")
	browser.WithHeader("X-CSRF-TOKEN", token).PostJSON(path, body).AssertOK()
}
