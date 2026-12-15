package skriveri_test

import (
	"encoding/json"
	"maps"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"github.com/caskstack/skriveri"
	"github.com/caskstack/skriveri/content"
)

// structuredRoles are the roles of the structured fields' tests: editor
// edits docs and sees the contact form only; all may do everything.
var structuredRoles = fakeRoles{
	"editor": {"edit docs entries", "edit settings globals", "edit tags taxonomies", "view contact submissions"},
	"all":    {"super"},
}

// docsBlueprint is a blueprint with all three compound types, relationship
// fields at every depth, and compound fields inside compound fields.
func docsBlueprint() *content.Blueprint {
	return &content.Blueprint{Handle: "docs", Title: "Doc", Fields: []content.Field{
		{Handle: "title", Type: "text", Required: true},
		{Handle: "seo", Type: content.GroupFieldType, Display: "SEO", Instructions: "For search engines.", Fields: []content.Field{
			{Handle: "description", Type: "text", Config: map[string]any{"max_length": 20}},
			{Handle: "indexed", Type: "toggle"},
			{Handle: "updated_on", Type: "date"},
			{Handle: "updated_at", Type: "date", Config: map[string]any{"time": true}},
		}},
		{Handle: "address", Type: content.GroupFieldType, Fields: []content.Field{
			{Handle: "city", Type: "text", Required: true},
			{Handle: "contact", Type: "entries", Config: map[string]any{"collection": "docs"}},
			{Handle: "visits", Type: content.GridFieldType, Display: "Visits", Fields: []content.Field{
				{Handle: "when", Type: "date", Config: map[string]any{"time": true}},
				{Handle: "tag", Type: content.TermsFieldType, Config: map[string]any{"taxonomy": "tags"}},
				{Handle: "count", Type: "integer"},
			}},
		}},
		{Handle: "cast", Type: content.GridFieldType, Display: "Cast", Config: map[string]any{"min_rows": 1, "max_rows": 3}, Fields: []content.Field{
			{Handle: "actor", Type: "entries"},
			{Handle: "role", Type: "text", Required: true},
			{Handle: "since", Type: "date"},
			{Handle: "topics", Type: content.TermsFieldType, Config: map[string]any{"taxonomy": "tags"}},
		}},
		{Handle: "blocks", Type: content.ReplicatorFieldType, Display: "Blocks", Config: map[string]any{"max_sets": 4}, Sets: []content.FieldSet{
			{Handle: "text", Fields: []content.Field{{Handle: "body", Type: "markdown", Required: true}}},
			{Handle: "image", Display: "Image", Instructions: "A picture.", Fields: []content.Field{
				{Handle: "photo", Type: "assets", Config: map[string]any{"max_items": 2}},
				{Handle: "caption", Type: "text", Required: true},
				{Handle: "taken", Type: "date"},
				{Handle: "signup", Type: "form"},
			}},
			{Handle: "quote", Fields: []content.Field{
				{Handle: "cite", Type: "text"},
				{Handle: "people", Type: content.GridFieldType, Fields: []content.Field{
					{Handle: "person", Type: "entries", Config: map[string]any{"collection": "docs"}},
					{Handle: "born", Type: "date"},
				}},
			}},
		}},
	}}
}

// settingsBlueprint is a global set's blueprint with a group holding a
// relationship field and a grid.
func settingsBlueprint() *content.Blueprint {
	return &content.Blueprint{Handle: "settings", Fields: []content.Field{
		{Handle: "social", Type: content.GroupFieldType, Fields: []content.Field{
			{Handle: "handle", Type: "text", Required: true},
			{Handle: "pinned", Type: "entries", Config: map[string]any{"collection": "docs"}},
		}},
		{Handle: "links", Type: content.GridFieldType, Fields: []content.Field{
			{Handle: "label", Type: "text", Required: true},
			{Handle: "page", Type: "entries", Config: map[string]any{"collection": "docs"}},
		}},
	}}
}

