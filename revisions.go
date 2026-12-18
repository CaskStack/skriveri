package skriveri

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
	"github.com/caskstack/skriveri/storage/database"
	"github.com/caskstack/skriveri/storage/flatfile"
)

// Revisions: the history of entries and global sets. A collection or a
// global set with revisions: true in its YAML records an immutable
// snapshot, a revision, of every change saved through the service layer:
// who made it, when, what it did, and why, when they said. Revisions can
// be listed, compared with the current version or the one before, and
// restored through the normal save path. See "Revisions" in
// docs/architecture.md.

// DefaultRevisionsPath is where the flat-file driver keeps revisions
// unless SKRIVERI_REVISIONS_PATH says otherwise, relative to the
// application's base path: beside the application's other storage, not
// in the content directory.
const DefaultRevisionsPath = "storage/skriveri/revisions"

// The limits of a page of revisions.
const (
	defaultRevisionsLimit = 20
	maxRevisionsLimit     = 100
)

// maxRevisionFailures is how many failures to record a revision
// [CMS.Problems] remembers.
const maxRevisionFailures = 10

// revisionState is the CMS's revision repository, opened on first use,
// and the failures to record revisions that Problems reports.
type revisionState struct {
	mu       sync.Mutex
	repo     storage.RevisionRepository
	failures []Problem
}

// reset forgets the repository and the failures, so Register starts
// afresh.
func (r *revisionState) reset() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.repo, r.failures = nil, nil
}

// resolveRevisionsPath makes Config.RevisionsPath absolute.
func resolveRevisionsPath(cfg *Config, base string) {
	cfg.RevisionsPath = strings.TrimSpace(cfg.RevisionsPath)
	if cfg.RevisionsPath == "" {
		cfg.RevisionsPath = DefaultRevisionsPath
	}
	if !filepath.IsAbs(cfg.RevisionsPath) {
		cfg.RevisionsPath = filepath.Join(base, cfg.RevisionsPath)
	}
	cfg.RevisionsPath = filepath.Clean(cfg.RevisionsPath)
}

// RevisionStore returns the revision repository: [Config.Revisions] when
// it is set; otherwise, with the database driver, the skriveri_revisions
// table, and with the flat-file driver (or a store of the application's)
// YAML files under [Config.RevisionsPath].
func (c *CMS) RevisionStore() (storage.RevisionRepository, error) {
	if c.types == nil {
		return nil, errNotRegistered
	}
	c.revs.mu.Lock()
	defer c.revs.mu.Unlock()
	if c.revs.repo != nil {
		return c.revs.repo, nil
	}
	switch {
	case c.cfg.Revisions != nil:
		c.revs.repo = c.cfg.Revisions
	case c.usesDatabase():
		var opts []database.Option
		if c.cfg.DatabaseConnection != "" {
			opts = append(opts, database.WithConnection(c.cfg.DatabaseConnection))
		}
		c.revs.repo = database.NewRevisions(opts...)
	default:
		c.revs.repo = flatfile.NewRevisions(c.cfg.RevisionsPath)
	}

	return c.revs.repo, nil
}

// RevisionAuthor is who a revision says made a change, when the context
// carries no actor: the console's commands use "console", and the MCP
// server "MCP".
type RevisionAuthor struct {
	ID   string
	Name string
}

type revisionAuthorKey struct{}

type revisionMessageKey struct{}

type revisionActionKey struct{}

// WithRevisionAuthor returns a copy of ctx whose changes are recorded in
// revisions as made by a. It changes no permissions: those come from the
// actor ([WithActor]). Without it, a revision names the actor in ctx, or
// nobody.
func WithRevisionAuthor(ctx context.Context, a RevisionAuthor) context.Context {
	return context.WithValue(ctx, revisionAuthorKey{}, a)
}

// WithRevisionMessage returns a copy of ctx whose changes are recorded in
// revisions with message, such as "Fixed the date of the launch", saying
// what changed and why.
func WithRevisionMessage(ctx context.Context, message string) context.Context {
	return context.WithValue(ctx, revisionMessageKey{}, strings.TrimSpace(message))
}

// consoleAuthor is the author of changes made by console commands.
var consoleAuthor = RevisionAuthor{ID: "console", Name: "console"}

// mcpAuthor is the author of changes made by MCP clients.
var mcpAuthor = RevisionAuthor{ID: "mcp", Name: "MCP"}

