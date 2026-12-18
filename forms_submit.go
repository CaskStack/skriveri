package skriveri

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/oklog/ulid/v2"
	"go.laravel.com/cache"
	"go.laravel.com/date"

	"github.com/caskstack/skriveri/content"
)

// The submit pipeline: what a visitor's submission to a form goes through.
// See SubmitForm for the steps in order.

// The codes of the errors the pipeline returns.
const (
	// CodeFormClosed is the code of a [FormRestrictedError] for a form
	// whose close date has passed.
	CodeFormClosed = "form_closed"
	// CodeFormLimitReached is the code of a [FormRestrictedError] for a
	// form that has taken as many submissions as it allows in the period.
	CodeFormLimitReached = "form_limit_reached"
	// CodeLoginRequired is the code of a [FormRestrictedError] for a form
	// that only signed-in visitors may submit.
	CodeLoginRequired = "login_required"
	// CodeFormDeliveryFailed is the code of a [FormDeliveryError].
	CodeFormDeliveryFailed = "form_delivery_failed"
)

// FormInput is what a visitor sent to a form, as the caller read it from
// the request.
type FormInput struct {
	// Data holds the values by field handle, in the shape each field
	// type's Normalize takes ([content.Form.FormData] reads them from an
	// HTML form's post). Keys that are no field of the form are refused.
	// The values of upload fields are not taken from here: a visitor's
	// files are in Files.
	Data map[string]any
	// Files holds the files by upload field handle.
	Files map[string][]FormFile
	// Honeypot is what the visitor put in the form's honeypot input: a
	// person leaves it empty, so any value marks the submission as spam.
	Honeypot string
	// Extra holds the other keys the request carried, such as a CAPTCHA's
	// response. The [SubmissionChecker]s read them; they are never stored.
	Extra map[string]string
	// Problems are what the caller found wrong while reading its input,
	// such as a value it could not parse. They are listed first in the
	// *content.ValidationError that fails the submission, with the
	// problems of its validation.
	Problems []content.FieldError
	// Authenticated says the visitor is signed in, which a form that
	// requires login needs.
	Authenticated bool
}

// FormRestrictedError reports a submission to a form that is not taking
// submissions: it is closed, it has reached its limit, or it needs a
// signed-in visitor. Its message is the form's own (closed_message or
// login_message), or a default. Its code is [CodeFormClosed],
// [CodeFormLimitReached], or [CodeLoginRequired].
type FormRestrictedError struct {
	// Form is the form's handle.
	Form string
	// Restriction is the code: one of [CodeFormClosed],
	// [CodeFormLimitReached], and [CodeLoginRequired].
	Restriction string
	// Text is the message to show visitors.
	Text string
}

// Code returns the restriction's code.
func (e *FormRestrictedError) Code() string { return e.Restriction }

// Message returns the message to show visitors.
func (e *FormRestrictedError) Message() string { return e.Text }

// Details names the form.
func (e *FormRestrictedError) Details() map[string]any { return map[string]any{"form": e.Form} }

// Error implements error.
func (e *FormRestrictedError) Error() string {
	return fmt.Sprintf("skriveri: form %q is restricted (%s): %s", e.Form, e.Restriction, e.Text)
}

// FormDeliveryError reports a submission to a form that keeps nothing
// (store: false) and could not be sent on, so it would have been lost.
// Its code is [CodeFormDeliveryFailed].
type FormDeliveryError struct {
	// Form is the form's handle.
	Form string
	// Reason says what is wrong: the form has no connection to send to,
	// or why each one failed.
	Reason string
	// Errors are what the connections failed with.
	Errors []error
}

// Code returns [CodeFormDeliveryFailed].
func (e *FormDeliveryError) Code() string { return CodeFormDeliveryFailed }

// Message says what failed, without the "skriveri:" prefix.
func (e *FormDeliveryError) Message() string {
	return fmt.Sprintf("the submission to form %q could not be sent on, and the form keeps no submissions, so it was not accepted: %s", e.Form, e.Reason)
}

// Details names the form and lists why each connection failed.
func (e *FormDeliveryError) Details() map[string]any {
	failures := make([]string, len(e.Errors))
	for i, err := range e.Errors {
		failures[i] = err.Error()
	}

	return map[string]any{"form": e.Form, "failures": failures}
}

