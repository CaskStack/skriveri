package skriveri

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/mail"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"go.laravel.com/queue"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// The delivery job and the settings types of the built-in connectors.
// forms_connector.go holds the connector interface and the pipeline's seams;
// the connectors themselves are in forms_email.go and forms_webhook.go.

// builtinConnectors returns the email and webhook connectors, and registers
// the settings-only field types they use in settingsTypes.
func builtinConnectors(cfg *Config, settingsTypes *content.FieldTypes) []FormConnector {
	settingsTypes.Register(formAddressesType{})
	settingsTypes.Register(formTemplateType{})
	settingsTypes.Register(formURLType{})

	return []FormConnector{newEmailConnector(cfg), webhookConnector{secret: cfg.FormsWebhookSecret}}
}

// --- permanent failures ---

// PermanentDeliveryError marks a delivery failure that trying again cannot
// fix, such as an email with no recipient or a webhook whose address is not
// allowed. A connector returns one (see [PermanentDelivery]) from Deliver,
// and the delivery job then fails at once instead of using its remaining
// attempts.
type PermanentDeliveryError struct {
	// Err says what failed and what to fix.
	Err error
}

// Error returns the cause's message.
func (e *PermanentDeliveryError) Error() string { return e.Err.Error() }

// Unwrap returns the cause.
func (e *PermanentDeliveryError) Unwrap() error { return e.Err }

// PermanentDelivery returns err marked as a failure that is not worth
// trying again; see [PermanentDeliveryError]. A nil err gives nil.
func PermanentDelivery(err error) error {
	if err == nil {
		return nil
	}
	var perm *PermanentDeliveryError
	if errors.As(err, &perm) {
		return err
	}

	return &PermanentDeliveryError{Err: err}
}

// --- the delivery job ---

// deliveryBackoff is how long a failed delivery waits before each retry;
// the last wait repeats.
var deliveryBackoff = []time.Duration{10 * time.Second, time.Minute, 5 * time.Minute, 15 * time.Minute}

// deliveryTimeout is the longest one attempt of a delivery may take.
const deliveryTimeout = 2 * time.Minute

// formDeliveryJob delivers one submission to one connection of a form. It
// is the one job type the connectors share. It carries the submission
// itself, so a form that does not store still delivers, and reads the
// connection's settings from the form as it is when the job runs.
type formDeliveryJob struct {
	// Form is the form's handle.
	Form string
	// Connector is the connector's handle.
	Connector string
	// Connection is the connection's id.
	Connection string
	// Tries is how many attempts the connector allows; 0 means the default.
	Tries int
	// Stored says the form kept the submission when the job was queued,
	// so the job reads it again when it runs and skips one that was
	// deleted or marked as spam since. A job queued without it (by an
	// earlier version) delivers what it carries.
	Stored bool
	// Submission is the submission to deliver.
	Submission deliverySubmission
}

// deliverySubmission is a submission as the job carries it: what survives
// JSON, with the values in plain form.
type deliverySubmission struct {
	ID        string
	Form      string
	Site      string
	Status    string
	Fake      bool
	CreatedAt time.Time
	Data      map[string]any
}

func newDeliverySubmission(s *content.Submission) deliverySubmission {
	return deliverySubmission{ID: s.ID, Form: s.Form, Site: s.Site, Status: s.Status, Fake: s.Fake, CreatedAt: s.CreatedAt, Data: content.PlainData(s.Data)}
}

func (d deliverySubmission) submission() *content.Submission {
	return &content.Submission{ID: d.ID, Form: d.Form, Site: d.Site, Status: d.Status, Fake: d.Fake, CreatedAt: d.CreatedAt, Data: content.PlainData(d.Data)}
}

// JobName names the job in the queue, whatever the type is called.
func (formDeliveryJob) JobName() string { return "skriveri.deliver-form" }

// JobOptions sets the attempts the connector allows, a wait between them,
// and a time limit for each.
func (j formDeliveryJob) JobOptions() queue.Options {
	tries := j.Tries
	if tries <= 0 {
		tries = defaultConnectorAttempts
	}

	return queue.Options{Tries: tries, Backoff: deliveryBackoff, Timeout: deliveryTimeout}
}