// structuredSite is a site with the docs collection (revisions on), the
// settings global set, the tags taxonomy whose terms have a group, the
// contact and survey forms, and structuredRoles.
func structuredSite(t *testing.T, driver ...laraveltest.Option) *site {
	t.Helper()

	return structuredSiteWith(t, nil, driver...)
}

// structuredSiteWith is structuredSite with application field types.
func structuredSiteWith(t *testing.T, types []content.FieldType, driver ...laraveltest.Option) *site {
	t.Helper()
	dir := t.TempDir()
	writeConfig(t, dir)
	tag := &content.Blueprint{Handle: "tag", Fields: []content.Field{
		{Handle: "summary", Type: "textarea"},
		{Handle: "meta", Type: content.GroupFieldType, Fields: []content.Field{
			{Handle: "color", Type: "text", Required: true, Config: map[string]any{"max_length": 7}},
			{Handle: "since", Type: "date"},
		}},
	}}
	for _, bp := range []*content.Blueprint{docsBlueprint(), settingsBlueprint(), tag} {
		if err := content.SaveBlueprint(filepath.Join(dir, "blueprints", bp.Handle+".yaml"), bp); err != nil {
			t.Fatal(err)
		}
	}
	writeFile(t, dir, "collections/docs.yaml", "title: Docs\nrevisions: true\n")
	writeFile(t, dir, "globals/settings.yaml", "title: Settings\n")
	writeFile(t, dir, "taxonomies/tags.yaml", "title: Tags\nblueprint: tag\n")
	writeFile(t, dir, "forms/contact.yaml", strings.Replace(contactYAML, "connections:\n  fake:\n    - {id: conn1, label: main}\n", "", 1))
	writeFile(t, dir, "forms/survey.yaml", surveyYAML)

	cms := skriveri.New(func(cfg *skriveri.Config) {
		cfg.FieldTypes = types
		cfg.User = func(r *web.Request) (skriveri.User, error) {
			return skriveri.User{ID: "u1", Name: "Ada"}, nil
		}
	})
	fx := &fakeExtension{roles: structuredRoles}
	cms.Extend(fx)
	t.Cleanup(func() { _ = cms.Close() })
	client := laraveltest.New(t, laravel.Options{
		Packages: []laravel.Package{cms, fx},
		Views:    siteViews(),
		Routes: laravel.Routes{Web: func(route *routing.Router, _ *config.Config) {
			cms.Routes(route)
		}},
	}, append([]laraveltest.Option{local, laraveltest.FakeDisk("public"), laraveltest.Env(map[string]string{
		"SKRIVERI_CONTENT_PATH":   dir,
		"SKRIVERI_WATCH":          "false",
		"SKRIVERI_REVISIONS_PATH": filepath.Join(t.TempDir(), "revisions"),
	})}, driver...)...)

	return &site{Client: client, cms: cms, dir: dir}
}

// structuredDoc saves a docs entry with every compound field filled, and
// the two entries it links to. It returns the entry, and the others' IDs.
func structuredDoc(t *testing.T, s *site) (doc *content.Entry, a, b string) {
	t.Helper()
	a = s.save(t, &content.Entry{Collection: "docs", Slug: "ann", Data: map[string]any{"title": "Ann"}}).ID
	b = s.save(t, &content.Entry{Collection: "docs", Slug: "bob", Data: map[string]any{"title": "Bob"}}).ID
	doc = s.save(t, &content.Entry{Collection: "docs", Slug: "hello", Data: map[string]any{
		"title": "Hello",
		"seo":   map[string]any{"description": "short", "indexed": true, "updated_on": "2024-05-01", "updated_at": "2024-05-01T14:30:00+02:00"},
		"address": map[string]any{"city": "Oslo", "contact": []any{a}, "visits": []any{
			map[string]any{"when": "2024-05-01T10:00:00Z", "tag": []any{"go"}, "count": 3},
			map[string]any{"tag": []any{"zig"}},
		}},
		"cast": []any{
			map[string]any{"actor": []any{a}, "role": "Lead", "since": "2020-01-02", "topics": []any{"go"}},
			map[string]any{"actor": []any{b}, "role": "Support", "topics": []any{"go", "laravel"}},
		},
		"blocks": []any{
			map[string]any{"type": "text", "body": "Hi"},
			map[string]any{"type": "image", "photo": []any{"a.png"}, "caption": "Cap", "taken": "2024-02-03", "signup": "contact"},
			map[string]any{"type": "quote", "cite": "X", "enabled": false, "people": []any{map[string]any{"person": []any{b}, "born": "1990-01-01"}}},
			map[string]any{"type": "image", "photo": []any{"b.png"}, "caption": "Other", "signup": "survey"},
		},
	}})

	return doc, a, b
}