// Error implements error.
func (e *FormDeliveryError) Error() string { return "skriveri: " + e.Message() }

// Unwrap returns the connections' errors.
func (e *FormDeliveryError) Unwrap() []error { return e.Errors }

// restriction returns why a form takes no submission now, or nil. A form's
// submissions are counted against its limit with [CMS.realSubmissions]; strict
// is for a submission being made, which counts for real near the limit.
func (c *CMS) restriction(ctx context.Context, form *content.Form, authenticated, strict bool) (*FormRestrictedError, error) {
	a := form.Access
	if a == nil {
		return nil, nil
	}
	now := clockNow(ctx)
	if a.CloseAt != nil && !now.Before(*a.CloseAt) {
		return &FormRestrictedError{Form: form.Handle, Restriction: CodeFormClosed, Text: cmpOr(a.ClosedMessage, "This form is closed.")}, nil
	}
	if a.RequireLogin && !authenticated {
		return &FormRestrictedError{Form: form.Handle, Restriction: CodeLoginRequired, Text: cmpOr(a.LoginMessage, "Sign in to use this form.")}, nil
	}
	if a.Limit > 0 {
		n, err := c.realSubmissions(ctx, form.Handle, limitPeriodStart(now, a.LimitPeriod), a.Limit, strict)
		if err != nil {
			return nil, err
		}
		if n >= a.Limit {
			return formFull(form), nil
		}
	}

	return nil, nil
}

// cmpOr returns a, or b when a is empty.
func cmpOr(a, b string) string {
	if a != "" {
		return a
	}

	return b
}

// limitPeriodStart returns when the period of a form's limit that now is
// in began, in now's location, or the zero time for a limit over all time.
func limitPeriodStart(now time.Time, period string) time.Time {
	switch period {
	case "day":
		return date.StartOfDay(now)
	case "week":
		return date.StartOfWeek(now)
	case "month":
		return date.FirstOfMonth(now)
	}

	return time.Time{}
}

// FormRestriction returns why a form takes no submissions now, as
// [CMS.SubmitForm] would refuse one: a *FormRestrictedError, or nil when
// the form is open. authenticated says the visitor is signed in. An
// unknown form is an error matching [storage.ErrNotFound]. An actor in ctx
// needs submit on the form's submissions.
func (c *CMS) FormRestriction(ctx context.Context, handle string, authenticated bool) (*FormRestrictedError, error) {
	form, err := c.findForm(ctx, handle)
	if err != nil {
		return nil, err
	}
	if err := c.allowSubmissions(ctx, content.ActionSubmit, handle); err != nil {
		return nil, err
	}

	return c.restriction(ctx, form, authenticated, false)
}

// spamVerdict says a submission was caught as spam.
type spamVerdict struct {
	reason string
	// keep says the submission is stored as spam, when the form stores.
	keep bool
}

// preparedSubmission is a submission that went through the pipeline's
// steps 1 to 6.
type preparedSubmission struct {
	form *content.Form
	// data holds the validated, normalised values. Upload fields hold a
	// placeholder for each file until the uploads are kept. It is nil for
	// a submission caught as spam whose data is not valid.
	data    map[string]any
	uploads []pendingUpload
	// spam is set when the submission was caught as spam.
	spam *spamVerdict
}

