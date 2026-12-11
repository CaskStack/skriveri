package skriveri

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"sync/atomic"

	"go.laravel.com/web"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/internal/sharedcache"
	"github.com/caskstack/skriveri/storage"
)

// The public site's half of live preview (see preview.go). A request whose
// URL carries ?skriveri_preview=<token> is looked at once, when it reaches
// a public site handler ([Show], [Index], [ShowTerm], and their Inertia
// forms) or [PreviewMiddleware]: the preview is honoured only when the
// token names one, the request passes the control panel's gate (with the
// panel's own middleware, so an extension's roles apply), and the actor
// it gives may save the entry as previewed. Otherwise nothing changes, as
// if the parameter were absent.
//
// An honoured preview rides in the request's context, so every read of the
// site layer with that context sees it, by one rule: the previewed entry
// takes the place of the stored one wherever the stored one leaves the site
// layer (Published, PublishedBySlug, and the presenter that makes every
// SiteEntry: index pages, related entries, term pages, view functions), in
// place, so lists keep their stored order and members. [Show] finds it by
// its previewed slug whatever its status or date, even before it is ever
// saved, and no longer by its stored slug. Nothing else changes: other
// drafts stay hidden. A response the preview changed is marked as one
// (markPreview).

// previewKey is the context key of a request's previewState.
type previewKey struct{}

// previewState is what a request's preview was found to be. It is in the
// context of every request that carried the parameter once it has been
// looked at, so it is looked at once; entry is nil when the request may not
// see the preview.
type previewState struct {
	cms *CMS
	// entry is the previewed entry, normalised.
	entry *content.Entry
	// used is set when the preview changed what the site read, so the
	// response is marked.
	used atomic.Bool
}

// previewIn returns the preview the site shows to ctx, or nil.
func (c *CMS) previewIn(ctx context.Context) *previewState {
	if ctx == nil {
		return nil
	}
	st, _ := ctx.Value(previewKey{}).(*previewState)
	if st == nil || st.cms != c || st.entry == nil {
		return nil
	}

	return st
}

// swap returns the entry the site shows for e: the previewed entry when e
// is its stored version (or the previewed entry itself), and otherwise e.
// It is safe on a nil state.
func (st *previewState) swap(e *content.Entry) *content.Entry {
	if st == nil || e == nil || !st.replaces(e) {
		return e
	}
	st.used.Store(true)

	return st.entry
}

// replaces reports whether e is the previewed entry or its stored version.
func (st *previewState) replaces(e *content.Entry) bool {
	return e == st.entry || e.ID != "" && e.ID == st.entry.ID
}

// overlay returns entries with the previewed entry in place of its stored
// version, if ctx has a preview; entries itself is never changed.
func (c *CMS) overlay(ctx context.Context, entries []*content.Entry) []*content.Entry {
	st := c.previewIn(ctx)
	if st == nil {
		return entries
	}
	for i, e := range entries {
		if e != nil && st.replaces(e) {
			out := append([]*content.Entry(nil), entries...)
			out[i] = st.swap(e)
			return out
		}
	}

	return entries
}

// previewShow returns the previewed entry when it is what a Show query
// names: its collection, site, previewed slug, and the handler's own
// conditions, whatever its status or date.
func (c *CMS) previewShow(ctx context.Context, q content.EntryQuery) *content.Entry {
	st := c.previewIn(ctx)
	if st == nil {
		return nil
	}
	scoped, err := c.scopeQuery(ctx, q)
	if err != nil || !scoped.Match(st.entry) {
		return nil
	}
	st.used.Store(true)

	return st.entry
}

// previewHides reports whether a Show route must not show e, the entry its
// query found, because e is the stored version of the previewed entry and
// the preview does not match the query (its slug changed, say): with a
// preview, only the previewed slug resolves.
func (c *CMS) previewHides(ctx context.Context, e *content.Entry) bool {
	st := c.previewIn(ctx)
	if st == nil || e == nil || !st.replaces(e) {
		return false
	}
	st.used.Store(true)

	return true
}

// PreviewMiddleware shows live previews on routes whose handlers are not
// Skriveri's own, such as a home page whose view calls skriveriEntries.
// Skriveri's public site handlers need none. Add it to a route, or to the
// web group after the middleware that signs users in, since the preview is
// honoured only for a request that passes the control panel's gate:
//
//	route.View("/", "home", nil).Middleware(skriveri.PreviewMiddleware{})
type PreviewMiddleware struct{}

// Handle applies the preview the request carries, if it may see it, and
// marks the response when the preview changed it.
func (PreviewMiddleware) Handle(r *web.Request, next web.Next) *web.Response {
	return previewing(r, web.Handler(next))
}

// withPreview wraps a public site handler so it applies the preview the
// request carries.
func withPreview(h web.Handler) web.Handler {
	return func(r *web.Request) *web.Response { return previewing(r, h) }
}

// previewing runs h, applying the preview r carries when r may see it:
// once per request, so a handler behind PreviewMiddleware looks again at
// nothing.
func previewing(r *web.Request, h web.Handler) *web.Response {
	token := r.URL.Query().Get(PreviewParameter)
	if token == "" || r.Method != http.MethodGet && r.Method != http.MethodHead {
		return h(r)
	}
	if _, seen := r.Value(previewKey{}).(*previewState); seen {
		return h(r)
	}
	c := From(r)
	st := &previewState{cms: c, entry: c.resolvePreview(r, token)}
	r = r.WithContext(context.WithValue(r, previewKey{}, st))
	if st.entry == nil {
		// As if there were no parameter.
		return h(r)
	}
	// The preview shows values nobody published, perhaps of an actor who
	// may not publish: no cache shared with other requests reads or keeps
	// anything for this one (see internal/sharedcache).
	r = r.WithContext(sharedcache.Bypass(r))
	// The response is finished, so its view is rendered, with the
	// preview's context before it is marked.
	res := h.Respond(r)
	if st.used.Load() {
		markPreview(res)
	}

	return res
}

