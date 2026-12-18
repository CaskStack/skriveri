package skriveri

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/inertia"
	"go.laravel.com/routing"
	"go.laravel.com/validation"
	"go.laravel.com/web"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// The control panel's forms: the list of forms, a form's submissions, one
// submission, the builder, the connectors, and the settings. See "Forms"
// in docs/control-panel-contract.md.

// Error codes of the forms' JSON endpoints.
const (
	codeFormHasSubmissions = "form_has_submissions"
)

// Component names of the forms' pages.
const (
	// PanelFormsIndex is the component of the list of forms.
	PanelFormsIndex = "Forms/Index"
	// PanelFormSubmissions is the component of a form's submissions.
	PanelFormSubmissions = "Forms/Submissions"
	// PanelFormSubmission is the component of one submission.
	PanelFormSubmission = "Forms/Submission"
	// PanelFormBuilder is the component of the form builder.
	PanelFormBuilder = "Forms/Builder"
	// PanelFormConnect is the component of a form's connectors.
	PanelFormConnect = "Forms/Connect"
	// PanelFormConnector is the component of one connector's connections.
	PanelFormConnector = "Forms/Connector"
	// PanelFormSettings is the component of a form's settings.
	PanelFormSettings = "Forms/Settings"
)

// submissionsPerPage is how many submissions a page of the submissions
// table holds.
const submissionsPerPage = 25

// maxBulkIDs is how many submissions a bulk call may name.
const maxBulkIDs = 100

// formRoutes adds the forms' pages and endpoints to the panel's routes.
// The JSON endpoints' paths end in a literal segment that no submission ID
// (a ULID) can be.
func (c *CMS) formRoutes(panel *routing.Router) {
	panel.Get("/forms", c.formsIndex).Name("forms.index")
	panel.Post("/forms", c.formsStore).Name("forms.store")
	panel.Get("/forms/{form}", c.formSubmissions).Name("forms.submissions")
	panel.Delete("/forms/{form}", c.formsDestroy).Name("forms.destroy")
	panel.Get("/forms/{form}/submissions/{submission}", c.submissionShow).Name("forms.submission")
	panel.Put("/forms/{form}/submissions/{submission}", c.submissionUpdate).Name("forms.submission.update")
	panel.Delete("/forms/{form}/submissions/{submission}", c.submissionDestroy).Name("forms.submission.destroy")
	panel.Post("/forms/{form}/fake", c.fakeStore).Name("forms.fake.store")
	panel.Delete("/forms/{form}/fake", c.fakeDestroy).Name("forms.fake.destroy")
	panel.Get("/forms/{form}/build", c.formBuilder).Name("forms.build")
	panel.Put("/forms/{form}/build", c.formBuilderUpdate).Name("forms.build.update")
	panel.Get("/forms/{form}/connect", c.formConnect).Name("forms.connect")
	panel.Get("/forms/{form}/connect/{connector}", c.formConnector).Name("forms.connector")
	panel.Put("/forms/{form}/connect/{connector}", c.formConnectorUpdate).Name("forms.connector.update")
	panel.Get("/forms/{form}/settings", c.formSettings).Name("forms.settings")
	panel.Put("/forms/{form}/settings", c.formSettingsUpdate).Name("forms.settings.update")

	api := panel.JSON()
	api.Post("/forms/{form}/submissions/delete", c.submissionsBulkDelete).Name("forms.submissions.delete")
	api.Post("/forms/{form}/submissions/spam", c.submissionsBulkSpam).Name("forms.submissions.spam")
	api.Post("/forms/{form}/submissions/not-spam", c.submissionsBulkNotSpam).Name("forms.submissions.not_spam")
	api.Get("/forms/{form}/export", c.submissionsExport).Name("forms.export")
}

// --- helpers ---

// wantsJSON reports whether the request is from a JSON client rather than
// an Inertia visit.
func wantsJSON(r *web.Request) bool {
	return r.Header.Get("X-Inertia") == "" && r.ExpectsJSON()
}

// routeForm returns the form the route names, or a 404 for an unknown
// form and the Forbidden page for one the user may not view.
func (c *CMS) routeForm(r *web.Request) (*content.Form, *web.Response) {
	f, err := c.Form(r, r.PathValue("form"))
	if err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			return nil, web.Abort(http.StatusNotFound)
		}

		return nil, c.PanelFailure(r, err)
	}

	return f, nil
}

// routeConfigurableForm returns the form like routeForm, and also needs
// the right to configure it: the builder, connectors, and settings.
func (c *CMS) routeConfigurableForm(r *web.Request) (*content.Form, *web.Response) {
	f, res := c.routeForm(r)
	if res != nil {
		return nil, res
	}
	if err := c.allowForm(r, content.ActionConfigure, f.Handle); err != nil {
		return nil, c.PanelFailure(r, err)
	}

	return f, nil
}

// formJSONFailure answers an error of the forms' service on a JSON route:
// 403 forbidden, 404 form_not_found or submission_not_found, and the
// panel's usual failure otherwise.
func formJSONFailure(err error) *web.Response {
	var nf *storage.NotFoundError
	switch {
	case asForbidden(err) != nil:
		return forbiddenJSON(asForbidden(err))
	case errors.As(err, &nf) && nf.Kind == content.KindSubmission:
		return assetJSONError(http.StatusNotFound, codeSubmissionNotFound, "That submission doesn't exist. It may have been deleted.", nil)
	case errors.Is(err, storage.ErrNotFound):
		return assetJSONError(http.StatusNotFound, codeFormNotFound, "That form doesn't exist. It may have been renamed or deleted.", nil)
	}

	return web.Fail(err)
}

