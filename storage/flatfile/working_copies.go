package flatfile

import (
	"cmp"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/internal/copyscan"
	"github.com/caskstack/skriveri/internal/durable"
	"github.com/caskstack/skriveri/storage"
	"github.com/caskstack/skriveri/storage/internal/workingcopy"
)

var _ storage.WorkingCopyRepository = entryRepo{}

// Private snapshots live beside the content directory, outside its index,
// watcher and normal exports. Each content root has its own namespace.
func (r entryRepo) copyDir() (string, error) {
	if r.s.noEntries {
		return "", errNoEntries
	}
	root, err := filepath.Abs(r.s.root)
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(root), "."+filepath.Base(root)+"-working-copies"), nil
}

func (r entryRepo) FindWorkingCopy(ctx context.Context, id string) (*content.WorkingCopy, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	dir, err := r.copyDir()
	if err != nil {
		return nil, err
	}
	missing := &storage.NotFoundError{Kind: "working copy", Key: id}
	if !content.ValidID(id) {
		return nil, missing
	}
	data, err := os.ReadFile(filepath.Join(dir, id+".json"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, missing
	}
	if err != nil {
		return nil, err
	}
	return workingcopy.Decode(id, data)
}

// A lock directory per ID serializes the read/compare/write sequence
// across stores, including separate panel and scheduler processes. A
// concurrent writer must reload. See lockCopy for a lock whose holder died.
func (r entryRepo) changeCopy(ctx context.Context, id, expected string, change func(string) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !content.ValidID(id) {
		return storage.ErrWorkingCopyConflict
	}
	dir, err := r.copyDir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	release, err := lockCopy(filepath.Join(dir, id+".lock"))
	if err != nil {
		return err
	}
	defer release()
	w, err := r.FindWorkingCopy(ctx, id)
	if err != nil && !errors.Is(err, storage.ErrNotFound) {
		return err
	}
	if (w == nil && expected != "") || (w != nil && w.Version != expected) {
		return storage.ErrWorkingCopyConflict
	}
	return change(filepath.Join(dir, id+".json"))
}

func (r entryRepo) SaveWorkingCopy(ctx context.Context, w *content.WorkingCopy, expected string) error {
	data, err := workingcopy.Encode(w, expected)
	if err != nil {
		return err
	}
	return r.changeCopy(ctx, w.Entry.ID, expected, func(path string) error {
		f, err := os.CreateTemp(filepath.Dir(path), ".writing-*")
		if err != nil {
			return err
		}
		defer os.Remove(f.Name())
		_, err = f.Write(data)
		if err == nil {
			err = f.Sync()
		}
		closeErr := f.Close()
		if err != nil {
			return err
		}
		if closeErr != nil {
			return closeErr
		}
		if err := os.Rename(f.Name(), path); err != nil {
			return err
		}
		return durable.SyncDir(filepath.Dir(path))
	})
}

func (r entryRepo) DeleteWorkingCopy(ctx context.Context, id, expected string) error {
	if expected == "" {
		return storage.ErrWorkingCopyConflict
	}
	return r.changeCopy(ctx, id, expected, os.Remove)
}

func (r entryRepo) CommitWorkingCopy(ctx context.Context, id, expected string, publish func(context.Context) error) error {
	if expected == "" {
		return storage.ErrWorkingCopyConflict
	}
	return r.changeCopy(ctx, id, expected, func(path string) error {
		// A long-lived scheduler may have watching disabled, or a watch
		// event may still be pending. Check the live base against disk.
		if err := r.s.Reload(); err != nil {
			return err
		}
		if err := publish(ctx); err != nil {
			return err
		}
		return os.Remove(path)
	})
}

func (r entryRepo) DueWorkingCopies(ctx context.Context, now time.Time) ([]*content.WorkingCopy, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	dir, err := r.copyDir()
	if err != nil {
		return nil, err
	}
	files, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []*content.WorkingCopy
	var unreadable copyscan.Unreadable
	for _, file := range files {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		id, ok := strings.CutSuffix(file.Name(), ".json")
		if !ok || !content.ValidID(id) {
			continue
		}
		w, err := r.FindWorkingCopy(ctx, id)
		if errors.Is(err, storage.ErrNotFound) {
			continue
		}
		if err != nil {
			unreadable = append(unreadable, id)
			continue
		}
		if !w.PublishAt.IsZero() && !w.PublishAt.After(now) {
			out = append(out, w)
		}
	}
	slices.SortFunc(out, func(a, b *content.WorkingCopy) int {
		return cmp.Or(a.PublishAt.Compare(b.PublishAt), strings.Compare(a.Entry.ID, b.Entry.ID))
	})
	return out, unreadable.Err()
}
