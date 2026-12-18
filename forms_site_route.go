package skriveri

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"mime"
	"net/http"
	"net/url"
	"reflect"
	"strconv"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/middleware"
	"go.laravel.com/routing"
	"go.laravel.com/validation"
	"go.laravel.com/web"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// The route that takes a visitor's submission to a form, the middleware
// that sizes its request limits, and the one that lets a page's view
// functions reach the request. See SubmitForm for what happens to a
// submission, and docs/rendering.md for what the visitor sees.

const (
	// formsRoute is the name of the submit route.
	formsRoute = "skriveri.forms.submit"
	// formsRateLimitBucket names the throttle bucket of the submit route,
	// so its count is its own.
	formsRateLimitBucket = "skriveri-forms"

	// formBodyBase is what a form's request body may hold beyond its
	// fields' answers: the token, the honeypot, and the encoding.
	formBodyBase = 16 << 10
	// formBodyMax caps the body limit of any form at the framework's own
	// default, whatever its fields could hold.
	formBodyMax = 2 << 20
	// formBytesPerChar is the most bytes one character of an answer takes
	// in a body: percent-encoded UTF-8 takes nine, JSON escapes twelve.
	formBytesPerChar = 12
	// formOtherFieldBytes is what a field that takes no free text may
	// take in a body.
	formOtherFieldBytes = 2 << 10
	// formPartOverhead is what a multipart file part takes beyond its
	// file: its boundary and headers.
	formPartOverhead = 4 << 10
)

// registerFormsSite installs the public side of forms: the view functions,
// and, when forms are on, the submit route and the middleware it needs.
func (c *CMS) registerFormsSite(app *laravel.Registrar) {
	app.ViewFuncs(c.formViewFuncs)
	if !c.cfg.FormsEnabled {
		return
	}
	app.Middleware(func(m *laravel.Middleware) {
		// The limits are set before anything reads the body, which the
		// CSRF middleware does.
		m.Web.Prepend(formLimits{cms: c})
		// The request reaches view functions after the session starts.
		m.Web.Append(formRequestContext{})
	})
	app.Web(func(route *routing.Router, _ *config.Config) {
		r := route.Post(c.cfg.FormsPath+"/{form}", c.submitForm).Name(formsRoute)
		if c.cfg.FormsRateLimit > 0 {
			r.Middleware(middleware.ThrottlePerMinute(c.cfg.FormsRateLimit).WithBucket(formsRateLimitBucket))
		}
	})
}

// formViewFuncs returns the view functions of forms:
//
//	{{template "skriveri::form" (skriveriForm "contact")}}
//	{{with .Entry.Form "form"}}{{template "skriveri::form" .}}{{end}}
//	{{range skriveriSubmissions "guestbook" 10}}<p>{{.Get "message"}}</p>{{end}}
//
// skriveriForm returns the form as a *[SiteForm], with the success message,
// errors, and old input of the last submission to it, or nil, so {{with}}
// draws nothing, for an empty value. skriveriSubmissions
// returns the newest submitted submissions, not those marked as spam, as
// []*[SiteSubmission]; it publishes what visitors typed, so use it only for
// a form whose answers are meant to be public, such as a guestbook. Both
// read through the render's context.
func (c *CMS) formViewFuncs(ctx context.Context) template.FuncMap {
	return template.FuncMap{
		"skriveriForm": func(handle any) (*SiteForm, error) {
			// An empty value, such as a form field the entry leaves
			// empty, names no form: nil, so {{with}} draws nothing. A
			// handle that names no form is an error, so a typo shows up
			// in tests; a form field uses .Entry.Form, which draws nothing
			// for a form that was deleted.
			switch h := handle.(type) {
			case nil:
				return nil, nil
			case string:
				if h == "" {
					return nil, nil
				}
				return c.siteForm(ctx, h)
			default:
				return nil, fmt.Errorf("skriveri: skriveriForm takes a form handle, such as \"contact\"; got %T", handle)
			}
		},
		"skriveriSubmissions": func(handle string, limit ...int) ([]*SiteSubmission, error) {
			n := 0
			if len(limit) > 0 {
				n = limit[0]
			}

			return c.siteSubmissions(ctx, handle, n)
		},
	}
}

// formRequestContext puts the request in the context of the request, where
// view functions find it, since the render's context is all they get.
type formRequestContext struct{}

// Handle implements web.Middleware.
func (formRequestContext) Handle(r *web.Request, next web.Next) *web.Response {
	fr := &formRequest{}
	r = r.WithContext(context.WithValue(r.Context(), formRequestKey{}, fr))
	fr.r = r

	return next(r)
}

