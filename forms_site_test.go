package skriveri_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"testing/fstest"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"
	"go.laravel.com/routing"
	"go.laravel.com/web"
	"go.laravel.com/webtest"

	"github.com/caskstack/skriveri"
	"github.com/caskstack/skriveri/content"
)

// formPageViews are the host application's views for the public form tests:
// a page for each form, and a page with two forms.
func formPageViews() fstest.MapFS {
	page := func(body string) *fstest.MapFile {
		return &fstest.MapFile{Data: []byte(`<!DOCTYPE html><html><head>{{head}}</head><body>` + body + `</body></html>`)}
	}

	return fstest.MapFS{
		"form.html":  page(`{{with skriveriForm .Handle}}{{template "skriveri::form" .}}{{end}}`),
		"forms.html": page(`{{with skriveriForm "contact"}}{{template "skriveri::form" .}}{{end}}{{with skriveriForm "survey"}}{{template "skriveri::form" .}}{{end}}`),
		"subs.html":  page(`<ul>{{range skriveriSubmissions "contact" 10}}<li>{{.Get "name"}}|{{.Get "message"}}</li>{{end}}</ul>`),
	}
}

// pageSite is a form site whose application has pages that show forms.
type pageSite struct {
	*formSite
}

// newPageSite builds an application with the contact form saved and the
// pages /contact, /two, /form/{handle}, and /subs.
func newPageSite(t *testing.T, o formOptions) *pageSite {
	t.Helper()

	return newPageSiteViews(t, o, nil)
}