// prepareSubmission runs steps 1 to 6 of the pipeline, which have no side
// effects: it finds the form, authorizes, checks the restrictions, the
// honeypot, and the checkers, and validates. Spam is a verdict in the
// result, not an error, so that SubmitForm may keep it; a submission that
// is discarded, restricted, forbidden, or invalid is an error.
func (c *CMS) prepareSubmission(ctx context.Context, handle string, in FormInput) (*preparedSubmission, error) {
	form, err := c.findForm(ctx, handle) // 1
	if err != nil {
		return nil, err
	}
	if err := c.allowSubmissions(ctx, content.ActionSubmit, handle); err != nil { // 2
		return nil, err
	}
	if rerr, err := c.restriction(ctx, form, in.Authenticated, true); err != nil { // 3
		return nil, err
	} else if rerr != nil {
		return nil, rerr
	}
	p := &preparedSubmission{form: form}
	var checked []content.FieldError
	if hp := form.HoneypotName(); hp != "" && in.Honeypot != "" { // 4
		p.spam = &spamVerdict{reason: "honeypot", keep: form.SavesSpam()}
		if !p.spam.keep {
			return p, nil
		}
	} else {
		check := &SubmissionCheck{Form: form.Clone(), Data: content.CloneData(in.Data), Extra: cloneStrings(in.Extra)} // 5
		for _, h := range hooks[SubmissionChecker](c) {
			if err := h.CheckSubmission(ctx, check); err != nil {
				return nil, fmt.Errorf("skriveri: the extension %s failed checking a submission to form %q: %w", extensionName(h), handle, err)
			}
			if check.discarded != nil {
				return nil, &content.SpamError{Form: handle, Reason: *check.discarded}
			}
		}
		if check.spam != nil {
			p.spam = &spamVerdict{reason: *check.spam, keep: true}
		}
		checked = check.problems
	}
	data, uploads, err := c.validateSubmission(ctx, form, in, checked) // 6
	if err != nil {
		if p.spam != nil {
			// Spam is answered as a success, whatever it got wrong.
			return p, nil
		}
		return nil, err
	}
	p.data, p.uploads = data, uploads

	return p, nil
}

// validateSubmission is step 6: the files are checked, then the values.
// Every problem is returned at once as a *content.ValidationError.
func (c *CMS) validateSubmission(ctx context.Context, form *content.Form, in FormInput, checked []content.FieldError) (map[string]any, []pendingUpload, error) {
	data := content.CloneData(in.Data)
	if data == nil {
		data = map[string]any{}
	}
	uploads, uploadProblems, err := c.checkUploads(ctx, form, in, data)
	if err != nil {
		return nil, nil, err
	}
	errs := slices.Clone(in.Problems)
	errs = append(errs, checked...)
	errs = append(errs, uploadProblems...)
	has := func(field, rule string) bool {
		return slices.ContainsFunc(errs, func(fe content.FieldError) bool { return fe.Field == field && fe.Rule == rule })
	}
	clean, verr := form.Validate(c.forms.types, data)
	if verr != nil {
		var ve *content.ValidationError
		if !errors.As(verr, &ve) {
			return nil, nil, verr
		}
		for _, fe := range ve.Errors {
			if !has(fe.Field, fe.Rule) {
				errs = append(errs, fe)
			}
		}
	}
	today := clockNow(ctx)
	for _, ff := range form.Visible(c.forms.types, data) {
		if ff.Type != "date" || content.IsEmpty(data[ff.Handle]) {
			continue
		}
		if fe := content.CheckFormDateToday(ff.Field, data[ff.Handle], today); fe != nil && !has(ff.Handle, fe.Rule) {
			errs = append(errs, content.FieldError{Field: ff.Handle, Rule: fe.Rule, Message: fe.Message, Params: fe.Params})
		}
	}
	if len(errs) > 0 {
		return nil, nil, &content.ValidationError{Form: form.Handle, Errors: errs}
	}

	return clean, uploads, nil
}

// cloneStrings returns a copy of m.
func cloneStrings(m map[string]string) map[string]string {
	if m == nil {
		return nil
	}
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = v
	}

	return out
}

// ValidateSubmission runs the first six steps of [CMS.SubmitForm] and has
// no effect: it finds the form, asks for submit, checks the restrictions,
// the honeypot, and the checkers, and validates the values and files. It
// returns nil when SubmitForm would accept the submission (when the
// restrictions have not changed meanwhile), a *content.SpamError for one
// it would catch as spam, and otherwise the error SubmitForm would
// return. Files are checked but not stored.
func (c *CMS) ValidateSubmission(ctx context.Context, handle string, in FormInput) error {
	p, err := c.prepareSubmission(ctx, handle, in)
	if err != nil {
		return err
	}
	if p.spam != nil {
		return &content.SpamError{Form: handle, Reason: p.spam.reason}
	}

	return nil
}