// jsonFormRoute returns the form a JSON route names.
func (c *CMS) jsonFormRoute(r *web.Request) (*content.Form, *web.Response) {
	f, err := c.Form(r, r.PathValue("form"))
	if err != nil {
		return nil, formJSONFailure(err)
	}

	return f, nil
}

// readBody decodes a request's JSON body into v, numbers exactly. An empty
// body leaves v as it is. A body that is not JSON of the right shape is a
// 400, as JSON on a JSON route.
func readBody(r *web.Request, v any, example string, asJSON bool) *web.Response {
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		return web.Fail(err)
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(v); err != nil {
		msg := fmt.Sprintf("The request body must be a JSON object such as %s: %v", example, err)
		if asJSON {
			return assetJSONError(http.StatusBadRequest, codeInvalidArgumentsJSON, msg, nil)
		}

		return web.Abortf(http.StatusBadRequest, "%s", msg)
	}

	return nil
}

// plainNumbers turns the json.Number values in v, which a decoder with
// UseNumber leaves, into int64 or float64.
func plainNumbers(v any) any {
	switch x := v.(type) {
	case json.Number:
		if i, err := x.Int64(); err == nil {
			return i
		}
		f, _ := x.Float64()

		return f
	case map[string]any:
		for k, item := range x {
			x[k] = plainNumbers(item)
		}
	case []any:
		for i, item := range x {
			x[i] = plainNumbers(item)
		}
	}

	return v
}

// backOr answers a request that changed something: back to the page it
// came from, or to the page of a named route when it has no referrer.
func backOr(r *web.Request, route string, params ...any) *web.Response {
	if r.Header.Get("Referer") != "" {
		return web.Back()
	}

	return web.RedirectRoute(route, params...)
}

// formCount returns how many submissions of any status a form has, in
// every site.
func (c *CMS) formCount(ctx context.Context, handle string) (int, error) {
	repo, err := c.SubmissionStore()
	if err != nil {
		return 0, err
	}
	site, err := c.scopeSite(ctx, content.AllSites)
	if err != nil {
		return 0, err
	}

	return repo.Count(ctx, storage.SubmissionQuery{Form: handle, Site: site})
}

// formPage renders a form's page with the props every one has: the form's
// summary and what the user may do with it.
func (c *CMS) formPage(r *web.Request, component string, f *content.Form, props inertia.Props) *web.Response {
	props["form"] = formSummaryJSON(f)
	props["permissions"] = c.formCanJSON(r, f.Handle)

	return c.render(r, &PanelPage{Component: component, Props: props})
}

// --- the list ---

// formsIndex answers GET /forms with the forms the user may view.
func (c *CMS) formsIndex(r *web.Request) *web.Response {
	forms, err := c.Forms(r)
	if err != nil {
		return c.unavailable(r, err)
	}
	rows := make([]map[string]any, 0, len(forms))
	for _, f := range forms {
		n, spam, latest, err := c.formSubmissionCounts(r, f.Handle, false)
		if err != nil {
			return c.unavailable(r, err)
		}
		row := formSummaryJSON(f)
		row["count"], row["spam"], row["latest"] = n, spam, timeValue(latest)
		row["can"] = c.formCanJSON(r, f.Handle)
		rows = append(rows, row)
	}

	return c.render(r, &PanelPage{Component: PanelFormsIndex, Props: inertia.Props{
		"forms":       rows,
		"permissions": map[string]bool{"create": c.Can(r, FormAbility(content.ActionCreate, ""))},
	}})
}

// formCreatePayload is the JSON body of POST /forms.
type formCreatePayload struct {
	Title  string `json:"title"`
	Handle string `json:"handle"`
}

// formsStore answers POST /forms: it creates an empty form and goes to its
// builder. It never overwrites a form.
func (c *CMS) formsStore(r *web.Request) *web.Response {
	p := &formCreatePayload{}
	if res := readBody(r, p, `{"title": "Contact", "handle": "contact"}`, false); res != nil {
		return res
	}
	p.Title, p.Handle = strings.TrimSpace(p.Title), strings.TrimSpace(p.Handle)
	var invalid validation.Errors
	if p.Title == "" {
		invalid.Add("title", "Enter a title.")
	}
	switch {
	case p.Handle == "":
		invalid.Add("handle", "Enter a handle, such as contact.")
	case !content.ValidHandle(p.Handle):
		invalid.Add("handle", "Use lowercase letters, digits, hyphens, and underscores, starting with a letter or digit, up to 64 characters.")
	}
	if len(invalid) > 0 {
		return invalidResponse(r, invalid)
	}
	f := &content.Form{Handle: p.Handle, Title: p.Title}
	if err := c.SaveForm(r, f, true); err != nil {
		if errors.Is(err, ErrExists) {
			invalid.Add("handle", "A form with this handle already exists. Choose another.")
			return invalidResponse(r, invalid)
		}
		if problems, ok := problemsOf(err); ok {
			for _, pr := range problems {
				key, msg := builderProblem(pr)
				if strings.HasPrefix(pr, "handle ") {
					key, msg = "handle", "Use lowercase letters, digits, hyphens, and underscores, starting with a letter or digit, up to 64 characters."
				}
				addErrorOnce(&invalid, key, msg)
			}
			return invalidResponse(r, invalid)
		}

		return c.PanelFailure(r, err)
	}
	inertia.Flash(r, "success", fmt.Sprintf("Created the form “%s”. Add its first fields.", p.Title))

	return web.RedirectRoute("skriveri.forms.build", "form", p.Handle)
}

// --- submissions ---

// siteParam reads the all_sites query parameter.
func siteParam(r *web.Request) bool {
	switch strings.ToLower(r.URL.Query().Get("all_sites")) {
	case "1", "true", "on", "yes":
		return true
	}

	return false
}

