package skriveri

import (
	"context"
	"errors"
	"fmt"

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
			// them, at every depth.
			data, dirty := c.rewriteEntryTerm(bp, values.Data, taxonomy, from, to)
			if !dirty {
				continue
			}
			err = c.saveGlobalTermRewrite(ctx, s, values, func() {
				values.Data = withoutEmpty(data)
			})
			if err != nil {
				return changed, fmt.Errorf("skriveri: could not save the values of global set %q after changing term %q of taxonomy %q: %w", set.Handle, from, taxonomy, err)
			}
			changed++
		}
	}

	return changed, nil
}