func TestTheBlueprintDescribesCompoundFieldsAtEveryDepth(t *testing.T) {
	t.Parallel()
	s := structuredSite(t)
	page := asInertia(s.with("all")).Get("/cp/collections/docs/create").AssertOK().
		// A top-level field is as it was.
		AssertProp("blueprint.fields.0", map[string]any{"handle": "title", "type": "text", "display": "Title", "instructions": "", "required": true, "config": map[string]any{}}).
		// A group has fields.
		AssertProp("blueprint.fields.1.type", "group").
		AssertProp("blueprint.fields.1.display", "SEO").
		AssertProp("blueprint.fields.1.instructions", "For search engines.").
		AssertProp("blueprint.fields.1.fields.0", map[string]any{"handle": "description", "type": "text", "display": "Description", "instructions": "", "required": false, "config": map[string]any{"max_length": 20}}).
		AssertPropMissing("blueprint.fields.1.sets").
		AssertPropMissing("blueprint.fields.0.fields").
		// Children are patched as top-level fields are: an entries field
		// without a collection picks from the collection shown; nested too.
		AssertProp("blueprint.fields.2.fields.1.config.collection", "docs").
		AssertProp("blueprint.fields.2.fields.2.type", "grid").
		AssertProp("blueprint.fields.2.fields.2.fields.1.config.taxonomy", "tags").
		// A grid has fields and its limits in config.
		AssertProp("blueprint.fields.3.config", map[string]any{"min_rows": 1, "max_rows": 3}).
		AssertProp("blueprint.fields.3.fields.0.config.collection", "docs").
		// A replicator has sets, each with fields; a set's display is its
		// handle made readable when it has none.
		AssertProp("blueprint.fields.4.config.max_sets", 4).
		AssertProp("blueprint.fields.4.sets.0.handle", "text").
		AssertProp("blueprint.fields.4.sets.0.display", "Text").
		AssertProp("blueprint.fields.4.sets.1.display", "Image").
		AssertProp("blueprint.fields.4.sets.1.instructions", "A picture.").
		AssertProp("blueprint.fields.4.sets.1.fields.3.type", "form").
		AssertProp("blueprint.fields.4.sets.2.fields.1.type", "grid").
		AssertProp("blueprint.fields.4.sets.2.fields.1.fields.0.config.collection", "docs").
		AssertPropMissing("blueprint.fields.4.fields")
	_ = page
}

func TestTheDataFormatsNestedDatesAsTopLevelOnes(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := structuredSite(t, driver...)
		doc, _, _ := structuredDoc(t, s)
		asInertia(s.with("all")).Get("/cp/collections/docs/"+doc.ID).AssertOK().
			AssertProp("entry.data.seo.updated_on", "2024-05-01").
			AssertProp("entry.data.seo.updated_at", "2024-05-01T12:30:00Z").
			AssertProp("entry.data.seo.indexed", true).
			AssertProp("entry.data.address.visits.0.when", "2024-05-01T10:00:00Z").
			AssertProp("entry.data.address.visits.0.count", 3).
			AssertProp("entry.data.cast.0.since", "2020-01-02").
			AssertProp("entry.data.blocks.1.taken", "2024-02-03").
			AssertProp("entry.data.blocks.2.enabled", false).
			AssertProp("entry.data.blocks.2.people.0.born", "1990-01-01")
	})
}

