// Package flatfile is Skriveri's flat-file storage driver.
//
// Content lives under a root directory, normally the application's
// content/ directory:
//
//	fieldsets/<handle>.yaml            reusable blueprint fields
//	blueprints/<handle>.yaml           blueprint definitions
//	collections/<handle>.yaml          collection definitions
//	collections/<handle>/<slug>.md     one entry per file, in the default site
//	collections/<handle>/<site>/<slug>.md  an entry of another site
//	taxonomies/<handle>.yaml           taxonomy definitions
//	taxonomies/<handle>/<slug>.md      a term's stored data, one per file
//	globals/<handle>.yaml              global set definitions
//	globals/<handle>/values.yaml       a global set's values, in the default site
//	globals/<handle>/<site>.yaml       its values in another site
//	trees/[<site>/]<collection>.yaml   page trees
//	navigation/[<site>/]<handle>.yaml  navigation menus
//	forms/<handle>.yaml                form definitions
//
// An entry file is Markdown with YAML front matter. The front matter keys
// come in a fixed order: id, origin (when set), status, date (when set),
// created_at, updated_at, then data fields in blueprint order, then any
// other data fields sorted by key. The "content" field is the file body
// rather than a front matter key, unless the blueprint defines "content"
// as a field of a type other than markdown. The slug is the file name.
//
// The site is the directory: an entry directly in its collection's
// directory is in the default site, whose handle the store never needs to
// know (an [content.Entry] keeps the default site as an empty Site), and
// one in a subdirectory is in the site that subdirectory is named after.
// So adding sites to an installation that had none moves no file. The site
// is never written in the front matter.
//
// Files may be written by hand or by an agent: a file without an id (or
// without timestamps) is given them on load, and a missing status means
// published. Giving a file its id rewrites it in exactly the form a save
// writes (the key order above), so the next save leaves it as it is; the
// rewrite drops comments and formatting in its front matter. A file whose
// body is ignored (see [Store.Problems]) only has the missing keys inserted
// at the top of its front matter, so nothing in it is lost.
//
// The store keeps an in-memory index built when it opens, serves every read
// from it, and keeps it fresh by watching the directory tree. Files that
// cannot be read are skipped and reported by [Store.Problems].
//
// A term file is Markdown with YAML front matter too, with keys in the
// order title (when set), created_at, updated_at, then data fields in the
// order of the taxonomy's blueprint, then other data fields sorted by key;
// a markdown "content" field is the body. The slug is the file name. A
// term file without timestamps is given its modification time when read,
// and is not rewritten.
//
// A global set's values file is a YAML mapping of field handles to values:
// fields in blueprint order, then any other keys sorted. A markdown value
// is a block string. The file holds values only: the values' UpdatedAt is
// the file's modification time.
//
// A form definition is a YAML file in the order [content.Form.EncodeYAML]
// writes. Forms are configuration, so a store opened [WithoutEntries]
// holds them too. A form's submissions are runtime data and are not kept
// here: see [NewSubmissions].
//
// Opened with [WithoutEntries], the store holds only blueprints,
// collections, taxonomies, global set definitions, and form definitions, for use beside
// another content driver through [storage.Compose]; entry files, term
// files, and global values files are then neither read nor watched.
package flatfile

