package skriveri

import (
	"context"
	"errors"
	"fmt"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// Navigations lists the menus the caller may view on the active site.
func (c *CMS) Navigations(ctx context.Context) ([]*content.Navigation, error) {
	site, err := c.scopeSite(ctx, "")
	if err != nil {
		return nil, err
	}
	s, err := c.Store()
	if err != nil {
		return nil, err
	}
	all, err := s.Navigations().All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]*content.Navigation, 0, len(all))
	for _, n := range all {
		if n.Site != site {
			continue
		}
		ok, err := c.allowed(ctx, NavigationAbility(content.ActionView, n.Handle))
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, n)
		}
	}
	return out, nil
}

// Navigation returns a menu on the active site, including its unresolved entry IDs.
func (c *CMS) Navigation(ctx context.Context, handle string) (*content.Navigation, error) {
	site, err := c.scopeSite(ctx, "")
	if err != nil {
		return nil, err
	}
	if err := c.Authorize(ctx, NavigationAbility(content.ActionView, handle)); err != nil {
		return nil, err
	}
	s, err := c.Store()
	if err != nil {
		return nil, err
	}
	return s.Navigations().Find(ctx, handle, site)
}

// CreateNavigation creates a menu on the active site, returning an error
// matching [ErrExists] if the handle is taken there.
func (c *CMS) CreateNavigation(ctx context.Context, n *content.Navigation) error {
	return c.saveNavigation(ctx, n, true)
}

// SaveNavigation creates or replaces a menu on the active site. Draft and
// scheduled entries may be linked before publication. See [CMS.PublicNavigation].
// A version from [WithExpectedVersion] limits the save to the menu as
// [storage.NavigationVersion] fingerprinted it; otherwise it fails with a
// *VersionConflictError.
func (c *CMS) SaveNavigation(ctx context.Context, n *content.Navigation) error {
	return c.saveNavigation(ctx, n, false)
}

func (c *CMS) saveNavigation(ctx context.Context, n *content.Navigation, create bool) error {
	site, err := c.scopeSite(ctx, "")
	if err != nil {
		return err
	}
	if err := content.ValidateNavigation(n); err != nil {
		return err
	}
	if n.Site != "" && n.Site != site {
		return &content.ConfigError{Kind: content.KindNavigation, Handle: n.Handle, Problems: []string{"site: save the navigation on the active site"}}
	}
	s, err := c.Store()
	if err != nil {
		return err
	}
	c.navigationMu.Lock()
	defer c.navigationMu.Unlock()
	repo := s.Navigations()
	existing, err := repo.Find(ctx, n.Handle, site)
	switch {
	case err != nil && !errors.Is(err, storage.ErrNotFound):
		return err
	case create || err != nil:
		if denied := c.Authorize(ctx, NavigationAbility(content.ActionCreate, "")); denied != nil {
			return denied
		}
		if err == nil {
			return &existsError{message: fmt.Sprintf("skriveri: navigation %q already exists; use another handle", n.Handle)}
		}
	default:
		if err := c.Authorize(ctx, NavigationAbility(content.ActionEdit, n.Handle)); err != nil {
			return err
		}
	}
	if err != nil {
		existing = nil
	}
	// A precondition from [WithExpectedVersion] is checked under the lock;
	// a menu that does not exist yet has no version to match.
	if err := storage.CheckVersion(ctx, storage.NavigationVersion(existing)); err != nil {
		return err
	}
	ctx = storage.WithoutExpectedVersion(ctx)
	if err := c.checkNavigationEntries(ctx, site, n.Handle, "items", n.Items); err != nil {
		return err
	}
	menu := *n
	menu.Site = site
	if err := repo.Save(ctx, &menu); err != nil {
		return err
	}
	n.Site = site
	return nil
}

func (c *CMS) checkNavigationEntries(ctx context.Context, site, handle, path string, items []content.NavigationItem) error {
	for i, item := range items {
		field := fmt.Sprintf("%s.%d", path, i)
		if item.Entry != "" {
			e, err := c.Entry(ctx, item.Entry)
			if err != nil && !errors.Is(err, storage.ErrNotFound) {
				return err
			}
			if err != nil || e.Site != site {
				return &content.ConfigError{Kind: content.KindNavigation, Handle: handle, Problems: []string{field + ".entry: choose an existing entry on this site"}}
			}
		}
		if len(item.Children) != 0 {
			if err := c.checkNavigationEntries(ctx, site, handle, field+".children", item.Children); err != nil {
				return err
			}
		}
	}
	return nil
}

// DeleteNavigation removes only the active site's menu with this handle.
func (c *CMS) DeleteNavigation(ctx context.Context, handle string) error {
	site, err := c.scopeSite(ctx, "")
	if err != nil {
		return err
	}
	if err := c.Authorize(ctx, NavigationAbility(content.ActionDelete, handle)); err != nil {
		return err
	}
	s, err := c.Store()
	if err != nil {
		return err
	}
	c.navigationMu.Lock()
	defer c.navigationMu.Unlock()
	return s.Navigations().Delete(ctx, handle, site)
}
