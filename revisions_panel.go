package skriveri

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/auth"
	"go.laravel.com/inertia"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// The control panel's revisions: the history of an entry or a global set,
// a revision compared with another version, restoring one, and a
// collection's deleted entries. See "Revisions" in
// docs/control-panel-contract.md.

// codeRevisionNotFound is the code of a revision that does not exist.
const codeRevisionNotFound = "revision_not_found"

// codeSlugTaken is the code of a deleted entry that can't be restored
// because another entry has its slug.
const codeSlugTaken = "slug_taken"

// revisionsPerPage is how many revisions the History panel shows at a
// time.
const revisionsPerPage = 20

// revisionRoutes adds the revisions page and endpoints to the panel's
// routes. The JSON endpoints' paths have more segments than an entry's,
// or a prefix of their own, so no entry ID can shadow them.
func (c *CMS) revisionRoutes(panel *routing.Router) {
	panel.Get("/collections/{collection}/entries/deleted", c.entriesDeleted).Name("entries.deleted")

	api := panel.JSON()
	api.Get("/collections/{collection}/{entry}/revisions", c.entryRevisions).Name("entries.revisions")
	api.Get("/globals/{global}/revisions", c.globalRevisions).Name("globals.revisions")
	api.Get("/revisions/{revision}", c.revisionsShow).Name("revisions.show")
	api.Post("/revisions/{revision}/restore", c.revisionsRestore).Name("revisions.restore")
}

// panelChange returns the context a change made in the panel is saved
// with: the message the user typed, and, when the application does not
// describe its users (Config.User), the signed-in user's ID as the
// revision's author.
func (c *CMS) panelChange(r *web.Request, message string) context.Context {
	var ctx context.Context = r
	if strings.TrimSpace(message) != "" {
		ctx = WithRevisionMessage(ctx, message)
	}
	if _, ok := ActorFrom(r); !ok {
		if id := auth.ID(r); id != "" {
			ctx = WithRevisionAuthor(ctx, RevisionAuthor{ID: id, Name: id})
		}
	}

	return ctx
}

