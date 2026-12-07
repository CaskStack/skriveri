package flatfile

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// Revisions is the flat-file revision repository. It implements
// [storage.RevisionRepository] and [storage.RevisionChecker]; its methods
// are safe for concurrent use, also by several processes sharing the
// directory.
//
// Revisions are history, not content, so they live in a directory of
// their own, outside the content directory: Git already versions
// flat-file content, and committing a snapshot of every save would be
// noise. Each revision is one YAML file, written atomically:
//
//	<dir>/entries/<collection>/<entry id>/<revision id>.yaml
//	<dir>/globals/<handle>/<revision id>.yaml           the default site's values
//	<dir>/globals/<handle>/<site>/<revision id>.yaml    another site's values
//
// A file holds the revision's id, subject, action, created_at, actor,
// message, and snapshot, with keys in a fixed order and the data's keys
// sorted. Nothing is cached but where each revision's file is, so
// revisions written by another process are seen at once.
type Revisions struct {
	dir string
	now func() time.Time

	// mu guards paths and checked.
	mu sync.Mutex
	// paths maps revision IDs to their files, as last seen.
	paths map[string]string
	// checked caches CheckRevisions' verdict on each file by its
	// modification time and size.
	checked map[string]checkedFile
}

type checkedFile struct {
	modTime time.Time
	size    int64
	err     error
}

var (
	_ storage.RevisionRepository = (*Revisions)(nil)
	_ storage.RevisionChecker    = (*Revisions)(nil)
)

// RevisionsOption configures [Revisions].
type RevisionsOption func(*Revisions)

// WithRevisionsClock sets the function that supplies the current time for
// revisions' CreatedAt. It is time.Now unless set.
func WithRevisionsClock(now func() time.Time) RevisionsOption {
	return func(r *Revisions) { r.now = now }
}

// NewRevisions returns a revision repository that keeps its files in dir.
// The directory is created by the first revision added, so a missing
// directory is an empty repository.
func NewRevisions(dir string, opts ...RevisionsOption) *Revisions {
	r := &Revisions{dir: filepath.Clean(dir), now: time.Now, paths: map[string]string{}, checked: map[string]checkedFile{}}
	for _, opt := range opts {
		opt(r)
	}

	return r
}

// Dir returns the directory the revisions live in.
func (r *Revisions) Dir() string { return r.dir }

// subjectDir returns the directory of a subject's revisions. The subject
// must have been checked, so its handle and ID are safe path elements.
func (r *Revisions) subjectDir(s content.RevisionSubject) string {
	if s.Kind == content.SubjectEntry {
		return filepath.Join(r.dir, "entries", s.Handle, s.Entry)
	}

	if s.Site != "" {
		return filepath.Join(r.dir, "globals", s.Handle, s.Site)
	}
	return filepath.Join(r.dir, "globals", s.Handle)
}

// Add stores a revision, as [storage.RevisionRepository.Add] describes.
func (r *Revisions) Add(ctx context.Context, rev *content.Revision) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if rev == nil {
		return errors.New("skriveri: cannot add a nil revision")
	}
	if err := rev.Check(); err != nil {
		return err
	}
	c := rev.Clone()
	if c.ID == "" {
		c.ID = content.NewID()
	}
	if c.CreatedAt.IsZero() {
		c.CreatedAt = r.now()
	}
	c.CreatedAt = c.CreatedAt.UTC().Truncate(time.Second)
	c.Data = content.PlainData(c.Data)
	path := filepath.Join(r.subjectDir(c.Subject), c.ID+".yaml")
	if _, err := os.Stat(path); err == nil {
		// Revisions never change: the stored one stays.
		rev.ID, rev.CreatedAt = c.ID, c.CreatedAt
		return nil
	}
	data, err := renderRevision(c)
	if err != nil {
		return fmt.Errorf("skriveri: cannot write revision %s of %s: %w", c.ID, c.Subject, err)
	}
	if err := content.WriteFileAtomic(path, data); err != nil {
		return fmt.Errorf("skriveri: cannot write revision %s of %s to %s: %w", c.ID, c.Subject, path, err)
	}
	r.mu.Lock()
	r.paths[c.ID] = path
	r.mu.Unlock()
	rev.ID, rev.CreatedAt = c.ID, c.CreatedAt

	return nil
}

