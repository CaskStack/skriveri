package skriveri

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
	"github.com/caskstack/skriveri/storage/database"
	"github.com/caskstack/skriveri/storage/flatfile"
)

// Store returns the content store, opening it on first use.
//
// The store opens at most once per CMS value, whichever goroutine asks
// first, so an application that never touches its content (or a test that
// builds many applications) opens no files and starts no watcher. When
// [Config.Store] is set, Store returns it. Otherwise it opens the store
// [Config.Driver] chooses: the flat-file store at [Config.ContentPath], or
// the database store, whose collections and blueprints come from the files
// at ContentPath and whose entries live in the database. The files are
// watched unless [Config.Watch] is off. A failed open is not remembered:
// the next call tries again.
//
// The database store holds no connection of its own: like the rest of
// Laravel Go, it queries the database that the context of each call
// carries, so call its repositories with a request's, command's, or job's
// context.
func (c *CMS) Store() (storage.Store, error) {
	c.storeMu.Lock()
	defer c.storeMu.Unlock()
	if c.store != nil {
		return c.store, nil
	}
	if c.types == nil {
		return nil, errors.New("skriveri: the CMS has not been registered: list skriveri.New() in your application's packages")
	}
	if c.cfg.Store != nil {
		c.store = c.cfg.Store
		c.reporter, _ = c.store.(problemReporter)
		return c.store, nil
	}
	opts := []flatfile.Option{flatfile.WithFieldTypes(c.types)}
	if !c.cfg.Watch {
		opts = append(opts, flatfile.WithoutWatching())
	}
	if c.cfg.Driver == DriverDatabase {
		files, err := flatfile.Open(c.cfg.ContentPath, append(opts, flatfile.WithoutEntries())...)
		if err != nil {
			return nil, fmt.Errorf("skriveri: cannot open the collections and blueprints at %s (SKRIVERI_CONTENT_PATH): %w", c.cfg.ContentPath, err)
		}
		dbOpts := []database.Option{database.WithFieldTypes(c.types)}
		if c.cfg.DatabaseConnection != "" {
			dbOpts = append(dbOpts, database.WithConnection(c.cfg.DatabaseConnection))
		}
		c.store, c.reporter, c.ownsStore = database.NewStore(files, dbOpts...), files, true

		return c.store, nil
	}
	s, err := flatfile.Open(c.cfg.ContentPath, opts...)
	if err != nil {
		return nil, fmt.Errorf("skriveri: cannot open the content store at %s (SKRIVERI_CONTENT_PATH): %w", c.cfg.ContentPath, err)
	}
	c.store, c.reporter, c.ownsStore = s, s, true

	return c.store, nil
}

// Close releases what the content store holds, such as the flat-file
// store's directory watcher. Skriveri calls it when a server, queue worker,
// or long-running command shuts down; call it yourself when you build an
// application by hand, as a test does. It never closes a store supplied in
// [Config.Store]. Close is safe to call more than once, and the flat-file
// store stays readable afterwards, without watching.
func (c *CMS) Close() error {
	c.storeMu.Lock()
	defer c.storeMu.Unlock()
	if c.store == nil || !c.ownsStore {
		return nil
	}

	return c.store.Close()
}

// Problem is a piece of content or configuration that Skriveri could not
// fully read, such as an entry file with invalid front matter.
type Problem struct {
	// Path is the file or directory with the problem, relative to the
	// application's base path when it is inside it. A problem with the
	// database names the connection and table instead.
	Path string `json:"path"`
	// Message says what is wrong and how to fix it.
	Message string `json:"message"`
	// Kind is [ProblemUnreadable], [ProblemInvalid], or [ProblemMissing].
	Kind string `json:"kind"`
}

// The kinds of [Problem].
const (
	// ProblemUnreadable is a problem that kept Skriveri from reading
	// something: a file it skipped, whose entry is therefore not on the
	// site, a store that cannot open, or a database it cannot use.
	ProblemUnreadable = string(flatfile.ProblemUnreadable)
	// ProblemInvalid is a problem with something Skriveri read and uses: an
	// entry still shown on the site although some of its values break its
	// blueprint, an invalid blueprint, or a collection whose blueprint is
	// missing. Content stays live, so a blueprint change never takes it
	// offline; fix the values to clear the problem.
	ProblemInvalid = string(flatfile.ProblemInvalid)
	// ProblemMissing is a content directory that does not exist, so there
	// is no content at all. A new application has none until content is
	// first saved, such as by skriveri:make:collection; otherwise the
	// application is usually running from another directory than its own,
	// and is looking for its content in the wrong place.
	ProblemMissing = string(flatfile.ProblemMissing)
)