// pageParam reads the page query parameter: 1 unless set.
func pageParam(r *web.Request) (int, *web.Response) {
	raw := strings.TrimSpace(r.URL.Query().Get("page"))
	if raw == "" {
		return 1, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 {
		msg := fmt.Sprintf("page must be a whole number from 1; got %q.", raw)
		return 0, assetJSONError(http.StatusUnprocessableEntity, codeInvalidArgumentsJSON, msg, map[string][]string{"page": {msg}})
	}

	return n, nil
}

// entryRevisions answers GET /collections/{collection}/{entry}/revisions
// ?page= with a page of the entry's revisions, newest first:
// {revisions: Revision[], pagination: {page, per_page, total}}. The entry
// need not exist any more.
func (c *CMS) entryRevisions(r *web.Request) *web.Response {
	col, res := c.jsonCollection(r)
	if res != nil {
		return res
	}
	id := r.PathValue("entry")
	if !content.ValidID(id) {
		return assetJSONError(http.StatusNotFound, codeEntryNotFound, "That entry doesn't exist.", nil)
	}

	return c.revisionsPage(r, content.EntrySubject(col.Handle, id), "")
}

// globalRevisions answers GET /globals/{global}/revisions?page= with a page
// of the global set's revisions, as entryRevisions does.
func (c *CMS) globalRevisions(r *web.Request) *web.Response {
	g, err := c.Global(r, r.PathValue("global"))
	if err != nil {
		return revisionJSONFailure(err)
	}

	return c.revisionsPage(r, content.GlobalSiteSubject(g.Set.Handle, g.Site), g.Title())
}

// revisionsPage answers with a page of a subject's revisions.
func (c *CMS) revisionsPage(r *web.Request, subject content.RevisionSubject, setTitle string) *web.Response {
	page, res := pageParam(r)
	if res != nil {
		return res
	}
	list, total, err := c.Revisions(r, subject, RevisionOptions{Limit: revisionsPerPage, Offset: (page - 1) * revisionsPerPage})
	if err != nil {
		return revisionJSONFailure(err)
	}
	out := make([]map[string]any, len(list))
	for i, rev := range list {
		out[i] = revisionJSON(rev, revisionTitle(rev, setTitle))
	}

	return web.JSON(map[string]any{
		"revisions":  out,
		"pagination": map[string]any{"page": page, "per_page": revisionsPerPage, "total": total},
	})
}

// revisionsShow answers GET /revisions/{revision}?against= with the
// revision, its snapshot, and how it differs from another version:
// {revision: RevisionDetail, diff: RevisionDiff, can_restore, edit_url}.
// against is current (the default), previous, or another revision's ID.
func (c *CMS) revisionsShow(r *web.Request) *web.Response {
	against := strings.TrimSpace(r.URL.Query().Get("against"))
	d, err := c.DiffRevision(r, r.PathValue("revision"), against)
	if err != nil {
		return revisionJSONFailure(err)
	}
	title := c.revisionSubjectTitle(r, d.Revision)

	return web.JSON(map[string]any{
		"revision":    revisionDetailJSON(d.Revision, d.Blueprint, title),
		"diff":        revisionDiffJSON(c.FieldTypes(), d, title),
		"can_restore": c.canRestore(r, d.Revision),
		"edit_url":    c.subjectURL(d.Revision.Subject),
		// The version a restore sent back as "version" is checked against.
		"current_version": c.subjectVersion(r, d.Revision),
	})
}

// subjectVersion returns the version token of the entry or global set a
// revision belongs to as it is now, or "" when it is gone (a deleted entry
// restores without a precondition) or cannot be read.
func (c *CMS) subjectVersion(ctx context.Context, rev *content.Revision) string {
	if rev.Subject.Kind == content.SubjectGlobal {
		g, err := c.Global(c.siteContext(ctx, rev.Subject.Site), rev.Subject.Handle)
		if err != nil {
			return ""
		}
		return GlobalVersion(g)
	}
	s, err := c.Store()
	if err != nil {
		return ""
	}
	e, err := s.Entries().Find(ctx, rev.Subject.Entry)
	if err != nil {
		return ""
	}

	return storage.EntryVersion(e)
}

// revisionSubjectTitle returns the title to show for a revision.
func (c *CMS) revisionSubjectTitle(ctx context.Context, rev *content.Revision) string {
	if rev.Subject.Kind == content.SubjectGlobal {
		if g, err := c.Global(ctx, rev.Subject.Handle); err == nil {
			return g.Title()
		}
		return titleize(rev.Subject.Handle)
	}

	return revisionTitle(rev, "")
}

// subjectURL returns the panel's URL of a revision's entry or global set.
func (c *CMS) subjectURL(s content.RevisionSubject) string {
	if s.Kind == content.SubjectGlobal {
		return c.cfg.ControlPanelPath + "/globals/" + url.PathEscape(s.Handle)
	}

	return c.cfg.ControlPanelPath + "/collections/" + url.PathEscape(s.Handle) + "/" + url.PathEscape(s.Entry)
}

// canRestore reports whether the actor in ctx may restore a revision as
// it stands: edit (or create, for a deleted entry) on its collection, with
// publish when the entry is published before or after, or edit on its
// global set. The restore checks again.
func (c *CMS) canRestore(ctx context.Context, rev *content.Revision) bool {
	if rev.Subject.Kind == content.SubjectGlobal {
		return c.allowGlobals(ctx, content.ActionEdit, rev.Subject.Handle) == nil
	}

	return c.allowSave(ctx, &content.Entry{ID: rev.Subject.Entry, Collection: rev.Subject.Handle, Status: rev.Status}) == nil
}

// restorePayload is the JSON body of POST /revisions/{revision}/restore.
type restorePayload struct {
	Message string `json:"message"`
	// Version is the current_version the revision's page showed. When it
	// is set and the entry or set has changed since, the restore fails
	// with 409 version_conflict. Without it the restore is unconditional.
	Version string `json:"version"`
}

// revisionsRestore answers POST /revisions/{revision}/restore with what
// the restore did: {restored: Revision, recorded: Revision | null,
// dropped: string[], recreated, redirect}. It flashes a success message
// for the page the browser goes to next.
func (c *CMS) revisionsRestore(r *web.Request) *web.Response {
	p := &restorePayload{}
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		return web.Fail(err)
	}
	if len(bytes.TrimSpace(raw)) > 0 {
		if err := json.Unmarshal(raw, p); err != nil {
			msg := `The request body must be a JSON object such as {"message": "Back to the reviewed version"}.`
			return assetJSONError(http.StatusBadRequest, codeInvalidArgumentsJSON, msg, nil)
		}
	}
	ctx := c.panelChange(r, p.Message)
	if p.Version != "" {
		ctx = WithExpectedVersion(ctx, p.Version)
	}
	res, err := c.RestoreRevision(ctx, r.PathValue("revision"))
	if err != nil {
		if errors.Is(err, storage.ErrVersionConflict) {
			return assetJSONError(http.StatusConflict, "version_conflict", "This changed after you opened this version. Close it and open it again to compare with what is there now before restoring.", nil)
		}
		return c.restoreFailure(r, r.PathValue("revision"), err)
	}
	title := c.revisionSubjectTitle(r, res.Revision)
	var recorded any
	if res.Recorded != nil {
		recorded = revisionJSON(res.Recorded, revisionTitle(res.Recorded, title))
	}
	when := revisionTime(res.Revision.CreatedAt)
	msg := fmt.Sprintf("Restored the version of %s.", when)
	switch {
	case res.Recreated:
		msg = fmt.Sprintf("Restored “%s”.", title)
	case res.Recorded == nil && res.Entry != nil || res.Recorded == nil && res.Global != nil:
		msg = "That version is the same as the current one, so nothing changed."
	}
	if len(res.Dropped) > 0 {
		msg += " " + droppedNote(res.Dropped) + "."
	}
	if r.HasSession() {
		inertia.Flash(r, "success", msg)
	}

	return web.JSON(map[string]any{
		"restored":  revisionJSON(res.Revision, title),
		"recorded":  recorded,
		"dropped":   nonNil(res.Dropped),
		"recreated": res.Recreated,
		"message":   msg,
		"redirect":  c.subjectURL(res.Revision.Subject),
	})
}

