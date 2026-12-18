package skriveri_test

import (
	"errors"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"
	"go.laravel.com/mailtest"

	"github.com/caskstack/skriveri"
	"github.com/caskstack/skriveri/content"
)

const emailFormYAML = `title: Enquiry
sections:
  - display: About you
    fields:
      - {handle: name, type: name, display: Your name, required: true}
      - {handle: email, type: email, display: Email}
      - {handle: backup, type: email, display: Backup email}
      - {handle: message, type: textarea, display: Message, required: true}
connections:
  email:
    - id: ops
      to: [ops@example.com, "Sales <sales@example.com>"]
      reply_to: field:email
      subject: "Enquiry from {{name}}: {{message}}"
      body: |
        **{{name}}** wrote:

        {{message}}
`

func newEmailSite(t *testing.T, driver []laraveltest.Option, yaml string) (*formSite, *mailtest.Fake, *[]string) {
	t.Helper()
	s := newFormSite(t, driver, formOptions{noContact: true})
	var warnings []string
	skriveri.SetWarn(s.cms, func(msg string) { warnings = append(warnings, msg) })
	s.saveForm(t, "enquiry", yaml)

	return s, mailtest.New(s.Client), &warnings
}

func enquire(s *formSite, data map[string]any) error {
	_, err := s.cms.SubmitForm(s.ctx(), "enquiry", skriveri.FormInput{Data: data})

	return err
}

func TestTheEmailConnectorMailsASubmission(t *testing.T) {
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s, emails, warnings := newEmailSite(t, driver, emailFormYAML)
		if err := enquire(s, map[string]any{"name": "Ada", "email": "ada@example.com", "message": "Hello there"}); err != nil {
			t.Fatal(err)
		}
		if len(*warnings) != 0 {
			t.Fatalf("warnings = %v", *warnings)
		}
		sent := emails.Emails()
		if len(sent) != 1 {
			t.Fatalf("%d emails sent", len(sent))
		}
		e := sent[0]
		if !e.HasTo("ops@example.com") || !e.HasTo("sales@example.com") || len(e.To) != 2 {
			t.Errorf("To = %v", e.To)
		}
		if len(e.ReplyTo) != 1 || e.ReplyTo[0].Email != "ada@example.com" {
			t.Errorf("ReplyTo = %v", e.ReplyTo)
		}
		if e.Subject != "Enquiry from Ada: Hello there" {
			t.Errorf("Subject = %q", e.Subject)
		}
		if !strings.Contains(e.HTML, "<strong>Ada</strong> wrote:") || !strings.Contains(e.HTML, "Hello there") {
			t.Errorf("HTML = %s", e.HTML)
		}
		if !strings.Contains(e.Text, "Hello there") {
			t.Errorf("Text = %s", e.Text)
		}
	})
}

func TestTheDefaultEmailListsTheSectionsAndFieldsEscaped(t *testing.T) {
	yaml := strings.Replace(emailFormYAML, "      subject: \"Enquiry from {{name}}: {{message}}\"\n      body: |\n        **{{name}}** wrote:\n\n        {{message}}\n", "", 1)
	s, emails, _ := newEmailSite(t, nil, yaml)
	if err := enquire(s, map[string]any{"name": "Ada", "message": "<b>bold</b> & more"}); err != nil {
		t.Fatal(err)
	}
	sent := emails.Emails()
	if len(sent) != 1 {
		t.Fatalf("%d emails sent", len(sent))
	}
	e := sent[0]
	if e.Subject != "New submission: Enquiry" {
		t.Errorf("Subject = %q", e.Subject)
	}
	for _, want := range []string{"About you", "Your name", "Ada", "Message", "&lt;b&gt;bold&lt;/b&gt; &amp; more"} {
		if !strings.Contains(e.HTML, want) {
			t.Errorf("HTML lacks %q:\n%s", want, e.HTML)
		}
	}
	if strings.Contains(e.HTML, "<b>bold") {
		t.Errorf("a visitor's markup reached the HTML:\n%s", e.HTML)
	}
	if strings.Contains(e.HTML, "Backup email") {
		t.Errorf("a field without a value is listed:\n%s", e.HTML)
	}
	if !strings.Contains(e.Text, "Your name") || !strings.Contains(e.Text, "Ada") {
		t.Errorf("Text = %s", e.Text)
	}
}