// newPageSiteViews is newPageSite with more of the application's views, such
// as copies of the package's.
func newPageSiteViews(t *testing.T, o formOptions, more fstest.MapFS) *pageSite {
	t.Helper()
	views := formPageViews()
	for name, f := range more {
		views[name] = f
	}
	dir := t.TempDir()
	writeConfig(t, dir)
	for name, body := range o.forms {
		if err := os.MkdirAll(filepath.Join(dir, "forms"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "forms", name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	fake := newFakeConnector("fake")
	env := map[string]string{
		"SKRIVERI_SUBMISSIONS_PATH": filepath.Join(t.TempDir(), "submissions"),
		"SKRIVERI_CONTENT_PATH":     dir,
		"SKRIVERI_WATCH":            "false",
	}
	for k, v := range o.env {
		env[k] = v
	}
	cms := skriveri.New(func(cfg *skriveri.Config) {
		cfg.FormConnectors = []skriveri.FormConnector{fake}
		cfg.FormsRateLimit = 1000
		if o.configure != nil {
			o.configure(cfg)
		}
	})
	t.Cleanup(func() { _ = cms.Close() })
	for _, x := range o.exts {
		cms.Extend(x)
	}
	opts := append([]laraveltest.Option{local, laraveltest.Env(env), laraveltest.FakeDisk("public")}, o.with...)
	client := laraveltest.New(t, laravel.Options{
		Packages: []laravel.Package{cms},
		Views:    views,
		Routes: laravel.Routes{Web: func(route *routing.Router, _ *config.Config) {
			route.View("/contact", "form", map[string]any{"Handle": "contact"})
			route.View("/two", "forms", nil)
			route.View("/subs", "subs", nil)
			route.Get("/props/{handle}", func(r *web.Request) *web.Response {
				props, err := cms.FormProps(r, r.PathValue("handle"))
				if err != nil {
					return web.JSON(map[string]any{"error": err.Error()}).WithStatus(http.StatusNotFound)
				}

				return web.JSON(props)
			})
			route.Get("/form/{handle}", func(r *web.Request) *web.Response {
				return web.View("form", map[string]any{"Handle": r.PathValue("handle")})
			})

		}},
	}, opts...)
	s := &pageSite{&formSite{site: &site{Client: client, cms: cms, dir: dir}, fake: fake}}
	if !o.noContact {
		s.saveForm(t, "contact", contactYAML)
	}

	return s
}

func regexpFind(re, in string) string {
	m := regexp.MustCompile(re).FindStringSubmatch(in)
	if m == nil {
		return ""
	}

	return m[1]
}

// everythingYAML is a form with one field of every type.
const everythingYAML = `title: Everything
success: All done.
sections:
  - display: All of them
    instructions: Every type.
    fields:
      - {handle: f_text, type: text, display: Text}
      - {handle: f_name, type: name, display: Name}
      - {handle: f_email, type: email, display: Email}
      - {handle: f_url, type: url, display: Website}
      - {handle: f_phone, type: phone, display: Phone}
      - {handle: f_number, type: number, display: Number}
      - {handle: f_currency, type: currency, display: Amount}
      - {handle: f_date, type: date, display: Date}
      - {handle: f_time, type: time, display: Time}
      - {handle: f_area, type: textarea, display: Area}
      - {handle: f_select, type: select, display: Select, config: {options: [a, b, c]}}
      - {handle: f_radio, type: radio, display: Radio, config: {options: [a, b, c]}}
      - {handle: f_checks, type: checkboxes, display: Checks, config: {options: [a, b, c]}}
      - {handle: f_yesno, type: yes_no, display: Yes or no}
      - {handle: f_image, type: image_choice, display: Image, config: {options: [{value: x, label: X, image: "forms/x.png"}, {value: y, label: Y, image: "forms/y.png"}]}}
      - {handle: f_toggle, type: toggle, display: Toggle}
      - {handle: f_scale, type: scale, display: Scale, config: {max: 5}}
      - {handle: f_rating, type: rating, display: Rating, config: {max: 5}}
      - {handle: f_rank, type: ranking, display: Rank, config: {options: [a, b, c]}}
      - {handle: f_dict, type: dictionary, display: Country, config: {dictionary: countries}}
      - {handle: f_heading, type: heading, config: {text: A heading}}
      - {handle: f_para, type: paragraph, config: {text: A paragraph}}
      - {handle: f_banner, type: banner, config: {text: A banner, tone: warning}}
      - {handle: f_space, type: spacer}
      - handle: f_group
        type: group
        display: Group
        fields:
          - {handle: g_one, type: text, display: Inside}
`

// everythingPosted is what a visitor posts to the form of every type.
func everythingPosted() url.Values {
	return url.Values{
		"f_text":     {"hello"},
		"f_name":     {"Ada Lovelace"},
		"f_email":    {"ada@example.com"},
		"f_url":      {"https://example.com/a"},
		"f_phone":    {"+1 555 123 4567"},
		"f_number":   {"42"},
		"f_currency": {"19.99"},
		"f_date":     {"2026-05-01"},
		"f_time":     {"13:30"},
		"f_area":     {"two\nlines"},
		"f_select":   {"b"},
		"f_radio":    {"c"},
		"f_checks[]": {"a", "c"},
		"f_yesno":    {"yes"},
		"f_image":    {"y"},
		"f_toggle":   {"1"},
		"f_scale":    {"3"},
		"f_rating":   {"4"},
		"f_rank[]":   {"c", "a", "b"},
		"f_dict":     {"NO"},
		"g_one":      {"inside"},
	}
}

const (
	submitPath = "/skriveri/forms/"
	here       = "http://example.com/"
)

// browser returns a client that posts as a browser does from page: it sends
// the Referer, and keeps redirects for the test to read.
func (s *pageSite) browser(page string) *webtest.Client {
	return s.Client.Client.From(here + strings.TrimPrefix(page, "/")).WithoutRedirects()
}

// body reads a JSON response into a map.
func formJSON(t testing.TB, res *webtest.Response) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal([]byte(res.Body), &out); err != nil {
		t.Fatalf("response is not JSON (%d): %v\n%s", res.Status, err, res.Body)
	}

	return out
}

// location returns where a response redirects.
func location(res *webtest.Response) string { return res.Header.Get("Location") }

// seen returns the page's text at path, after a visit.
func (s *pageSite) page(path string) string { return s.Get(path).Body }

// stored lists a form's submitted submissions.
func (s *pageSite) stored(t testing.TB, form string) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, sub := range s.listed(t, form, skriveri.SubmissionFilter{}) {
		out = append(out, sub.Data)
	}

	return out
}

func TestAcceptedBrowserPostFlashesTheSuccessMessageAndRedirectsBack(t *testing.T) {
	s := newPageSite(t, formOptions{})
	res := s.browser("/contact").Post(submitPath+"contact", url.Values{"name": {"Ada"}, "email": {"ada@example.com"}, "message": {"Hello."}})
	if res.Status != http.StatusFound || location(res) != "/contact#skriveri-form-contact" {
		t.Fatalf("got %d to %q, want 302 back to the form", res.Status, location(res))
	}
	if got := s.stored(t, "contact"); len(got) != 1 || got[0]["name"] != "Ada" {
		t.Fatalf("stored = %v", got)
	}
	page := s.page("/contact")
	if !strings.Contains(page, `<p class="skriveri-form__success" role="status">Thanks, we will write back.</p>`) {
		t.Errorf("no success message:\n%s", page)
	}
	if strings.Contains(page, "<form") || strings.Contains(page, "form.js") {
		t.Errorf("the success page still has the form:\n%s", page)
	}
	// The message is shown once.
	if again := s.page("/contact"); !strings.Contains(again, "<form") || strings.Contains(again, "role=\"status\"") {
		t.Errorf("the message came back:\n%s", again)
	}
}

func TestAcceptedPostWithoutAReferrerGoesHome(t *testing.T) {
	s := newPageSite(t, formOptions{})
	res := s.Client.Client.WithoutRedirects().Post(submitPath+"contact", url.Values{"name": {"Ada"}, "email": {"ada@example.com"}, "message": {"Hello."}})
	if res.Status != http.StatusFound || location(res) != "/" {
		t.Fatalf("got %d to %q, want 302 to /", res.Status, location(res))
	}
}

func TestAFormsRedirectIsFollowedAndOnlyEverLocal(t *testing.T) {
	s := newPageSite(t, formOptions{noContact: true})
	s.saveForm(t, "thanks", "redirect: /thanks\nfields:\n  - {handle: name, type: text}\n")
	res := s.browser("/contact").Post(submitPath+"thanks", url.Values{"name": {"Ada"}})
	if res.Status != http.StatusFound || location(res) != "/thanks" {
		t.Fatalf("got %d to %q, want 302 to /thanks", res.Status, location(res))
	}

	// A redirect that is not a local path is refused when the form is saved,
	// and the Referer is only ever followed when it names this site.
	for _, away := range []string{"https://evil.example/x", "//evil.example/x", `/\evil.example`} {
		f, err := content.ParseForm("away", []byte("redirect: "+away+"\nfields:\n  - {handle: name, type: text}\n"))
		if err == nil {
			err = s.cms.SaveForm(s.ctx(), f, true)
		}
		if err == nil {
			t.Errorf("a redirect to %q was saved", away)
		}
	}
	s.saveForm(t, "plain", "fields:\n  - {handle: name, type: text}\n")
	for _, referer := range []string{
		"https://evil.example/contact",
		"//evil.example/contact",
		"http://example.com.evil.example/x",
		`http://example.com//evil.example/x`,
		`http://example.com/\\evil.example`,
		"javascript:alert(1)",
		"not a url",
		"",
	} {
		res := s.Client.Client.WithHeader("Referer", referer).WithoutRedirects().Post(submitPath+"plain", url.Values{"name": {"Ada"}})
		loc := location(res)
		if res.Status != http.StatusFound || !strings.HasPrefix(loc, "/") || strings.HasPrefix(loc, "//") || strings.Contains(loc, `\`) {
			t.Errorf("referer %q: %d to %q, want a local path", referer, res.Status, loc)
		}
		if strings.Contains(referer, "evil") && !strings.HasPrefix(referer, "http://example.com/") && loc != "/" {
			t.Errorf("referer %q: redirected to %q, want /", referer, loc)
		}
	}
}

func TestAnInvalidBrowserPostReturnsErrorsAndOldInputToItsForm(t *testing.T) {
	s := newPageSite(t, formOptions{})
	res := s.browser("/contact?x=1").Post(submitPath+"contact", url.Values{"name": {"Ada \"Lovelace\""}, "email": {"not an email"}, "topic": {"sales"}})
	if res.Status != http.StatusFound || location(res) != "/contact?x=1#skriveri-form-contact" {
		t.Fatalf("got %d to %q", res.Status, location(res))
	}
	if got := s.stored(t, "contact"); len(got) != 0 {
		t.Fatalf("stored %v", got)
	}
	page := s.page("/contact?x=1")
	for _, want := range []string{
		`class="skriveri-form__errors" role="alert" tabindex="-1" data-skriveri-errors`,
		`<a href="#skriveri-contact-email">Email: Enter an email address, such as name@example.com.`,
		`<a href="#skriveri-contact-company">Company: This field is required.</a>`,
		`<a href="#skriveri-contact-message">Message: This field is required.</a>`,
		`value="Ada &#34;Lovelace&#34;"`,
		`value="not an email"`,
		`<option value="sales" selected>Sales</option>`,
		`aria-invalid="true"`,
		`aria-describedby="skriveri-contact-email-error"`,
		`id="skriveri-contact-email-error"`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the page lacks %s\n%s", want, page)
		}
	}
	if strings.Contains(page, `skriveri-contact-name-error`) {
		t.Error("the name, which was valid, has an error")
	}
	// The errors are shown once, and the input is forgotten.
	if again := s.page("/contact"); strings.Contains(again, "errors") || strings.Contains(again, "not an email") {
		t.Errorf("errors or input came back:\n%s", again)
	}
}

func TestErrorsAndOldInputBelongToTheFormPostedTo(t *testing.T) {
	s := newPageSite(t, formOptions{forms: map[string]string{"survey.yaml": "title: Survey\nfields:\n  - {handle: name, type: text, display: Your name, required: true}\n  - {handle: note, type: textarea, display: Note}\n"}})
	s.browser("/two").Post(submitPath+"survey", url.Values{"name": {""}, "note": {"survey note"}})
	page := s.page("/two")
	survey := page[strings.Index(page, `id="skriveri-form-survey"`):]
	contact := page[:strings.Index(page, `id="skriveri-form-survey"`)]
	if !strings.Contains(survey, "data-skriveri-errors") || !strings.Contains(survey, "survey note") {
		t.Errorf("the survey lost its errors or input:\n%s", survey)
	}
	if strings.Contains(contact, "data-skriveri-errors") || strings.Contains(contact, "survey note") || strings.Contains(contact, "aria-invalid") {
		t.Errorf("the contact form got the survey's errors or input:\n%s", contact)
	}

	// A success is the form's alone.
	s.browser("/two").Post(submitPath+"contact", url.Values{"name": {"Ada"}, "email": {"ada@example.com"}, "message": {"Hi"}})
	page = s.page("/two")
	if strings.Count(page, `role="status"`) != 1 || !strings.Contains(page[:strings.Index(page, `id="skriveri-form-survey"`)], `role="status"`) {
		t.Errorf("the success is not the contact form's alone:\n%s", page)
	}
}

func TestARestrictedFormShowsOnlyItsMessage(t *testing.T) {
	s := newPageSite(t, formOptions{noContact: true})
	s.saveForm(t, "shut", "title: Shut\nfields:\n  - {handle: name, type: text}\naccess:\n  close_at: 2000-01-01T00:00:00Z\n  closed_message: We are closed <b>now</b>.\n")
	page := s.page("/form/shut")
	if !strings.Contains(page, `We are closed &lt;b&gt;now&lt;/b&gt;.`) || strings.Contains(page, "<form") || strings.Contains(page, `name="name"`) {
		t.Errorf("a closed form shows more than its message:\n%s", page)
	}

	// Posting to it from a browser sends the message back as a form error.
	res := s.browser("/form/shut").Post(submitPath+"shut", url.Values{"name": {"Ada"}})
	if res.Status != http.StatusFound || location(res) != "/form/shut#skriveri-form-shut" {
		t.Fatalf("got %d to %q", res.Status, location(res))
	}
	if got := s.stored(t, "shut"); len(got) != 0 {
		t.Errorf("stored %v", got)
	}

	s.saveForm(t, "members", "title: Members\nfields:\n  - {handle: name, type: text}\naccess:\n  require_login: true\n  login_message: Please sign in first.\n")
	if page := s.page("/form/members"); !strings.Contains(page, "Please sign in first.") || strings.Contains(page, "<form") {
		t.Errorf("a members form shows a guest more than its message:\n%s", page)
	}
	res = s.Client.Client.WithoutRedirects().Post(submitPath+"members", url.Values{"name": {"Ada"}})
	if res.Status != http.StatusFound {
		t.Errorf("a guest's post: %d", res.Status)
	}
	if got := s.stored(t, "members"); len(got) != 0 {
		t.Errorf("a guest was let in: %v", got)
	}
}

func TestAnUnknownFormIs404(t *testing.T) {
	s := newPageSite(t, formOptions{})
	if res := s.browser("/contact").Post(submitPath+"nope", url.Values{"a": {"b"}}); res.Status != http.StatusNotFound {
		t.Errorf("browser: %d", res.Status)
	}
	res := s.PostJSON(submitPath+"nope", map[string]any{"a": "b"})
	if res.Status != http.StatusNotFound {
		t.Fatalf("json: %d", res.Status)
	}
	if body := formJSON(t, res); body["code"] != "form_not_found" || body["message"] == "" {
		t.Errorf("json body = %v", body)
	}
}

func TestJSONClientsGetJSONForEveryOutcome(t *testing.T) {
	s := newPageSite(t, formOptions{})

	res := s.PostJSON(submitPath+"contact", map[string]any{"name": "Ada", "email": "ada@example.com", "message": "Hello."})
	if res.Status != http.StatusCreated {
		t.Fatalf("accepted: %d %s", res.Status, res.Body)
	}
	if body := formJSON(t, res); body["message"] != "Thanks, we will write back." {
		t.Errorf("accepted body = %v", body)
	}
	if got := s.stored(t, "contact"); len(got) != 1 {
		t.Errorf("stored %v", got)
	}

	res = s.PostJSON(submitPath+"contact", map[string]any{"name": "Ada", "email": "nope"})
	if res.Status != http.StatusUnprocessableEntity {
		t.Fatalf("invalid: %d %s", res.Status, res.Body)
	}
	body := formJSON(t, res)
	errs, _ := body["errors"].(map[string]any)
	if body["message"] == "" || len(errs) != 2 || errs["email"] == nil || errs["message"] == nil {
		t.Errorf("invalid body = %v", body)
	}
	if list, _ := errs["email"].([]any); len(list) != 1 || !strings.Contains(fmt.Sprint(list[0]), "email address") {
		t.Errorf("email errors = %v", errs["email"])
	}

	s.saveForm(t, "shut", "fields:\n  - {handle: name, type: text}\naccess:\n  close_at: 2000-01-01T00:00:00Z\n  closed_message: Closed.\n")
	res = s.PostJSON(submitPath+"shut", map[string]any{"name": "Ada"})
	if res.Status != http.StatusForbidden {
		t.Fatalf("restricted: %d", res.Status)
	}
	if body := formJSON(t, res); body["message"] != "Closed." || body["code"] != skriveri.CodeFormClosed {
		t.Errorf("restricted body = %v", body)
	}
}

func TestSpamIsAnsweredLikeSuccess(t *testing.T) {
	s := newPageSite(t, formOptions{noContact: true})
	s.saveForm(t, "drop", "success: Thanks.\nfields:\n  - {handle: name, type: text}\n")
	s.saveForm(t, "keep", "success: Thanks.\nhoneypot_behavior: spam\nfields:\n  - {handle: name, type: text}\n")
	for _, form := range []string{"drop", "keep"} {
		res := s.browser("/form/"+form).Post(submitPath+form, url.Values{"name": {"Bot"}, "fax_number": {"gotcha"}})
		if res.Status != http.StatusFound || location(res) != "/form/"+form+"#skriveri-form-"+form {
			t.Errorf("%s: %d to %q", form, res.Status, location(res))
		}
		if page := s.page("/form/" + form); !strings.Contains(page, `role="status">Thanks.</p>`) {
			t.Errorf("%s: no success message:\n%s", form, page)
		}
		res = s.PostJSON(submitPath+form, map[string]any{"name": "Bot", "fax_number": "gotcha"})
		if res.Status != http.StatusCreated || formJSON(t, res)["message"] != "Thanks." {
			t.Errorf("%s: json %d %s", form, res.Status, res.Body)
		}
		if got := s.stored(t, form); len(got) != 0 {
			t.Errorf("%s: spam listed as submitted: %v", form, got)
		}
	}
	spam := s.listed(t, "keep", skriveri.SubmissionFilter{Status: "spam"})
	if len(spam) != 2 {
		t.Fatalf("kept %d spam submissions, want 2", len(spam))
	}
	for _, sub := range spam {
		if _, ok := sub.Data["fax_number"]; ok {
			t.Errorf("the honeypot was stored: %v", sub.Data)
		}
	}
	if got := s.listed(t, "drop", skriveri.SubmissionFilter{Status: "spam"}); len(got) != 0 {
		t.Errorf("dropped spam was kept: %v", got)
	}
}

// capture is a checker that records what the visitor sent.
type capture struct {
	mu    sync.Mutex
	data  []map[string]any
	extra []map[string]string
}

func (*capture) ExtensionName() string { return "capture" }

func (c *capture) CheckSubmission(_ context.Context, check *skriveri.SubmissionCheck) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.data = append(c.data, check.Data)
	c.extra = append(c.extra, check.Extra)

	return nil
}

func TestExtraKeysAreNotStoredAndTheHoneypotAndTokenAreNotExtra(t *testing.T) {
	cap := &capture{}
	s := newPageSite(t, formOptions{exts: []skriveri.Extension{cap}})
	res := s.browser("/contact").Post(submitPath+"contact", url.Values{
		"_token": {"x"}, "_form": {"skriveri-contact"},
		"name": {"Ada"}, "email": {"ada@example.com"}, "message": {"Hello."},
		"cf-turnstile-response": {"abc"}, "utm": {"one", "two"},
	})
	if res.Status != http.StatusFound {
		t.Fatalf("%d %s", res.Status, res.Body)
	}
	if len(cap.extra) != 1 {
		t.Fatalf("checked %d times", len(cap.extra))
	}
	extra := cap.extra[0]
	if extra["cf-turnstile-response"] != "abc" || extra["utm"] != "one" || len(extra) != 2 {
		t.Errorf("Extra = %v", extra)
	}
	for _, k := range []string{"_token", "_form", "fax_number"} {
		if _, ok := cap.data[0][k]; ok {
			t.Errorf("%s reached Data", k)
		}
	}
	for _, k := range []string{"cf-turnstile-response", "utm"} {
		if _, ok := cap.data[0][k]; ok {
			t.Errorf("%s reached Data", k)
		}
	}
	got := s.stored(t, "contact")
	if len(got) != 1 {
		t.Fatal(got)
	}
	for k := range got[0] {
		if k != "name" && k != "email" && k != "message" {
			t.Errorf("stored key %q", k)
		}
	}

	// A JSON client's other keys are Extra too, as text.
	s.PostJSON(submitPath+"contact", map[string]any{"name": "Ada", "email": "ada@example.com", "message": "Hello.", "n": 5, "_token": "z"})
	if extra := cap.extra[1]; extra["n"] != "5" || len(extra) != 1 {
		t.Errorf("json Extra = %v", extra)
	}
}

func TestCrossSiteAndTokenlessPostsAreRefused(t *testing.T) {
	s := newPageSite(t, formOptions{})
	valid := url.Values{"name": {"Ada"}, "email": {"ada@example.com"}, "message": {"Hello."}}

	cross := s.Client.Client.WithHeader("Sec-Fetch-Site", "cross-site").WithoutRedirects()
	if res := cross.Post(submitPath+"contact", valid); res.Status != http.StatusForbidden || res.Header.Get("X-CSRF-Error") != "token-mismatch" {
		t.Errorf("cross-site, no token: %d", res.Status)
	}
	res := cross.PostJSON(submitPath+"contact", map[string]any{"name": "Ada"})
	if res.Status != http.StatusForbidden || res.Header.Get("X-CSRF-Error") != "token-mismatch" {
		t.Errorf("cross-site json: %d", res.Status)
	}
	if body := formJSON(t, res); body["message"] == nil {
		t.Errorf("cross-site json body = %v", body)
	}
	noHeader := s.Client.Client.WithHeader("Sec-Fetch-Site", "").WithoutRedirects()
	if res := noHeader.Post(submitPath+"contact", valid); res.Status != http.StatusForbidden || res.Header.Get("X-CSRF-Error") != "token-mismatch" {
		t.Errorf("no token, no fetch metadata: %d", res.Status)
	}
	if got := s.stored(t, "contact"); len(got) != 0 {
		t.Errorf("a refused post was stored: %v", got)
	}

	// With the page's token, it goes through.
	token := regexpFind(`name="_token" value="([^"]+)"`, s.page("/contact"))
	valid.Set("_token", token)
	if res := noHeader.Post(submitPath+"contact", valid); res.Status != http.StatusFound {
		t.Errorf("with a token: %d", res.Status)
	}
}

func TestFormPostsAreThrottled(t *testing.T) {
	s := newPageSite(t, formOptions{configure: func(cfg *skriveri.Config) { cfg.FormsRateLimit = 3 }})
	valid := url.Values{"name": {"Ada"}, "email": {"ada@example.com"}, "message": {"Hello."}}
	var statuses []int
	for range 5 {
		statuses = append(statuses, s.browser("/contact").Post(submitPath+"contact", valid).Status)
	}
	if statuses[2] != http.StatusFound || statuses[3] != http.StatusTooManyRequests || statuses[4] != http.StatusTooManyRequests {
		t.Errorf("statuses = %v, want 302 x3 then 429", statuses)
	}
	res := s.PostJSON(submitPath+"contact", map[string]any{"name": "Ada"})
	if res.Status != http.StatusTooManyRequests || formJSON(t, res)["message"] == nil {
		t.Errorf("json throttled: %d %s", res.Status, res.Body)
	}
}

func TestFormsDisabledHaveNoRoute(t *testing.T) {
	s := newPageSite(t, formOptions{configure: func(cfg *skriveri.Config) { cfg.FormsEnabled = false }})
	if res := s.browser("/contact").Post(submitPath+"contact", url.Values{"name": {"Ada"}}); res.Status != http.StatusNotFound && res.Status != http.StatusMethodNotAllowed {
		t.Errorf("a disabled route answered %d", res.Status)
	}
}

func TestTheFormsPathIsConfigurable(t *testing.T) {
	s := newPageSite(t, formOptions{configure: func(cfg *skriveri.Config) { cfg.FormsPath = "/send" }})
	if !strings.Contains(s.page("/contact"), `action="/send/contact"`) {
		t.Error("the form does not post to the configured path")
	}
	if res := s.browser("/contact").Post("/send/contact", url.Values{"name": {"Ada"}}); res.Status != http.StatusFound {
		t.Errorf("%d", res.Status)
	}
}

func TestABodyOverTheFormsLimitIsRefused(t *testing.T) {
	s := newPageSite(t, formOptions{noContact: true})
	s.saveForm(t, "tiny", "fields:\n  - {handle: name, type: text, config: {max_length: 10}}\n")
	big := url.Values{"name": {"Ada"}, "pad": {strings.Repeat("x", 200_000)}}
	res := s.browser("/form/tiny").Post(submitPath+"tiny", big)
	if res.Status != http.StatusRequestEntityTooLarge {
		t.Errorf("browser: %d", res.Status)
	}
	res = s.PostJSON(submitPath+"tiny", map[string]any{"name": "Ada", "pad": strings.Repeat("x", 200_000)})
	if res.Status != http.StatusRequestEntityTooLarge || formJSON(t, res)["message"] == nil {
		t.Errorf("json: %d %s", res.Status, res.Body)
	}
	if res := s.browser("/form/tiny").Post(submitPath+"tiny", url.Values{"name": {"Ada"}}); res.Status != http.StatusFound {
		t.Errorf("a small post: %d", res.Status)
	}
}

func TestALongTextareaAboveTheDefaultLengthIsNotRefused(t *testing.T) {
	s := newPageSite(t, formOptions{noContact: true})
	s.saveForm(t, "essay", "fields:\n  - {handle: body, type: textarea, config: {max_length: 50000}}\n")
	text := strings.Repeat("é", 30000)
	res := s.browser("/form/essay").Post(submitPath+"essay", url.Values{"body": {text}})
	if res.Status != http.StatusFound {
		t.Errorf("a 30000 character answer: %d", res.Status)
	}
}

func TestAHugeMaxLengthStillLimitsTheBody(t *testing.T) {
	s := newPageSite(t, formOptions{noContact: true})
	s.saveForm(t, "huge", "fields:\n  - {handle: a, type: textarea, config: {max_length: 1000000000000000000}}\n")
	big := url.Values{"a": {"x"}, "pad": {strings.Repeat("x", 3<<20)}}
	if res := s.browser("/form/huge").Post(submitPath+"huge", big); res.Status != http.StatusRequestEntityTooLarge {
		t.Errorf("a body over the cap: %d, want 413", res.Status)
	}
}

func TestEveryFieldTypeRendersAndRoundTrips(t *testing.T) {
	s := newPageSite(t, formOptions{forms: map[string]string{"everything.yaml": everythingYAML}})
	page := s.page("/form/everything")
	for _, want := range []string{
		`type="text" id="skriveri-everything-f_text" name="f_text"`,
		`type="email" id="skriveri-everything-f_email" name="f_email" autocomplete="email"`,
		`type="url"`, `type="tel"`, `type="number" id="skriveri-everything-f_number"`,
		`step="0.01" inputmode="decimal"`, `type="date"`, `type="time"`,
		`<textarea class="skriveri-form__input" id="skriveri-everything-f_area"`,
		`<select class="skriveri-form__input" id="skriveri-everything-f_select"`,
		`name="f_radio" value="a"`, `type="checkbox" id="skriveri-everything-f_checks-1" name="f_checks[]" value="a"`,
		`name="f_yesno" value="yes"`, `name="f_image" value="x"`,
		`role="switch"`, `name="f_scale" value="5"`, `data-skriveri-rating`,
		`data-skriveri-ranking data-skriveri-name="f_rank[]"`, `<option value="2:b">2</option>`,
		`<option value="NO">Norway</option>`,
		`<h3 class="skriveri-form__heading">A heading</h3>`, `<p class="skriveri-form__paragraph">A paragraph</p>`,
		`skriveri-form__banner--warning`, `skriveri-form__spacer`,
		`<legend class="skriveri-form__legend">Group</legend>`, `name="g_one"`,
		`name="fax_number"`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the page lacks %s", want)
		}
	}
	if n := strings.Count(page, "form.js"); n != 1 {
		t.Errorf("the script is included %d times", n)
	}

	res := s.browser("/form/everything").Post(submitPath+"everything", everythingPosted())
	if res.Status != http.StatusFound {
		t.Fatalf("%d", res.Status)
	}
	got := s.stored(t, "everything")
	if len(got) != 1 {
		t.Fatalf("stored %v", got)
	}
	want := map[string]any{
		"f_text": "hello", "f_name": "Ada Lovelace", "f_email": "ada@example.com", "f_url": "https://example.com/a",
		"f_phone": "+1 555 123 4567", "f_number": 42, "f_currency": "19.99", "f_date": "2026-05-01", "f_time": "13:30",
		"f_area": "two\nlines", "f_select": "b", "f_radio": "c", "f_checks": []string{"a", "c"}, "f_yesno": true,
		"f_image": "y", "f_toggle": true, "f_scale": 3, "f_rating": 4, "f_rank": []string{"c", "a", "b"}, "f_dict": "NO",
		"g_one": "inside",
	}
	if fmt.Sprint(got[0]) != fmt.Sprint(want) {
		t.Errorf("stored\n%v\nwant\n%v", got[0], want)
	}
}

