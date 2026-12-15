package skriveri

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/cache"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// Live preview: an entry's public page rendered with values that are not
// saved. A caller (the control panel, an agent, a command) starts a preview
// with the values it holds and gets a token and a URL: the entry's own
// public URL with ?skriveri_preview=<token>. The values are kept in the
// application's cache, never in the content store, so a preview writes no
// entry, records no revision, and reaches no visitor. The public site shows
// them in place of the stored entry to a request that carries the token,
// passes the control panel's gate, and may save the entry (see
// preview_site.go); to anyone else the parameter means nothing.

// PreviewParameter is the query parameter that carries a preview's token
// on a public URL. A page cache must not serve or keep a response to a
// request that carries it.
const PreviewParameter = "skriveri_preview"

// PreviewLifetime is how long a preview is kept after it was started or
// last updated.
const PreviewLifetime = 30 * time.Minute

// PreviewKindEntry is the kind of a preview of an entry, the only kind
// there is so far; global sets and terms may be previewed later.
const PreviewKindEntry = "entry"

// The codes of the errors a preview fails with.
const (
	// RulePreviewNeedsSlug is the rule of the [content.FieldError] on the
	// slug field when a preview has no slug and no title to derive one from.
	RulePreviewNeedsSlug = "preview_needs_title_or_slug"
	// CodePreviewNotFound is the code of a [PreviewNotFoundError].
	CodePreviewNotFound = "preview_not_found"
	// CodePreviewNoRoute is the code of a [PreviewUnavailableError] for a
	// collection without a route.
	CodePreviewNoRoute = "preview_no_route"
	// CodePreviewNoURL is the code of a [PreviewUnavailableError] for an
	// entry its collection's route cannot give a URL.
	CodePreviewNoURL = "preview_no_url"
	// CodePreviewPanelOff is the code of a [PreviewUnavailableError] when
	// the control panel is turned off, so nobody could see a preview.
	CodePreviewPanelOff = "preview_panel_off"
)

// previewCacheKey is the prefix of a preview's key in the cache.
const previewCacheKey = "skriveri:preview:"

// previewTokenBytes is how many random bytes a token holds.
const previewTokenBytes = 32

// PreviewInput is what a preview shows: an entry's values as an editor
// holds them, before they are saved.
type PreviewInput struct {
	// Collection is the handle of the entry's collection.
	Collection string
	// Entry is the ID of the stored entry the preview shows, or empty for
	// an entry that has never been saved.
	Entry string
	// Values are the entry's field values by handle, in plain form, as a
	// form or JSON gives them: text, numbers, booleans, lists, and maps
	// (dates as text, such as "2024-05-01"). They are normalised with the
	// blueprint whenever the preview is shown. Their JSON may hold at most
	// [MaxPreviewBytes].
	Values map[string]any
	// Slug is the entry's slug. When it is empty (and KeepSlug is not
	// set), it is derived from the "title" value, as the control panel and
	// the MCP server derive one.
	Slug string
	// Status is the entry's status: draft or published. An explicit status
	// always wins. When it is empty (and KeepStatus is not set), it is the
	// stored entry's status when Entry names one, and draft otherwise: the
	// one rule every surface (the control panel, the MCP tools, and the
	// console command) gets.
	Status content.Status
	// Date is the entry's date, or the zero time for none. A new entry of
	// a dated collection without one is dated now, as saving dates it.
	Date time.Time

	// KeepSlug, KeepStatus, KeepDate, and KeepValues say that the caller
	// was not given the attribute (an agent or a command that changes only
	// some), and ignore Slug, Status, Date, or Values. The service then
	// fills the attribute in, so every surface fills it in alike:
	//
	//   - starting a preview of a stored entry (Entry is set), or updating
	//     a preview of one for the values: the stored entry's;
	//   - updating a preview, for a slug, status, or date: the preview's
	//     own, as it is;
	//   - starting a preview of an entry that has never been saved: a slug
	//     derived from the title, the status draft, no date, and no
	//     values.
	//
	// A caller that always has all four, such as the control panel, leaves
	// them false, and an empty Slug, Status, or Date, or a nil Values,
	// then means what its own documentation says.
	KeepSlug, KeepStatus, KeepDate, KeepValues bool
}

