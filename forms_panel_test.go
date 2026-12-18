package skriveri_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"go.laravel.com/laraveltest"
	"go.laravel.com/web"
	"go.laravel.com/webtest"

	"github.com/caskstack/skriveri"
	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// formPanelRoles are the roles of the forms panel's tests: reader may view
// every form's submissions, moderator may mark and delete them, builder may
// configure forms, and creator may create them (and view contact's).
var formPanelRoles = fakeRoles{
	"reader":    {"view submissions"},
	"moderator": {"edit submissions", "delete submissions"},
	"builder":   {"view submissions", "configure forms"},
	"creator":   {"create forms", "view contact submissions"},
	"marker":    {"edit contact submissions"},
}

// formPanelSite is a form site, with the contact form, whose panel users
// hold the roles the X-Roles header lists.
func formPanelSite(t *testing.T, driver []laraveltest.Option, o formOptions) *formSite {
	t.Helper()
	o.exts = append(o.exts, formPanelRoles)
	configure := o.configure
	o.configure = func(cfg *skriveri.Config) {
		cfg.User = func(r *web.Request) (skriveri.User, error) {
			return skriveri.User{ID: "u1", Name: "Ada"}, nil
		}
		if configure != nil {
			configure(cfg)
		}
	}

	return newFormSite(t, driver, o)
}

// as returns an Inertia client with the roles.
func (s *formSite) inertia(roles string) *inertiaClient {
	return &inertiaClient{asInertia(s.with(roles)).From("/cp/forms")}
}

// inertiaClient is a client that sends what the panel's Inertia pages send:
// a JSON body, and an Accept header that asks for a page, not for JSON.
type inertiaClient struct{ *laraveltest.Client }

func (c *inertiaClient) send(method, path string, body any) *webtest.Response {
	var raw []byte
	if body != nil {
		var err error
		if raw, err = json.Marshal(body); err != nil {
			panic(err)
		}
	}
	req := httptest.NewRequest(method, path, bytes.NewReader(raw))
	if raw != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	return c.Do(req)
}

// from returns the client sending its requests from the page at path.
func (c *inertiaClient) from(path string) *inertiaClient {
	return &inertiaClient{c.From(path)}
}

// PostJSON sends body as JSON the way an Inertia visit does.
func (c *inertiaClient) PostJSON(path string, body any) *webtest.Response {
	return c.send(http.MethodPost, path, body)
}

// PutJSON sends body as JSON the way an Inertia visit does.
func (c *inertiaClient) PutJSON(path string, body any) *webtest.Response {
	return c.send(http.MethodPut, path, body)
}

// DeleteJSON sends an optional body as JSON the way an Inertia visit does.
func (c *inertiaClient) DeleteJSON(path string, body ...any) *webtest.Response {
	if len(body) > 0 {
		return c.send(http.MethodDelete, path, body[0])
	}

	return c.send(http.MethodDelete, path, nil)
}

// fill submits n valid submissions to the contact form, each with its own
// name, and returns them newest first.
func (s *formSite) fill(t testing.TB, n int) []*content.Submission {
	t.Helper()
	var out []*content.Submission
	for i := 1; i <= n; i++ {
		s.Travel(time.Second)
		in := validContact()
		in.Data["name"] = fmt.Sprintf("Visitor %02d", i)
		out = append([]*content.Submission{s.submit(t, in)}, out...)
	}

	return out
}

func TestTheFormsIndexListsTheFormsWithTheirCounts(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := formPanelSite(t, driver, formOptions{})
		s.saveForm(t, "survey", "title: Survey\nstore: false\nfields:\n  - {handle: q, type: text}\nconnections:\n  fake:\n    - {id: c1}\n")
		made := s.fill(t, 3)
		if _, err := s.cms.MarkSubmission(s.ctx(), "contact", made[0].ID, true); err != nil {
			t.Fatal(err)
		}

		page := s.inertia("super").Get("/cp/forms").AssertOK().AssertJSONPath("component", "Forms/Index").
			AssertProp("permissions", map[string]any{"create": true}).
			AssertProp("forms.0.handle", "contact").
			AssertProp("forms.0.title", "Contact").
			AssertProp("forms.0.stores", true).
			AssertProp("forms.0.count", 2).
			AssertProp("forms.0.spam", 1).
			AssertProp("forms.0.can", map[string]any{"view": true, "edit": true, "delete": true, "configure": true}).
			AssertProp("forms.1.handle", "survey").
			AssertProp("forms.1.stores", false).
			AssertProp("forms.1.count", 0).
			AssertProp("forms.1.latest", nil).
			AssertProp("nav.forms", []map[string]any{{"handle": "contact", "title": "Contact"}, {"handle": "survey", "title": "Survey"}}).
			AssertProp("can.forms.create", true).
			AssertProp("can.forms.forms.contact", map[string]any{"view": true, "edit": true, "delete": true, "configure": true})
		if latest := page.Prop[string]("forms.0.latest"); latest != made[1].CreatedAt.UTC().Format(time.RFC3339) && latest != made[2].CreatedAt.UTC().Format(time.RFC3339) {
			t.Errorf("latest = %q, want the time of a submitted submission", latest)
		}

		// The dashboard has a card.
		s.inertia("super").Get("/cp").AssertOK().
			AssertProp("forms.0", map[string]any{"handle": "contact", "title": "Contact", "count": 2, "latest": page.Prop[string]("forms.0.latest")}).
			AssertProp("forms.1.count", 0)
	})
}

func TestTheFormsIndexShowsOnlyWhatTheUserMayView(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := formPanelSite(t, driver, formOptions{})
		s.saveForm(t, "survey", "title: Survey\nfields:\n  - {handle: q, type: text}\n")

		s.inertia("creator").Get("/cp/forms").AssertOK().
			AssertProp("forms.0.handle", "contact").
			AssertPropMissing("forms.1").
			AssertProp("permissions", map[string]any{"create": true}).
			AssertProp("forms.0.can", map[string]any{"view": true, "edit": false, "delete": false, "configure": false}).
			AssertProp("nav.forms", []map[string]any{{"handle": "contact", "title": "Contact"}}).
			AssertProp("can.forms.forms.contact.view", true).
			AssertPropMissing("can.forms.forms.survey")
		s.inertia("reader").Get("/cp/forms").AssertOK().AssertProp("permissions", map[string]any{"create": false}).AssertProp("forms.1.handle", "survey")
		s.inertia("nobody").Get("/cp/forms").AssertOK().AssertProp("forms", []any{}).AssertProp("nav.forms", []any{})
		s.inertia("nobody").Get("/cp").AssertOK().AssertProp("forms", []any{})
	})
}

func TestCreatingAForm(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := formPanelSite(t, driver, formOptions{})
		creator := s.inertia("creator")

		creator.PostJSON("/cp/forms", map[string]any{"title": "", "handle": ""}).
			AssertRedirectBackWithErrors("title", "handle")
		creator.PostJSON("/cp/forms", map[string]any{"title": "Bad", "handle": "Not A Handle"}).
			AssertInvalidMessage("handle", "Use lowercase letters, digits, hyphens, and underscores, starting with a letter or digit, up to 64 characters.")
		creator.PostJSON("/cp/forms", map[string]any{"title": "Again", "handle": "contact"}).
			AssertInvalidMessage("handle", "A form with this handle already exists. Choose another.")
		if f, err := s.cms.Form(s.ctx(), "contact"); err != nil || f.Title != "Contact" {
			t.Fatalf("the existing form was changed: %v, %v", f, err)
		}
		// A JSON client gets the 422.
		asJSON(s.with("creator")).PostJSON("/cp/forms", map[string]any{"title": "", "handle": "x"}).AssertUnprocessable().
			AssertJSONPath("errors.title.0", "Enter a title.")
		s.inertia("reader").PostJSON("/cp/forms", map[string]any{"title": "Quote", "handle": "quote"}).AssertForbidden().
			AssertInertia("Forbidden").AssertProp("permission", "create forms")

		creator.PostJSON("/cp/forms", map[string]any{"title": " Quote request ", "handle": "quote"}).
			AssertRedirect("/cp/forms/quote/build")
		f, err := s.cms.Form(s.ctx(), "quote")
		if err != nil || f.Title != "Quote request" || len(f.Sections) != 0 {
			t.Fatalf("form = %+v, %v", f, err)
		}
	})
}

