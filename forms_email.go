package skriveri

import (
	"cmp"
	"context"
	"fmt"
	"html/template"
	"io"
	"net/mail"
	"slices"
	"strings"
	"unicode"

	lmail "go.laravel.com/mail"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/internal/markdown"
)

// The email connector: it mails a submission to the addresses a connection
// names.

// defaultEmailView is the view that words an email that has no view of its
// own: the form's sections and their fields, or the connection's body.
const defaultEmailView = "skriveri::mail.submission"

// maxAttachmentBytes is the most bytes of files one email attaches, below
// the 25 MiB the framework allows an email.
const maxAttachmentBytes = 20 << 20

// emailConnector is the built-in "email" connector.
type emailConnector struct {
	md *markdown.Renderer
	// views, mailers, and senders limit what a connection may name; empty
	// allows any.
	views, mailers, senders []string
	// fixedRecipients refuses field:<handle> in to, cc, and bcc.
	fixedRecipients bool
}

func newEmailConnector(cfg *Config) emailConnector {
	// Raw HTML in a body is left out, so what a visitor writes cannot
	// become markup.
	return emailConnector{
		md:      markdown.New(false),
		views:   slices.Clone(cfg.FormEmailViews),
		mailers: slices.Clone(cfg.FormEmailMailers),
		senders: slices.Clone(cfg.FormEmailSenders),

		fixedRecipients: cfg.FormEmailFixedRecipients,
	}
}

func (emailConnector) Handle() string { return "email" }

func (emailConnector) Title() string { return "Email" }

func (emailConnector) Description() string {
	return "Sends each submission by email: to fixed addresses, and to an email field's address."
}

// Settings describes a connection: who it mails, and what the email says.
func (e emailConnector) Settings(form *content.Form) []content.Field {
	var emails []string
	for _, ff := range form.AllFields() {
		if ff.Type == "email" {
			emails = append(emails, ff.Handle)
		}
	}
	if emails == nil {
		emails = []string{}
	}
	addresses := func(handle, display, instructions string, required bool, max int) content.Field {
		cfg := map[string]any{"fields": emails}
		if max > 0 {
			cfg["max_items"] = max
		}

		return content.Field{Handle: handle, Type: "form_addresses", Display: display, Instructions: instructions, Required: required, Config: cfg}
	}

	// limited makes a setting a choice among what the application allows.
	limited := func(handle, display, instructions string, allowed []string) content.Field {
		if len(allowed) == 0 {
			return content.Field{Handle: handle, Type: "text", Display: display, Instructions: instructions}
		}
		opts := make([]any, len(allowed))
		for i, a := range allowed {
			opts[i] = a
		}

		return content.Field{Handle: handle, Type: "select", Display: display, Instructions: instructions, Config: map[string]any{"options": opts}}
	}

	to := `Who receives the email: addresses, or field:<handle> for an email field of the form.`
	if e.fixedRecipients {
		to = "Who receives the email: fixed addresses. The application refuses field:<handle> here (Config.FormEmailFixedRecipients)."
	}

	return []content.Field{
		addresses("to", "To", to, true, 0),
		addresses("cc", "Cc", "Addresses that receive a copy.", false, 0),
		addresses("bcc", "Bcc", "Addresses that receive a hidden copy.", false, 0),
		addresses("from", "From", "Who the email comes from, instead of the application's sender. A fixed address must be one of Config.FormEmailSenders when that is set.", false, 1),
		addresses("reply_to", "Reply to", `Where replies go, such as field:email so that a reply reaches the visitor.`, false, 0),
		{Handle: "subject", Type: "form_template", Display: "Subject", Instructions: "The subject, with {{handle}} for a field's value. Default: New submission: <form title>."},
		{Handle: "body", Type: "form_template", Display: "Body", Instructions: "The message, in Markdown, with {{handle}} for a field's value. Without it the email lists every field.", Config: map[string]any{"markdown": true}},
		limited("html_view", "HTML view", "The name of a mail view to draw the email with, instead of "+defaultEmailView+".", e.views),
		limited("text_view", "Text view", "The name of a .txt view for the plain text version, instead of one made from the HTML.", e.views),
		{Handle: "attachments", Type: "toggle", Display: "Attach uploaded files", Instructions: "Attach the files visitors uploaded."},
		limited("mailer", "Mailer", "The name of the mailer to send through, instead of the application's default.", e.mailers),
	}
}

