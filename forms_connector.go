package skriveri

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/caskstack/skriveri/content"
)

// Connectors send a form's submissions on: by email, to a webhook, or to
// anything an application or an extension adds. A form's `connections:`
// lists, by connector handle, the connections it has; each is one
// destination with its settings, and a submission is delivered to every
// enabled connection whose conditions it meets.

// FormConnector is a destination a form's submissions are sent to.
// Applications add connectors with [Config.FormConnectors], and extensions
// with a [FormConnectorProvider].
//
// A connector may also implement [ConnectorStatus] and [ConnectorRetries].
type FormConnector interface {
	// Handle names the connector in forms' connections: a handle, such as
	// "email", "webhook", or "acme". It is unique among the connectors.
	Handle() string
	// Title names the connector for people, such as "Email".
	Title() string
	// Description says in a sentence what the connector does.
	Description() string
	// Settings describes one connection's settings of a form as fields,
	// which are checked when a form is saved and drawn by the control
	// panel. They are content field types, and the two settings-only
	// types form_addresses and form_template. The connection's own keys
	// id, enabled, and if are the core's and are not described here; a
	// setting must not be named like one.
	Settings(form *content.Form) []content.Field
	// Deliver sends a submission to one connection. An error means the
	// delivery failed and may be tried again; see [ConnectorRetries].
	Deliver(ctx context.Context, d FormDelivery) error
}

// FormDelivery is what a connector delivers: a submission, and the
// connection that receives it.
type FormDelivery struct {
	// Form is the form's definition as it is when the delivery runs.
	Form *content.Form
	// Submission is the submission. Its Data is in plain form.
	Submission *content.Submission
	// Settings are the connection's own settings (everything but its id,
	// enabled, and if), validated and normalised by the connector's
	// [FormConnector.Settings] fields.
	Settings map[string]any
	// Fields are the form's fields that apply to the submission (those
	// whose conditions are met), in form order, with their values.
	Fields []SubmissionField
	// Files are the files visitors uploaded that are still available.
	Files []SubmissionFile
	// Attempt is the number of this attempt, starting at 1.
	Attempt int
	// ConnectionID is the id of the connection that receives the
	// submission, to name it in messages.
	ConnectionID string
}

// SubmissionField is one field of a submission, as a connector shows it.
type SubmissionField struct {
	// Handle is the field's handle, the key of its value in the
	// submission's Data.
	Handle string
	// Label is the field's display name, or its handle made readable.
	Label string
	// Type is the field type's name.
	Type string
	// Value is the stored value, or nil when the visitor gave none.
	Value any
	// Display is the value worded for people, as the field type's Display
	// words it: "" when there is no value.
	Display string
}

// SubmissionFile is a file a visitor uploaded with a submission.
type SubmissionFile struct {
	// Field is the handle of the upload field.
	Field string
	// Name is the file's name as the visitor sent it, cleaned.
	Name string
	// Size is its size in bytes.
	Size int64
	// Type is its media type, such as "application/pdf".
	Type string
	// Open opens the file's contents.
	Open func() (io.ReadCloser, error)
}

// ConnectorStatus is implemented by connectors that need setting up before
// they can be used, such as one whose service needs a key. A connector
// that is not ready shows its hint in the control panel instead of its
// connections.
type ConnectorStatus interface {
	// Configured reports whether the connector is ready, and when it is
	// not, what to do about it.
	Configured() (ok bool, hint string)
}

// ConnectorRetries is implemented by connectors that choose how many times
// a failed delivery is tried. The default is 3.
type ConnectorRetries interface {
	// Attempts returns how many times a delivery is tried in all.
	Attempts() int
}

// defaultConnectorAttempts is how many times a delivery is tried when its
// connector does not say.
const defaultConnectorAttempts = 3

// connectorAttempts returns how many times to try a connector's deliveries.
func connectorAttempts(conn FormConnector) int {
	if r, ok := conn.(ConnectorRetries); ok && r.Attempts() > 0 {
		return r.Attempts()
	}

	return defaultConnectorAttempts
}

// connectionOwnKeys are the keys of a connection that the core handles: the
// rest are the connector's settings.
var connectionOwnKeys = []string{"id", "enabled", "if"}

// dispatchFunc sends one connection of a form a submission. The pipeline
// calls it once for each enabled connection whose conditions the
// submission meets. An error means the connection could not be dispatched.
type dispatchFunc func(ctx context.Context, form *content.Form, connector, connectionID string, s *content.Submission) error

// builtinFormConnectors returns the connectors Skriveri provides, and
// registers the field types their settings need (form_addresses and
// form_template) in settingsTypes.
//
// This is where the email and webhook connectors are added.
func builtinFormConnectors(cfg *Config, settingsTypes *content.FieldTypes) []FormConnector {
	return builtinConnectors(cfg, settingsTypes)
}

