package skriveri

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
	"github.com/caskstack/skriveri/storage/flatfile"
)

// Store returns the content store, opening it on first use.
//
// The store opens at most once per CMS value, whichever goroutine asks
// first, so an application that never touches its content (or a test that
// builds many applications) opens no files and starts no watcher. When
// [Config.Store] is set, Store returns it. Otherwise it opens the flat-file
// store at [Config.ContentPath], watching it unless [Config.Watch] is off.
// A failed open is not remembered: the next call tries again.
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
		return c.store, nil
	}
	// The seam for more drivers: a later Config setting chooses between
	// the flat-file store and others here.
	opts := []flatfile.Option{flatfile.WithFieldTypes(c.types)}
	if !c.cfg.Watch {
		opts = append(opts, flatfile.WithoutWatching())
	}
	s, err := flatfile.Open(c.cfg.ContentPath, opts...)
	if err != nil {
		return nil, fmt.Errorf("skriveri: cannot open the content store at %s (SKRIVERI_CONTENT_PATH): %w", c.cfg.ContentPath, err)
	}
	c.store, c.ownsStore = s, true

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
	// Path is the file or directory with the problem.
	Path string `json:"path"`
	// Message says what is wrong and how to fix it.
	Message string `json:"message"`
}

// problemReporter is implemented by stores that report unreadable files,
// such as the flat-file store.
type problemReporter interface {
	Problems() []flatfile.Problem
}

// Problems lists what is wrong with the content: files the store could not
// read, and collections whose blueprint does not exist. When the store
// cannot open, that is the only problem.
func (c *CMS) Problems(ctx context.Context) []Problem {
	s, err := c.Store()
	if err != nil {
		return []Problem{{Path: c.cfg.ContentPath, Message: err.Error()}}
	}
	var out []Problem
	if pr, ok := s.(problemReporter); ok {
		for _, p := range pr.Problems() {
			out = append(out, Problem{Path: p.Path, Message: p.Err.Error()})
		}
	}
	cols, err := s.Collections().All(ctx)
	if err != nil {
		return append(out, Problem{Path: c.cfg.ContentPath, Message: err.Error()})
	}
	for _, col := range cols {
		h := col.BlueprintHandle()
		if _, err := s.Blueprints().Find(ctx, h); errors.Is(err, storage.ErrNotFound) {
			out = append(out, Problem{
				Path:    blueprintPath(s, h),
				Message: fmt.Sprintf("skriveri: collection %q uses blueprint %q, which does not exist: create it, or set the collection's blueprint to an existing one", col.Handle, h),
			})
		}
	}

	return out
}

// blueprintPath returns where a blueprint's file lives, as precisely as the
// store allows.
func blueprintPath(s storage.Store, handle string) string {
	rel := filepath.Join("blueprints", handle+".yaml")
	if rooted, ok := s.(interface{ Root() string }); ok {
		return filepath.Join(rooted.Root(), rel)
	}

	return rel
}

// FieldTypes returns the field types entries are validated with: the
// built-in types and those in [Config.FieldTypes].
func (c *CMS) FieldTypes() *content.FieldTypes {
	return c.types
}