// checkConnection refuses a fixed from address that Config.FormEmailSenders
// does not allow, and a field:<handle> recipient when
// Config.FormEmailFixedRecipients is set. A field:<handle> from address is
// only known at delivery, where the same limit applies.
func (e emailConnector) checkConnection(settings map[string]any) []content.FieldError {
	var errs []content.FieldError
	if e.fixedRecipients {
		for _, name := range []string{"to", "cc", "bcc"} {
			if ref := fieldRecipient(settings[name]); ref != "" {
				errs = append(errs, content.FieldError{Field: name, Rule: "fixed_recipients", Message: fmt.Sprintf("names %s, an address a visitor types, which Config.FormEmailFixedRecipients does not allow: use fixed addresses, and %s in reply_to to answer the visitor", ref, ref)})
			}
		}
	}
	if len(e.senders) == 0 {
		return errs
	}
	for _, item := range settingStrings(settings["from"]) {
		if strings.HasPrefix(item, "field:") {
			continue
		}
		if a, ok := parseAddress(item); ok && !e.senderAllowed(a.Address) {
			errs = append(errs, content.FieldError{Field: "from", Rule: "allowed", Message: fmt.Sprintf("is %s, which Config.FormEmailSenders does not allow: use one of %s", a.Address, strings.Join(e.senders, ", "))})
		}
	}

	return errs
}

// fieldRecipient returns the first field:<handle> of an address setting, or
// empty.
func fieldRecipient(v any) string {
	for _, item := range settingStrings(v) {
		if strings.HasPrefix(item, "field:") {
			return item
		}
	}

	return ""
}

func (e emailConnector) senderAllowed(addr string) bool {
	return slices.ContainsFunc(e.senders, func(s string) bool { return strings.EqualFold(strings.TrimSpace(s), addr) })
}

// EmailView is what the email's views receive, as .Form, .Submission,
// .Fields, .Sections, .Body, .Connection, and .Config.
type emailView struct {
	Form       *content.Form
	Submission *content.Submission
	// Fields are the fields that apply to the submission, in form order.
	Fields []SubmissionField
	// Sections group Fields as the form does, with the fields the visitor
	// gave a value; a section with none is left out.
	Sections []emailSection
	// Body is the connection's rendered body, or empty without one.
	Body template.HTML
	// Connection holds the connection's id.
	Connection map[string]any
	// Config holds the connection's settings.
	Config map[string]any
}

// emailSection is a section of the form with the fields of it that apply.
type emailSection struct {
	Title  string
	Fields []SubmissionField
}