// Preview is a preview that has been started or updated.
type Preview struct {
	// Token identifies the preview. It is not a password: the public site
	// honours it only for a request that passes the control panel's gate
	// and may save the entry.
	Token string
	// URL is the entry's public URL, from [CMS.EntryURL] with the previewed
	// slug and date, with ?skriveri_preview=<token>.
	URL string
	// ExpiresAt is when the preview ends unless it is updated before then.
	ExpiresAt time.Time
	// Problems lists the values the preview left out because their fields
	// refuse them, by value path, in the shape a failed save lists them
	// (a *content.ValidationError naming the collection, entry, and
	// blueprint); nil when none was left out. Required fields are not
	// enforced, so a missing value is never a problem.
	Problems *content.ValidationError
}

// PreviewNotFoundError is returned for a token that names no preview: one
// that never existed, has ended, or expired. It matches
// [storage.ErrNotFound].
type PreviewNotFoundError struct{}

// Error implements error.
func (e *PreviewNotFoundError) Error() string {
	return fmt.Sprintf("skriveri: no preview has this token: it was ended, or it expired %s after it was last started or updated; start a new preview", formatLifetime(PreviewLifetime))
}

// Is reports whether target is [storage.ErrNotFound].
func (e *PreviewNotFoundError) Is(target error) bool { return target == storage.ErrNotFound }

// Code returns [CodePreviewNotFound].
func (e *PreviewNotFoundError) Code() string { return CodePreviewNotFound }

// PreviewUnavailableError is returned when an entry cannot be previewed:
// its collection has no route, its collection's route cannot give it a
// URL, or the control panel is turned off. The message says what to fix, for
// a developer; Reason says it for an editor, and is the one wording the
// control panel uses, in its answers and in the edit page's preview prop.
type PreviewUnavailableError struct {
	// Kind is one of the CodePreview constants: [CodePreviewNoRoute],
	// [CodePreviewNoURL], or [CodePreviewPanelOff].
	Kind string
	// Collection is the collection's handle.
	Collection string
	// Entry is the entry's ID, or its slug when it has never been saved.
	Entry string
	// Message says why and what to change, for a developer.
	Message string
	// Reason says why the entry cannot be previewed, for the people using
	// the control panel, who cannot change a route or the configuration.
	Reason string
}

// Error implements error.
func (e *PreviewUnavailableError) Error() string { return e.Message }

// Code returns the error's Kind.
func (e *PreviewUnavailableError) Code() string { return e.Kind }

// EditorReason returns Reason, or the message as a sentence when the error
// has no reason of its own.
func (e *PreviewUnavailableError) EditorReason() string {
	if e.Reason != "" {
		return e.Reason
	}

	return sentence(strings.TrimPrefix(e.Message, "skriveri: "))
}

// previewNoRoute is the error for a collection without a route.
func previewNoRoute(col *content.Collection, entry string) *PreviewUnavailableError {
	return &PreviewUnavailableError{Kind: CodePreviewNoRoute, Collection: col.Handle, Entry: entry,
		Message: fmt.Sprintf("skriveri: collection %q has no route, so its entries have no public page to preview: give the collection a route with {slug}, such as \"route: /%s/{slug}\" in content/collections/%s.yaml", col.Handle, col.Handle, col.Handle),
		Reason:  "This collection has no public page, so there is nothing to preview. A developer can give it one by adding a route to its collection file."}
}

