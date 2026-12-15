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
// reads back the same. Reload after each entry write so the query matrix
// can read the same disk-built index until the next write. Collection and
// blueprint changes already reload the index in the driver.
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

type reopening struct{ *flatfile.Store }

func (r *reopening) Entries() storage.EntryRepository {
	return reloadingEntries{EntryRepository: r.Store.Entries(), WorkingCopyRepository: r.Store.Entries().(storage.WorkingCopyRepository), store: r.Store}
}

type reloadingEntries struct {
	storage.WorkingCopyRepository
	storage.EntryRepository
	store *flatfile.Store
}

func (r reloadingEntries) Save(ctx context.Context, e *content.Entry) error {
	if err := r.EntryRepository.Save(ctx, e); err != nil {
		return err
	}
	return r.store.Reload()
}

func (r reloadingEntries) Delete(ctx context.Context, id string) error {
	if err := r.EntryRepository.Delete(ctx, id); err != nil {
		return err
	}
	return r.store.Reload()
}

func (r reloadingEntries) Reindex(ctx context.Context, collection string) (int, error) {
	return r.EntryRepository.(storage.EntryReindexer).Reindex(ctx, collection)
}