// Find returns the revision with the given ID.
func (r *Revisions) Find(ctx context.Context, id string) (*content.Revision, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	notFound := &storage.NotFoundError{Kind: content.KindRevision, Key: id}
	if !content.ValidID(id) {
		return nil, notFound
	}
	r.mu.Lock()
	path, ok := r.paths[id]
	r.mu.Unlock()
	if ok {
		rev, err := readRevision(path)
		if err == nil {
			return rev, nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
	}
	// Not seen yet, or moved or pruned since: look again.
	if err := r.index(); err != nil {
		return nil, err
	}
	r.mu.Lock()
	path, ok = r.paths[id]
	r.mu.Unlock()
	if !ok {
		return nil, notFound
	}
	rev, err := readRevision(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, notFound
	}

	return rev, err
}

// index walks the directory and records where every revision's file is.
func (r *Revisions) index() error {
	paths := map[string]string{}
	err := r.walk(func(path, id string) error {
		paths[id] = path
		return nil
	})
	if err != nil {
		return err
	}
	r.mu.Lock()
	r.paths = paths
	r.mu.Unlock()

	return nil
}

// walk calls fn for every revision file, by path and ID.
func (r *Revisions) walk(fn func(path, id string) error) error {
	subjects, err := r.Subjects(context.Background())
	if err != nil {
		return err
	}
	for _, s := range subjects {
		ids, err := r.ids(s)
		if err != nil {
			return err
		}
		for _, id := range ids {
			if err := fn(filepath.Join(r.subjectDir(s), id+".yaml"), id); err != nil {
				return err
			}
		}
	}

	return nil
}

// ids returns the IDs of a subject's revision files, newest first.
func (r *Revisions) ids(s content.RevisionSubject) ([]string, error) {
	entries, err := os.ReadDir(r.subjectDir(s))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("skriveri: cannot list the revisions of %s: %w", s, err)
	}
	var ids []string
	for _, e := range entries {
		id, ok := strings.CutSuffix(e.Name(), ".yaml")
		if ok && !e.IsDir() && content.ValidID(id) {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	slices.Reverse(ids)

	return ids, nil
}

// List returns a subject's revisions, newest first. A file that cannot be
// read is skipped; [Revisions.CheckRevisions] reports it.
func (r *Revisions) List(ctx context.Context, s content.RevisionSubject, page storage.RevisionPage) ([]*content.Revision, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := s.Check(); err != nil {
		return nil, err
	}
	ids, err := r.ids(s)
	if err != nil {
		return nil, err
	}
	start := min(max(page.Offset, 0), len(ids))
	end := len(ids)
	if page.Limit > 0 {
		end = min(start+page.Limit, end)
	}

	return r.read(s, ids[start:end]), nil
}

// read reads a subject's revisions with the given IDs, in that order,
// skipping those that cannot be read.
func (r *Revisions) read(s content.RevisionSubject, ids []string) []*content.Revision {
	out := make([]*content.Revision, 0, len(ids))
	for _, id := range ids {
		path := filepath.Join(r.subjectDir(s), id+".yaml")
		rev, err := readRevision(path)
		if err != nil {
			continue
		}
		r.mu.Lock()
		r.paths[id] = path
		r.mu.Unlock()
		out = append(out, rev)
	}

	return out
}

// Count returns how many revision files a subject has.
func (r *Revisions) Count(ctx context.Context, s content.RevisionSubject) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if err := s.Check(); err != nil {
		return 0, err
	}
	ids, err := r.ids(s)

	return len(ids), err
}

// Prune deletes a subject's revisions but the newest keep.
func (r *Revisions) Prune(ctx context.Context, s content.RevisionSubject, keep int) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if err := s.Check(); err != nil {
		return 0, err
	}
	if keep <= 0 {
		return 0, nil
	}
	ids, err := r.ids(s)
	if err != nil || len(ids) <= keep {
		return 0, err
	}
	n := 0
	for _, id := range ids[keep:] {
		err := os.Remove(filepath.Join(r.subjectDir(s), id+".yaml"))
		switch {
		case err == nil:
			n++
		case errors.Is(err, fs.ErrNotExist):
			// Another process pruned it first.
		default:
			return n, fmt.Errorf("skriveri: cannot prune revision %s of %s: %w", id, s, err)
		}
		r.mu.Lock()
		delete(r.paths, id)
		r.mu.Unlock()
	}

	return n, nil
}