// revisionAuthor returns who ctx's changes are made by: the author ctx
// names, or else its actor.
func revisionAuthor(ctx context.Context) (id, name string) {
	if a, ok := ctx.Value(revisionAuthorKey{}).(RevisionAuthor); ok {
		return a.ID, a.Name
	}
	if a, ok := ActorFrom(ctx); ok {
		return a.ID, cmp.Or(a.Name, a.Email, a.ID)
	}

	return "", ""
}

func revisionMessage(ctx context.Context) string {
	s, _ := ctx.Value(revisionMessageKey{}).(string)

	return s
}

// maxRevisionActor is the most characters of an actor's ID or name a
// revision keeps: the database driver's actor_id and actor_name columns
// hold 255.
const maxRevisionActor = 255

// revisionText returns s as a revision can store it on every driver:
// without U+0000, which PostgreSQL's text columns refuse, and cut to limit
// characters when limit is above 0. A revision is recorded after the change
// is saved, so a long name or a stray NUL must not lose it.
func revisionText(s string, limit int) string {
	s = strings.ReplaceAll(s, "\x00", "")
	if limit > 0 && utf8.RuneCountInString(s) > limit {
		s = string([]rune(s)[:limit])
	}
	return s
}

// revisionTime writes when a revision was made as the control panel shows
// dates and times ("Dec 7, 2026, 6:05 AM"), in UTC, which it names: the
// server doesn't know the reader's time zone.
func revisionTime(t time.Time) string {
	return t.UTC().Format("Jan 2, 2006, 3:04 PM") + " UTC"
}

// history records the revision of one change, once it is saved. A nil
// history records nothing: the subject's revisions are off.
type history struct {
	c       *CMS
	keep    int
	subject content.RevisionSubject
	// before is the snapshot before the change, or nil when there was
	// none.
	before *content.Revision
}

// entryHistory returns the history of a save of ent, which checkEntry
// returned, or nil when its collection's revisions are off.
func (c *CMS) entryHistory(ctx context.Context, s storage.Store, ent *content.Entry) *history {
	col, err := s.Collections().Find(ctx, ent.Collection)
	if err != nil || !col.Revisions {
		return nil
	}
	h := &history{c: c, keep: col.KeepRevisions()}
	if ent.ID != "" {
		if before, err := s.Entries().Find(ctx, ent.ID); err == nil {
			h.before = content.RevisionOf(before, "")
		}
	}

	return h
}

// recordEntry records the revision of a saved entry, and returns it, or
// nil when nothing changed or nothing was recorded.
func (h *history) recordEntry(ctx context.Context, saved *content.Entry) *content.Revision {
	if h == nil {
		return nil
	}
	rev := content.RevisionOf(saved, "")
	if h.before != nil && content.SameSnapshot(h.before, rev) {
		return nil
	}
	switch {
	case h.before == nil:
		rev.Action = content.RevisionCreated
	case h.before.Status != rev.Status && rev.Status == content.StatusPublished:
		rev.Action = content.RevisionPublished
	case h.before.Status != rev.Status:
		rev.Action = content.RevisionUnpublished
	default:
		rev.Action = content.RevisionUpdated
	}

	return h.c.record(ctx, rev, h.keep)
}

// globalHistory returns the history of a save of a global set's values,
// or nil when its revisions are off.
func (c *CMS) globalHistory(ctx context.Context, s storage.Store, handle, site string) *history {
	set, err := s.GlobalSets().Find(ctx, handle)
	if err != nil || !set.Revisions {
		return nil
	}
	h := &history{c: c, keep: set.KeepRevisions(), subject: content.GlobalSiteSubject(handle, site)}
	if before, err := s.Globals().FindInSite(ctx, handle, site); err == nil && (len(before.Data) > 0 || !before.UpdatedAt.IsZero()) {
		h.before = &content.Revision{Subject: h.subject, Data: content.PlainData(before.Data)}
	}

	return h
}

// recordGlobal records the revision of a global set's saved values in
// one site: its own, without those it inherits.
func (h *history) recordGlobal(ctx context.Context, data map[string]any) *content.Revision {
	if h == nil {
		return nil
	}
	rev := &content.Revision{Subject: h.subject, Action: content.RevisionUpdated, Data: content.PlainData(data)}
	if h.before == nil {
		if len(data) == 0 {
			return nil
		}
		rev.Action = content.RevisionCreated
	} else if content.SameData(h.before.Data, rev.Data) {
		return nil
	}

	return h.c.record(ctx, rev, h.keep)
}

