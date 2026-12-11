package skriveri_test

import (
	"errors"
	"strings"
	"testing"
	"testing/fstest"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"github.com/caskstack/skriveri"
	"github.com/caskstack/skriveri/content"
)

// formFieldRoles are the roles of the form field's tests: editor may edit
// landing pages and the banner, and view the contact form's submissions
// and configure it, but sees no other form; author may edit the same and
// see the survey form.
var formFieldRoles = fakeRoles{
	"editor": {"edit landing entries", "edit banner globals", "view contact submissions", "configure contact forms"},
	"author": {"edit landing entries", "view contact submissions", "view survey submissions"},
	"nobody": {"edit landing entries"},
	"all":    {"super"},
}

const surveyYAML = `title: Survey
fields:
  - {handle: answer, type: text, display: Answer}
`

// formFieldViews are the views of the form field's tests: a landing page
// that draws its form field with each of the patterns, and a home page
// that draws the banner global's.
func formFieldViews() fstest.MapFS {
	views := siteViews()
	views["landing/show.html"] = &fstest.MapFile{Data: []byte(`{{template "layout" .}}{{define "content"}}<h1>{{.Entry.Title}}</h1>
<div class="get-form">{{with .Entry.Form "form"}}{{template "skriveri::form" .}}{{end}}</div>{{end}}`)}
	views["home.html"] = &fstest.MapFile{Data: []byte(`{{template "layout" .}}{{define "content"}}<div class="banner">{{with (skriveriGlobal "banner").Form "form"}}{{template "skriveri::form" .}}{{end}}</div>{{end}}`)}

	views["typo.html"] = &fstest.MapFile{Data: []byte(`{{with skriveriForm "nope"}}{{template "skriveri::form" .}}{{end}}`)}
	views["blank.html"] = &fstest.MapFile{Data: []byte(`<p>{{with skriveriForm .Blank}}X{{end}}{{with skriveriForm .Nil}}X{{end}}{{with skriveriForm .Missing}}X{{end}}{{with skriveriForm .Entry.Data.form}}X{{end}}</p>`)}

	return views
}

// formFieldSite is a site with the landing collection and the banner
// global set, each with a form field, the contact and survey forms, and
// formFieldRoles for the panel.
func formFieldSite(t *testing.T, driver ...laraveltest.Option) *site {
	t.Helper()
	dir := t.TempDir()
	writeConfig(t, dir)
	for _, bp := range []*content.Blueprint{
		{Handle: "landing", Fields: []content.Field{
			{Handle: "title", Type: "text", Required: true},
			{Handle: "form", Type: "form", Display: "Form"},
			{Handle: "pick", Type: "form", Config: map[string]any{"forms": []any{"survey"}}},
		}},
		{Handle: "banner", Fields: []content.Field{{Handle: "form", Type: "form"}}},
	} {
		if err := content.SaveBlueprint(dir+"/blueprints/"+bp.Handle+".yaml", bp); err != nil {
			t.Fatal(err)
		}
	}
	writeFile(t, dir, "collections/landing.yaml", "title: Landing\nroute: /landing/{slug}\n")
	writeFile(t, dir, "globals/banner.yaml", "title: Banner\n")
	writeFile(t, dir, "forms/contact.yaml", strings.Replace(contactYAML, "connections:\n  fake:\n    - {id: conn1, label: main}\n", "", 1))
	writeFile(t, dir, "forms/survey.yaml", surveyYAML)

	cms := skriveri.New(func(cfg *skriveri.Config) {
		cfg.User = func(r *web.Request) (skriveri.User, error) {
			return skriveri.User{ID: "u1", Name: "Ada"}, nil
		}
	})
	fx := &fakeExtension{roles: formFieldRoles}
	cms.Extend(fx)
	t.Cleanup(func() { _ = cms.Close() })
	client := laraveltest.New(t, laravel.Options{
		Packages: []laravel.Package{cms, fx},
		Views:    formFieldViews(),
		Routes: laravel.Routes{Web: func(route *routing.Router, _ *config.Config) {
			route.View("/", "home", nil)
			route.View("/typo", "typo", nil)
			route.View("/blank", "blank", map[string]any{"Blank": "", "Nil": nil, "Entry": &skriveri.SiteEntry{Data: map[string]any{}}})
			cms.Routes(route)
		}},
	}, append([]laraveltest.Option{local, laraveltest.FakeDisk("public"), laraveltest.Env(map[string]string{
		"SKRIVERI_CONTENT_PATH": dir,
		"SKRIVERI_WATCH":        "false",
	})}, driver...)...)

	return &site{Client: client, cms: cms, dir: dir}
}