// newSubmissionID returns a submission's ID: a ULID of the time on the
// application's clock, so submissions sort as their dates do.
func newSubmissionID(t time.Time) string {
	id, err := ulid.New(ulid.Timestamp(t), ulid.DefaultEntropy())
	if err != nil {
		return content.NewID()
	}

	return id.String()
}

// SubmitForm accepts a visitor's submission to a form. It is the one call
// the public route, the console, and an application's own code make. Its
// steps, in order:
//
//  1. Find the form: an unknown one is an error matching
//     [storage.ErrNotFound].
//  2. Ask the extensions' [Authorizer]s for submit on the form's
//     submissions, which the public site asks with no actor.
//  3. Check the restrictions: a *FormRestrictedError (form_closed,
//     form_limit_reached, login_required) with the form's message. The
//     limit counts the submissions made in its period (by the clock and
//     location of the application) that were submitted and are not fake.
//  4. Check the honeypot: when the visitor filled it, the submission is
//     spam. With honeypot_behavior: spam it is stored with the status
//     spam, not finalized; either way the call returns a
//     *content.SpamError, which callers answer as a success.
//  5. Run the [SubmissionChecker]s, which may fail fields, discard the
//     submission (a *content.SpamError, kept nowhere), or mark it spam
//     (stored as spam when the form stores, else discarded).
//  6. Validate with [content.Form.Validate], and check the files (count,
//     size, extension, and content): every problem is returned at once as
//     a *content.ValidationError naming the form. Values of fields whose
//     conditions are not met are neither required nor stored, a key that
//     is no field is refused, and [FormInput.Extra] is never stored.
//  7. Scope the site: the submission is in the site the context works in.
//  8. Keep the files temporarily.
//  9. Save the submission, when the form stores, claimed as
//     [CMS.RedeliverSubmission] claims it, so neither a redelivery nor a
//     change of status can take it until it is finalized or its progress
//     is saved. When the claim cannot be taken (the cache does not
//     answer), it is saved without being dispatched, and reported with
//     what to run once the cache answers.
//  10. Finalize: the files of fields that say store: true become assets,
//     each enabled connection whose conditions the submission meets is
//     dispatched, the submission's FinalizedAt is set and saved, and the
//     [SubmissionListener]s run.
//
// A submission is accepted when it is kept somewhere. With store: true, a
// connection that cannot be dispatched, or a listener that fails, is
// logged and listed by [CMS.Problems] (the last ten), and the visitor sees
// success. With store: false, a submission that no connection could take
// fails the call with a *FormDeliveryError, which is also the case for a
// form that has no enabled connection at all. A submission that is
// restricted, forbidden, invalid, or spam is not counted and sends
// nothing.
//
// The submission returned is the one as it was stored, with the upload
// values in Data as they are kept; it has an ID even when the form keeps
// nothing.
func (c *CMS) SubmitForm(ctx context.Context, handle string, in FormInput) (*content.Submission, error) {
	p, err := c.prepareSubmission(ctx, handle, in)
	if err != nil {
		return nil, err
	}
	form := p.form
	now := clockNow(ctx)
	if p.spam != nil {
		return nil, c.keepSpam(ctx, p, now)
	}
	site, err := c.scopeSite(ctx, "") // 7
	if err != nil {
		return nil, err
	}
	sub := &content.Submission{
		ID:        newSubmissionID(now),
		Form:      handle,
		Site:      site,
		Status:    content.SubmissionSubmitted,
		CreatedAt: now.UTC().Truncate(time.Second),
		Data:      p.data,
	}
	if err := c.keepUploads(ctx, p, sub); err != nil { // 8
		return nil, err
	}
	release := func() {}
	if form.Stores() { // 9
		// The submission is claimed before it is saved, so a redelivery
		// or a change of status cannot take it while it is first
		// dispatched, which would send its connections twice.
		unlock, err := c.lockSubmission(ctx, handle, sub.ID)
		if err != nil {
			return c.keepUndispatched(ctx, form, sub, now, err)
		}
		release = sync.OnceFunc(unlock)
		defer release()
		if err := c.saveSubmission(ctx, form, sub, now); err != nil {
			c.discardUploads(context.WithoutCancel(ctx), sub)
			return nil, err
		}
	}
	out := c.dispatchConnections(ctx, form, sub) // 10
	if !form.Stores() {
		if ferr := out.failure(form.Handle); ferr != nil {
			c.discardUploads(ctx, sub)
			return nil, ferr
		}
	}
	if form.Stores() && len(out.errs) > 0 {
		// The submission is kept, and not finalized: RedeliverSubmission
		// dispatches the connections that failed again, and finalizes it
		// then.
		c.keepProgress(ctx, form, sub)
		return sub.Clone(), nil
	}
	c.markFinalized(ctx, form, sub)
	// The listeners run without the claim, so one may change the
	// submission (mark it as spam, say).
	release()
	c.runListeners(ctx, form, sub)

	return sub.Clone(), nil
}

