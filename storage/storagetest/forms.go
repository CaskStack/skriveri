package storagetest

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// The contract for forms: definitions through Forms (RunForms, which
// RunWith runs too), and submissions through a SubmissionRepository
// (RunSubmissions).

// RunForms runs the contract suite of form definitions on a store, for a
// driver that runs only this part of the suite; [RunWith] runs it as part
// of the whole. newStore must return a new, empty store each time it is
// called, with the context the suite passes to every call on it.
func RunForms(t *testing.T, newStore func(t *testing.T) (storage.Store, context.Context)) {
	t.Helper()
	runForms(t, newStore)
}

func runForms(t *testing.T, newStore func(t *testing.T) (storage.Store, context.Context)) {
	t.Helper()
	h := func(test func(t *testing.T, r storage.FormRepository, ctx context.Context)) func(t *testing.T) {
		return func(t *testing.T) {
			store, ctx := newStore(t)
			test(t, store.Forms(), ctx)
		}
	}
	t.Run("FormsSaveAndFind", h(testFormSaveAndFind))
	t.Run("FormsAllSorted", h(testFormAllSorted))
	t.Run("FormsReplace", h(testFormReplace))
	t.Run("FormsDelete", h(testFormDelete))
	t.Run("FormsNotFound", h(testFormNotFound))
	t.Run("FormsInvalid", h(testFormInvalid))
	t.Run("FormsReturnsCopies", h(testFormReturnsCopies))
	t.Run("FormsRoundTrip", h(testFormRoundTrip))
}

// fullFormYAML is a form that uses every part of a definition: its texts,
// a restriction of every kind, sections with and without conditions,
// groups, conditions on a field, a section, and a connection, connections
// of two connectors, and extension config.
const fullFormYAML = `title: Contact
submit_label: Send
store: true
honeypot: fax_number
honeypot_behavior: ignore
success: Thanks. We'll be in touch soon.
redirect: /thanks
retention_days: 90
access:
  close_at: 2027-01-31T23:59:00Z
  limit: 100
  limit_period: week
  require_login: true
  closed_message: This form is closed.
  login_message: Sign in to use this form.
sections:
  - display: About you
    instructions: So we can reply.
    fields:
      - handle: name
        type: text
        display: Your name
        required: true
      - handle: email
        type: email
        display: Email
        instructions: We reply here.
        required: true
        config:
          placeholder: you@example.com
      - handle: company
        type: text
        display: Company
        if:
          match: all
          rules:
            - field: name
              is: equals
              value: sales
  - display: Your message
    if:
      match: any
      rules:
        - field: name
          is: not_empty
        - field: email
          is: contains
          value: example
    fields:
      - handle: more
        type: group
        display: More
        fields:
          - handle: note
            type: text
      - handle: message
        type: textarea
        display: Message
        required: true
        config:
          max_length: 5000
          rows: 6
connections:
  email:
    - id: 01JEXAMPLE0000000000000000
      enabled: true
      if:
        match: all
        rules:
          - field: name
            is: not_empty
      reply_to:
        - field:email
      subject: New enquiry from {{name}}
      to:
        - hello@example.com
  webhook:
    - id: 01JEXAMPLE0000000000000001
      enabled: false
      url: https://example.com/hooks/contact
config:
  crm_list: abc123
  weights:
    a: 1
    b:
      - x
      - z
`

// flatFormYAML is a form written with a top-level fields key.
const flatFormYAML = `title: Newsletter
fields:
  - handle: email
    type: email
    required: true
`

func parseTestForm(t *testing.T, handle, text string) *content.Form {
	t.Helper()
	f, err := content.ParseForm(handle, []byte(text))
	if err != nil {
		t.Fatalf("the fixture form %q does not parse: %v", handle, err)
	}
	return f
}

func saveForm(t *testing.T, r storage.FormRepository, ctx context.Context, f *content.Form) {
	t.Helper()
	if err := r.Save(ctx, f); err != nil {
		t.Fatalf("Save(%s): %v", f.Handle, err)
	}
}

func formYAML(t *testing.T, f *content.Form) string {
	t.Helper()
	data, err := f.EncodeYAML()
	if err != nil {
		t.Fatalf("EncodeYAML(%s): %v", f.Handle, err)
	}
	return string(data)
}

func testFormSaveAndFind(t *testing.T, r storage.FormRepository, ctx context.Context) {
	form := parseTestForm(t, "contact", fullFormYAML)
	saveForm(t, r, ctx, form)
	got, err := r.Find(ctx, "contact")
	if err != nil {
		t.Fatalf("Find: %v", err)
	}
	if got.Handle != "contact" || got.Title != "Contact" || len(got.Sections) != 2 {
		t.Fatalf("Find = %+v", got)
	}
	if err := got.Check(content.NewFormFieldTypes()); err != nil {
		t.Errorf("the stored form does not check: %v", err)
	}
}

func testFormAllSorted(t *testing.T, r storage.FormRepository, ctx context.Context) {
	all, err := r.All(ctx)
	if err != nil || all == nil || len(all) != 0 {
		t.Fatalf("All of an empty store = %v, %v; want empty", all, err)
	}
	for _, h := range []string{"newsletter", "contact", "alpha"} {
		f := parseTestForm(t, h, flatFormYAML)
		f.Title = h
		saveForm(t, r, ctx, f)
	}
	all, err = r.All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var handles []string
	for _, f := range all {
		handles = append(handles, f.Handle)
	}
	if !slices.Equal(handles, []string{"alpha", "contact", "newsletter"}) {
		t.Errorf("All = %v, want sorted by handle", handles)
	}
}

func testFormReplace(t *testing.T, r storage.FormRepository, ctx context.Context) {
	saveForm(t, r, ctx, parseTestForm(t, "contact", fullFormYAML))
	replacement := parseTestForm(t, "contact", flatFormYAML)
	replacement.Title = "Replaced"
	saveForm(t, r, ctx, replacement)
	got, err := r.Find(ctx, "contact")
	if err != nil {
		t.Fatal(err)
	}
	if got.Title != "Replaced" || got.Access != nil || got.Connections != nil || len(got.Sections) != 1 || len(got.Sections[0].Fields) != 1 {
		t.Errorf("after replacing, Find = %+v", got)
	}
	if all, _ := r.All(ctx); len(all) != 1 {
		t.Errorf("after replacing, All has %d forms, want 1", len(all))
	}
}

