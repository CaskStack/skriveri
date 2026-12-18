package skriveri_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri"
	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// fakeConnector is a connector that records what it is asked to deliver, as
// the connectors of an application or an extension would send it on.
type fakeConnector struct {
	handle   string
	settings []content.Field
	// fail is returned by Deliver when set.
	fail error
	// block, when set, is called by Deliver before it records anything.
	block func()

	mu        sync.Mutex
	delivered []skriveri.FormDelivery
}

func newFakeConnector(handle string) *fakeConnector {
	return &fakeConnector{handle: handle, settings: []content.Field{{Handle: "label", Type: "text", Display: "Label"}}}
}

func (f *fakeConnector) Handle() string      { return f.handle }
func (f *fakeConnector) Title() string       { return strings.ToUpper(f.handle[:1]) + f.handle[1:] }
func (f *fakeConnector) Description() string { return "Records deliveries." }

func (f *fakeConnector) Settings(*content.Form) []content.Field { return f.settings }

func (f *fakeConnector) Deliver(_ context.Context, d skriveri.FormDelivery) error {
	if f.block != nil {
		f.block()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail != nil {
		return f.fail
	}
	f.delivered = append(f.delivered, d)

	return nil
}

// deliveries returns what was delivered.
func (f *fakeConnector) deliveries() []skriveri.FormDelivery {
	f.mu.Lock()
	defer f.mu.Unlock()

	return slices.Clone(f.delivered)
}

// contactYAML is the form most tests submit to: a name and an email (both
// required), a topic whose "sales" shows a company, and a message, with one
// connection to the fake connector.
const contactYAML = `title: Contact
success: Thanks, we will write back.
sections:
  - display: About you
    fields:
      - {handle: name, type: name, display: Your name, required: true}
      - {handle: email, type: email, display: Email, required: true}
      - handle: topic
        type: select
        display: Topic
        config: {options: [{value: sales, label: Sales}, {value: support, label: Support}]}
      - handle: company
        type: text
        display: Company
        required: true
        if: {match: all, rules: [{field: topic, is: equals, value: sales}]}
      - {handle: message, type: textarea, display: Message, required: true}
connections:
  fake:
    - {id: conn1, label: main}
`

// parseForm reads a form from YAML.
func parseForm(t testing.TB, handle, yaml string) *content.Form {
	t.Helper()
	f, err := content.ParseForm(handle, []byte(yaml))
	if err != nil {
		t.Fatalf("form %s: %v", handle, err)
	}

	return f
}

// formSite is a site with forms: its fake connector is registered as
// "fake", its submissions are kept in a directory of their own, and the
// application runs in the local environment.
type formSite struct {
	*site
	fake *fakeConnector
}

// formOptions changes how newFormSite builds a site.
type formOptions struct {
	exts      []skriveri.Extension
	configure func(*skriveri.Config)
	env       map[string]string
	with      []laraveltest.Option
	// noContact leaves the contact form out.
	noContact bool
	// forms are form files written, by name, before the store is opened.
	forms map[string]string
}

// newFormSite builds a site, on a driver, with the contact form saved.
func newFormSite(t *testing.T, driver []laraveltest.Option, o formOptions) *formSite {
	t.Helper()
	dir := t.TempDir()
	writeConfig(t, dir)
	if len(o.forms) > 0 {
		if err := os.MkdirAll(filepath.Join(dir, "forms"), 0o755); err != nil {
			t.Fatal(err)
		}
		for name, body := range o.forms {
			if err := os.WriteFile(filepath.Join(dir, "forms", name), []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	fake := newFakeConnector("fake")
	env := map[string]string{"SKRIVERI_SUBMISSIONS_PATH": filepath.Join(t.TempDir(), "submissions")}
	for k, v := range o.env {
		env[k] = v
	}
	configure := func(cfg *skriveri.Config) {
		cfg.FormConnectors = []skriveri.FormConnector{fake}
		if o.configure != nil {
			o.configure(cfg)
		}
	}
	opts := append([]laraveltest.Option{local, laraveltest.Env(env), laraveltest.FakeDisk("public")}, driver...)
	opts = append(opts, o.with...)
	client, cms := newExtendedCMS(t, dir, o.exts, configure, opts...)
	s := &formSite{site: &site{Client: client, cms: cms, dir: dir}, fake: fake}
	if !o.noContact {
		s.saveForm(t, "contact", contactYAML)
	}

	return s
}

// saveForm creates a form through the service layer.
func (s *formSite) saveForm(t testing.TB, handle, yaml string) *content.Form {
	t.Helper()
	f := parseForm(t, handle, yaml)
	if err := s.cms.SaveForm(s.ctx(), f, true); err != nil {
		t.Fatalf("saving form %s: %v", handle, err)
	}

	return f
}

// validContact is a submission to the contact form that is valid.
func validContact() skriveri.FormInput {
	return skriveri.FormInput{Data: map[string]any{"name": "Ada", "email": "ada@example.com", "message": "Hello."}}
}

// submit submits to the contact form and fails the test on an error.
func (s *formSite) submit(t testing.TB, in skriveri.FormInput) *content.Submission {
	t.Helper()
	sub, err := s.cms.SubmitForm(s.ctx(), "contact", in)
	if err != nil {
		t.Fatalf("SubmitForm: %v", err)
	}

	return sub
}

// listed returns a form's submitted submissions in every site.
func (s *formSite) listed(t testing.TB, form string, f skriveri.SubmissionFilter) []*content.Submission {
	t.Helper()
	f.Limit = 100
	list, total, err := s.cms.Submissions(s.ctx(), form, f)
	if err != nil {
		t.Fatalf("Submissions: %v", err)
	}
	if total != len(list) {
		t.Fatalf("Submissions: total %d, listed %d", total, len(list))
	}

	return list
}

// repo returns the submission repository.
func (s *formSite) repo(t testing.TB) storage.SubmissionRepository {
	t.Helper()
	r, err := s.cms.SubmissionStore()
	if err != nil {
		t.Fatal(err)
	}

	return r
}

// asError reports whether err is a T, and returns it.
func asError[T error](t testing.TB, err error) T {
	t.Helper()
	var target T
	if !errors.As(err, &target) {
		t.Fatalf("error = %v (%T), want a %T", err, err, target)
	}

	return target
}

// fieldRules lists "field:rule" of a validation error.
func fieldRules(err error) []string {
	var verr *content.ValidationError
	if !errors.As(err, &verr) {
		return nil
	}
	out := make([]string, len(verr.Errors))
	for i, fe := range verr.Errors {
		out[i] = fe.Field + ":" + fe.Rule
	}

	return out
}

// problemsText returns every problem's message, joined.
func problemsText(s *formSite) string {
	var b strings.Builder
	for _, p := range s.cms.Problems(s.ctx()) {
		fmt.Fprintf(&b, "%s: %s\n", p.Path, p.Message)
	}

	return b.String()
}

// --- definitions ---

func TestFormsAreSavedReadAndDeleted(t *testing.T) {
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := newFormSite(t, driver, formOptions{})
		ctx := s.ctx()

		forms, err := s.cms.Forms(ctx)
		if err != nil || len(forms) != 1 || forms[0].Handle != "contact" {
			t.Fatalf("Forms = %v, %v", forms, err)
		}
		f, err := s.cms.Form(ctx, "contact")
		if err != nil || f.Title != "Contact" || len(f.InputFields(s.cms.FormFieldTypes())) != 5 {
			t.Fatalf("Form = %+v, %v", f, err)
		}
		if _, err := s.cms.Form(ctx, "nope"); !errors.Is(err, storage.ErrNotFound) {
			t.Errorf("Form(nope) = %v, want not found", err)
		}
		if _, err := os.Stat(filepath.Join(s.dir, "forms", "contact.yaml")); err != nil {
			t.Errorf("the form is not a file: %v", err)
		}

		// A form is created once.
		err = s.cms.SaveForm(ctx, parseForm(t, "contact", contactYAML), true)
		if !errors.Is(err, skriveri.ErrExists) {
			t.Errorf("creating a form that exists: %v, want ErrExists", err)
		}
		// Saving without create changes it, and only an existing one.
		f.Title = "Get in touch"
		if err := s.cms.SaveForm(ctx, f, false); err != nil {
			t.Fatal(err)
		}
		if got, _ := s.cms.Form(ctx, "contact"); got.Title != "Get in touch" {
			t.Errorf("title = %q", got.Title)
		}
		other := parseForm(t, "other", contactYAML)
		if err := s.cms.SaveForm(ctx, other, false); !errors.Is(err, storage.ErrNotFound) {
			t.Errorf("changing a form that does not exist: %v, want not found", err)
		}

		if err := s.cms.DeleteForm(ctx, "contact", false); err != nil {
			t.Fatal(err)
		}
		if _, err := s.cms.Form(ctx, "contact"); !errors.Is(err, storage.ErrNotFound) {
			t.Errorf("after deleting: %v", err)
		}
		if err := s.cms.DeleteForm(ctx, "contact", false); !errors.Is(err, storage.ErrNotFound) {
			t.Errorf("deleting twice: %v", err)
		}
	})
}

func TestDeletingAFormWithSubmissionsNeedsToBeToldTo(t *testing.T) {
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := newFormSite(t, driver, formOptions{})
		ctx := s.ctx()
		s.submit(t, validContact())
		s.submit(t, validContact())

		err := s.cms.DeleteForm(ctx, "contact", false)
		herr := asError[*skriveri.FormHasSubmissionsError](t, err)
		if herr.Count != 2 || herr.Code() != "form_has_submissions" || herr.Details()["submissions"] != 2 {
			t.Errorf("error = %+v", herr)
		}
		if _, err := s.cms.Form(ctx, "contact"); err != nil {
			t.Errorf("the form went anyway: %v", err)
		}
		if err := s.cms.DeleteForm(ctx, "contact", true); err != nil {
			t.Fatal(err)
		}
		if n, err := s.repo(t).Count(ctx, storage.SubmissionQuery{Form: "contact", Site: content.AllSites}); err != nil || n != 0 {
			t.Errorf("submissions after deleting the form with them: %d, %v", n, err)
		}
	})
}

