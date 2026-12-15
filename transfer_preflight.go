package skriveri

import (
	"context"
	"fmt"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// Validate against the incoming definitions, which may not yet exist in
// the target. As on a normal save, preserve previously stored opaque sets.
func (c *CMS) checkImport(ctx context.Context, src storage.Store, plan *importPlan) error {
	check := func(bp *content.Blueprint, data map[string]any) error {
		held := content.HeldSetsOf(c.types, bp.Fields, data)
		_, err := bp.ValidateKeeping(c.types, withoutEmpty(data), held)
		return err
	}
	blueprints := map[string]*content.Blueprint{}
	for _, e := range plan.entries {
		bp := blueprints[e.Collection]
		if bp == nil {
			col, err := src.Collections().Find(ctx, e.Collection)
			if err != nil {
				return err
			}
			bp, err = src.Blueprints().Find(ctx, col.BlueprintHandle())
			if err != nil {
				return fmt.Errorf("collection %q: %w", e.Collection, err)
			}
			blueprints[e.Collection] = bp
		}
		if err := e.Check(); err != nil {
			return err
		}
		if err := check(bp, e.Data); err != nil {
			return fmt.Errorf("entry %s (%s/%s): %w", e.ID, e.Collection, e.Slug, err)
		}
	}
	globals, err := src.Globals().All(ctx)
	if err != nil {
		return err
	}
	for _, g := range globals {
		set, err := src.GlobalSets().Find(ctx, g.Handle)
		if err != nil {
			return err
		}
		bp, err := src.Blueprints().Find(ctx, set.BlueprintHandle())
		if err != nil {
			return err
		}
		data := g.Data
		if place := c.placeGlobal(ctx, set, g.Site); place.Inherit {
			base, err := src.Globals().FindInSite(ctx, set.Handle, place.From)
			if err != nil {
				return err
			}
			data = content.CloneData(withoutEmpty(base.Data))
			for key, value := range withoutEmpty(g.Data) {
				data[key] = value
			}
		}
		if err := check(bp, data); err != nil {
			return fmt.Errorf("global %q in site %q: %w", g.Handle, g.Site, err)
		}
	}
	taxes, err := src.Taxonomies().All(ctx)
	if err != nil {
		return err
	}
	for _, tax := range taxes {
		terms, err := src.Terms().All(ctx, tax.Handle)
		if err != nil {
			return err
		}
		if len(terms) == 0 {
			continue
		}
		bp := &content.Blueprint{}
		if tax.Blueprint != "" {
			bp, err = src.Blueprints().Find(ctx, tax.Blueprint)
			if err != nil {
				return err
			}
		}
		for _, term := range terms {
			if err := term.Check(); err != nil {
				return err
			}
			if err := check(bp, term.Data); err != nil {
				return fmt.Errorf("term %s/%s: %w", tax.Handle, term.Slug, err)
			}
		}
	}
	return nil
}

func invalidImport(err error) error {
	return &commandError{code: "invalid_import", message: fmt.Sprintf("skriveri: nothing was imported. Correct the source and retry: %v", err), exit: 1}
}

func (plan *importPlan) interrupted(err error, p storage.CopyProgress, revisions int) error {
	total := 0
	if plan.Revisions != nil {
		total = *plan.Revisions
	}
	return &commandError{
		code: "import_interrupted", exit: 1,
		message: fmt.Sprintf("skriveri: import from %s stopped during %s. Entries completed %d, remaining %d. Terms completed %d, remaining %d. Revisions completed %d, remaining %d. Keep writes paused and retry the same snapshot after fixing the failure: %v", plan.Path, p.Phase, p.Entries, plan.Entries.Total-p.Entries, p.Terms, plan.Terms-p.Terms, revisions, total-revisions, err),
		details: map[string]any{"phase": p.Phase, "entries_completed": p.Entries, "entries_remaining": plan.Entries.Total - p.Entries, "terms_completed": p.Terms, "terms_remaining": plan.Terms - p.Terms, "revisions_completed": revisions, "revisions_remaining": total - revisions},
	}
}