func TestTheDataOfACompoundEntryPostsBackAsNoChange(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := structuredSite(t, driver...)
		doc, _, _ := structuredDoc(t, s)
		before, err := s.cms.Entry(s.ctx(), doc.ID)
		if err != nil {
			t.Fatal(err)
		}
		s.Travel(time.Hour)
		edit := "/cp/collections/docs/" + doc.ID
		page := asInertia(s.with("all")).Get(edit).AssertOK()
		asInertia(s.with("all")).WithoutRedirects().From(edit).
			PutBody(edit, "application/json", jsonBody(t, versioned(page.Prop[string]("live_version"), payload("hello", "published", nil, page.Prop[map[string]any]("entry.data"))))).
			AssertRedirect(edit)
		again, err := s.cms.Entry(s.ctx(), doc.ID)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(again.Data, before.Data) || !again.UpdatedAt.Equal(before.UpdatedAt) {
			t.Fatalf("a round trip changed the entry:\n%#v\n%#v", before.Data, again.Data)
		}
		if n := len(s.revisions(t, content.EntrySubject("docs", doc.ID))); n != 1 {
			t.Errorf("an unchanged save made a revision: %d revisions", n)
		}
	})
}

func TestOptionsOfNestedFieldsAreKeyedByDefinitionPath(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := structuredSite(t, driver...)
		doc, a, b := structuredDoc(t, s)
		if _, err := s.cms.SaveTerm(s.ctx(), &content.Term{Taxonomy: "tags", Slug: "go", Title: "Go lang"}); err != nil {
			t.Fatal(err)
		}
		page := asInertia(s.with("all")).Get("/cp/collections/docs/" + doc.ID).AssertOK()

		entries := page.Prop[map[string]map[string]any]("options.entries")
		for _, path := range []string{"address.contact", "cast.actor", "blocks.quote.people.person"} {
			if _, ok := entries[path]; !ok {
				t.Errorf("options.entries has no %q: %v", path, slices.Sorted(maps.Keys(entries)))
			}
		}
		if len(entries) != 3 {
			t.Errorf("options.entries has %d keys, want 3: %v", len(entries), slices.Sorted(maps.Keys(entries)))
		}
		selected := func(path string) []string {
			sel, _ := entries[path]["selected"].(map[string]any)
			return slices.Sorted(maps.Keys(sel))
		}
		// The selected entries of a nested field are those of every row.
		if got, want := selected("cast.actor"), slices.Sorted(slices.Values([]string{a, b})); !slices.Equal(got, want) {
			t.Errorf("cast.actor selected = %v, want %v", got, want)
		}
		if got := selected("address.contact"); !slices.Equal(got, []string{a}) {
			t.Errorf("address.contact selected = %v, want [%s]", got, a)
		}
		if got := selected("blocks.quote.people.person"); !slices.Equal(got, []string{b}) {
			t.Errorf("blocks.quote.people.person selected = %v, want [%s]", got, b)
		}
		first := entries["cast.actor"]["selected"].(map[string]any)[a].(map[string]any)
		if first["title"] != "Ann" || first["slug"] != "ann" {
			t.Errorf("selected = %v", first)
		}

		terms := page.Prop[map[string]map[string]any]("options.terms")
		if len(terms) != 2 {
			t.Errorf("options.terms = %v, want cast.topics and address.visits.tag", terms)
		}
		slugs := func(path string) []string {
			sel, _ := terms[path]["selected"].(map[string]any)
			return slices.Sorted(maps.Keys(sel))
		}
		if got := slugs("cast.topics"); !slices.Equal(got, []string{"go", "laravel"}) {
			t.Errorf("cast.topics selected = %v", got)
		}
		if got := slugs("address.visits.tag"); !slices.Equal(got, []string{"go", "zig"}) {
			t.Errorf("address.visits.tag selected = %v", got)
		}
		if terms["cast.topics"]["selected"].(map[string]any)["go"].(map[string]any)["title"] != "Go lang" {
			t.Errorf("a stored term's title is not shown: %v", terms["cast.topics"])
		}
		if terms["cast.topics"]["taxonomy"].(map[string]any)["access"] != "ok" {
			t.Errorf("taxonomy = %v", terms["cast.topics"]["taxonomy"])
		}

		// A top-level handle is its own definition path, and a form
		// field in a set is keyed by its path.
		forms := page.Prop[map[string]map[string]any]("options.forms")
		if len(forms) != 1 || forms["blocks.image.signup"] == nil {
			t.Fatalf("options.forms = %v", forms)
		}
		known := forms["blocks.image.signup"]["known"].(map[string]any)
		if len(known) != 2 || known["contact"].(map[string]any)["access"] != "ok" || known["survey"].(map[string]any)["title"] != "Survey" {
			t.Errorf("known = %v", known)
		}
		if forms["blocks.image.signup"]["selected"] != nil {
			t.Errorf("selected = %v, want null for a nested field", forms["blocks.image.signup"]["selected"])
		}

		// A new entry has the options of every field and no selection.
		blank := asInertia(s.with("all")).Get("/cp/collections/docs/create").AssertOK()
		if got := blank.Prop[map[string]map[string]any]("options.entries"); len(got) != 3 || len(got["cast.actor"]["selected"].(map[string]any)) != 0 {
			t.Errorf("new entry options.entries = %v", got)
		}
		if got := blank.Prop[map[string]map[string]any]("options.forms")["blocks.image.signup"]["known"]; len(got.(map[string]any)) != 0 {
			t.Errorf("new entry known = %v", got)
		}
	})
}