import (
	"cmp"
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

	"github.com/fsnotify/fsnotify"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// Option configures a [Store].
type Option func(*Store)

// WithFieldTypes sets the field type registry used to normalise field
// values when files are read. The default is [content.NewFieldTypes].
func WithFieldTypes(types *content.FieldTypes) Option {
	return func(s *Store) { s.types = types }
}

// WithContentChanged calls fn when the store updates its index after a
// content write or a successful reload, including external changes picked
// up by the watcher. A reload can also follow a local write or a no-op.
// The initial load does not call fn. As with [WithContentWritten], the
// callback runs under the write lock and must not write, reload or close.
func WithContentChanged(fn func()) Option {
	return func(s *Store) { s.contentChanged = fn }
}

// WithoutWatching turns off watching the directory for external changes.
// Changes made by other processes then appear only after [Store.Reload].
func WithoutWatching() Option {
	return func(s *Store) { s.watching = false }
}

// WithoutBackfill stops the store from writing to content files when it
// loads them. A file that lacks an id or timestamps is still read: it gets
// a stable ID (the same one on every load, derived from its collection,
// site, and slug, so it survives edits to the file) and the file's
// modification time, in memory only, and stays as it is on disk until a
// save writes it. Use it for a process that must not change content, such
// as a read-only MCP server.
func WithoutBackfill() Option {
	return func(s *Store) { s.noBackfill = true }
}

// WithoutEntries opens the store for configuration only: blueprints,
// collections, taxonomies, global set, and form definitions. Entry files, term
// files, and global values files are neither read nor watched, the entry
// and term repositories are always empty, every global set reads as having
// no values, and saving or deleting an entry or term, or saving global
// values, through them returns an error. Use it when another driver, such
// as the database driver,
// stores the entries, and join the two with [storage.Compose].
func WithoutEntries() Option {
	return func(s *Store) { s.noEntries = true }
}

// WithDebounce sets how long the store waits after the last external
// change before it reloads. The default is 100ms.
func WithDebounce(d time.Duration) Option {
	return func(s *Store) { s.debounce = d }
}

// WithClock sets the function that supplies the current time for
// timestamps. The default is time.Now.
func WithClock(now func() time.Time) Option {
	return func(s *Store) { s.now = now }
}

// ProblemKind says what a [Problem] did to the file it is about.
type ProblemKind string

const (
	// ProblemUnreadable means the file could not be read, so the store
	// skipped it: an entry file with this problem is not in the store, and
	// so not on the site.
	ProblemUnreadable ProblemKind = "unreadable"
	// ProblemInvalid means the file was read and is in use, but something
	// in it needs fixing, such as a field value that breaks the entry's
	// blueprint, which is kept as written. A blueprint change therefore
	// never takes content offline.
	ProblemInvalid ProblemKind = "invalid"
	// ProblemMissing means the root directory does not exist, so the store
	// is empty. It is not an error to open a store there: the first save
	// creates the directory. But a store that should hold content and
	// finds no directory is usually looking in the wrong place.
	ProblemMissing ProblemKind = "missing"
)

// Problem is a file the store could not fully read.
type Problem struct {
	// Path is the file's path: the root joined with its relative path.
	Path string
	// Kind says whether the file was skipped or is in use despite the
	// problem.
	Kind ProblemKind
	// Err says what is wrong.
	Err error
}

// String returns "path: error".
func (p Problem) String() string {
	return p.Path + ": " + p.Err.Error()
}

// Store is a flat-file content store. It implements [storage.Store]. All
// methods are safe for concurrent use.
type Store struct {
	root  string
	types *content.FieldTypes
	// formTypes is nil unless WithFormFieldTypes sets it.
	formTypes *content.FormFieldTypes
	watching  bool
	// noBackfill is set by WithoutBackfill.
	noBackfill bool
	// noEntries is set by WithoutEntries.
	noEntries bool
	debounce  time.Duration
	now       func() time.Time

	// writeMu serialises writes and reloads, so the files and the index
	// change together.
	writeMu        sync.Mutex
	contentWritten func(context.Context, ...string)
	contentChanged func()
	// mu guards idx. Writers hold writeMu and take mu only to change idx.
	mu  sync.RWMutex
	idx *index

	watcher *fsnotify.Watcher
	// own holds the files the store wrote or removed since the watch loop
	// last looked, so their events do not cause a reload.
	ownMu sync.Mutex
	own   map[string]ownState
	// above holds the directories above the root that are watched while
	// the root does not exist. Only the watch loop uses it, once watching
	// has started.
	above     map[string]bool
	stop      chan struct{}
	watchDone chan struct{}
	closeOnce sync.Once
}

var _ storage.Store = (*Store)(nil)

// record is one indexed entry.
type record struct {
	entry *content.Entry
	path  string
	raw   []byte
	// kept are the sets kept as stored the file holds (see keptSet).
	kept keptSets
}

// index is the in-memory view of the root directory.
type index struct {
	entries     map[string]*record                      // by ID
	slugs       map[string]map[string]map[string]string // collection → site → slug → ID
	collections map[string]*content.Collection
	sources     map[string]*content.Blueprint
	fieldsets   map[string]*content.Blueprint
	blueprints  map[string]*content.Blueprint
	taxonomies  map[string]*content.Taxonomy
	terms       map[string]map[string]*termRecord // taxonomy → slug
	problems    map[string][]problem              // by path
	globalSets  map[string]*content.GlobalSet
	globals     map[string]*globalRecord // by globalKey(handle, site)
	pageTrees   map[siteConfigKey]*content.PageTree
	navigations map[siteConfigKey]*content.Navigation
	forms       map[string]*content.Form
}

// problem is one problem with a file.
type problem struct {
	kind ProblemKind
	err  error
}

func newIndex() *index {
	return &index{
		entries:     map[string]*record{},
		slugs:       map[string]map[string]map[string]string{},
		collections: map[string]*content.Collection{},
		sources:     map[string]*content.Blueprint{},
		fieldsets:   map[string]*content.Blueprint{},
		blueprints:  map[string]*content.Blueprint{},
		taxonomies:  map[string]*content.Taxonomy{},
		terms:       map[string]map[string]*termRecord{},
		problems:    map[string][]problem{},
		globalSets:  map[string]*content.GlobalSet{},
		globals:     map[string]*globalRecord{},
		pageTrees:   map[siteConfigKey]*content.PageTree{},
		navigations: map[siteConfigKey]*content.Navigation{},
		forms:       map[string]*content.Form{},
	}
}

// report records a problem that kept a file from being read, prefixing
// the error with "skriveri:" when it lacks it.
func (x *index) report(path string, errs ...error) {
	x.add(path, ProblemUnreadable, errs)
}

// warn records a problem with a file that was read and is in use.
func (x *index) warn(path string, errs ...error) {
	x.add(path, ProblemInvalid, errs)
}

func (x *index) add(path string, kind ProblemKind, errs []error) {
	for _, err := range errs {
		if !strings.HasPrefix(err.Error(), "skriveri:") {
			err = fmt.Errorf("skriveri: %w", err)
		}
		x.problems[path] = append(x.problems[path], problem{kind: kind, err: err})
	}
}

func (x *index) put(r *record) {
	x.entries[r.entry.ID] = r
	sites := x.slugs[r.entry.Collection]
	if sites == nil {
		sites = map[string]map[string]string{}
		x.slugs[r.entry.Collection] = sites
	}
	m := sites[r.entry.Site]
	if m == nil {
		m = map[string]string{}
		sites[r.entry.Site] = m
	}
	m[r.entry.Slug] = r.entry.ID
}

func (x *index) remove(r *record) {
	delete(x.entries, r.entry.ID)
	if m := x.slugs[r.entry.Collection][r.entry.Site]; m != nil && m[r.entry.Slug] == r.entry.ID {
		delete(m, r.entry.Slug)
	}
}

// slugOwner returns the ID of the entry with a slug in a collection and
// site.
func (x *index) slugOwner(collection, site, slug string) (string, bool) {
	id, ok := x.slugs[collection][site][slug]
	return id, ok
}

// blueprintFor returns the collection's blueprint, or an empty blueprint
// with its handle when none is defined.
func (x *index) blueprintFor(c *content.Collection) *content.Blueprint {
	if bp, ok := x.blueprints[c.BlueprintHandle()]; ok {
		return bp
	}
	return &content.Blueprint{Handle: c.BlueprintHandle()}
}

// Open opens the store rooted at root, reads every file into the index,
// and starts watching for changes unless [WithoutWatching] is given. Call
// [Store.Close] when done.
//
// Open never creates the root directory. A root that does not exist is an
// empty store, which [Store.Problems] reports as [ProblemMissing]; the
// first blueprint, collection, or entry saved creates the directories it
// needs, and the watcher picks up a root that is created later, by the
// store or by anyone else.
func Open(root string, opts ...Option) (*Store, error) {
	s := &Store{
		root:     root,
		types:    content.NewFieldTypes(),
		watching: true,
		debounce: 100 * time.Millisecond,
		now:      time.Now,
	}
	for _, opt := range opts {
		opt(s)
	}
	if err := s.Reload(); err != nil {
		return nil, err
	}
	if s.watching {
		if err := s.startWatching(); err != nil {
			return nil, err
		}
	}
	return s, nil
}

// Root returns the store's root directory.
func (s *Store) Root() string { return s.root }

// Entries returns the entry repository.
func (s *Store) Entries() storage.EntryRepository { return entryRepo{s} }

// Collections returns the collection repository.
func (s *Store) Collections() storage.CollectionRepository { return collectionRepo{s} }

// Blueprints returns the blueprint repository.
func (s *Store) Blueprints() storage.BlueprintRepository { return blueprintRepo{s} }

// Taxonomies returns the taxonomy repository.
func (s *Store) Taxonomies() storage.TaxonomyRepository { return taxonomyRepo{s} }

// Terms returns the term repository. On a store opened [WithoutEntries] it
// is always empty, and saving or deleting a term returns an error.
func (s *Store) Terms() storage.TermRepository { return termRepo{s} }

// GlobalSets returns the global set definition repository.
func (s *Store) GlobalSets() storage.GlobalSetRepository { return globalSetRepo{s} }

// Globals returns the repository of global sets' values.
func (s *Store) Globals() storage.GlobalRepository { return globalRepo{s} }

// Forms returns the form definition repository.
func (s *Store) Forms() storage.FormRepository { return formRepo{s} }

// Problems returns the files that could not be fully read at the last
// reload or write, sorted by path. A file whose problem stopped it loading
// is not in the index, and its problem is [ProblemUnreadable]; a file with
// an invalid field value is, with the value as written, and its problem is
// [ProblemInvalid]. While the root directory does not exist, the only
// problem is one of [ProblemMissing] with the root's path.
func (s *Store) Problems() []Problem {
	if _, err := os.Stat(s.root); errors.Is(err, fs.ErrNotExist) {
		return []Problem{{
			Path: s.root,
			Kind: ProblemMissing,
			Err:  fmt.Errorf("skriveri: the content directory %s does not exist; it is created when content is first saved", s.root),
		}}
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []Problem
	for path, list := range s.idx.problems {
		for _, p := range list {
			out = append(out, Problem{Path: path, Kind: p.kind, Err: p.err})
		}
	}
	slices.SortStableFunc(out, func(a, b Problem) int { return cmp.Compare(a.Path, b.Path) })
	return out
}

// Close stops watching the directory. The store can still be used, but no
// longer sees external changes until [Store.Reload] is called.
func (s *Store) Close() error {
	var err error
	s.closeOnce.Do(func() {
		if s.watcher == nil {
			return
		}
		close(s.stop)
		err = s.watcher.Close()
		<-s.watchDone
	})
	return err
}

// Reload rebuilds the index from the files on disk. It returns an error
// only when the root directory cannot be read; problems with single files
// are reported by [Store.Problems].
func (s *Store) Reload() error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	return s.reloadLocked()
}

func (s *Store) reloadLocked() error {
	idx, err := s.scan()
	if err != nil {
		return err
	}
	s.mu.Lock()
	reloading := s.idx != nil
	s.idx = idx
	s.mu.Unlock()
	if reloading {
		s.changed()
	}
	return nil
}

func (s *Store) changed() {
	if s.contentChanged != nil {
		s.contentChanged()
	}
}

func (s *Store) blueprintsDir() string  { return filepath.Join(s.root, "blueprints") }
func (s *Store) collectionsDir() string { return filepath.Join(s.root, "collections") }

func (s *Store) blueprintPath(handle string) string {
	return filepath.Join(s.blueprintsDir(), handle+".yaml")
}

func (s *Store) collectionPath(handle string) string {
	return filepath.Join(s.collectionsDir(), handle+".yaml")
}

// entryPath returns the file of an entry: in its collection's directory
// for the default site (""), and in a subdirectory named after any other.
func (s *Store) entryPath(collection, site, slug string) string {
	if site == "" {
		return filepath.Join(s.collectionsDir(), collection, slug+".md")
	}
	return filepath.Join(s.collectionsDir(), collection, site, slug+".md")
}

// element returns name when it can be one element of a file path: it has
// no path separator and no "..", so a path joined from it stays inside the
// directory it is joined to. Handles and slugs are validated long before
// they reach a path; this is the last check before one is written or
// removed.
func element(name string) (string, error) {
	if name == "" || strings.Contains(name, "/") || strings.Contains(name, "\\") || strings.Contains(name, "..") {
		return "", fmt.Errorf("skriveri: %q can't be used in a file name: use lowercase letters, digits, and hyphens", name)
	}
	return name, nil
}

// writableBlueprintPath is blueprintPath for a handle a caller supplied.
func (s *Store) writableBlueprintPath(handle string) (string, error) {
	handle, err := element(handle)
	if err != nil {
		return "", err
	}
	return s.blueprintPath(handle), nil
}

// writableCollectionPath is collectionPath for a handle a caller supplied.
func (s *Store) writableCollectionPath(handle string) (string, error) {
	handle, err := element(handle)
	if err != nil {
		return "", err
	}
	return s.collectionPath(handle), nil
}

// writableEntryPath is entryPath for a collection, site, and slug a caller
// supplied.
func (s *Store) writableEntryPath(collection, site, slug string) (string, error) {
	collection, err := element(collection)
	if err != nil {
		return "", err
	}
	if site != "" {
		if site, err = element(site); err != nil {
			return "", err
		}
	}
	slug, err = element(slug)
	if err != nil {
		return "", err
	}
	return s.entryPath(collection, site, slug), nil
}

// readDir lists a directory, treating a missing one as empty.
func readDir(dir string) ([]os.DirEntry, error) {
	des, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return des, err
}

// yamlFiles lists the handles of the .yaml files in dir, reporting files
// whose names are not valid handles.
func yamlFiles(dir, kind string, idx *index) ([]string, error) {
	des, err := readDir(dir)
	if err != nil {
		return nil, fmt.Errorf("skriveri: cannot read %s: %w", dir, err)
	}
	var handles []string
	for _, de := range des {
		name := de.Name()
		if de.IsDir() || strings.HasPrefix(name, ".") || filepath.Ext(name) != ".yaml" {
			continue
		}
		h := strings.TrimSuffix(name, ".yaml")
		if !content.ValidHandle(h) {
			path := filepath.Join(dir, name)
			idx.report(path, fmt.Errorf("%q is not a valid %s handle: %s; rename the file", h, kind, content.HandleRule))
			continue
		}
		handles = append(handles, h)
	}
	return handles, nil
}

// scan reads the whole tree into a new index. It is called with writeMu
// held, because it may write IDs back to hand-written files.
func (s *Store) scan() (*index, error) {
	idx := newIndex()
	fi, err := os.Stat(s.root)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		// Not created yet: an empty store, which Problems reports.
		return idx, nil
	case err != nil:
		return nil, fmt.Errorf("skriveri: cannot read content directory: %w", err)
	case !fi.IsDir():
		return nil, fmt.Errorf("skriveri: cannot read content directory: %s is not a directory", s.root)
	}

	if err := s.loadFieldsets(idx); err != nil {
		return nil, err
	}
	bps, err := yamlFiles(s.blueprintsDir(), "blueprint", idx)
	if err != nil {
		return nil, err
	}
	for _, h := range bps {
		path := s.blueprintPath(h)
		bp, err := content.LoadBlueprint(path)
		if err != nil {
			idx.report(path, err)
			continue
		}
		idx.sources[h] = bp
		if len(bp.Imports) > 0 {
			bp, err = content.ResolveBlueprint(bp, idx.fieldsets)
			if err != nil {
				idx.report(path, err)
				continue
			}
		}
		if err := bp.Check(s.types); err != nil {
			// Keep the blueprint so its entries keep their layout, but report it.
			idx.warn(path, err)
		}
		idx.blueprints[h] = bp
	}

	cols, err := yamlFiles(s.collectionsDir(), "collection", idx)
	if err != nil {
		return nil, err
	}
	for _, h := range cols {
		path := s.collectionPath(h)
		c, err := content.LoadCollection(path)
		if err != nil {
			idx.report(path, err)
			continue
		}
		idx.collections[h] = c
	}

	if err := s.scanTaxonomies(idx); err != nil {
		return nil, err
	}

	if err := s.scanGlobals(idx); err != nil {
		return nil, err
	}

	if err := s.scanPageTrees(idx); err != nil {
		return nil, err
	}
	if err := s.scanNavigations(idx); err != nil {
		return nil, err
	}
	if err := s.scanForms(idx); err != nil {
		return nil, err
	}

	if s.noEntries {
		return idx, nil
	}
	des, err := readDir(s.collectionsDir())
	if err != nil {
		return nil, fmt.Errorf("skriveri: cannot read %s: %w", s.collectionsDir(), err)
	}
	for _, de := range des {
		if !de.IsDir() || strings.HasPrefix(de.Name(), ".") {
			continue
		}
		dir := filepath.Join(s.collectionsDir(), de.Name())
		c, ok := idx.collections[de.Name()]
		if !ok {
			if hasEntryFiles(dir) {
				idx.report(dir, fmt.Errorf("entries were found but collection %q is not defined: add %s", de.Name(), s.collectionPath(de.Name())))
			}
			continue
		}
		if err := s.scanCollection(idx, c, dir); err != nil {
			idx.report(dir, err)
		}
	}
	return idx, nil
}