func TestTheSubmissionsPage(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := formPanelSite(t, driver, formOptions{})
		made := s.fill(t, 27)
		spam := made[3]
		if _, err := s.cms.MarkSubmission(s.ctx(), "contact", spam.ID, true); err != nil {
			t.Fatal(err)
		}
		fake, err := s.cms.GenerateSubmission(s.ctx(), "contact", false)
		if err != nil {
			t.Fatal(err)
		}
		super := s.inertia("super")

		page := super.Get("/cp/forms/contact").AssertOK().AssertJSONPath("component", "Forms/Submissions").
			AssertProp("form", map[string]any{"handle": "contact", "title": "Contact", "stores": true}).
			AssertProp("columns", []map[string]any{
				{"handle": "name", "label": "Your name", "type": "name"},
				{"handle": "email", "label": "Email", "type": "email"},
				{"handle": "topic", "label": "Topic", "type": "select"},
			}).
			AssertProp("filters", map[string]any{"status": "submitted", "all_sites": false}).
			AssertProp("pagination", map[string]any{"page": 1, "per_page": 25, "total": 27}).
			AssertProp("counts", map[string]any{"submitted": 27, "spam": 1}).
			AssertProp("all_sites_available", false).
			AssertProp("embed", `{{template "skriveri::form" (skriveriForm "contact")}}`).
			AssertProp("fake", map[string]any{"available": true, "count": 1}).
			AssertProp("export.url", "/cp/forms/contact/export").
			AssertProp("export.formats", []map[string]any{{"handle": "csv", "title": "CSV", "extension": "csv"}, {"handle": "json", "title": "JSON", "extension": "json"}}).
			AssertProp("export.columns.0", map[string]any{"handle": "id", "label": "ID"}).
			AssertProp("export.columns.1", map[string]any{"handle": "date", "label": "Date"}).
			AssertProp("export.columns.2", map[string]any{"handle": "name", "label": "Your name"}).
			AssertProp("permissions", map[string]any{"view": true, "edit": true, "delete": true, "configure": true})
		var ids []string
		for i := range 25 {
			ids = append(ids, page.Prop[string](fmt.Sprintf("submissions.%d.id", i)))
		}
		if slices.Contains(ids, spam.ID) || !slices.Contains(ids, fake.ID) && !slices.Contains(ids, made[0].ID) {
			t.Errorf("page 1 has the wrong submissions: spam %v", ids)
		}
		row := page.Prop[map[string]any]("submissions.0")
		if row["status"] != "submitted" || row["id"] == "" || row["created_at"] == "" || row["site"] != "" {
			t.Errorf("row = %v", row)
		}
		values := row["values"].(map[string]any)
		if values["email"] != "ada@example.com" && row["fake"] != true {
			t.Errorf("row values = %v", values)
		}
		second := super.Get("/cp/forms/contact?page=2").AssertProp("pagination.page", 2).AssertPropMissing("submissions.2")
		for i := range 2 {
			if id := second.Prop[string](fmt.Sprintf("submissions.%d.id", i)); id == "" || slices.Contains(ids, id) {
				t.Errorf("page 2 row %d = %q, which page 1 has or is empty", i, id)
			}
		}
		super.Get("/cp/forms/contact?status=spam").AssertProp("filters.status", "spam").
			AssertProp("pagination.total", 1).AssertProp("submissions.0.id", spam.ID).AssertProp("submissions.0.status", "spam").
			AssertProp("submissions.0.values.name", "Visitor 24")
		// A status it doesn't know is submitted; all_sites needs sites.
		super.Get("/cp/forms/contact?status=nope&all_sites=1").AssertProp("filters", map[string]any{"status": "submitted", "all_sites": false})

		// What each role sees.
		s.inertia("reader").Get("/cp/forms/contact").AssertOK().
			AssertProp("permissions", map[string]any{"view": true, "edit": false, "delete": false, "configure": false}).
			AssertProp("fake", map[string]any{"available": false, "count": 0})
		s.inertia("nobody").Get("/cp/forms/contact").AssertForbidden().AssertInertia("Forbidden").AssertProp("permission", "view contact submissions")
		super.Get("/cp/forms/nowhere").AssertNotFound()
		s.inertia("nobody").Get("/cp/forms/nowhere").AssertForbidden()
	})
}

func TestTheSubmissionsPageOfAFormThatDoesNotStore(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := formPanelSite(t, driver, formOptions{noContact: true})
		s.saveForm(t, "ping", "title: Ping\nstore: false\nfields:\n  - {handle: q, type: text}\nconnections:\n  fake:\n    - {id: c1}\n")
		s.inertia("super").Get("/cp/forms/ping").AssertOK().
			AssertProp("form.stores", false).
			AssertProp("pagination.total", 0).
			AssertProp("submissions", []any{})
		fake := s.inertia("super").from("/cp/forms/ping").PostJSON("/cp/forms/ping/fake", map[string]any{"workflows": true})
		fake.AssertRedirect("/cp/forms/ping")
		if n := len(s.fake.deliveries()); n != 1 {
			t.Errorf("deliveries = %d, want the fake submission sent on", n)
		}
	})
}

func TestTheSubmissionPage(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := formPanelSite(t, driver, formOptions{noContact: true})
		s.saveForm(t, "apply", `title: Apply
sections:
  - display: About you
    instructions: So we can reply.
    fields:
      - {handle: name, type: name, display: Your name}
      - {handle: email, type: email, display: Email}
      - {handle: intro, type: paragraph, config: {text: Hello}}
      - handle: topic
        type: select
        display: Topic
        config: {options: [{value: sales, label: Sales}, {value: jobs, label: Jobs}]}
      - handle: company
        type: text
        display: Company
        if: {rules: [{field: topic, is: equals, value: sales}]}
  - display: Documents
    fields:
      - {handle: cv, type: upload, display: CV, config: {max_files: 2}}
      - {handle: rating, type: rating, display: Rating}
connections: {}
`)
		repo := s.repo(t)
		sub := &content.Submission{
			Form: "apply", Status: "submitted", CreatedAt: time.Date(2026, 12, 11, 9, 30, 0, 0, time.UTC),
			Data: map[string]any{
				"name": "Ada", "email": "ada@example.com", "topic": "jobs", "company": "Hidden Ltd",
				"cv":     []any{map[string]any{"name": "cv.pdf", "size": int64(2048), "type": "application/pdf"}, map[string]any{"name": "ref.pdf", "size": int64(10), "type": "application/pdf", "path": "forms/cv/ref.pdf"}},
				"rating": int64(4),
				"old_q":  "Gone",
			},
		}
		if err := repo.Save(s.ctx(), sub); err != nil {
			t.Fatal(err)
		}
		page := s.inertia("super").Get("/cp/forms/apply/submissions/"+sub.ID).AssertOK().AssertJSONPath("component", "Forms/Submission").
			AssertProp("form", map[string]any{"handle": "apply", "title": "Apply", "stores": true}).
			AssertProp("permissions", map[string]any{"view": true, "edit": true, "delete": true, "configure": true}).
			AssertProp("submission.id", sub.ID).
			AssertProp("submission.status", "submitted").
			AssertProp("submission.fake", false).
			AssertProp("submission.created_at", "2026-12-11T09:30:00Z").
			AssertProp("submission.finalized_at", nil).
			AssertProp("submission.sections.0.display", "About you").
			AssertProp("submission.sections.0.instructions", "So we can reply.").
			AssertProp("submission.sections.0.fields.0", map[string]any{"handle": "name", "label": "Your name", "type": "name", "value": "Ada", "display": "Ada"}).
			AssertProp("submission.sections.0.fields.2.display", "Jobs").
			AssertProp("submission.sections.0.fields.2.value", "jobs").
			AssertProp("submission.sections.1.display", "Documents").
			AssertProp("submission.sections.1.fields.0.files.0", map[string]any{"name": "cv.pdf", "size": 2048, "type": "application/pdf", "path": nil, "url": nil, "kept": false}).
			AssertProp("submission.sections.1.fields.0.files.1.kept", true).
			AssertProp("submission.sections.1.fields.0.files.1.path", "forms/cv/ref.pdf").
			AssertProp("submission.sections.1.fields.1.display", "4 of 5").
			AssertProp("submission.unknown", []map[string]any{{"handle": "old_q", "value": "Gone", "display": "Gone"}})
		// The company field is hidden by its condition: it is not listed
		// and its stray value is reported last, with the unknown ones.
		if got := page.Prop[[]any]("submission.sections.0.fields"); len(got) != 3 {
			t.Errorf("section 0 fields = %v, want name, email, topic", got)
		}
		if got := page.Prop[string]("submission.sections.1.fields.0.files.1.url"); got == "" {
			t.Log("no asset URL for the kept file (the disk has no public URL):", got)
		}

		s.inertia("reader").Get("/cp/forms/apply/submissions/"+sub.ID).AssertOK().AssertProp("permissions.edit", false)
		s.inertia("nobody").Get("/cp/forms/apply/submissions/" + sub.ID).AssertForbidden()
		s.inertia("super").Get("/cp/forms/apply/submissions/01J00000000000000000000000").AssertNotFound()
		s.inertia("super").Get("/cp/forms/apply/submissions/not-an-id").AssertNotFound()
		s.inertia("super").Get("/cp/forms/contact/submissions/" + sub.ID).AssertNotFound()
	})
}