// installFormBuiltins sets how a connection is dispatched and where files
// visitors upload are kept: by default a connection is delivered at once,
// in the call that submitted the form, and a submission with files is
// refused.
//
// This is where the queued delivery job and the uploads storage replace
// the defaults.
func (c *CMS) installFormBuiltins() {
	c.forms.mu.Lock()
	defer c.forms.mu.Unlock()
	c.forms.dispatch = c.queueDelivery
	c.forms.uploads = &diskUploads{c: c}
}

// FormConnectors returns the connectors forms may use: the built-in ones,
// those in [Config.FormConnectors], and those the [FormConnectorProvider]
// extensions provide, sorted by handle. When an extension provides a
// handle that is taken, the connector registered first is the one used and
// [CMS.Problems] reports the clash.
func (c *CMS) FormConnectors() []FormConnector {
	all, _ := c.connectorRegistry()
	out := make([]FormConnector, 0, len(all))
	for _, conn := range all {
		out = append(out, conn)
	}
	slices.SortFunc(out, func(a, b FormConnector) int { return strings.Compare(a.Handle(), b.Handle()) })

	return out
}

// FormConnector returns the connector with a handle.
func (c *CMS) FormConnector(handle string) (FormConnector, bool) {
	all, _ := c.connectorRegistry()
	conn, ok := all[handle]

	return conn, ok
}

// connectorRegistry returns the connectors by handle, and the clashes
// between those extensions provide and the connectors already there.
func (c *CMS) connectorRegistry() (map[string]FormConnector, []string) {
	all := make(map[string]FormConnector, len(c.forms.connectors))
	for h, conn := range c.forms.connectors {
		all[h] = conn
	}
	var clashes []string
	for _, p := range hooks[FormConnectorProvider](c) {
		for _, conn := range p.FormConnectors() {
			if conn == nil {
				continue
			}
			h := conn.Handle()
			if _, ok := all[h]; ok {
				clashes = append(clashes, fmt.Sprintf("the extension %s provides a connector with the handle %q, which is already taken: its connector is not used", extensionName(p), h))
				continue
			}
			all[h] = conn
		}
	}

	return all, clashes
}

// extensionName names an extension for a message.
func extensionName(v any) string {
	if e, ok := v.(Extension); ok {
		return e.ExtensionName()
	}

	return fmt.Sprintf("%T", v)
}

// connectorHandles lists the handles of the registered connectors, for a
// message.
func (c *CMS) connectorHandles() string {
	handles := make([]string, 0)
	for _, conn := range c.FormConnectors() {
		handles = append(handles, conn.Handle())
	}
	if len(handles) == 0 {
		return "none is registered: add one to Config.FormConnectors"
	}

	return "use one of " + strings.Join(handles, ", ")
}

// connectorSettings returns a connector's settings fields for a form,
// recovering from a connector that panics.
func connectorSettings(conn FormConnector, form *content.Form) (fields []content.Field, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("the connector %q failed describing its settings: %v", conn.Handle(), r)
		}
	}()

	return conn.Settings(form), nil
}

// FormSettingsFieldTypes returns the field types a connector's settings
// and the settings extensions add to forms are checked with: the content
// field types and those in [Config.FieldTypes], and the settings-only
// types the built-in connectors add.
func (c *CMS) FormSettingsFieldTypes() *content.FieldTypes {
	return c.forms.settingsTypes
}

// FormConnectionSettings checks one connection's own settings (every key
// but id, enabled, and if) with the fields its connector describes for the
// form, and returns them normalised. A connection that breaks them is a
// *content.ValidationError naming the form and the connector, listing
// every problem.
func (c *CMS) FormConnectionSettings(form *content.Form, conn FormConnector, connection map[string]any) (map[string]any, error) {
	fields, err := connectorSettings(conn, form)
	if err != nil {
		return nil, err
	}
	bp := &content.Blueprint{Handle: conn.Handle(), Fields: fields}
	if err := bp.Check(c.forms.settingsTypes); err != nil {
		return nil, fmt.Errorf("the settings of the connector %q are invalid: %w", conn.Handle(), err)
	}
	own := make(map[string]any, len(connection))
	for k, v := range connection {
		if !slices.Contains(connectionOwnKeys, k) {
			own[k] = v
		}
	}
	clean, err := bp.Validate(c.forms.settingsTypes, own)
	if err != nil {
		var verr *content.ValidationError
		if errors.As(err, &verr) {
			verr.Form = form.Handle
		}

		return nil, err
	}
	if cc, ok := conn.(connectionChecker); ok {
		if errs := cc.checkConnection(clean); len(errs) > 0 {
			return nil, &content.ValidationError{Form: form.Handle, Blueprint: conn.Handle(), Errors: errs}
		}
	}

	return clean, nil
}

// connectionChecker is implemented by a built-in connector that has rules
// on a connection's values beyond what its setting fields can say.
type connectionChecker interface {
	checkConnection(settings map[string]any) []content.FieldError
}