func TestOptionsOfNestedFieldsFollowThePermissionsOfTopLevelOnes(t *testing.T) {
	t.Parallel()
	s := structuredSite(t)
	doc, _, _ := structuredDoc(t, s)
	// The editor sees the contact form only: the survey form a block holds
	// is not offered, and is marked.
	forms := asInertia(s.with("editor")).Get("/cp/collections/docs/" + doc.ID).AssertOK().
		Prop[map[string]map[string]any]("options.forms")
	signup := forms["blocks.image.signup"]
	choices, _ := json.Marshal(signup["choices"])
	if string(choices) != `[{"handle":"contact","title":"Contact"}]` {
		t.Errorf("choices = %s", choices)
	}
	known := signup["known"].(map[string]any)
	if known["contact"].(map[string]any)["access"] != "ok" || known["contact"].(map[string]any)["configure"] != false {
		t.Errorf("contact = %v", known["contact"])
	}
	if got := known["survey"].(map[string]any); got["access"] != "forbidden" || got["title"] != "Survey" {
		t.Errorf("survey = %v", got)
	}
}

func TestAFailedSaveReportsEveryNestedErrorWithItsLabel(t *testing.T) {
	t.Parallel()
	s := structuredSite(t)
	_, a, _ := structuredDoc(t, s)
	body := map[string]any{"slug": "bad", "status": "draft", "date": nil, "data": map[string]any{
		"title": "Bad",
		"seo":   map[string]any{"description": "this description is much too long"},
		"cast": []any{
			map[string]any{"actor": []any{a}},
			map[string]any{"role": "Ok"}, map[string]any{"role": "Ok"}, map[string]any{"role": "Ok"},
		},
		"blocks": []any{
			map[string]any{"type": "text", "body": "fine"},
			map[string]any{"type": "image", "photo": []any{"a.png"}},
			map[string]any{"type": "gallery"},
			map[string]any{"type": "quote", "people": []any{map[string]any{"born": "never"}}},
		},
		"address": map[string]any{"visits": []any{map[string]any{"count": "many"}}},
	}}
	asInertia(s.with("all")).WithoutRedirects().From("/cp/collections/docs/create").
		PostBody("/cp/collections/docs", "application/json", jsonBody(t, body)).
		AssertRedirectBackWithErrors("data.seo.description", "data.cast", "data.cast.0.role", "data.blocks.1.caption", "data.blocks.2.type", "data.blocks.3.people.0.born", "data.address.city", "data.address.visits.0.count")
	errs := asInertia(s.with("all")).Get("/cp/collections/docs/create").AssertOK().Prop[map[string]string]("errors")

	want := map[string]string{
		"data.seo.description":              "Must be 20 characters or fewer.",
		"data.cast":                         "Use 3 rows or fewer.",
		"data.cast.0.role":                  "This field is required.",
		"data.blocks.1.caption":             "This field is required.",
		"data.blocks.2.type":                "Choose one of the blocks: Text, Image, Quote.",
		"data.blocks.3.people.0.born":       "Enter a valid date, without a time of day.",
		"data.address.city":                 "This field is required.",
		"data.address.visits.0.count":       "Must be a whole number.",
		"label.data.seo.description":        "SEO › Description",
		"label.data.cast.0.role":            "Cast › 1st row › Role",
		"label.data.blocks.1.caption":       "Blocks › 2nd block (Image) › Caption",
		"label.data.blocks.2.type":          "Blocks › 3rd block › Type",
		"label.data.blocks.3.people.0.born": "Blocks › 4th block (Quote) › People › 1st row › Born",
		"label.data.address.city":           "Address › City",
		"label.data.address.visits.0.count": "Address › Visits › 1st row › Count",
	}
	if !reflect.DeepEqual(errs, want) {
		t.Errorf("errors differ:\n got %v\nwant %v", errs, want)
	}
	// The same errors reach a JSON client, every message.
	asJSON(s.with("all")).PostBody("/cp/collections/docs", "application/json", jsonBody(t, body)).AssertStatus(422)
}

