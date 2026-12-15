package skriveri

import (
	"cmp"
	"context"
	"errors"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// NavigationLink is one resolved menu item available to public views.
type NavigationLink struct {
	Label    string           `json:"label"`
	URL      string           `json:"url"`
	Data     map[string]any   `json:"data,omitempty"`
	Children []NavigationLink `json:"children,omitempty"`
}

// PublicNavigation resolves the active site's menu at render time. A missing
// menu is empty. Entries without a public destination hide their whole branch.
func (c *CMS) PublicNavigation(ctx context.Context, handle string) ([]NavigationLink, error) {
	n, err := c.Navigation(ctx, handle)
	if errors.Is(err, storage.ErrNotFound) {
		return []NavigationLink{}, nil
	}
	if err != nil {
		return nil, err
	}
	s, err := c.Store()
	if err != nil {
		return nil, err
	}
	now := clockNow(ctx)
	indexes := pageIndexes{}
	var resolve func([]content.NavigationItem) ([]NavigationLink, error)
	resolve = func(items []content.NavigationItem) ([]NavigationLink, error) {
		out := make([]NavigationLink, 0, len(items))
		for _, item := range items {
			link := NavigationLink{Label: item.Label, URL: item.URL, Data: item.Data}
			if item.Entry != "" {
				e, err := s.Entries().Find(ctx, item.Entry)
				if errors.Is(err, storage.ErrNotFound) {
					continue
				}
				if err != nil {
					return nil, err
				}
				if e.Site != n.Site || !public(ctx, e, now, false) {
					continue
				}
				url, err := c.entryURL(ctx, e, indexes)
				var denied *ForbiddenError
				if errors.Is(err, storage.ErrNotFound) || errors.As(err, &denied) {
					continue
				}
				if err != nil {
					return nil, err
				}
				if url == "" {
					continue
				}
				link.Label = cmp.Or(item.Label, entryTitle(e))
				link.URL = url
			}
			if len(item.Children) > 0 {
				children, err := resolve(item.Children)
				if err != nil {
					return nil, err
				}
				link.Children = children
			}
			out = append(out, link)
		}
		return out, nil
	}
	return resolve(n.Items)
}