func TestAVisitorsValuesCannotBreakOutOfTheBodyOrTheHeaders(t *testing.T) {
	yaml := strings.Replace(emailFormYAML, "        **{{name}}** wrote:\n\n        {{message}}\n", "        START\n\n        {{message}}\n\n        END\n", 1)
	s, emails, _ := newEmailSite(t, nil, yaml)
	attacks := []string{
		"<script>alert(1)</script>",
		"[click](http://evil.example/steal)",
		"](http://evil.example)",
		"hello\n\n# A heading\n\n- a list\n\n    code block\n\n> quote",
		"`code` and ``more`` and ```fence\nx\n```",
		"line one\r\nBcc: evil@example.com",
		"<img src=x onerror=alert(1)> http://evil.example/auto www.evil.example &amp; &#60;",
		"| a | b |\n|---|---|\n| 1 | 2 |\n\n***\n\n![img](http://evil.example/x.png)",
	}
	for _, attack := range attacks {
		if err := enquire(s, map[string]any{"name": "Ada", "message": attack}); err != nil {
			t.Fatalf("%q: %v", attack, err)
		}
	}
	sent := emails.Emails()
	if len(sent) != len(attacks) {
		t.Fatalf("%d emails sent, want %d", len(sent), len(attacks))
	}
	for i, e := range sent {
		// The layout has markup of its own: look at the body between its
		// markers, which the visitor's text must not be able to leave.
		start, end := strings.Index(e.HTML, "START"), strings.Index(e.HTML, "END")
		if start < 0 || end < start {
			t.Fatalf("attack %q: the body's markers are not in order:\n%s", attacks[i], e.HTML)
		}
		body := e.HTML[start:end]
		for _, bad := range []string{"<script", "<a ", "<h1", "<h2", "<ul", "<li", "<pre", "<code", "<blockquote", "<img", "<table", "<hr", "<em>", "href="} {
			if strings.Contains(body, bad) {
				t.Errorf("attack %q: the body has %q:\n%s", attacks[i], bad, body)
			}
		}
		if strings.ContainsAny(e.Subject, "\r\n") {
			t.Errorf("attack %q: the subject is not one line: %q", attacks[i], e.Subject)
		}
		if len(e.BCC) != 0 || len(e.To) != 2 {
			t.Errorf("attack %q: recipients changed: to %v bcc %v", attacks[i], e.To, e.BCC)
		}
	}
	// The text itself still arrives, as text.
	if !strings.Contains(sent[0].HTML, "&lt;script&gt;alert(1)&lt;/script&gt;") {
		t.Errorf("the script is not shown as text:\n%s", sent[0].HTML)
	}
	if !strings.Contains(sent[1].HTML, "[click](http://evil.example/steal)") {
		t.Errorf("the link is not shown as text:\n%s", sent[1].HTML)
	}
}

func TestTheMarkdownEscapeLeavesNoStructure(t *testing.T) {
	got := skriveri.EscapeMarkdown("a *b* [c](d)\r\n\r\n    # e\n1. f")
	for _, want := range []string{`a \*b\* \[c\]\(d\)`, "\u00a0", `\#`, `1\.`} {
		if !strings.Contains(got, want) {
			t.Errorf("escaped = %q, want it to hold %q", got, want)
		}
	}
	if strings.Contains(got, "    ") {
		t.Errorf("an indent survived: %q", got)
	}
}