// landing saves a landing page whose form field holds form.
func (s *site) landing(t *testing.T, slug, form string) *content.Entry {
	t.Helper()
	data := map[string]any{"title": "Landing " + slug}
	if form != "" {
		data["form"] = form
	}

	return s.save(t, &content.Entry{Collection: "landing", Slug: slug, Data: data})
}

func TestAFormFieldRoundTripsAndIsDescribed(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := formFieldSite(t, driver...)
		e := s.landing(t, "contact", "contact")
		got, err := s.cms.Entry(s.ctx(), e.ID)
		if err != nil || got.Data["form"] != "contact" {
			t.Fatalf("Entry = %v, %v", got, err)
		}
		// The empty value is no value.
		e.Data["form"] = ""
		saved, err := s.cms.SaveEntry(s.ctx(), e)
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := saved.Data["form"]; ok {
			t.Errorf("an empty form was stored: %v", saved.Data)
		}

		// A value that is not a handle, or is outside the field's forms,
		// names the collection, entry, field, and rule.
		_, err = s.cms.SaveEntry(s.ctx(), &content.Entry{Collection: "landing", Slug: "bad", Data: map[string]any{"title": "Bad", "form": "Contact Us", "pick": "contact"}})
		var verr *content.ValidationError
		if !errors.As(err, &verr) || verr.Collection != "landing" || len(verr.Errors) != 2 {
			t.Fatalf("SaveEntry = %v", err)
		}
		if verr.Errors[0].Field != "form" || verr.Errors[0].Rule != "handle" || verr.Errors[1].Field != "pick" || verr.Errors[1].Rule != "forms" {
			t.Errorf("errors = %+v", verr.Errors)
		}

		// The JSON Schema says what a valid value is.
		schema, err := s.cms.Schema(s.ctx(), "landing")
		if err != nil {
			t.Fatal(err)
		}
		props, _ := schema["properties"].(map[string]any)
		form, _ := props["form"].(map[string]any)
		pick, _ := props["pick"].(map[string]any)
		if form["type"] != "string" || form["pattern"] == nil || form["enum"] != nil {
			t.Errorf("form schema = %v", form)
		}
		if enum, _ := pick["enum"].([]any); len(enum) != 1 || enum[0] != "survey" {
			t.Errorf("pick schema = %v", pick)
		}
	})
}

func TestAFormThatDoesNotExistIsAProblemNotAnError(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := formFieldSite(t, driver...)
		for _, p := range s.cms.Problems(s.ctx()) {
			t.Errorf("a fresh site has a problem: %+v", p)
		}
		s.landing(t, "ok", "contact")
		s.landing(t, "empty", "")
		// Saving a name that is no form works, so a form deleted since
		// never blocks a page's other edits; the problem says what to do.
		s.landing(t, "gone", "newsletter")
		if _, err := s.cms.UpdateGlobal(s.ctx(), "banner", map[string]any{"form": "old-banner"}); err != nil {
			t.Fatal(err)
		}

		problems := s.cms.Problems(s.ctx())
		if len(problems) != 2 {
			t.Fatalf("Problems = %+v", problems)
		}
		for _, want := range [][]string{
			{`entry "gone" of collection "landing"`, `field "form"`, `"newsletter"`, "contact, survey", "skriveri:make:form newsletter"},
			{`global set "banner"`, `"old-banner"`, "contact, survey"},
		} {
			found := false
			for _, p := range problems {
				found = found || containsAll(p.Message, want) && p.Kind == skriveri.ProblemInvalid
			}
			if !found {
				t.Errorf("no problem with %q in %+v", want, problems)
			}
		}

		// Deleting a form that a page names makes the problem.
		if err := s.cms.DeleteForm(s.ctx(), "contact", false); err != nil {
			t.Fatal(err)
		}
		if n := len(s.cms.Problems(s.ctx())); n != 3 {
			t.Errorf("after deleting contact: %d problems", n)
		}
	})
}

func containsAll(s string, parts []string) bool {
	for _, p := range parts {
		if !strings.Contains(s, p) {
			return false
		}
	}

	return true
}