// formSubmissions answers GET /forms/{form} with a page of the form's
// submissions.
func (c *CMS) formSubmissions(r *web.Request) *web.Response {
	f, res := c.routeForm(r)
	if res != nil {
		return res
	}
	status := content.SubmissionSubmitted
	if r.URL.Query().Get("status") == content.SubmissionSpam {
		status = content.SubmissionSpam
	}
	allSites := siteParam(r)
	_, sites := hook[SiteScoper](c)
	allSites = allSites && sites
	page := 1
	if n, err := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("page"))); err == nil && n > 1 {
		page = n
	}
	list, total, err := c.Submissions(r, f.Handle, SubmissionFilter{Status: status, AllSites: allSites, Limit: submissionsPerPage, Offset: (page - 1) * submissionsPerPage})
	if err != nil {
		return c.PanelFailure(r, err)
	}
	submitted, spam, _, err := c.formSubmissionCounts(r, f.Handle, allSites)
	if err != nil {
		return c.PanelFailure(r, err)
	}
	cols := c.submissionColumns(f)
	columns := make([]map[string]any, len(cols))
	for i, ff := range cols {
		columns[i] = map[string]any{"handle": ff.Handle, "label": cmpOrString(ff.Display, titleize(ff.Handle)), "type": ff.Type}
	}
	rows := make([]map[string]any, len(list))
	for i, s := range list {
		rows[i] = c.submissionRowJSON(f, cols, s)
	}
	fake := map[string]any{"available": false, "count": 0}
	if requireLocal(r) == nil && c.Can(r, SubmissionAbility(content.ActionEdit, f.Handle)) {
		fake["available"] = true
		if n, err := c.fakeCount(r, f.Handle); err == nil {
			fake["count"] = n
		}
	}

	return c.formPage(r, PanelFormSubmissions, f, inertia.Props{
		"columns":             columns,
		"submissions":         rows,
		"filters":             map[string]any{"status": status, "all_sites": allSites},
		"pagination":          map[string]any{"page": page, "per_page": submissionsPerPage, "total": total},
		"counts":              map[string]any{"submitted": submitted, "spam": spam},
		"all_sites_available": sites,
		"export": map[string]any{
			"url":     c.formURL(f.Handle, "export"),
			"formats": c.exportFormatsJSON(),
			"columns": c.exportColumnsJSON(f),
		},
		"fake":  fake,
		"embed": formEmbed(f.Handle),
	})
}

// fakeCount returns how many fake submissions a form has in the site ctx
// works in, of any status.
func (c *CMS) fakeCount(ctx context.Context, handle string) (int, error) {
	repo, err := c.SubmissionStore()
	if err != nil {
		return 0, err
	}
	site, err := c.submissionSite(ctx, false)
	if err != nil {
		return 0, err
	}
	fake := true

	return repo.Count(ctx, storage.SubmissionQuery{Form: handle, Site: site, Fake: &fake})
}

// routeSubmission returns the form and the submission the route names.
func (c *CMS) routeSubmission(r *web.Request) (*content.Form, *content.Submission, *web.Response) {
	f, res := c.routeForm(r)
	if res != nil {
		return nil, nil, res
	}
	s, err := c.Submission(r, f.Handle, r.PathValue("submission"))
	if err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			return nil, nil, web.Abort(http.StatusNotFound)
		}

		return nil, nil, c.PanelFailure(r, err)
	}

	return f, s, nil
}

// submissionShow answers GET /forms/{form}/submissions/{submission}.
func (c *CMS) submissionShow(r *web.Request) *web.Response {
	f, s, res := c.routeSubmission(r)
	if res != nil {
		return res
	}

	return c.formPage(r, PanelFormSubmission, f, inertia.Props{"submission": c.submissionJSON(r, f, s)})
}

// submissionPayload is the JSON body of PUT /forms/{form}/submissions/{id}.
type submissionPayload struct {
	Spam *bool `json:"spam"`
}

// submissionUpdate answers PUT /forms/{form}/submissions/{submission}: it
// marks the submission as spam, or as not spam.
func (c *CMS) submissionUpdate(r *web.Request) *web.Response {
	f, s, res := c.routeSubmission(r)
	if res != nil {
		return res
	}
	p := &submissionPayload{}
	if res := readBody(r, p, `{"spam": true}`, false); res != nil {
		return res
	}
	if p.Spam == nil {
		var invalid validation.Errors
		invalid.Add("spam", "Say whether the submission is spam.")
		return invalidResponse(r, invalid)
	}
	if _, err := c.MarkSubmission(r, f.Handle, s.ID, *p.Spam); err != nil {
		return c.PanelFailure(r, err)
	}
	if *p.Spam {
		inertia.Flash(r, "success", "Marked as spam. It no longer counts as a submission and is deleted after a while.")
	} else {
		inertia.Flash(r, "success", "Marked as not spam.")
	}

	return backOr(r, "skriveri.forms.submission", "form", f.Handle, "submission", s.ID)
}

// submissionDestroy answers DELETE /forms/{form}/submissions/{submission}.
func (c *CMS) submissionDestroy(r *web.Request) *web.Response {
	f, s, res := c.routeSubmission(r)
	if res != nil {
		return res
	}
	if err := c.DeleteSubmission(r, f.Handle, s.ID); err != nil {
		return c.PanelFailure(r, err)
	}
	inertia.Flash(r, "success", "Submission deleted.")

	return web.RedirectRoute("skriveri.forms.submissions", "form", f.Handle)
}

// bulkPayload is the JSON body of the bulk endpoints.
type bulkPayload struct {
	IDs []string `json:"ids"`
}