func TestEmailSettingsAreCheckedWithTheFormsEmailFields(t *testing.T) {
	s, _, _ := newEmailSite(t, nil, emailFormYAML)
	form, err := s.cms.Form(s.ctx(), "enquiry")
	if err != nil {
		t.Fatal(err)
	}
	email, _ := s.cms.FormConnector("email")
	check := func(conn map[string]any) (map[string]any, error) {
		return s.cms.FormConnectionSettings(form, email, conn)
	}

	got, err := check(map[string]any{"id": "x", "to": "ops@example.com", "cc": []any{"Ann <ann@example.com>", "field:backup"}})
	if err != nil {
		t.Fatal(err)
	}
	if to, _ := got["to"].([]string); len(to) != 1 || to[0] != "ops@example.com" {
		t.Errorf("a single address is not a list: %#v", got["to"])
	}

	for name, tc := range map[string]struct {
		conn map[string]any
		want string
	}{
		"a field that is not an email field": {map[string]any{"to": "field:name"}, "not an email field of the form: use one of email, backup"},
		"an unknown field":                   {map[string]any{"to": "field:nope"}, "not an email field of the form"},
		"an address that does not parse":     {map[string]any{"to": "not an address"}, "is not an email address"},
		"a header with a line break":         {map[string]any{"to": "ops@example.com", "subject": "a\nb"}, "single line"},
		"no recipient":                       {map[string]any{"subject": "x"}, "required"},
		"two senders":                        {map[string]any{"to": "a@example.com", "from": []any{"a@example.com", "b@example.com"}}, "at most 1"},
		"an address twice":                   {map[string]any{"to": []any{"a@example.com", "a@example.com"}}, "more than once"},
		"an unknown setting":                 {map[string]any{"to": "a@example.com", "colour": "red"}, "colour"},
	} {
		_, err := check(tc.conn)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want it to hold %q", name, err, tc.want)
		}
	}
}

func TestAFormWithoutEmailFieldsSaysSo(t *testing.T) {
	s := newFormSite(t, nil, formOptions{noContact: true})
	form := parseForm(t, "plain", "fields:\n  - {handle: name, type: text}\n")
	email, _ := s.cms.FormConnector("email")
	_, err := s.cms.FormConnectionSettings(form, email, map[string]any{"to": "field:name"})
	if err == nil || !strings.Contains(err.Error(), "has no email field") {
		t.Errorf("err = %v", err)
	}
}

func TestAnEmailWithNoRecipientLeftFailsForGoodNamingTheConnection(t *testing.T) {
	yaml := strings.Replace(emailFormYAML, "to: [ops@example.com, \"Sales <sales@example.com>\"]", "to: field:email", 1)
	s, emails, warnings := newEmailSite(t, nil, yaml)
	// The visitor leaves the optional email field empty: nobody is left.
	if err := enquire(s, map[string]any{"name": "Ada", "message": "Hi"}); err != nil {
		t.Fatal(err)
	}
	if len(emails.Emails()) != 0 {
		t.Fatalf("an email was sent to no one")
	}
	if len(*warnings) == 0 || !strings.Contains((*warnings)[0], `the email connection "ops" of form "enquiry" has no one to send to`) {
		t.Errorf("warnings = %q", *warnings)
	}
}

func TestPermanentDeliveryErrorsAreDetected(t *testing.T) {
	err := skriveri.PermanentDelivery(errString("nope"))
	var perm *skriveri.PermanentDeliveryError
	if !asErr(err, &perm) || perm.Error() != "nope" {
		t.Errorf("err = %#v", err)
	}
	if skriveri.PermanentDelivery(nil) != nil {
		t.Error("nil became an error")
	}
}

func TestAnEmailThroughAnUnknownMailerFailsWithAMessage(t *testing.T) {
	yaml := strings.Replace(emailFormYAML, "      reply_to: field:email\n", "      mailer: nowhere\n", 1)
	s, emails, warnings := newEmailSite(t, nil, yaml)
	if err := enquire(s, map[string]any{"name": "Ada", "message": "Hi"}); err != nil {
		t.Fatal(err)
	}
	if len(emails.Emails()) != 0 || len(*warnings) == 0 || !strings.Contains((*warnings)[0], "nowhere") {
		t.Errorf("sent %d, warnings = %q", len(emails.Emails()), *warnings)
	}
}

type errString string

func (e errString) Error() string { return string(e) }

func asErr[T any](err error, target *T) bool { return errors.As(err, target) }