// connectionWhere names a connection in a message.
func connectionWhere(handle string, i int, conn map[string]any) string {
	where := fmt.Sprintf("connection %s[%d]", handle, i)
	if id, ok := conn["id"].(string); ok && id != "" {
		where += " (id " + id + ")"
	}

	return where
}

// connectionProblems checks a form's connections with their connectors: a
// connector that is not registered, and settings it refuses.
func (c *CMS) connectionProblems(form *content.Form) []string {
	var problems []string
	for _, handle := range sortedKeys(form.Connections) {
		conn, ok := c.FormConnector(handle)
		for i, connection := range form.Connections[handle] {
			where := connectionWhere(handle, i, connection)
			if !ok {
				problems = append(problems, fmt.Sprintf("%s: there is no connector %q: %s, or remove the connection", where, handle, c.connectorHandles()))
				continue
			}
			if _, err := c.FormConnectionSettings(form, conn, connection); err != nil {
				var verr *content.ValidationError
				if errors.As(err, &verr) {
					for _, fe := range verr.Errors {
						problems = append(problems, fmt.Sprintf("%s: %s %s", where, fe.Field, fe.Message))
					}
					continue
				}
				problems = append(problems, fmt.Sprintf("%s: %v", where, err))
			}
		}
	}

	return problems
}

// sortedKeys returns a map's keys in order.
func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)

	return keys
}

// findConnection returns the connection of a form with an id under a
// connector.
func findConnection(form *content.Form, handle, id string) (map[string]any, bool) {
	for _, connection := range form.Connections[handle] {
		if cid, _ := connection["id"].(string); cid == id {
			return connection, true
		}
	}

	return nil, false
}

// connectionEnabled reports whether a connection is on: it is unless it
// says enabled: false.
func connectionEnabled(connection map[string]any) bool {
	enabled, ok := connection["enabled"].(bool)

	return !ok || enabled
}

// submissionFields returns the fields of a form that apply to a
// submission, in form order, with their values worded for people.
func (c *CMS) submissionFields(form *content.Form, s *content.Submission) []SubmissionField {
	visible := form.Visible(c.forms.types, s.Data)
	out := make([]SubmissionField, 0, len(visible))
	for _, ff := range visible {
		sf := SubmissionField{Handle: ff.Handle, Label: cmp.Or(ff.Display, titleize(ff.Handle)), Type: ff.Type, Value: s.Data[ff.Handle]}
		if sf.Value != nil {
			if ft, ok := c.forms.types.Get(ff.Type); ok {
				sf.Display = ft.Display(ff.Field, sf.Value)
			}
		}
		out = append(out, sf)
	}

	return out
}

// PrepareDelivery returns the connector, and the delivery of a submission,
// for the connection of a form with an id under a connector handle, as the
// form is now: the connection's settings checked and normalised, the
// fields that apply to the submission, and the attempt number. It is what a
// delivery job runs first. A connection that is gone from the form (or
// that is switched off) is an error matching [ErrConnectionGone], which a
// job skips; any other error is a failed delivery.
func (c *CMS) PrepareDelivery(form *content.Form, handle, id string, s *content.Submission, attempt int) (FormConnector, FormDelivery, error) {
	connection, ok := findConnection(form, handle, id)
	if !ok {
		return nil, FormDelivery{}, fmt.Errorf("%w: form %q has no %s connection with the id %q", ErrConnectionGone, form.Handle, handle, id)
	}
	if !connectionEnabled(connection) {
		return nil, FormDelivery{}, fmt.Errorf("%w: the %s connection %q of form %q is switched off", ErrConnectionGone, handle, id, form.Handle)
	}
	conn, ok := c.FormConnector(handle)
	if !ok {
		return nil, FormDelivery{}, fmt.Errorf("skriveri: form %q sends submissions to the connector %q, which is not registered: %s", form.Handle, handle, c.connectorHandles())
	}
	settings, err := c.FormConnectionSettings(form, conn, connection)
	if err != nil {
		return nil, FormDelivery{}, fmt.Errorf("skriveri: the %s connection %q of form %q has invalid settings: %w", handle, id, form.Handle, err)
	}

	return conn, FormDelivery{
		Form:       form.Clone(),
		Submission: s.Clone(),
		Settings:   settings,
		Fields:     c.submissionFields(form, s),
		Attempt:    attempt,

		ConnectionID: id,
	}, nil
}

// ErrConnectionGone is matched by the error [CMS.PrepareDelivery] returns
// for a connection that no longer exists on its form, or is switched off:
// a delivery to it is skipped, not retried.
var ErrConnectionGone = errors.New("skriveri: the connection is gone")

// deliverNow is the default dispatch: it delivers to the connection at
// once, in the calling goroutine, as the first attempt.
func (c *CMS) deliverNow(ctx context.Context, form *content.Form, handle, id string, s *content.Submission) error {
	conn, d, err := c.PrepareDelivery(form, handle, id, s, 1)
	if err != nil {
		return err
	}

	return conn.Deliver(ctx, d)
}