func TestEveryFieldTypeTakesTypedJSONAndPositionalRankings(t *testing.T) {
	s := newPageSite(t, formOptions{forms: map[string]string{"everything.yaml": everythingYAML}})
	res := s.PostJSON(submitPath+"everything", map[string]any{
		"f_text": "hello", "f_email": "ada@example.com", "f_number": 42, "f_toggle": true, "f_yesno": false,
		"f_checks": []string{"b"}, "f_rank": []string{"b", "c", "a"}, "f_scale": 2, "g_one": "inside",
	})
	if res.Status != http.StatusCreated {
		t.Fatalf("%d %s", res.Status, res.Body)
	}
	got := s.stored(t, "everything")[0]
	if fmt.Sprint(got["f_number"], got["f_toggle"], got["f_yesno"], got["f_rank"], got["f_scale"]) != "42 true false [b c a] 2" {
		t.Errorf("stored %v", got)
	}

	// Without the script, a ranking is a select for each option, which posts
	// its position and the option: the options come back in that order.
	form := everythingPosted()
	form["f_rank[]"] = []string{"3:a", "1:c", "2:b"}
	if res := s.browser("/form/everything").Post(submitPath+"everything", form); res.Status != http.StatusFound {
		t.Fatalf("%d", res.Status)
	}
	if got := s.stored(t, "everything"); len(got) != 2 || fmt.Sprint(got[0]["f_rank"]) != "[c b a]" {
		t.Errorf("stored %v", got)
	}
}