func TestThePublicSiteDrawsAFormFieldOrNothing(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := formFieldSite(t, driver...)
		s.landing(t, "set", "contact")
		s.landing(t, "empty", "")
		s.landing(t, "gone", "newsletter")

		// A set field draws the form.
		page := s.Get("/landing/set").AssertOK().
			AssertSeeHTML(`<h1>Landing set</h1>`).
			AssertSee(`id="skriveri-form-contact"`).
			AssertSee(`action="/skriveri/forms/contact"`)
		if n := strings.Count(page.Body, `id="skriveri-form-contact"`); n != 1 {
			t.Errorf("the form is drawn %d times, want once", n)
		}

		// An empty field draws nothing, and is no error.
		s.Get("/landing/empty").AssertOK().
			AssertSee(`<div class="get-form"></div>`).
			AssertDontSee("skriveri-form")

		// A form that is gone draws nothing; the page is not an error page.
		s.Get("/landing/gone").AssertOK().AssertSee(`<div class="get-form"></div>`)

		// The same for a global set.
		s.Get("/").AssertOK().AssertSee(`<div class="banner"></div>`)
		if _, err := s.cms.UpdateGlobal(s.ctx(), "banner", map[string]any{"form": "survey"}); err != nil {
			t.Fatal(err)
		}
		s.Get("/").AssertOK().AssertSee(`id="skriveri-form-survey"`)
		if _, err := s.cms.UpdateGlobal(s.ctx(), "banner", map[string]any{"form": "deleted"}); err != nil {
			t.Fatal(err)
		}
		s.Get("/").AssertOK().AssertSee(`<div class="banner"></div>`).AssertDontSee("skriveri-form")

		// Changing the entry's field changes the page.
		e, err := s.cms.EntryBySlug(s.ctx(), "landing", "set")
		if err != nil {
			t.Fatal(err)
		}
		e.Data["form"] = "survey"
		s.save(t, e)
		s.Get("/landing/set").AssertOK().AssertSee(`id="skriveri-form-survey"`).AssertDontSee("skriveri-form-contact")
	})
}

func TestSkriveriFormTakesAnEmptyValueButStillFailsForATypo(t *testing.T) {
	t.Parallel()
	s := formFieldSite(t)
	// An empty string, a nil, a missing key, and an entry's absent field
	// each name no form, so {{with}} draws nothing.
	s.Get("/blank").AssertOK().AssertSee("<p></p>")
	// A handle that names no form is an error, so a typo shows up in tests.
	s.Get("/typo").AssertInternalServerError()
}

func TestTheFormFieldOffersTheFormsTheUserMaySee(t *testing.T) {
	t.Parallel()
	s := formFieldSite(t)
	e := s.landing(t, "set", "contact")
	gone := s.landing(t, "gone", "newsletter")
	hidden := s.landing(t, "hidden", "survey")
	contact := map[string]any{"handle": "contact", "title": "Contact"}
	survey := map[string]any{"handle": "survey", "title": "Survey"}

	// Everything: both forms, and the chosen one with its builder link.
	s.with("all").Get("/cp/collections/landing/"+e.ID).AssertOK().
		AssertProp("options.forms.form", map[string]any{
			"choices":  []map[string]any{contact, survey},
			"selected": map[string]any{"handle": "contact", "title": "Contact", "access": "ok", "configure": true},
		}).
		// A field limited to survey offers only that.
		AssertProp("options.forms.pick", map[string]any{"choices": []map[string]any{survey}, "selected": nil})

	// An editor sees contact only, and may configure it.
	s.with("editor").Get("/cp/collections/landing/"+e.ID).AssertOK().
		AssertProp("options.forms.form.choices", []map[string]any{contact}).
		AssertProp("options.forms.form.selected.configure", true).
		AssertProp("options.forms.pick.choices", []map[string]any{})
	// The form a user may not see is not a choice, and is marked.
	s.with("editor").Get("/cp/collections/landing/"+hidden.ID).AssertOK().
		AssertProp("options.forms.form.choices", []map[string]any{contact}).
		AssertProp("options.forms.form.selected", map[string]any{"handle": "survey", "title": "Survey", "access": "forbidden", "configure": false})
	// An author sees both but may configure neither.
	s.with("author").Get("/cp/collections/landing/"+e.ID).AssertOK().
		AssertProp("options.forms.form.choices", []map[string]any{contact, survey}).
		AssertProp("options.forms.form.selected.configure", false)
	// A form that is gone is missing.
	s.with("all").Get("/cp/collections/landing/"+gone.ID).AssertOK().
		AssertProp("options.forms.form.selected", map[string]any{"handle": "newsletter", "title": "Newsletter", "access": "missing", "configure": false})
	// A user who sees no form gets none, and may still save the page.
	s.with("nobody").Get("/cp/collections/landing/"+e.ID).AssertOK().
		AssertProp("options.forms.form.choices", []map[string]any{}).
		AssertProp("options.forms.form.selected.access", "forbidden")
	// A new entry holds nothing.
	s.with("all").Get("/cp/collections/landing/create").AssertOK().
		AssertProp("options.forms.form.selected", nil)

	// A global set's page sends the same.
	s.with("editor").Get("/cp/globals/banner").AssertOK().
		AssertProp("options.forms.form", map[string]any{"choices": []map[string]any{contact}, "selected": nil})
}