func TestMarkingAndDeletingASubmission(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := formPanelSite(t, driver, formOptions{})
		sub := s.fill(t, 1)[0]
		url := "/cp/forms/contact/submissions/" + sub.ID

		s.inertia("reader").from(url).PutJSON(url, map[string]any{"spam": true}).AssertForbidden().AssertProp("permission", "edit contact submissions")
		s.inertia("moderator").from(url).PutJSON(url, map[string]any{}).AssertRedirectBackWithErrors("spam")
		s.inertia("moderator").from(url).PutJSON(url, map[string]any{"spam": true}).AssertRedirect(url).
			AssertFlash("success", "Marked as spam. It no longer counts as a submission and is deleted after a while.")
		if got, _ := s.cms.Submission(s.ctx(), "contact", sub.ID); got == nil || !got.Spam() {
			t.Fatalf("submission = %+v", got)
		}
		s.inertia("moderator").from(url).PutJSON(url, map[string]any{"spam": false}).AssertRedirect(url).AssertFlash("success", "Marked as not spam.")
		if got, _ := s.cms.Submission(s.ctx(), "contact", sub.ID); got == nil || got.Spam() {
			t.Fatalf("submission = %+v", got)
		}
		s.inertia("super").PutJSON("/cp/forms/contact/submissions/01J00000000000000000000000", map[string]any{"spam": true}).AssertNotFound()

		s.inertia("reader").DeleteJSON(url).AssertForbidden().AssertProp("permission", "delete contact submissions")
		s.inertia("moderator").DeleteJSON(url).AssertRedirect("/cp/forms/contact").AssertFlash("success", "Submission deleted.")
		if _, err := s.cms.Submission(s.ctx(), "contact", sub.ID); err == nil {
			t.Error("the submission is still there")
		}
		s.inertia("moderator").DeleteJSON(url).AssertNotFound()
	})
}

func TestBulkEndpoints(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := formPanelSite(t, driver, formOptions{})
		made := s.fill(t, 4)
		api := asJSON(s.with("moderator"))
		gone := "01J00000000000000000000000"

		api.PostJSON("/cp/forms/contact/submissions/spam", map[string]any{"ids": []string{made[0].ID, made[1].ID, gone, made[0].ID}}).AssertOK().
			AssertJSONPath("succeeded", float64(2)).
			AssertJSONPath("failed", float64(1)).
			AssertJSONPath("results", []any{
				map[string]any{"id": made[0].ID, "ok": true},
				map[string]any{"id": made[1].ID, "ok": true},
				map[string]any{"id": gone, "ok": false, "code": "submission_not_found", "message": "That submission doesn't exist. It may have been deleted."},
			}).
			AssertJSONPath("message", "Marked 2 submissions as spam. 1 submission couldn't be changed.")
		if got := s.listed(t, "contact", skriveri.SubmissionFilter{Status: "spam"}); len(got) != 2 {
			t.Errorf("spam = %d, want 2", len(got))
		}
		api.PostJSON("/cp/forms/contact/submissions/not-spam", map[string]any{"ids": []string{made[1].ID}}).AssertOK().
			AssertJSONPath("message", "Marked 1 submission as not spam.")
		api.PostJSON("/cp/forms/contact/submissions/delete", map[string]any{"ids": []string{made[2].ID, made[3].ID}}).AssertOK().
			AssertJSONPath("succeeded", float64(2)).AssertJSONPath("message", "Deleted 2 submissions.")
		if got := s.listed(t, "contact", skriveri.SubmissionFilter{}); len(got) != 1 {
			t.Errorf("left = %d, want 1", len(got))
		}
		api.PostJSON("/cp/forms/contact/submissions/delete", map[string]any{"ids": []string{gone}}).AssertOK().
			AssertJSONPath("message", "Couldn't delete any of the 1 submission.")

		api.PostJSON("/cp/forms/contact/submissions/delete", map[string]any{"ids": []string{}}).AssertUnprocessable().
			AssertJSONPath("code", "invalid_arguments").AssertJSONPath("errors.ids.0", "Choose at least one submission.")
		many := make([]string, 101)
		for i := range many {
			many[i] = fmt.Sprintf("id%d", i)
		}
		api.PostJSON("/cp/forms/contact/submissions/delete", map[string]any{"ids": many}).AssertUnprocessable()
		api.PostJSON("/cp/forms/contact/submissions/delete", map[string]any{"ids": "x"}).AssertStatus(400).AssertJSONPath("code", "invalid_arguments")
		asJSON(s.with("reader")).PostJSON("/cp/forms/contact/submissions/delete", map[string]any{"ids": []string{made[0].ID}}).AssertForbidden().
			AssertJSONPath("code", "forbidden").AssertJSONPath("permission", "delete contact submissions")
		asJSON(s.with("marker")).PostJSON("/cp/forms/contact/submissions/delete", map[string]any{"ids": []string{made[0].ID}}).AssertForbidden()
		asJSON(s.with("nobody")).PostJSON("/cp/forms/contact/submissions/spam", map[string]any{"ids": []string{made[0].ID}}).AssertForbidden()
		asJSON(s.with("super")).PostJSON("/cp/forms/nowhere/submissions/spam", map[string]any{"ids": []string{made[0].ID}}).AssertNotFound().
			AssertJSONPath("code", "form_not_found")
	})
}

func TestExportingSubmissions(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := formPanelSite(t, driver, formOptions{})
		made := s.fill(t, 2)
		if _, err := s.cms.MarkSubmission(s.ctx(), "contact", made[0].ID, true); err != nil {
			t.Fatal(err)
		}
		api := asJSON(s.with("reader"))
		day := s.Now().UTC().Format("2006-01-02")

		res := api.Get("/cp/forms/contact/export?columns[]=name&columns[]=email").AssertOK().
			AssertHeader("Content-Type", "text/csv; charset=utf-8").
			AssertHeaderContains("Content-Disposition", "attachment").
			AssertHeaderContains("Content-Disposition", "contact-"+day+".csv").
			AssertSee("name,email").AssertSee("Visitor 01,ada@example.com").AssertDontSee("Visitor 02")
		_ = res
		api.Get("/cp/forms/contact/export?format=json&status=spam&columns=name").AssertOK().
			AssertHeaderContains("Content-Type", "application/json").
			AssertHeaderContains("Content-Disposition", "contact-spam-"+day+".json").
			AssertSee("Visitor 02").AssertDontSee("Visitor 01")

		api.Get("/cp/forms/contact/export?format=xml").AssertUnprocessable().AssertJSONPath("code", "invalid_arguments").
			AssertJSONPath("errors.format.0", "Choose one of the formats listed.")
		api.Get("/cp/forms/contact/export?columns[]=nope").AssertUnprocessable().AssertJSONPath("errors.columns.0", `The form has no column "nope" to export.`)
		repo, err := s.cms.SubmissionStore()
		if err != nil {
			t.Fatal(err)
		}
		made[0].Data["old_field"] = "kept"
		if err := repo.Save(s.ctx(), made[0]); err != nil {
			t.Fatal(err)
		}
		api.Get("/cp/forms/contact/export").AssertOK().AssertDontSee("old_field")
		api.Get("/cp/forms/contact/export?include_removed=1").AssertOK().AssertSee("old_field").AssertSee("kept")
		api.Get("/cp/forms/contact/export?include_removed=maybe").AssertUnprocessable().AssertJSONPath("errors.include_removed.0", "Use 1 or 0.")
		api.Get("/cp/forms/contact/export?status=deleted").AssertUnprocessable().AssertJSONPath("errors.status.0", "Choose submitted or spam.")
		asJSON(s.with("nobody")).Get("/cp/forms/contact/export").AssertForbidden().AssertJSONPath("code", "forbidden")
		asJSON(s.with("super")).Get("/cp/forms/nowhere/export").AssertNotFound().AssertJSONPath("code", "form_not_found")
	})
}