// keepUndispatched stores a submission that could not be claimed for its
// first dispatch (the cache that holds the claims did not answer), without
// dispatching it: it is kept, not finalized, and reported, and
// RedeliverSubmission dispatches it once the claim can be taken. Sending it
// unclaimed could deliver it twice. Once it is stored (which admits it
// under the form's limit), the files of fields that say store: true are
// moved into the assets, as a dispatch moves them, and their paths saved,
// so the files are kept however late it is redelivered. Moving them needs
// no claim: a redelivery cannot take the claim either while the cache does
// not answer. Files that cannot be moved are recorded and stay on the
// uploads disk, which the prune leaves alone while the submission is not
// finalized, and the redelivery moves them.
func (c *CMS) keepUndispatched(ctx context.Context, form *content.Form, sub *content.Submission, now time.Time, claim error) (*content.Submission, error) {
	if err := c.saveSubmission(ctx, form, sub, now); err != nil {
		c.discardUploads(context.WithoutCancel(ctx), sub)
		return nil, err
	}
	if len(c.formUploadFields(form)) > 0 {
		values, err := c.forms.uploads.finalize(ctx, form, sub)
		if serr := c.setUploadValues(form, sub, values); err == nil {
			err = serr
		}
		if err != nil {
			c.formFailedDetail(ctx, form.Handle, fmt.Sprintf("the files uploaded with submission %s to form %q could not be moved to the assets; they stay on the uploads disk, and redelivering it moves them", sub.ID, form.Handle), err)
		}
		if len(values) > 0 {
			repo, err := c.SubmissionStore()
			if err == nil {
				err = repo.Save(ctx, sub)
			}
			if err != nil {
				c.formFailed(ctx, form.Handle, fmt.Sprintf("submission %s to form %q could not be saved with the paths of the files moved to the assets, so a redelivery copies them again: %v", sub.ID, form.Handle, err))
			}
		}
	}
	c.formFailedDetail(ctx, form.Handle, fmt.Sprintf("submission %s to form %q was kept without dispatching its connections (run skriveri:submission:redeliver %s %s once the cache answers), because it could not be claimed for delivery", sub.ID, form.Handle, form.Handle, sub.ID), claim)

	return sub.Clone(), nil
}

// keepSpam stores a submission caught as spam, when it is to be kept, and
// returns the *content.SpamError that says so.
func (c *CMS) keepSpam(ctx context.Context, p *preparedSubmission, now time.Time) error {
	serr := &content.SpamError{Form: p.form.Handle, Reason: p.spam.reason}
	if !p.spam.keep || !p.form.Stores() || p.data == nil {
		return serr
	}
	for _, u := range p.uploads {
		// Spam keeps no files.
		delete(p.data, u.Field.Handle)
	}
	site, err := c.scopeSite(ctx, "")
	if err != nil {
		c.formFailed(ctx, p.form.Handle, fmt.Sprintf("a submission to form %q caught as spam (%s) was not kept: %v", p.form.Handle, p.spam.reason, err))
		return serr
	}
	sub := &content.Submission{
		ID:        newSubmissionID(now),
		Form:      p.form.Handle,
		Site:      site,
		Status:    content.SubmissionSpam,
		CreatedAt: now.UTC().Truncate(time.Second),
		Data:      p.data,
	}
	repo, err := c.SubmissionStore()
	if err == nil {
		err = repo.Save(ctx, sub)
	}
	if err != nil {
		c.formFailed(ctx, p.form.Handle, fmt.Sprintf("a submission to form %q caught as spam (%s) was not kept: %v", p.form.Handle, p.spam.reason, err))
		return serr
	}
	serr.Submission = sub

	return serr
}