func TestAnImageChoiceShowsItsPicture(t *testing.T) {
	s := newPageSite(t, formOptions{forms: map[string]string{"everything.yaml": everythingYAML}})
	if page := s.page("/form/everything"); !strings.Contains(page, `<img src="`) || !strings.Contains(page, `alt="X"`) {
		t.Errorf("no picture in the image choice:\n%s", page)
	}
}

func TestInvalidValuesOfEveryRuleAreWordedForPeople(t *testing.T) {
	s := newPageSite(t, formOptions{forms: map[string]string{"rules.yaml": `fields:
  - {handle: short, type: text, config: {max_length: 5}}
  - {handle: one, type: text, config: {single_line: true}}
  - {handle: mail, type: email}
  - {handle: site, type: url}
  - {handle: tel, type: phone}
  - {handle: qty, type: number, config: {min: 2, max: 10}}
  - {handle: price, type: currency, config: {currency: USD}}
  - {handle: day, type: date, config: {min: "2026-01-01", max: "2026-12-31"}}
  - {handle: at, type: time}
  - {handle: pick, type: select, config: {options: [a, b]}}
  - {handle: some, type: checkboxes, config: {options: [a, b, c], min_items: 2}}
  - {handle: few, type: checkboxes, config: {options: [a, b, c], max_items: 1}}
  - {handle: stars, type: rating, config: {max: 5}}
  - {handle: order, type: ranking, config: {options: [a, b, c]}}
  - {handle: country, type: dictionary, config: {dictionary: countries}}
  - {handle: must, type: radio, required: true, config: {options: [a, b]}}
`}})
	post := func(in map[string]any) map[string]any {
		t.Helper()
		res := s.PostJSON(submitPath+"rules", in)
		if res.Status != http.StatusUnprocessableEntity {
			t.Fatalf("%v: %d %s", in, res.Status, res.Body)
		}
		errs, _ := formJSON(t, res)["errors"].(map[string]any)

		return errs
	}
	cases := []struct {
		in   map[string]any
		path string
		want string
	}{
		{map[string]any{"short": "far too long"}, "short", "5 characters"},
		{map[string]any{"one": "a\nb"}, "one", "single line"},
		{map[string]any{"mail": "x"}, "mail", "email address"},
		{map[string]any{"site": "x"}, "site", "web address"},
		{map[string]any{"tel": "abc"}, "tel", "phone number"},
		{map[string]any{"qty": 1}, "qty", "2"},
		{map[string]any{"qty": 11}, "qty", "10"},
		{map[string]any{"price": "ten"}, "price", "number"},
		{map[string]any{"day": "2020-01-01"}, "day", "2026"},
		{map[string]any{"day": "nope"}, "day", "date"},
		{map[string]any{"at": "25:99"}, "at", "time"},
		{map[string]any{"pick": "z"}, "pick", "choose one of"},
		{map[string]any{"some": []string{"a"}}, "some", "at least 2"},
		{map[string]any{"few": []string{"a", "b"}}, "few", "1 or fewer"},
		{map[string]any{"stars": 9}, "stars", "listed answers"},
		{map[string]any{"order": []string{"a", "a", "b"}}, "order", "once"},
		{map[string]any{"country": "ZZ"}, "country", "from the list"},
		{map[string]any{}, "must", "choose an answer"},
	}
	for _, c := range cases {
		errs := post(c.in)
		msgs, _ := errs[c.path].([]any)
		if len(msgs) == 0 {
			t.Errorf("%v: no error for %s in %v", c.in, c.path, errs)
			continue
		}
		text := fmt.Sprint(msgs...)
		if strings.Contains(text, "skriveri:") || strings.Contains(text, "%") {
			t.Errorf("%s: %q reads like a developer's", c.path, text)
		}
		if !strings.Contains(strings.ToLower(text), strings.ToLower(c.want)) {
			t.Errorf("%s: %q does not mention %q", c.path, text, c.want)
		}
	}
}