func nonNil(list []string) []string {
	if list == nil {
		return []string{}
	}

	return list
}

// restoreFailure answers a restore that failed: 403 forbidden, 404, 409
// slug_taken for a deleted entry whose slug another entry has or a file the
// store could not read holds, or 422
// validation_failed when the version no longer passes the blueprint, with
// messages worded for people keyed as a save's are.
func (c *CMS) restoreFailure(r *web.Request, id string, err error) *web.Response {
	var conflict *RestoreConflictError
	var verr *content.ValidationError
	var taken *storage.SlugTakenError
	switch {
	case errors.As(err, &taken) && taken.File != "":
		return web.JSON(map[string]any{
			"message": fmt.Sprintf("This entry can't be restored: a file for its slug %q exists but could not be read, so restoring would replace it. Fix or remove %s, then restore this one.", taken.Slug, taken.File),
			"code":    codeSlugTaken,
			"file":    taken.File,
		}).WithStatus(http.StatusConflict)
	case errors.As(err, &conflict):
		return web.JSON(map[string]any{
			"message": fmt.Sprintf("This entry can't be restored: another entry, “%s”, now uses its slug “%s”. Change that entry's slug or delete it, then restore this one.", cmpOrString(conflict.HeldByTitle, conflict.HeldBy), conflict.Slug),
			"code":    codeSlugTaken,
			"entry": map[string]any{
				"id":       conflict.HeldBy,
				"title":    conflict.HeldByTitle,
				"edit_url": c.subjectURL(content.EntrySubject(conflict.Collection, conflict.HeldBy)),
			},
		}).WithStatus(http.StatusConflict)
	case errors.As(err, &verr):
		var bp *content.Blueprint
		if verr.Global != "" {
			if g, err := c.Global(r, verr.Global); err == nil {
				bp = g.Blueprint
			}
		} else {
			bp, _ = c.Blueprint(r, verr.Collection)
		}
		if bp == nil {
			bp = &content.Blueprint{}
		}
		scope := errorScope{types: c.FieldTypes(), bp: bp}
		if rev, err := c.Revision(r, id); err == nil {
			scope.data = rev.Data
		}
		fields := map[string][]string{}
		var lines []string
		for _, fe := range verr.Errors {
			key := fe.Field
			if verr.Global != "" || !content.IsReserved(key) {
				key = "data." + key
			}
			msg := scope.message(fe)
			if len(fields[key]) == 0 {
				fields[key] = []string{msg}
				label := fe.Field
				if strings.Contains(fe.Field, content.PathSeparator) {
					label = scope.label(fe.Field)
					fields[errorLabelPrefix+key] = []string{label}
				} else if f, ok := bp.Field(fe.Field); ok && f.Display != "" {
					label = f.Display
				}
				lines = append(lines, titleize(label)+": "+msg)
			}
		}
		return assetJSONError(http.StatusUnprocessableEntity, codeValidationFailed,
			"This version can't be restored as it is, because it doesn't fit the blueprint any more. "+strings.Join(lines, " "), fields)
	}

	return revisionJSONFailure(err)
}

