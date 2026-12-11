package skriveri_test

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri"
	"github.com/caskstack/skriveri/content"
)

// ops parses operations written as JSON, as a tool or a script sends them.
func ops(t *testing.T, raw string) []skriveri.PatchOp {
	t.Helper()
	parsed, err := skriveri.ParsePatchOps([]byte(raw))
	if err != nil {
		t.Fatalf("parsing %s: %v", raw, err)
	}

	return parsed
}

// patchEntry patches an entry with operations written as JSON.
func (s *site) patchEntry(t *testing.T, id, raw string) (*content.Entry, error) {
	t.Helper()

	return s.cms.PatchEntry(s.ctx(), id, skriveri.Patch{Operations: ops(t, raw)})
}

// wantPatchError fails the test unless err is a *PatchError for the
// operation with the rule, whose message holds every fragment.
func wantPatchError(t *testing.T, err error, operation int, rule string, fragments ...string) *skriveri.PatchError {
	t.Helper()
	var perr *skriveri.PatchError
	if !errors.As(err, &perr) {
		t.Fatalf("got %v, want a *PatchError (%s)", err, rule)
	}
	if perr.Operation != operation || perr.Rule != rule {
		t.Errorf("got operation %d, rule %s (%s); want operation %d, rule %s", perr.Operation, perr.Rule, perr.Reason, operation, rule)
	}
	if !strings.HasPrefix(perr.Error(), "skriveri: ") {
		t.Errorf("error %q is not prefixed", perr.Error())
	}
	for _, f := range fragments {
		if !strings.Contains(perr.Message(), f) {
			t.Errorf("message %q lacks %q", perr.Message(), f)
		}
	}

	return perr
}

// dataAt returns the value at a path of the stored entry.
func (s *site) dataAt(t *testing.T, id, path string) any {
	t.Helper()
	e, err := s.cms.Entry(s.ctx(), id)
	if err != nil {
		t.Fatal(err)
	}
	v, _ := e.ValueAt(path)

	return v
}

func TestPatchEveryOperationAtEveryDepth(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := structuredSite(t, driver...)
		doc, _, _ := structuredDoc(t, s)
		before := len(s.revisions(t, content.EntrySubject("docs", doc.ID)))

		saved, err := s.patchEntry(t, doc.ID, `[
			{"op": "set", "path": "title", "value": "Hello again"},
			{"op": "set", "path": "seo.description", "value": "changed"},
			{"op": "set", "path": "address.visits.0.count", "value": 4},
			{"op": "set", "path": "cast.1.role", "value": "Sidekick"},
			{"op": "set", "path": "blocks.1.caption", "value": "New caption"},
			{"op": "remove", "path": "blocks.0"},
			{"op": "insert", "path": "blocks", "index": 1, "value": {"type": "text", "body": "Second"}},
			{"op": "insert", "path": "cast", "value": {"role": "Cameo"}},
			{"op": "move", "path": "cast", "from": 2, "to": 0},
			{"op": "remove", "path": "seo.indexed"}
		]`)
		if err != nil {
			t.Fatal(err)
		}

		want := map[string]any{
			"title":                  "Hello again",
			"seo.description":        "changed",
			"address.visits.0.count": int64(4),
			"cast.0.role":            "Cameo",
			"cast.2.role":            "Sidekick",
			// blocks were text, image, quote, image; the text went, and a
			// new one went in at 1.
			"blocks.0.caption": "New caption",
			"blocks.1.body":    "Second",
			"blocks.2.cite":    "X",
			"blocks.3.caption": "Other",
		}
		for path, w := range want {
			got, ok := saved.ValueAt(path)
			if !ok || !sameNumber(got, w) {
				t.Errorf("%s = %v (%T), want %v", path, got, got, w)
			}
		}
		if _, ok := saved.ValueAt("seo.indexed"); ok {
			t.Errorf("seo.indexed still has a value")
		}
		if got, _ := saved.ValueAt("blocks.2.enabled"); got != false {
			t.Errorf("the hidden set is shown now: enabled = %v", got)
		}
		if n, _ := saved.ValueAt("blocks"); len(n.([]any)) != 4 {
			t.Errorf("blocks = %v", n)
		}

		// Values the patch did not name are as they were, and one patch is
		// one revision.
		if got, _ := saved.ValueAt("address.city"); got != "Oslo" {
			t.Errorf("address.city = %v", got)
		}
		if got, _ := saved.ValueAt("cast.1.role"); got != "Lead" {
			t.Errorf("cast.1.role = %v, want Lead (moved from 0)", got)
		}
		if after := len(s.revisions(t, content.EntrySubject("docs", doc.ID))); after != before+1 {
			t.Errorf("revisions went from %d to %d, want one more", before, after)
		}
		again, err := s.cms.Entry(s.ctx(), doc.ID)
		if err != nil || !reflect.DeepEqual(again.Data, saved.Data) {
			t.Errorf("stored entry differs from the one returned: %v", err)
		}
	})
}