// keepUploads is step 8: it has the uploads seam keep the files and puts
// the values it returns in the submission's data.
func (c *CMS) keepUploads(ctx context.Context, p *preparedSubmission, sub *content.Submission) error {
	for _, u := range p.uploads {
		// Placeholders were for validation only.
		delete(sub.Data, u.Field.Handle)
	}
	if len(p.uploads) == 0 {
		return nil
	}
	kept, err := c.forms.uploads.keep(ctx, p.form, sub.ID, p.uploads)
	if err != nil {
		return err
	}
	if err := c.setUploadValues(p.form, sub, kept); err != nil {
		_ = c.forms.uploads.discard(ctx, p.form.Handle, sub.ID)
		return err
	}

	return nil
}

// setUploadValues puts the values the uploads seam made in a submission's
// data, after the field's type has checked them.
func (c *CMS) setUploadValues(form *content.Form, sub *content.Submission, values map[string][]map[string]any) error {
	fields := c.formUploadFields(form)
	for _, handle := range sortedKeys(values) {
		ff, ok := fields[handle]
		if !ok {
			return fmt.Errorf("skriveri: the uploads of form %q returned files for %q, which is no upload field of the form", form.Handle, handle)
		}
		if len(values[handle]) == 0 {
			continue
		}
		ft, _ := c.forms.types.Get(ff.Type)
		list := make([]any, len(values[handle]))
		for i, v := range values[handle] {
			list[i] = v
		}
		norm, err := ft.Normalize(ff.Field, list)
		if err != nil {
			return fmt.Errorf("skriveri: the uploads of form %q returned a value for %q that its field refuses: %w", form.Handle, handle, err)
		}
		sub.Data[handle] = norm
	}

	return nil
}

// discardUploads deletes the temporary files of a submission that was not
// accepted.
func (c *CMS) discardUploads(ctx context.Context, sub *content.Submission) {
	if err := c.forms.uploads.discard(ctx, sub.Form, sub.ID); err != nil {
		c.formFailed(ctx, sub.Form, fmt.Sprintf("the files uploaded with submission %s to form %q could not be deleted: %v", sub.ID, sub.Form, err))
	}
}

// dispatchOutcome counts what happened to a submission's connections.
type dispatchOutcome struct {
	// enabled is how many connections the form has that are on.
	enabled int
	// due is how many of those the submission's values meet the
	// conditions of.
	due int
	// sent is how many were dispatched.
	sent int
	// errs are why the others were not.
	errs []error
}

// failure returns the error of a submission that no connection took, or
// nil when it was sent on, or no condition routed it anywhere.
func (o dispatchOutcome) failure(form string) *FormDeliveryError {
	switch {
	case o.enabled == 0:
		return &FormDeliveryError{Form: form, Reason: "the form has no enabled connection to send submissions to: add one, or set store: true to keep them"}
	case len(o.errs) > 0 && o.sent == 0:
		return &FormDeliveryError{Form: form, Reason: fmt.Sprintf("none of its %d connection%s could be dispatched: %v", max(o.due, 1), plural(max(o.due, 1), "", "s"), errors.Join(o.errs...)), Errors: o.errs}
	}

	return nil
}