func TestHostileValuesAreEscapedWhereverTheyAreEchoed(t *testing.T) {
	const yaml = `title: "<script>alert('title')</script>"
success: "<img src=x onerror=alert('success')>"
sections:
  - display: "<script>alert('section')</script>"
    instructions: "{{.}} {{template \"x\"}} <b>bold</b>"
    fields:
      - handle: a
        type: text
        display: "\"><script>alert('label')</script>"
        instructions: "<i onmouseover=alert(1)>i</i>"
        config: {max_length: 3, placeholder: "\" onfocus=\"alert('placeholder')"}
      - handle: b
        type: select
        display: B
        config: {options: [{value: "\"><script>alert('value')</script>", label: "<script>alert('option')</script>"}, x]}
      - handle: c
        type: radio
        display: "{{.}}"
        config: {options: [{value: "' onclick='alert(1)", label: "</label><script>alert('radio')</script>"}, y]}
      - {handle: d, type: textarea, display: D, config: {max_length: 3}}
      - {handle: e, type: text, display: E, required: true}
`
	s := newPageSite(t, formOptions{noContact: true, forms: map[string]string{"evil.yaml": yaml}})
	page := s.page("/form/evil")
	check := func(what, page string) {
		t.Helper()
		if n := strings.Count(page, "<script"); n > 1 {
			t.Errorf("%s: %d script tags in the page", what, n)
		}
		for _, bad := range []string{"alert(", "onerror=", "onmouseover=", "onclick=", "onfocus="} {
			for i := 0; ; {
				j := strings.Index(page[i:], bad)
				if j < 0 {
					break
				}
				at := i + j
				// An attribute or a tag would be preceded by a space or < in the markup; escaped
				// text has its quotes and brackets turned into entities.
				ctx := page[max(0, at-40):min(len(page), at+40)]
				if strings.Contains(ctx, "<script>alert") || strings.Contains(ctx, "<img src=x") || strings.Contains(ctx, `" onfocus=`) || strings.Contains(ctx, `' onclick=`) || strings.Contains(ctx, "<i onmouseover") {
					t.Errorf("%s: raw %q at ...%s...", what, bad, ctx)
				}
				i = at + len(bad)
			}
		}
		if strings.Contains(page, `{{template`) && !strings.Contains(page, `{{template &#34;x&#34;}}`) {
			t.Errorf("%s: a template action reached the page unescaped", what)
		}
	}
	check("fresh form", page)
	for _, want := range []string{
		`placeholder="&#34; onfocus=&#34;alert(&#39;placeholder&#39;)"`,
		`value="&#34;&gt;&lt;script&gt;alert(&#39;value&#39;)&lt;/script&gt;"`,
		"&lt;script&gt;alert(&#39;option&#39;)&lt;/script&gt;",
		`value="&#39; onclick=&#39;alert(1)"`,
		"{{.}}",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the form lacks %s", want)
		}
	}

	// Posted back with errors, the visitor's input is echoed.
	hostile := "\"><script>alert('posted')</script>"
	s.browser("/form/evil").Post(submitPath+"evil", url.Values{"a": {hostile}, "b": {"\"><script>alert('value')</script>"}, "c": {"' onclick='alert(1)"}, "d": {"</textarea><script>alert('area')</script>"}})
	page = s.page("/form/evil")
	check("form with errors", page)
	for _, want := range []string{
		`value="&#34;&gt;&lt;script&gt;alert(&#39;posted&#39;)&lt;/script&gt;"`,
		"&lt;/textarea&gt;&lt;script&gt;alert(&#39;area&#39;)",
		`value="&#39; onclick=&#39;alert(1)" checked`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the echoed form lacks %s\n%s", want, page)
		}
	}

	// And the success message.
	s.browser("/form/evil").Post(submitPath+"evil", url.Values{"a": {"ab"}, "e": {"fine"}})
	page = s.page("/form/evil")
	check("success", page)
	if !strings.Contains(page, "&lt;img src=x onerror=alert(&#39;success&#39;)&gt;") {
		t.Errorf("success message not escaped:\n%s", page)
	}
}