// sameNumber compares values, a number being the same in any width.
func sameNumber(got, want any) bool {
	g, w := toFloat(got), toFloat(want)
	if g != nil && w != nil {
		return *g == *w
	}

	return reflect.DeepEqual(got, want)
}

func toFloat(v any) *float64 {
	var f float64
	switch x := v.(type) {
	case int:
		f = float64(x)
	case int64:
		f = float64(x)
	case float64:
		f = x
	default:
		return nil
	}

	return &f
}

func TestPatchSetsAWholeRowSetAndField(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := structuredSite(t, driver...)
		doc, _, _ := structuredDoc(t, s)

		saved, err := s.patchEntry(t, doc.ID, `[
			{"op": "set", "path": "blocks.1", "value": {"type": "text", "body": "Now text"}},
			{"op": "set", "path": "cast.0", "value": {"role": "Replaced"}},
			{"op": "set", "path": "address", "value": {"city": "Bergen"}},
			{"op": "set", "path": "blocks.2.enabled", "value": true}
		]`)
		if err != nil {
			t.Fatal(err)
		}
		if got, _ := saved.ValueAt("blocks.1.body"); got != "Now text" {
			t.Errorf("blocks.1 = %v", saved.Data["blocks"])
		}
		if _, ok := saved.ValueAt("blocks.1.caption"); ok {
			t.Errorf("the replaced block kept its old values")
		}
		if got, _ := saved.ValueAt("cast.0.role"); got != "Replaced" {
			t.Errorf("cast.0 = %v", saved.Data["cast"])
		}
		if _, ok := saved.ValueAt("cast.0.since"); ok {
			t.Errorf("the replaced row kept its old values")
		}
		if got, _ := saved.ValueAt("address.city"); got != "Bergen" {
			t.Errorf("address = %v", saved.Data["address"])
		}
		if _, ok := saved.ValueAt("address.visits"); ok {
			t.Errorf("the replaced group kept its visits")
		}
		if got, _ := saved.ValueAt("blocks.2.enabled"); got != true && got != nil {
			t.Errorf("enabled = %v", got)
		}
	})
}

func TestPatchCreatesAGroupAndAListThatHaveNoValueYet(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := structuredSite(t, driver...)
		doc := s.save(t, &content.Entry{Collection: "docs", Slug: "bare", Data: map[string]any{"title": "Bare", "cast": []any{map[string]any{"role": "Only"}}}})

		saved, err := s.patchEntry(t, doc.ID, `[
			{"op": "set", "path": "address.city", "value": "Oslo"},
			{"op": "insert", "path": "address.visits", "value": {"count": 1}},
			{"op": "insert", "path": "blocks", "value": {"type": "text", "body": "First"}}
		]`)
		if err != nil {
			t.Fatal(err)
		}
		for path, want := range map[string]any{"address.city": "Oslo", "blocks.0.body": "First"} {
			if got, _ := saved.ValueAt(path); got != want {
				t.Errorf("%s = %v, want %v", path, got, want)
			}
		}
		if got, _ := saved.ValueAt("address.visits.0.count"); !sameNumber(got, 1) {
			t.Errorf("visits = %v", got)
		}
	})
}