func TestTheSettingsTypesDescribeThemselvesAndHaveSchemas(t *testing.T) {
	s := newFormSite(t, nil, formOptions{noContact: true})
	types := s.cms.FormSettingsFieldTypes()
	addresses, ok := types.Get("form_addresses")
	if !ok {
		t.Fatal("form_addresses is not registered")
	}
	f := content.Field{Handle: "to", Type: "form_addresses", Config: map[string]any{"fields": []string{"email"}}}
	if d := addresses.Describe(f); !strings.Contains(d, "field:<handle>") || !strings.Contains(d, "email") {
		t.Errorf("Describe = %q", d)
	}
	if sch := addresses.Schema(f); sch["type"] != "array" {
		t.Errorf("Schema = %v", sch)
	}
	tpl, ok := types.Get("form_template")
	if !ok {
		t.Fatal("form_template is not registered")
	}
	md := content.Field{Handle: "body", Type: "form_template", Config: map[string]any{"markdown": true}}
	if sch := tpl.Schema(md); sch["contentMediaType"] != "text/markdown" {
		t.Errorf("Schema = %v", sch)
	}
	if _, err := tpl.Normalize(md, "a\nb"); err != nil {
		t.Errorf("a Markdown template with two lines: %v", err)
	}
	if _, err := tpl.Normalize(content.Field{Handle: "s", Type: "form_template"}, "a\nb"); err == nil {
		t.Error("a one-line template took two lines")
	}
	if _, err := tpl.Normalize(md, strings.Repeat("x", 10001)); err == nil {
		t.Error("a template over 10,000 characters was accepted")
	}
}

func TestEmailViewsMailersAndSendersCanBeLimited(t *testing.T) {
	s := newFormSite(t, nil, formOptions{noContact: true, configure: func(cfg *skriveri.Config) {
		cfg.FormEmailViews = []string{"mail.enquiry"}
		cfg.FormEmailMailers = []string{"smtp"}
		cfg.FormEmailSenders = []string{"forms@example.com"}
	}})
	emails := mailtest.New(s.Client)
	var warnings []string
	skriveri.SetWarn(s.cms, func(msg string) { warnings = append(warnings, msg) })
	form := parseForm(t, "enquiry", emailFormYAML)
	email, _ := s.cms.FormConnector("email")
	check := func(conn map[string]any) error {
		_, err := s.cms.FormConnectionSettings(form, email, conn)

		return err
	}
	if err := check(map[string]any{"to": "a@example.com", "html_view": "mail.enquiry", "text_view": "mail.enquiry", "mailer": "smtp"}); err != nil {
		t.Fatalf("allowed settings refused: %v", err)
	}
	for name, conn := range map[string]map[string]any{
		"html_view": {"to": "a@example.com", "html_view": "mail.payroll"},
		"text_view": {"to": "a@example.com", "text_view": "mail.payroll"},
		"mailer":    {"to": "a@example.com", "mailer": "internal"},
	} {
		if err := check(conn); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%s: err = %v, want a refusal naming it", name, err)
		}
	}

	// A fixed sender outside the list is refused when the connection is saved.
	if err := check(map[string]any{"to": "a@example.com", "from": "ceo@example.com"}); err == nil || !strings.Contains(err.Error(), "FormEmailSenders") {
		t.Errorf("from: err = %v, want a refusal naming Config.FormEmailSenders", err)
	}
	if err := check(map[string]any{"to": "a@example.com", "from": "Forms <FORMS@example.com>"}); err != nil {
		t.Errorf("an allowed from was refused: %v", err)
	}
	if err := check(map[string]any{"to": "a@example.com", "from": "field:email"}); err != nil {
		t.Errorf("a field from was refused at save: %v", err)
	}

	// A sender taken from a field is known only at delivery, which fails for good.
	yaml := strings.Replace(emailFormYAML, "      reply_to: field:email\n", "      from: field:email\n", 1)
	s.saveForm(t, "enquiry", yaml)
	if err := enquire(s, map[string]any{"name": "Ada", "email": "ceo@example.com", "message": "Hi"}); err != nil {
		t.Fatal(err)
	}
	if len(emails.Emails()) != 0 || len(warnings) == 0 || !strings.Contains(warnings[0], "ceo@example.com") {
		t.Errorf("sent %d, warnings = %q", len(emails.Emails()), warnings)
	}
}

