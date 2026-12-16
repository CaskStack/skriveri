package skriveri

import (
	"context"
	"errors"
	"fmt"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// rewriteGlobalTerms replaces the term from with to in the terms fields of
// taxonomy in every global set's values, or removes it when to is "", so a
// rename or delete reaches global sets as it reaches entries. It returns
// how many sets' values it changed, counting each site's values of a set.
// A set whose blueprint is missing is skipped: Problems reports it. Each
// set with revisions on records a revision.
func (c *CMS) rewriteGlobalTerms(ctx context.Context, s storage.Store, taxonomy, from, to string) (int, error) {
	sets, err := s.GlobalSets().All(ctx)
	if err != nil {
		return 0, err
	}
	all, err := s.Globals().All(ctx)
	if err != nil {
		return 0, err
	}
	changed := 0
	match := isTermsOf(taxonomy)
	for _, set := range sets {
		bp, err := s.Blueprints().Find(ctx, set.BlueprintHandle())
		if errors.Is(err, storage.ErrNotFound) {
			continue
		}
		if err != nil {
			return changed, err
		}
		if !nestsMatch(bp.Fields, match) && len(topFields(bp.Fields, match)) == 0 {
			continue
		}
		for _, values := range all {
			if values.Handle != set.Handle {
				continue
			}
			// Global values are one small document per site: always walk
			// them, at every depth. The values are read again just before
			// the change, so one saved since is kept.
			did, err := c.saveGlobalTermRewrite(ctx, s, set.Handle, values.Site, func(fresh *content.GlobalValues) bool {
				data, dirty := c.rewriteEntryTerm(bp, fresh.Data, taxonomy, from, to)
				if dirty {
					fresh.Data = withoutEmpty(data)
				}

				return dirty
			})
			if err != nil {
				return changed, fmt.Errorf("skriveri: could not save the values of global set %q after changing term %q of taxonomy %q: %w", set.Handle, from, taxonomy, err)
			}
			if did {
				changed++
			}
		}
	}

	return changed, nil
}

// rewriteTermData replaces the term from with to in the terms fields of
// taxonomy in the stored data of every term, of any taxonomy, whose
// blueprint holds such a field, or removes it when to is "", so a rename or
// delete reaches the terms that point at the term as it reaches entries. It
// returns how many terms' data it changed. The term that is being renamed or
// deleted (slug from of taxonomy) is left alone. Each term is read again
// just before it is changed, so an edit saved since is kept.
func (c *CMS) rewriteTermData(ctx context.Context, s storage.Store, taxonomy, from, to string) (int, error) {
	match := isTermsOf(taxonomy)
	holders, err := c.holders(ctx, s, match)
	if err != nil {
		return 0, err
	}
	changed := 0
	for _, h := range holders {
		if h.kind != holderTerm || h.owner == taxonomy && h.key == from {
			continue
		}
		did, err := c.saveTermDataRewrite(ctx, s, h.owner, h.key, func(fresh *content.Term) bool {
			data, dirty := c.rewriteEntryTerm(h.bp, fresh.Data, taxonomy, from, to)
			if dirty {
				fresh.Data = withoutEmpty(data)
			}

			return dirty
		})
		if err != nil {
			return changed, fmt.Errorf("skriveri: could not save term %q of taxonomy %q after changing term %q of taxonomy %q: %w", h.key, h.owner, from, taxonomy, err)
		}
		if did {
			changed++
		}
	}

	return changed, nil
}

// saveTermDataRewrite rewrites one term's stored data: it reads the term
// again, lets change apply the rewrite and say whether the term still held
// what it changes, and saves it when it did. A term deleted since is left
// alone.
func (c *CMS) saveTermDataRewrite(ctx context.Context, s storage.Store, taxonomy, slug string, change func(*content.Term) bool) (bool, error) {
	repo := s.Terms()
	t, err := repo.Find(ctx, taxonomy, slug)
	if errors.Is(err, storage.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	writeCtx := WithExpectedVersion(ctx, storage.TermVersion(t))
	if !change(t) {
		return false, nil
	}
	if err := requireVersioning(writeCtx, repo); err != nil {
		return false, err
	}
	if err := repo.Save(writeCtx, t); err != nil {
		return false, err
	}

	return true, nil
}
