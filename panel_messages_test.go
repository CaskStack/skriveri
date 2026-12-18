package skriveri

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/caskstack/skriveri/content"
)

func compoundBlueprint() *content.Blueprint {
	return &content.Blueprint{Handle: "p", Fields: []content.Field{
		{Handle: "cast", Type: content.GridFieldType, Config: map[string]any{"min_rows": 2, "max_rows": 3}, Fields: []content.Field{
			{Handle: "role", Type: "text", Required: true, Config: map[string]any{"max_length": 5}},
		}},
		{Handle: "blocks", Type: content.ReplicatorFieldType, Config: map[string]any{"max_sets": 2}, Sets: []content.FieldSet{
			{Handle: "text", Fields: []content.Field{{Handle: "body", Type: "markdown", Required: true}}},
			{Handle: "image", Display: "Picture", Fields: []content.Field{{Handle: "caption", Type: "text", Config: map[string]any{"max_length": 9}}}},
		}},
		{Handle: "seo", Type: content.GroupFieldType, Fields: []content.Field{{Handle: "title", Type: "text"}}},
	}}
}

func TestPanelMessagesWordTheCompoundRules(t *testing.T) {
	t.Parallel()
	bp := compoundBlueprint()
	for name, tc := range map[string]struct {
		fe   content.FieldError
		want string
	}{
		"min_rows":           {content.FieldError{Field: "cast", Rule: "min_rows", Params: map[string]any{"min": int64(2)}}, "Add at least 2 rows."},
		"max_rows":           {content.FieldError{Field: "cast", Rule: "max_rows", Params: map[string]any{"max": int64(1)}}, "Use 1 row or fewer."},
		"max_sets":           {content.FieldError{Field: "blocks", Rule: "max_sets", Params: map[string]any{"max": int64(2)}}, "Use 2 blocks or fewer."},
		"the hard cap":       {content.FieldError{Field: "blocks", Rule: "max_items", Params: map[string]any{"max": int64(500)}}, "Use 500 blocks or fewer."},
		"a required list":    {content.FieldError{Field: "cast", Rule: "required"}, "Add at least one row."},
		"a required group":   {content.FieldError{Field: "seo", Rule: "required"}, "Fill in at least one field in this group."},
		"a nested leaf":      {content.FieldError{Field: "cast.1.role", Rule: "max_length", Params: map[string]any{"max": int64(5)}}, "Must be 5 characters or fewer."},
		"a leaf in a set":    {content.FieldError{Field: "blocks.0.caption", Rule: "max_length", Params: map[string]any{"max": int64(9)}}, "Must be 9 characters or fewer."},
		"a required leaf":    {content.FieldError{Field: "cast.0.role", Rule: "required"}, "This field is required."},
		"an unknown set":     {content.FieldError{Field: "blocks.1.type", Rule: "set_type"}, "Choose one of the blocks: Text, Picture."},
		"a missing set":      {content.FieldError{Field: "blocks.1.type", Rule: "required"}, "Choose the kind of block: Text, Picture."},
		"a bad enabled":      {content.FieldError{Field: "blocks.1.enabled", Rule: "type"}, "Turn this block on or off."},
		"a row of no shape":  {content.FieldError{Field: "cast.2", Rule: "type"}, "This item can't be read. Remove it and add it again."},
		"a list of no shape": {content.FieldError{Field: "cast", Rule: "type"}, "Must be a list of rows."},
	} {
		if got := panelMessage(tc.fe, bp); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
}

// "Each item can be chosen only once." belongs to the list fields whose
// "unique" rule it was written for; another field's own message is kept.
func TestTheUniqueRuleIsWordedOnlyForListFields(t *testing.T) {
	t.Parallel()
	bp := &content.Blueprint{Handle: "p", Fields: []content.Field{
		{Handle: "tags", Type: content.TermsFieldType},
		{Handle: "links", Type: "links"},
	}}
	unique := func(field string) string {
		return panelMessage(content.FieldError{Field: field, Rule: "unique", Message: "no two rows may share a label"}, bp)
	}
	if got := unique("tags"); got != "Each item can be chosen only once." {
		t.Errorf("terms: %q", got)
	}
	if got := unique("links"); got != "No two rows may share a label." {
		t.Errorf("an application's type: %q", got)
	}
}

func TestAnErrorPathHasALabel(t *testing.T) {
	t.Parallel()
	s := errorScope{bp: compoundBlueprint(), data: map[string]any{
		"cast":   []any{map[string]any{"role": "x"}},
		"blocks": []any{map[string]any{"type": "text"}, map[string]any{"type": "image"}, map[string]any{"type": "nope"}},
	}}
	for path, want := range map[string]string{
		"cast":              "Cast",
		"cast.0.role":       "Cast › 1st row › Role",
		"cast.11.role":      "Cast › 12th row › Role",
		"blocks.1.caption":  "Blocks › 2nd block (Picture) › Caption",
		"blocks.0.body":     "Blocks › 1st block (Text) › Body",
		"blocks.2.type":     "Blocks › 3rd block › Type",
		"blocks.2.whatever": "Blocks › 3rd block › Whatever",
		"seo.title":         "Seo › Title",
		"gone.deeper":       "Gone › Deeper",
	} {
		if got := s.label(path); got != want {
			t.Errorf("label(%q) = %q, want %q", path, got, want)
		}
	}
	for n, want := range map[int]string{1: "1st", 2: "2nd", 3: "3rd", 4: "4th", 11: "11th", 12: "12th", 13: "13th", 21: "21st", 22: "22nd", 101: "101st", 111: "111th"} {
		if got := ordinal(n); got != want {
			t.Errorf("ordinal(%d) = %q, want %q", n, got, want)
		}
	}
}

func TestACompoundValueHasAShortSummary(t *testing.T) {
	t.Parallel()
	bp := compoundBlueprint()
	cast, blocks, seo := bp.Fields[0], bp.Fields[1], bp.Fields[2]
	for name, tc := range map[string]struct {
		f    content.Field
		v    any
		want string
	}{
		"rows":          {cast, []any{map[string]any{"role": "a"}, map[string]any{"role": "b"}, map[string]any{"role": "c"}}, "3 rows"},
		"one row":       {cast, []map[string]any{{"role": "a"}}, "1 row"},
		"sets":          {blocks, []any{map[string]any{"type": "text"}, map[string]any{"type": "image"}}, "2 sets"},
		"fields":        {seo, map[string]any{"title": "x", "other": ""}, "1 field"},
		"an empty list": {blocks, []any{}, "0 sets"},
		"a wrong shape": {cast, "oops", "0 rows"},
		"a group's":     {seo, 7, "0 fields"},
	} {
		if got := fieldSummary(nil, tc.f, tc.v); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
}

func TestDataJSONDoesNotChangeItsInput(t *testing.T) {
	t.Parallel()
	bp := &content.Blueprint{Handle: "p", Fields: []content.Field{
		{Handle: "on", Type: "date"},
		{Handle: "seo", Type: content.GroupFieldType, Fields: []content.Field{{Handle: "at", Type: "date", Config: map[string]any{"time": true}}, {Handle: "day", Type: "date"}}},
	}}
	day := time.Date(2024, 5, 1, 0, 0, 0, 0, time.UTC)
	at := time.Date(2024, 5, 1, 12, 30, 0, 0, time.UTC)
	data := map[string]any{"on": day, "seo": map[string]any{"at": at, "day": day}, "stray": at}
	got := dataJSON(data, bp)
	want := map[string]any{"on": "2024-05-01", "seo": map[string]any{"at": "2024-05-01T12:30:00Z", "day": "2024-05-01"}, "stray": "2024-05-01T12:30:00Z"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("dataJSON = %v, want %v", got, want)
	}
	if data["on"] != day || data["seo"].(map[string]any)["at"] != at {
		t.Errorf("dataJSON changed its input: %v", data)
	}
	// Nothing to format: a copy, so a caller may add to it.
	plain := map[string]any{"title": "x"}
	if out := dataJSON(plain, bp); !reflect.DeepEqual(out, plain) {
		t.Errorf("dataJSON = %v", out)
	} else {
		out["more"] = 1
		if _, ok := plain["more"]; ok {
			t.Error("dataJSON handed out its input")
		}
	}
	if out := dataJSON(nil, bp); out == nil || len(out) != 0 {
		t.Errorf("dataJSON(nil) = %v, want an empty map", out)
	}
}

func TestPanelMessagesWordANulCharacterInATermTitle(t *testing.T) {
	t.Parallel()
	err := (&content.Term{Taxonomy: "tags", Slug: "go", Title: "a\x00b"}).Check()
	var verr *content.ValidationError
	if !errors.As(err, &verr) {
		t.Fatalf("Check = %v", err)
	}
	fe := verr.For(content.TermAttrTitle)
	if fe == nil {
		t.Fatalf("errors = %v", verr.Errors)
	}
	if got, want := panelMessage(*fe, nil), "Contains an invisible null character. Remove it, or retype the text instead of pasting it."; got != want {
		t.Errorf("panelMessage = %q, want %q", got, want)
	}
}