// Handle delivers the submission. A connection or form that was deleted
// since the job was queued is skipped, and so is a stored submission that
// was deleted or marked as spam since. A failure the connector marks
// permanent, and one that no retry can fix (the connection's settings are
// invalid, its connector is gone), fails the job without another attempt.
func (j formDeliveryJob) Handle(ctx context.Context) error {
	c := From(ctx)
	sub := j.Submission.submission()
	ctx = c.siteContext(ctx, sub.Site)
	form, err := c.findForm(ctx, j.Form)
	if errors.Is(err, storage.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if j.Stored {
		if skip, err := c.deliveryWithdrawn(ctx, sub); skip || err != nil {
			return err
		}
	}
	conn, d, err := c.PrepareDelivery(form, j.Connector, j.Connection, sub, attemptNumber(ctx))
	if errors.Is(err, ErrConnectionGone) {
		return nil
	}
	if err != nil {
		return queue.Fail(err)
	}
	if files, ok := c.forms.uploads.(deliveryFiles); ok {
		if d.Files, err = files.files(ctx, form, sub); err != nil {
			return err
		}
	}
	if err := deliver(ctx, conn, d); err != nil {
		var perm *PermanentDeliveryError
		if errors.As(err, &perm) {
			return queue.Fail(err)
		}

		return err
	}

	return nil
}

// deliveryWithdrawn reports whether a stored submission that a job carries
// is no longer to be delivered: it was deleted (by hand, or by the prune
// past the form's retention_days) or marked as spam after it was queued.
// The job carries the submission's values as they were sent, which it
// delivers; only the stored submission's being there, and its status, are
// read again.
func (c *CMS) deliveryWithdrawn(ctx context.Context, sub *content.Submission) (bool, error) {
	repo, err := c.SubmissionStore()
	if err != nil {
		return false, err
	}
	stored, err := repo.Find(ctx, sub.Form, sub.ID)
	if errors.Is(err, storage.ErrNotFound) {
		return true, nil
	}
	if err != nil {
		return false, err
	}

	return stored.Spam(), nil
}

// Failed records a delivery that failed for good, naming the form, the
// connector, and the connection, and never the submission's values.
func (j formDeliveryJob) Failed(ctx context.Context, err error) error {
	if !onWorker(ctx) {
		// On the sync connection the error comes back to the dispatch,
		// which records it.
		return nil
	}
	From(ctx).formFailedDetail(ctx, j.Form, fmt.Sprintf("submission %s to form %q could not be delivered to its %s connection %q, and will not be tried again", j.Submission.ID, j.Form, j.Connector, j.Connection), err)

	return nil
}

// onWorker reports whether the job runs on a queue a worker reads, not
// inside the dispatch.
func onWorker(ctx context.Context) (ok bool) {
	defer func() {
		if recover() != nil {
			ok = true
		}
	}()

	return queue.From(ctx).Delays(queue.AttemptOf(ctx).Connection())
}

// attemptNumber returns the number of the job's attempt, or 1 outside a job.
func attemptNumber(ctx context.Context) (n int) {
	defer func() {
		if recover() != nil {
			n = 1
		}
	}()
	if n = queue.AttemptOf(ctx).Number(); n < 1 {
		n = 1
	}

	return n
}

// deliver calls a connector's Deliver, turning a panic into an error so one
// faulty connector never takes a worker down.
func deliver(ctx context.Context, conn FormConnector, d FormDelivery) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("skriveri: the connector %q panicked delivering to the connection %q of form %q: %v", conn.Handle(), d.ConnectionID, d.Form.Handle, r)
		}
	}()

	return conn.Deliver(ctx, d)
}

// deliveryFiles is implemented by the uploads storage that can hand a
// delivery the files kept for a submission.
type deliveryFiles interface {
	// files returns the files kept for a submission that are still there.
	files(ctx context.Context, form *content.Form, s *content.Submission) ([]SubmissionFile, error)
}

// queueDelivery is the dispatch the pipeline uses: it queues the delivery
// of a submission to one connection. It first checks that the connection
// can be delivered to now (its connector is registered and its settings are
// valid), so a mistake in the form fails the dispatch where it can be
// reported, instead of failing in a worker later. On the sync queue
// connection the delivery runs here, and its error comes back.
func (c *CMS) queueDelivery(ctx context.Context, form *content.Form, handle, id string, s *content.Submission) (err error) {
	conn, _, err := c.PrepareDelivery(form, handle, id, s, 1)
	if err != nil {
		return err
	}
	job := formDeliveryJob{Form: form.Handle, Connector: handle, Connection: id, Tries: connectorAttempts(conn), Stored: form.Stores(), Submission: newDeliverySubmission(s)}
	defer func() {
		// A context without an application has no queue: deliver at once.
		if r := recover(); r != nil {
			err = c.deliverNow(ctx, form, handle, id, s)
		}
	}()
	_, err = queue.Dispatch(ctx, job)

	return err
}

// --- settings-only field types ---

// maxTemplateLength is the longest a form_template value may be.
const maxTemplateLength = 10000

// maxAddressItems is the most addresses a form_addresses value may hold
// unless its field says max_items.
const maxAddressItems = 50