func TestAHostileFormHandleInThePageIsNotAFormAndIsAnError(t *testing.T) {
	s := newPageSite(t, formOptions{})
	res := s.Get("/form/" + url.PathEscape(`<script>alert(1)</script>`))
	if res.Status != http.StatusInternalServerError {
		t.Fatalf("%d", res.Status)
	}
	if strings.Contains(res.Body, "<script>alert(1)</script>") {
		t.Error("the handle was echoed raw")
	}
}

func TestFilesReachTheUploadsSeam(t *testing.T) {
	s := newPageSite(t, formOptions{noContact: true})
	s.saveForm(t, "apply", `title: Apply
fields:
  - {handle: name, type: text, required: true}
  - {handle: cv, type: upload, display: CV, config: {max_files: 2, extensions: [txt, pdf]}}
`)
	fake := &skriveri.FakeUploads{Path: "forms/apply"}
	skriveri.SetUploads(s.cms, fake)

	page := s.page("/form/apply")
	for _, want := range []string{`enctype="multipart/form-data"`, `type="file"`, `multiple`, `accept=".txt,.pdf"`} {
		if !strings.Contains(page, want) {
			t.Errorf("the form lacks %s\n%s", want, page)
		}
	}
	name := regexpFind(`type="file"[^>]*name="([^"]+)"`, page)
	if name == "" {
		name = regexpFind(`name="([^"]+)"[^>]*type="file"`, page)
	}
	if name == "" {
		t.Fatalf("no file input\n%s", page)
	}

	res := s.browser("/form/apply").Upload(submitPath+"apply", url.Values{"name": {"Ada"}},
		webtest.File{Field: name, Name: "one.txt", Content: []byte("first")},
		webtest.File{Field: name, Name: "two.pdf", Content: []byte("%PDF-1.4\nsecond")},
	)
	if res.Status != http.StatusFound {
		t.Fatalf("%d %s", res.Status, res.Body)
	}
	calls := strings.Join(fake.Recorded(), "\n")
	if !strings.Contains(calls, " cv one.txt") || !strings.Contains(calls, " cv two.pdf") {
		t.Errorf("the seam was asked:\n%s", calls)
	}
	got := s.stored(t, "apply")
	if len(got) != 1 || fmt.Sprint(got[0]["cv"]) == "" {
		t.Fatalf("stored %v", got)
	}
	if text := fmt.Sprint(got[0]["cv"]); !strings.Contains(text, "name:one.txt") || !strings.Contains(text, "size:5 ") || !strings.Contains(text, "size:15 ") {
		t.Errorf("stored files = %v", text)
	}

	// A file of a kind the field does not take is the visitor's to fix.
	res = s.browser("/form/apply").Upload(submitPath+"apply", url.Values{"name": {"Ada"}},
		webtest.File{Field: name, Name: "run.exe", Content: []byte("MZ")})
	if res.Status != http.StatusFound {
		t.Fatalf("%d", res.Status)
	}
	if page := s.page("/form/apply"); !strings.Contains(page, "data-skriveri-errors") || !strings.Contains(page, "txt") {
		t.Errorf("no error about the file type:\n%s", page)
	}
	if got := s.stored(t, "apply"); len(got) != 1 {
		t.Errorf("stored %v", got)
	}
}