// previewNoURL is the error for an entry whose collection's route gives it
// no URL.
func previewNoURL(col *content.Collection, e *content.Entry) *PreviewUnavailableError {
	entry := cmp.Or(e.ID, e.Slug)

	return &PreviewUnavailableError{Kind: CodePreviewNoURL, Collection: col.Handle, Entry: entry,
		Message: fmt.Sprintf("skriveri: the route %q of collection %q gives %s no URL: the route names a value the entry does not have (such as {id} before its first save, a date for {year}, or a field that is empty); save the entry first, or give it that value", col.Route, col.Handle, describeEntry(entry)),
		Reason:  "This entry has no public address yet, so it can't be previewed. Its address is built from a value the entry doesn't have, such as its date: fill that in, or save the entry first."}
}

// previewPanelOff is the error when the control panel is turned off.
func previewPanelOff(collection, entry string) *PreviewUnavailableError {
	return &PreviewUnavailableError{Kind: CodePreviewPanelOff, Collection: collection, Entry: entry,
		Message: "skriveri: previews are shown only to people who may use the control panel, and the control panel is turned off: set SKRIVERI_CP_ENABLED=true (Config.ControlPanel) to preview entries",
		Reason:  "Previews are off because the control panel is turned off."}
}

// storedPreview is a preview as the cache keeps it, as JSON. The values
// are kept as they were given, and normalised each time they are read.
type storedPreview struct {
	// Kind is PreviewKindEntry.
	Kind string `json:"kind"`
	// Owner is the ID of the actor who started the preview, or empty.
	Owner string `json:"owner,omitempty"`
	// Collection and Entry name the entry; Entry is empty for one that has
	// never been saved, whose Site is the site it would be created in.
	Collection string `json:"collection"`
	Entry      string `json:"entry,omitempty"`
	Site       string `json:"site,omitempty"`
	// Slug, Status, Date, and Values are the previewed entry's.
	Slug   string          `json:"slug"`
	Status string          `json:"status,omitempty"`
	Date   time.Time       `json:"date"`
	Values json.RawMessage `json:"values"`
	// UpdatedAt is when the preview was last started or updated, and
	// ExpiresAt when it ends.
	UpdatedAt time.Time `json:"updated_at"`
	ExpiresAt time.Time `json:"expires_at"`
}

// StartPreview keeps the values of an entry under a new token, for
// [PreviewLifetime], and returns the token and the entry's preview URL.
//
// The actor in ctx needs what saving the entry with in's status needs
// (create or edit, and publish when the entry is published before or
// after), and the entry's collection must have a route that gives the
// entry a URL; otherwise a *PreviewUnavailableError says what to change.
// in's slug, status, and date are checked as saving checks them, and a
// *content.ValidationError refuses the preview when one is invalid, or when
// there is no slug and no title to derive one from. The values never refuse
// it: a value its field refuses is left out of the preview and listed in
// [Preview.Problems], and required fields are not enforced; but values
// whose JSON is over [MaxPreviewBytes] are refused with a
// *PreviewTooLargeError. An owner keeps at most [MaxPreviewsPerOwner]
// previews: starting one more ends the owner's oldest.
//
// An entry's status is in's, or when in has none, the stored entry's, or
// draft for an entry that has never been saved (see [PreviewInput]).
//
// Nothing is written to the content store. ctx must carry the application,
// whose cache keeps the preview; with several processes, they need a
// shared cache store. The console command and the stdio MCP server, which
// are such processes, refuse to start a preview with a
// *PreviewUnavailableError of code [CodePreviewCacheNotShared] while the
// store keeps values in each process's own memory.
func (c *CMS) StartPreview(ctx context.Context, in PreviewInput) (*Preview, error) {
	return c.keepPreview(ctx, "", nil, in)
}

// UpdatePreview replaces the values of a preview, keeping its token, and
// keeps it for [PreviewLifetime] from now. in's collection and entry may be
// empty; when given, they must be the preview's. The actor in ctx must be
// the one who started the preview, or may save the entry; and, as for
// [CMS.StartPreview], may save it with in's status. in's KeepSlug,
// KeepStatus, and KeepDate leave the preview's slug, status, and date as
// they are. An unknown or expired token is a *PreviewNotFoundError.
func (c *CMS) UpdatePreview(ctx context.Context, token string, in PreviewInput) (*Preview, error) {
	sp, err := c.loadPreview(ctx, token)
	if err != nil {
		return nil, err
	}
	if err := c.mayTouchPreview(ctx, sp); err != nil {
		return nil, err
	}

	return c.keepPreview(ctx, token, sp, in)
}