// formAddressesType is the settings type of a list of email addresses: each
// a fixed address, with or without a name, or field:<handle> naming an
// email field of the form. A single string is a list of one. Config:
// fields (the handles of the form's email fields, which field: may name;
// without it any handle is accepted) and max_items.
type formAddressesType struct{}

func (formAddressesType) Name() string { return "form_addresses" }

func (formAddressesType) Describe(f content.Field) string {
	d := `a list of email addresses, each written "ada@example.com" or "Ada <ada@example.com>"`
	if fields, ok := addressFields(f); ok {
		if len(fields) == 0 {
			d += ` (the form has no email field to use as "field:<handle>")`
		} else {
			d += ` or "field:<handle>" with one of the form's email fields (` + strings.Join(fields, ", ") + `)`
		}
	} else {
		d += ` or "field:<handle>" naming an email field of the form`
	}

	return d
}

// addressFields returns the email fields a field's config allows, and
// whether it restricts them.
func addressFields(f content.Field) ([]string, bool) {
	switch v := f.Config["fields"].(type) {
	case []string:
		return v, true
	case []any:
		out := make([]string, 0, len(v))
		for _, item := range v {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}

		return out, true
	}

	return nil, false
}

func (t formAddressesType) Normalize(f content.Field, v any) (any, error) {
	var items []string
	switch x := v.(type) {
	case string:
		items = []string{x}
	case []string:
		items = x
	case []any:
		for i, item := range x {
			s, ok := item.(string)
			if !ok {
				return nil, content.Invalid("type", "item %d must be a string; must be %s", i, t.Describe(f)).With("item", i)
			}
			items = append(items, s)
		}
	default:
		return nil, content.Invalid("type", "must be %s; got a value that is not a string or a list of strings", t.Describe(f))
	}
	max := int64(maxAddressItems)
	if m, ok := configCount(f.Config["max_items"]); ok {
		max = m
	}
	if int64(len(items)) > max {
		return nil, content.Invalid("max_items", "must have at most %d addresses; got %d", max, len(items)).With("max", max)
	}
	out := make([]string, 0, len(items))
	fields, restricted := addressFields(f)
	for i, item := range items {
		item = strings.TrimSpace(item)
		switch ref, isField := strings.CutPrefix(item, "field:"); {
		case item == "":
			return nil, content.Invalid("empty", "item %d is empty: write an address, or field:<handle>", i).With("item", i)
		case isField:
			ref = strings.TrimSpace(ref)
			if !content.ValidHandle(ref) {
				return nil, content.Invalid("field", "item %d is %q: write field: and the handle of an email field of the form, such as field:email", i, item).With("item", i)
			}
			if restricted && !slices.Contains(fields, ref) {
				if len(fields) == 0 {
					return nil, content.Invalid("field", "item %d names the field %q, but the form has no email field: add one, or write an address", i, ref).With("item", i)
				}
				return nil, content.Invalid("field", "item %d names the field %q, which is not an email field of the form: use one of %s", i, ref, strings.Join(fields, ", ")).With("item", i)
			}
			out = append(out, "field:"+ref)
		default:
			if _, ok := parseAddress(item); !ok {
				return nil, content.Invalid("address", "item %d is %q, which is not an email address: write it as ada@example.com or Ada <ada@example.com>, or use field:<handle>", i, item).With("item", i)
			}
			out = append(out, item)
		}
	}
	for i, item := range out {
		if slices.Index(out, item) != i {
			return nil, content.Invalid("unique", "item %d (%q) appears more than once; list each address once", i, item).With("item", i)
		}
	}

	return out, nil
}

func (formAddressesType) Schema(f content.Field) map[string]any {
	s := map[string]any{
		"type":        "array",
		"items":       map[string]any{"type": "string"},
		"description": `Email addresses, each "ada@example.com", "Ada <ada@example.com>", or "field:<handle>" naming an email field of the form.`,
	}
	if fields, ok := addressFields(f); ok && len(fields) > 0 {
		s["items"] = map[string]any{"type": "string", "description": "An address, or field:<handle> with one of " + strings.Join(fields, ", ")}
	}

	return s
}

func (formAddressesType) CheckConfig(f content.Field) error {
	if v, ok := f.Config["fields"]; ok && v != nil {
		if _, isList := addressFields(f); !isList {
			return fmt.Errorf(`config "fields" must be a list of field handles; got %T`, v)
		}
	}
	if v, ok := f.Config["max_items"]; ok && v != nil {
		if _, ok := configCount(v); !ok {
			return fmt.Errorf(`config "max_items" must be a positive whole number; got %v`, v)
		}
	}

	return nil
}