func TestFakeSubmissionsFromThePanel(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := formPanelSite(t, driver, formOptions{})
		mod := s.inertia("moderator").from("/cp/forms/contact")

		s.inertia("reader").PostJSON("/cp/forms/contact/fake", map[string]any{}).AssertForbidden().AssertProp("permission", "edit contact submissions")
		mod.PostJSON("/cp/forms/contact/fake", map[string]any{"workflows": true}).AssertRedirect("/cp/forms/contact").
			AssertFlash("success", "Made a fake submission and sent it through the form's connections.")
		if n := len(s.fake.deliveries()); n != 1 {
			t.Errorf("deliveries = %d, want 1", n)
		}
		mod.PostJSON("/cp/forms/contact/fake", map[string]any{}).AssertFlash("success", "Made a fake submission.")
		if n := len(s.fake.deliveries()); n != 1 {
			t.Errorf("deliveries = %d, want still 1", n)
		}
		list := s.listed(t, "contact", skriveri.SubmissionFilter{})
		if len(list) != 2 || !list[0].Fake {
			t.Fatalf("submissions = %+v", list)
		}
		asJSON(s.with("moderator")).PostJSON("/cp/forms/contact/fake", nil).AssertCreated().AssertJSONPath("submission.fake", true)

		s.inertia("reader").DeleteJSON("/cp/forms/contact/fake").AssertForbidden()
		mod.DeleteJSON("/cp/forms/contact/fake").AssertRedirect("/cp/forms/contact").AssertFlash("success", "Deleted 3 fake submissions.")
		asJSON(s.with("moderator")).DeleteJSON("/cp/forms/contact/fake").AssertOK().AssertJSONPath("deleted", float64(0))
		s.inertia("moderator").Get("/cp/forms/contact").AssertProp("fake", map[string]any{"available": true, "count": 0})
	})
}

func TestFakeSubmissionsAreRefusedOutsideLocal(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := formPanelSite(t, driver, formOptions{
			with: []laraveltest.Option{laraveltest.Env(map[string]string{"APP_ENV": "production", "APP_DEBUG": "false", "APP_URL": "http://example.com"})},
			configure: func(cfg *skriveri.Config) {
				cfg.Authorize = func(*web.Request) (bool, error) { return true, nil }
			},
		})
		c := s.ActingAs(&user{ID: 7}).WithHeader("X-Roles", "super")

		page := &inertiaClient{asInertia(c).From("/cp/forms/contact")}
		page.Get("/cp/forms/contact").AssertOK().AssertProp("fake", map[string]any{"available": false, "count": 0})
		page.PostJSON("/cp/forms/contact/fake", map[string]any{}).AssertRedirect("/cp/forms/contact").
			AssertFlash("error", "Fake submissions are for trying out a form on your own computer, so this site doesn't make them. Submit the form itself instead.")
		page.DeleteJSON("/cp/forms/contact/fake").AssertFlash("error", "Fake submissions are for trying out a form on your own computer, so this site doesn't make them. Submit the form itself instead.")
		asJSON(c).PostJSON("/cp/forms/contact/fake", map[string]any{}).AssertForbidden().AssertJSONPath("code", "fake_submissions_local_only")
		asJSON(c).DeleteJSON("/cp/forms/contact/fake").AssertForbidden().AssertJSONPath("code", "fake_submissions_local_only")
		if got := s.listed(t, "contact", skriveri.SubmissionFilter{}); len(got) != 0 {
			t.Errorf("submissions = %v", got)
		}
	})
}

// builderForm is a form that uses every part of the definition the builder
// reads and writes: sections, a group, conditions, access, connections,
// and config.
const builderFormYAML = `title: Everything
submit_label: Send it
store: true
honeypot: web_site
honeypot_behavior: spam
success: Thanks.
redirect: /thanks
retention_days: 90
access:
  close_at: 2027-01-31T23:59:00Z
  limit: 100
  limit_period: day
  require_login: true
  closed_message: Closed.
  login_message: Sign in.
sections:
  - display: About you
    instructions: So we can reply.
    fields:
      - {handle: name, type: name, display: Your name, required: true}
      - handle: topic
        type: select
        display: Topic
        config:
          options:
            - {value: sales, label: Sales}
            - {value: jobs, label: Jobs}
          placeholder: Choose
      - handle: details
        type: group
        display: Details
        if: {match: any, rules: [{field: topic, is: one_of, value: [sales, jobs]}]}
        fields:
          - {handle: company, type: text, display: Company, config: {max_length: 80}}
          - {handle: size, type: number, display: Size, config: {min: 1, max: 500}}
  - display: More
    if: {rules: [{field: size, is: greater_than, value: 10}]}
    fields:
      - {handle: note, type: textarea, display: Note, instructions: Anything else.}
connections:
  fake:
    - {id: conn1, label: main}
config: {}
`

func TestTheBuilderPage(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := formPanelSite(t, driver, formOptions{noContact: true, forms: map[string]string{"everything.yaml": strings.Replace(builderFormYAML, "config: {}\n", "", 1)}})
		page := s.inertia("super").Get("/cp/forms/everything/build").AssertOK().AssertJSONPath("component", "Forms/Builder").
			AssertProp("form", map[string]any{"handle": "everything", "title": "Everything", "stores": true}).
			AssertProp("permissions", map[string]any{"view": true, "edit": true, "delete": true, "configure": true}).
			AssertProp("definition.submit_label", "Send it").
			AssertProp("definition.sections.0.display", "About you").
			AssertProp("definition.sections.0.fields.0", map[string]any{"handle": "name", "type": "name", "display": "Your name", "required": true}).
			AssertProp("definition.sections.0.fields.1.config.options.1", map[string]any{"value": "jobs", "label": "Jobs"}).
			AssertProp("definition.sections.0.fields.2.if", map[string]any{"match": "any", "rules": []any{map[string]any{"field": "topic", "is": "one_of", "value": []any{"sales", "jobs"}}}}).
			AssertProp("definition.sections.0.fields.2.fields.1.config.min", 1).
			AssertProp("definition.sections.1.if.rules.0.value", 10).
			AssertProp("definition.sections.1.fields.0.instructions", "Anything else.").
			AssertProp("operators.0", map[string]any{"value": "equals", "label": "is", "takes_value": true, "takes_list": false}).
			AssertProp("operators.4", map[string]any{"value": "empty", "label": "is empty", "takes_value": false, "takes_list": false}).
			AssertProp("operators.8.takes_list", true).
			AssertProp("dictionaries", []string{"countries", "currencies", "timezones"}).
			AssertProp("reserved_handles", []string{"_token", "_form", "id", "date", "web_site"}).
			AssertProp("submission_count", 0).
			AssertProp("groups", []string{"Layout", "Text", "Choices", "Ratings", "Contact", "Numbers and dates", "Files"})
		// Only the fields part is the page's: no access, connections, or
		// honeypot in it.
		for _, key := range []string{"access", "connections", "honeypot", "title", "config"} {
			page.AssertPropMissing("definition." + key)
		}

		types := page.Prop[[]map[string]any]("types")
		byName := map[string]map[string]any{}
		var groupsSeen []string
		for _, ty := range types {
			byName[ty["name"].(string)] = ty
			if g := ty["group"].(string); !slices.Contains(groupsSeen, g) {
				groupsSeen = append(groupsSeen, g)
			}
			for _, key := range []string{"name", "label", "description", "group", "input", "config_fields", "defaults"} {
				if _, ok := ty[key]; !ok {
					t.Errorf("type %v has no %s", ty["name"], key)
				}
			}
			if ty["label"] == "" || ty["description"] == "" {
				t.Errorf("type %s has no label or description", ty["name"])
			}
		}
		if !slices.Equal(groupsSeen, []string{"Layout", "Text", "Choices", "Ratings", "Contact", "Numbers and dates", "Files"}) {
			t.Errorf("groups in palette order = %v", groupsSeen)
		}
		if len(types) != len(s.cms.FormFieldTypes().Names()) {
			t.Errorf("%d types, want %d", len(types), len(s.cms.FormFieldTypes().Names()))
		}
		if byName["heading"]["input"] != false || byName["email"]["input"] != true {
			t.Error("input flags wrong")
		}
		cfgHandles := func(name string) []string {
			var out []string
			for _, f := range byName[name]["config_fields"].([]any) {
				out = append(out, f.(map[string]any)["handle"].(string))
			}
			return out
		}
		if got := cfgHandles("textarea"); !slices.Equal(got, []string{"max_length", "rows", "placeholder", "autocomplete", "width"}) {
			t.Errorf("textarea config = %v", got)
		}
		if got := cfgHandles("spacer"); len(got) != 0 {
			t.Errorf("spacer config = %v", got)
		}
		if got := cfgHandles("toggle"); !slices.Equal(got, []string{"width"}) {
			t.Errorf("toggle config = %v", got)
		}
		// Every config key a type takes is described, and nothing else.
		for name, ty := range byName {
			ft, _ := s.cms.FormFieldTypes().Get(name)
			cc, ok := ft.(content.ConfigChecker)
			if !ok {
				continue
			}
			for _, h := range cfgHandles(name) {
				probe := content.Field{Handle: "x", Type: name, Config: map[string]any{h: nil}}
				if err := cc.CheckConfig(probe); err != nil && strings.Contains(err.Error(), "is not used by") {
					t.Errorf("type %s describes the setting %q, which it does not take: %v", name, h, err)
				}
			}
			_ = ty
		}
		sel := byName["select"]["defaults"].(map[string]any)
		if sel["display"] != "Choose one" || len(sel["config"].(map[string]any)["options"].([]any)) != 2 {
			t.Errorf("select defaults = %v", sel)
		}
		dict := byName["dictionary"]["config_fields"].([]any)[0].(map[string]any)
		if opts := dict["config"].(map[string]any)["options"].([]any); len(opts) != 3 {
			t.Errorf("dictionary options = %v", opts)
		}

		// With submissions, the page says how many.
		sub := &content.Submission{Form: "everything", Status: "submitted", Data: map[string]any{"name": "Ada"}}
		if err := s.repo(t).Save(s.ctx(), sub); err != nil {
			t.Fatal(err)
		}
		s.inertia("super").Get("/cp/forms/everything/build").AssertProp("submission_count", 1)

		// Only those who may configure the form.
		s.inertia("reader").Get("/cp/forms/everything/build").AssertForbidden().AssertProp("permission", "configure everything forms")
		s.inertia("builder").Get("/cp/forms/everything/build").AssertOK().AssertProp("permissions.configure", true)
		s.inertia("nobody").Get("/cp/forms/everything/build").AssertForbidden().AssertProp("permission", "view everything submissions")
		s.inertia("super").Get("/cp/forms/nowhere/build").AssertNotFound()
	})
}

