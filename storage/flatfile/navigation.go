package flatfile

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

type navigationRepo struct{ s *Store }

// Navigations returns menu definitions from the configuration directory.
func (s *Store) Navigations() storage.NavigationRepository { return navigationRepo{s} }

func (s *Store) scanNavigations(idx *index) error {
	return s.scanSiteConfig(idx, "navigation", content.KindNavigation, func(key siteConfigKey, data []byte) error {
		n := &content.Navigation{Handle: key.handle, Site: key.site}
		if err := content.DecodeStrict(data, n); err != nil {
			return err
		}
		if err := content.ValidateNavigation(n); err != nil {
			return err
		}
		idx.navigations[key] = n
		return nil
	})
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
	n := r.s.idx.navigations[siteConfigKey{handle, site}]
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
	path := s.siteConfigPath("navigation", n.Handle, n.Site)
	before := s.configSnapshot(path)
	if err := s.writeSiteConfig("navigation", n.Handle, n.Site, data); err != nil {
		return &content.ConfigError{Kind: content.KindNavigation, Handle: n.Handle, File: path, Err: err}
	}
	return s.reloadAfterWrite(ctx, path, before)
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
	if _, ok := s.idx.navigations[siteConfigKey{handle, site}]; !ok {
		return &storage.NotFoundError{Kind: content.KindNavigation, Key: handle}
	}
	path := s.siteConfigPath("navigation", handle, site)
	before := s.configSnapshot(path)
	if err := s.removeSiteConfig("navigation", handle, site); err != nil {
		return fmt.Errorf("skriveri: cannot delete navigation %q in site %q: %w", handle, site, err)
	}
	return s.reloadAfterWrite(ctx, path, before)
}
