package feature_test

import (
	"net/url"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"
	"go.laravel.com/mailtest"

	"github.com/caskstack/skriveri"

	"app/tests"
)

// contactPage is the address a browser sends as the Referer when it posts the
// form, which is where Skriveri sends the visitor back to. It has to name this
// site, so a path alone is not enough.
const contactPage = "http://example.com/contact"

// contactSubmissions returns how many submissions the contact form has kept,
// as submitted or as spam.
func contactSubmissions(t *testing.T, client *laraveltest.Client, status string) int {
	t.Helper()

	_, total, err := skriveri.From(client.Context()).Submissions(client.Context(), "contact", skriveri.SubmissionFilter{Status: status})
	if err != nil {
		t.Fatal(err)
	}

	return total
}

// newContactClient builds the application with the submissions kept in a
// directory of the test's own.
func newContactClient(t *testing.T) (*laraveltest.Client, *mailtest.Fake) {
	t.Helper()

	client := tests.New(t, laraveltest.Env(map[string]string{"SKRIVERI_SUBMISSIONS_PATH": t.TempDir()}))

	return client, mailtest.New(client)
}

func TestTheContactPageDrawsTheForm(t *testing.T) {
	client := tests.New(t)

	client.Get("/contact").
		AssertOK().
		AssertViewIs("contact").
		AssertTitle("Contact · Skriveri Starter").
		AssertSee(`<a href="/contact" aria-current="page">Contact</a>`).
		AssertSee(`action="/skriveri/forms/contact"`).
		AssertSee(`name="_token"`).
		AssertSee(`name="name"`).
		AssertSee(`name="email"`).
		AssertSee(`<select`).
		AssertSee(`name="message"`).
		AssertSee("Send message").
		// The honeypot is there for bots, and hidden from people.
		AssertSee(`name="fax_number"`).
		AssertSee(`aria-hidden="true"`)
}

func TestAValidMessageIsKeptEmailedAndAnsweredWithTheSuccessMessage(t *testing.T) {
	client, emails := newContactClient(t)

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
	sent := emails.Emails()
	if len(sent) != 1 || !sent[0].HasTo("hello@example.com") || sent[0].Subject != "New message from Ada Lovelace" {
		t.Fatalf("emails = %+v, want one to hello@example.com about Ada Lovelace", sent)
	}
	if sent[0].HTML == "" || !strings.Contains(sent[0].HTML, "Does this site have a feed?") {
		t.Errorf("the email does not hold the message:\n%s", sent[0].HTML)
	}

	// The message is shown once: the next visit has the form again.
	client.Get("/contact").AssertOK().AssertSee(`name="message"`).AssertDontSee("reply by email soon")
}

func TestAnInvalidMessageComesBackWithErrorsAndWhatWasTyped(t *testing.T) {
	client, emails := newContactClient(t)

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
	emails.AssertNothingSent()
}

func TestAFilledHoneypotIsAnsweredAsASuccessAndDeliveredNowhere(t *testing.T) {
	client, emails := newContactClient(t)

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
	if got := contactSubmissions(t, client, "spam"); got != 0 {
		t.Errorf("the contact form kept %d spam submissions, want none (the honeypot's behaviour is to ignore)", got)
	}
	emails.AssertNothingSent()
}