// bulkResult is one submission's outcome in a bulk call.
func bulkResult(id string, err error) map[string]any {
	if err == nil {
		return map[string]any{"id": id, "ok": true}
	}
	switch {
	case errors.Is(err, storage.ErrNotFound):
		return map[string]any{"id": id, "ok": false, "code": codeSubmissionNotFound, "message": "That submission doesn't exist. It may have been deleted."}
	case asForbidden(err) != nil:
		return map[string]any{"id": id, "ok": false, "code": content.CodeForbidden, "message": forbiddenMessage(asForbidden(err))}
	}

	return map[string]any{"id": id, "ok": false, "code": "failed", "message": sentence(strings.TrimPrefix(err.Error(), "skriveri: "))}
}

func (c *CMS) submissionsBulkDelete(r *web.Request) *web.Response {
	return c.bulk(r, content.ActionDelete, "delete", "Deleted %s.", func(f *content.Form, id string) error {
		return c.DeleteSubmission(r, f.Handle, id)
	})
}

func (c *CMS) submissionsBulkSpam(r *web.Request) *web.Response {
	return c.bulk(r, content.ActionEdit, "mark as spam", "Marked %s as spam.", func(f *content.Form, id string) error {
		_, err := c.MarkSubmission(r, f.Handle, id, true)
		return err
	})
}

func (c *CMS) submissionsBulkNotSpam(r *web.Request) *web.Response {
	return c.bulk(r, content.ActionEdit, "mark as not spam", "Marked %s as not spam.", func(f *content.Form, id string) error {
		_, err := c.MarkSubmission(r, f.Handle, id, false)
		return err
	})
}

