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
	s.above = map[string]bool{}
	if err := s.watchRoot(); err != nil {
		w.Close()
		return fmt.Errorf("skriveri: cannot watch content directory: %w", err)
	}
	go s.watchLoop()
	return nil
}

// watchRoot watches the root and every directory below it. While the root
// does not exist, it watches the nearest directory above it that does
// instead, so that the root, or a directory on the way to it, is seen when
// it is created; once the root exists, those watches are removed. It is
// called when watching starts, and then only by the watch loop.
func (s *Store) watchRoot() error {
	for {
		if _, err := os.Stat(s.root); err == nil {
			for dir := range s.above {
				_ = s.watcher.Remove(dir)
				delete(s.above, dir)
			}
			return s.addTree(s.root)
		}
		dir := existingParent(s.root)
		if dir == "" {
			// Something that is not a directory is in the way, so the
			// root can't be created until it is moved; there is nothing
			// to watch.
			return nil
		}
		if s.above[dir] {
			return nil
		}
		if err := s.watcher.Add(dir); err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue // Removed meanwhile: look further up.
			}
			return err
		}
		s.above[dir] = true
		// A directory created below dir before the watch was added sends
		// no event, so look again.
		if existingParent(s.root) == dir {
			if _, err := os.Stat(s.root); err != nil {
				return nil
			}
		}
	}
}

// existingParent returns the nearest directory above path that exists, or
// "" when the nearest thing that exists is not a directory.
func existingParent(path string) string {
	for {
		parent := filepath.Dir(path)
		if parent == path {
			return ""
		}
		if fi, err := os.Stat(parent); err == nil {
			if fi.IsDir() {
				return parent
			}
			return ""
		}
		path = parent
	}
}

// onRootPath reports whether path is the root or a directory above it.
func (s *Store) onRootPath(path string) bool {
	path, root := filepath.Clean(path), filepath.Clean(s.root)
	if path == root {
		return true
	}
	rel, err := filepath.Rel(path, root)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// ignored reports whether a path is hidden (a temporary file, or a
// directory such as .git) relative to the root, or, for a store opened
// WithoutEntries, is an entry or term directory or file, or a global
// set's values.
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
	// Without entries, only the definitions directly in collections/,
	// taxonomies/, and globals/ count: the entry, term, and values
	// directories below them, and anything in them, are ignored.
	if s.noEntries && len(parts) >= 2 && (parts[0] == "collections" || parts[0] == "taxonomies" || parts[0] == "globals") {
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
	// dirty holds the paths events named since the last reload; force is
	// set when an event can't be judged by a path.
	dirty := map[string]bool{}
	force := false
	// recheck is set while an unexplained batch waits one more quiet
	// period for its writer to note it.
	recheck := false
	for {
		select {
		case <-s.stop:
			return
		case ev, ok := <-s.watcher.Events:
			if !ok {
				return
			}
			if ev.Op == fsnotify.Chmod {
				continue
			}
			if s.onRootPath(ev.Name) {
				// The root, or a directory on the way to it, was created,
				// removed, or renamed: watch the root if it is there now,
				// or what is above it until it is, and reload.
				_ = s.watchRoot()
				force = true
				timer.Reset(s.debounce)
				continue
			}
			if s.ignored(ev.Name) {
				continue
			}
			if ev.Has(fsnotify.Create) {
				if fi, err := os.Stat(ev.Name); err == nil && fi.IsDir() {
					// Files created in the directory before it was watched are
					// picked up by the reload below.
					_ = s.addTree(ev.Name)
				}
			}
			dirty[ev.Name] = true
			timer.Reset(s.debounce)
		case _, ok := <-s.watcher.Errors:
			if !ok {
				return
			}
			// The kernel queue overflowed or similar: events may be lost,
			// so reload to be safe.
			force = true
			timer.Reset(s.debounce)
		case <-timer.C:
			own := s.takeOwn()
			if !force && s.explained(dirty, own) {
				// Only the store's own writes, which updated the index.
				clear(dirty)
				recheck = false
				continue
			}
			if !force && !recheck {
				// A writer notes its file just after writing it, so on a
				// busy machine the event can come first: look once more
				// after another quiet period before reloading.
				recheck = true
				timer.Reset(s.debounce)
				continue
			}
			clear(dirty)
			force = false
			recheck = false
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

// ownState is what a path looked like just after the store wrote or removed
// it.
type ownState struct {
	exists bool
	size   int64
	mtime  time.Time
	// noted is when the store noted the path.
	noted time.Time
}

// ownKeep is how long a noted path explains its events. A path is not
// forgotten when the watch loop first looks: its events can be split over
// several quiet periods on a busy machine, and each event is still checked
// against the file's current state, so an external edit is seen.
const ownKeep = 5 * time.Second

// noteOwn records the state of paths the store has just written or removed,
// so the watch loop can tell the events they cause from external changes.
// Writers call it with writeMu held, after the index is updated.
func (s *Store) noteOwn(paths ...string) {
	if s.watcher == nil {
		return
	}
	s.ownMu.Lock()
	defer s.ownMu.Unlock()
	if s.own == nil {
		s.own = map[string]ownState{}
	}
	for _, p := range paths {
		// Only files under the content root are the store's; anything else
		// is never looked at, so a reload still runs for it.
		rel, err := filepath.Rel(s.root, filepath.Clean(p))
		if err != nil || !filepath.IsLocal(rel) {
			continue
		}
		path := filepath.Join(s.root, rel)
		st := statOwn(path)
		st.noted = time.Now()
		s.own[path] = st
	}
}

func statOwn(path string) ownState {
	fi, err := os.Lstat(path)
	if err != nil || fi.IsDir() {
		return ownState{}
	}
	return ownState{exists: true, size: fi.Size(), mtime: fi.ModTime()}
}

// takeOwn returns the paths the store noted in the last ownKeep, and
// forgets those noted before.
func (s *Store) takeOwn() map[string]ownState {
	s.ownMu.Lock()
	defer s.ownMu.Unlock()
	now := time.Now()
	own := make(map[string]ownState, len(s.own))
	for path, st := range s.own {
		if now.Sub(st.noted) > ownKeep {
			delete(s.own, path)
			continue
		}
		own[path] = st
	}
	return own
}

// explained reports whether every dirty path is as the store left it: a
// file it wrote or removed and nobody has touched since, or a directory
// holding only such files.
func (s *Store) explained(dirty map[string]bool, own map[string]ownState) bool {
	for path := range dirty {
		if !pathExplained(filepath.Clean(path), own) {
			return false
		}
	}
	return true
}

func pathExplained(path string, own map[string]ownState) bool {
	fi, err := os.Lstat(path)
	if err == nil && fi.IsDir() {
		ok := true
		_ = filepath.WalkDir(path, func(p string, d fs.DirEntry, err error) error {
			if err != nil || !ok {
				return nil
			}
			if !d.IsDir() && !d.Type().IsRegular() {
				ok = false
			} else if !d.IsDir() && strings.HasPrefix(d.Name(), ".") {
				return nil // Hidden files are not content.
			} else if !d.IsDir() && !pathExplained(p, own) {
				ok = false
			}
			return nil
		})
		return ok
	}
	want, noted := own[path]
	if !noted {
		return false
	}
	got := statOwn(path)
	return got.exists == want.exists && got.size == want.size && got.mtime.Equal(want.mtime)
}