// PreviewFrameHeader is the response header that says the split view will
// be blank: it is set, with the value "blocked", on a previewed response
// whose own headers forbid framing, which the application set on purpose.
const PreviewFrameHeader = "X-Skriveri-Preview-Frame"

// markPreview marks a response a preview changed: no cache keeps it, no
// search engine indexes it, and only the site's own pages may frame it,
// which is how the control panel shows it.
//
// Framing follows one rule: a preview never loosens what the application
// said about framing, and never removes a header it set. An application that
// forbids framing (X-Frame-Options: DENY, or a Content-Security-Policy whose
// frame-ancestors is 'none') said it on purpose, so its headers stay as
// they are, nothing is added, and the response carries PreviewFrameHeader:
// the split view is blank for that application until it lets its own pages
// frame them. Otherwise (no header, or X-Frame-Options: SAMEORIGIN, which
// already allows the panel's frame), a Content-Security-Policy of
// frame-ancestors 'self' is added to the application's own policy, which
// can only narrow it, and X-Frame-Options stays.
func markPreview(res *web.Response) {
	if res == nil {
		return
	}
	if res.Header == nil {
		res.Header = http.Header{}
	}
	res.Header.Set("Cache-Control", "no-store")
	res.Header.Set("X-Robots-Tag", "noindex, nofollow")
	res.Header.Set("X-Skriveri-Preview", "1")
	if forbidsFraming(res.Header) {
		res.Header.Set(PreviewFrameHeader, "blocked")
		return
	}
	res.Header.Add("Content-Security-Policy", "frame-ancestors 'self'")
}

// forbidsFraming reports whether a response's headers forbid every frame:
// X-Frame-Options: DENY, or a Content-Security-Policy with a frame-ancestors
// directive that allows nothing ('none'). Browsers that read
// frame-ancestors ignore X-Frame-Options, so adding a policy to a response
// that says DENY would loosen it.
func forbidsFraming(h http.Header) bool {
	for _, v := range h.Values("X-Frame-Options") {
		for _, part := range strings.Split(v, ",") {
			if strings.EqualFold(strings.TrimSpace(part), "deny") {
				return true
			}
		}
	}
	for _, policy := range h.Values("Content-Security-Policy") {
		for _, directive := range strings.Split(policy, ";") {
			fields := strings.Fields(directive)
			if len(fields) < 2 || !strings.EqualFold(fields[0], "frame-ancestors") {
				continue
			}
			if len(fields) == 2 && strings.EqualFold(fields[1], "'none'") {
				return true
			}
		}
	}

	return false
}

// resolvePreview returns the entry a preview token shows to r, or nil when
// r may not see it: no such preview, a request the control panel's gate
// refuses, or an actor who may not save the entry as previewed. Failures
// to read are logged and count as no preview, so a visitor never learns
// that a preview exists.
func (c *CMS) resolvePreview(r *web.Request, token string) *content.Entry {
	if !c.cfg.ControlPanel || !validPreviewToken(token) {
		return nil
	}
	sp, err := c.loadPreview(r, token)
	if err != nil {
		if !errors.Is(err, storage.ErrNotFound) {
			slog.WarnContext(r, "skriveri: a preview cannot be read, so the page is shown without it: "+err.Error())
		}
		return nil
	}
	auth, ok := c.panelContext(r)
	if !ok {
		return nil
	}
	s, err := c.Store()
	if err != nil {
		return nil
	}
	col, err := s.Collections().Find(r, sp.Collection)
	if err != nil {
		return nil
	}
	var stored *content.Entry
	if sp.Entry != "" {
		if stored, err = s.Entries().Find(r, sp.Entry); err != nil || stored.Collection != col.Handle {
			// The entry was deleted, or moved, since: nothing to show.
			return nil
		}
	}
	e, _, err := c.previewEntry(r, s, sp, col, stored)
	if err != nil {
		slog.WarnContext(r, "skriveri: a preview cannot be shown, so the page is shown without it: "+err.Error())
		return nil
	}
	if err := c.allowSave(auth, &content.Entry{ID: sp.Entry, Collection: col.Handle, Site: e.Site, Status: e.Status}); err != nil {
		return nil
	}

	return e
}

// panelContext runs the control panel's gate and the extensions' panel
// middleware on r, as they run on a panel route, and returns the context
// they give the panel's handlers (acting for the panel's user), or false
// when they refuse r. Their response is thrown away: r is not a panel
// request, and a refusal must look like no preview at all.
func (c *CMS) panelContext(r *web.Request) (ctx context.Context, ok bool) {
	defer func() {
		if recover() != nil {
			ctx, ok = nil, false
		}
	}()
	var passed *web.Request
	h := web.Handler(func(r *web.Request) *web.Response {
		passed = r
		return web.NoContent()
	}).Through(c.panelGate()...)
	_ = h(r)
	if passed == nil {
		return nil, false
	}

	return passed, true
}