// dispatchConnections is the first half of step 10: the files of fields
// that store become assets, and every enabled connection whose conditions
// the submission meets is dispatched, in the order of the connectors'
// handles, then of the connections. A failure is recorded for Problems and
// does not stop the others. A connection dispatched is added to
// sub.Dispatched, and one already there is not dispatched again, so a
// submission dispatched a second time sends only what failed the first. A
// file that cannot be moved to the assets fails the dispatch before any
// connection is sent, so no delivery goes without its files; the paths of
// the fields whose files were moved are kept all the same, so a second
// dispatch does not copy them again.
func (c *CMS) dispatchConnections(ctx context.Context, form *content.Form, sub *content.Submission) dispatchOutcome {
	var out dispatchOutcome
	if len(c.formUploadFields(form)) > 0 {
		values, err := c.forms.uploads.finalize(ctx, form, sub)
		if serr := c.setUploadValues(form, sub, values); err == nil {
			err = serr
		}
		if err != nil {
			c.formFailedDetail(ctx, form.Handle, fmt.Sprintf("the files uploaded with submission %s to form %q could not be moved to the assets", sub.ID, form.Handle), err)
			out.errs = append(out.errs, fmt.Errorf("the files of the submission could not be moved to the assets: %w", err))
			return out
		}
	}
	dispatch := c.forms.dispatch
	if dispatch == nil {
		dispatch = c.deliverNow
	}
	for _, handle := range sortedKeys(form.Connections) {
		for i, connection := range form.Connections[handle] {
			if !connectionEnabled(connection) {
				continue
			}
			out.enabled++
			where := connectionWhere(handle, i, connection)
			cond, err := content.ConnectionConditions(connection)
			if err == nil && !cond.Met(sub.Data) {
				continue
			}
			out.due++
			id, _ := connection["id"].(string)
			if id != "" && slices.Contains(sub.Dispatched, id) {
				out.sent++
				continue
			}
			if err == nil {
				err = dispatch(ctx, form, handle, id, sub.Clone())
			}
			if err != nil {
				out.errs = append(out.errs, fmt.Errorf("%s: %w", where, err))
				c.formFailedDetail(ctx, form.Handle, fmt.Sprintf("submission %s to form %q was received, but its %s could not be dispatched", sub.ID, form.Handle, where), err)
				continue
			}
			out.sent++
			if id != "" {
				sub.Dispatched = append(sub.Dispatched, id)
			}
		}
	}

	return out
}

// keepProgress saves a stored submission that is not finalized, with the
// connections dispatched so far and the paths of the files moved to the
// assets, so that dispatching it again repeats neither.
func (c *CMS) keepProgress(ctx context.Context, form *content.Form, sub *content.Submission) {
	if !form.Stores() {
		return
	}
	repo, err := c.SubmissionStore()
	if err == nil {
		err = repo.Save(ctx, sub)
	}
	if err != nil {
		c.formFailed(ctx, form.Handle, fmt.Sprintf("submission %s to form %q could not be saved with the connections dispatched so far, so a redelivery may send them again: %v", sub.ID, form.Handle, err))
	}
}

// markFinalized is the second half of step 10: it sets the submission's
// FinalizedAt and, when the form stores, saves it.
func (c *CMS) markFinalized(ctx context.Context, form *content.Form, sub *content.Submission) {
	t := clockNow(ctx).UTC().Truncate(time.Second)
	sub.FinalizedAt = &t
	if !form.Stores() {
		return
	}
	repo, err := c.SubmissionStore()
	if err == nil {
		err = repo.Save(ctx, sub)
	}
	if err != nil {
		c.formFailed(ctx, form.Handle, fmt.Sprintf("submission %s to form %q was dispatched, but could not be marked as finalized: %v", sub.ID, form.Handle, err))
	}
}

// runListeners runs the [SubmissionListener]s. An error is recorded, not
// returned: the submission is accepted.
func (c *CMS) runListeners(ctx context.Context, form *content.Form, sub *content.Submission) {
	for _, h := range hooks[SubmissionListener](c) {
		if err := h.FormSubmitted(ctx, form.Clone(), sub.Clone()); err != nil {
			c.formFailedDetail(ctx, form.Handle, fmt.Sprintf("submission %s to form %q was received, but the extension %s failed handling it", sub.ID, form.Handle, extensionName(h)), err)
		}
	}
}