// hasEntryFiles reports whether dir, or a site directory in it, holds
// entry files.
func hasEntryFiles(dir string) bool {
	des, _ := readDir(dir)
	for _, de := range des {
		if strings.HasPrefix(de.Name(), ".") {
			continue
		}
		if de.IsDir() {
			if content.ValidSiteHandle(de.Name()) && hasEntryFiles1(filepath.Join(dir, de.Name())) {
				return true
			}
			continue
		}
		if filepath.Ext(de.Name()) == ".md" {
			return true
		}
	}
	return false
}

func hasEntryFiles1(dir string) bool {
	des, _ := readDir(dir)
	for _, de := range des {
		if !de.IsDir() && filepath.Ext(de.Name()) == ".md" && !strings.HasPrefix(de.Name(), ".") {
			return true
		}
	}
	return false
}

// scanCollection reads a collection's entry files: those in its directory,
// in the default site, and those in each subdirectory named like a site
// handle, in that site. Other subdirectories, and deeper directories, are
// not read.
func (s *Store) scanCollection(idx *index, c *content.Collection, dir string) error {
	des, err := readDir(dir)
	if err != nil {
		return err
	}
	for _, de := range des {
		name := de.Name()
		if !de.IsDir() || strings.HasPrefix(name, ".") {
			continue
		}
		sub := filepath.Join(dir, name)
		if !content.ValidSiteHandle(name) {
			// Not a site's directory, so not content: ignored, as every
			// subdirectory was before there were sites.
			continue
		}
		if err := s.scanSite(idx, c, sub, name); err != nil {
			idx.report(sub, err)
		}
	}
	return s.scanSite(idx, c, dir, "")
}

