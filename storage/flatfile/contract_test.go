package flatfile_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
	"github.com/caskstack/skriveri/storage/flatfile"
	"github.com/caskstack/skriveri/storage/storagetest"
)

func TestContract(t *testing.T) {
	storagetest.Run(t, func(t *testing.T) storage.Store {
		s, err := flatfile.Open(t.TempDir(), flatfile.WithoutWatching())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { s.Close() })
		return s
	})
}

// TestContractWatching runs the suite with the watcher on, so reloads
// triggered by the store's own writes race with its reads and writes.
func TestContractWatching(t *testing.T) {
	storagetest.Run(t, func(t *testing.T) storage.Store {
		s, err := flatfile.Open(t.TempDir(), flatfile.WithDebounce(5*time.Millisecond))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { s.Close() })
		return s
	})
}

// TestContractWithoutARoot runs the suite on a store whose root does not
// exist when it opens, as in a new application, watching and not: the
// first save creates the directories.
func TestContractWithoutARoot(t *testing.T) {
	for name, opts := range map[string][]flatfile.Option{
		"without watching": {flatfile.WithoutWatching()},
		"watching":         {flatfile.WithDebounce(5 * time.Millisecond)},
	} {
		t.Run(name, func(t *testing.T) {
			storagetest.Run(t, func(t *testing.T) storage.Store {
				s, err := flatfile.Open(filepath.Join(t.TempDir(), "a", "content"), opts...)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { s.Close() })
				return s
			})
		})
	}
}

// TestContractReopened checks that what one store writes, a new store
// reads back the same: every lookup goes through a freshly opened store.
func TestContractReopened(t *testing.T) {
	storagetest.Run(t, func(t *testing.T) storage.Store {
		dir := t.TempDir()
		s, err := flatfile.Open(dir, flatfile.WithoutWatching())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { s.Close() })
		return &reopening{Store: s}
	})
}

// reopening is a store whose entry reads first reload the index from disk.
type reopening struct{ *flatfile.Store }

func (r *reopening) Entries() storage.EntryRepository { return reloadingEntries{r.Store} }

type reloadingEntries struct{ s *flatfile.Store }

func (r reloadingEntries) Find(ctx context.Context, id string) (*content.Entry, error) {
	if err := r.s.Reload(); err != nil {
		return nil, err
	}
	return r.s.Entries().Find(ctx, id)
}

func (r reloadingEntries) FindBySlug(ctx context.Context, collection, slug string) (*content.Entry, error) {
	if err := r.s.Reload(); err != nil {
		return nil, err
	}
	return r.s.Entries().FindBySlug(ctx, collection, slug)
}

func (r reloadingEntries) FindBySlugInSite(ctx context.Context, collection, site, slug string) (*content.Entry, error) {
	if err := r.s.Reload(); err != nil {
		return nil, err
	}
	return r.s.Entries().FindBySlugInSite(ctx, collection, site, slug)
}

func (r reloadingEntries) Query(ctx context.Context, q content.EntryQuery) ([]*content.Entry, error) {
	if err := r.s.Reload(); err != nil {
		return nil, err
	}
	return r.s.Entries().Query(ctx, q)
}

func (r reloadingEntries) Count(ctx context.Context, q content.EntryQuery) (int, error) {
	if err := r.s.Reload(); err != nil {
		return 0, err
	}
	return r.s.Entries().Count(ctx, q)
}

func (r reloadingEntries) Save(ctx context.Context, e *content.Entry) error {
	return r.s.Entries().Save(ctx, e)
}

func (r reloadingEntries) Delete(ctx context.Context, id string) error {
	return r.s.Entries().Delete(ctx, id)
}

func (r reloadingEntries) CountItems(ctx context.Context, q content.EntryQuery, field string) (map[string]int, error) {
	if err := r.s.Reload(); err != nil {
		return nil, err
	}
	return r.s.Entries().CountItems(ctx, q, field)
}

func (r reloadingEntries) Reindex(ctx context.Context, collection string) (int, error) {
	if err := r.s.Reload(); err != nil {
		return 0, err
	}
	return r.s.Entries().(storage.EntryReindexer).Reindex(ctx, collection)
}