func TestAFailingPatchSavesNothing(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := structuredSite(t, driver...)
		doc, _, _ := structuredDoc(t, s)
		revs := len(s.revisions(t, content.EntrySubject("docs", doc.ID)))
		unchanged := func(what string) {
			t.Helper()
			got, err := s.cms.Entry(s.ctx(), doc.ID)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got.Data, doc.Data) || !got.UpdatedAt.Equal(doc.UpdatedAt) {
				t.Errorf("%s: the entry changed: %v", what, got.Data)
			}
			if n := len(s.revisions(t, content.EntrySubject("docs", doc.ID))); n != revs {
				t.Errorf("%s: %d revisions, want %d", what, n, revs)
			}
		}

		// The second operation cannot be applied; the first one is not saved.
		_, err := s.patchEntry(t, doc.ID, `[
			{"op": "set", "path": "title", "value": "Changed"},
			{"op": "set", "path": "blocks.9.caption", "value": "x"}
		]`)
		perr := wantPatchError(t, err, 1, skriveri.PatchRuleOutOfRange, "blocks", "list of 4 items", "0 to 3")
		if perr.Params["length"] != 4 || perr.Collection != "docs" || perr.Entry != doc.ID {
			t.Errorf("params = %v, collection %q, entry %q", perr.Params, perr.Collection, perr.Entry)
		}
		unchanged("out of range")

		// Every operation applies, and the result is invalid: the save's own
		// validation error, naming the value.
		_, err = s.patchEntry(t, doc.ID, `[
			{"op": "set", "path": "title", "value": "Changed"},
			{"op": "set", "path": "blocks.1.caption", "value": ""},
			{"op": "insert", "path": "cast", "value": {"since": "2020-01-01"}}
		]`)
		var verr *content.ValidationError
		if !errors.As(err, &verr) {
			t.Fatalf("got %v, want a validation error", err)
		}
		fields := map[string]string{}
		for _, fe := range verr.Errors {
			fields[fe.Field] = fe.Rule
		}
		if fields["blocks.1.caption"] != "required" || fields["cast.2.role"] != "required" {
			t.Errorf("errors = %v", verr.Errors)
		}
		unchanged("invalid result")

		// Too many blocks.
		_, err = s.patchEntry(t, doc.ID, `[{"op": "insert", "path": "blocks", "value": {"type": "text", "body": "Five"}}]`)
		if !errors.As(err, &verr) || verr.Errors[0].Field != "blocks" || verr.Errors[0].Rule != "max_sets" {
			t.Fatalf("got %v, want max_sets on blocks", err)
		}
		unchanged("too many blocks")
	})
}