// formLimits sizes the request limits of the submit route to its form: a
// form's body may hold what its fields take, and files only when it has
// upload fields, as many and as large as they allow. Limits can only be
// set per route or per request, and a route cannot know the forms there
// will be, so this runs before the body is read, for the submit route only.
type formLimits struct{ cms *CMS }

// Handle implements web.Middleware.
func (m formLimits) Handle(r *web.Request, next web.Next) *web.Response {
	if r.Method == http.MethodPost && r.RouteIs(formsRoute) {
		if form, err := m.cms.findForm(r, r.PathValue("form")); err == nil {
			r.SetLimits(m.cms.formRequestLimits(form, r.Limits()))
		}
	}

	return next(r)
}

// formRequestLimits returns the limits for a request to a form, changing
// only the sizes of base.
func (c *CMS) formRequestLimits(form *content.Form, base web.Limits) web.Limits {
	body := int64(formBodyBase)
	var files int
	var fileBytes int64
	for _, ff := range form.InputFields(c.forms.types) {
		switch ff.Type {
		case uploadFieldType:
			n := int64(1)
			if v, ok := intOf(ff.Config["max_files"]); ok && v > 0 {
				n = v
			}
			size := c.cfg.FormsUploadMaxSize
			if v, ok := intOf(ff.Config["max_size"]); ok && v > 0 {
				size = min(size, v)
			}
			files += int(n)
			fileBytes += n * (size + formPartOverhead)
		case "text", "textarea", "name", "email", "url", "phone":
			chars := int64(10000)
			if v, ok := intOf(ff.Config["max_length"]); ok && v > 0 {
				// A configured max_length may exceed the default. Clamp it before
				// multiplying, so a huge value cannot overflow body.
				chars = min(v, formBodyMax/formBytesPerChar)
			}
			body = min(body+chars*formBytesPerChar, formBodyMax)
		default:
			body = min(body+formOtherFieldBytes, formBodyMax)
		}
	}
	body = min(body, formBodyMax)
	limits := base
	limits.Body = body
	limits.Files = files
	limits.Uploads = body + fileBytes + formPartOverhead

	return limits
}

// --- the route ---

// post is what a request carried, read as the kind of body it was.
type post struct {
	// values holds what an HTML form posted (URL-encoded or multipart),
	// every value under each name, without the "[]" a name may end in.
	values map[string][]string
	// typed holds what a JSON body carried, as it was written.
	typed map[string]any
	// files holds the files of a multipart body, by field handle.
	files map[string][]*web.Upload
	json  bool
}

// submitForm answers POST {forms path}/{form}.
func (c *CMS) submitForm(r *web.Request) *web.Response {
	handle := r.PathValue("form")
	form, err := c.findForm(r, handle)
	if errors.Is(err, storage.ErrNotFound) {
		return formFailure(r, http.StatusNotFound, "form_not_found", formNotFoundMessage)
	}
	if err != nil {
		return web.Fail(err)
	}
	p, res := readPost(r, c.uploadHandles(form))
	if res != nil {
		return res
	}
	in := c.formInput(r, form, p)
	_, err = c.SubmitForm(r, handle, in)
	var (
		verr   *content.ValidationError
		rerr   *FormRestrictedError
		spam   *content.SpamError
		ferr   *ForbiddenError
		derr   *FormDeliveryError
		wanted = r.ExpectsJSON()
	)
	switch {
	case err == nil, errors.As(err, &spam):
		// A submission caught as spam is answered as a success.
		return c.accepted(r, form)
	case errors.As(err, &verr):
		return c.invalid(r, form, verr, p, wanted)
	case errors.As(err, &rerr):
		return restricted(r, form, rerr)
	case errors.As(err, &ferr):
		return formFailure(r, http.StatusForbidden, content.CodeForbidden, formForbiddenMessage)
	case errors.As(err, &derr):
		return formFailure(r, http.StatusServiceUnavailable, derr.Code(), formDeliveryMessage)
	case errors.Is(err, storage.ErrNotFound):
		return formFailure(r, http.StatusNotFound, "form_not_found", formNotFoundMessage)
	}

	return web.Fail(err)
}

// formFailure answers a request that failed with a status: JSON
// {message, code} to a client that expects JSON, and the framework's error
// page otherwise.
func formFailure(r *web.Request, status int, code, message string) *web.Response {
	if r.ExpectsJSON() {
		return web.JSON(map[string]any{"message": message, "code": code}).WithStatus(status)
	}

	return web.Abortf(status, "%s", message)
}