// A form's definition read by the builder and sent back unchanged is saved
// byte for byte: the JSON shape loses nothing the YAML says.
func TestTheBuilderRoundTripsEverythingTheYAMLSays(t *testing.T) {
	t.Parallel()
	forms := map[string]string{
		"everything.yaml": strings.Replace(builderFormYAML, "config: {}\n", "", 1),
		"flat.yaml":       "title: Flat\nfields:\n  - {handle: a, type: text, display: A}\n  - {handle: b, type: yes_no}\n",
	}
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := formPanelSite(t, driver, formOptions{noContact: true, forms: forms})
		for handle := range map[string]bool{"everything": true, "flat": true} {
			before, err := s.cms.Form(s.ctx(), handle)
			if err != nil {
				t.Fatal(err)
			}
			want, err := before.EncodeYAML()
			if err != nil {
				t.Fatal(err)
			}
			page := s.inertia("super").Get("/cp/forms/" + handle + "/build").AssertOK()
			def := page.Prop[map[string]any]("definition")
			s.inertia("super").from("/cp/forms/"+handle+"/build").PutJSON("/cp/forms/"+handle+"/build", def).AssertRedirect("/cp/forms/"+handle+"/build").AssertFlash("success", "Form saved.")
			after, err := s.cms.Form(s.ctx(), handle)
			if err != nil {
				t.Fatal(err)
			}
			got, err := after.EncodeYAML()
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != string(want) {
				t.Errorf("form %s changed by a round trip:\n--- before\n%s\n--- after\n%s", handle, want, got)
			}
		}
		// The file with the shorthand is still written with it.
		if data, err := os.ReadFile(filepath.Join(s.dir, "forms", "flat.yaml")); err == nil && !strings.Contains(string(data), "\nfields:") {
			t.Errorf("flat.yaml lost its fields shorthand:\n%s", data)
		}
	})
}

func TestSavingTheBuilder(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := formPanelSite(t, driver, formOptions{noContact: true, forms: map[string]string{"everything.yaml": strings.Replace(builderFormYAML, "config: {}\n", "", 1)}})
		before, _ := s.cms.Form(s.ctx(), "everything")
		url := "/cp/forms/everything/build"
		sections := []any{
			map[string]any{"display": "One", "fields": []any{
				map[string]any{"handle": "email", "type": "email", "display": "Email", "required": true},
				map[string]any{"handle": "kind", "type": "radio", "config": map[string]any{"options": []any{map[string]any{"value": "a", "label": "A"}, map[string]any{"value": "b", "label": "B"}}}},
				map[string]any{"handle": "extra", "type": "text", "if": map[string]any{"rules": []any{map[string]any{"field": "kind", "is": "equals", "value": "a"}}}},
			}},
		}

		s.inertia("reader").from(url).PutJSON(url, map[string]any{"sections": sections}).AssertForbidden().AssertProp("permission", "configure everything forms")
		s.inertia("builder").from(url).PutJSON(url, map[string]any{"submit_label": "  Go  ", "sections": sections}).AssertRedirect(url).AssertFlash("success", "Form saved.")
		after, err := s.cms.Form(s.ctx(), "everything")
		if err != nil {
			t.Fatal(err)
		}
		if after.SubmitLabel != "Go" || len(after.Sections) != 1 || len(after.Sections[0].Fields) != 3 || after.Sections[0].Display != "One" {
			t.Errorf("saved sections = %+v (label %q)", after.Sections, after.SubmitLabel)
		}
		// Everything but the fields is as it was stored.
		if after.Title != before.Title || after.Access == nil || after.Access.Limit != 100 || after.HoneypotName() != "web_site" ||
			after.Redirect != "/thanks" || after.RetentionDays != 90 || len(after.Connections["fake"]) != 1 {
			t.Errorf("the rest of the form changed: %+v", after)
		}
		// A label that is left out stays; an empty one resets to the default.
		s.inertia("super").from(url).PutJSON(url, map[string]any{"sections": sections}).AssertRedirect(url)
		if f, _ := s.cms.Form(s.ctx(), "everything"); f.SubmitLabel != "Go" {
			t.Errorf("label = %q", f.SubmitLabel)
		}
		s.inertia("super").from(url).PutJSON(url, map[string]any{"submit_label": "", "sections": sections})
		if f, _ := s.cms.Form(s.ctx(), "everything"); f.SubmitLabel != "" {
			t.Errorf("label = %q", f.SubmitLabel)
		}
		// No sections is an empty form.
		s.inertia("super").from(url).PutJSON(url, map[string]any{"sections": []any{}}).AssertRedirect(url)
		if f, _ := s.cms.Form(s.ctx(), "everything"); len(f.Sections) != 0 {
			t.Errorf("sections = %+v", f.Sections)
		}

		s.inertia("super").PutJSON("/cp/forms/nowhere/build", map[string]any{"sections": sections}).AssertNotFound()
		s.inertia("super").from(url).PutJSON(url, map[string]any{"bogus": 1}).AssertStatus(400)
	})
}