// EndPreview forgets a preview, so its URL shows the page as visitors see
// it. The actor in ctx must be the one who started the preview, or may
// save the entry. An unknown or expired token is a *PreviewNotFoundError.
func (c *CMS) EndPreview(ctx context.Context, token string) error {
	sp, err := c.loadPreview(ctx, token)
	if err != nil {
		return err
	}
	if err := c.mayTouchPreview(ctx, sp); err != nil {
		return err
	}

	return c.forgetPreview(ctx, token, sp)
}

// CanPreview reports whether the actor in ctx may preview an entry of
// collection col, and when not, why, in words for the people using the
// control panel. e is the stored entry, or nil for one that has not been
// saved, which is previewed as a draft. It asks what [CMS.StartPreview]
// asks first: that the collection has a route, and that the actor may save
// the entry (create or edit, publish when the entry is published, and work
// in its site). The control panel's preview prop uses it, so what the edit
// page offers is what a start would allow. It does not read the cache, and
// does not check that the route gives the entry a URL.
func (c *CMS) CanPreview(ctx context.Context, col *content.Collection, e *content.Entry) (ok bool, reason string) {
	if !c.cfg.ControlPanel {
		return false, previewPanelOff(col.Handle, "").EditorReason()
	}
	if col.Route == "" {
		return false, previewNoRoute(col, "").EditorReason()
	}
	probe := &content.Entry{Collection: col.Handle, Status: content.StatusDraft}
	if e != nil {
		probe = &content.Entry{ID: e.ID, Collection: col.Handle, Site: e.Site, Status: e.Status}
	}
	err := c.allowSave(ctx, probe)
	if err == nil {
		return true, ""
	}
	var ferr *ForbiddenError
	if !errors.As(err, &ferr) {
		return false, "A preview can't be started right now. Try again, or ask a developer to look at the application's log."
	}
	switch {
	case ferr.Site != "":
		return false, "You don't have access to the site this entry is on, so you can't preview it."
	case ferr.Action == string(content.ActionPublish):
		return false, "This entry is published, and you don't have permission to publish in this collection, so you can't preview it: a preview needs the permission to save the entry as it is."
	}

	return false, "You don't have permission to save entries in this collection, so you can't preview them."
}

