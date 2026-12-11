package feature_test

import (
	"net/url"
	"os"
	"testing"

	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri"
	"github.com/caskstack/skriveri/content"

	"app/tests"
)

func TestTheContactPageShowsTheFormItsFieldNames(t *testing.T) {
	client := tests.New(t)

	client.Get("/contact").
		AssertOK().
		AssertViewIs("pages.show").
		AssertSee(`id="skriveri-form-contact"`).
		AssertSee(`action="/skriveri/forms/contact"`).
		AssertSee(`<button type="submit" class="skriveri-form__submit">Send message</button>`)
	// A page whose form field is empty shows no form.
	client.Get("/about").AssertOK().AssertDontSee("skriveri-form")
}

func TestChangingTheFormFieldChangesThePage(t *testing.T) {
	// A copy of the content, so the test never writes to content/.
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS("../../content")); err != nil {
		t.Fatal(err)
	}
	client := tests.New(t, laraveltest.Env(map[string]string{"SKRIVERI_CONTENT_PATH": dir}))
	cms := skriveri.From(client.Context())
	page, err := cms.EntryBySlug(client.Context(), "pages", "contact")
	if err != nil {
		t.Fatal(err)
	}

	// Empty: no form, and no error page.
	delete(page.Data, "form")
	page, err = cms.SaveEntry(client.Context(), page)
	if err != nil {
		t.Fatal(err)
	}
	client.Get("/contact").AssertOK().AssertSee("Questions, ideas").AssertDontSee("skriveri-form")

	// Another form, made as an editor makes one.
	survey, err := content.ParseForm("survey", []byte("title: Survey\nfields:\n  - handle: answer\n    type: text\n    display: Your answer\n"))
	if err != nil {
		t.Fatal(err)
	}
	if err := cms.SaveForm(client.Context(), survey, true); err != nil {
		t.Fatal(err)
	}
	page.Data["form"] = "survey"
	if page, err = cms.SaveEntry(client.Context(), page); err != nil {
		t.Fatal(err)
	}
	client.Get("/contact").AssertOK().AssertSee(`id="skriveri-form-survey"`).AssertDontSee("skriveri-form-contact")

	// A form deleted since leaves the page working, and the doctor says so.
	if err := cms.DeleteForm(client.Context(), "survey", false); err != nil {
		t.Fatal(err)
	}
	client.Get("/contact").AssertOK().AssertSee("Questions, ideas").AssertDontSee("skriveri-form")
	client.Command("skriveri:doctor").AssertFailed().AssertOutputContains(`names the form "survey", which does not exist`)
}

func TestTheContactFormTakesASubmission(t *testing.T) {
	client := tests.New(t)
	cms := skriveri.From(client.Context())

	client.Post("/skriveri/forms/contact", url.Values{"name": {"Ada"}, "email": {"ada@example.com"}, "message": {"Hello"}}).
		AssertRedirect("/")
	subs, _, err := cms.Submissions(client.Context(), "contact", skriveri.SubmissionFilter{})
	if err != nil || len(subs) != 1 || subs[0].Data["message"] != "Hello" {
		t.Fatalf("Submissions = %+v, %v", subs, err)
	}
}

func TestTheContactFormIsValidContent(t *testing.T) {
	client := tests.New(t)

	client.Command("skriveri:doctor").AssertSuccessful()
	// The file is written as Skriveri writes it, so a save changes nothing.
	raw, err := os.ReadFile("../../content/forms/contact.yaml")
	if err != nil {
		t.Fatal(err)
	}
	form, err := content.ParseForm("contact", raw)
	if err != nil {
		t.Fatal(err)
	}
	out, err := form.EncodeYAML()
	if err != nil || string(out) != string(raw) {
		t.Errorf("contact.yaml is not as Skriveri writes it (%v):\n%s", err, out)
	}
}