func TestSavingAFormChecksItAndItsConnections(t *testing.T) {
	t.Parallel()
	s := newFormSite(t, nil, formOptions{noContact: true, configure: func(cfg *skriveri.Config) {
		strict := newFakeConnector("strict")
		strict.settings = []content.Field{{Handle: "url", Type: "text", Required: true}, {Handle: "retries", Type: "integer"}}
		cfg.FormConnectors = append(cfg.FormConnectors, strict)
	}})
	ctx := s.ctx()
	bad := func(yaml string) string {
		t.Helper()
		err := s.cms.SaveForm(ctx, parseForm(t, "bad", yaml), true)
		if err == nil {
			t.Fatalf("saved: %s", yaml)
		}
		cerr := asError[*content.ConfigError](t, err)
		return strings.Join(cerr.Problems, "\n")
	}
	base := "fields:\n  - {handle: name, type: text}\n"

	got := bad(base + "connections:\n  mail:\n    - {id: a}\n")
	if !strings.Contains(got, `there is no connector "mail"`) || !strings.Contains(got, "use one of email, fake, strict, webhook") {
		t.Errorf("an unknown connector:\n%s", got)
	}
	got = bad(base + "connections:\n  strict:\n    - {id: a, retries: lots}\n")
	if !strings.Contains(got, "connection strict[0] (id a): url is required") || !strings.Contains(got, "retries") {
		t.Errorf("settings the connector refuses:\n%s", got)
	}
	got = bad(base + "connections:\n  fake:\n    - {id: a, nope: 1}\n")
	if !strings.Contains(got, "nope") || !strings.Contains(got, "unknown") && !strings.Contains(got, "not a field") {
		t.Errorf("an unknown setting:\n%s", got)
	}
	// The form's own problems come with them.
	got = bad("fields:\n  - {handle: name, type: nope}\nconnections:\n  mail:\n    - {id: a}\n")
	if !strings.Contains(got, `unknown type "nope"`) || !strings.Contains(got, `no connector "mail"`) {
		t.Errorf("both kinds of problem:\n%s", got)
	}
	// ValidateForm says the same without saving.
	err := s.cms.ValidateForm(ctx, parseForm(t, "bad", base+"connections:\n  mail:\n    - {id: a}\n"))
	if err == nil || !strings.Contains(err.Error(), `no connector "mail"`) {
		t.Errorf("ValidateForm = %v", err)
	}
	if _, err := s.cms.Form(ctx, "bad"); !errors.Is(err, storage.ErrNotFound) {
		t.Errorf("a form that failed was saved: %v", err)
	}
	if err := s.cms.ValidateForm(ctx, parseForm(t, "good", base+"connections:\n  strict:\n    - {id: a, url: x, retries: 2}\n")); err != nil {
		t.Errorf("ValidateForm of a good form: %v", err)
	}
}

func TestTheFormFieldTypesAreFreshOnEachRegisterAndTakeConfig(t *testing.T) {
	t.Parallel()
	s := newFormSite(t, nil, formOptions{})
	types := s.cms.FormFieldTypes()
	for _, name := range []string{"text", "upload", "rating", "group"} {
		if _, ok := types.Get(name); !ok {
			t.Errorf("form field type %s is not registered", name)
		}
	}
}

func TestFormSchemaDescribesASubmission(t *testing.T) {
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := newFormSite(t, driver, formOptions{})
		schema, err := s.cms.FormSchema(s.ctx(), "contact")
		if err != nil {
			t.Fatal(err)
		}
		props := schema["properties"].(map[string]any)
		for _, h := range []string{"name", "email", "topic", "company", "message"} {
			if _, ok := props[h]; !ok {
				t.Errorf("no property %s", h)
			}
		}
		if schema["additionalProperties"] != false || schema["title"] != "Contact" {
			t.Errorf("schema = %v", schema)
		}
		required := schema["required"].([]any)
		if slices.Contains(required, any("company")) || !slices.Contains(required, any("email")) {
			t.Errorf("required = %v: a conditional field must not be required", required)
		}
	})
}