// Deleted returns the deletions that are the newest revision of their
// entry in a collection, newest first.
func (r *Revisions) Deleted(ctx context.Context, collection string) ([]*content.Revision, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !content.ValidHandle(collection) {
		return nil, fmt.Errorf("skriveri: collection handle %q is invalid: %s", collection, content.HandleRule)
	}
	entries, err := subdirs(filepath.Join(r.dir, "entries", collection))
	if err != nil {
		return nil, err
	}
	out := []*content.Revision{}
	for _, id := range entries {
		if !content.ValidID(id) {
			continue
		}
		s := content.EntrySubject(collection, id)
		ids, err := r.ids(s)
		if err != nil {
			return nil, err
		}
		// The newest revision that can be read.
		for _, rid := range ids {
			if list := r.read(s, []string{rid}); len(list) > 0 {
				if list[0].Action == content.RevisionDeleted {
					out = append(out, list[0])
				}
				break
			}
		}
	}
	slices.SortFunc(out, func(a, b *content.Revision) int { return strings.Compare(b.ID, a.ID) })

	return out, nil
}

// Subjects returns every subject that has revision files.
func (r *Revisions) Subjects(ctx context.Context) ([]content.RevisionSubject, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	out := []content.RevisionSubject{}
	collections, err := subdirs(filepath.Join(r.dir, "entries"))
	if err != nil {
		return nil, err
	}
	for _, col := range collections {
		if !content.ValidHandle(col) {
			continue
		}
		ids, err := subdirs(filepath.Join(r.dir, "entries", col))
		if err != nil {
			return nil, err
		}
		for _, id := range ids {
			s := content.EntrySubject(col, id)
			if s.Check() != nil {
				continue
			}
			if revs, err := r.ids(s); err != nil {
				return nil, err
			} else if len(revs) > 0 {
				out = append(out, s)
			}
		}
	}
	globals, err := subdirs(filepath.Join(r.dir, "globals"))
	if err != nil {
		return nil, err
	}
	for _, handle := range globals {
		s := content.GlobalSubject(handle)
		if s.Check() != nil {
			continue
		}
		if revs, err := r.ids(s); err != nil {
			return nil, err
		} else if len(revs) > 0 {
			out = append(out, s)
		}
		sites, err := subdirs(filepath.Join(r.dir, "globals", handle))
		if err != nil {
			return nil, err
		}
		for _, site := range sites {
			s := content.GlobalSiteSubject(handle, site)
			if s.Check() != nil {
				continue
			}
			if revs, err := r.ids(s); err != nil {
				return nil, err
			} else if len(revs) > 0 {
				out = append(out, s)
			}
		}
	}

	return out, nil
}

// subdirs returns the names of a directory's subdirectories, sorted; none
// when it does not exist.
func subdirs(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("skriveri: cannot list the revisions in %s: %w", dir, err)
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			out = append(out, e.Name())
		}
	}
	slices.Sort(out)

	return out, nil
}