func TestRequiredAndLimitedCompoundFieldsAreWordedForPeople(t *testing.T) {
	t.Parallel()
	s := structuredSite(t)
	bp := docsBlueprint()
	bp.Fields[3].Required = true
	bp.Fields[4].Required = true
	bp.Fields[4].Config["max_sets"] = 1
	bp.Fields[1].Required = true
	if err := saveBlueprint(s, bp); err != nil {
		t.Fatal(err)
	}
	reloadStore(t, s)
	body := map[string]any{"slug": "bad", "status": "draft", "data": map[string]any{
		"title":  "Bad",
		"blocks": []any{map[string]any{"type": "text", "body": "a"}, map[string]any{"type": "text", "body": "b"}},
	}}
	asInertia(s.with("all")).WithoutRedirects().From("/cp/collections/docs/create").
		PostBody("/cp/collections/docs", "application/json", jsonBody(t, body))
	errs := asInertia(s.with("all")).Get("/cp/collections/docs/create").Prop[map[string]string]("errors")
	for key, want := range map[string]string{
		"data.seo":    "Fill in at least one field in this group.",
		"data.cast":   "Add at least one row.",
		"data.blocks": "Use 1 block or fewer.",
	} {
		if errs[key] != want {
			t.Errorf("errors[%s] = %q, want %q", key, errs[key], want)
		}
	}
	// Label keys are only for nested values.
	for key := range errs {
		if strings.HasPrefix(key, "label.") {
			t.Errorf("unexpected %s", key)
		}
	}
}

func TestAGlobalSetKeysNestedErrorsByValuePath(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := structuredSite(t, driver...)
		doc, a, _ := structuredDoc(t, s)
		if _, err := s.cms.SaveGlobal(s.ctx(), "settings", map[string]any{
			"social": map[string]any{"handle": "ada", "pinned": []any{a}},
			"links":  []any{map[string]any{"label": "Home", "page": []any{doc.ID}}, map[string]any{"label": "About", "page": []any{a}}},
		}); err != nil {
			t.Fatal(err)
		}
		page := asInertia(s.with("all")).Get("/cp/globals/settings").AssertOK().
			AssertProp("blueprint.fields.0.fields.1.config.collection", "docs").
			AssertProp("values.links.1.label", "About")
		entries := page.Prop[map[string]map[string]any]("options.entries")
		if got := slices.Sorted(maps.Keys(entries["links.page"]["selected"].(map[string]any))); !slices.Equal(got, slices.Sorted(slices.Values([]string{doc.ID, a}))) {
			t.Errorf("links.page selected = %v", got)
		}
		if _, ok := entries["social.pinned"]; !ok {
			t.Errorf("options.entries = %v", entries)
		}

		asInertia(s.with("all")).WithoutRedirects().From("/cp/globals/settings").
			PutBody("/cp/globals/settings", "application/json", jsonBody(t, map[string]any{"version": page.Prop[string]("live_version"), "data": map[string]any{
				"social": map[string]any{"pinned": []any{a}},
				"links":  []any{map[string]any{"page": []any{a}}},
			}})).
			AssertRedirectBackWithErrors("data.social.handle", "data.links.0.label")
		errs := asInertia(s.with("all")).Get("/cp/globals/settings").Prop[map[string]string]("errors")
		if errs["data.links.0.label"] != "This field is required." || errs["label.data.links.0.label"] != "Links › 1st row › Label" ||
			errs["label.data.social.handle"] != "Social › Handle" {
			t.Errorf("errors = %v", errs)
		}
	})
}

