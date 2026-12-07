package flatfile

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/fsnotify/fsnotify"
)

// startWatching watches the root and every directory below it, and starts
// the goroutine that reloads the index after external changes.
func (s *Store) startWatching() error {
	w, err := fsnotify.NewWatcher()
	if err != nil {
		return fmt.Errorf("skriveri: cannot watch content directory: %w", err)
	}
	s.watcher = w
	s.stop = make(chan struct{})
	s.watchDone = make(chan struct{})
	if err := s.addTree(s.root); err != nil {
		w.Close()
		return fmt.Errorf("skriveri: cannot watch content directory: %w", err)
	}
	go s.watchLoop()
	return nil
}

// ignored reports whether a path is hidden (a temporary file, or a
// directory such as .git) relative to the root, or, for a store opened
// WithoutEntries, is an entry directory or file.
func (s *Store) ignored(path string) bool {
	rel, err := filepath.Rel(s.root, path)
	if err != nil || rel == "." {
		return false
	}
	parts := strings.Split(filepath.ToSlash(rel), "/")
	for _, part := range parts {
		if strings.HasPrefix(part, ".") {
			return true
		}
	}
	// Without entries, only the definitions directly in collections/ count:
	// the entry directories below it, and anything in them, are ignored.
	if s.noEntries && len(parts) >= 2 && parts[0] == "collections" {
		return len(parts) > 2 || filepath.Ext(parts[1]) != ".yaml"
	}
	return false
}

// addTree watches dir and every directory below it.
func (s *Store) addTree(dir string) error {
	return filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil // Removed while walking.
			}
			return err
		}
		if !d.IsDir() {
			return nil
		}
		if s.ignored(path) {
			return filepath.SkipDir
		}
		if err := s.watcher.Add(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	})
}

func (s *Store) watchLoop() {
	defer close(s.watchDone)
	timer := time.NewTimer(time.Hour)
	timer.Stop()
	defer timer.Stop()
	for {
		select {
		case <-s.stop:
			return
		case ev, ok := <-s.watcher.Events:
			if !ok {
				return
			}
			if s.ignored(ev.Name) || ev.Op == fsnotify.Chmod {
				continue
			}
			if ev.Has(fsnotify.Create) {
				if fi, err := os.Stat(ev.Name); err == nil && fi.IsDir() {
					// Files created in the directory before it was watched are
					// picked up by the reload below.
					_ = s.addTree(ev.Name)
				}
			}
			timer.Reset(s.debounce)
		case _, ok := <-s.watcher.Errors:
			if !ok {
				return
			}
			// The kernel queue overflowed or similar: events may be lost,
			// so reload to be safe.
			timer.Reset(s.debounce)
		case <-timer.C:
			if err := s.Reload(); err != nil {
				s.reportRootProblem(err)
			}
		}
	}
}

// reportRootProblem records a reload failure in Problems.
func (s *Store) reportRootProblem(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.idx.problems, s.root)
	s.idx.report(s.root, err)
}