func (e emailConnector) Deliver(ctx context.Context, d FormDelivery) error {
	where := fmt.Sprintf("the email connection %q of form %q", d.ConnectionID, d.Form.Handle)
	set := d.Settings
	// FormConnectionSettings refuses these first; this holds for a caller
	// that delivers without it.
	if e.fixedRecipients {
		for _, name := range []string{"to", "cc", "bcc"} {
			if ref := fieldRecipient(set[name]); ref != "" {
				return PermanentDelivery(fmt.Errorf("skriveri: %s sends %s to %s, an address a visitor typed, which Config.FormEmailFixedRecipients does not allow: use fixed addresses, and %s in reply_to to answer the visitor", where, name, ref, ref))
			}
		}
	}
	to := resolveAddresses(settingStrings(set["to"]), d.Fields)
	if len(to) == 0 {
		return PermanentDelivery(fmt.Errorf("skriveri: %s has no one to send to: its addresses are empty, or name email fields the visitor left empty (or gave an address that does not parse): give the connection an address that is always there, such as a fixed one in to", where))
	}
	display := make(map[string]string, len(d.Fields))
	for _, f := range d.Fields {
		display[f.Handle] = f.Display
	}
	subject := "New submission: " + cmp.Or(d.Form.Title, d.Form.Handle)
	if tpl, _ := set["subject"].(string); strings.TrimSpace(tpl) != "" {
		subject = content.ExpandFormTokens(tpl, display, true)
	}
	subject = strings.Join(strings.Fields(subject), " ")

	data := emailView{
		Form:       d.Form,
		Submission: d.Submission,
		Fields:     d.Fields,
		Sections:   emailSections(d.Form, d.Fields),
		Connection: map[string]any{"id": d.ConnectionID},
		Config:     set,
	}
	if tpl, _ := set["body"].(string); strings.TrimSpace(tpl) != "" {
		escaped := make(map[string]string, len(display))
		for h, v := range display {
			escaped[h] = escapeMarkdown(v)
		}
		body, err := e.md.Render(content.ExpandFormTokens(tpl, escaped, false))
		if err != nil {
			return PermanentDelivery(fmt.Errorf("skriveri: the body of %s cannot be rendered: %w", where, err))
		}
		data.Body = body
	}

	msg := lmail.Message{
		To:       to,
		CC:       resolveAddresses(settingStrings(set["cc"]), d.Fields),
		BCC:      resolveAddresses(settingStrings(set["bcc"]), d.Fields),
		ReplyTo:  resolveAddresses(settingStrings(set["reply_to"]), d.Fields),
		Subject:  subject,
		View:     cmp.Or(settingString(set["html_view"]), defaultEmailView),
		TextView: settingString(set["text_view"]),
		Data:     data,
	}
	if from := resolveAddresses(settingStrings(set["from"]), d.Fields); len(from) > 0 {
		msg.From = from[0]
		if len(e.senders) > 0 && !e.senderAllowed(from[0].Email) {
			return PermanentDelivery(fmt.Errorf("skriveri: %s sends from %s, which Config.FormEmailSenders does not allow: use one of %s, or remove from", where, from[0].Email, strings.Join(e.senders, ", ")))
		}
	}
	// The same limits hold for a connection saved before they were set.
	for name, allowed := range map[string][]string{"html_view": e.views, "text_view": e.views, "mailer": e.mailers} {
		if v := settingString(set[name]); v != "" && len(allowed) > 0 && !slices.Contains(allowed, v) {
			return PermanentDelivery(fmt.Errorf("skriveri: %s sets %s to %q, which the application does not allow: use one of %s, or remove it", where, name, v, strings.Join(allowed, ", ")))
		}
	}
	if on, _ := set["attachments"].(bool); on {
		att, err := attachFiles(d.Files)
		if err != nil {
			return err
		}
		msg.Attachments = att
	}

	return send(ctx, settingString(set["mailer"]), msg, where)
}

// send sends a message through the named mailer, or the default one. A
// mailer that does not exist is a failure that no retry fixes.
func send(ctx context.Context, mailer string, msg lmail.Message, where string) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = PermanentDelivery(fmt.Errorf("skriveri: %s cannot send: %v", where, r))
		}
	}()
	if mailer != "" {
		return lmail.Use(mailer).Send(ctx, msg)
	}

	return lmail.Send(ctx, msg)
}