func TestSubmissionsListedOnThePageAreSubmittedNotSpamAndEscaped(t *testing.T) {
	s := newPageSite(t, formOptions{noContact: true})
	s.saveForm(t, "contact", "honeypot_behavior: spam\nfields:\n  - {handle: name, type: text}\n  - {handle: message, type: textarea}\n")
	for _, in := range []url.Values{
		{"name": {"Ada"}, "message": {"<script>alert(1)</script> & more"}},
		{"name": {"Bot"}, "message": {"buy"}, "fax_number": {"x"}},
		{"name": {"Grace"}, "message": {"Hello"}},
	} {
		s.browser("/subs").Post(submitPath+"contact", in)
	}
	page := s.page("/subs")
	if !strings.Contains(page, "<li>Ada|&lt;script&gt;alert(1)&lt;/script&gt; &amp; more</li>") || !strings.Contains(page, "<li>Grace|Hello</li>") {
		t.Errorf("submissions:\n%s", page)
	}
	if strings.Contains(page, "Bot") || strings.Contains(page, "<script>alert") {
		t.Errorf("spam shown, or input unescaped:\n%s", page)
	}
	// Newest first.
	if strings.Index(page, "Grace") > strings.Index(page, "Ada") {
		t.Errorf("not newest first:\n%s", page)
	}
}

func TestAnApplicationsViewOverridesAFieldViewAndAMissingViewNamesItsFile(t *testing.T) {
	s := newPageSiteViews(t, formOptions{}, fstest.MapFS{
		"vendor/skriveri/form/fields/text.html": {Data: []byte(`<p class="mine" data-handle="{{.Handle}}">{{.Label}}</p>`)},
		"skriveri/form/fields/stamp.html":       {Data: []byte(`<p class="stamp">{{.Handle}}</p>`)},
	})
	s.saveForm(t, "mixed", "fields:\n  - {handle: company, type: text, display: Company}\n  - {handle: when, type: date}\n")
	page := s.page("/form/mixed")
	if !strings.Contains(page, `<p class="mine" data-handle="company">Company</p>`) {
		t.Errorf("the override was not used:\n%s", page)
	}
	if !strings.Contains(page, `type="date"`) {
		t.Errorf("the other views changed:\n%s", page)
	}
}

// stampType is a form field type an application adds, with no view of its own
// unless the application writes one.
type stampType struct{ content.FormFieldType }

func (stampType) Name() string { return "stamp" }