// recordDeletion records the deletion of e, whose snapshot it keeps so the
// entry can be restored.
func (c *CMS) recordDeletion(ctx context.Context, s storage.Store, e *content.Entry) {
	col, err := s.Collections().Find(ctx, e.Collection)
	if err != nil || !col.Revisions {
		return
	}
	c.record(ctx, content.RevisionOf(e, content.RevisionDeleted), col.KeepRevisions())
}

// record stores a revision with the author and message ctx gives, then
// prunes the subject's revisions to keep. A failure is logged and listed
// by Problems, but does not fail the change, which is already saved.
func (c *CMS) record(ctx context.Context, rev *content.Revision, keep int) *content.Revision {
	if action, ok := ctx.Value(revisionActionKey{}).(content.RevisionAction); ok {
		rev.Action = action
	}
	id, name := revisionAuthor(ctx)
	rev.ActorID, rev.ActorName = revisionText(id, maxRevisionActor), revisionText(name, maxRevisionActor)
	rev.Message = revisionText(cmp.Or(rev.Message, revisionMessage(ctx)), 0)
	rev.CreatedAt = clockNow(ctx).UTC().Truncate(time.Second)
	repo, err := c.RevisionStore()
	if err == nil {
		err = repo.Add(ctx, rev)
	}
	if err != nil {
		c.revisionFailed(ctx, rev.Subject, fmt.Errorf("its revision could not be recorded: %w", err))
		return nil
	}
	if keep > 0 {
		if _, err := repo.Prune(ctx, rev.Subject, keep); err != nil {
			c.revisionFailed(ctx, rev.Subject, fmt.Errorf("its older revisions could not be pruned: %w", err))
		}
	}

	return rev
}

// revisionFailed logs a failure to record a revision and keeps it for
// Problems.
func (c *CMS) revisionFailed(ctx context.Context, subject content.RevisionSubject, err error) {
	msg := fmt.Sprintf("skriveri: the change to %s was saved, but %v", subject, err)
	c.revs.mu.Lock()
	c.revs.failures = append(c.revs.failures, Problem{Path: c.revisionsPath(), Kind: ProblemUnreadable, Message: msg})
	if len(c.revs.failures) > maxRevisionFailures {
		c.revs.failures = c.revs.failures[len(c.revs.failures)-maxRevisionFailures:]
	}
	c.revs.mu.Unlock()
	if c.warn != nil {
		c.warn(msg)
		return
	}
	slog.ErrorContext(ctx, msg, "subject", subject.String())
}

// revisionsPath names where revisions are kept, for problems.
func (c *CMS) revisionsPath() string {
	switch {
	case c.cfg.Revisions != nil:
		return "Config.Revisions"
	case c.usesDatabase():
		if c.cfg.DatabaseConnection != "" {
			return "database connection " + c.cfg.DatabaseConnection + ", table " + database.RevisionsTable
		}
		return "database, table " + database.RevisionsTable
	}

	return c.relPath(c.cfg.RevisionsPath)
}

// RevisionOptions selects a page of revisions.
type RevisionOptions struct {
	// Limit is the most revisions to return: 20 unless set, at most 100.
	Limit int
	// Offset is how many of the newest to skip.
	Offset int
}

// Revisions returns a page of the revisions of an entry or a global set,
// newest first, and how many it has in all. The entry need not exist any
// more; its collection, or the global set, must (else an error matching
// [storage.ErrNotFound]). An actor in ctx needs view on the collection or
// the global set. Their data is normalised by the current blueprint's
// field types, where they accept it.
func (c *CMS) Revisions(ctx context.Context, subject content.RevisionSubject, opts RevisionOptions) ([]*content.Revision, int, error) {
	if err := subject.Check(); err != nil {
		return nil, 0, err
	}
	bp, err := c.subjectBlueprint(ctx, subject)
	if err != nil {
		return nil, 0, err
	}
	repo, err := c.RevisionStore()
	if err != nil {
		return nil, 0, err
	}
	limit := opts.Limit
	if limit <= 0 {
		limit = defaultRevisionsLimit
	}
	limit = min(limit, maxRevisionsLimit)
	total, err := repo.Count(ctx, subject)
	if err != nil {
		return nil, 0, err
	}
	list, err := repo.List(ctx, subject, storage.RevisionPage{Limit: limit, Offset: max(opts.Offset, 0)})
	if err != nil {
		return nil, 0, err
	}
	for _, rev := range list {
		c.normaliseRevision(rev, bp)
	}

	return list, total, nil
}