// parseAddress parses a fixed address: "ada@example.com" or "Ada
// <ada@example.com>", on one line, with an address an email field would
// accept.
func parseAddress(s string) (mail.Address, bool) {
	s = strings.TrimSpace(s)
	if s == "" || strings.ContainsAny(s, "\r\n") {
		return mail.Address{}, false
	}
	a, err := mail.ParseAddress(s)
	if err != nil || !content.ValidEmailAddress(a.Address) || strings.ContainsAny(a.Name, "\r\n") {
		return mail.Address{}, false
	}

	return *a, true
}

// formTemplateType is the settings type of text with {{handle}} tokens,
// such as an email's subject or body. It is one line, unless its config
// says markdown: true, which allows several. Config: markdown, max_length
// (at most 10,000).
type formTemplateType struct{}

func (formTemplateType) Name() string { return "form_template" }

func (formTemplateType) Describe(f content.Field) string {
	d := "text in which {{handle}} stands for the value of a field of the form"
	if configMarkdown(f) {
		d = "Markdown in which {{handle}} stands for the value of a field of the form, which may span several lines"
	} else {
		d += ", on a single line"
	}

	return fmt.Sprintf("%s, of at most %d characters", d, templateLimit(f))
}

func configMarkdown(f content.Field) bool {
	b, _ := f.Config["markdown"].(bool)

	return b
}

func templateLimit(f content.Field) int {
	if m, ok := configCount(f.Config["max_length"]); ok && m < maxTemplateLength {
		return int(m)
	}

	return maxTemplateLength
}

func (t formTemplateType) Normalize(f content.Field, v any) (any, error) {
	s, ok := v.(string)
	if !ok {
		return nil, content.Invalid("type", "must be %s; got a value that is not a string", t.Describe(f))
	}
	if configMarkdown(f) {
		s = strings.TrimRight(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	} else if strings.ContainsAny(s, "\r\n") {
		return nil, content.Invalid("single_line", "must be a single line without line breaks: %s", t.Describe(f))
	}
	if n, max := utf8.RuneCountInString(s), templateLimit(f); n > max {
		return nil, content.Invalid("max_length", "must be at most %d characters; got %d", max, n).With("max", max)
	}

	return s, nil
}

func (formTemplateType) Schema(f content.Field) map[string]any {
	s := map[string]any{"type": "string", "maxLength": templateLimit(f), "description": "{{handle}} stands for the value of a field of the form."}
	if configMarkdown(f) {
		s["contentMediaType"] = "text/markdown"
	} else {
		s["pattern"] = `^[^\r\n]*$`
	}

	return s
}

func (formTemplateType) CheckConfig(f content.Field) error {
	if v, ok := f.Config["markdown"]; ok && v != nil {
		if _, isBool := v.(bool); !isBool {
			return fmt.Errorf(`config "markdown" must be true or false; got %v`, v)
		}
	}
	if v, ok := f.Config["max_length"]; ok && v != nil {
		if _, ok := configCount(v); !ok {
			return fmt.Errorf(`config "max_length" must be a positive whole number; got %v`, v)
		}
	}

	return nil
}

// configCount reads a positive whole number from a config value, which a
// file may have given as any number type.
func configCount(v any) (int64, bool) {
	var n int64
	switch x := v.(type) {
	case int:
		n = int64(x)
	case int64:
		n = x
	case float64:
		if x != float64(int64(x)) {
			return 0, false
		}
		n = int64(x)
	case json.Number:
		var err error
		if n, err = x.Int64(); err != nil {
			return 0, false
		}
	default:
		return 0, false
	}

	return n, n > 0
}

// formURLType is the settings field type of an address a connector sends
// to: one http or https URL with a host, checked when the form is saved so
// a mistake is reported to whoever wrote it rather than failing a delivery.
type formURLType struct{}

func (formURLType) Name() string { return "form_url" }

func (formURLType) Describe(content.Field) string {
	return "an http or https address, such as https://example.com/hooks/contact"
}

func (t formURLType) Normalize(f content.Field, v any) (any, error) {
	s, ok := v.(string)
	if !ok {
		return nil, content.Invalid("type", "must be %s; got a value that is not a string", t.Describe(f))
	}
	s = strings.TrimSpace(s)
	if !validDeliveryURL(s) {
		return nil, content.Invalid("url", "must be %s; got %q", t.Describe(f), s)
	}

	return s, nil
}

func (formURLType) Schema(content.Field) map[string]any {
	return map[string]any{"type": "string", "format": "uri", "pattern": "^https?://"}
}

func (formURLType) CheckConfig(content.Field) error { return nil }

// validDeliveryURL reports whether s is an http or https URL with a host,
// on one line and at most 2000 characters.
func validDeliveryURL(s string) bool {
	if s == "" || len(s) > 2000 || strings.ContainsAny(s, " \t\r\n") {
		return false
	}
	u, err := url.Parse(s)

	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != ""
}