func TestPatchErrorsSayWhatToFix(t *testing.T) {
	t.Parallel()
	s := structuredSite(t)
	doc, _, _ := structuredDoc(t, s)

	for _, tc := range []struct {
		name      string
		ops       string
		operation int
		rule      string
		says      []string
	}{
		{"an index past the end", `[{"op": "insert", "path": "blocks", "index": 9, "value": {"type": "text", "body": "x"}}]`, 0, "index_out_of_range",
			[]string{`index 9 is out of range for "blocks", a list of 4 items`, "use 0 to 4", "leave index out", "Nothing was saved"}},
		{"a negative index", `[{"op": "insert", "path": "cast", "index": -1, "value": {"role": "x"}}]`, 0, "index_out_of_range", []string{"a list of 2 items"}},
		{"a move from past the end", `[{"op": "move", "path": "blocks", "from": 7, "to": 0}]`, 0, "index_out_of_range", []string{"from 7 is out of range", "0 to 3"}},
		{"a move to past the end", `[{"op": "move", "path": "blocks", "from": 0, "to": 4}]`, 0, "index_out_of_range", []string{"to 4 is out of range"}},
		{"a set of no known type", `[{"op": "insert", "path": "blocks", "value": {"type": "video"}}]`, 0, "unknown_set", []string{`"video"`, `"text", "image", "quote"`}},
		{"a set without a type", `[{"op": "insert", "path": "blocks", "value": {"body": "x"}}]`, 0, "unknown_set", []string{"has none", `"text", "image", "quote"`}},
		{"a block that is not an object", `[{"op": "insert", "path": "blocks", "value": "text"}]`, 0, "not_an_object", []string{`"type"`, "a string"}},
		{"a row that is not an object", `[{"op": "insert", "path": "cast", "value": "Ann"}]`, 0, "not_an_object", []string{`"actor", "role", "since", "topics"`}},
		{"a field the set does not have", `[{"op": "set", "path": "blocks.1.alt", "value": "x"}]`, 0, "unknown_field", []string{`"alt" is not a field of set "image"`, `"photo", "caption", "taken", "signup", "type", "enabled"`}},
		{"a field the entry does not have", `[{"op": "set", "path": "subtitle", "value": "x"}]`, 0, "unknown_field", []string{`"subtitle" is not a field of the entry`, `"title"`}},
		{"a position that is not a number", `[{"op": "set", "path": "blocks.first.caption", "value": "x"}]`, 0, "invalid_operation", []string{`"blocks" is a list of 4 items`, "a position from 0 to 3"}},
		{"a path through a string", `[{"op": "set", "path": "title.x", "value": "x"}]`, 0, "not_a_container", []string{`"title" holds a string`}},
		{"an insert into a string", `[{"op": "insert", "path": "title", "value": "x"}]`, 0, "not_a_list", []string{`"title" holds a string, not a list`}},
		{"an insert at a list item", `[{"op": "insert", "path": "blocks.1", "value": {"type": "text", "body": "x"}}]`, 0, "not_a_list", []string{`name the list, "blocks"`}},
		{"a move in a group", `[{"op": "move", "path": "seo", "from": 0, "to": 1}]`, 0, "not_a_list", []string{`"seo" holds an object, not a list`}},
		{"a remove of nothing", `[{"op": "remove", "path": "seo.updated_on.x"}]`, 0, "not_a_container", nil},
		{"a remove past the end", `[{"op": "remove", "path": "cast.5"}]`, 0, "index_out_of_range", []string{"a list of 2 items", "0 to 1"}},
		{"a remove of a missing value", `[{"op": "remove", "path": "address.contact.0"}, {"op": "remove", "path": "seo.updated_on"}, {"op": "remove", "path": "seo.updated_on"}]`, 2, "path_not_found", []string{`no value at "seo.updated_on" to remove`}},
		{"an attribute", `[{"op": "set", "path": "slug", "value": "x"}]`, 0, "attribute", []string{"update_entry", `"slug"`}},
		{"a status", `[{"op": "remove", "path": "status"}]`, 0, "attribute", []string{"update_entry"}},
		{"a set without a value", `[{"op": "set", "path": "title"}]`, 0, "invalid_operation", []string{"set needs a value", "remove"}},
		{"an unknown op", `[{"op": "replace", "path": "title", "value": "x"}]`, 0, "invalid_operation", []string{`"replace" is not an operation`, "set, remove, insert, move, test"}},
		{"a missing path", `[{"op": "remove", "path": ""}]`, 0, "invalid_operation", []string{"no path", "blocks.2.caption"}},
		{"an empty segment", `[{"op": "remove", "path": "blocks..1"}]`, 0, "invalid_operation", []string{"empty segment"}},
		{"a move without positions", `[{"op": "move", "path": "blocks", "from": 1}]`, 0, "invalid_operation", []string{"move needs from and to"}},
		{"a key the op does not take", `[{"op": "remove", "path": "cast.0", "value": 1}]`, 0, "invalid_operation", []string{"remove takes op, path"}},
		{"no operations", `[]`, -1, "invalid_operation", []string{"no operations"}},
	} {
		_, err := s.cms.PatchEntry(s.ctx(), doc.ID, skriveri.Patch{Operations: ops(t, tc.ops)})
		t.Run(tc.name, func(t *testing.T) {
			wantPatchError(t, err, tc.operation, tc.rule, tc.says...)
		})
	}

	// An operation of the wrong shape never parses.
	for _, raw := range []string{`[{"op": "set", "path": "title", "valu": "x"}]`, `[{"op": "move", "path": "blocks", "from": "a", "to": 0}]`, `[{"op": "move", "path": "blocks", "from": 1.5, "to": 0}]`, `[1]`, `{`} {
		_, err := skriveri.ParsePatchOps([]byte(raw))
		var perr *skriveri.PatchError
		if !errors.As(err, &perr) || perr.Rule != skriveri.PatchRuleInvalid {
			t.Errorf("ParsePatchOps(%s) = %v", raw, err)
		}
	}
	if _, err := skriveri.ParsePatchOps([]byte(`[{"op": "set", "path": "title", "valu": "x"}]`)); err == nil || !strings.Contains(err.Error(), `unknown field "valu"`) {
		t.Errorf("a misspelled key gave %v", err)
	}

	// Too many operations.
	many := strings.Repeat(`{"op": "test", "path": "title", "value": "Hello"},`, skriveri.MaxPatchOps) + `{"op": "test", "path": "title", "value": "Hello"}`
	_, err := s.patchEntry(t, doc.ID, "["+many+"]")
	wantPatchError(t, err, -1, skriveri.PatchRuleInvalid, "at most 500 operations")
}