// subjectBlueprint checks that the actor in ctx may view a subject, and
// returns the blueprint of its collection or global set.
func (c *CMS) subjectBlueprint(ctx context.Context, subject content.RevisionSubject) (*content.Blueprint, error) {
	if subject.Kind == content.SubjectGlobal {
		if err := c.allowGlobals(ctx, content.ActionView, subject.Handle); err != nil {
			return nil, err
		}
		if err := c.checkSite(ctx, subject.Site); err != nil {
			return nil, err
		}
		_, _, bp, err := c.globalSet(ctx, subject.Handle)
		return bp, err
	}
	bp, err := c.Blueprint(ctx, subject.Handle)
	if err != nil {
		return nil, err
	}
	site, known, err := c.entrySubjectSite(ctx, subject)
	if err != nil {
		return nil, err
	}
	if known {
		if err := c.checkSite(ctx, site); err != nil {
			return nil, err
		}
	}

	return bp, nil
}

// entrySubjectSite returns the site of the entry whose revisions subject
// names: the entry's own while it exists, otherwise the site in its newest
// revision's snapshot, so the history of a deleted entry stays in its site.
// An entry's site never changes, so every revision of it holds the same.
// known is false when neither exists: there is nothing to show.
func (c *CMS) entrySubjectSite(ctx context.Context, subject content.RevisionSubject) (site string, known bool, err error) {
	if s, err := c.Store(); err == nil {
		if e, err := s.Entries().Find(ctx, subject.Entry); err == nil {
			return e.Site, true, nil
		}
	}
	repo, err := c.RevisionStore()
	if err != nil {
		return "", false, err
	}
	list, err := repo.List(ctx, subject, storage.RevisionPage{Limit: 1})
	if err != nil {
		return "", false, err
	}
	if len(list) == 0 {
		return "", false, nil
	}

	return list[0].Site, true, nil
}

// normaliseRevision passes a revision's values of the blueprint's fields
// through their field types, as storage does when it reads an entry, so a
// date field's value is a time again, at every depth of a compound value.
// A value its field type refuses, after the blueprint changed, stays as
// stored; in a compound value only the values that fail do (see
// content.FieldTypes.NormalizeStored).
func (c *CMS) normaliseRevision(rev *content.Revision, bp *content.Blueprint) {
	if bp == nil {
		return
	}
	for _, f := range bp.Fields {
		v, ok := rev.Data[f.Handle]
		if !ok || v == nil {
			continue
		}
		rev.Data[f.Handle], _ = c.types.NormalizeStored(f, v)
	}
}

// Revision returns the revision with the given ID, or an error matching
// [storage.ErrNotFound]. An actor in ctx needs view on its collection or
// global set.
func (c *CMS) Revision(ctx context.Context, id string) (*content.Revision, error) {
	rev, _, err := c.revision(ctx, id)

	return rev, err
}

