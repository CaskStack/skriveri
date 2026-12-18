package flatfile

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"time"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// errNoEntries is returned by entry writes on a store opened WithoutEntries.
var errNoEntries = errors.New("skriveri: this flat-file store was opened WithoutEntries and holds configuration only; save and delete entries through the entry repository in use, such as the database driver's")

// entryRepo implements storage.EntryRepository.
type entryRepo struct{ s *Store }

func (r entryRepo) Find(ctx context.Context, id string) (*content.Entry, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	r.s.mu.RLock()
	defer r.s.mu.RUnlock()
	rec, ok := r.s.idx.entries[id]
	if !ok {
		return nil, &storage.NotFoundError{Kind: "entry", Key: id}
	}
	return rec.entry.Clone(), nil
}

func (r entryRepo) FindBySlug(ctx context.Context, collection, slug string) (*content.Entry, error) {
	return r.FindBySlugInSite(ctx, collection, "", slug)
}

func (r entryRepo) FindBySlugInSite(ctx context.Context, collection, site, slug string) (*content.Entry, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	r.s.mu.RLock()
	defer r.s.mu.RUnlock()
	if id, ok := r.s.idx.slugOwner(collection, site, slug); ok {
		return r.s.idx.entries[id].entry.Clone(), nil
	}
	return nil, &storage.NotFoundError{Kind: "entry", Key: storage.SlugKey(collection, site, slug)}
}

// matching returns the index's entries that match q, sorted but not
// paginated. It must be called with mu held.
func (r entryRepo) matching(q content.EntryQuery) ([]*content.Entry, error) {
	if err := q.Validate(); err != nil {
		return nil, err
	}
	idx := r.s.idx
	c, ok := idx.collections[q.Collection]
	if !ok {
		return nil, &storage.NotFoundError{Kind: "collection", Key: q.Collection}
	}
	// The blueprint lets a search look inside compound fields. Their
	// values are walked entry by entry, as the evaluator does: a search
	// over a compound field costs time in proportion to the size of the
	// collection's compound values.
	bp := idx.blueprintFor(c)
	var out []*content.Entry
	for site, slugs := range idx.slugs[q.Collection] {
		if q.Site != content.AllSites && site != q.Site {
			continue
		}
		for _, id := range slugs {
			if e := idx.entries[id].entry; q.MatchWith(e, r.s.types, bp) {
				out = append(out, e)
			}
		}
	}
	return out, nil
}

func (r entryRepo) Query(ctx context.Context, q content.EntryQuery) ([]*content.Entry, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	r.s.mu.RLock()
	defer r.s.mu.RUnlock()
	found, err := r.matching(q)
	if err != nil {
		return nil, err
	}
	q.Sort(found)
	found = q.Paginate(found)
	out := make([]*content.Entry, len(found))
	for i, e := range found {
		out[i] = e.Clone()
	}
	return out, nil
}

func (r entryRepo) Count(ctx context.Context, q content.EntryQuery) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	r.s.mu.RLock()
	defer r.s.mu.RUnlock()
	found, err := r.matching(q)
	return len(found), err
}

// Reindex implements [storage.EntryReindexer]. The flat-file driver keeps
// no search index, so it has nothing to rebuild and reports zero; an
// unknown collection is still a *storage.NotFoundError.
func (r entryRepo) Reindex(ctx context.Context, collection string) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if collection == "" {
		return 0, nil
	}
	r.s.mu.RLock()
	defer r.s.mu.RUnlock()
	if _, ok := r.s.idx.collections[collection]; !ok {
		return 0, &storage.NotFoundError{Kind: "collection", Key: collection}
	}

	return 0, nil
}

var _ storage.EntryReindexer = entryRepo{}

func (r entryRepo) CountItems(ctx context.Context, q content.EntryQuery, field string) (map[string]int, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	r.s.mu.RLock()
	defer r.s.mu.RUnlock()
	found, err := r.matching(q)
	if err != nil {
		return nil, err
	}
	return content.CountItems(found, field), nil
}

