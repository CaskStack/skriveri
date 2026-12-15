package flatfile

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// collectionRepo implements storage.CollectionRepository.
type collectionRepo struct{ s *Store }

func (r collectionRepo) All(ctx context.Context) ([]*content.Collection, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	r.s.mu.RLock()
	defer r.s.mu.RUnlock()
	out := make([]*content.Collection, 0, len(r.s.idx.collections))
	for _, c := range r.s.idx.collections {
		out = append(out, c.Clone())
	}
	slices.SortFunc(out, func(a, b *content.Collection) int { return cmp.Compare(a.Handle, b.Handle) })
	return out, nil
}

func (r collectionRepo) Find(ctx context.Context, handle string) (*content.Collection, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	r.s.mu.RLock()
	defer r.s.mu.RUnlock()
	c, ok := r.s.idx.collections[handle]
	if !ok {
		return nil, &storage.NotFoundError{Kind: "collection", Key: handle}
	}
	return c.Clone(), nil
}

func (r collectionRepo) Save(ctx context.Context, c *content.Collection) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if c == nil {
		return errors.New("skriveri: cannot save a nil collection")
	}
	s := r.s
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	path, err := s.writableCollectionPath(c.Handle)
	if err != nil {
		return err
	}
	before := s.configSnapshot(path)
	if err := content.SaveCollection(path, c); err != nil {
		return err
	}
	return s.reloadAfterWrite(ctx, path, before)
}

func (r collectionRepo) Delete(ctx context.Context, handle string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s := r.s
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if _, ok := s.idx.collections[handle]; !ok {
		return &storage.NotFoundError{Kind: "collection", Key: handle}
	}
	n := 0
	for _, slugs := range s.idx.slugs[handle] {
		n += len(slugs)
	}
	if n > 0 {
		return fmt.Errorf("skriveri: collection %q still has %d entries; delete them first: %w", handle, n, storage.ErrCollectionNotEmpty)
	}
	path, err := s.writableCollectionPath(handle)
	if err != nil {
		return err
	}
	before := s.configSnapshot(path)
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("skriveri: cannot delete collection %q: %w", handle, err)
	}
	return s.reloadAfterWrite(ctx, path, before)
}

// blueprintRepo implements storage.BlueprintRepository.
type blueprintRepo struct{ s *Store }

func (r blueprintRepo) All(ctx context.Context) ([]*content.Blueprint, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	r.s.mu.RLock()
	defer r.s.mu.RUnlock()
	return blueprintCopies(r.s.idx.blueprints), nil
}

func blueprintCopies(defs map[string]*content.Blueprint) []*content.Blueprint {
	out := make([]*content.Blueprint, 0, len(defs))
	for _, b := range defs {
		out = append(out, b.Clone())
	}
	slices.SortFunc(out, func(a, b *content.Blueprint) int { return cmp.Compare(a.Handle, b.Handle) })
	return out
}

func (r blueprintRepo) Find(ctx context.Context, handle string) (*content.Blueprint, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	r.s.mu.RLock()
	defer r.s.mu.RUnlock()
	b, ok := r.s.idx.blueprints[handle]
	if !ok {
		return nil, &storage.NotFoundError{Kind: "blueprint", Key: handle}
	}
	return b.Clone(), nil
}

func (r blueprintRepo) Save(ctx context.Context, b *content.Blueprint) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if b == nil {
		return errors.New("skriveri: cannot save a nil blueprint")
	}
	s := r.s
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	resolved, err := content.ResolveBlueprint(b, s.idx.fieldsets)
	if err != nil {
		return err
	}
	if err := resolved.Check(s.types); err != nil {
		return err
	}
	path, err := s.writableBlueprintPath(b.Handle)
	if err != nil {
		return err
	}
	before := s.configSnapshot(path)
	if err := content.SaveBlueprint(path, b); err != nil {
		return err
	}
	return s.reloadAfterWrite(ctx, path, before)
}

func (r blueprintRepo) Delete(ctx context.Context, handle string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s := r.s
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if _, ok := s.idx.sources[handle]; !ok {
		return &storage.NotFoundError{Kind: "blueprint", Key: handle}
	}
	var users []string
	for _, c := range s.idx.collections {
		if c.BlueprintHandle() == handle {
			users = append(users, c.Handle)
		}
	}
	if len(users) > 0 {
		slices.Sort(users)
		return fmt.Errorf("skriveri: blueprint %q is used by collections %v; change or delete them first: %w", handle, users, storage.ErrBlueprintInUse)
	}
	path, err := s.writableBlueprintPath(handle)
	if err != nil {
		return err
	}
	before := s.configSnapshot(path)
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("skriveri: cannot delete blueprint %q: %w", handle, err)
	}
	return s.reloadAfterWrite(ctx, path, before)
}
