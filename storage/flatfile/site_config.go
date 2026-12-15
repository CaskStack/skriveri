package flatfile

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/caskstack/skriveri/content"
)

type siteConfigKey struct{ handle, site string }

func (s *Store) siteConfigPath(section, handle, site string) string {
	return filepath.Join(s.root, section, filepath.Base(site), filepath.Base(handle)+".yaml")
}

// scanSiteConfig visits default-site definitions and one directory per
// named site. Only validated file and directory handles reach the caller.
func (s *Store) scanSiteConfig(idx *index, section, kind string, load func(siteConfigKey, []byte) error) error {
	root := filepath.Join(s.root, section)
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
			idx.report(filepath.Join(root, site), fmt.Errorf("invalid %s site %q: %s", kind, site, content.SiteHandleRule))
			continue
		}
		sites = append(sites, site)
	}
	for _, site := range sites {
		handles, err := yamlFiles(filepath.Join(root, site), kind, idx)
		if err != nil {
			return err
		}
		if len(handles) == 0 {
			continue
		}
		dir, err := s.openSiteConfigDir(section, site, false)
		if err != nil {
			return fmt.Errorf("skriveri: cannot open %s in site %q: %w", section, site, err)
		}
		for _, handle := range handles {
			path := s.siteConfigPath(section, handle, site)
			data, err := dir.ReadFile(handle + ".yaml")
			if err == nil {
				err = load(siteConfigKey{handle, site}, data)
			}
			if err != nil {
				idx.report(path, err)
			}
		}
		dir.Close()
	}
	return nil
}

// Keep mutations beneath the content root even if a directory is replaced
// with a symlink after the index was loaded. Open the directory once so the
// temporary file and its final name belong to the same directory.
func (s *Store) openSiteConfigDir(section, site string, create bool) (*os.Root, error) {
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
	dir := filepath.Join(section, site)
	if create {
		if err := root.MkdirAll(dir, 0755); err != nil {
			return nil, err
		}
	}
	return root.OpenRoot(dir)
}

func (s *Store) writeSiteConfig(section, handle, site string, data []byte) error {
	dir, err := s.openSiteConfigDir(section, site, true)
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

func (s *Store) removeSiteConfig(section, handle, site string) error {
	dir, err := s.openSiteConfigDir(section, site, false)
	if err == nil {
		err = dir.Remove(handle + ".yaml")
		dir.Close()
	}
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}
