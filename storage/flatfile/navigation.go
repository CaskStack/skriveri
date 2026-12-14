package flatfile

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

type navigationKey struct{ handle, site string }
type navigationRepo struct{ s *Store }

// Navigations returns menu definitions from the configuration directory.
func (s *Store) Navigations() storage.NavigationRepository { return navigationRepo{s} }

// A validated site and handle each name a single path component.
// Base("") is "." for the default site's navigation directory.
func (s *Store) navigationDir(site string) string {
	return filepath.Join(s.root, "navigation", filepath.Base(site))
}
func (s *Store) navigationPath(handle, site string) string {
	return filepath.Join(s.navigationDir(site), filepath.Base(handle)+".yaml")
}

func (s *Store) scanNavigations(idx *index) error {
	root := s.navigationDir("")
	entries, err := readDir(root)
	if err != nil {
		return fmt.Errorf("skriveri: cannot read %s: %w", root, err)
	}
	sites := []string{""}
	for _, de := range entries {
		site := de.Name()
		if !de.IsDir() || strings.HasPrefix(site, ".") {
			continue
		}
		if !content.ValidSiteHandle(site) {
			idx.report(filepath.Join(root, site), fmt.Errorf("invalid navigation site %q: %s", site, content.SiteHandleRule))
			continue
		}
		sites = append(sites, site)
	}
	for _, site := range sites {
		handles, err := yamlFiles(s.navigationDir(site), content.KindNavigation, idx)
		if err != nil {
			return err
		}
		for _, handle := range handles {
			path := s.navigationPath(handle, site)
			n := &content.Navigation{Handle: handle, Site: site}
			data, err := os.ReadFile(path)
			if err == nil {
				err = content.DecodeStrict(data, n)
			}
			if err == nil {
				err = content.ValidateNavigation(n)
			}
			if err != nil {
				idx.report(path, err)
				continue
			}
			idx.navigations[navigationKey{handle, site}] = n
		}
	}
	return nil
}

func (r navigationRepo) All(ctx context.Context) ([]*content.Navigation, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	r.s.mu.RLock()
	defer r.s.mu.RUnlock()
	out := make([]*content.Navigation, 0, len(r.s.idx.navigations))
	for _, n := range r.s.idx.navigations {
		out = append(out, n.Clone())
	}
	slices.SortFunc(out, func(a, b *content.Navigation) int {
		return cmp.Or(cmp.Compare(a.Handle, b.Handle), cmp.Compare(a.Site, b.Site))
	})
	return out, nil
}

func (r navigationRepo) Find(ctx context.Context, handle, site string) (*content.Navigation, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	r.s.mu.RLock()
	defer r.s.mu.RUnlock()
	n := r.s.idx.navigations[navigationKey{handle, site}]
	if n == nil {
		return nil, &storage.NotFoundError{Kind: content.KindNavigation, Key: handle}
	}
	return n.Clone(), nil
}

func (r navigationRepo) Save(ctx context.Context, n *content.Navigation) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := content.ValidateNavigation(n); err != nil {
		return err
	}
	// json.Number is a string to the YAML encoder. Keep numeric item
	// fields numeric when commands and agents save their input.
	menu := n.Clone()
	plainNavigationData(menu.Items)
	data, err := content.EncodeYAML(menu)
	if err != nil {
		return err
	}
	s := r.s
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	path := s.navigationPath(n.Handle, n.Site)
	if err := s.writeNavigation(n.Handle, n.Site, data); err != nil {
		return &content.ConfigError{Kind: content.KindNavigation, Handle: n.Handle, File: path, Err: err}
	}
	return s.reloadLocked()
}

// Keep mutations beneath the content root even if a directory is replaced
// with a symlink after the index was loaded. Open the directory once so the
// temporary file and its final name belong to the same directory.
func (s *Store) openNavigationDir(site string, create bool) (*os.Root, error) {
	if create {
		if err := os.MkdirAll(s.root, 0755); err != nil {
			return nil, err
		}
	}
	root, err := os.OpenRoot(s.root)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	dir := filepath.Join("navigation", site)
	if create {
		if err := root.MkdirAll(dir, 0755); err != nil {
			return nil, err
		}
	}
	return root.OpenRoot(dir)
}

func (s *Store) writeNavigation(handle, site string, data []byte) error {
	dir, err := s.openNavigationDir(site, true)
	if err != nil {
		return err
	}
	defer dir.Close()
	name := ".skriveri-" + rand.Text() + ".tmp"
	tmp, err := dir.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer dir.Remove(name)
	_, err = tmp.Write(data)
	if err == nil {
		err = tmp.Chmod(0644)
	}
	if err == nil {
		err = tmp.Sync()
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return dir.Rename(name, handle+".yaml")
}

func plainNavigationData(items []content.NavigationItem) {
	for i := range items {
		items[i].Data = content.PlainData(items[i].Data)
		plainNavigationData(items[i].Children)
	}
}

func (r navigationRepo) Delete(ctx context.Context, handle, site string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s := r.s
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if _, ok := s.idx.navigations[navigationKey{handle, site}]; !ok {
		return &storage.NotFoundError{Kind: content.KindNavigation, Key: handle}
	}
	dir, err := s.openNavigationDir(site, false)
	if err == nil {
		err = dir.Remove(handle + ".yaml")
		dir.Close()
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("skriveri: cannot delete navigation %q in site %q: %w", handle, site, err)
	}
	return s.reloadLocked()
}