// attachFiles reads the files of a delivery as attachments, up to the most
// an email may carry.
func attachFiles(files []SubmissionFile) ([]lmail.Attachment, error) {
	var out []lmail.Attachment
	var total int64
	for _, f := range files {
		if f.Open == nil {
			continue
		}
		if total += f.Size; total > maxAttachmentBytes {
			return nil, PermanentDelivery(fmt.Errorf("skriveri: the uploaded files total more than the %s an email may attach: attach fewer or smaller files, or turn off attachments", formatBytes(maxAttachmentBytes)))
		}
		r, err := f.Open()
		if err != nil {
			return nil, fmt.Errorf("skriveri: cannot open the uploaded file %q to attach it: %w", f.Name, err)
		}
		b, err := io.ReadAll(io.LimitReader(r, maxAttachmentBytes+1))
		r.Close()
		if err != nil {
			return nil, fmt.Errorf("skriveri: cannot read the uploaded file %q to attach it: %w", f.Name, err)
		}
		name := content.SafeAssetName(f.Name)
		if name == "" {
			name = "file"
		}
		out = append(out, lmail.AttachData(b, name))
	}

	return out, nil
}

// emailSections returns the form's sections with the fields that apply to
// the submission.
func emailSections(form *content.Form, fields []SubmissionField) []emailSection {
	byHandle := make(map[string]SubmissionField, len(fields))
	for _, f := range fields {
		byHandle[f.Handle] = f
	}
	var out []emailSection
	for _, s := range form.Sections {
		sec := emailSection{Title: s.Display}
		var walk func(list []content.FormField)
		walk = func(list []content.FormField) {
			for _, ff := range list {
				if f, ok := byHandle[ff.Handle]; ok && f.Display != "" {
					sec.Fields = append(sec.Fields, f)
				}
				walk(ff.Fields)
			}
		}
		walk(s.Fields)
		if len(sec.Fields) > 0 {
			out = append(out, sec)
		}
	}

	return out
}

// resolveAddresses turns a connection's address settings into addresses: a
// fixed address is parsed, and field:<handle> is the address the visitor
// gave in that email field. What does not parse is dropped.
func resolveAddresses(items []string, fields []SubmissionField) []lmail.Address {
	var out []lmail.Address
	for _, item := range items {
		var a mail.Address
		var ok bool
		if ref, isField := strings.CutPrefix(item, "field:"); isField {
			i := slices.IndexFunc(fields, func(f SubmissionField) bool { return f.Handle == ref && f.Type == "email" })
			if i < 0 {
				continue
			}
			v, _ := fields[i].Value.(string)
			if a, ok = parseAddress(v); ok && a.Name != "" {
				a.Name = ""
			}
		} else {
			a, ok = parseAddress(item)
		}
		if !ok {
			continue
		}
		la := lmail.Addr(a.Address, a.Name)
		if !slices.Contains(out, la) {
			out = append(out, la)
		}
	}

	return out
}

// settingStrings reads a setting that is a list of strings.
func settingStrings(v any) []string {
	switch x := v.(type) {
	case []string:
		return x
	case string:
		return []string{x}
	case []any:
		out := make([]string, 0, len(x))
		for _, item := range x {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}

		return out
	}

	return nil
}

// settingString reads a setting that is a string.
func settingString(v any) string {
	s, _ := v.(string)

	return strings.TrimSpace(s)
}

// escapeMarkdown makes a visitor's text safe to put in Markdown: every
// ASCII punctuation character gets a backslash, which Markdown reads as the
// character itself, so nothing in the text is a link, a heading, a list, a
// code span, a table, an autolink, an entity, or HTML. Each line is
// trimmed (so an indent is no code block), and a line break becomes a hard
// line break; an empty line becomes a non-breaking space, so a visitor's
// paragraphs stay apart without any of their text being structure.
func escapeMarkdown(s string) string {
	s = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' || !unicode.IsControl(r) {
			return r
		}
		return -1
	}, strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n"))
	lines := strings.Split(s, "\n")
	var b strings.Builder
	for i, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			b.WriteString(" ")
		}
		for _, r := range line {
			if r < 0x80 && unicode.IsPunct(r) || r < 0x80 && unicode.IsSymbol(r) {
				b.WriteByte('\\')
			}
			b.WriteRune(r)
		}
		if i < len(lines)-1 {
			b.WriteString("\\\n")
		}
	}

	return b.String()
}