func testFormDelete(t *testing.T, r storage.FormRepository, ctx context.Context) {
	saveForm(t, r, ctx, parseTestForm(t, "contact", flatFormYAML))
	saveForm(t, r, ctx, parseTestForm(t, "newsletter", flatFormYAML))
	if err := r.Delete(ctx, "contact"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	_, err := r.Find(ctx, "contact")
	wantFormNotFound(t, err, "Find after Delete")
	if all, _ := r.All(ctx); len(all) != 1 || all[0].Handle != "newsletter" {
		t.Errorf("after Delete, All = %+v", all)
	}
	wantFormNotFound(t, r.Delete(ctx, "contact"), "Delete again")
}

func wantFormNotFound(t *testing.T, err error, what string) {
	t.Helper()
	wantNotFound(t, err, what)
	var nf *storage.NotFoundError
	if errors.As(err, &nf) && nf.Kind != content.KindForm {
		t.Errorf("%s: NotFoundError.Kind = %q, want %q", what, nf.Kind, content.KindForm)
	}
}

func testFormNotFound(t *testing.T, r storage.FormRepository, ctx context.Context) {
	_, err := r.Find(ctx, "nope")
	wantFormNotFound(t, err, "Find")
	wantFormNotFound(t, r.Delete(ctx, "nope"), "Delete")
	_, err = r.Find(ctx, "../etc")
	wantFormNotFound(t, err, "Find of a name that is not a handle")
	wantFormNotFound(t, r.Delete(ctx, "../etc"), "Delete of a name that is not a handle")
}

func testFormInvalid(t *testing.T, r storage.FormRepository, ctx context.Context) {
	dup := parseTestForm(t, "dup", flatFormYAML)
	dup.Sections[0].Fields = append(dup.Sections[0].Fields, dup.Sections[0].Fields[0])
	badHandle := parseTestForm(t, "ok", flatFormYAML)
	badHandle.Handle = "Not Valid"
	traversal := parseTestForm(t, "ok", flatFormYAML)
	traversal.Handle = "../outside"
	badRedirect := parseTestForm(t, "ok", flatFormYAML)
	badRedirect.Redirect = "https://example.com"
	for name, f := range map[string]*content.Form{
		"duplicate field handles": dup,
		"form handle":             badHandle,
		"path traversal":          traversal,
		"redirect":                badRedirect,
	} {
		var cerr *content.ConfigError
		if err := r.Save(ctx, f); !errors.As(err, &cerr) || cerr.Kind != content.KindForm {
			t.Errorf("Save with an invalid %s: got %v, want a form *content.ConfigError", name, err)
		}
	}
	if err := r.Save(ctx, nil); err == nil {
		t.Error("Save(nil): no error")
	}
	if all, err := r.All(ctx); err != nil || len(all) != 0 {
		t.Errorf("after invalid saves, All = %v, %v; want none", all, err)
	}
}

func testFormReturnsCopies(t *testing.T, r storage.FormRepository, ctx context.Context) {
	form := parseTestForm(t, "contact", fullFormYAML)
	saveForm(t, r, ctx, form)
	before := formYAML(t, form)
	// Changing what was saved does not change the store.
	form.Title = "Mutated"
	form.Sections[0].Fields[0].Display = "Mutated"
	form.Connections["email"][0]["subject"] = "Mutated"
	form.Config["crm_list"] = "mutated"
	got, err := r.Find(ctx, "contact")
	if err != nil {
		t.Fatal(err)
	}
	if got.Title != "Contact" || formYAML(t, got) != before {
		t.Fatalf("changing a saved form changed the store:\n%s", formYAML(t, got))
	}
	// Nor does changing what was returned.
	got.Title = "Mutated"
	got.Sections[0].Fields[0].Display = "Mutated"
	got.Sections[1].If.Rules[0].Field = "mutated"
	got.Connections["webhook"][0]["url"] = "Mutated"
	got.Access.Limit = 1
	got.Config["weights"].(map[string]any)["a"] = int64(99)
	all, _ := r.All(ctx)
	all[0].Title = "Mutated"
	again, err := r.Find(ctx, "contact")
	if err != nil {
		t.Fatal(err)
	}
	if formYAML(t, again) != before {
		t.Errorf("changing a returned form changed the store:\n%s", formYAML(t, again))
	}
}

func testFormRoundTrip(t *testing.T, r storage.FormRepository, ctx context.Context) {
	for handle, text := range map[string]string{"contact": fullFormYAML, "newsletter": flatFormYAML} {
		form := parseTestForm(t, handle, text)
		saveForm(t, r, ctx, form)
		got, err := r.Find(ctx, handle)
		if err != nil {
			t.Fatalf("Find(%s): %v", handle, err)
		}
		if formYAML(t, got) != formYAML(t, form) || formYAML(t, got) != text {
			t.Errorf("form %q did not round trip:\n got %s\nwant %s", handle, formYAML(t, got), text)
		}
		// Every part of the definition, read back through the types.
		if handle == "contact" {
			if got.Access == nil || got.Access.CloseAt == nil || !got.Access.CloseAt.Equal(time.Date(2027, 1, 31, 23, 59, 0, 0, time.UTC)) ||
				got.Access.Limit != 100 || got.Access.LimitPeriod != "week" || !got.Access.RequireLogin ||
				got.Access.ClosedMessage != "This form is closed." || got.Access.LoginMessage != "Sign in to use this form." {
				t.Errorf("access = %+v", got.Access)
			}
			if got.Sections[0].Display != "About you" || got.Sections[0].Instructions != "So we can reply." || got.Sections[1].If == nil ||
				got.Sections[1].If.Match != "any" || len(got.Sections[1].If.Rules) != 2 || got.Sections[0].Fields[2].If == nil ||
				len(got.Sections[1].Fields[0].Fields) != 1 || got.Sections[0].Fields[1].Config["placeholder"] != "you@example.com" {
				t.Errorf("sections = %+v", got.Sections)
			}
			if len(got.Connections["email"]) != 1 || len(got.Connections["webhook"]) != 1 || got.Connections["webhook"][0]["enabled"] != false ||
				got.Connections["email"][0]["if"] == nil {
				t.Errorf("connections = %+v", got.Connections)
			}
			if got.Config["crm_list"] != "abc123" || got.Config["weights"] == nil {
				t.Errorf("config = %+v", got.Config)
			}
			if got.SubmitLabel != "Send" || got.Redirect != "/thanks" || got.RetentionDays != 90 || got.Stores() != true || got.HoneypotName() != "fax_number" {
				t.Errorf("settings = %+v", got)
			}
		}
	}
}

// --- submissions ---

// RunSubmissions runs the contract suite of submission repositories.
// newRepo must return a new, empty repository each time it is called, with
// the context the suite passes to every call on it; the suite calls it once
// per subtest.
func RunSubmissions(t *testing.T, newRepo func(t *testing.T) (storage.SubmissionRepository, context.Context)) {
	t.Helper()
	h := func(test func(t *testing.T, r storage.SubmissionRepository, ctx context.Context)) func(t *testing.T) {
		return func(t *testing.T) {
			r, ctx := newRepo(t)
			test(t, r, ctx)
		}
	}
	t.Run("SaveAndFind", h(testSubmissionSaveAndFind))
	t.Run("Replace", h(testSubmissionReplace))
	t.Run("ReplaceMovesSite", h(testSubmissionReplaceMovesSite))
	t.Run("RoundTrip", h(testSubmissionRoundTrip))
	t.Run("KeepsIDAndTime", h(testSubmissionKeepsIDAndTime))
	t.Run("Invalid", h(testSubmissionInvalid))
	t.Run("NotFound", h(testSubmissionNotFound))
	t.Run("Ordering", h(testSubmissionOrdering))
	t.Run("Pagination", h(testSubmissionPagination))
	t.Run("Filters", h(testSubmissionFilters))
	t.Run("InvalidQueries", h(testSubmissionInvalidQueries))
	t.Run("FormsIsolated", h(testSubmissionFormsIsolated))
	t.Run("Delete", h(testSubmissionDelete))
	t.Run("DeleteWhere", h(testSubmissionDeleteWhere))
	t.Run("Forms", h(testSubmissionForms))
	t.Run("ReturnsCopies", h(testSubmissionReturnsCopies))
	t.Run("ConcurrentSaves", h(testSubmissionConcurrentSaves))
	t.Run("ConcurrentLimit", h(testSubmissionConcurrentLimit))
}

// subID returns the n-th of a series of IDs that sort in the order of n.
func subID(n int) string { return fmt.Sprintf("01K%023d", n) }

// subEpoch is when the filter fixture's first submission was made.
var subEpoch = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

func newSubmission(form string) *content.Submission {
	return &content.Submission{Form: form, Data: map[string]any{"name": "Ada", "email": "ada@example.com"}}
}

func saveSubmission(t *testing.T, r storage.SubmissionRepository, ctx context.Context, s *content.Submission) *content.Submission {
	t.Helper()
	if err := r.Save(ctx, s); err != nil {
		t.Fatalf("Save(%s/%s): %v", s.Form, s.ID, err)
	}
	return s
}

func listSubmissions(t *testing.T, r storage.SubmissionRepository, ctx context.Context, q storage.SubmissionQuery) []*content.Submission {
	t.Helper()
	list, err := r.List(ctx, q)
	if err != nil {
		t.Fatalf("List(%+v): %v", q, err)
	}
	return list
}

func submissionIDs(list []*content.Submission) []string {
	ids := make([]string, len(list))
	for i, s := range list {
		ids[i] = s.ID
	}
	return ids
}

func countSubmissions(t *testing.T, r storage.SubmissionRepository, ctx context.Context, q storage.SubmissionQuery) int {
	t.Helper()
	n, err := r.Count(ctx, q)
	if err != nil {
		t.Fatalf("Count(%+v): %v", q, err)
	}
	return n
}

func wantSubmissionNotFound(t *testing.T, err error, what string) {
	t.Helper()
	wantNotFound(t, err, what)
	var nf *storage.NotFoundError
	if errors.As(err, &nf) && nf.Kind != content.KindSubmission {
		t.Errorf("%s: NotFoundError.Kind = %q, want %q", what, nf.Kind, content.KindSubmission)
	}
}

func testSubmissionSaveAndFind(t *testing.T, r storage.SubmissionRepository, ctx context.Context) {
	before := time.Now().UTC().Truncate(time.Second)
	s := saveSubmission(t, r, ctx, newSubmission("contact"))
	if !content.ValidID(s.ID) {
		t.Fatalf("Save assigned ID %q, want a ULID", s.ID)
	}
	if s.CreatedAt.Before(before.Add(-time.Minute)) || s.CreatedAt.After(time.Now().Add(time.Minute)) || s.CreatedAt.Location() != time.UTC || s.CreatedAt.Nanosecond() != 0 {
		t.Fatalf("Save set CreatedAt %v, want now in UTC to the second", s.CreatedAt)
	}
	if s.Status != content.SubmissionSubmitted {
		t.Fatalf("Save set Status %q, want %q", s.Status, content.SubmissionSubmitted)
	}
	got, err := r.Find(ctx, "contact", s.ID)
	if err != nil {
		t.Fatalf("Find: %v", err)
	}
	if got.ID != s.ID || got.Form != "contact" || got.Site != "" || got.Status != content.SubmissionSubmitted || got.Fake || got.FinalizedAt != nil ||
		!got.CreatedAt.Equal(s.CreatedAt) || got.CreatedAt.Location() != time.UTC {
		t.Fatalf("Find = %+v, want %+v", got, s)
	}
	if !reflect.DeepEqual(got.Data, map[string]any{"name": "Ada", "email": "ada@example.com"}) {
		t.Fatalf("Find's data = %#v", got.Data)
	}
	if n := countSubmissions(t, r, ctx, storage.SubmissionQuery{Form: "contact"}); n != 1 {
		t.Fatalf("Count = %d, want 1", n)
	}
	// Saving without data stores empty data, not nil.
	bare := saveSubmission(t, r, ctx, &content.Submission{Form: "contact"})
	got, err = r.Find(ctx, "contact", bare.ID)
	if err != nil || got.Data == nil || len(got.Data) != 0 {
		t.Fatalf("Find(bare) = %+v, %v; want empty, non-nil data", got, err)
	}
}

func testSubmissionReplace(t *testing.T, r storage.SubmissionRepository, ctx context.Context) {
	s := saveSubmission(t, r, ctx, newSubmission("contact"))
	other := saveSubmission(t, r, ctx, newSubmission("contact"))
	got, _ := r.Find(ctx, "contact", s.ID)
	got.Status = content.SubmissionSpam
	finalized := time.Date(2026, 12, 11, 9, 30, 0, 700, time.FixedZone("CEST", 7200))
	got.FinalizedAt = &finalized
	got.Data["name"] = "Grace"
	got.Data["extra"] = "yes"
	saveSubmission(t, r, ctx, got)
	if got.FinalizedAt == nil || got.FinalizedAt.Nanosecond() != 0 {
		t.Fatalf("Save left FinalizedAt %v, want it to the second", got.FinalizedAt)
	}
	again, err := r.Find(ctx, "contact", s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if again.Status != content.SubmissionSpam || again.FinalizedAt == nil || !again.FinalizedAt.Equal(finalized.Truncate(time.Second)) || again.FinalizedAt.Location() != time.UTC ||
		again.Data["name"] != "Grace" || again.Data["extra"] != "yes" || !again.CreatedAt.Equal(s.CreatedAt) || again.ID != s.ID {
		t.Fatalf("after replacing, Find = %+v", again)
	}
	if n := countSubmissions(t, r, ctx, storage.SubmissionQuery{Form: "contact"}); n != 2 {
		t.Fatalf("after replacing, Count = %d, want 2", n)
	}
	if untouched, _ := r.Find(ctx, "contact", other.ID); untouched == nil || untouched.Status != content.SubmissionSubmitted || untouched.Data["name"] != "Ada" {
		t.Fatalf("replacing a submission changed another: %+v", untouched)
	}
	// Clearing FinalizedAt and the fake mark replaces them too.
	again.FinalizedAt, again.Fake = nil, true
	again.Dispatched = []string{"mail", "hook-2"}
	saveSubmission(t, r, ctx, again)
	last, _ := r.Find(ctx, "contact", s.ID)
	if last.FinalizedAt != nil || !last.Fake {
		t.Fatalf("after clearing FinalizedAt, Find = %+v", last)
	}
	// The connections already dispatched are kept in order, and cleared.
	if !reflect.DeepEqual(last.Dispatched, []string{"mail", "hook-2"}) {
		t.Fatalf("Find's Dispatched = %#v, want [mail hook-2]", last.Dispatched)
	}
	if untouched, _ := r.Find(ctx, "contact", other.ID); untouched == nil || len(untouched.Dispatched) != 0 {
		t.Fatalf("saving Dispatched changed another submission: %+v", untouched)
	}
	last.Dispatched = nil
	saveSubmission(t, r, ctx, last)
	if cleared, _ := r.Find(ctx, "contact", s.ID); len(cleared.Dispatched) != 0 {
		t.Fatalf("after clearing Dispatched, Find = %+v", cleared)
	}
}

func testSubmissionReplaceMovesSite(t *testing.T, r storage.SubmissionRepository, ctx context.Context) {
	s := saveSubmission(t, r, ctx, &content.Submission{Form: "contact", Site: "no", Data: map[string]any{"a": "b"}})
	got, err := r.Find(ctx, "contact", s.ID)
	if err != nil || got.Site != "no" {
		t.Fatalf("Find = %+v, %v; want site no", got, err)
	}
	got.Site = ""
	saveSubmission(t, r, ctx, got)
	if n := countSubmissions(t, r, ctx, storage.SubmissionQuery{Form: "contact", Site: content.AllSites}); n != 1 {
		t.Fatalf("after moving a submission, Count = %d, want 1", n)
	}
	if n := countSubmissions(t, r, ctx, storage.SubmissionQuery{Form: "contact", Site: "no"}); n != 0 {
		t.Fatalf("after moving a submission, the old site has %d, want 0", n)
	}
	if moved, err := r.Find(ctx, "contact", s.ID); err != nil || moved.Site != "" {
		t.Fatalf("Find after moving = %+v, %v", moved, err)
	}
}

func testSubmissionRoundTrip(t *testing.T, r storage.SubmissionRepository, ctx context.Context) {
	when := time.Date(2024, 5, 1, 14, 30, 0, 0, time.FixedZone("CEST", 2*3600))
	data := map[string]any{
		"name":      "Ærlig talt — “quoted”: yes",
		"message":   "Hello.\n\nA paragraph.\n\n- one\n- two\n",
		"looks":     "2024-05-01",
		"number":    "0123",
		"truthy":    "yes",
		"null":      "null",
		"true":      "true",
		"yes":       "no",
		"on":        "off",
		"123":       "digits",
		"1e3":       "float",
		"empty":     "",
		"spaces":    "  padded  ",
		"colon":     "key: value # not a comment",
		"agreed":    true,
		"off":       false,
		"count":     int64(42),
		"big":       int64(1) << 52,
		"negative":  int64(-7),
		"plain_int": 5,
		"ratio":     1.5,
		"whole":     2.0,
		"when":      when,
		"tags":      []string{"go", "cms"},
		"nothing":   []string{},
		"nil":       nil,
		"mixed":     []any{"a", int64(1), true, 2.5},
		"nested":    map[string]any{"b": "two", "a": []any{"x", "y"}},
		"files": []any{
			map[string]any{"name": "cv.pdf", "size": int64(1024), "path": "uploads/01/cv.pdf", "type": "application/pdf"},
			map[string]any{"name": "photo: me.png", "size": int64(2048), "path": "uploads/01/photo.png", "tags": []any{"a", "b"}},
		},
		"file": map[string]any{"name": "one.txt", "meta": map[string]any{"deep": []any{map[string]any{"k": "v"}}}},
	}
	finalized := time.Date(2026, 12, 11, 9, 31, 0, 0, time.UTC)
	s := saveSubmission(t, r, ctx, &content.Submission{
		Form: "contact", Site: "no", Status: content.SubmissionSpam, Fake: true,
		CreatedAt: time.Date(2026, 12, 11, 9, 30, 0, 0, time.UTC), FinalizedAt: &finalized, Data: data,
	})
	got, err := r.Find(ctx, "contact", s.ID)
	if err != nil {
		t.Fatalf("Find: %v", err)
	}
	want := content.PlainData(data)
	if !reflect.DeepEqual(got.Data, want) {
		t.Errorf("data round trip:\n got %#v\nwant %#v", got.Data, want)
	}
	if got.Form != "contact" || got.Site != "no" || got.Status != content.SubmissionSpam || !got.Fake ||
		!got.CreatedAt.Equal(s.CreatedAt) || got.FinalizedAt == nil || !got.FinalizedAt.Equal(finalized) {
		t.Errorf("attributes = %+v", got)
	}
	// The same through a listing.
	list := listSubmissions(t, r, ctx, storage.SubmissionQuery{Form: "contact", Site: "no"})
	if len(list) != 1 || !reflect.DeepEqual(list[0].Data, want) {
		t.Errorf("List's data = %#v", list)
	}
	// Saving what was read changes nothing.
	saveSubmission(t, r, ctx, got)
	if again, _ := r.Find(ctx, "contact", s.ID); !reflect.DeepEqual(again, got) {
		t.Errorf("saving a read submission changed it:\n got %+v\nwant %+v", again, got)
	}
}

func testSubmissionKeepsIDAndTime(t *testing.T, r storage.SubmissionRepository, ctx context.Context) {
	id := content.NewID()
	at := time.Date(2023, 1, 2, 3, 4, 5, 600, time.UTC)
	s := newSubmission("contact")
	s.ID, s.CreatedAt = id, at
	saveSubmission(t, r, ctx, s)
	if s.ID != id || !s.CreatedAt.Equal(at.Truncate(time.Second)) {
		t.Fatalf("Save changed the ID or time to %s %v", s.ID, s.CreatedAt)
	}
	got, err := r.Find(ctx, "contact", id)
	if err != nil || got.ID != id || !got.CreatedAt.Equal(at.Truncate(time.Second)) {
		t.Fatalf("Find = %+v, %v", got, err)
	}
}

func testSubmissionInvalid(t *testing.T, r storage.SubmissionRepository, ctx context.Context) {
	for name, s := range map[string]*content.Submission{
		"form":       {Form: "Contact Us"},
		"no form":    {},
		"traversal":  {Form: ".."},
		"slash":      {Form: "a/b"},
		"id":         {Form: "contact", ID: "nope"},
		"lower id":   {Form: "contact", ID: "01k0000000000000000000000a"},
		"id path":    {Form: "contact", ID: "../../../../etc/passwd"},
		"site":       {Form: "contact", Site: "No Way"},
		"site path":  {Form: "contact", Site: "../x"},
		"site value": {Form: "contact", Site: "values"},
		"status":     {Form: "contact", Status: "archived"},
		"data key":   {Form: "contact", Data: map[string]any{"Bad Key": 1}},
	} {
		if err := r.Save(ctx, s); err == nil {
			t.Errorf("Save with an invalid %s: no error", name)
		}
	}
	if err := r.Save(ctx, nil); err == nil {
		t.Error("Save(nil): no error")
	}
	if forms, err := r.Forms(ctx); err != nil || len(forms) != 0 {
		t.Fatalf("after invalid saves, Forms = %v, %v; want none", forms, err)
	}
}

func testSubmissionNotFound(t *testing.T, r storage.SubmissionRepository, ctx context.Context) {
	s := saveSubmission(t, r, ctx, newSubmission("contact"))
	for _, tc := range []struct{ form, id string }{
		{"contact", content.NewID()},
		{"contact", "not-an-id"},
		{"contact", ""},
		{"contact", "../" + s.ID},
		{"other", s.ID},
		{"Bad Form", s.ID},
		{"", s.ID},
		{"..", s.ID},
	} {
		_, err := r.Find(ctx, tc.form, tc.id)
		wantSubmissionNotFound(t, err, fmt.Sprintf("Find(%q, %q)", tc.form, tc.id))
		wantSubmissionNotFound(t, r.Delete(ctx, tc.form, tc.id), fmt.Sprintf("Delete(%q, %q)", tc.form, tc.id))
	}
	if _, err := r.Find(ctx, "contact", s.ID); err != nil {
		t.Fatalf("the submission is gone after failed lookups: %v", err)
	}
	list, err := r.List(ctx, storage.SubmissionQuery{Form: "nothing"})
	if err != nil || list == nil || len(list) != 0 {
		t.Errorf("List of a form without submissions = %v, %v; want empty", list, err)
	}
	if n := countSubmissions(t, r, ctx, storage.SubmissionQuery{Form: "nothing"}); n != 0 {
		t.Errorf("Count = %d", n)
	}
}

func testSubmissionOrdering(t *testing.T, r storage.SubmissionRepository, ctx context.Context) {
	var ids []string
	for range 7 {
		ids = append(ids, saveSubmission(t, r, ctx, newSubmission("contact")).ID)
	}
	slices.Sort(ids)
	slices.Reverse(ids)
	list := listSubmissions(t, r, ctx, storage.SubmissionQuery{Form: "contact"})
	if got := submissionIDs(list); !slices.Equal(got, ids) {
		t.Fatalf("List = %v, want newest first %v", got, ids)
	}
	// IDs saved out of order (as an import saves them) still list by ID.
	early := newSubmission("contact")
	early.ID = "00000000000000000000000001"
	saveSubmission(t, r, ctx, early)
	late := newSubmission("contact")
	late.ID = "7ZZZZZZZZZZZZZZZZZZZZZZZZZ"
	saveSubmission(t, r, ctx, late)
	list = listSubmissions(t, r, ctx, storage.SubmissionQuery{Form: "contact"})
	if list[0].ID != late.ID || list[len(list)-1].ID != early.ID || len(list) != 9 {
		t.Fatalf("List's ends are %s and %s of %d, want %s and %s of 9", list[0].ID, list[len(list)-1].ID, len(list), late.ID, early.ID)
	}
}

func testSubmissionPagination(t *testing.T, r storage.SubmissionRepository, ctx context.Context) {
	var ids []string
	for i := 1; i <= 5; i++ {
		s := newSubmission("contact")
		s.ID = subID(i)
		saveSubmission(t, r, ctx, s)
		ids = append([]string{s.ID}, ids...)
	}
	for _, tc := range []struct {
		q    storage.SubmissionQuery
		want []string
	}{
		{storage.SubmissionQuery{Form: "contact", Limit: 2}, ids[:2]},
		{storage.SubmissionQuery{Form: "contact", Limit: 2, Offset: 2}, ids[2:4]},
		{storage.SubmissionQuery{Form: "contact", Limit: 2, Offset: 4}, ids[4:]},
		{storage.SubmissionQuery{Form: "contact", Limit: 2, Offset: 5}, nil},
		{storage.SubmissionQuery{Form: "contact", Limit: 2, Offset: 50}, nil},
		{storage.SubmissionQuery{Form: "contact", Offset: 3}, ids[3:]},
		{storage.SubmissionQuery{Form: "contact", Limit: 10}, ids},
		{storage.SubmissionQuery{Form: "contact", Limit: -1, Offset: -1}, ids},
	} {
		got := submissionIDs(listSubmissions(t, r, ctx, tc.q))
		if !slices.Equal(got, tc.want) && (len(got) != 0 || len(tc.want) != 0) {
			t.Errorf("List(%+v) = %v, want %v", tc.q, got, tc.want)
		}
		// Count ignores Limit and Offset.
		if n := countSubmissions(t, r, ctx, tc.q); n != 5 {
			t.Errorf("Count(%+v) = %d, want 5", tc.q, n)
		}
	}
}

// filterFixture saves the submissions the filter tests select among and
// returns their IDs by number. Number n was made n hours after subEpoch.
//
//	n  form     site     status     fake  finalized
//	1  contact  default  submitted  no    yes
//	2  contact  default  spam       no    no
//	3  contact  default  submitted  yes   yes
//	4  contact  no       submitted  no    no
//	5  contact  no       spam       yes   no
//	6  contact  sv       submitted  no    yes
//	7  contact  default  submitted  no    no
//	8  contact  default  spam       yes   no
//	9  other    default  submitted  no    yes
func filterFixture(t *testing.T, r storage.SubmissionRepository, ctx context.Context) {
	t.Helper()
	for _, row := range []struct {
		n         int
		form      string
		site      string
		status    string
		fake      bool
		finalized bool
	}{
		{1, "contact", "", "submitted", false, true},
		{2, "contact", "", "spam", false, false},
		{3, "contact", "", "submitted", true, true},
		{4, "contact", "no", "submitted", false, false},
		{5, "contact", "no", "spam", true, false},
		{6, "contact", "sv", "submitted", false, true},
		{7, "contact", "", "submitted", false, false},
		{8, "contact", "", "spam", true, false},
		{9, "other", "", "submitted", false, true},
	} {
		created := subEpoch.Add(time.Duration(row.n) * time.Hour)
		var finalized *time.Time
		if row.finalized {
			at := created.Add(time.Minute)
			finalized = &at
		}
		saveSubmission(t, r, ctx, &content.Submission{
			ID: subID(row.n), Form: row.form, Site: row.site, Status: row.status, Fake: row.fake,
			CreatedAt: created, FinalizedAt: finalized, Data: map[string]any{"n": int64(row.n)},
		})
	}
}

func ptr[T any](v T) *T { return &v }

func testSubmissionFilters(t *testing.T, r storage.SubmissionRepository, ctx context.Context) {
	filterFixture(t, r, ctx)
	hour := func(n int) time.Time { return subEpoch.Add(time.Duration(n) * time.Hour) }
	all := content.AllSites
	for _, tc := range []struct {
		name string
		q    storage.SubmissionQuery
		want []int
	}{
		{"a form, default site", storage.SubmissionQuery{Form: "contact"}, []int{8, 7, 3, 2, 1}},
		{"a site", storage.SubmissionQuery{Form: "contact", Site: "no"}, []int{5, 4}},
		{"another site", storage.SubmissionQuery{Form: "contact", Site: "sv"}, []int{6}},
		{"a site without any", storage.SubmissionQuery{Form: "contact", Site: "dk"}, nil},
		{"every site", storage.SubmissionQuery{Form: "contact", Site: all}, []int{8, 7, 6, 5, 4, 3, 2, 1}},
		{"status submitted", storage.SubmissionQuery{Form: "contact", Site: all, Status: "submitted"}, []int{7, 6, 4, 3, 1}},
		{"status spam", storage.SubmissionQuery{Form: "contact", Site: all, Status: "spam"}, []int{8, 5, 2}},
		{"status in the default site", storage.SubmissionQuery{Form: "contact", Status: "submitted"}, []int{7, 3, 1}},
		{"fake", storage.SubmissionQuery{Form: "contact", Site: all, Fake: ptr(true)}, []int{8, 5, 3}},
		{"not fake", storage.SubmissionQuery{Form: "contact", Site: all, Fake: ptr(false)}, []int{7, 6, 4, 2, 1}},
		{"fake or not", storage.SubmissionQuery{Form: "contact", Site: all, Fake: nil}, []int{8, 7, 6, 5, 4, 3, 2, 1}},
		{"since is inclusive", storage.SubmissionQuery{Form: "contact", Site: all, Since: hour(3)}, []int{8, 7, 6, 5, 4, 3}},
		{"before is exclusive", storage.SubmissionQuery{Form: "contact", Site: all, Before: hour(3)}, []int{2, 1}},
		{"a period", storage.SubmissionQuery{Form: "contact", Site: all, Since: hour(3), Before: hour(6)}, []int{5, 4, 3}},
		{"an empty period", storage.SubmissionQuery{Form: "contact", Site: all, Since: hour(6), Before: hour(6)}, nil},
		{"since a moment into a second", storage.SubmissionQuery{Form: "contact", Site: all, Since: hour(3).Add(500 * time.Millisecond)}, []int{8, 7, 6, 5, 4}},
		{"before a moment into a second", storage.SubmissionQuery{Form: "contact", Site: all, Before: hour(3).Add(500 * time.Millisecond)}, []int{3, 2, 1}},
		{"since in another zone", storage.SubmissionQuery{Form: "contact", Site: all, Since: hour(7).In(time.FixedZone("X", 5*3600))}, []int{8, 7}},
		{"everything", storage.SubmissionQuery{Form: "contact", Site: all, Status: "spam", Fake: ptr(true), Since: hour(8), Before: hour(9)}, []int{8}},
		{"status and fake", storage.SubmissionQuery{Form: "contact", Status: "spam", Fake: ptr(true)}, []int{8}},
		{"status and fake in a site", storage.SubmissionQuery{Form: "contact", Site: "no", Status: "spam", Fake: ptr(true)}, []int{5}},
		{"status, fake, and time that exclude", storage.SubmissionQuery{Form: "contact", Site: all, Status: "spam", Fake: ptr(false), Since: hour(3)}, nil},
		{"fake and a period", storage.SubmissionQuery{Form: "contact", Site: all, Fake: ptr(false), Since: hour(2), Before: hour(7)}, []int{6, 4, 2}},
		{"every form", storage.SubmissionQuery{Site: all}, []int{9, 8, 7, 6, 5, 4, 3, 2, 1}},
		{"every form, default site", storage.SubmissionQuery{}, []int{9, 8, 7, 3, 2, 1}},
		{"every form, filtered", storage.SubmissionQuery{Site: all, Status: "submitted", Fake: ptr(false), Since: hour(4)}, []int{9, 7, 6, 4}},
		{"another form", storage.SubmissionQuery{Form: "other"}, []int{9}},
		{"filtered and paged", storage.SubmissionQuery{Form: "contact", Limit: 2, Offset: 1}, []int{7, 3}},
		{"filtered by status and paged", storage.SubmissionQuery{Form: "contact", Site: all, Status: "submitted", Limit: 2, Offset: 2}, []int{4, 3}},
		{"filtered by time and paged", storage.SubmissionQuery{Form: "contact", Site: all, Since: hour(2), Limit: 3, Offset: 5}, []int{3, 2}},
		{"before an ID", storage.SubmissionQuery{Form: "contact", Site: all, BeforeID: subID(5)}, []int{4, 3, 2, 1}},
		{"before an ID is exclusive", storage.SubmissionQuery{Form: "contact", Site: all, BeforeID: subID(1)}, nil},
		{"before an ID, filtered and paged", storage.SubmissionQuery{Form: "contact", Site: all, Status: "submitted", BeforeID: subID(7), Limit: 2, Offset: 1}, []int{4, 3}},
		{"unfinalized", storage.SubmissionQuery{Form: "contact", Site: all, Unfinalized: true}, []int{8, 7, 5, 4, 2}},
		{"unfinalized in the default site", storage.SubmissionQuery{Form: "contact", Unfinalized: true}, []int{8, 7, 2}},
		{"unfinalized, every form", storage.SubmissionQuery{Site: all, Unfinalized: true}, []int{8, 7, 5, 4, 2}},
		{"unfinalized real submissions before a time", storage.SubmissionQuery{Form: "contact", Site: all, Status: "submitted", Fake: ptr(false), Before: hour(7), Unfinalized: true}, []int{4}},
		{"unfinalized and paged", storage.SubmissionQuery{Form: "contact", Site: all, Unfinalized: true, Limit: 2, Offset: 1}, []int{7, 5}},
		{"unfinalized in another form", storage.SubmissionQuery{Form: "other", Unfinalized: true}, nil},
	} {
		var want []string
		for _, n := range tc.want {
			want = append(want, subID(n))
		}
		got := listSubmissions(t, r, ctx, tc.q)
		if ids := submissionIDs(got); !slices.Equal(ids, want) && (len(ids) != 0 || len(want) != 0) {
			t.Errorf("%s: List(%+v) = %v, want %v", tc.name, tc.q, ids, want)
		}
		// Count ignores Limit and Offset.
		unpaged := tc.q
		unpaged.Limit, unpaged.Offset = 0, 0
		wantCount := len(listSubmissions(t, r, ctx, unpaged))
		if n := countSubmissions(t, r, ctx, tc.q); n != wantCount {
			t.Errorf("%s: Count(%+v) = %d, want %d", tc.name, tc.q, n, wantCount)
		}
		// What a filter selects is what the query says, field by field.
		for _, s := range got {
			if !tc.q.Matches(s) {
				t.Errorf("%s: List returned %s, which the query's Matches refuses", tc.name, s.ID)
			}
		}
	}
	// A submission's own attributes come back as saved.
	got := listSubmissions(t, r, ctx, storage.SubmissionQuery{Form: "contact", Site: "no", Status: "spam", Fake: ptr(true)})
	if len(got) != 1 || got[0].Site != "no" || got[0].Status != "spam" || !got[0].Fake || !got[0].CreatedAt.Equal(hour(5)) || got[0].Data["n"] != int64(5) {
		t.Errorf("the filtered submission = %+v", got)
	}
	// A submission that is finalized no more is selected by Unfinalized
	// at once, and one finalized since is not, after a query that saw
	// them the other way round.
	unfinalized := storage.SubmissionQuery{Form: "contact", Unfinalized: true}
	listSubmissions(t, r, ctx, unfinalized)
	first, err := r.Find(ctx, "contact", subID(1))
	if err != nil {
		t.Fatal(err)
	}
	first.FinalizedAt = nil
	saveSubmission(t, r, ctx, first)
	seventh, err := r.Find(ctx, "contact", subID(7))
	if err != nil {
		t.Fatal(err)
	}
	done := hour(8)
	seventh.FinalizedAt = &done
	saveSubmission(t, r, ctx, seventh)
	if ids, want := submissionIDs(listSubmissions(t, r, ctx, unfinalized)), []string{subID(8), subID(2), subID(1)}; !slices.Equal(ids, want) {
		t.Errorf("after finalizing 7 and unfinalizing 1, Unfinalized lists %v, want %v", ids, want)
	}
}

func testSubmissionInvalidQueries(t *testing.T, r storage.SubmissionRepository, ctx context.Context) {
	filterFixture(t, r, ctx)
	for name, q := range map[string]storage.SubmissionQuery{
		"form":       {Form: "Bad Form"},
		"form path":  {Form: "../x"},
		"site":       {Form: "contact", Site: "No Way"},
		"site path":  {Form: "contact", Site: "../x"},
		"site value": {Form: "contact", Site: "values"},
		"status":     {Form: "contact", Status: "archived"},
	} {
		if _, err := r.List(ctx, q); err == nil {
			t.Errorf("List with an invalid %s: no error", name)
		}
		if _, err := r.Count(ctx, q); err == nil {
			t.Errorf("Count with an invalid %s: no error", name)
		}
		if _, err := r.DeleteWhere(ctx, q); err == nil {
			t.Errorf("DeleteWhere with an invalid %s: no error", name)
		}
	}
	if n := countSubmissions(t, r, ctx, storage.SubmissionQuery{Site: content.AllSites}); n != 9 {
		t.Fatalf("after invalid queries, %d submissions are left, want 9", n)
	}
}

func testSubmissionFormsIsolated(t *testing.T, r storage.SubmissionRepository, ctx context.Context) {
	// The same ID in two forms is not used by the suite: IDs are unique
	// across forms. Forms are told apart by their handle.
	a := saveSubmission(t, r, ctx, &content.Submission{Form: "alpha", Data: map[string]any{"form": "alpha"}})
	b1 := saveSubmission(t, r, ctx, &content.Submission{Form: "beta", Data: map[string]any{"form": "beta"}})
	b2 := saveSubmission(t, r, ctx, &content.Submission{Form: "beta", Site: "no", Data: map[string]any{"form": "beta"}})
	for _, tc := range []struct {
		form string
		want []string
	}{
		{"alpha", []string{a.ID}},
		{"beta", []string{b1.ID}},
	} {
		list := listSubmissions(t, r, ctx, storage.SubmissionQuery{Form: tc.form})
		if got := submissionIDs(list); !slices.Equal(got, tc.want) {
			t.Errorf("form %s lists %v, want %v", tc.form, got, tc.want)
		}
		for _, s := range list {
			if s.Form != tc.form || s.Data["form"] != tc.form {
				t.Errorf("form %s lists a submission of %s", tc.form, s.Form)
			}
		}
	}
	if _, err := r.Find(ctx, "alpha", b1.ID); err == nil {
		t.Error("Find of beta's submission in alpha: no error")
	}
	if n := countSubmissions(t, r, ctx, storage.SubmissionQuery{Form: "beta", Site: content.AllSites}); n != 2 {
		t.Errorf("beta has %d submissions in every site, want 2", n)
	}
	_ = b2
}

func testSubmissionDelete(t *testing.T, r storage.SubmissionRepository, ctx context.Context) {
	a := saveSubmission(t, r, ctx, newSubmission("contact"))
	b := saveSubmission(t, r, ctx, newSubmission("contact"))
	c := saveSubmission(t, r, ctx, &content.Submission{Form: "contact", Site: "no"})
	if err := r.Delete(ctx, "contact", a.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	_, err := r.Find(ctx, "contact", a.ID)
	wantSubmissionNotFound(t, err, "Find after Delete")
	wantSubmissionNotFound(t, r.Delete(ctx, "contact", a.ID), "Delete again")
	if got := submissionIDs(listSubmissions(t, r, ctx, storage.SubmissionQuery{Form: "contact"})); !slices.Equal(got, []string{b.ID}) {
		t.Errorf("after Delete, List = %v, want [%s]", got, b.ID)
	}
	// A submission in another site is deleted by its ID alone.
	if err := r.Delete(ctx, "contact", c.ID); err != nil {
		t.Fatalf("Delete of a submission in a site: %v", err)
	}
	if n := countSubmissions(t, r, ctx, storage.SubmissionQuery{Form: "contact", Site: content.AllSites}); n != 1 {
		t.Errorf("after deleting two, Count = %d, want 1", n)
	}
}

func testSubmissionDeleteWhere(t *testing.T, r storage.SubmissionRepository, ctx context.Context) {
	filterFixture(t, r, ctx)
	all := content.AllSites
	total := func() int { return countSubmissions(t, r, ctx, storage.SubmissionQuery{Site: all}) }
	// A query without a form is refused, and deletes nothing.
	for _, q := range []storage.SubmissionQuery{{}, {Site: all}, {Status: "spam", Site: all}} {
		if n, err := r.DeleteWhere(ctx, q); err == nil || n != 0 {
			t.Errorf("DeleteWhere(%+v) = %d, %v; want an error", q, n, err)
		}
	}
	if total() != 9 {
		t.Fatalf("a refused DeleteWhere deleted submissions: %d left", total())
	}
	// Nothing matches.
	if n, err := r.DeleteWhere(ctx, storage.SubmissionQuery{Form: "nothing"}); err != nil || n != 0 {
		t.Errorf("DeleteWhere of an unknown form = %d, %v", n, err)
	}
	if n, err := r.DeleteWhere(ctx, storage.SubmissionQuery{Form: "contact", Site: "dk"}); err != nil || n != 0 {
		t.Errorf("DeleteWhere of a site without any = %d, %v", n, err)
	}
	// A filter, ignoring Limit and Offset: spam in every site is 8, 5, 2.
	n, err := r.DeleteWhere(ctx, storage.SubmissionQuery{Form: "contact", Site: all, Status: "spam", Limit: 1, Offset: 1})
	if err != nil || n != 3 {
		t.Fatalf("DeleteWhere(spam) = %d, %v; want 3", n, err)
	}
	if got := submissionIDs(listSubmissions(t, r, ctx, storage.SubmissionQuery{Site: all})); !slices.Equal(got, []string{subID(9), subID(7), subID(6), subID(4), subID(3), subID(1)}) {
		t.Fatalf("after deleting spam, %v are left", got)
	}
	// A time filter, in the default site only.
	n, err = r.DeleteWhere(ctx, storage.SubmissionQuery{Form: "contact", Before: subEpoch.Add(4 * time.Hour)})
	if err != nil || n != 2 {
		t.Fatalf("DeleteWhere(before 4h) = %d, %v; want 2 (submissions 1 and 3)", n, err)
	}
	// Fake ones, then the rest of a site.
	if n, err = r.DeleteWhere(ctx, storage.SubmissionQuery{Form: "contact", Site: all, Fake: ptr(true)}); err != nil || n != 0 {
		t.Fatalf("DeleteWhere(fake) = %d, %v; want 0, the fake ones are gone", n, err)
	}
	if n, err = r.DeleteWhere(ctx, storage.SubmissionQuery{Form: "contact", Site: "no"}); err != nil || n != 1 {
		t.Fatalf("DeleteWhere(site no) = %d, %v; want 1", n, err)
	}
	if got := submissionIDs(listSubmissions(t, r, ctx, storage.SubmissionQuery{Site: all})); !slices.Equal(got, []string{subID(9), subID(7), subID(6)}) {
		t.Fatalf("after the deletes, %v are left", got)
	}
	// Everything of a form: another form is untouched.
	if n, err = r.DeleteWhere(ctx, storage.SubmissionQuery{Form: "contact", Site: all}); err != nil || n != 2 {
		t.Fatalf("DeleteWhere(contact) = %d, %v; want 2", n, err)
	}
	if got := submissionIDs(listSubmissions(t, r, ctx, storage.SubmissionQuery{Site: all})); !slices.Equal(got, []string{subID(9)}) {
		t.Fatalf("after emptying a form, %v are left, want only the other form's", got)
	}
}

func testSubmissionForms(t *testing.T, r storage.SubmissionRepository, ctx context.Context) {
	forms, err := r.Forms(ctx)
	if err != nil || forms == nil || len(forms) != 0 {
		t.Fatalf("Forms of an empty repository = %v, %v; want empty", forms, err)
	}
	var contact *content.Submission
	for _, f := range []string{"newsletter", "contact", "contact", "alpha"} {
		s := saveSubmission(t, r, ctx, newSubmission(f))
		if f == "contact" {
			contact = s
		}
	}
	// A form with submissions only in another site counts.
	saveSubmission(t, r, ctx, &content.Submission{Form: "zeta", Site: "no"})
	forms, err = r.Forms(ctx)
	if err != nil || !slices.Equal(forms, []string{"alpha", "contact", "newsletter", "zeta"}) {
		t.Fatalf("Forms = %v, %v; want sorted handles", forms, err)
	}
	if err := r.Delete(ctx, "contact", contact.ID); err != nil {
		t.Fatal(err)
	}
	if forms, _ = r.Forms(ctx); !slices.Equal(forms, []string{"alpha", "contact", "newsletter", "zeta"}) {
		t.Fatalf("a form with a submission left is in Forms: %v", forms)
	}
	if _, err := r.DeleteWhere(ctx, storage.SubmissionQuery{Form: "contact", Site: content.AllSites}); err != nil {
		t.Fatal(err)
	}
	if forms, _ = r.Forms(ctx); !slices.Equal(forms, []string{"alpha", "newsletter", "zeta"}) {
		t.Fatalf("a form without submissions is in Forms: %v", forms)
	}
}

func testSubmissionReturnsCopies(t *testing.T, r storage.SubmissionRepository, ctx context.Context) {
	finalized := time.Date(2026, 12, 11, 9, 30, 0, 0, time.UTC)
	s := &content.Submission{
		Form: "contact", FinalizedAt: &finalized,
		Data: map[string]any{"name": "Ada", "tags": []string{"a"}, "files": []any{map[string]any{"name": "x"}}, "nested": map[string]any{"k": "v"}},
	}
	saveSubmission(t, r, ctx, s)
	// Changing what was saved does not change the store.
	s.Data["name"] = "Mutated"
	s.Data["files"].([]any)[0].(map[string]any)["name"] = "Mutated"
	s.Data["nested"].(map[string]any)["k"] = "Mutated"
	finalized = finalized.Add(time.Hour)
	// Nor does changing what was returned.
	got, err := r.Find(ctx, "contact", s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Data["name"] != "Ada" || got.FinalizedAt == nil || !got.FinalizedAt.Equal(time.Date(2026, 12, 11, 9, 30, 0, 0, time.UTC)) {
		t.Fatalf("changing a saved submission changed the store: %+v", got)
	}
	got.Data["name"] = "Mutated"
	got.Data["files"].([]any)[0].(map[string]any)["name"] = "Mutated"
	got.Data["nested"].(map[string]any)["k"] = "Mutated"
	got.Data["tags"].([]string)[0] = "Mutated"
	*got.FinalizedAt = got.FinalizedAt.Add(time.Hour)
	got.Status = content.SubmissionSpam
	list := listSubmissions(t, r, ctx, storage.SubmissionQuery{Form: "contact"})
	list[0].Data["name"] = "Mutated"
	again, err := r.Find(ctx, "contact", s.ID)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"name": "Ada", "tags": []string{"a"}, "files": []any{map[string]any{"name": "x"}}, "nested": map[string]any{"k": "v"}}
	if !reflect.DeepEqual(again.Data, want) || again.Status != content.SubmissionSubmitted || !again.FinalizedAt.Equal(time.Date(2026, 12, 11, 9, 30, 0, 0, time.UTC)) {
		t.Errorf("changing a returned submission changed the store: %+v", again)
	}
}

func testSubmissionConcurrentSaves(t *testing.T, r storage.SubmissionRepository, ctx context.Context) {
	const n = 24
	var wg sync.WaitGroup
	ids := make([]string, n)
	errs := make([]error, n)
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s := &content.Submission{Form: "contact", Data: map[string]any{"i": int64(i)}}
			if i%3 == 0 {
				s.Site = "no"
			}
			errs[i] = r.Save(ctx, s)
			ids[i] = s.ID
		}()
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("Save %d: %v", i, err)
		}
	}
	if got := countSubmissions(t, r, ctx, storage.SubmissionQuery{Form: "contact", Site: content.AllSites}); got != n {
		t.Fatalf("Count = %d, want all %d concurrent saves kept", got, n)
	}
	list := listSubmissions(t, r, ctx, storage.SubmissionQuery{Form: "contact", Site: content.AllSites})
	seen := map[int64]bool{}
	for _, s := range list {
		seen[s.Data["i"].(int64)] = true
	}
	if len(list) != n || len(seen) != n {
		t.Fatalf("List holds %d submissions of %d distinct, want %d", len(list), len(seen), n)
	}
	slices.Sort(ids)
	if got := submissionIDs(list); !slices.Equal(slices.Sorted(slices.Values(got)), ids) {
		t.Fatalf("the IDs Save assigned are not the IDs stored")
	}
	// Concurrent replacements of one submission leave one.
	s := saveSubmission(t, r, ctx, newSubmission("replaced"))
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c := s.Clone()
			c.Data = map[string]any{"i": int64(i)}
			errs[i] = r.Save(ctx, c)
		}()
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("replacing %d: %v", i, err)
		}
	}
	if got := countSubmissions(t, r, ctx, storage.SubmissionQuery{Form: "replaced", Site: content.AllSites}); got != 1 {
		t.Fatalf("after concurrent replacements, Count = %d, want 1", got)
	}
}

func testSubmissionConcurrentLimit(t *testing.T, r storage.SubmissionRepository, ctx context.Context) {
	limited, ok := r.(storage.LimitedSubmissionRepository)
	if !ok {
		t.Skip("optional admission check unavailable")
	}
	const writers = 8
	var wg sync.WaitGroup
	start := make(chan struct{})
	var saved [writers]bool
	var errs [writers]error
	for i := range writers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sub := newSubmission("seats")
			if i%2 == 0 {
				sub.Site = "no"
			}
			<-start
			saved[i], errs[i] = limited.SaveWithinLimit(ctx, sub, time.Time{}, 1)
		}()
	}
	close(start)
	wg.Wait()
	n := 0
	for i, err := range errs {
		if err != nil {
			t.Fatalf("writer %d: %v", i, err)
		}
		if saved[i] {
			n++
		}
	}
	if got := countSubmissions(t, r, ctx, storage.SubmissionQuery{Form: "seats", Site: content.AllSites}); n != 1 || got != 1 {
		t.Fatalf("accepted %d, stored %d, want one across all sites", n, got)
	}
}