func newStampSite(t *testing.T, more fstest.MapFS) *pageSite {
	t.Helper()
	text, _ := content.NewFormFieldTypes().Get("text")

	return newPageSiteViews(t, formOptions{noContact: true, configure: func(cfg *skriveri.Config) {
		cfg.FormFieldTypes = []content.FormFieldType{stampType{text}}
	}, forms: map[string]string{"stamped.yaml": "fields:\n  - {handle: mark, type: stamp, display: Mark}\n"}}, more)
}

func TestAFieldTypeTheApplicationAddedNeedsAViewAndTheErrorNamesTheFile(t *testing.T) {
	s := newStampSite(t, nil)
	res := s.Get("/form/stamped")
	if res.Status != http.StatusInternalServerError {
		t.Fatalf("%d", res.Status)
	}
	if !strings.Contains(res.Body, "resources/views/skriveri/form/fields/stamp.html") {
		t.Errorf("the error does not name the file:\n%s", res.Body)
	}

	s = newStampSite(t, fstest.MapFS{"skriveri/form/fields/stamp.html": {Data: []byte(`<p class="stamp">{{.Handle}} {{.Name}} {{.Type}}</p>`)}})
	if page := s.page("/form/stamped"); !strings.Contains(page, `<p class="stamp">mark mark stamp</p>`) {
		t.Errorf("the application's view was not used:\n%s", page)
	}
}

func TestFormPropsDescribeTheFormForInertia(t *testing.T) {
	s := newPageSite(t, formOptions{})
	s.browser("/contact").Post(submitPath+"contact", url.Values{"name": {"Ada"}, "email": {"bad"}})
	res := s.Get("/props/contact")
	props := formJSON(t, res)
	if props["handle"] != "contact" || props["action"] != "/skriveri/forms/contact" || props["submit_label"] == "" || props["multipart"] != false {
		t.Errorf("props = %v", props)
	}
	fields, _ := props["fields"].([]any)
	if len(fields) != 5 {
		t.Fatalf("fields = %v", props["fields"])
	}
	byHandle := map[string]map[string]any{}
	for _, f := range fields {
		m := f.(map[string]any)
		byHandle[m["handle"].(string)] = m
	}
	if byHandle["name"]["value"] != "Ada" || byHandle["email"]["error"] == "" || byHandle["email"]["name"] != "email" {
		t.Errorf("fields = %v", byHandle)
	}
	if cond, _ := byHandle["company"]["condition"].(string); !strings.Contains(cond, `"field":"topic"`) {
		t.Errorf("condition = %v", byHandle["company"]["condition"])
	}
	if opts, _ := byHandle["topic"]["options"].([]any); len(opts) != 2 {
		t.Errorf("options = %v", byHandle["topic"]["options"])
	}

	// An unknown form is an error that names the forms there are.
	res = s.Get("/props/nope")
	if res.Status != http.StatusNotFound || !strings.Contains(res.Body, `"contact"`) && !strings.Contains(res.Body, "contact") {
		t.Errorf("unknown form: %d %s", res.Status, res.Body)
	}
}

func TestTheScriptIsIncludedOnceAPageAndServed(t *testing.T) {
	s := newPageSite(t, formOptions{forms: map[string]string{"survey.yaml": "fields:\n  - {handle: a, type: text}\n"}})
	page := s.page("/two")
	if n := strings.Count(page, "/vendor/skriveri/form.js"); n != 1 {
		t.Errorf("the script is included %d times", n)
	}
	js := s.Get("/vendor/skriveri/form.js")
	if js.Status != http.StatusOK || !strings.Contains(js.Body, "skriveriForms") {
		t.Errorf("the script is not served: %d", js.Status)
	}
}

func TestAFormTurnsTheHoneypotOffAndRenamesIt(t *testing.T) {
	s := newPageSite(t, formOptions{noContact: true, forms: map[string]string{
		"off.yaml":   "honeypot: \"\"\nfields:\n  - {handle: a, type: text}\n",
		"named.yaml": "honeypot: website_url\nfields:\n  - {handle: a, type: text}\n",
	}})
	if page := s.page("/form/off"); strings.Contains(page, "skriveri-form__trap") {
		t.Error("the honeypot is on")
	}
	if page := s.page("/form/named"); !strings.Contains(page, `name="website_url"`) || strings.Contains(page, "fax_number") {
		t.Errorf("the honeypot is not renamed:\n%s", page)
	}
}

func TestConditionsReachThePageForTheScript(t *testing.T) {
	s := newPageSite(t, formOptions{noContact: true, forms: map[string]string{"cond.yaml": `sections:
  - display: One
    fields:
      - {handle: kind, type: radio, config: {options: [a, b]}}
  - display: Two
    if: {match: any, rules: [{field: kind, is: equals, value: b}]}
    fields:
      - {handle: more, type: text, if: {match: all, rules: [{field: kind, is: one_of, value: [a, b]}]}}
`}})
	page := s.page("/form/cond")
	if n := strings.Count(page, "data-skriveri-if="); n != 2 {
		t.Errorf("%d conditions on the page:\n%s", n, page)
	}
	if !strings.Contains(page, `&#34;match&#34;:&#34;any&#34;`) || !strings.Contains(page, `&#34;is&#34;:&#34;one_of&#34;`) {
		t.Errorf("conditions:\n%s", page)
	}
}

func TestAMultipartPostToAFormWithoutUploadsTakesItsFieldsAndRefusesFiles(t *testing.T) {
	s := newPageSite(t, formOptions{})
	fields := url.Values{"name": {"Ada"}, "email": {"ada@example.com"}, "message": {"Hello."}}
	if res := s.browser("/contact").Upload(submitPath+"contact", fields); res.Status != http.StatusFound {
		t.Fatalf("fields only: %d", res.Status)
	}
	if got := s.stored(t, "contact"); len(got) != 1 {
		t.Fatalf("stored %v", got)
	}
	res := s.browser("/contact").Upload(submitPath+"contact", fields, webtest.FakeFile("sneaky", "big.bin", 600))
	if res.Status != http.StatusRequestEntityTooLarge {
		t.Errorf("a file to a form without uploads: %d, want 413", res.Status)
	}
}

func TestFormPropsDoNotPublishTheFormsExtensionConfig(t *testing.T) {
	s := newPageSite(t, formOptions{noContact: true, forms: map[string]string{
		"tracked.yaml": "fields:\n  - {handle: a, type: text}\nconfig:\n  tracker: {token: s3cr3t-token}\n",
	}})
	res := s.Get("/props/tracked")
	if strings.Contains(res.Body, "s3cr3t-token") {
		t.Errorf("the page JSON carries the form's config: %s", res.Body)
	}
	if _, has := formJSON(t, res)["config"]; has {
		t.Errorf("the page JSON has a config key: %s", res.Body)
	}
}