func TestPatchPreconditions(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := structuredSite(t, driver...)
		doc, _, _ := structuredDoc(t, s)

		// A test on the operation, and a test operation: both hold.
		saved, err := s.patchEntry(t, doc.ID, `[
			{"op": "test", "path": "blocks.1.type", "value": "image"},
			{"op": "test", "path": "address.visits.0.count", "value": 3},
			{"op": "test", "path": "seo.updated_on", "value": "2024-05-01"},
			{"op": "test", "path": "address.visits.1.count", "value": null},
			{"op": "set", "path": "blocks.1.caption", "value": "Guarded", "test": {"value": "Cap"}},
			{"op": "set", "path": "blocks.3.caption", "value": "Also guarded", "test": {"path": "blocks.3.type", "value": "image"}}
		]`)
		if err != nil {
			t.Fatal(err)
		}
		if got, _ := saved.ValueAt("blocks.3.caption"); got != "Also guarded" {
			t.Errorf("blocks.3.caption = %v", got)
		}

		// Positions shifted: the block at 1 is no longer an image.
		_, err = s.patchEntry(t, doc.ID, `[
			{"op": "remove", "path": "blocks.0"},
			{"op": "set", "path": "blocks.1.caption", "value": "Oops", "test": {"path": "blocks.1.type", "value": "image"}}
		]`)
		perr := wantPatchError(t, err, 1, skriveri.PatchRuleTestFailed, `the value at "blocks.1.type" is "quote", not "image"`, "get_entry")
		if perr.Params["expected"] != "image" || perr.Params["actual"] != "quote" {
			t.Errorf("params = %v", perr.Params)
		}
		if got := s.dataAt(t, doc.ID, "blocks.0.type"); got != "text" {
			t.Errorf("the failed patch removed a block: blocks.0.type = %v", got)
		}

		// A test of a path that has a value, for nothing, and the reverse.
		_, err = s.patchEntry(t, doc.ID, `[{"op": "test", "path": "title", "value": null}]`)
		wantPatchError(t, err, 0, skriveri.PatchRuleTestFailed, `is "Hello", not empty (no value)`)
		_, err = s.patchEntry(t, doc.ID, `[{"op": "test", "path": "cast.0.since", "value": "1999-01-01"}]`)
		wantPatchError(t, err, 0, skriveri.PatchRuleTestFailed, "2020-01-02")
		_, err = s.patchEntry(t, doc.ID, `[{"op": "set", "path": "title", "value": "x", "test": {"value": "Other"}}]`)
		wantPatchError(t, err, 0, skriveri.PatchRuleTestFailed, `"title" is "Hello"`)

		// A test also compares whole values.
		_, err = s.patchEntry(t, doc.ID, `[{"op": "test", "path": "cast.1.topics", "value": ["go", "laravel"]}]`)
		if err != nil {
			t.Errorf("a list test failed: %v", err)
		}
	})
}

func TestPatchIfUpdatedAt(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := structuredSite(t, driver...)
		doc, _, _ := structuredDoc(t, s)
		read := doc.UpdatedAt.UTC().Format(time.RFC3339)
		op := ops(t, `[{"op": "set", "path": "title", "value": "Patched"}]`)

		_, err := s.cms.PatchEntry(s.ctx(), doc.ID, skriveri.Patch{Operations: op, IfUpdatedAt: "yesterday"})
		wantPatchError(t, err, -1, skriveri.PatchRuleInvalid, "RFC 3339")
		_, err = s.cms.PatchEntry(s.ctx(), doc.ID, skriveri.Patch{Operations: op, IfUpdatedAt: "2001-01-01T00:00:00Z"})
		perr := wantPatchError(t, err, -1, skriveri.PatchRuleStale, "it changed since you read it", read, "2001-01-01T00:00:00Z")
		if perr.Code() != skriveri.CodeStalePatch || perr.Details()["params"].(map[string]any)["updated_at"] != read {
			t.Errorf("code %s, details %v", perr.Code(), perr.Details())
		}
		if got := s.dataAt(t, doc.ID, "title"); got != "Hello" {
			t.Errorf("a stale patch saved: title = %v", got)
		}

		saved, err := s.cms.PatchEntry(s.ctx(), doc.ID, skriveri.Patch{Operations: op, IfUpdatedAt: read})
		if err != nil {
			t.Fatal(err)
		}
		if got, _ := saved.ValueAt("title"); got != "Patched" {
			t.Errorf("title = %v", got)
		}
	})
}

