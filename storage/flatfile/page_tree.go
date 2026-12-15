package flatfile

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

type pageTreeRepo struct{ s *Store }

// PageTrees returns page trees from the configuration directory.
func (s *Store) PageTrees() storage.PageTreeRepository { return pageTreeRepo{s} }

func (s *Store) scanPageTrees(idx *index) error {
	return s.scanSiteConfig(idx, "trees", content.KindPageTree, func(key siteConfigKey, data []byte) error {
		n := &content.PageTree{Collection: key.handle, Site: key.site}
		if err := content.DecodeStrict(data, n); err != nil {
			return err
		}
		if err := content.ValidatePageTree(n); err != nil {
			return err
		}
		idx.pageTrees[key] = n
		return nil
	})
}

func (r pageTreeRepo) All(ctx context.Context) ([]*content.PageTree, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	r.s.mu.RLock()
	defer r.s.mu.RUnlock()
	out := make([]*content.PageTree, 0, len(r.s.idx.pageTrees))
	for _, n := range r.s.idx.pageTrees {
		out = append(out, n.Clone())
	}
	slices.SortFunc(out, func(a, b *content.PageTree) int {
		return cmp.Or(cmp.Compare(a.Collection, b.Collection), cmp.Compare(a.Site, b.Site))
	})
	return out, nil
}

func (r pageTreeRepo) Find(ctx context.Context, collection, site string) (*content.PageTree, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	r.s.mu.RLock()
	defer r.s.mu.RUnlock()
	n := r.s.idx.pageTrees[siteConfigKey{collection, site}]
	if n == nil {
		// A malformed tree must not look like a missing one: otherwise public
		// rendering could promote a descendant to a top-level page.
		path := r.s.siteConfigPath("trees", collection, site)
		if problems := r.s.idx.problems[path]; len(problems) > 0 {
			return nil, &content.ConfigError{Kind: content.KindPageTree, Handle: collection, File: path, Err: problems[0].err}
		}

		return nil, &storage.NotFoundError{Kind: content.KindPageTree, Key: collection}
	}
	return n.Clone(), nil
}

func (r pageTreeRepo) Save(ctx context.Context, n *content.PageTree) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := content.ValidatePageTree(n); err != nil {
		return err
	}
	data, err := content.EncodeYAML(n)
	if err != nil {
		return err
	}
	s := r.s
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	path := s.siteConfigPath("trees", n.Collection, n.Site)
	before := s.configSnapshot(path)
	if err := s.writeSiteConfig("trees", n.Collection, n.Site, data); err != nil {
		return &content.ConfigError{Kind: content.KindPageTree, Handle: n.Collection, File: path, Err: err}
	}
	return s.reloadAfterWrite(ctx, path, before)
}

func (r pageTreeRepo) Delete(ctx context.Context, collection, site string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s := r.s
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if _, ok := s.idx.pageTrees[siteConfigKey{collection, site}]; !ok {
		return &storage.NotFoundError{Kind: content.KindPageTree, Key: collection}
	}
	path := s.siteConfigPath("trees", collection, site)
	before := s.configSnapshot(path)
	if err := s.removeSiteConfig("trees", collection, site); err != nil {
		return fmt.Errorf("skriveri: cannot delete page tree %q in site %q: %w", collection, site, err)
	}
	return s.reloadAfterWrite(ctx, path, before)
}