// keepPreview checks in and keeps it under token (a new one when token is
// empty); previous is the preview it replaces, or nil. It is the one place
// that fills in what in's caller did not give (see [PreviewInput]).
func (c *CMS) keepPreview(ctx context.Context, token string, previous *storedPreview, in PreviewInput) (*Preview, error) {
	if !c.cfg.ControlPanel {
		return nil, previewPanelOff(in.Collection, cmp.Or(in.Entry, in.Slug))
	}
	if previous != nil {
		verr := &content.ValidationError{Collection: previous.Collection, Entry: cmp.Or(previous.Entry, previous.Slug)}
		if in.Collection != "" && in.Collection != previous.Collection {
			verr.Errors = append(verr.Errors, content.FieldError{Field: content.AttrCollection, Rule: "immutable", Message: fmt.Sprintf("the preview shows an entry of collection %q, not %q: start a new preview for another entry", previous.Collection, in.Collection)})
		}
		if in.Entry != "" && in.Entry != previous.Entry {
			verr.Errors = append(verr.Errors, content.FieldError{Field: content.AttrID, Rule: "immutable", Message: fmt.Sprintf("the preview shows %s, not entry %s: start a new preview for another entry", describeEntry(previous.Entry), in.Entry)})
		}
		if len(verr.Errors) > 0 {
			return nil, verr
		}
		in.Collection, in.Entry = previous.Collection, previous.Entry
	}
	if err := c.checkPreviewReachable(ctx, in.Collection, cmp.Or(in.Entry, in.Slug)); err != nil {
		return nil, err
	}
	// What the caller did not give: a preview's own slug, status, and date
	// on an update, which are known now; the rest waits for the stored
	// entry, below.
	if previous != nil {
		if in.KeepSlug {
			in.Slug = previous.Slug
		}
		if in.KeepStatus {
			in.Status = content.Status(previous.Status)
		}
		if in.KeepDate {
			in.Date = previous.Date
		}
	}
	statusKnown := in.Status != "" && !in.KeepStatus || previous != nil && in.KeepStatus
	s, err := c.Store()
	if err != nil {
		return nil, err
	}
	sp := &storedPreview{Kind: PreviewKindEntry, Collection: in.Collection, Entry: in.Entry}
	if previous != nil {
		sp.Owner = previous.Owner
	} else if a, ok := ActorFrom(ctx); ok {
		sp.Owner = a.ID
	}
	// The same check as saving, before anything about the entry is read.
	// A status that is not known yet is the one a new entry gets, draft; a
	// stored entry's own status counts in allowSave whatever is passed.
	probe := &content.Entry{ID: sp.Entry, Collection: sp.Collection, Status: in.Status}
	if !statusKnown {
		probe.Status = content.StatusDraft
	}
	if err := c.allowSave(ctx, probe); err != nil {
		return nil, err
	}
	col, err := s.Collections().Find(ctx, sp.Collection)
	if err != nil {
		return nil, err
	}
	var stored *content.Entry
	if sp.Entry != "" {
		if !content.ValidID(sp.Entry) {
			return nil, &storage.NotFoundError{Kind: "entry", Key: sp.Entry}
		}
		if stored, err = s.Entries().Find(ctx, sp.Entry); err != nil {
			return nil, err
		}
		if stored.Collection != col.Handle {
			return nil, &content.ValidationError{Collection: col.Handle, Entry: stored.ID, Errors: []content.FieldError{{
				Field: content.AttrCollection, Rule: "immutable",
				Message: fmt.Sprintf("entry %s belongs to collection %q, not %q: preview it in its own collection", stored.ID, stored.Collection, col.Handle),
			}}}
		}
	}
	// Fill in the rest: the stored entry's, or what a new entry gets.
	values := in.Values
	if previous == nil && in.KeepSlug {
		in.Slug = ""
		if stored != nil {
			in.Slug = stored.Slug
		}
	}
	if previous == nil && in.KeepDate {
		in.Date = time.Time{}
		if stored != nil {
			in.Date = stored.Date
		}
	}
	if !statusKnown {
		in.Status = content.StatusDraft
		if stored != nil {
			in.Status = stored.Status
		}
	}
	if in.KeepValues {
		switch {
		case stored != nil:
			values = stored.Data
		case previous != nil:
			if values, err = decodePlain(previous.Values); err != nil {
				return nil, fmt.Errorf("skriveri: a preview's values in the cache cannot be read: %w", err)
			}
		default:
			values = nil
		}
	}
	sp.Status, sp.Date = string(in.Status), in.Date
	sp.Slug = in.Slug
	if sp.Slug == "" {
		title, _ := values["title"].(string)
		sp.Slug = content.Slugify(title)
	}
	if sp.Slug == "" {
		return nil, &content.ValidationError{Collection: in.Collection, Entry: in.Entry, Errors: []content.FieldError{{
			Field: content.AttrSlug, Rule: RulePreviewNeedsSlug,
			Message: `a preview needs the entry's slug, or a title to derive one from: give the entry a slug such as "hello-world", or a title with letters or digits`,
		}}}
	}
	// The entry's attributes are checked as saving checks them: a preview
	// cannot show a slug, status, or date the entry could not have.
	attrs := &content.Entry{ID: sp.Entry, Collection: sp.Collection, Slug: sp.Slug, Status: in.Status}
	if err := attrs.Check(); err != nil {
		return nil, err
	}
	if !in.Date.IsZero() {
		if y := in.Date.UTC().Year(); y < 1 || y > 9999 {
			return nil, &content.ValidationError{Collection: col.Handle, Entry: cmp.Or(sp.Entry, sp.Slug), Errors: []content.FieldError{{
				Field: content.AttrDate, Rule: "date",
				Message: fmt.Sprintf("year %d is out of range: use a date from year 1 to 9999, such as \"2024-05-01T14:30:00Z\"", y),
			}}}
		}
	}
	if col.Route == "" {
		return nil, previewNoRoute(col, cmp.Or(sp.Entry, sp.Slug))
	}
	if values == nil {
		values = map[string]any{}
	}
	raw, err := json.Marshal(values)
	if err != nil {
		return nil, fmt.Errorf("skriveri: the values to preview cannot be kept as JSON: %w; give plain values (text, numbers, booleans, lists, and maps)", err)
	}
	if len(raw) > MaxPreviewBytes {
		return nil, &PreviewTooLargeError{Collection: col.Handle, Entry: cmp.Or(sp.Entry, sp.Slug), Size: len(raw), Limit: MaxPreviewBytes}
	}
	sp.Values = raw
	now := clockNow(ctx).UTC()
	sp.UpdatedAt, sp.ExpiresAt = now, now.Add(PreviewLifetime)

	// The EntryCheckers see the entry as a save would show it them, and may
	// place a new entry in a site; their problems are reported, not
	// enforced.
	e, problems, err := c.previewEntry(ctx, s, sp, col, stored)
	if err != nil {
		return nil, err
	}
	check := &EntryCheck{Collection: col, Entry: e.Clone(), Previous: stored}
	for _, h := range hooks[EntryChecker](c) {
		if err := h.CheckEntry(ctx, check); err != nil {
			return nil, err
		}
	}
	if stored == nil {
		site, err := c.scopeSite(ctx, check.Entry.Site)
		if err != nil {
			return nil, err
		}
		sp.Site, e.Site = site, site
	}
	if len(check.problems) > 0 {
		if problems == nil {
			problems = &content.ValidationError{Collection: col.Handle, Entry: cmp.Or(e.ID, e.Slug)}
		}
		problems.Errors = slices.Concat(check.problems, problems.Errors)
	}
	link, _, _, err := c.entryLocation(ctx, col, e, nil, false)
	if err != nil {
		return nil, err
	}
	if link == "" {
		return nil, previewNoURL(col, e)
	}
	if token == "" {
		if token, err = newPreviewToken(); err != nil {
			return nil, err
		}
	}
	if err := c.storePreview(ctx, token, sp); err != nil {
		return nil, err
	}

	return &Preview{Token: token, URL: previewURL(link, token), ExpiresAt: sp.ExpiresAt, Problems: problems}, nil
}