// CheckRevisions reports revision files that cannot be read, and a
// directory revisions cannot be written to. Each file is parsed once per
// modification.
func (r *Revisions) CheckRevisions(ctx context.Context) ([]storage.RevisionProblem, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var out []storage.RevisionProblem
	if err := writable(r.dir); err != nil {
		out = append(out, storage.RevisionProblem{Path: r.dir, Err: err, Unwritable: true})
	}
	seen := map[string]bool{}
	err := filepath.WalkDir(r.dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if path == r.dir && (errors.Is(err, fs.ErrNotExist) || len(out) > 0) {
				// No revisions yet, or a directory that is already
				// reported as one that can't be written.
				return filepath.SkipDir
			}
			out = append(out, storage.RevisionProblem{Path: path, Err: err})
			return nil
		}
		if d.IsDir() {
			if path != r.dir && strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(d.Name(), ".yaml") || strings.HasPrefix(d.Name(), ".") {
			return nil
		}
		seen[path] = true
		info, err := d.Info()
		if err != nil {
			return nil
		}
		r.mu.Lock()
		cached, ok := r.checked[path]
		r.mu.Unlock()
		if !ok || !cached.modTime.Equal(info.ModTime()) || cached.size != info.Size() {
			_, rerr := readRevision(path)
			cached = checkedFile{modTime: info.ModTime(), size: info.Size(), err: rerr}
			r.mu.Lock()
			r.checked[path] = cached
			r.mu.Unlock()
		}
		if cached.err != nil {
			out = append(out, storage.RevisionProblem{Path: path, Err: cached.err})
		}
		return nil
	})
	r.mu.Lock()
	for path := range r.checked {
		if !seen[path] {
			delete(r.checked, path)
		}
	}
	r.mu.Unlock()

	return out, err
}

// writable checks that files can be written in dir, or, when it does not
// exist yet, in the nearest directory above it, where it would be created.
func writable(dir string) error {
	probe := dir
	for {
		fi, err := os.Stat(probe)
		if err == nil {
			if !fi.IsDir() {
				return fmt.Errorf("%s is a file, not a directory", probe)
			}
			break
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		parent := filepath.Dir(probe)
		if parent == probe {
			return fmt.Errorf("no directory above %s exists", dir)
		}
		probe = parent
	}
	f, err := os.CreateTemp(probe, ".skriveri-check-*")
	if err != nil {
		return err
	}
	name := f.Name()
	f.Close()

	return os.Remove(name)
}

// revisionFile is a revision file's keys, in file order, as they are read.
type revisionFile struct {
	ID             string         `yaml:"id"`
	Subject        string         `yaml:"subject"`
	Collection     string         `yaml:"collection"`
	Entry          string         `yaml:"entry"`
	Global         string         `yaml:"global"`
	Site           string         `yaml:"site"`
	Origin         string         `yaml:"origin"`
	Action         string         `yaml:"action"`
	CreatedAt      string         `yaml:"created_at"`
	ActorID        string         `yaml:"actor_id"`
	ActorName      string         `yaml:"actor_name"`
	Message        string         `yaml:"message"`
	Slug           string         `yaml:"slug"`
	Status         string         `yaml:"status"`
	Date           string         `yaml:"date"`
	EntryCreatedAt string         `yaml:"entry_created_at"`
	Data           map[string]any `yaml:"data"`
}

// renderRevision writes a revision as YAML, keys in a fixed order: id,
// subject, collection and entry (or global), the site and origin when
// set, action, created_at, the
// actor and message when set, then an entry's slug, status, date (when
// set), and entry_created_at, and last data, its keys sorted.
func renderRevision(rev *content.Revision) ([]byte, error) {
	m := &yaml.Node{Kind: yaml.MappingNode}
	add := func(key string, n *yaml.Node) { m.Content = append(m.Content, scalar(key), n) }
	str := func(key, value string) {
		n := &yaml.Node{}
		_ = n.Encode(value)
		add(key, n)
	}
	add("id", scalar(rev.ID))
	add("subject", scalar(rev.Subject.Kind))
	if rev.Subject.Kind == content.SubjectEntry {
		add("collection", scalar(rev.Subject.Handle))
		add("entry", scalar(rev.Subject.Entry))
		if rev.Site != "" {
			add("site", scalar(rev.Site))
		}
		if rev.Origin != "" {
			add("origin", scalar(rev.Origin))
		}
	} else {
		add("global", scalar(rev.Subject.Handle))
		if rev.Subject.Site != "" {
			add("site", scalar(rev.Subject.Site))
		}
	}
	add("action", scalar(string(rev.Action)))
	add("created_at", timestampNode(formatTime(rev.CreatedAt)))
	if rev.ActorID != "" {
		str("actor_id", rev.ActorID)
	}
	if rev.ActorName != "" {
		str("actor_name", rev.ActorName)
	}
	if rev.Message != "" {
		str("message", rev.Message)
	}
	if rev.Subject.Kind == content.SubjectEntry {
		str("slug", rev.Slug)
		add("status", scalar(string(rev.Status)))
		if !rev.Date.IsZero() {
			add("date", timestampNode(formatTime(rev.Date)))
		}
		if !rev.EntryCreatedAt.IsZero() {
			add("entry_created_at", timestampNode(formatTime(rev.EntryCreatedAt)))
		}
	}
	data := &yaml.Node{Kind: yaml.MappingNode}
	for _, k := range content.SortedKeys(rev.Data) {
		n := &yaml.Node{}
		if err := n.Encode(rev.Data[k]); err != nil {
			return nil, fmt.Errorf("data field %q: %w", k, err)
		}
		data.Content = append(data.Content, scalar(k), n)
	}
	if len(data.Content) == 0 {
		data.Style = yaml.FlowStyle
	}
	add("data", data)
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(m); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}

	return buf.Bytes(), nil
}