// accepted answers a submission that was taken, or caught as spam: 201
// {message} to a client that expects JSON, and otherwise a redirect to the
// form's own redirect or back to the page, flashing the success message.
func (c *CMS) accepted(r *web.Request, form *content.Form) *web.Response {
	message := form.SuccessMessage()
	if r.ExpectsJSON() {
		return web.JSON(map[string]any{"message": message}).WithStatus(http.StatusCreated)
	}
	if r.HasSession() {
		r.Session().Flash(formSuccessKey+form.Handle, message)
	}
	if localPath(form.Redirect) {
		return web.Redirect(form.Redirect)
	}

	return web.Redirect(backLocation(r, form.Handle))
}

// invalid answers a submission with problems: 422 {message, errors} to a
// client that expects JSON, and otherwise a redirect back with the errors
// in the form's error bag and what the visitor typed.
func (c *CMS) invalid(r *web.Request, form *content.Form, verr *content.ValidationError, p post, wanted bool) *web.Response {
	fields := map[string]content.FormField{}
	for _, ff := range form.AllFields() {
		fields[ff.Handle] = ff
	}
	var errs validation.Errors
	var messages []string
	for _, fe := range verr.Errors {
		msg := formMessage(fe, fields[fe.Field])
		errs.Add(cmpOr(fe.Field, formErrorKey), msg)
		messages = append(messages, msg)
	}
	if wanted {
		out := map[string][]string{}
		for field, msgs := range errs.All() {
			out[field] = msgs
		}

		return web.JSON(map[string]any{"message": formProblemsMessage(messages), "errors": out}).WithStatus(http.StatusUnprocessableEntity)
	}
	if !r.HasSession() {
		// Without a session the errors cannot reach the next page.
		return web.Fail(&web.InputError{Fields: errs, Bag: formBagPrefix + form.Handle})
	}
	r.Session().FlashErrors(formBagPrefix+form.Handle, errs)
	if old := c.oldInput(form, p); len(old) > 0 {
		r.Session().Flash(formInputKey+form.Handle, old)
	}

	return web.Redirect(backLocation(r, form.Handle))
}

// restricted answers a submission to a form that takes none now: 403
// {message, code} to a client that expects JSON, and otherwise a redirect
// back with the message as an error of the form.
func restricted(r *web.Request, form *content.Form, rerr *FormRestrictedError) *web.Response {
	if r.ExpectsJSON() || !r.HasSession() {
		return formFailure(r, http.StatusForbidden, rerr.Code(), rerr.Message())
	}
	var errs validation.Errors
	errs.Add(formErrorKey, rerr.Message())
	r.Session().FlashErrors(formBagPrefix+form.Handle, errs)

	return web.Redirect(backLocation(r, form.Handle))
}

// oldInput returns what the visitor typed into the form's fields, to show
// again: not files, the honeypot, or anything that is no field.
func (c *CMS) oldInput(form *content.Form, p post) map[string][]string {
	if p.json {
		return nil
	}
	old := map[string][]string{}
	for _, ff := range form.InputFields(c.forms.types) {
		if ff.Type == uploadFieldType {
			continue
		}
		if v := p.values[ff.Handle]; len(v) > 0 {
			old[ff.Handle] = v
		}
	}

	return old
}

// --- reading the request ---

// uploadHandles returns the handles of the form's upload fields.
func (c *CMS) uploadHandles(form *content.Form) []string {
	var out []string
	for _, ff := range form.AllFields() {
		if ff.Type == uploadFieldType {
			out = append(out, ff.Handle)
		}
	}

	return out
}

// readPost reads the request's body by its content type.
func readPost(r *web.Request, uploads []string) (post, *web.Response) {
	mediaType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	switch {
	case mediaType == "application/json" || strings.HasSuffix(mediaType, "+json"):
		typed, err := r.JSON[map[string]any]()
		if err != nil {
			return post{}, web.Fail(err)
		}

		return post{typed: typed, json: true}, nil
	case mediaType == "application/x-www-form-urlencoded":
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			return post{}, web.Fail(err)
		}
		query, err := url.ParseQuery(string(raw))
		if err != nil {
			return post{}, web.Abortf(http.StatusBadRequest, "The form could not be read.")
		}
		values := map[string][]string{}
		for k, v := range query {
			key := strings.TrimSuffix(k, "[]")
			values[key] = append(values[key], v...)
		}

		return post{values: values}, nil
	case mediaType == "multipart/form-data":
		fields, err := r.Bind[map[string]any]()
		if err != nil {
			return post{}, web.Fail(err)
		}
		values := map[string][]string{}
		for k, v := range fields {
			key := strings.TrimSuffix(k, "[]")
			values[key] = append(values[key], scalarStrings(v)...)
		}

		return post{values: values, files: bindUploads(r, uploads)}, nil
	case r.ContentLength == 0 || mediaType == "":
		return post{values: map[string][]string{}}, nil
	}

	return post{}, formFailure(r, http.StatusUnsupportedMediaType, "unsupported_media_type", "This form takes JSON, URL-encoded, or multipart bodies.")
}