// loadPreview returns the preview a token names, or a
// *PreviewNotFoundError.
func (c *CMS) loadPreview(ctx context.Context, token string) (*storedPreview, error) {
	if !validPreviewToken(token) {
		return nil, &PreviewNotFoundError{}
	}
	var (
		sp storedPreview
		ok bool
	)
	err := withCache(func() (err error) {
		sp, ok, err = cache.Get[storedPreview](ctx, previewCacheKey+token)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("skriveri: reading a preview from the cache: %w", err)
	}
	if !ok || sp.Kind != PreviewKindEntry {
		return nil, &PreviewNotFoundError{}
	}

	return &sp, nil
}

// mayTouchPreview checks that ctx may change or end a preview: its actor
// started it, or may save the entry it shows as it shows it.
func (c *CMS) mayTouchPreview(ctx context.Context, sp *storedPreview) error {
	if a, ok := ActorFrom(ctx); ok && sp.Owner != "" && a.ID == sp.Owner {
		return nil
	}

	return c.allowSave(ctx, &content.Entry{ID: sp.Entry, Collection: sp.Collection, Site: sp.Site, Status: content.Status(sp.Status)})
}

// previewEntry returns the entry a preview shows: the stored entry (or a
// new one) with the preview's slug, status, date, and values, the values
// normalised with the blueprint, and the values left out. stored is the
// stored entry, or nil for one never saved.
func (c *CMS) previewEntry(ctx context.Context, s storage.Store, sp *storedPreview, col *content.Collection, stored *content.Entry) (*content.Entry, *content.ValidationError, error) {
	bp, err := blueprintOf(ctx, s, col)
	if err != nil {
		return nil, nil, err
	}
	var e *content.Entry
	if stored != nil {
		e = stored.Clone()
	} else {
		e = &content.Entry{Collection: col.Handle, Site: sp.Site, CreatedAt: sp.UpdatedAt}
	}
	e.Slug, e.Status, e.Date, e.UpdatedAt = sp.Slug, content.Status(sp.Status), sp.Date, sp.UpdatedAt
	if stored == nil && col.Dated && e.Date.IsZero() {
		// A new entry of a dated collection is dated when it is saved.
		e.Date = clockNow(ctx).UTC().Truncate(time.Second)
	}
	values, err := decodePlain(sp.Values)
	if err != nil {
		return nil, nil, fmt.Errorf("skriveri: a preview's values in the cache cannot be read: %w", err)
	}
	// A set of a type the blueprint dropped that the stored entry holds,
	// sent back as read, is not a problem: it is kept as a save keeps it,
	// and the site shows nothing of it.
	var held *content.HeldSets
	if stored != nil {
		held = content.HeldSetsOf(c.types, bp.Fields, stored.Data)
	}
	data, left := c.previewData(bp, values, held)
	e.Data = data
	var problems *content.ValidationError
	if len(left) > 0 {
		problems = &content.ValidationError{Collection: col.Handle, Entry: cmp.Or(e.ID, e.Slug), Blueprint: bp.Handle, Errors: left}
	}

	return e, problems, nil
}

// maxPreviewPasses bounds how often previewData validates again after
// leaving values out.
const maxPreviewPasses = 8

// previewData normalises plain values with a blueprint as saving does, but
// leniently: required fields and a grid's min_rows are not enforced, and a
// value its field refuses is left out, at whatever depth, and listed. A set
// of an unknown type that held holds (the stored entry's) is kept as saving
// keeps it. It never fails.
func (c *CMS) previewData(bp *content.Blueprint, values map[string]any, held *content.HeldSets) (map[string]any, []content.FieldError) {
	relaxed := &content.Blueprint{Handle: bp.Handle, Title: bp.Title, Fields: relaxedFields(bp.Fields)}
	data, _ := plainCopy(values).(map[string]any)
	var left []content.FieldError
	for range maxPreviewPasses {
		out, err := relaxed.ValidateKeeping(c.types, withoutEmpty(data), held)
		if err == nil {
			return withoutEmpty(out), left
		}
		var verr *content.ValidationError
		if !errors.As(err, &verr) {
			left = append(left, content.FieldError{Rule: "invalid", Message: err.Error()})
			break
		}
		left = append(left, verr.Errors...)
		removed := false
		for _, fe := range verr.Errors {
			path := fe.Field
			if content.PathBase(path) == content.SetTypeKey && content.PathParent(path) != "" {
				// A set whose type is wrong is left out whole.
				path = content.PathParent(path)
			}
			if markRemoved(data, path) {
				removed = true
			}
		}
		if !removed {
			break
		}
		data, _ = compact(data).(map[string]any)
	}

	// Values that cannot be read whatever is left out: show none.
	return map[string]any{}, left
}

// relaxedFields returns a copy of fields, at every depth, that are not
// required and whose grids have no min_rows.
func relaxedFields(fields []content.Field) []content.Field {
	if fields == nil {
		return nil
	}
	out := make([]content.Field, len(fields))
	for i, f := range fields {
		f.Required = false
		if _, ok := f.Config["min_rows"]; ok {
			f.Config = maps.Clone(f.Config)
			delete(f.Config, "min_rows")
		}
		f.Fields = relaxedFields(f.Fields)
		if f.Sets != nil {
			sets := make([]content.FieldSet, len(f.Sets))
			for j, set := range f.Sets {
				set.Fields = relaxedFields(set.Fields)
				sets[j] = set
			}
			f.Sets = sets
		}
		out[i] = f
	}

	return out
}

// removedValue stands for a value previewData leaves out, until compact
// drops it.
type removedValue struct{}

// markRemoved replaces the value at a value path in data with a
// removedValue, and reports whether there was one.
func markRemoved(data map[string]any, path string) bool {
	segs := content.SplitPath(path)
	var cur any = data
	for i, seg := range segs {
		last := i == len(segs)-1
		switch x := cur.(type) {
		case map[string]any:
			v, ok := x[seg]
			if !ok {
				return false
			}
			if last {
				x[seg] = removedValue{}
				return true
			}
			cur = v
		case []any:
			n, err := strconv.Atoi(seg)
			if err != nil || n < 0 || n >= len(x) {
				return false
			}
			if last {
				x[n] = removedValue{}
				return true
			}
			cur = x[n]
		default:
			return false
		}
	}

	return false
}

// compact returns v without the values markRemoved marked.
func compact(v any) any {
	switch x := v.(type) {
	case map[string]any:
		for k, val := range x {
			if _, gone := val.(removedValue); gone {
				delete(x, k)
				continue
			}
			x[k] = compact(val)
		}
	case []any:
		out := x[:0]
		for _, val := range x {
			if _, gone := val.(removedValue); !gone {
				out = append(out, compact(val))
			}
		}
		return out
	}

	return v
}

// plainCopy copies the maps and lists of a decoded JSON value.
func plainCopy(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			out[k] = plainCopy(val)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, val := range x {
			out[i] = plainCopy(val)
		}
		return out
	}

	return v
}