func TestBuilderProblemsAreKeyedByField(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := formPanelSite(t, driver, formOptions{noContact: true, forms: map[string]string{
			"everything.yaml": strings.Replace(builderFormYAML, "config: {}\n", "", 1),
		}})
		url := "/cp/forms/everything/build"
		check := func(name string, fields []any, want map[string]string) {
			t.Helper()
			res := asJSON(s.with("super")).PutJSON(url, map[string]any{"sections": []any{map[string]any{"fields": fields}}})
			res.AssertUnprocessable()
			got := map[string]string{}
			for key, msgs := range res.JSON[map[string]any]()["errors"].(map[string]any) {
				got[key] = msgs.([]any)[0].(string)
			}
			if !maps.Equal(got, want) {
				t.Errorf("%s: errors = %v, want exactly %v", name, got, want)
			}
		}

		check("an invalid handle, a duplicate, a reserved one, and the honeypot", []any{
			map[string]any{"handle": "Bad Handle", "type": "text"},
			map[string]any{"handle": "a", "type": "text"},
			map[string]any{"handle": "a", "type": "text"},
			map[string]any{"handle": "id", "type": "text"},
			map[string]any{"handle": "web_site", "type": "text"},
		}, map[string]string{
			"fields.Bad Handle": "Use lowercase letters, digits, hyphens, and underscores, starting with a letter or digit, up to 64 characters.",
			"fields.a":          "Another field has this handle. Handles must differ across the whole form, groups included.",
			"fields.id":         `"id" is reserved for the form itself, so a field can't use it as a handle. Choose another.`,
			"fields.web_site":   "This is the name of the form's hidden spam-trap input, so a field can't use it. Choose another handle, or rename the spam trap in the form's settings.",
		})
		check("an unknown type, a bad config, a missing option", []any{
			map[string]any{"handle": "t", "type": "carousel"},
			map[string]any{"handle": "n", "type": "number", "config": map[string]any{"min": 5, "max": 1}},
			map[string]any{"handle": "s", "type": "select", "config": map[string]any{"options": []any{}}},
			map[string]any{"handle": "r", "type": "radio", "config": map[string]any{"options": []any{map[string]any{"value": "a"}, map[string]any{"value": "a"}}}},
			map[string]any{"handle": "h", "type": "heading", "required": true},
		}, map[string]string{
			"fields.t":        "The form can't use this field type. Choose another type.",
			"fields.n.config": `Config "min" (5) must not be more than "max" (1).`,
			"fields.s.config": "Add at least one option.",
			"fields.r.config": `Two options have the value "a". Give each option its own value.`,
			"fields.h":        "This field only shows content and takes no answer, so it can't be required.",
		})
		check("conditions", []any{
			map[string]any{"handle": "k", "type": "text"},
			map[string]any{"handle": "c1", "type": "text", "if": map[string]any{"rules": []any{map[string]any{"field": "later", "is": "equals", "value": "x"}}}},
			map[string]any{"handle": "c2", "type": "text", "if": map[string]any{"rules": []any{map[string]any{"field": "k", "is": "equals"}}}},
			map[string]any{"handle": "c3", "type": "text", "if": map[string]any{"rules": []any{}}},
			map[string]any{"handle": "later", "type": "text"},
		}, map[string]string{
			"fields.c1.if": "Rule 1 looks at a field that isn't above this one. Choose a field that comes earlier in the form.",
			"fields.c2.if": "Rule 1 needs a value to compare with.",
			"fields.c3.if": "Add at least one rule, or turn the condition off.",
		})
		check("a field with no handle", []any{
			map[string]any{"type": "text"},
		}, map[string]string{
			"form": `Field 1 of a section or group can't be saved: use lowercase letters, digits, hyphens, and underscores, starting with a letter or digit, up to 64 characters.`,
		})

		// A connection that names a field the edit removes is a problem of
		// the form: it is fixed on the Connect tab.
		s.saveForm(t, "linked", "title: Linked\nfields:\n  - {handle: a, type: text}\n  - {handle: b, type: text}\nconnections:\n  fake:\n    - {id: c1, if: {rules: [{field: b, is: not_empty}]}}\n")
		asJSON(s.with("super")).PutJSON("/cp/forms/linked/build", map[string]any{"sections": []any{map[string]any{"fields": []any{map[string]any{"handle": "a", "type": "text"}}}}}).
			AssertUnprocessable().
			AssertJSONPath("errors.form.0", `The fake connection number 1 no longer fits the form (change it on the Connect tab): if: rule 1: field "b" is not an input field of the form: name a field above it; use one of a.`)

		// An Inertia visit goes back with the same keys.
		s.inertia("super").from(url).PutJSON(url, map[string]any{"sections": []any{map[string]any{"fields": []any{map[string]any{"handle": "Bad", "type": "text"}}}}}).
			AssertRedirectBackWithErrors("fields.Bad")
		// Nothing was saved.
		if f, _ := s.cms.Form(s.ctx(), "everything"); len(f.Sections) != 2 {
			t.Errorf("sections = %d, want the original 2", len(f.Sections))
		}
	})
}

func TestTheConnectPages(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := formPanelSite(t, driver, formOptions{configure: func(cfg *skriveri.Config) {
			cfg.FormConnectors = append(cfg.FormConnectors, &notReadyConnector{newFakeConnector("sheet")})
		}, forms: map[string]string{"multi.yaml": `title: Multi
fields:
  - {handle: name, type: name, display: Your name}
  - {handle: email, type: email, display: Email}
  - handle: kind
    type: select
    config: {options: [{value: a, label: A}, b]}
  - {handle: heading, type: heading, config: {text: Hi}}
connections:
  fake:
    - {id: one, enabled: false, label: first, if: {match: any, rules: [{field: kind, is: equals, value: a}]}}
    - {id: two, label: second}
  gone:
    - {id: three}
`}})
		page := s.inertia("super").Get("/cp/forms/multi/connect").AssertOK().AssertJSONPath("component", "Forms/Connect").
			AssertProp("form.handle", "multi").
			AssertProp("permissions.configure", true).
			AssertProp("connectors", []map[string]any{
				{"handle": "email", "title": "Email", "description": "Sends each submission by email: to fixed addresses, and to an email field's address.", "configured": true, "hint": nil, "count": 0},
				{"handle": "fake", "title": "Fake", "description": "Records deliveries.", "configured": true, "hint": nil, "count": 2},
				{"handle": "sheet", "title": "Sheet", "description": "Records deliveries.", "configured": false, "hint": "Add the sheet's key to the environment.", "count": 0},
				{"handle": "webhook", "title": "Webhook", "description": "Sends each submission as JSON to a URL.", "configured": true, "hint": nil, "count": 0},
			}).
			AssertProp("orphans", []map[string]any{{"handle": "gone", "count": 1}})
		_ = page

		s.inertia("super").Get("/cp/forms/multi/connect/fake").AssertOK().AssertJSONPath("component", "Forms/Connector").
			AssertProp("connector", map[string]any{"handle": "fake", "title": "Fake", "description": "Records deliveries.", "configured": true, "hint": nil}).
			AssertProp("fields", []map[string]any{{"handle": "label", "type": "text", "display": "Label", "instructions": "", "required": false, "config": map[string]any{}}}).
			AssertProp("connections.0", map[string]any{"id": "one", "enabled": false, "settings": map[string]any{"label": "first"},
				"if": map[string]any{"match": "any", "rules": []any{map[string]any{"field": "kind", "is": "equals", "value": "a"}}}}).
			AssertProp("connections.1", map[string]any{"id": "two", "enabled": true, "if": nil, "settings": map[string]any{"label": "second"}}).
			AssertProp("form_fields", []map[string]any{
				{"handle": "name", "label": "Your name", "type": "name", "email": false},
				{"handle": "email", "label": "Email", "type": "email", "email": true},
				{"handle": "kind", "label": "Kind", "type": "select", "email": false, "options": []any{map[string]any{"value": "a", "label": "A"}, map[string]any{"value": "b", "label": "b"}}},
			}).
			AssertProp("operators.0.value", "equals")
		s.inertia("super").Get("/cp/forms/multi/connect/sheet").AssertOK().AssertProp("connector.hint", "Add the sheet's key to the environment.").AssertProp("connections", []any{})
		s.inertia("super").Get("/cp/forms/multi/connect/nope").AssertNotFound()
		s.inertia("super").Get("/cp/forms/nowhere/connect").AssertNotFound()
		s.inertia("reader").Get("/cp/forms/multi/connect").AssertForbidden().AssertProp("permission", "configure multi forms")
		s.inertia("reader").Get("/cp/forms/multi/connect/fake").AssertForbidden()
		s.inertia("nobody").Get("/cp/forms/multi/connect").AssertForbidden().AssertProp("permission", "view multi submissions")
	})
}

// notReadyConnector is a connector that says it needs setting up.
type notReadyConnector struct{ *fakeConnector }

func (*notReadyConnector) Configured() (bool, string) {
	return false, "Add the sheet's key to the environment."
}