// finalizeSubmission runs step 10 for a submission that is already stored:
// the dispatch, the finalization, and the listeners. It is what marking a
// submission as not spam runs for one that was never finalized, and what
// [CMS.RedeliverSubmission] runs again. A connection that could not be
// dispatched leaves the submission not finalized, with its listeners
// waiting, and is returned as a *FormDeliveryError; the connections that
// were dispatched are kept on the submission, so the next run sends only the
// others. The submission is claimed first, and read again, so two calls at
// once cannot both dispatch it: the one that comes second finds it
// finalized, or being delivered, and returns a *FormDeliveryError. On
// success sub is the submission as it was stored.
func (c *CMS) finalizeSubmission(ctx context.Context, form *content.Form, sub *content.Submission) error {
	release := func() {}
	if form.Stores() {
		unlock, err := c.lockSubmission(ctx, form.Handle, sub.ID)
		if err != nil {
			return err
		}
		release = sync.OnceFunc(unlock)
		defer release()
		repo, err := c.SubmissionStore()
		if err != nil {
			return err
		}
		fresh, err := repo.Find(ctx, sub.Form, sub.ID)
		if err != nil {
			return err
		}
		*sub = *fresh
	}
	if err := c.deliverClaimed(ctx, form, sub); err != nil {
		return err
	}
	release()
	c.runListeners(ctx, form, sub)

	return nil
}

// deliverClaimed dispatches a submission the caller has claimed, and read
// under the claim, and finalizes it when every connection was dispatched.
// It refuses one that is spam or finalized. The caller runs the listeners
// once it succeeds.
func (c *CMS) deliverClaimed(ctx context.Context, form *content.Form, sub *content.Submission) error {
	switch {
	case sub.Spam():
		return &FormDeliveryError{Form: form.Handle, Reason: fmt.Sprintf("submission %s is marked as spam, so it is not delivered: mark it as not spam first", sub.ID)}
	case sub.FinalizedAt != nil:
		return &FormDeliveryError{Form: form.Handle, Reason: fmt.Sprintf("submission %s was already delivered, at %s", sub.ID, sub.FinalizedAt.Format(time.RFC3339))}
	}
	out := c.dispatchConnections(ctx, form, sub)
	if len(out.errs) > 0 {
		c.keepProgress(ctx, form, sub)
		return &FormDeliveryError{Form: form.Handle, Reason: fmt.Sprintf("%d of its %d connection%s could not be dispatched: %v", len(out.errs), max(out.due, 1), plural(max(out.due, 1), "", "s"), errors.Join(out.errs...)), Errors: out.errs}
	}
	c.markFinalized(ctx, form, sub)

	return nil
}

// deliveryLockTTL is how long a submission's claim lasts in the cache when
// its holder never releases it (a process that died mid-delivery).
const deliveryLockTTL = 15 * time.Minute

// lockSubmission claims a stored submission for delivery, and returns what
// releases the claim. It fails at once, with a *FormDeliveryError, when
// another call holds it. The claim is in this process, and in the
// application's cache when ctx carries it, so another process of the
// application is held off too (use a cache store the processes share).
func (c *CMS) lockSubmission(ctx context.Context, form, id string) (func(), error) {
	busy := &FormDeliveryError{Form: form, Reason: fmt.Sprintf("submission %s is being delivered by another call: try again once it is done", id)}
	c.forms.mu.Lock()
	if _, held := c.forms.delivering[id]; held {
		c.forms.mu.Unlock()
		return nil, busy
	}
	if c.forms.delivering == nil {
		c.forms.delivering = map[string]struct{}{}
	}
	c.forms.delivering[id] = struct{}{}
	c.forms.mu.Unlock()
	release := func() {
		c.forms.mu.Lock()
		delete(c.forms.delivering, id)
		c.forms.mu.Unlock()
	}
	var lock *cache.AtomicLock
	acquired, answered := true, false
	err := withCache(func() error {
		lock = cache.Lock("skriveri:forms:deliver:"+id, deliveryLockTTL)
		var err error
		acquired, err = lock.Acquire(ctx)
		answered = true

		return err
	})
	switch {
	case err != nil && !answered:
		// No cache in ctx: this process's claim is all there is.
		return release, nil
	case err != nil:
		release()
		return nil, fmt.Errorf("skriveri: claiming submission %s of form %q for delivery: %w", id, form, err)
	case !acquired:
		release()
		return nil, busy
	}

	return func() {
		_ = withCache(func() error {
			_, err := lock.Release(context.WithoutCancel(ctx))

			return err
		})
		release()
	}, nil
}

// logFormFailure logs a failure that did not fail its call.
func logFormFailure(ctx context.Context, msg, form string) {
	slog.ErrorContext(ctx, msg, "form", form)
}
