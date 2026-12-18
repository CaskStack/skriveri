package flatfile

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
)

// WithContentWritten calls fn after a repository changes content on disk
// and updates its index. Paths include the store root. A move reports the
// old and new paths together, in that order. Reloads, including automatic
// entry metadata repairs, do not call fn.
//
// The store serialises calls with writes and reloads. The callback may
// read the store but must not write to it, reload it or close it.
func WithContentWritten(fn func(context.Context, ...string)) Option {
	return func(s *Store) { s.contentWritten = fn }
}

func (s *Store) written(ctx context.Context, paths ...string) {
	if s.contentWritten != nil {
		s.contentWritten(ctx, paths...)
	}
}

// Configuration saves rewrite even identical files. Compare the bytes only
// when observing writes so a no-op save cannot claim a manual edit.
func (s *Store) configSnapshot(path string) []byte {
	if s.contentWritten == nil {
		return nil
	}
	rel, err := filepath.Rel(s.root, path)
	if err != nil {
		return nil
	}
	root, err := os.OpenRoot(s.root)
	if err != nil {
		return nil
	}
	defer root.Close()
	info, err := root.Lstat(rel)
	if err != nil || !info.Mode().IsRegular() {
		return nil
	}
	data, _ := root.ReadFile(rel)
	return data
}

func (s *Store) reloadAfterWrite(ctx context.Context, path string, before []byte) error {
	s.noteOwn(path)
	if err := s.reloadLocked(); err != nil {
		return err
	}
	after := s.configSnapshot(path)
	if (before == nil) != (after == nil) || !bytes.Equal(before, after) {
		s.written(ctx, path)
	}
	return nil
}
