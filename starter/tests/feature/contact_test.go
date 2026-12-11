package feature_test

import (
	"net/url"
	"testing"

	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri"

	"app/tests"
)

// contactPage is the address a browser sends as the Referer when it posts the
// form, which is where Skriveri sends the visitor back to. It has to name this
// site, so a path alone is not enough.
const contactPage = "http://example.com/contact"

// newContactClient builds the application with the submissions kept in a
// directory of the test's own.
func newContactClient(t *testing.T) *laraveltest.Client {
	t.Helper()

	return tests.New(t, laraveltest.Env(map[string]string{"SKRIVERI_SUBMISSIONS_PATH": t.TempDir()}))
}

// contactSubmissions returns how many submissions the contact form has kept
// with the status ("" counts every one).
func contactSubmissions(t *testing.T, client *laraveltest.Client, status string) int {
	t.Helper()

	_, total, err := skriveri.From(client.Context()).Submissions(client.Context(), "contact", skriveri.SubmissionFilter{Status: status})
	if err != nil {
		t.Fatal(err)
	}

	return total
}

func TestTheContactPageDrawsTheFormItsFieldChooses(t *testing.T) {
	client := tests.New(t)

	client.Get("/contact").
		AssertOK().
		AssertViewIs("pages.show").
		AssertSee(`<a href="/contact" aria-current="page">Contact</a>`).
		AssertSee(`id="skriveri-form-contact"`).
		AssertSee(`action="/skriveri/forms/contact"`).
		AssertSee(`name="_token"`).
		AssertSee(`name="name"`).
		AssertSee(`name="email"`).
		AssertSee(`<select`).
		AssertSee(`name="message"`).
		AssertSee("Send message").
		// The honeypot is there for bots, and hidden from people.
		AssertSee(`aria-hidden="true"`)

	// A page whose form field is empty shows no form.
	client.Get("/about").AssertOK().AssertDontSee("skriveri-form")
}

func TestAValidMessageIsKeptAndAnsweredWithTheSuccessMessage(t *testing.T) {
	client := newContactClient(t)

	client.From(contactPage).
		Post("/skriveri/forms/contact", url.Values{
			"name":    {"Ada Lovelace"},
			"email":   {"ada@example.com"},
			"subject": {"question"},
			"message": {"Does this site have a feed?"},
		}).
		AssertRedirect("/contact#skriveri-form-contact").
		AssertOK().
		AssertSee("Thanks for your message. We&#39;ll reply by email soon.").
		AssertDontSee(`name="message"`)

	if got := contactSubmissions(t, client, ""); got != 1 {
		t.Fatalf("the contact form kept %d submissions, want 1", got)
	}

	// The message is shown once: the next visit has the form again.
	client.Get("/contact").AssertOK().AssertSee(`name="message"`).AssertDontSee("reply by email soon")
}

func TestAnInvalidMessageComesBackWithErrorsAndWhatWasTyped(t *testing.T) {
	client := newContactClient(t)

	client.From(contactPage).
		Post("/skriveri/forms/contact", url.Values{
			"name":    {"Ada Lovelace"},
			"email":   {"not an email address"},
			"message": {""},
		}).
		AssertRedirect("/contact#skriveri-form-contact").
		AssertOK().
		AssertSee(`role="alert"`).
		AssertSee(`aria-invalid="true"`).
		AssertSee(`value="Ada Lovelace"`).
		AssertSee(`value="not an email address"`).
		AssertSee("Please fix the following")

	if got := contactSubmissions(t, client, ""); got != 0 {
		t.Errorf("the contact form kept %d submissions, want none", got)
	}
}

func TestAFilledHoneypotIsAnsweredAsASuccessAndKeptNowhere(t *testing.T) {
	client := newContactClient(t)

	client.From(contactPage).
		Post("/skriveri/forms/contact", url.Values{
			"name":       {"A bot"},
			"email":      {"bot@example.com"},
			"message":    {"Buy things."},
			"fax_number": {"555-0100"},
		}).
		AssertRedirect("/contact#skriveri-form-contact").
		AssertOK().
		AssertSee("Thanks for your message.")

	if got := contactSubmissions(t, client, ""); got != 0 {
		t.Errorf("the contact form kept %d submissions, want none", got)
	}
}