func TestATermKeysNestedErrorsByValuePath(t *testing.T) {
	t.Parallel()
	s := structuredSite(t)
	super := asInertia(s.with("all"))
	super.Get("/cp/taxonomies/tags/terms/create").AssertOK().
		AssertProp("blueprint.fields.1.type", "group").
		AssertProp("blueprint.fields.1.fields.0.config", map[string]any{"max_length": 7})
	super.WithoutRedirects().From("/cp/taxonomies/tags/terms/create").
		PostBody("/cp/taxonomies/tags", "application/json", jsonBody(t, map[string]any{"slug": "go", "title": "Go", "data": map[string]any{"meta": map[string]any{"color": "too long a colour", "since": "soon"}}})).
		AssertRedirectBackWithErrors("data.meta.color", "data.meta.since")
	errs := super.Get("/cp/taxonomies/tags/terms/create").Prop[map[string]string]("errors")
	if errs["data.meta.color"] != "Must be 7 characters or fewer." || errs["label.data.meta.color"] != "Meta › Color" || errs["data.meta.since"] != "Enter a valid date, without a time of day." {
		t.Errorf("errors = %v", errs)
	}

	// A saved term shows nested dates as the panel does.
	if _, err := s.cms.SaveTerm(s.ctx(), &content.Term{Taxonomy: "tags", Slug: "go", Title: "Go", Data: map[string]any{"meta": map[string]any{"color": "red", "since": "2024-05-01"}}}); err != nil {
		t.Fatal(err)
	}
	super.Get("/cp/taxonomies/tags/go").AssertOK().AssertProp("term.data.meta.since", "2024-05-01")
}