func cmpOrString(a, b string) string {
	if a != "" {
		return a
	}

	return b
}

// revisionJSONFailure answers an error from the revisions service on a
// JSON route: 403 forbidden, 404 revision_not_found, collection_not_found,
// global_not_found, or entry_not_found, or 422 for a comparison that
// can't be made. Anything else fails as usual.
func revisionJSONFailure(err error) *web.Response {
	var nf *storage.NotFoundError
	switch {
	case asForbidden(err) != nil:
		return forbiddenJSON(asForbidden(err))
	case errors.As(err, &nf) && nf.Kind == content.KindRevision:
		return assetJSONError(http.StatusNotFound, codeRevisionNotFound, "That revision doesn't exist. It may have been pruned.", nil)
	case errors.As(err, &nf) && nf.Kind == content.KindGlobalSet:
		return assetJSONError(http.StatusNotFound, codeGlobalNotFound, "That global set doesn't exist.", nil)
	case errors.As(err, &nf) && nf.Kind == "entry":
		return assetJSONError(http.StatusNotFound, codeEntryNotFound, "That entry doesn't exist.", nil)
	case errors.Is(err, storage.ErrNotFound):
		return assetJSONError(http.StatusNotFound, codeCollectionNotFound, "That collection doesn't exist. It may have been renamed or removed.", nil)
	case strings.Contains(err.Error(), "compare revisions of the same"):
		return assetJSONError(http.StatusUnprocessableEntity, codeInvalidArgumentsJSON, sentence(strings.TrimPrefix(err.Error(), "skriveri: ")), nil)
	}

	return web.Fail(err)
}

// entriesDeleted answers GET /collections/{collection}/entries/deleted with
// the Entries/Deleted page: the collection's entries that were deleted
// while its revisions were on, newest first, each as the Revision of its
// deletion.
func (c *CMS) entriesDeleted(r *web.Request) *web.Response {
	col, res := c.routeCollection(r)
	if res != nil {
		return res
	}
	list, err := c.DeletedEntries(r, col.Handle)
	if err != nil {
		return c.unavailable(r, err)
	}

	return inertia.Render("Entries/Deleted", inertia.Props{
		"collection":  collectionJSON(col),
		"entries":     deletedEntriesJSON(list),
		"can_restore": c.Can(r, EntryAbility(content.ActionCreate, col.Handle)),
		"now":         clockNow(r).UTC().Format(time.RFC3339),
	})
}

// deleteMessage returns the message a delete was sent with: the JSON
// body's message, if it has one, or else the message query parameter.
func deleteMessage(r *web.Request) string {
	if r.Body != nil {
		raw, err := io.ReadAll(io.LimitReader(r.Body, 64<<10))
		if err == nil && len(bytes.TrimSpace(raw)) > 0 {
			var p restorePayload
			if json.Unmarshal(raw, &p) == nil && p.Message != "" {
				return p.Message
			}
		}
	}

	return r.URL.Query().Get("message")
}