func TestEmailSettingsAreNotLimitedUnlessConfigured(t *testing.T) {
	s, _, _ := newEmailSite(t, nil, emailFormYAML)
	form := parseForm(t, "enquiry", emailFormYAML)
	email, _ := s.cms.FormConnector("email")
	if _, err := s.cms.FormConnectionSettings(form, email, map[string]any{"to": "a@example.com", "html_view": "anything", "mailer": "any"}); err != nil {
		t.Fatal(err)
	}
}

func TestEmailLimitListsAreCleanedAtRegister(t *testing.T) {
	s := newFormSite(t, nil, formOptions{noContact: true, configure: func(cfg *skriveri.Config) {
		cfg.FormEmailViews = []string{"mail.a", "", " mail.a ", "mail.b"}
		cfg.FormEmailMailers = []string{"", "smtp", "smtp"}
	}})
	form := parseForm(t, "enquiry", emailFormYAML)
	email, _ := s.cms.FormConnector("email")
	if _, err := s.cms.FormConnectionSettings(form, email, map[string]any{"to": "a@example.com", "html_view": "mail.b", "mailer": "smtp"}); err != nil {
		t.Fatalf("a connection could not be saved: %v", err)
	}
}

func TestEmailRecipientsCanBeLimitedToFixedAddresses(t *testing.T) {
	// A form file written before the limit was set mails a field.
	saved := strings.Replace(emailFormYAML, "      reply_to: field:email\n", "      cc: field:email\n", 1)
	s := newFormSite(t, nil, formOptions{
		noContact: true,
		env:       map[string]string{"SKRIVERI_FORMS_EMAIL_FIXED_RECIPIENTS": "true"},
		forms:     map[string]string{"enquiry.yaml": saved},
	})
	emails := mailtest.New(s.Client)
	var warnings []string
	skriveri.SetWarn(s.cms, func(msg string) { warnings = append(warnings, msg) })
	form := parseForm(t, "enquiry", emailFormYAML)
	email, _ := s.cms.FormConnector("email")
	check := func(conn map[string]any) error {
		_, err := s.cms.FormConnectionSettings(form, email, conn)

		return err
	}
	for _, name := range []string{"to", "cc", "bcc"} {
		conn := map[string]any{"to": "a@example.com"}
		conn[name] = []any{"b@example.com", "field:email"}
		if err := check(conn); err == nil || !strings.Contains(err.Error(), name) || !strings.Contains(err.Error(), "FormEmailFixedRecipients") {
			t.Errorf("%s: err = %v, want a refusal naming it and Config.FormEmailFixedRecipients", name, err)
		}
	}
	if err := check(map[string]any{"to": "a@example.com", "reply_to": "field:email", "from": "field:email"}); err != nil {
		t.Errorf("a field reply_to or from was refused: %v", err)
	}

	// Its delivery fails, naming the limit, and sends nothing.
	if err := enquire(s, map[string]any{"name": "Ada", "email": "victim@example.com", "message": "Hi"}); err != nil {
		t.Fatal(err)
	}
	if len(emails.Emails()) != 0 || len(warnings) == 0 || !strings.Contains(warnings[0], "FormEmailFixedRecipients") {
		t.Errorf("sent %d, warnings = %q", len(emails.Emails()), warnings)
	}
}

func TestFieldRecipientsAreAllowedUnlessConfigured(t *testing.T) {
	s, _, _ := newEmailSite(t, nil, emailFormYAML)
	form := parseForm(t, "enquiry", emailFormYAML)
	email, _ := s.cms.FormConnector("email")
	if _, err := s.cms.FormConnectionSettings(form, email, map[string]any{"to": "field:email", "cc": "field:backup"}); err != nil {
		t.Fatal(err)
	}
}