// scalarStrings returns the text of a posted value: a string, or the
// strings of a list. Anything else (a file, a nested object) is no value.
func scalarStrings(v any) []string {
	switch x := v.(type) {
	case string:
		return []string{x}
	case []any:
		var out []string
		for _, it := range x {
			if s, ok := it.(string); ok {
				out = append(out, s)
			}
		}

		return out
	}

	return nil
}

// bindUploads returns the files posted under the upload fields' handles.
func bindUploads(r *web.Request, handles []string) map[string][]*web.Upload {
	if len(handles) == 0 {
		return nil
	}
	fields := make([]reflect.StructField, len(handles))
	for i, h := range handles {
		fields[i] = reflect.StructField{
			Name: "F" + strconv.Itoa(i),
			Type: reflect.TypeFor[[]*web.Upload](),
			Tag:  reflect.StructTag(`json:"` + h + `"`),
		}
	}
	dst := reflect.New(reflect.StructOf(fields))
	// A visitor who sent text where a file belongs fails the binding of
	// that field only; the files that were read stay.
	_ = r.BindInto(dst.Interface())
	out := map[string][]*web.Upload{}
	for i, h := range handles {
		for _, u := range dst.Elem().Field(i).Interface().([]*web.Upload) {
			if u != nil && (u.Name != "" || u.Size > 0) {
				out[h] = append(out[h], u)
			}
		}
	}

	return out
}

// formInput turns what the request carried into the pipeline's input.
func (c *CMS) formInput(r *web.Request, form *content.Form, p post) FormInput {
	in := FormInput{Authenticated: auth.ID(r) != "", Extra: map[string]string{}}
	honeypot := form.HoneypotName()
	input := map[string]content.FormField{}
	for _, ff := range form.InputFields(c.forms.types) {
		input[ff.Handle] = ff
	}
	isReserved := func(k string) bool { return k == "_token" || k == "_form" }
	if p.json {
		in.Data = map[string]any{}
		for k, v := range p.typed {
			ff, isField := input[k]
			switch {
			case isReserved(k):
			case honeypot != "" && k == honeypot:
				in.Honeypot = jsonText(v)
			case isField && ff.Type == uploadFieldType:
			case isField:
				in.Data[k] = v
			default:
				in.Extra[k] = jsonText(v)
			}
		}

		return in
	}
	for k, v := range p.values {
		if _, isField := input[k]; isField || isReserved(k) || len(v) == 0 {
			continue
		}
		if honeypot != "" && k == honeypot {
			in.Honeypot = v[0]
			continue
		}
		in.Extra[k] = v[0]
	}
	in.Data = form.FormData(c.forms.types, p.values)
	if len(p.files) > 0 {
		in.Files = map[string][]FormFile{}
		for h, list := range p.files {
			for _, u := range list {
				in.Files[h] = append(in.Files[h], FormFile{
					Name: u.Name,
					Size: u.Size,
					Open: func() (io.ReadCloser, error) { return u.Open() },
				})
			}
		}
	}

	return in
}

// jsonText returns a JSON value as text: a string as it is, anything else
// as its JSON.
func jsonText(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return ""
	}

	return string(raw)
}

// --- where to send the visitor ---

// localPath reports whether p is a path on this site: it starts with one
// slash, and has no scheme, host, backslash, or control character. A
// redirect is only ever to such a path.
func localPath(p string) bool {
	if !strings.HasPrefix(p, "/") || strings.HasPrefix(p, "//") || strings.Contains(p, `\`) {
		return false
	}
	for _, r := range p {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}

	return true
}

// backLocation returns where a visitor goes back to: the path of the page
// the form was on, taken from the Referer when it names this site, with
// the form's anchor so that the browser scrolls to it. It is always a path
// on this site, whatever the Referer says: without a Referer, or with one
// from another site, it is "/".
func backLocation(r *web.Request, handle string) string {
	ref, err := url.Parse(r.Header.Get("Referer"))
	if err != nil || ref.Host == "" || !strings.EqualFold(ref.Host, r.Host) {
		return "/"
	}
	// Leading slashes and backslashes would make the path a host.
	path := "/" + strings.TrimLeft(ref.EscapedPath(), `/\`)
	if ref.RawQuery != "" {
		path += "?" + ref.RawQuery
	}
	if !localPath(path) {
		return "/"
	}

	return path + "#" + formIDPrefix + handle
}
