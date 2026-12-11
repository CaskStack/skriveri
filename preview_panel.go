package skriveri

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"go.laravel.com/routing"
	"go.laravel.com/validation"
	"go.laravel.com/web"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// previewRoutes adds the control panel's live preview routes: start,
// update, and end. They answer JSON, take the entry editor's values as a
// save does, and call the service layer (StartPreview, UpdatePreview, and
// EndPreview) without logic of their own.
func (c *CMS) previewRoutes(panel *routing.Router) {
	api := panel.JSON()
	api.Post("/preview", c.previewStart).Name("preview.start").Limits(panelContentLimits)
	api.Put("/preview/{token}", c.previewUpdate).Name("preview.update").Limits(panelContentLimits)
	api.Delete("/preview/{token}", c.previewEnd).Name("preview.end")
}

// previewPayload is the JSON body of the preview routes: an entry's save
// payload, plus the entry it shows.
type previewPayload struct {
	entryPayload
	// Collection is the handle of the entry's collection; required to
	// start a preview.
	Collection string `json:"collection"`
	// Entry is the entry's ID, absent for one that was never saved.
	Entry string `json:"entry"`
}

// previewExample is the example a 400 shows for a preview's JSON body.
const previewExample = `{"collection": "news", "entry": null, "slug": "hello", "status": "draft", "date": null, "data": {}}`

// previewStart answers POST /preview.
func (c *CMS) previewStart(r *web.Request) *web.Response {
	in, res := readPreviewInput(r)
	if res != nil {
		return res
	}
	p, err := c.StartPreview(r, in)
	if err != nil {
		return c.previewFailure(r, in, err)
	}

	return c.previewAnswer(r, in, p)
}

// previewUpdate answers PUT /preview/{token}.
func (c *CMS) previewUpdate(r *web.Request) *web.Response {
	in, res := readPreviewInput(r)
	if res != nil {
		return res
	}
	p, err := c.UpdatePreview(r, r.PathValue("token"), in)
	if err != nil {
		return c.previewFailure(r, in, err)
	}

	return c.previewAnswer(r, in, p)
}

// previewEnd answers DELETE /preview/{token}: the token, a null url and
// expires_at, and no problems.
func (c *CMS) previewEnd(r *web.Request) *web.Response {
	token := r.PathValue("token")
	if err := c.EndPreview(r, token); err != nil {
		return c.previewFailure(r, PreviewInput{}, err)
	}

	return web.JSON(map[string]any{"token": token, "url": nil, "expires_at": nil, "problems": map[string][]string{}})
}

// readPreviewInput reads the request's body into a PreviewInput, with the
// values converted as saving converts them. It returns the response to send
// instead for a body it cannot read or a date it cannot parse.
func readPreviewInput(r *web.Request) (PreviewInput, *web.Response) {
	p := &previewPayload{}
	if res := readJSONBody(r, p, previewExample); res != nil {
		return PreviewInput{}, res
	}
	e := &content.Entry{}
	if dateErr := p.apply(e); dateErr != nil {
		var invalid validation.Errors
		invalid.Add(dateErr.Field, panelMessage(*dateErr, nil))
		return PreviewInput{}, web.InvalidErrors(invalid)
	}

	return PreviewInput{Collection: p.Collection, Entry: p.Entry, Values: e.Data, Slug: e.Slug, Status: e.Status, Date: e.Date}, nil
}

// previewAnswer answers a started or updated preview as
// {token, url, expires_at, problems}. problems are keyed and worded as a
// failed save's errors, but are advisory: the preview shows without the
// values they name.
func (c *CMS) previewAnswer(r *web.Request, in PreviewInput, p *Preview) *web.Response {
	problems := map[string][]string{}
	if p.Problems != nil {
		for key, msgs := range c.panelErrors(r, p.Problems.Collection, in.Values, p.Problems.Errors).All() {
			problems[key] = msgs
		}
	}

	return web.JSON(map[string]any{
		"token":      p.Token,
		"url":        p.URL,
		"expires_at": p.ExpiresAt.UTC().Format(time.RFC3339),
		"problems":   problems,
	})
}

// previewFailure maps an error from the preview service to the JSON to
// answer with: 403 forbidden; 404 preview_not_found, collection_not_found,
// or entry_not_found; 422 with the preview_* code of why the entry cannot
// be previewed, or with errors keyed slug, status, date, collection, or id
// as a save's are. Anything else fails as usual.
func (c *CMS) previewFailure(r *web.Request, in PreviewInput, err error) *web.Response {
	var (
		notFound    *PreviewNotFoundError
		unavailable *PreviewUnavailableError
		verr        *content.ValidationError
		missing     *storage.NotFoundError
	)
	switch {
	case asForbidden(err) != nil:
		return forbiddenJSON(asForbidden(err))
	case errors.As(err, &notFound):
		return assetJSONError(http.StatusNotFound, CodePreviewNotFound, "This preview has ended or expired. Start a new one.", nil)
	case errors.As(err, &unavailable):
		return assetJSONError(http.StatusUnprocessableEntity, unavailable.Kind, previewReason(unavailable), nil)
	case errors.As(err, &verr):
		if fe := verr.For(content.AttrSlug); fe != nil && fe.Rule == RulePreviewNeedsSlug {
			var invalid validation.Errors
			invalid.Add(content.AttrSlug, "Add a title or a slug to see a preview.")
			return web.InvalidErrors(invalid)
		}
		return web.InvalidErrors(c.panelErrors(r, verr.Collection, in.Values, verr.Errors))
	case errors.As(err, &missing) && missing.Kind == "collection":
		return assetJSONError(http.StatusNotFound, codeCollectionNotFound, "That collection doesn't exist. It may have been renamed or removed.", nil)
	case errors.Is(err, storage.ErrNotFound):
		return assetJSONError(http.StatusNotFound, codeEntryNotFound, "That entry doesn't exist. It may have been deleted.", nil)
	}

	return web.Fail(err)
}

// previewReason words why an entry cannot be previewed for the people using
// the panel.
func previewReason(e *PreviewUnavailableError) string {
	switch e.Kind {
	case CodePreviewNoRoute:
		return "This collection has no public page, so there is nothing to preview. A developer can give it one by adding a route to its collection file."
	case CodePreviewNoURL:
		return "This entry has no public address yet, so it can't be previewed. Its address is built from a value the entry doesn't have, such as its date: fill that in, or save the entry first."
	case CodePreviewPanelOff:
		return "Previews are off because the control panel is turned off."
	}

	return sentence(strings.TrimPrefix(e.Message, "skriveri: "))
}

// previewProps returns the preview prop of the entry edit page: whether a
// preview can be started, why not when it can't, and what the panel needs
// to call the preview routes. e is nil for a new entry.
func (c *CMS) previewProps(r *web.Request, col *content.Collection, e *content.Entry) map[string]any {
	base := c.cfg.ControlPanelPath + "/preview"
	props := map[string]any{
		"available":        false,
		"reason":           nil,
		"start_url":        base,
		"update_url":       base + "/{token}",
		"end_url":          base + "/{token}",
		"parameter":        PreviewParameter,
		"lifetime_seconds": int(PreviewLifetime / time.Second),
	}
	action := content.ActionCreate
	if e != nil {
		action = content.ActionEdit
	}
	switch {
	case col.Route == "":
		props["reason"] = previewReason(&PreviewUnavailableError{Kind: CodePreviewNoRoute})
	case c.allowEntries(r, action, col.Handle) != nil:
		props["reason"] = "You don't have permission to save entries in this collection, so you can't preview them."
	default:
		props["available"] = true
	}

	return props
}