// problemReporter is implemented by stores that report unreadable files,
// such as the flat-file store.
type problemReporter interface {
	Problems() []flatfile.Problem
}

// Problems lists what is wrong with the content: a content directory that
// does not exist, files the store could not read, collections whose
// blueprint does not exist, with the database driver a database Skriveri
// cannot read entries from (such as one where migrate has not created the
// entries table), and an assets disk that cannot be used (missing from the
// storage configuration, without public URLs, or unreadable; its path is
// "storage disk <name>, directory <path>"). With the database driver the
// files are only collections and blueprints: entry files under the content
// path are not read. When the store cannot open, that is the only problem.
// Each problem's Kind says whether what it is about was skipped
// ([ProblemUnreadable]) or is in use despite it ([ProblemInvalid]), or
// that the content directory does not exist ([ProblemMissing]), and its
// path is relative to the application's base path when it is inside it.
//
// Taxonomies are checked too: a terms field naming a taxonomy that does
// not exist, a taxonomy whose blueprint does not exist or has a field
// named like a term attribute, a taxonomy route without {slug}, and with
// the database driver a terms table that cannot be read.
//
// The roles are checked too: a roles file that cannot be read
// ([ProblemUnreadable]), and permissions that are not permissions or name
// a collection or taxonomy that does not exist ([ProblemInvalid]).
//
// An actor in ctx without the "view problems" permission gets none: use
// [CMS.Allow] to tell that apart from content without problems.
func (c *CMS) Problems(ctx context.Context) []Problem {
	if !c.problemsAllowed(ctx) {
		return nil
	}
	s, err := c.Store()
	if err != nil {
		return []Problem{c.problem(c.cfg.ContentPath, ProblemUnreadable, err.Error())}
	}
	var out []Problem
	if pr := c.problemReporter(); pr != nil {
		out = append(out, c.fileProblems(pr)...)
	}
	cols, err := s.Collections().All(ctx)
	if err != nil {
		out = append(out, c.problem(c.cfg.ContentPath, ProblemUnreadable, err.Error()))
		out = append(out, c.roleProblems(ctx, nil, nil)...)
		return append(out, c.assetProblems(ctx)...)
	}
	handles := make([]string, len(cols))
	for i, col := range cols {
		handles[i] = col.Handle
	}
	taxonomies, err := s.Taxonomies().All(ctx)
	if err != nil {
		out = append(out, c.problem(c.cfg.ContentPath, ProblemUnreadable, err.Error()))
	}
	var taxHandles []string
	if err == nil {
		taxHandles = make([]string, len(taxonomies))
		for i, t := range taxonomies {
			taxHandles[i] = t.Handle
		}
	}
	out = append(out, c.roleProblems(ctx, handles, taxHandles)...)
	configPath := ""
	if c.cfg.Store == nil {
		configPath = c.cfg.ContentPath
	}
	for _, col := range cols {
		h := col.BlueprintHandle()
		if _, err := s.Blueprints().Find(ctx, h); errors.Is(err, storage.ErrNotFound) {
			out = append(out, c.problem(blueprintPath(s, configPath, h), ProblemInvalid,
				fmt.Sprintf("skriveri: collection %q uses blueprint %q, which does not exist: create it, or set the collection's blueprint to an existing one", col.Handle, h)))
		}
	}
	out = append(out, c.taxonomyProblems(ctx, s, configPath, cols, taxonomies)...)
	out = append(out, c.globalProblems(ctx, s, configPath)...)
	out = append(out, c.siteProblems(ctx, s, configPath, cols)...)
	if c.usesDatabase() && len(cols) > 0 {
		// One count shows whether the database is reachable and migrated.
		if _, err := s.Entries().Count(ctx, content.NewQuery(cols[0].Handle)); err != nil {
			out = append(out, c.databaseProblem(err))
		}
	}
	out = append(out, c.revisionProblems(ctx, s)...)

	return append(out, c.assetProblems(ctx)...)
}