// readRevision reads a revision file, checking that it is where its
// subject and ID say it belongs.
func readRevision(path string) (*content.Revision, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	rev, err := parseRevision(raw)
	if err != nil {
		return nil, fmt.Errorf("skriveri: revision file %s cannot be read: %w", path, err)
	}
	dir, name := filepath.Split(path)
	want := filepath.Join("globals", rev.Subject.Handle)
	if rev.Subject.Site != "" {
		want = filepath.Join(want, rev.Subject.Site)
	}
	if rev.Subject.Kind == content.SubjectEntry {
		want = filepath.Join("entries", rev.Subject.Handle, rev.Subject.Entry)
	}
	if name != rev.ID+".yaml" || !strings.HasSuffix(filepath.Clean(dir), want) {
		return nil, fmt.Errorf("skriveri: revision file %s holds revision %s of %s, which belongs in %s", path, rev.ID, rev.Subject, filepath.Join(want, rev.ID+".yaml"))
	}

	return rev, nil
}

// parseRevision reads a revision from YAML.
func parseRevision(raw []byte) (*content.Revision, error) {
	var f revisionFile
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	if err := dec.Decode(&f); err != nil {
		return nil, err
	}
	rev := &content.Revision{
		ID:        f.ID,
		Action:    content.RevisionAction(f.Action),
		ActorID:   f.ActorID,
		ActorName: f.ActorName,
		Message:   f.Message,
		Slug:      f.Slug,
		Status:    content.Status(f.Status),
	}
	switch f.Subject {
	case content.SubjectEntry:
		rev.Subject = content.EntrySubject(f.Collection, f.Entry)
		rev.Site, rev.Origin = f.Site, f.Origin
	case content.SubjectGlobal:
		rev.Subject = content.GlobalSiteSubject(f.Global, f.Site)
	default:
		return nil, fmt.Errorf("subject %q is not %q or %q", f.Subject, content.SubjectEntry, content.SubjectGlobal)
	}
	if !content.ValidID(rev.ID) {
		return nil, fmt.Errorf("id %q is not a revision ID", f.ID)
	}
	var err error
	if rev.CreatedAt, err = parseOptionalTime("created_at", f.CreatedAt); err != nil {
		return nil, err
	}
	if rev.CreatedAt.IsZero() {
		return nil, errors.New("created_at is missing")
	}
	if rev.Date, err = parseOptionalTime("date", f.Date); err != nil {
		return nil, err
	}
	if rev.EntryCreatedAt, err = parseOptionalTime("entry_created_at", f.EntryCreatedAt); err != nil {
		return nil, err
	}
	rev.Data = make(map[string]any, len(f.Data))
	for k, v := range f.Data {
		rev.Data[k] = content.PlainValue(v)
	}
	if err := rev.Check(); err != nil {
		return nil, errors.New(strings.TrimPrefix(err.Error(), "skriveri: "))
	}

	return rev, nil
}

func parseOptionalTime(key, s string) (time.Time, error) {
	if s == "" {
		return time.Time{}, nil
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return time.Time{}, fmt.Errorf("%s %q is not an RFC 3339 time", key, s)
	}

	return t.UTC(), nil
}