func TestTheHistoryPresentsNestedChanges(t *testing.T) {
	t.Parallel()
	s := structuredSite(t)
	doc, a, b := structuredDoc(t, s)
	next, err := s.cms.Entry(s.ctx(), doc.ID)
	if err != nil {
		t.Fatal(err)
	}
	s.Travel(time.Minute)
	data := content.CloneData(next.Data)
	data["seo"] = map[string]any{"description": "changed", "indexed": true, "updated_on": "2024-06-02", "updated_at": "2024-05-01T14:30:00+02:00"}
	data["cast"] = []any{
		map[string]any{"actor": []any{a}, "role": "Star", "since": "2020-01-02", "topics": []any{"go"}},
		map[string]any{"actor": []any{b}, "role": "Support", "topics": []any{"go", "laravel"}},
		map[string]any{"role": "New"},
	}
	data["blocks"] = []any{
		map[string]any{"type": "text", "body": "Hi"},
		map[string]any{"type": "image", "photo": []any{"a.png"}, "caption": "Cap", "taken": "2024-03-04", "signup": "contact"},
	}
	next.Data = data
	s.save(t, next)

	list := s.revisions(t, content.EntrySubject("docs", doc.ID))
	if len(list) != 2 {
		t.Fatalf("revisions = %d", len(list))
	}
	res := asJSON(s.with("all")).Get("/cp/revisions/" + list[1].ID + "?against=current").AssertOK()
	var diff struct {
		Diff struct {
			Changes []map[string]any `json:"changes"`
		} `json:"diff"`
	}
	if err := json.Unmarshal([]byte(res.Body), &diff); err != nil {
		t.Fatal(err)
	}
	changes := diff.Diff.Changes
	byField := map[string]map[string]any{}
	for _, c := range changes {
		byField[c["field"].(string)] = c
	}
	if len(byField) != 3 {
		t.Fatalf("changes = %v", changes)
	}

	// A group: its fields' changes, dates as the panel writes them.
	seo := byField["seo"]
	if seo["type"] != "group" || seo["label"] != "SEO" || seo["change"] != "changed" {
		t.Errorf("seo = %v", seo)
	}
	kids := seo["children"].([]any)
	if len(kids) != 2 {
		t.Fatalf("seo children = %v", kids)
	}
	if k := kids[0].(map[string]any); k["field"] != "seo.description" || k["label"] != "Description" || k["path_label"] != "SEO › Description" || k["old"] != "short" || k["new"] != "changed" || k["type"] != "text" {
		t.Errorf("seo.description = %v", k)
	}
	if k := kids[1].(map[string]any); k["field"] != "seo.updated_on" || k["old"] != "2024-05-01" || k["new"] != "2024-06-02" || k["type"] != "date" {
		t.Errorf("seo.updated_on = %v", k)
	}
	if got := seo["summary"].(map[string]any); got["old"] != "4 fields" || got["new"] != "4 fields" {
		t.Errorf("seo summary = %v", got)
	}

	// A grid: a row changed in place, a row added.
	cast := byField["cast"]
	if cast["type"] != "grid" || cast["summary"].(map[string]any)["new"] != "3 rows" || cast["summary"].(map[string]any)["old"] != "2 rows" {
		t.Errorf("cast = %v", cast)
	}
	rows := cast["children"].([]any)
	if len(rows) != 2 {
		t.Fatalf("cast children = %v", rows)
	}
	row0 := rows[0].(map[string]any)
	if row0["type"] != "row" || row0["position"] != float64(0) || row0["label"] != "1st row" || row0["field"] != "cast.0" || row0["change"] != "changed" || row0["path_label"] != "Cast › 1st row" {
		t.Errorf("row 0 = %v", row0)
	}
	if row0["old"].(map[string]any)["since"] != "2020-01-02" {
		t.Errorf("row 0 old = %v", row0["old"])
	}
	role := row0["children"].([]any)[0].(map[string]any)
	if role["field"] != "cast.0.role" || role["label"] != "Role" || role["path_label"] != "Cast › 1st row › Role" || role["old"] != "Lead" || role["new"] != "Star" {
		t.Errorf("cast.0.role = %v", role)
	}
	row2 := rows[1].(map[string]any)
	if row2["change"] != "added" || row2["position"] != float64(2) || row2["old"] != nil || row2["new"].(map[string]any)["role"] != "New" || row2["children"] != nil {
		t.Errorf("row 2 = %v", row2)
	}

	// A replicator: sets removed, and a set changed in place.
	blocks := byField["blocks"]
	if blocks["type"] != "replicator" || blocks["summary"].(map[string]any)["old"] != "4 sets" {
		t.Errorf("blocks = %v", blocks)
	}
	sets := blocks["children"].([]any)
	if len(sets) != 3 {
		t.Fatalf("blocks children = %v", sets)
	}
	image := sets[0].(map[string]any)
	if image["type"] != "set" || image["label"] != "2nd set (Image)" || image["change"] != "changed" ||
		!reflect.DeepEqual(image["set"], map[string]any{"handle": "image", "display": "Image"}) {
		t.Errorf("image set = %v", image)
	}
	taken := image["children"].([]any)[0].(map[string]any)
	if taken["field"] != "blocks.1.taken" || taken["old"] != "2024-02-03" || taken["new"] != "2024-03-04" || taken["path_label"] != "Blocks › 2nd set (Image) › Taken" {
		t.Errorf("taken = %v", taken)
	}
	quote := sets[1].(map[string]any)
	if quote["change"] != "removed" || quote["label"] != "3rd set (Quote)" || quote["new"] != nil ||
		quote["old"].(map[string]any)["people"].([]any)[0].(map[string]any)["born"] != "1990-01-01" {
		t.Errorf("quote set = %v", quote)
	}
}
