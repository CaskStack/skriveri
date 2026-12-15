package storage

import (
	"context"
	"fmt"

	"github.com/caskstack/skriveri/content"
)

// copyPage is how many entries Copy reads from the source at a time.
const copyPage = 500

// Copy copies every blueprint, collection, taxonomy, global set, form
// definition, navigation, page tree, entry, and term from src to dst, in every site,
// through the repository interfaces only, so it moves content between any
// two drivers (for example, flat files to a database and back). It returns
// the number of entries copied.
//
// Blueprints, collections, taxonomies, global set definitions, menus, page trees, and form
// definitions are saved first, replacing definitions with the same handles
// in dst; then the stored
// values of each global set, which an unchanged value in dst leaves as it
// is. Entries are saved collection by collection in ID
// order and keep their IDs, sites, origins, slugs, statuses, dates, data,
// and CreatedAt, so
// copying again updates the same entries rather than duplicating them. An
// entry whose content is unchanged in dst is left as it is. UpdatedAt is
// not kept: [EntryRepository.Save] sets it to the time of the copy for each
// entry it writes.
//
// Copy stops at the first error, which names the entry or definition that
// failed; what it copied before stays in dst. Entries in dst that src does
// not have are left alone. An entry whose slug another entry already uses
// in dst fails with a *SlugTakenError. Form submissions and revisions are
// runtime data, not content, and are not copied (see [CopyRevisions]).
//
// The stored data of terms is copied after the entries, taxonomy by
// taxonomy, keeping each term's title, data, and CreatedAt; as with
// entries, a term whose data is unchanged in dst is left as it is, and
// terms dst has that src does not are left alone.
func Copy(ctx context.Context, dst, src Store) (int, error) {
	blueprints, err := src.Blueprints().All(ctx)
	if err != nil {
		return 0, fmt.Errorf("skriveri: copy: cannot list blueprints: %w", err)
	}
	for _, b := range blueprints {
		if err := dst.Blueprints().Save(ctx, b); err != nil {
			return 0, fmt.Errorf("skriveri: copy: cannot save blueprint %q: %w", b.Handle, err)
		}
	}
	collections, err := src.Collections().All(ctx)
	if err != nil {
		return 0, fmt.Errorf("skriveri: copy: cannot list collections: %w", err)
	}
	for _, c := range collections {
		if err := dst.Collections().Save(ctx, c); err != nil {
			return 0, fmt.Errorf("skriveri: copy: cannot save collection %q: %w", c.Handle, err)
		}
	}
	taxonomies, err := src.Taxonomies().All(ctx)
	if err != nil {
		return 0, fmt.Errorf("skriveri: copy: cannot list taxonomies: %w", err)
	}
	for _, t := range taxonomies {
		if err := dst.Taxonomies().Save(ctx, t); err != nil {
			return 0, fmt.Errorf("skriveri: copy: cannot save taxonomy %q: %w", t.Handle, err)
		}
	}
	if err := copyGlobals(ctx, dst, src); err != nil {
		return 0, err
	}
	if err := copyForms(ctx, dst, src); err != nil {
		return 0, err
	}
	menus, err := src.Navigations().All(ctx)
	if err != nil {
		return 0, fmt.Errorf("skriveri: copy: cannot list navigation menus: %w", err)
	}
	for _, menu := range menus {
		if err := dst.Navigations().Save(ctx, menu); err != nil {
			return 0, fmt.Errorf("skriveri: copy: cannot save navigation %q in site %q: %w", menu.Handle, menu.Site, err)
		}
	}
	trees, err := src.PageTrees().All(ctx)
	if err != nil {
		return 0, fmt.Errorf("skriveri: copy: cannot list page trees: %w", err)
	}
	for _, tree := range trees {
		if err := dst.PageTrees().Save(ctx, tree); err != nil {
			return 0, fmt.Errorf("skriveri: copy: cannot save page tree %q in site %q: %w", tree.Collection, tree.Site, err)
		}
	}
	n := 0
	for _, c := range collections {
		for offset := 0; ; offset += copyPage {
			page, err := src.Entries().Query(ctx, content.NewQuery(c.Handle).WithSite(content.AllSites).WithLimit(copyPage).WithOffset(offset))
			if err != nil {
				return n, fmt.Errorf("skriveri: copy: cannot read the entries of collection %q: %w", c.Handle, err)
			}
			for _, e := range page {
				if err := dst.Entries().Save(ctx, e); err != nil {
					return n, fmt.Errorf("skriveri: copy: cannot save entry %s (%s/%s): %w", e.ID, e.Collection, e.Slug, err)
				}
				n++
			}
			if len(page) < copyPage {
				break
			}
		}
	}
	for _, t := range taxonomies {
		terms, err := src.Terms().All(ctx, t.Handle)
		if err != nil {
			return n, fmt.Errorf("skriveri: copy: cannot read the terms of taxonomy %q: %w", t.Handle, err)
		}
		for _, term := range terms {
			if err := dst.Terms().Save(ctx, term); err != nil {
				return n, fmt.Errorf("skriveri: copy: cannot save term %q of taxonomy %q: %w", term.Slug, t.Handle, err)
			}
		}
	}
	return n, nil
}

// copyGlobals copies the global set definitions, then their stored values.
func copyGlobals(ctx context.Context, dst, src Store) error {
	sets, err := src.GlobalSets().All(ctx)
	if err != nil {
		return fmt.Errorf("skriveri: copy: cannot list global sets: %w", err)
	}
	for _, g := range sets {
		if err := dst.GlobalSets().Save(ctx, g); err != nil {
			return fmt.Errorf("skriveri: copy: cannot save global set %q: %w", g.Handle, err)
		}
	}
	values, err := src.Globals().All(ctx)
	if err != nil {
		return fmt.Errorf("skriveri: copy: cannot read the values of the global sets: %w", err)
	}
	for _, v := range values {
		if err := dst.Globals().Save(ctx, v); err != nil {
			if v.Site != "" {
				return fmt.Errorf("skriveri: copy: cannot save the values of global set %q in site %q: %w", v.Handle, v.Site, err)
			}
			return fmt.Errorf("skriveri: copy: cannot save the values of global set %q: %w", v.Handle, err)
		}
	}

	return nil
}

// copyForms copies the form definitions. Submissions are runtime data, not
// content, and are not copied.
func copyForms(ctx context.Context, dst, src Store) error {
	forms, err := src.Forms().All(ctx)
	if err != nil {
		return fmt.Errorf("skriveri: copy: cannot list forms: %w", err)
	}
	for _, f := range forms {
		if err := dst.Forms().Save(ctx, f); err != nil {
			return fmt.Errorf("skriveri: copy: cannot save form %q: %w", f.Handle, err)
		}
	}

	return nil
}