// scanSite reads the entry files directly in dir, as entries of a site.
func (s *Store) scanSite(idx *index, c *content.Collection, dir, site string) error {
	des, err := readDir(dir)
	if err != nil {
		return err
	}
	bp := idx.blueprintFor(c)
	for _, de := range des {
		name := de.Name()
		if de.IsDir() || strings.HasPrefix(name, ".") || filepath.Ext(name) != ".md" {
			continue
		}
		path := filepath.Join(dir, name)
		slug := strings.TrimSuffix(name, ".md")
		if !content.ValidSlug(slug) {
			idx.report(path, fmt.Errorf("file name %q is not a valid slug: %s; rename the file", slug, content.SlugRule))
			continue
		}
		rec, warnings, err := s.loadEntry(c, bp, path, site, slug)
		if err != nil {
			idx.report(path, err)
			continue
		}
		if other, dup := idx.entries[rec.entry.ID]; dup {
			idx.report(path, fmt.Errorf("id %s is already used by %s; the file is skipped: remove its id line to give it a new one", rec.entry.ID, other.path))
			continue
		}
		if len(warnings) > 0 {
			idx.warn(path, warnings...)
		}
		idx.put(rec)
	}
	return nil
}

// loadEntry reads one entry file, giving it an ID and timestamps if it
// lacks them.
func (s *Store) loadEntry(c *content.Collection, bp *content.Blueprint, path, site, slug string) (*record, []error, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, err
	}
	p, err := parse(raw, c.Handle, site, slug, bp, s.types)
	if err != nil {
		return nil, nil, err
	}
	warnings := p.warnings
	if len(p.missing) == 0 {
		return &record{entry: p.entry, path: path, raw: raw, kept: p.kept}, warnings, nil
	}

	// Backfill the ID and timestamps, and write them to the file.
	e := p.entry
	var stamp time.Time
	if fi, err := os.Stat(path); err == nil {
		stamp = fi.ModTime()
	} else {
		stamp = s.now()
	}
	stamp = stamp.UTC().Truncate(time.Second)
	var lines []string
	for _, k := range p.missing {
		switch k {
		case keyID:
			if s.noBackfill {
				e.ID = content.StableID(c.Handle + "\x00" + site + "\x00" + slug)
			} else {
				e.ID = content.NewID()
			}
			lines = append(lines, keyID+": "+e.ID)
		case keyCreatedAt:
			e.CreatedAt = stamp
			lines = append(lines, keyCreatedAt+": "+formatTime(stamp))
		case keyUpdatedAt:
			e.UpdatedAt = stamp
			lines = append(lines, keyUpdatedAt+": "+formatTime(stamp))
		}
	}
	if s.noBackfill {
		return &record{entry: e, path: path, raw: raw, kept: p.kept}, warnings, nil
	}
	var out []byte
	if p.bodyIgnored && !p.emptyKeys {
		// Writing the entry would drop the body it ignores, so only insert
		// the keys. (A key present but empty can't be inserted without
		// duplicating it.)
		out = insertKeys(raw, lines)
	} else {
		// Write the file as a save would, so the next save that changes
		// nothing leaves it as it is.
		if out, err = render(e, bp, s.types, p.kept); err != nil {
			return nil, nil, err
		}
		canonical, err := parse(out, c.Handle, site, slug, bp, s.types)
		if err != nil {
			return nil, nil, fmt.Errorf("the entry could not be read back after giving it its %s: %w", strings.Join(p.missing, ", "), err)
		}
		e, warnings = canonical.entry, canonical.warnings
		p.kept = canonical.kept
	}
	if err := content.WriteFileAtomic(path, out); err != nil {
		warnings = append(warnings, fmt.Errorf("could not write the assigned %s back to the file, so it will change on the next load: %w", strings.Join(p.missing, ", "), err))
		return &record{entry: e, path: path, raw: raw, kept: p.kept}, warnings, nil
	}
	s.noteOwn(path)
	return &record{entry: e, path: path, raw: out, kept: p.kept}, warnings, nil
}
