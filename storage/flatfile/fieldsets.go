package flatfile

import (
	"context"
	"errors"
	"maps"
	"path/filepath"
	"slices"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

var _ storage.BlueprintSources = blueprintRepo{}

func (r blueprintRepo) Sources(ctx context.Context) ([]*content.Blueprint, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	r.s.mu.RLock()
	defer r.s.mu.RUnlock()
	return blueprintCopies(r.s.idx.sources), nil
}

func (r blueprintRepo) Fieldsets(ctx context.Context) ([]*content.Blueprint, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	r.s.mu.RLock()
	defer r.s.mu.RUnlock()
	return blueprintCopies(r.s.idx.fieldsets), nil
}

func (r blueprintRepo) SaveFieldset(ctx context.Context, b *content.Blueprint) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if b == nil {
		return errors.New("skriveri: cannot save a nil fieldset")
	}
	s := r.s
	if err := b.CheckFieldset(s.types); err != nil {
		return err
	}
	h, err := element(b.Handle)
	if err != nil {
		return err
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	// Validate every affected definition before changing the shared file.
	sets := maps.Clone(s.idx.fieldsets)
	sets[h] = b
	for _, key := range slices.Sorted(maps.Keys(s.idx.sources)) {
		src := s.idx.sources[key]
		if !slices.Contains(src.Imports, h) {
			continue
		}
		bp, err := content.ResolveBlueprint(src, sets)
		if err != nil {
			return err
		}
		if err := bp.Check(s.types); err != nil {
			return err
		}
	}
	path := filepath.Join(s.root, "fieldsets", h+".yaml")
	before := s.configSnapshot(path)
	if err := content.SaveBlueprint(path, b); err != nil {
		return err
	}
	return s.reloadAfterWrite(ctx, path, before)
}

func (s *Store) loadFieldsets(idx *index) error {
	dir := filepath.Join(s.root, "fieldsets")
	handles, err := yamlFiles(dir, "fieldset", idx)
	if err != nil {
		return err
	}
	for _, handle := range handles {
		path := filepath.Join(dir, handle+".yaml")
		b, err := content.LoadBlueprint(path)
		if err == nil {
			err = b.CheckFieldset(s.types)
		}
		if err != nil {
			idx.report(path, err)
			continue
		}
		idx.fieldsets[handle] = b
	}
	return nil
}
