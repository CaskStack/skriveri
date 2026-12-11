package skriveri_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/caskstack/skriveri/content"
)

// linksType is an application's own compound type: a grid of links in
// which no label is used twice.
type linksType struct{ types *content.FieldTypes }

func (linksType) Name() string                 { return "links" }
func (linksType) Shape() content.CompoundShape { return content.ShapeGrid }
func (linksType) Describe(f content.Field) string {
	return content.DescribeCompound(content.ShapeGrid, f)
}
func (t linksType) Normalize(f content.Field, v any) (any, error) {
	return t.NormalizeWith(t.types, f, v)
}
func (linksType) Schema(content.Field) map[string]any { return nil }
func (linksType) NormalizeWith(types *content.FieldTypes, f content.Field, v any) (any, error) {
	return content.NormalizeCompound(types, content.ShapeGrid, f, v)
}
func (linksType) SchemaWith(types *content.FieldTypes, f content.Field) map[string]any {
	return content.CompoundSchema(types, content.ShapeGrid, f)
}

// linksSite is a structured site whose docs have a required "links" field
// of the application's type.
func linksSite(t *testing.T) *site {
	t.Helper()
	s := structuredSiteWith(t, []content.FieldType{linksType{}})
	bp := docsBlueprint()
	bp.Fields = append(bp.Fields, content.Field{Handle: "links", Type: "links", Display: "Links", Required: true, Fields: []content.Field{
		{Handle: "label", Type: "text", Required: true},
		{Handle: "url", Type: "text"},
	}})
	if err := saveBlueprint(s, bp); err != nil {
		t.Fatal(err)
	}
	reloadStore(t, s)

	return s
}

// A compound type an application registers is described by its shape, not
// by its name: the panel's blueprint lists its fields, so the panel can
// render them.
func TestThePanelDescribesAnApplicationsCompoundType(t *testing.T) {
	t.Parallel()
	s := linksSite(t)
	asInertia(s.with("all")).Get("/cp/collections/docs/create").AssertOK().
		AssertProp("blueprint.fields.5.type", "links").
		AssertProp("blueprint.fields.5.shape", "grid").
		AssertProp("blueprint.fields.5.fields.0.handle", "label").
		AssertPropMissing("blueprint.fields.5.sets").
		// The built-in types say their shape too, and other fields none.
		AssertProp("blueprint.fields.1.shape", "group").
		AssertProp("blueprint.fields.4.shape", "replicator").
		AssertPropMissing("blueprint.fields.0.shape")
}

// The panel words a compound type's errors by its shape.
func TestThePanelWordsAnApplicationsCompoundTypeByShape(t *testing.T) {
	t.Parallel()
	s := linksSite(t)
	body := map[string]any{"slug": "bad", "status": "draft", "data": map[string]any{
		"title": "Bad",
		"cast":  []any{map[string]any{"role": "Lead"}},
		"links": []any{map[string]any{"url": "/x"}},
	}}
	asInertia(s.with("all")).WithoutRedirects().From("/cp/collections/docs/create").
		PostBody("/cp/collections/docs", "application/json", jsonBody(t, body))
	errs := asInertia(s.with("all")).Get("/cp/collections/docs/create").Prop[map[string]string]("errors")
	if errs["data.links.0.label"] != "This field is required." || errs["label.data.links.0.label"] != "Links › 1st row › Label" {
		t.Errorf("errors = %v", errs)
	}
	body["data"].(map[string]any)["links"] = []any{}
	asInertia(s.with("all")).WithoutRedirects().From("/cp/collections/docs/create").
		PostBody("/cp/collections/docs", "application/json", jsonBody(t, body))
	errs = asInertia(s.with("all")).Get("/cp/collections/docs/create").Prop[map[string]string]("errors")
	if errs["data.links"] != "Add at least one row." {
		t.Errorf("errors = %v", errs)
	}
}

// The history diffs a grid-shaped application type by row.
func TestTheHistoryDiffsAnApplicationsGridTypeByRow(t *testing.T) {
	t.Parallel()
	s := linksSite(t)
	e := s.save(t, &content.Entry{Collection: "docs", Slug: "l", Data: map[string]any{
		"title": "L", "cast": []any{map[string]any{"role": "Lead"}},
		"links": []any{map[string]any{"label": "Home", "url": "/"}},
	}})
	s.Travel(time.Minute)
	next, err := s.cms.Entry(s.ctx(), e.ID)
	if err != nil {
		t.Fatal(err)
	}
	next.Data = content.CloneData(next.Data)
	next.Data["links"] = []any{map[string]any{"label": "Home", "url": "/"}, map[string]any{"label": "About"}}
	s.save(t, next)

	list := s.revisions(t, content.EntrySubject("docs", e.ID))
	res := asJSON(s.with("all")).Get("/cp/revisions/" + list[len(list)-1].ID + "?against=current").AssertOK()
	var diff struct {
		Diff struct {
			Changes []map[string]any `json:"changes"`
		} `json:"diff"`
	}
	if err := json.Unmarshal([]byte(res.Body), &diff); err != nil {
		t.Fatal(err)
	}
	var links map[string]any
	for _, c := range diff.Diff.Changes {
		if c["field"] == "links" {
			links = c
		}
	}
	if links == nil || links["type"] != "links" {
		t.Fatalf("changes = %v", diff.Diff.Changes)
	}
	if sum := links["summary"].(map[string]any); sum["old"] != "1 row" || sum["new"] != "2 rows" {
		t.Errorf("summary = %v", sum)
	}
	row := links["children"].([]any)[0].(map[string]any)
	if row["type"] != "row" || row["change"] != "added" || row["position"] != float64(1) {
		t.Errorf("row = %v", row)
	}
}