// decodePlain decodes kept values, keeping numbers exact.
func decodePlain(raw json.RawMessage) (map[string]any, error) {
	out := map[string]any{}
	if len(raw) == 0 {
		return out, nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&out); err != nil {
		return nil, err
	}
	if out == nil {
		out = map[string]any{}
	}

	return out, nil
}

// newPreviewToken returns a new token: 32 random bytes, base64url without
// padding.
func newPreviewToken() (string, error) {
	b := make([]byte, previewTokenBytes)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("skriveri: making a preview token: %w", err)
	}

	return base64.RawURLEncoding.EncodeToString(b), nil
}

// validPreviewToken reports whether token has the form newPreviewToken
// gives, so a malformed one is never looked up.
func validPreviewToken(token string) bool {
	if len(token) != base64.RawURLEncoding.EncodedLen(previewTokenBytes) {
		return false
	}
	b, err := base64.RawURLEncoding.DecodeString(token)

	return err == nil && len(b) == previewTokenBytes
}

// previewURL adds the preview parameter to an entry's URL.
func previewURL(link, token string) string {
	sep := "?"
	if strings.Contains(link, "?") {
		sep = "&"
	}

	return link + sep + PreviewParameter + "=" + token
}

// withCache runs fn, which uses the application's cache, turning the panic
// of a context without the application into an error that says so.
func withCache(fn func() error) (err error) {
	defer func() {
		if v := recover(); v != nil {
			err = fmt.Errorf("skriveri: previews are kept in the application's cache, so the context must carry the application (the request, the command's or job's ctx, or client.Context() in a test): %v", v)
		}
	}()

	return fn()
}

// describeEntry names an entry by ID, or a new one.
func describeEntry(id string) string {
	if id == "" {
		return "a new entry"
	}
	if content.ValidID(id) {
		return "entry " + id
	}

	return fmt.Sprintf("entry %q", id)
}

// formatLifetime words a duration such as 30 minutes.
func formatLifetime(d time.Duration) string {
	if d%time.Minute == 0 {
		return fmt.Sprintf("%d minutes", int(d/time.Minute))
	}

	return d.String()
}