func TestSavingAConnectorsConnections(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := formPanelSite(t, driver, formOptions{configure: func(cfg *skriveri.Config) {
			other := newFakeConnector("other")
			cfg.FormConnectors = append(cfg.FormConnectors, other)
		}})
		s.saveForm(t, "multi", `title: Multi
fields:
  - {handle: name, type: name}
  - {handle: kind, type: text}
connections:
  fake:
    - {id: one, label: first}
  other:
    - {id: keep, label: untouched}
`)
		url := "/cp/forms/multi/connect/fake"
		body := map[string]any{"connections": []any{
			map[string]any{"id": "one", "enabled": true, "label": "changed"},
			map[string]any{"enabled": false, "label": "", "if": map[string]any{"match": "all", "rules": []any{map[string]any{"field": "kind", "is": "equals", "value": 5}}}},
		}}
		s.inertia("reader").from(url).PutJSON(url, body).AssertForbidden().AssertProp("permission", "configure multi forms")
		s.inertia("builder").from(url).PutJSON(url, body).AssertRedirect(url).AssertFlash("success", "Fake connections saved.")

		f, err := s.cms.Form(s.ctx(), "multi")
		if err != nil {
			t.Fatal(err)
		}
		list := f.Connections["fake"]
		if len(list) != 2 || list[0]["id"] != "one" || list[0]["label"] != "changed" || list[0]["enabled"] != true {
			t.Fatalf("connections = %v", list)
		}
		if id, _ := list[1]["id"].(string); !content.ValidID(id) || list[1]["enabled"] != false {
			t.Errorf("the new connection = %v, want a ULID and enabled false", list[1])
		}
		if _, has := list[1]["label"]; has {
			t.Errorf("an empty setting was stored: %v", list[1])
		}
		if want := (map[string]any{"match": "all", "rules": []any{map[string]any{"field": "kind", "is": "equals", "value": int64(5)}}}); fmt.Sprint(list[1]["if"]) != fmt.Sprint(want) {
			t.Errorf("if = %#v, want %#v", list[1]["if"], want)
		}
		if got := f.Connections["other"]; len(got) != 1 || got[0]["label"] != "untouched" {
			t.Errorf("another connector's connections changed: %v", got)
		}
		// The page reads them back.
		s.inertia("super").Get(url).AssertProp("connections.1.if.rules.0.value", 5)

		// An empty list removes the connector's key.
		s.inertia("super").from(url).PutJSON(url, map[string]any{"connections": []any{}}).AssertRedirect(url)
		if f, _ := s.cms.Form(s.ctx(), "multi"); len(f.Connections["fake"]) != 0 || len(f.Connections["other"]) != 1 {
			t.Errorf("connections = %v", f.Connections)
		}
		if data, _ := os.ReadFile(filepath.Join(s.dir, "forms", "multi.yaml")); s.cms.Config().Driver == skriveri.DriverFlatFile && strings.Contains(string(data), "fake") {
			t.Errorf("the file still mentions the connector:\n%s", data)
		}

		s.inertia("super").PutJSON("/cp/forms/multi/connect/nope", body).AssertNotFound()
		s.inertia("super").PutJSON("/cp/forms/nowhere/connect/fake", body).AssertNotFound()
	})
}

func TestConnectionProblemsAreKeyedByIndexAndField(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := formPanelSite(t, driver, formOptions{configure: func(cfg *skriveri.Config) {
			c := newFakeConnector("strict")
			c.settings = []content.Field{
				{Handle: "label", Type: "text", Display: "Label", Required: true, Config: map[string]any{"max_length": 5}},
				{Handle: "kind", Type: "select", Display: "Kind", Config: map[string]any{"options": []any{"a", "b"}}},
			}
			cfg.FormConnectors = append(cfg.FormConnectors, c)
		}})
		s.saveForm(t, "multi", "title: Multi\nfields:\n  - {handle: name, type: name}\n")
		url := "/cp/forms/multi/connect/strict"
		res := asJSON(s.with("super")).PutJSON(url, map[string]any{"connections": []any{
			map[string]any{"label": "fine", "kind": "a"},
			map[string]any{"label": "far too long", "kind": "z"},
			map[string]any{"id": "x", "if": map[string]any{"rules": []any{map[string]any{"field": "nope", "is": "equals", "value": 1}}}},
			map[string]any{"id": "x", "label": "dup"},
		}}).AssertUnprocessable()
		res.AssertJSONPath("errors", map[string]any{
			"connections.1.label": []any{"Must be 5 characters or fewer."},
			"connections.1.kind":  []any{"Choose one of: a, b."},
			"connections.2.label": []any{"This field is required."},
		})
		// Saving what passes the settings checks reaches the form's own
		// checks: conditions and ids.
		res = asJSON(s.with("super")).PutJSON(url, map[string]any{"connections": []any{
			map[string]any{"id": "x", "label": "one", "if": map[string]any{"rules": []any{map[string]any{"field": "nope", "is": "equals", "value": 1}}}},
			map[string]any{"id": "x", "label": "dup"},
		}}).AssertUnprocessable()
		res.AssertJSONPath("errors", map[string]any{
			"connections.0.if": []any{"Rule 1 looks at a field that isn't above this one. Choose a field that comes earlier in the form."},
			"connections.1.id": []any{"Another connection has this id."},
		})
		s.inertia("super").from(url).PutJSON(url, map[string]any{"connections": []any{map[string]any{"label": "far too long"}}}).AssertRedirectBackWithErrors("connections.0.label")
		if f, _ := s.cms.Form(s.ctx(), "multi"); len(f.Connections) != 0 {
			t.Errorf("a refused save stored %v", f.Connections)
		}
	})
}

// A settings-only field type no connector of this tree registers is passed
// through by name.
type addressesConnector struct{ *fakeConnector }

func (a *addressesConnector) Settings(*content.Form) []content.Field {
	return []content.Field{{Handle: "to", Type: "text", Display: "To", Config: map[string]any{"max_length": 100}}, {Handle: "body", Type: "form_template", Display: "Body", Config: map[string]any{"markdown": true}}}
}

func TestConnectorSettingsOfUnknownFieldTypesPassThrough(t *testing.T) {
	t.Parallel()
	s := formPanelSite(t, nil, formOptions{configure: func(cfg *skriveri.Config) {
		cfg.FormConnectors = append(cfg.FormConnectors, &addressesConnector{newFakeConnector("mailer")})
	}})
	s.inertia("super").Get("/cp/forms/contact/connect/mailer").AssertOK().
		AssertProp("fields.1", map[string]any{"handle": "body", "type": "form_template", "display": "Body", "instructions": "", "required": false, "config": map[string]any{"markdown": true}})
}

func TestTheSettingsPage(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := formPanelSite(t, driver, formOptions{noContact: true, forms: map[string]string{"everything.yaml": strings.Replace(builderFormYAML, "config: {}\n", "", 1)},
			exts: []skriveri.Extension{&configExtension{}}})
		s.saveForm(t, "plain", "title: Plain\nfields:\n  - {handle: a, type: text}\n")

		s.inertia("super").Get("/cp/forms/everything/settings").AssertOK().AssertJSONPath("component", "Forms/Settings").
			AssertProp("form.handle", "everything").
			AssertProp("settings", map[string]any{
				"title": "Everything", "submit_label": "Send it", "store": true, "retention_days": 90, "success": "Thanks.", "redirect": "/thanks",
				"honeypot": "web_site", "honeypot_behavior": "spam",
				"access": map[string]any{"close_at": "2027-01-31T23:59:00Z", "limit": 100, "limit_period": "day", "require_login": true, "closed_message": "Closed.", "login_message": "Sign in."},
			}).
			AssertProp("defaults", map[string]any{"submit_label": "Send it", "success": "Thanks. Your submission has been received.", "honeypot": "fax_number", "honeypot_behavior": "ignore", "limit_period": "total"}).
			AssertProp("sections", []map[string]any{{"display": "CRM", "fields": []map[string]any{{"handle": "crm_list", "type": "text", "display": "List", "instructions": "", "required": false, "config": map[string]any{"max_length": 6}}}}}).
			AssertProp("config", map[string]any{}).
			AssertProp("submission_count", 0).
			AssertProp("delete_url", "/cp/forms/everything")
		s.inertia("super").Get("/cp/forms/plain/settings").AssertOK().
			AssertProp("settings", map[string]any{
				"title": "Plain", "submit_label": "", "store": true, "retention_days": 0, "success": "", "redirect": "",
				"honeypot": "fax_number", "honeypot_behavior": "ignore",
				"access": map[string]any{"close_at": nil, "limit": 0, "limit_period": "total", "require_login": false, "closed_message": "", "login_message": ""},
			}).AssertProp("defaults.submit_label", "Submit")

		s.inertia("reader").Get("/cp/forms/plain/settings").AssertForbidden().AssertProp("permission", "configure plain forms")
		s.inertia("builder").Get("/cp/forms/plain/settings").AssertOK()
		s.inertia("super").Get("/cp/forms/nowhere/settings").AssertNotFound()
	})
}

// configExtension adds a setting to every form, as a FormConfigurer.
type configExtension struct{}

func (*configExtension) ExtensionName() string { return "crm" }

func (*configExtension) FormConfigFields(string) []skriveri.FormConfigSection {
	return []skriveri.FormConfigSection{{Display: "CRM", Fields: []content.Field{{Handle: "crm_list", Type: "text", Display: "List", Config: map[string]any{"max_length": 6}}}}}
}