// problem returns a Problem, with its path relative to the application's
// base path when it is inside it.
func (c *CMS) problem(path, kind, message string) Problem {
	return Problem{Path: c.relPath(path), Message: message, Kind: kind}
}

// fileProblems returns the problems a store reports with its files.
func (c *CMS) fileProblems(pr problemReporter) []Problem {
	var out []Problem
	for _, p := range pr.Problems() {
		msg := p.Err.Error()
		if p.Kind == flatfile.ProblemMissing && c.cfg.Store == nil {
			msg = missingContentMessage(p.Path)
		}
		out = append(out, c.problem(p.Path, string(p.Kind), msg))
	}

	return out
}

// missingContentMessage explains a content directory that does not exist.
func missingContentMessage(path string) string {
	return fmt.Sprintf("skriveri: the content directory was not found at %s: run from the application's directory, or set APP_BASE_PATH to it, or SKRIVERI_CONTENT_PATH to the content directory (a new application has none until content is first saved, such as by skriveri:make:collection)", path)
}

// missingContent returns the problem that the content directory does not
// exist, opening the store to find out, or nil when it exists or the store
// is the application's own. It reads no database.
func (c *CMS) missingContent() *Problem {
	if _, err := c.Store(); err != nil {
		return nil
	}
	pr := c.problemReporter()
	if pr == nil || c.cfg.Store != nil {
		return nil
	}
	for _, p := range c.fileProblems(pr) {
		if p.Kind == ProblemMissing {
			return &p
		}
	}

	return nil
}

// relPath returns path relative to the application's base path when it is
// an absolute path inside it, and otherwise path itself.
func (c *CMS) relPath(path string) string {
	if c.basePath == "" || !filepath.IsAbs(path) {
		return path
	}
	base, err := filepath.Abs(c.basePath)
	if err != nil {
		return path
	}
	rel, err := filepath.Rel(base, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return path
	}

	return rel
}

// usesDatabase reports whether entries live in the database driver that
// Skriveri opened, rather than in files or a store of the application's.
func (c *CMS) usesDatabase() bool {
	return c.cfg.Store == nil && c.cfg.Driver == DriverDatabase
}

// databasePath names where the database driver keeps entries, for a
// Problem's path.
func (c *CMS) databasePath() string {
	if c.cfg.DatabaseConnection != "" {
		return "database connection " + c.cfg.DatabaseConnection + ", table " + database.Table
	}

	return "database, table " + database.Table
}

// databaseProblem explains an error reading entries from the database.
func (c *CMS) databaseProblem(err error) Problem {
	return Problem{
		Path:    c.databasePath(),
		Kind:    ProblemUnreadable,
		Message: fmt.Sprintf("skriveri: cannot use the entries in the database (SKRIVERI_DRIVER=database): %v; check the application's database settings (DATABASE_URL, or SKRIVERI_DB_CONNECTION), and run migrate to create the %s table", err, database.Table),
	}
}

// problemReporter returns what reports the store's unreadable files: the
// flat-file store, or with the database driver the files that hold its
// collections and blueprints. It is nil for a store of the application's
// that reports none.
func (c *CMS) problemReporter() problemReporter {
	c.storeMu.Lock()
	defer c.storeMu.Unlock()

	return c.reporter
}

// blueprintPath returns where a blueprint's file lives, as precisely as the
// store allows: below the store's root when it has one, and otherwise below
// the content path, which holds the configuration of the stores Skriveri
// opens.
func blueprintPath(s storage.Store, contentPath, handle string) string {
	rel := filepath.Join("blueprints", handle+".yaml")
	if rooted, ok := s.(interface{ Root() string }); ok {
		return filepath.Join(rooted.Root(), rel)
	}
	if contentPath != "" {
		return filepath.Join(contentPath, rel)
	}

	return rel
}

// FieldTypes returns the field types entries are validated with: the
// built-in types and those in [Config.FieldTypes].
func (c *CMS) FieldTypes() *content.FieldTypes {
	return c.types
}