func TestPatchDoesNotChangeTheEntryItWasGiven(t *testing.T) {
	t.Parallel()
	s := structuredSite(t)
	doc, _, _ := structuredDoc(t, s)

	entry, err := s.cms.Entry(s.ctx(), doc.ID)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, _ := json.Marshal(entry.Data)
	if _, err := s.patchEntry(t, doc.ID, `[{"op": "remove", "path": "blocks.0"}, {"op": "set", "path": "cast.0.role", "value": "Z"}]`); err != nil {
		t.Fatal(err)
	}
	after, _ := json.Marshal(entry.Data)
	if string(snapshot) != string(after) {
		t.Errorf("the entry read before the patch changed:\n%s\n%s", snapshot, after)
	}
}

func TestPatchAsksTheAuthorizer(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := rolesSite(t, driver...)
		page := s.save(t, &content.Entry{Collection: "pages", Slug: "about", Data: map[string]any{"title": "About"}})
		draft := s.post(t, "draft", "Draft", content.StatusDraft)
		live := s.post(t, "live", "Live", "")
		set := `[{"op": "set", "path": "title", "value": "Changed"}]`
		patch := skriveri.Patch{Operations: ops(t, set)}

		// reader may view pages, not edit them; the check comes before the
		// operations, so a patch that could not apply says forbidden too.
		_, err := s.cms.PatchEntry(s.as("reader"), page.ID, patch)
		wantForbidden(t, "reader patching pages", err, "edit pages entries")
		_, err = s.cms.PatchEntry(s.as("reader"), page.ID, skriveri.Patch{Operations: ops(t, `[{"op": "remove", "path": "nope.0"}]`)})
		wantForbidden(t, "reader patching with a bad path", err, "edit pages entries")
		_, err = s.cms.PatchEntry(s.as("reader"), draft.ID, patch)
		wantForbidden(t, "reader patching blog", err, "view blog entries")

		// editor edits blog entries but may not publish: a draft only.
		saved, err := s.cms.PatchEntry(s.as("editor"), draft.ID, patch)
		wantAllowed(t, "editor patching a draft", err)
		if saved != nil && saved.Data["title"] != "Changed" {
			t.Errorf("title = %v", saved.Data["title"])
		}
		_, err = s.cms.PatchEntry(s.as("editor"), live.ID, patch)
		wantForbidden(t, "editor patching a published entry", err, "publish blog entries")
		if got := s.dataAt(t, live.ID, "title"); got != "Live" {
			t.Errorf("a refused patch saved: title = %v", got)
		}
		_, err = s.cms.PatchEntry(s.as("admin"), live.ID, patch)
		wantAllowed(t, "admin patching a published entry", err)
	})
}

func TestPatchRecordsOneRevisionWithItsMessage(t *testing.T) {
	t.Parallel()
	s := structuredSite(t)
	doc, _, _ := structuredDoc(t, s)
	before := len(s.revisions(t, content.EntrySubject("docs", doc.ID)))

	ctx := skriveri.WithRevisionMessage(s.ctx(), "Fixed two captions")
	_, err := s.cms.PatchEntry(ctx, doc.ID, skriveri.Patch{Operations: ops(t, `[
		{"op": "set", "path": "blocks.1.caption", "value": "One"},
		{"op": "set", "path": "blocks.3.caption", "value": "Two"}
	]`)})
	if err != nil {
		t.Fatal(err)
	}
	revs := s.revisions(t, content.EntrySubject("docs", doc.ID))
	if len(revs) != before+1 || revs[0].Message != "Fixed two captions" {
		t.Fatalf("revisions: %d (was %d), newest %+v", len(revs), before, revs[0])
	}

	// A patch that changes nothing records nothing.
	if _, err := s.patchEntry(t, doc.ID, `[{"op": "set", "path": "blocks.1.caption", "value": "One"}]`); err != nil {
		t.Fatal(err)
	}
	if n := len(s.revisions(t, content.EntrySubject("docs", doc.ID))); n != before+1 {
		t.Errorf("a no-op patch recorded a revision: %d", n)
	}
}

func TestPatchOfAnUnknownEntry(t *testing.T) {
	t.Parallel()
	s := structuredSite(t)
	_, err := s.patchEntry(t, "01HZY3N7Q8V9W0X1Y2Z3A4B5C6", `[{"op": "remove", "path": "title"}]`)
	if err == nil || !strings.Contains(err.Error(), "01HZY3N7Q8V9W0X1Y2Z3A4B5C6") {
		t.Errorf("got %v", err)
	}
}