func TestSavingTheSettings(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := formPanelSite(t, driver, formOptions{noContact: true, exts: []skriveri.Extension{&configExtension{}}})
		s.saveForm(t, "plain", "title: Plain\nfields:\n  - {handle: a, type: text}\nconnections:\n  fake:\n    - {id: c1, label: x}\n")
		url := "/cp/forms/plain/settings"

		body := map[string]any{
			"title": " Plain form ", "submit_label": "Send", "store": false, "retention_days": 30, "success": "Done.", "redirect": "/thanks",
			"honeypot": "website", "honeypot_behavior": "ignore",
			"access": map[string]any{"close_at": "2027-06-30T12:00:00+02:00", "limit": 10, "limit_period": "week", "require_login": true, "closed_message": "No.", "login_message": "Sign in."},
			"config": map[string]any{"crm_list": "abc"},
		}
		s.inertia("reader").from(url).PutJSON(url, body).AssertForbidden()
		s.inertia("builder").from(url).PutJSON(url, body).AssertRedirect(url).AssertFlash("success", "Settings saved.")
		f, err := s.cms.Form(s.ctx(), "plain")
		if err != nil {
			t.Fatal(err)
		}
		if f.Title != "Plain form" || f.SubmitLabel != "Send" || f.Stores() || f.RetentionDays != 30 || f.Success != "Done." || f.Redirect != "/thanks" ||
			f.HoneypotName() != "website" || f.Access == nil || f.Access.Limit != 10 || f.Access.LimitPeriod != "week" || !f.Access.RequireLogin ||
			f.Access.CloseAt == nil || !f.Access.CloseAt.Equal(time.Date(2027, 6, 30, 10, 0, 0, 0, time.UTC)) || f.Config["crm_list"] != "abc" {
			t.Errorf("saved = %+v access %+v", f, f.Access)
		}
		// Fields and connections are as stored.
		if len(f.Sections) != 1 || len(f.Connections["fake"]) != 1 {
			t.Errorf("fields or connections changed: %+v", f)
		}

		// Defaults are written as absent; a key that is left out stays.
		s.inertia("super").from(url).PutJSON(url, map[string]any{"store": true, "honeypot": "fax_number", "access": map[string]any{"limit_period": "total"}, "config": map[string]any{}}).AssertRedirect(url)
		f, _ = s.cms.Form(s.ctx(), "plain")
		if !f.Stores() || f.Store != nil || f.Honeypot != nil || f.Access != nil || f.Config != nil || f.Title != "Plain form" || f.Redirect != "/thanks" {
			t.Errorf("after defaults = %+v", f)
		}
		if data, _ := os.ReadFile(filepath.Join(s.dir, "forms", "plain.yaml")); s.cms.Config().Driver == skriveri.DriverFlatFile && (strings.Contains(string(data), "honeypot") || strings.Contains(string(data), "store")) {
			t.Errorf("defaults written to the file:\n%s", data)
		}
		// An empty honeypot turns it off.
		s.inertia("super").from(url).PutJSON(url, map[string]any{"honeypot": ""}).AssertRedirect(url)
		if f, _ := s.cms.Form(s.ctx(), "plain"); f.HoneypotName() != "" {
			t.Errorf("honeypot = %q", f.HoneypotName())
		}
		s.inertia("super").PutJSON("/cp/forms/nowhere/settings", body).AssertNotFound()
	})
}

func TestSettingsProblemsAreKeyedByTheSetting(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := formPanelSite(t, driver, formOptions{noContact: true, exts: []skriveri.Extension{&configExtension{}}})
		s.saveForm(t, "plain", "title: Plain\nfields:\n  - {handle: a, type: text}\n  - {handle: website, type: text}\n")
		url := "/cp/forms/plain/settings"
		res := asJSON(s.with("super")).PutJSON(url, map[string]any{
			"retention_days": -1, "redirect": "https://evil.example", "honeypot": "website", "honeypot_behavior": "spam", "store": false,
			"access": map[string]any{"limit": -2, "limit_period": "decade", "close_at": "tomorrow"},
			"config": map[string]any{"crm_list": "far too long"},
		}).AssertUnprocessable()
		res.AssertJSONPath("errors", map[string]any{
			"retention_days":      []any{"Use a whole number of days, or 0 to keep submissions until they are deleted."},
			"redirect":            []any{`Use a path on this site that starts with a single "/", such as /thanks.`},
			"honeypot":            []any{"A field of the form already has this name. Choose another name for the spam trap."},
			"honeypot_behavior":   []any{`Keeping caught submissions as spam needs the form to keep submissions. Turn "Keep submissions" on, or choose "Ignore it".`},
			"access.limit":        []any{"Use a whole number of submissions, or 0 for no limit."},
			"access.limit_period": []any{"Choose how the limit is counted."},
			"access.close_at":     []any{"Enter a valid date and time."},
			"config.crm_list":     []any{"Must be 6 characters or fewer."},
		})
		s.inertia("super").from(url).PutJSON(url, map[string]any{"retention_days": "many"}).AssertStatus(400)
		s.inertia("super").from(url).PutJSON(url, map[string]any{"retention_days": -1}).AssertRedirectBackWithErrors("retention_days")
		if f, _ := s.cms.Form(s.ctx(), "plain"); f.RetentionDays != 0 || f.Redirect != "" {
			t.Errorf("a refused save stored %+v", f)
		}
	})
}

func TestDeletingAForm(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := formPanelSite(t, driver, formOptions{})
		s.saveForm(t, "empty", "title: Empty\nfields:\n  - {handle: a, type: text}\n")
		s.fill(t, 2)

		s.inertia("reader").DeleteJSON("/cp/forms/empty").AssertForbidden().AssertProp("permission", "configure empty forms")
		s.inertia("builder").DeleteJSON("/cp/forms/empty").AssertRedirect("/cp/forms").AssertFlash("success", "Deleted the form “Empty”.")
		if _, err := s.cms.Form(s.ctx(), "empty"); err == nil {
			t.Error("the form is still there")
		}

		// With submissions, it is refused with their count.
		asJSON(s.with("super")).DeleteJSON("/cp/forms/contact").AssertConflict().
			AssertJSONPath("code", "form_has_submissions").AssertJSONPath("submissions", float64(2)).
			AssertJSONPath("message", "This form has 2 submissions, which deleting it would delete as well. Confirm that they should go too.")
		s.inertia("super").DeleteJSON("/cp/forms/contact").AssertRedirectBackWithErrors("with_submissions")
		// with_submissions needs the right to delete them too.
		s.inertia("builder").DeleteJSON("/cp/forms/contact", map[string]any{"with_submissions": true}).AssertForbidden().AssertProp("permission", "delete contact submissions")
		if _, err := s.cms.Form(s.ctx(), "contact"); err != nil {
			t.Fatal(err)
		}
		asJSON(s.with("super")).DeleteJSON("/cp/forms/contact", map[string]any{"with_submissions": true}).AssertOK().
			AssertJSONPath("deleted", "contact").AssertJSONPath("redirect", "/cp/forms")
		if _, err := s.cms.Form(s.ctx(), "contact"); err == nil {
			t.Error("the form is still there")
		}
		if n, _ := s.repo(t).Count(s.ctx(), storageQuery("contact")); n != 0 {
			t.Errorf("submissions left = %d", n)
		}
		s.inertia("super").DeleteJSON("/cp/forms/nowhere").AssertNotFound()
	})
}

func TestEveryFormsPageGoesThroughThePanelPagers(t *testing.T) {
	t.Parallel()
	pager := &recordingPager{}
	s := formPanelSite(t, nil, formOptions{exts: []skriveri.Extension{pager}})
	sub := s.fill(t, 1)[0]
	for _, path := range []string{
		"/cp/forms", "/cp/forms/contact", "/cp/forms/contact/submissions/" + sub.ID, "/cp/forms/contact/build",
		"/cp/forms/contact/connect", "/cp/forms/contact/connect/fake", "/cp/forms/contact/settings",
	} {
		s.inertia("super").Get(path).AssertOK().AssertProp("extra", true)
	}
	want := []string{"Forms/Index", "Forms/Submissions", "Forms/Submission", "Forms/Builder", "Forms/Connect", "Forms/Connector", "Forms/Settings"}
	if !slices.Equal(pager.seen, want) {
		t.Errorf("pager saw %v, want %v", pager.seen, want)
	}
}

// recordingPager adds a prop to every page and records their components.
type recordingPager struct{ seen []string }

func (*recordingPager) ExtensionName() string { return "pager" }

func (p *recordingPager) PanelPage(_ *web.Request, page *skriveri.PanelPage) (*web.Response, error) {
	p.seen = append(p.seen, page.Component)
	page.Props["extra"] = true

	return nil, nil
}

// storageQuery selects every submission of a form in every site.
func storageQuery(form string) storage.SubmissionQuery {
	return storage.SubmissionQuery{Form: form, Site: content.AllSites}
}