// revision returns a revision, normalised, with its subject's blueprint.
func (c *CMS) revision(ctx context.Context, id string) (*content.Revision, *content.Blueprint, error) {
	repo, err := c.RevisionStore()
	if err != nil {
		return nil, nil, err
	}
	rev, err := repo.Find(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	bp, err := c.subjectBlueprint(ctx, rev.Subject)
	if err != nil {
		return nil, nil, err
	}
	c.normaliseRevision(rev, bp)

	return rev, bp, nil
}

// DeletedEntries returns the entries of a collection that were deleted
// while its revisions were on and have not been restored since, in the
// site ctx works in: for each, the revision of its deletion, whose
// snapshot is the entry as it was, newest first. An actor in ctx needs
// view on the collection and access to the site.
func (c *CMS) DeletedEntries(ctx context.Context, collection string) ([]*content.Revision, error) {
	bp, err := c.Blueprint(ctx, collection)
	if err != nil {
		return nil, err
	}
	site, err := c.scopeSite(ctx, "")
	if err != nil {
		return nil, err
	}
	repo, err := c.RevisionStore()
	if err != nil {
		return nil, err
	}
	list, err := repo.Deleted(ctx, collection)
	if err != nil {
		return nil, err
	}
	s, err := c.Store()
	if err != nil {
		return nil, err
	}
	out := make([]*content.Revision, 0, len(list))
	for _, rev := range list {
		if rev.Site != site {
			continue
		}
		// An entry created again another way, such as by an import, is
		// not deleted.
		if _, err := s.Entries().Find(ctx, rev.Subject.Entry); err == nil {
			continue
		} else if !errors.Is(err, storage.ErrNotFound) {
			return nil, err
		}
		c.normaliseRevision(rev, bp)
		out = append(out, rev)
	}

	return out, nil
}

// RestoreResult is what [CMS.RestoreRevision] did.
type RestoreResult struct {
	// Revision is the revision that was restored.
	Revision *content.Revision
	// Entry is the entry as stored after the restore, for an entry's
	// revision.
	Entry *content.Entry
	// Global is the global set as stored after the restore, for a global
	// set's revision.
	Global *Global
	// Dropped lists the value paths of the revision's values that the
	// blueprint no longer defines, at every depth: a field ("summary"), a
	// child field ("cast.1.since"), or a set whose type the replicator no
	// longer has ("blocks.0"). Top-level fields come first, sorted, then
	// nested values in blueprint order (see [content.PruneData]). Their
	// values were not restored.
	Dropped []string
	// Recreated is set when the restore created a deleted entry again.
	Recreated bool
	// Recorded is the revision the restore recorded (action "restored"),
	// or nil when it changed nothing, the subject's revisions are off, or
	// it could not be recorded.
	Recorded *content.Revision
}

// RestoreConflictError reports a deleted entry that cannot be restored
// because another entry of its collection now has its slug. It matches
// [storage.ErrSlugTaken] with errors.Is.
type RestoreConflictError struct {
	// Revision is the revision that was to be restored.
	Revision string
	// Collection is the entry's collection.
	Collection string
	// Entry is the ID of the deleted entry.
	Entry string
	// Slug is the slug both entries have.
	Slug string
	// HeldBy is the ID of the entry that has the slug now, and
	// HeldByTitle its title.
	HeldBy      string
	HeldByTitle string
}

// Error implements error.
func (e *RestoreConflictError) Error() string {
	return fmt.Sprintf("skriveri: cannot restore deleted entry %s of collection %q: its slug %q is now used by entry %s (%q); change that entry's slug or delete it, then restore again", e.Entry, e.Collection, e.Slug, e.HeldBy, e.HeldByTitle)
}

// ErrorDetails returns the fields of the error for the agent tools' error
// details.
func (e *RestoreConflictError) ErrorDetails() map[string]any {
	return map[string]any{"revision": e.Revision, "collection": e.Collection, "entry": e.Entry, "slug": e.Slug, "held_by": e.HeldBy}
}

// Is reports whether target is [storage.ErrSlugTaken].
func (e *RestoreConflictError) Is(target error) bool { return target == storage.ErrSlugTaken }

// RestoreRevision makes a revision's snapshot the current version of its
// entry or global set again, by saving it through [CMS.SaveEntry] or
// [CMS.SaveGlobal]. So the snapshot is validated against the current
// blueprint, a *content.ValidationError naming what to fix when it no
// longer passes (such as a field that became required), and the actor in
// ctx needs what that save needs: edit on the collection, and publish when
// the entry is published before or after, or edit on the global set.
// Values the blueprint no longer defines, at any depth (a field, a child
// field, or a set of a type the replicator no longer has), are dropped
// and listed in the result. The restore is recorded as a revision with
// the action "restored" and, unless ctx gives a message, one naming the
// revision.
//
// Restoring the revision of a deleted entry creates the entry again with
// its ID, slug, and creation time, which needs create on the collection.
// When another entry has taken its slug in the meantime, it fails with a
// *RestoreConflictError naming that entry, and nothing changes.
func (c *CMS) RestoreRevision(ctx context.Context, id string) (*RestoreResult, error) {
	rev, bp, err := c.revision(ctx, id)
	if err != nil {
		return nil, err
	}
	res := &RestoreResult{Revision: rev}
	// A set of a type the blueprint dropped is restored only when the
	// current version still holds it unchanged: it is then kept as it is,
	// as a save keeps it. Any other is dropped, and listed.
	data, dropped := content.PruneDataKeeping(c.types, bp.Fields, rev.Data, c.currentHeldSets(ctx, rev, bp))
	res.Dropped = dropped
	ctx = context.WithValue(ctx, revisionActionKey{}, content.RevisionRestored)
	if revisionMessage(ctx) == "" {
		ctx = WithRevisionMessage(ctx, fmt.Sprintf("Restored the version of %s (revision %s)", revisionTime(rev.CreatedAt), rev.ID))
	}
	if rev.Subject.Kind == content.SubjectGlobal {
		ctx = c.siteContext(ctx, rev.Subject.Site)
		g, recorded, err := c.saveGlobal(ctx, rev.Subject.Handle, data)
		if err != nil {
			return nil, err
		}
		res.Global, res.Recorded = g, recorded
		return res, nil
	}
	s, err := c.Store()
	if err != nil {
		return nil, err
	}
	// The entry goes back to the site it was in.
	ctx = c.siteContext(ctx, rev.Site)
	e := &content.Entry{
		ID:         rev.Subject.Entry,
		Collection: rev.Subject.Handle,
		Site:       rev.Site,
		Origin:     rev.Origin,
		Slug:       rev.Slug,
		Status:     rev.Status,
		Date:       rev.Date,
		Data:       data,
		CreatedAt:  rev.EntryCreatedAt,
	}
	if _, err := s.Entries().Find(ctx, e.ID); errors.Is(err, storage.ErrNotFound) {
		res.Recreated = true
		if err := c.allowSave(ctx, e); err != nil {
			return nil, err
		}
		holder, err := s.Entries().FindBySlugInSite(ctx, e.Collection, rev.Site, e.Slug)
		switch {
		case err == nil:
			return nil, &RestoreConflictError{Revision: rev.ID, Collection: e.Collection, Entry: e.ID, Slug: e.Slug, HeldBy: holder.ID, HeldByTitle: entryTitle(holder)}
		case !errors.Is(err, storage.ErrNotFound):
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}
	saved, recorded, err := c.saveEntry(ctx, e)
	if err != nil {
		var taken *storage.SlugTakenError
		if res.Recreated && errors.As(err, &taken) && taken.File == "" {
			holder, _ := s.Entries().Find(ctx, taken.ID)
			conflict := &RestoreConflictError{Revision: rev.ID, Collection: e.Collection, Entry: e.ID, Slug: e.Slug, HeldBy: taken.ID}
			if holder != nil {
				conflict.HeldByTitle = entryTitle(holder)
			}
			return nil, conflict
		}
		return nil, err
	}
	res.Entry, res.Recorded = saved, recorded
	if res.Recreated {
		c.repairRestoredPage(ctx, s, saved)
	}

	return res, nil
}

// currentHeldSets returns the sets of a type the blueprint no longer has
// that the current version of a revision's subject holds, or nil when there
// is none, the subject is gone, or it cannot be read.
func (c *CMS) currentHeldSets(ctx context.Context, rev *content.Revision, bp *content.Blueprint) *content.HeldSets {
	s, err := c.Store()
	if err != nil {
		return nil
	}
	if rev.Subject.Kind == content.SubjectGlobal {
		values, err := s.Globals().FindInSite(c.siteContext(ctx, rev.Subject.Site), rev.Subject.Handle, rev.Subject.Site)
		if err != nil {
			return nil
		}
		return content.HeldSetsOf(c.types, bp.Fields, values.Data)
	}
	e, err := s.Entries().Find(ctx, rev.Subject.Entry)
	if err != nil {
		return nil
	}

	return content.HeldSetsOf(c.types, bp.Fields, e.Data)
}

// The versions [CMS.DiffRevision] compares a revision with.
const (
	// AgainstCurrent compares a revision with the current version.
	AgainstCurrent = "current"
	// AgainstPrevious compares a revision with the one before it, so the
	// changes are what the revision's change did.
	AgainstPrevious = "previous"
)

// RevisionDiff compares two versions of an entry or a global set, field
// by field.
type RevisionDiff struct {
	// Revision is the revision compared.
	Revision *content.Revision
	// Against is what it is compared with: [AgainstCurrent],
	// [AgainstPrevious], or another revision's ID.
	Against string
	// Older and Newer are the two versions, in time order. The current
	// version is a Revision with an empty ID. Either is nil when that
	// version does not exist: a first revision has no previous one, and a
	// deleted entry no current one.
	Older, Newer *content.Revision
	// Changes lists how each field differs, from Older to Newer: an
	// entry's slug, status, and date first, then its data's fields in
	// blueprint order, then any others by handle. Values are plain (see
	// [content.PlainData]).
	Changes []content.FieldChange
	// Blueprint is the current blueprint of the subject's collection or
	// global set.
	Blueprint *content.Blueprint
}

// DiffRevision compares a revision with another version of its entry or
// global set: against is [AgainstCurrent] (or empty), [AgainstPrevious],
// or the ID of another revision of the same subject. Long text fields
// (markdown and textarea, and any text of more than one line) are also
// compared line by line. An actor in ctx needs view on the collection or
// global set.
func (c *CMS) DiffRevision(ctx context.Context, id, against string) (*RevisionDiff, error) {
	rev, bp, err := c.revision(ctx, id)
	if err != nil {
		return nil, err
	}
	d := &RevisionDiff{Revision: rev, Against: cmp.Or(against, AgainstCurrent), Blueprint: bp}
	switch d.Against {
	case AgainstCurrent:
		current, err := c.currentVersion(ctx, rev.Subject)
		if err != nil {
			return nil, err
		}
		d.Older, d.Newer = rev, current
	case AgainstPrevious:
		prev, err := c.previousRevision(ctx, rev)
		if err != nil {
			return nil, err
		}
		if prev != nil {
			c.normaliseRevision(prev, bp)
		}
		d.Older, d.Newer = prev, rev
	default:
		other, _, err := c.revision(ctx, d.Against)
		if err != nil {
			return nil, err
		}
		if other.Subject != rev.Subject {
			return nil, fmt.Errorf("skriveri: revision %s is of %s, not of %s as revision %s is: compare revisions of the same entry or global set", other.ID, other.Subject, rev.Subject, rev.ID)
		}
		d.Older, d.Newer = other, rev
		if other.ID > rev.ID {
			d.Older, d.Newer = rev, other
		}
	}
	d.Changes = diffVersions(d.Older, d.Newer, rev.Subject.Kind == content.SubjectEntry, bp)

	return d, nil
}

// currentVersion returns the current version of a subject as a revision
// without an ID, or nil for an entry that no longer exists.
func (c *CMS) currentVersion(ctx context.Context, subject content.RevisionSubject) (*content.Revision, error) {
	if subject.Kind == content.SubjectGlobal {
		if _, err := c.subjectBlueprint(ctx, subject); err != nil {
			return nil, err
		}
		s, err := c.Store()
		if err != nil {
			return nil, err
		}
		values, err := s.Globals().FindInSite(ctx, subject.Handle, subject.Site)
		if err != nil {
			return nil, err
		}
		return &content.Revision{Subject: subject, CreatedAt: values.UpdatedAt, Data: content.CloneData(values.Data)}, nil
	}
	s, err := c.Store()
	if err != nil {
		return nil, err
	}
	e, err := s.Entries().Find(ctx, subject.Entry)
	if errors.Is(err, storage.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	cur := content.RevisionOf(e, "")
	cur.CreatedAt = e.UpdatedAt
	cur.Data = content.CloneData(e.Data)

	return cur, nil
}

// previousRevision returns the revision of the same subject recorded just
// before rev, or nil when rev is the first one kept.
func (c *CMS) previousRevision(ctx context.Context, rev *content.Revision) (*content.Revision, error) {
	repo, err := c.RevisionStore()
	if err != nil {
		return nil, err
	}
	const page = 100
	for offset := 0; ; offset += page {
		list, err := repo.List(ctx, rev.Subject, storage.RevisionPage{Limit: page, Offset: offset})
		if err != nil {
			return nil, err
		}
		for _, r := range list {
			if r.ID < rev.ID {
				return r, nil
			}
		}
		if len(list) < page {
			return nil, nil
		}
	}
}

// diffVersions compares two versions, either of which may be nil.
func diffVersions(older, newer *content.Revision, entry bool, bp *content.Blueprint) []content.FieldChange {
	var changes []content.FieldChange
	if entry {
		attr := func(r *content.Revision, name string) (any, bool) {
			if r == nil {
				return nil, false
			}
			switch name {
			case content.AttrSlug:
				return r.Slug, r.Slug != ""
			case content.AttrStatus:
				return string(r.Status), r.Status != ""
			}
			if r.Date.IsZero() {
				return nil, false
			}
			return r.Date.UTC().Format(time.RFC3339), true
		}
		for _, name := range []string{content.AttrSlug, content.AttrStatus, content.AttrDate} {
			old, hadOld := attr(older, name)
			cur, hasNew := attr(newer, name)
			if ch, ok := content.DiffValue(name, old, hadOld, cur, hasNew, false); ok {
				changes = append(changes, ch)
			}
		}
	}
	var a, b map[string]any
	if older != nil {
		a = older.Data
	}
	if newer != nil {
		b = newer.Data
	}
	long := func(f content.Field, _ string) bool {
		return f.Type == "markdown" || f.Type == "textarea"
	}

	return append(changes, content.DiffFields(a, b, bp.Fields, long)...)
}

// PruneRevisions deletes the revisions of every entry and global set past
// how many its collection or global set keeps (revisions_keep), or past
// keep when it is above 0, and returns how many it deleted. The revisions
// of a collection or global set that no longer exists are kept as they
// are, unless keep is given. An actor in ctx needs the super permission.
func (c *CMS) PruneRevisions(ctx context.Context, keep int) (int, error) {
	if err := c.Authorize(ctx, Ability{Action: "prune", Kind: AbilityRevisions}); err != nil {
		return 0, err
	}
	repo, err := c.RevisionStore()
	if err != nil {
		return 0, err
	}
	s, err := c.Store()
	if err != nil {
		return 0, err
	}
	subjects, err := repo.Subjects(ctx)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, subject := range subjects {
		limit := keep
		if limit <= 0 {
			limit = c.keepFor(ctx, s, subject)
		}
		if limit <= 0 {
			continue
		}
		pruned, err := repo.Prune(ctx, subject, limit)
		n += pruned
		if err != nil {
			return n, err
		}
	}

	return n, nil
}

// keepFor returns how many revisions a subject's collection or global set
// keeps, or 0 (all) when it no longer exists.
func (c *CMS) keepFor(ctx context.Context, s storage.Store, subject content.RevisionSubject) int {
	if subject.Kind == content.SubjectGlobal {
		set, err := s.GlobalSets().Find(ctx, subject.Handle)
		if err != nil {
			return 0
		}
		return set.KeepRevisions()
	}
	col, err := s.Collections().Find(ctx, subject.Handle)
	if err != nil {
		return 0
	}

	return col.KeepRevisions()
}

// revisionsOn reports whether any collection or global set records
// revisions.
func revisionsOn(ctx context.Context, s storage.Store) bool {
	if cols, err := s.Collections().All(ctx); err == nil {
		for _, col := range cols {
			if col.Revisions {
				return true
			}
		}
	}
	if sets, err := s.GlobalSets().All(ctx); err == nil {
		for _, set := range sets {
			if set.Revisions {
				return true
			}
		}
	}

	return false
}

// revisionProblems lists what is wrong with the revisions, for Problems:
// revisions that cannot be read, a place they cannot be written to while
// a collection or global set records them, and changes whose revision
// could not be recorded.
func (c *CMS) revisionProblems(ctx context.Context, s storage.Store) []Problem {
	c.revs.mu.Lock()
	out := slices.Clone(c.revs.failures)
	c.revs.mu.Unlock()
	on := revisionsOn(ctx, s)
	if !on && c.cfg.Revisions == nil {
		// Nothing records revisions; report old ones only where they are
		// files that are still there.
		if c.usesDatabase() {
			return out
		}
		if _, err := os.Stat(c.cfg.RevisionsPath); err != nil {
			return out
		}
	}
	repo, err := c.RevisionStore()
	if err != nil {
		return append(out, Problem{Path: c.revisionsPath(), Kind: ProblemUnreadable, Message: err.Error()})
	}
	checker, ok := repo.(storage.RevisionChecker)
	if !ok {
		return out
	}
	found, err := checker.CheckRevisions(ctx)
	if err != nil {
		msg := fmt.Sprintf("skriveri: cannot read the revisions: %v", err)
		if c.usesDatabase() {
			msg += "; run migrate to create the " + database.RevisionsTable + " table"
		}
		return append(out, Problem{Path: c.revisionsPath(), Kind: ProblemUnreadable, Message: msg})
	}
	for _, p := range found {
		switch {
		case p.Unwritable && on:
			out = append(out, c.problem(p.Path, ProblemUnreadable, fmt.Sprintf("skriveri: revisions can't be written to %s: %v; changes are saved, but their revisions are not recorded: make the directory writable, or set SKRIVERI_REVISIONS_PATH to one that is", c.relPath(p.Path), p.Err)))
		case !p.Unwritable:
			out = append(out, c.problem(p.Path, ProblemUnreadable, fmt.Sprintf("%v; the revision is left out of the history: fix the file, or delete it", strings.TrimSuffix(p.Err.Error(), "."))))
		}
	}

	return out
}

// droppedNote words the values a restore left out for a person: the paths
// are those of [RestoreResult.Dropped], so they may name a field, a child
// field of a group or row, or a set, and a number is a row's or set's
// position counting from 0.
func droppedNote(paths []string) string {
	return "Not restored, because the blueprint no longer defines these values (a number is the position of a row or set, counting from 0): " + strings.Join(paths, ", ")
}