func (r entryRepo) Save(ctx context.Context, e *content.Entry) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if e == nil {
		return errors.New("skriveri: cannot save a nil entry")
	}
	s := r.s
	if s.noEntries {
		return errNoEntries
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	ent := e.Clone()
	if ent.Status == "" {
		ent.Status = content.StatusPublished
	}
	if !ent.Date.IsZero() {
		ent.Date = ent.Date.UTC().Truncate(time.Second)
	}
	if err := ent.Check(); err != nil {
		return err
	}
	idx := s.idx // Only writers replace or change idx, and we hold writeMu.
	c, ok := idx.collections[ent.Collection]
	if !ok {
		return &storage.NotFoundError{Kind: "collection", Key: ent.Collection}
	}
	bp := idx.blueprintFor(c)

	var existing *record
	var kept keptSets
	if ent.ID == "" {
		ent.ID = content.NewID()
	} else {
		existing = idx.entries[ent.ID]
		if existing != nil {
			kept = existing.kept
		}
	}
	if err := s.checkEntryVersion(ctx, existing); err != nil {
		return err
	}
	if id, taken := idx.slugOwner(ent.Collection, ent.Site, ent.Slug); taken && id != ent.ID {
		return &storage.SlugTakenError{Collection: ent.Collection, Site: ent.Site, Slug: ent.Slug, ID: id}
	}
	path, err := s.writableEntryPath(ent.Collection, ent.Site, ent.Slug)
	if err != nil {
		return err
	}
	// A file the index skipped (it could not be read, or its ID is another
	// file's) still holds the slug: writing would replace it.
	if existing == nil || existing.path != path {
		if taken, err := fileExists(path); err != nil {
			return fmt.Errorf("skriveri: cannot check for a file at %s: %w", path, err)
		} else if taken {
			return &storage.SlugTakenError{Collection: ent.Collection, Site: ent.Site, Slug: ent.Slug, File: path}
		}
	}
	now := s.now().UTC().Truncate(time.Second)

	if existing != nil {
		ent.CreatedAt = existing.entry.CreatedAt
		ent.UpdatedAt = existing.entry.UpdatedAt
		// Compare what each would write rather than the file itself, so a
		// save that changes nothing leaves a hand-written file, whose keys
		// may come in another order or carry comments, as it is.
		same, err := render(ent, bp, s.types, kept)
		if err != nil {
			return err
		}
		was, err := render(existing.entry, bp, s.types, kept)
		if err != nil {
			return err
		}
		if path == existing.path && bytes.Equal(same, was) {
			writeBack(e, ent)
			return nil
		}
		ent.UpdatedAt = now
	} else {
		if ent.CreatedAt.IsZero() {
			ent.CreatedAt = now
		} else {
			ent.CreatedAt = ent.CreatedAt.UTC().Truncate(time.Second)
		}
		ent.UpdatedAt = now
	}

	raw, err := render(ent, bp, s.types, kept)
	if err != nil {
		return err
	}
	// Parse what will be written, so the index holds exactly what a reload
	// would read.
	p, err := parse(raw, ent.Collection, ent.Site, ent.Slug, bp, s.types)
	if err != nil {
		return fmt.Errorf("skriveri: entry %q in collection %q could not be read back after rendering: %w", ent.Slug, ent.Collection, err)
	}
	if err := content.WriteFileAtomic(path, raw); err != nil {
		return fmt.Errorf("skriveri: cannot write entry %q in collection %q: %w", ent.Slug, ent.Collection, err)
	}
	if existing != nil && existing.path != path {
		if err := os.Remove(existing.path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("skriveri: entry %q was written to %s but its old file %s could not be removed: %w", ent.Slug, path, existing.path, err)
		}
	}

	rec := &record{entry: p.entry, path: path, raw: raw, kept: p.kept}
	s.mu.Lock()
	if existing != nil {
		idx.remove(existing)
		delete(idx.problems, existing.path)
	}
	idx.put(rec)
	delete(idx.problems, path)
	idx.warn(path, p.warnings...)
	s.mu.Unlock()
	writeBack(e, ent)
	s.noteOwn(path)
	if existing != nil {
		s.noteOwn(existing.path)
	}
	s.changed()
	if existing != nil && existing.path != path {
		s.written(ctx, existing.path, path)
	} else {
		s.written(ctx, path)
	}
	return nil
}

// fileExists reports whether something is at path.
func fileExists(path string) (bool, error) {
	_, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

// fileUnchanged reports whether the file at path still holds raw, the
// bytes the index read or wrote there. A file that is gone has changed.
func fileUnchanged(path string, raw []byte) (bool, error) {
	now, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("skriveri: cannot read %s to check its version: %w", path, err)
	}
	return bytes.Equal(now, raw), nil
}

// writeBack copies the attributes Save assigns to the caller's entry.
func writeBack(dst, src *content.Entry) {
	dst.ID = src.ID
	dst.Status = src.Status
	dst.Date = src.Date
	dst.CreatedAt = src.CreatedAt
	dst.UpdatedAt = src.UpdatedAt
}

func (r entryRepo) Delete(ctx context.Context, id string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s := r.s
	if s.noEntries {
		return errNoEntries
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	rec, ok := s.idx.entries[id]
	if err := s.checkEntryVersion(ctx, rec); err != nil {
		return err
	}
	if !ok {
		return &storage.NotFoundError{Kind: "entry", Key: id}
	}
	if err := os.Remove(rec.path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("skriveri: cannot delete entry %s: %w", id, err)
	}
	s.mu.Lock()
	s.idx.remove(rec)
	delete(s.idx.problems, rec.path)
	s.mu.Unlock()
	s.noteOwn(rec.path)
	s.changed()
	s.written(ctx, rec.path)
	return nil
}

// checkEntryVersion checks a protected write against the entry as its
// file now holds it, not only as the index last read it, so a change
// another process made since the last scan is a conflict rather than
// silently replaced. The index and its records are stable while the
// writer holds writeMu.
func (s *Store) checkEntryVersion(ctx context.Context, rec *record) error {
	if _, guarded := storage.ExpectedVersion(ctx); !guarded {
		return nil
	}
	var current *content.Entry
	if rec != nil {
		var err error
		if current, err = s.entryOnDisk(rec); err != nil {
			return err
		}
	}
	return storage.CheckVersion(ctx, storage.EntryVersion(current))
}

// entryOnDisk returns the entry rec's file holds now: rec's own entry
// while the file is as the index read or wrote it, nil once the file is
// gone or no longer holds that entry, and otherwise the file read again.
func (s *Store) entryOnDisk(rec *record) (*content.Entry, error) {
	raw, err := os.ReadFile(rec.path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("skriveri: cannot read entry %s at %s to check its version: %w", rec.entry.ID, rec.path, err)
	}
	if bytes.Equal(raw, rec.raw) {
		return rec.entry, nil
	}
	c, ok := s.idx.collections[rec.entry.Collection]
	if !ok {
		return nil, nil
	}
	p, err := parse(raw, rec.entry.Collection, rec.entry.Site, rec.entry.Slug, s.idx.blueprintFor(c), s.types)
	if err != nil || p.entry.ID != rec.entry.ID {
		return nil, nil
	}
	return p.entry, nil
}

// SupportsVersionedWrites reports atomic version checks within one store.
func (entryRepo) SupportsVersionedWrites() bool { return true }