// bulk answers a bulk endpoint: it applies do to each submission named in
// the body and reports every outcome:
// {results: {id, ok, code?, message?}[], succeeded, failed, message}.
func (c *CMS) bulk(r *web.Request, action content.EntryAction, verb, done string, do func(f *content.Form, id string) error) *web.Response {
	f, res := c.jsonFormRoute(r)
	if res != nil {
		return res
	}
	if err := c.allowSubmissions(r, action, f.Handle); err != nil {
		return formJSONFailure(err)
	}
	p := &bulkPayload{}
	if res := readBody(r, p, `{"ids": ["01J..."]}`, true); res != nil {
		return res
	}
	ids := make([]string, 0, len(p.IDs))
	for _, id := range p.IDs {
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	switch {
	case len(ids) == 0:
		return assetJSONError(http.StatusUnprocessableEntity, codeInvalidArgumentsJSON, "Choose at least one submission.", map[string][]string{"ids": {"Choose at least one submission."}})
	case len(ids) > maxBulkIDs:
		msg := fmt.Sprintf("Choose %d submissions or fewer at a time.", maxBulkIDs)
		return assetJSONError(http.StatusUnprocessableEntity, codeInvalidArgumentsJSON, msg, map[string][]string{"ids": {msg}})
	}
	results := make([]map[string]any, len(ids))
	succeeded := 0
	for i, id := range ids {
		results[i] = bulkResult(id, do(f, id))
		if results[i]["ok"] == true {
			succeeded++
		}
	}
	failed := len(ids) - succeeded
	msg := fmt.Sprintf(done, countWords(succeeded, "submission", "submissions"))
	if failed > 0 {
		msg += fmt.Sprintf(" %s couldn't be changed.", countWords(failed, "submission", "submissions"))
		if succeeded == 0 {
			msg = fmt.Sprintf("Couldn't %s any of the %s.", verb, countWords(failed, "submission", "submissions"))
		}
	}

	return web.JSON(map[string]any{"results": results, "succeeded": succeeded, "failed": failed, "message": msg})
}

// countWords words a count: "1 submission", "3 submissions".
func countWords(n int, one, many string) string {
	return plural(n, one, many)
}

// fakePayload is the JSON body of POST /forms/{form}/fake.
type fakePayload struct {
	Workflows bool `json:"workflows"`
}

// fakeFailure answers a failed call on fake submissions: a refusal outside
// the local environment is a 403 with its own code to JSON clients, and a
// flash to Inertia visits.
func (c *CMS) fakeFailure(r *web.Request, f *content.Form, err error) *web.Response {
	var ferr *FakeSubmissionsError
	if !errors.As(err, &ferr) {
		return c.PanelFailure(r, err)
	}
	msg := "Fake submissions are for trying out a form on your own computer, so this site doesn't make them. Submit the form itself instead."
	if wantsJSON(r) {
		return assetJSONError(http.StatusForbidden, ferr.Code(), msg, nil)
	}
	inertia.Flash(r, "error", msg)

	return backOr(r, "skriveri.forms.submissions", "form", f.Handle)
}

// fakeStore answers POST /forms/{form}/fake: it makes a fake submission,
// with its connections when asked.
func (c *CMS) fakeStore(r *web.Request) *web.Response {
	f, res := c.routeForm(r)
	if res != nil {
		return res
	}
	p := &fakePayload{}
	if res := readBody(r, p, `{"workflows": false}`, wantsJSON(r)); res != nil {
		return res
	}
	s, err := c.GenerateSubmission(r, f.Handle, p.Workflows)
	if err != nil {
		return c.fakeFailure(r, f, err)
	}
	if wantsJSON(r) {
		return web.JSON(map[string]any{"submission": c.submissionRowJSON(f, c.submissionColumns(f), s)}).WithStatus(http.StatusCreated)
	}
	switch {
	case !f.Stores():
		inertia.Flash(r, "success", "Made a fake submission. This form doesn't keep submissions, so it was only sent on.")
	case p.Workflows:
		inertia.Flash(r, "success", "Made a fake submission and sent it through the form's connections.")
	default:
		inertia.Flash(r, "success", "Made a fake submission.")
	}

	return backOr(r, "skriveri.forms.submissions", "form", f.Handle)
}

// fakeDestroy answers DELETE /forms/{form}/fake: it deletes the fake
// submissions.
func (c *CMS) fakeDestroy(r *web.Request) *web.Response {
	f, res := c.routeForm(r)
	if res != nil {
		return res
	}
	n, err := c.DeleteFakeSubmissions(r, f.Handle)
	if err != nil {
		return c.fakeFailure(r, f, err)
	}
	if wantsJSON(r) {
		return web.JSON(map[string]any{"deleted": n})
	}
	inertia.Flash(r, "success", fmt.Sprintf("Deleted %s.", countWords(n, "fake submission", "fake submissions")))

	return backOr(r, "skriveri.forms.submissions", "form", f.Handle)
}

// submissionsExport answers GET /forms/{form}/export?format=&columns[]=
// &status=&all_sites=&include_removed= with a download. The options are checked before
// anything is sent, so a bad one is a 422 and not half a file.
func (c *CMS) submissionsExport(r *web.Request) *web.Response {
	f, res := c.jsonFormRoute(r)
	if res != nil {
		return res
	}
	q := r.URL.Query()
	invalid := map[string][]string{}
	opts := ExportOptions{Format: q.Get("format"), Status: q.Get("status"), AllSites: siteParam(r)}
	switch q.Get("include_removed") {
	case "", "0", "false":
	case "1", "true":
		opts.IncludeRemoved = true
	default:
		invalid["include_removed"] = []string{"Use 1 or 0."}
	}
	if opts.Format == "" {
		opts.Format = ExportCSV
	}
	opts.Columns = append(opts.Columns, q["columns[]"]...)
	opts.Columns = append(opts.Columns, q["columns"]...)
	var exp FormExporter
	for _, e := range c.FormExporters() {
		if e.Handle() == opts.Format {
			exp = e
		}
	}
	if exp == nil {
		invalid["format"] = []string{"Choose one of the formats listed."}
	}
	cols := map[string]bool{}
	for _, col := range c.ExportColumns(f) {
		cols[col.Handle] = true
	}
	for _, h := range opts.Columns {
		if !cols[h] {
			invalid["columns"] = []string{fmt.Sprintf("The form has no column %q to export.", h)}
		}
	}
	if _, err := submissionStatus(opts.Status); err != nil {
		invalid["status"] = []string{"Choose submitted or spam."}
	}
	if len(invalid) > 0 {
		return assetJSONError(http.StatusUnprocessableEntity, codeInvalidArgumentsJSON, "The export can't be made with those choices.", invalid)
	}
	name := f.Handle
	if opts.Status == content.SubmissionSpam {
		name += "-spam"
	}
	name += "-" + clockNow(r).UTC().Format(time.DateOnly) + "." + exp.Extension()

	return web.StreamDownload(name, func(w io.Writer) error {
		return c.ExportSubmissions(r, f.Handle, opts, w)
	}).WithHeader("Content-Type", exp.ContentType())
}

// --- the builder ---

// formBuilder answers GET /forms/{form}/build.
func (c *CMS) formBuilder(r *web.Request) *web.Response {
	f, res := c.routeConfigurableForm(r)
	if res != nil {
		return res
	}
	def, err := formFieldsJSON(f)
	if err != nil {
		return web.Fail(err)
	}
	n, err := c.formCount(r, f.Handle)
	if err != nil {
		return c.PanelFailure(r, err)
	}
	types := c.formTypeCatalogue()
	groups := slices.Clone(formPaletteGroups)
	for _, t := range types {
		if t["group"] == otherGroup && !slices.Contains(groups, otherGroup) {
			groups = append(groups, otherGroup)
		}
	}
	reserved := []string{"_token", "_form", "id", "date"}
	if h := f.HoneypotName(); h != "" {
		reserved = append(reserved, h)
	}

	return c.formPage(r, PanelFormBuilder, f, inertia.Props{
		"definition":       def,
		"types":            types,
		"groups":           groups,
		"operators":        conditionOperatorsJSON(),
		"dictionaries":     content.DictionaryNames(),
		"reserved_handles": reserved,
		"submission_count": n,
	})
}

// builderPayload is the JSON body of PUT /forms/{form}/build.
type builderPayload struct {
	SubmitLabel *string         `json:"submit_label"`
	Sections    json.RawMessage `json:"sections"`
}

// formBuilderUpdate answers PUT /forms/{form}/build: it saves the form's
// sections and submit label, and leaves the rest of the definition as it is
// stored. The body is the YAML's JSON shape, which YAML reads as it is.
func (c *CMS) formBuilderUpdate(r *web.Request) *web.Response {
	f, res := c.routeConfigurableForm(r)
	if res != nil {
		return res
	}
	p := &builderPayload{}
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		return web.Fail(err)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(p); err != nil {
		return web.Abortf(http.StatusBadRequest, `The request body must be a JSON object such as {"submit_label": "Send", "sections": [{"fields": []}]}: %v`, err)
	}
	if len(bytes.TrimSpace(p.Sections)) == 0 || bytes.Equal(bytes.TrimSpace(p.Sections), []byte("null")) {
		p.Sections = json.RawMessage("[]")
	}
	// The stored honeypot name goes in, so a field that takes it is
	// reported with the other problems of the fields.
	head := []byte(`{`)
	if f.Honeypot != nil {
		name, _ := json.Marshal(*f.Honeypot)
		head = append(append(head, `"honeypot": `...), append(name, ',')...)
	}
	doc := append(append(head, `"sections": `...), append(append([]byte(nil), p.Sections...), '}')...)
	parsed, err := content.ParseForm(f.Handle, doc)
	if err != nil {
		if problems, ok := problemsOf(err); ok {
			return invalidResponse(r, builderErrors(problems))
		}

		return web.Fail(err)
	}
	next := f.Clone()
	next.Sections = parsed.Sections
	if p.SubmitLabel != nil {
		next.SubmitLabel = strings.TrimSpace(*p.SubmitLabel)
	}
	if err := c.SaveForm(r, next, false); err != nil {
		if problems, ok := problemsOf(err); ok {
			return invalidResponse(r, builderErrors(problems))
		}

		return c.PanelFailure(r, err)
	}
	inertia.Flash(r, "success", "Form saved.")

	return backOr(r, "skriveri.forms.build", "form", f.Handle)
}

// --- the connectors ---

// connectorJSON describes a connector: its handle, title, description, and
// whether it is ready.
func connectorJSON(conn FormConnector) map[string]any {
	ok, hint := true, ""
	if s, is := conn.(ConnectorStatus); is {
		ok, hint = s.Configured()
	}
	out := map[string]any{"handle": conn.Handle(), "title": conn.Title(), "description": conn.Description(), "configured": ok, "hint": nil}
	if !ok {
		out["hint"] = hint
	}

	return out
}

// formConnect answers GET /forms/{form}/connect with each connector and how
// many connections the form has with it.
func (c *CMS) formConnect(r *web.Request) *web.Response {
	f, res := c.routeConfigurableForm(r)
	if res != nil {
		return res
	}
	connectors := []map[string]any{}
	known := map[string]bool{}
	for _, conn := range c.FormConnectors() {
		item := connectorJSON(conn)
		item["count"] = len(f.Connections[conn.Handle()])
		connectors = append(connectors, item)
		known[conn.Handle()] = true
	}
	orphans := []map[string]any{}
	for _, h := range sortedKeys(f.Connections) {
		if !known[h] && len(f.Connections[h]) > 0 {
			orphans = append(orphans, map[string]any{"handle": h, "count": len(f.Connections[h])})
		}
	}

	return c.formPage(r, PanelFormConnect, f, inertia.Props{"connectors": connectors, "orphans": orphans})
}

// routeConnector returns the form and the connector the route names.
func (c *CMS) routeConnector(r *web.Request) (*content.Form, FormConnector, []content.Field, *web.Response) {
	f, res := c.routeConfigurableForm(r)
	if res != nil {
		return nil, nil, nil, res
	}
	conn, ok := c.FormConnector(r.PathValue("connector"))
	if !ok {
		return nil, nil, nil, web.Abort(http.StatusNotFound)
	}
	fields, err := connectorSettings(conn, f)
	if err != nil {
		return nil, nil, nil, web.Fail(err)
	}

	return f, conn, fields, nil
}

// connectionJSON returns a Connection as the panel reads it.
func connectionJSON(connection map[string]any, fields []content.Field) map[string]any {
	id, _ := connection["id"].(string)
	var cond any
	if cs, err := content.ConnectionConditions(connection); err == nil && cs != nil {
		cond = cs
	}
	settings := map[string]any{}
	for k, v := range connection {
		if !slices.Contains(connectionOwnKeys, k) {
			settings[k] = v
		}
	}

	return map[string]any{"id": id, "enabled": connectionEnabled(connection), "if": cond, "settings": settingsValuesJSON(settings, fields)}
}

// formConnector answers GET /forms/{form}/connect/{connector}.
func (c *CMS) formConnector(r *web.Request) *web.Response {
	f, conn, fields, res := c.routeConnector(r)
	if res != nil {
		return res
	}
	connections := []map[string]any{}
	for _, connection := range f.Connections[conn.Handle()] {
		connections = append(connections, connectionJSON(connection, fields))
	}

	return c.formPage(r, PanelFormConnector, f, inertia.Props{
		"connector":   connectorJSON(conn),
		"fields":      settingsFieldsJSON(fields),
		"connections": connections,
		"form_fields": c.formFieldsJSON(f),
		"operators":   conditionOperatorsJSON(),
	})
}

// connectorPayload is the JSON body of PUT /forms/{form}/connect/{connector}.
type connectorPayload struct {
	Connections []map[string]any `json:"connections"`
}

// conditionsMap returns conditions as the plain map a connection stores.
func conditionsMap(cs *content.Conditions) map[string]any {
	rules := make([]any, len(cs.Rules))
	for i, rule := range cs.Rules {
		m := map[string]any{"field": rule.Field, "is": rule.Is}
		if rule.Value != nil {
			m["value"] = rule.Value
		}
		rules[i] = m
	}
	out := map[string]any{"rules": rules}
	if cs.Match != "" {
		out["match"] = cs.Match
	}

	return out
}

// formConnectorUpdate answers PUT /forms/{form}/connect/{connector}: it
// replaces that connector's list of connections, and leaves every other
// connector's as it is. A new connection (no id) gets one. A connection's
// settings are checked by its connector, each problem under
// connections.<index>.<field>.
func (c *CMS) formConnectorUpdate(r *web.Request) *web.Response {
	f, conn, fields, res := c.routeConnector(r)
	if res != nil {
		return res
	}
	p := &connectorPayload{}
	if res := readBody(r, p, `{"connections": [{"id": "", "enabled": true, "to": ["hello@example.com"]}]}`, false); res != nil {
		return res
	}
	bp := &content.Blueprint{Handle: conn.Handle(), Fields: fields}
	var invalid validation.Errors
	list := make([]map[string]any, 0, len(p.Connections))
	next := f.Clone()
	for i, raw := range p.Connections {
		if raw == nil {
			return web.Abortf(http.StatusBadRequest, "Each connection must be a JSON object.")
		}
		item := plainNumbers(raw).(map[string]any)
		prefix := "connections." + strconv.Itoa(i) + "."
		id, _ := item["id"].(string)
		if id == "" {
			id = content.NewID()
		}
		out := map[string]any{"id": id, "enabled": true}
		if v, ok := item["enabled"]; ok && v != nil {
			enabled, isBool := v.(bool)
			if !isBool {
				invalid.Add(prefix+"enabled", "Turn the connection on or off.")
			}
			out["enabled"] = enabled
		}
		if v, ok := item["if"]; ok && v != nil {
			cs, err := content.ConnectionConditions(item)
			if err != nil {
				invalid.Add(prefix+"if", sentence(strings.TrimPrefix(err.Error(), "if: ")))
			} else if cs != nil {
				out["if"] = conditionsMap(cs)
			}
		}
		clean, err := c.FormConnectionSettings(next, conn, item)
		if err != nil {
			var verr *content.ValidationError
			if errors.As(err, &verr) {
				for _, fe := range verr.Errors {
					addErrorOnce(&invalid, prefix+fe.Field, panelMessage(fe, bp))
				}
			} else {
				addErrorOnce(&invalid, prefix+"form", sentence(strings.TrimPrefix(err.Error(), "skriveri: ")))
			}
		}
		for k, v := range clean {
			if !emptySetting(v) {
				out[k] = v
			}
		}
		list = append(list, out)
	}
	if len(invalid) > 0 {
		return invalidResponse(r, invalid)
	}
	if next.Connections == nil {
		next.Connections = map[string][]map[string]any{}
	}
	if len(list) == 0 {
		delete(next.Connections, conn.Handle())
	} else {
		next.Connections[conn.Handle()] = list
	}
	if len(next.Connections) == 0 {
		next.Connections = nil
	}
	if err := c.SaveForm(r, next, false); err != nil {
		if problems, ok := problemsOf(err); ok {
			return invalidResponse(r, connectorErrors(conn.Handle(), problems))
		}

		return c.PanelFailure(r, err)
	}
	inertia.Flash(r, "success", fmt.Sprintf("%s connections saved.", conn.Title()))

	return backOr(r, "skriveri.forms.connector", "form", f.Handle, "connector", conn.Handle())
}

// --- the settings ---

// accessJSON returns a form's access restrictions with every key.
func accessJSON(a *content.FormAccess) map[string]any {
	out := map[string]any{"close_at": nil, "limit": 0, "limit_period": "total", "require_login": false, "closed_message": "", "login_message": ""}
	if a == nil {
		return out
	}
	out["close_at"] = timeValue(a.CloseAt)
	out["limit"] = a.Limit
	if a.LimitPeriod != "" {
		out["limit_period"] = a.LimitPeriod
	}
	out["require_login"] = a.RequireLogin
	out["closed_message"], out["login_message"] = a.ClosedMessage, a.LoginMessage

	return out
}

// formSettings answers GET /forms/{form}/settings.
func (c *CMS) formSettings(r *web.Request) *web.Response {
	f, res := c.routeConfigurableForm(r)
	if res != nil {
		return res
	}
	n, err := c.formCount(r, f.Handle)
	if err != nil {
		return c.PanelFailure(r, err)
	}
	sections := []map[string]any{}
	var all []content.Field
	for _, sec := range c.FormConfigSections(f.Handle) {
		sections = append(sections, map[string]any{"display": sec.Display, "fields": settingsFieldsJSON(sec.Fields)})
		all = append(all, sec.Fields...)
	}

	return c.formPage(r, PanelFormSettings, f, inertia.Props{
		"settings": map[string]any{
			"title":             f.Title,
			"submit_label":      f.SubmitLabel,
			"store":             f.Stores(),
			"retention_days":    f.RetentionDays,
			"success":           f.Success,
			"redirect":          f.Redirect,
			"honeypot":          f.HoneypotName(),
			"honeypot_behavior": cmpOrString(f.HoneypotBehavior, "ignore"),
			"access":            accessJSON(f.Access),
		},
		"defaults": map[string]any{
			"submit_label":      f.Clone().SubmitText(),
			"success":           (&content.Form{}).SuccessMessage(),
			"honeypot":          content.DefaultHoneypot,
			"honeypot_behavior": "ignore",
			"limit_period":      "total",
		},
		"sections":         sections,
		"config":           settingsValuesJSON(f.Config, all),
		"submission_count": n,
		"delete_url":       c.formURL(f.Handle),
	})
}

// settingsPayload is the JSON body of PUT /forms/{form}/settings. A key
// that is left out keeps its stored value.
type settingsPayload struct {
	Title            *string        `json:"title"`
	SubmitLabel      *string        `json:"submit_label"`
	Store            *bool          `json:"store"`
	RetentionDays    *json.Number   `json:"retention_days"`
	Success          *string        `json:"success"`
	Redirect         *string        `json:"redirect"`
	Honeypot         *string        `json:"honeypot"`
	HoneypotBehavior *string        `json:"honeypot_behavior"`
	Access           *accessPayload `json:"access"`
	Config           map[string]any `json:"config"`
}

// accessPayload is the access object of the settings payload.
type accessPayload struct {
	CloseAt       *string      `json:"close_at"`
	Limit         *json.Number `json:"limit"`
	LimitPeriod   string       `json:"limit_period"`
	RequireLogin  bool         `json:"require_login"`
	ClosedMessage string       `json:"closed_message"`
	LoginMessage  string       `json:"login_message"`
}

// wholeNumber reads a whole number from a payload, or adds an error.
func wholeNumber(n *json.Number, key string, invalid *validation.Errors) int {
	if n == nil {
		return 0
	}
	v, err := strconv.Atoi(n.String())
	if err != nil {
		invalid.Add(key, "Enter a whole number.")
		return 0
	}

	return v
}

// formSettingsUpdate answers PUT /forms/{form}/settings: it saves the
// form's settings and leaves its fields and connections as stored.
func (c *CMS) formSettingsUpdate(r *web.Request) *web.Response {
	f, res := c.routeConfigurableForm(r)
	if res != nil {
		return res
	}
	p := &settingsPayload{}
	if res := readBody(r, p, `{"title": "Contact", "store": true, "access": {"limit": 100}}`, false); res != nil {
		return res
	}
	next := f.Clone()
	var invalid validation.Errors
	if p.Title != nil {
		next.Title = strings.TrimSpace(*p.Title)
	}
	if p.SubmitLabel != nil {
		next.SubmitLabel = strings.TrimSpace(*p.SubmitLabel)
	}
	if p.Store != nil {
		if *p.Store {
			next.Store = nil
		} else {
			off := false
			next.Store = &off
		}
	}
	if p.RetentionDays != nil {
		next.RetentionDays = wholeNumber(p.RetentionDays, "retention_days", &invalid)
	}
	if p.Success != nil {
		next.Success = strings.TrimSpace(*p.Success)
	}
	if p.Redirect != nil {
		next.Redirect = strings.TrimSpace(*p.Redirect)
	}
	if p.Honeypot != nil {
		name := strings.TrimSpace(*p.Honeypot)
		if name == content.DefaultHoneypot {
			next.Honeypot = nil
		} else {
			next.Honeypot = &name
		}
	}
	if p.HoneypotBehavior != nil {
		next.HoneypotBehavior = strings.TrimSpace(*p.HoneypotBehavior)
		if next.HoneypotBehavior == "ignore" {
			next.HoneypotBehavior = ""
		}
	}
	if a := p.Access; a != nil {
		access := &content.FormAccess{
			LimitPeriod:   a.LimitPeriod,
			RequireLogin:  a.RequireLogin,
			ClosedMessage: strings.TrimSpace(a.ClosedMessage),
			LoginMessage:  strings.TrimSpace(a.LoginMessage),
			Limit:         wholeNumber(a.Limit, "access.limit", &invalid),
		}
		if access.LimitPeriod == "total" {
			access.LimitPeriod = ""
		}
		if a.CloseAt != nil && strings.TrimSpace(*a.CloseAt) != "" {
			t, err := time.Parse(time.RFC3339, strings.TrimSpace(*a.CloseAt))
			if err != nil {
				invalid.Add("access.close_at", "Enter a valid date and time.")
			} else {
				t = t.UTC()
				access.CloseAt = &t
			}
		}
		if *access == (content.FormAccess{}) {
			access = nil
		}
		next.Access = access
	}
	if p.Config != nil {
		config := plainNumbers(p.Config).(map[string]any)
		if bp := c.formConfigBlueprint(f.Handle); bp != nil {
			if _, err := bp.Validate(c.forms.settingsTypes, config); err != nil {
				var verr *content.ValidationError
				if errors.As(err, &verr) {
					for _, fe := range verr.Errors {
						addErrorOnce(&invalid, "config."+fe.Field, panelMessage(fe, bp))
					}
				}
			}
		}
		next.Config = config
		if len(config) == 0 {
			next.Config = nil
		}
	}
	if len(invalid) > 0 {
		// Report the form's own problems with these, so one visit shows
		// them all.
		if err := c.ValidateForm(r, next); err != nil {
			if problems, ok := problemsOf(err); ok {
				for _, fe := range settingsErrors(problems) {
					for _, msg := range fe.Messages {
						addErrorOnce(&invalid, fe.Field, msg)
					}
				}
			}
		}

		return invalidResponse(r, invalid)
	}
	if err := c.SaveForm(r, next, false); err != nil {
		if problems, ok := problemsOf(err); ok {
			return invalidResponse(r, settingsErrors(problems))
		}

		return c.PanelFailure(r, err)
	}
	inertia.Flash(r, "success", "Settings saved.")

	return backOr(r, "skriveri.forms.settings", "form", f.Handle)
}

// destroyPayload is the JSON body of DELETE /forms/{form}.
type destroyPayload struct {
	WithSubmissions bool `json:"with_submissions"`
}

// formsDestroy answers DELETE /forms/{form}. A form with submissions is
// deleted only with with_submissions, which deletes them as well; without
// it, the answer is 409 form_has_submissions with the count, to a JSON
// client, and an error on with_submissions to an Inertia visit.
func (c *CMS) formsDestroy(r *web.Request) *web.Response {
	f, res := c.routeConfigurableForm(r)
	if res != nil {
		return res
	}
	p := &destroyPayload{}
	if res := readBody(r, p, `{"with_submissions": true}`, wantsJSON(r)); res != nil {
		return res
	}
	if err := c.DeleteForm(r, f.Handle, p.WithSubmissions); err != nil {
		var has *FormHasSubmissionsError
		if errors.As(err, &has) {
			msg := fmt.Sprintf("This form has %s, which deleting it would delete as well. Confirm that they should go too.", countWords(has.Count, "submission", "submissions"))
			if wantsJSON(r) {
				body := map[string]any{"message": msg, "code": codeFormHasSubmissions, "submissions": has.Count}
				return web.JSON(body).WithStatus(http.StatusConflict)
			}

			var invalid validation.Errors
			invalid.Add("with_submissions", msg)
			return invalidResponse(r, invalid)
		}

		return c.PanelFailure(r, err)
	}
	if wantsJSON(r) {
		return web.JSON(map[string]any{"deleted": f.Handle, "redirect": c.cfg.ControlPanelPath + "/forms"})
	}
	inertia.Flash(r, "success", fmt.Sprintf("Deleted the form “%s”.", formTitle(f)))

	return web.RedirectRoute("skriveri.forms.index")
}

// emptySetting reports whether a connection setting has no value, so the
// file does not carry it: nil, an empty string, an empty list or map.
func emptySetting(v any) bool {
	switch v := v.(type) {
	case nil:
		return true
	case string:
		return v == ""
	case []any:
		return len(v) == 0
	case map[string]any:
		return len(v) == 0
	}

	return false
}
