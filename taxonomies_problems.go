package skriveri

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
	"github.com/caskstack/skriveri/storage/database"
)

// taxonomyProblems lists what is wrong with the taxonomies, for
// [CMS.Problems]: terms fields naming a taxonomy that does not exist,
// taxonomies whose blueprint does not exist or defines a term attribute as
// a field, taxonomy routes without {slug}, and with the database driver a
// terms table that cannot be read. All are [ProblemInvalid], except the
// table, which is [ProblemUnreadable].
func (c *CMS) taxonomyProblems(ctx context.Context, s storage.Store, configPath string, cols []*content.Collection, taxonomies []*content.Taxonomy) []Problem {
	var out []Problem
	known := map[string]bool{}
	for _, t := range taxonomies {
		known[t.Handle] = true
	}
	// Terms fields name a taxonomy wherever a blueprint holds them: in a
	// collection's, a global set's, or a taxonomy's, at any depth.
	var handles []string
	for _, col := range cols {
		handles = append(handles, col.BlueprintHandle())
	}
	if sets, err := s.GlobalSets().All(ctx); err == nil {
		for _, set := range sets {
			handles = append(handles, set.BlueprintHandle())
		}
	}
	for _, t := range taxonomies {
		if t.Blueprint != "" {
			handles = append(handles, t.Blueprint)
		}
	}
	reported := map[string]bool{}
	for _, handle := range handles {
		if reported[handle] {
			continue
		}
		reported[handle] = true
		bp, err := s.Blueprints().Find(ctx, handle)
		if err != nil {
			continue // Reported with the collection, set, or taxonomy.
		}
		_ = content.WalkFields(bp.Fields, func(n content.FieldNode) error {
			f := n.Field
			if f.Type != content.TermsFieldType {
				return nil
			}
			if tax := content.TermsTaxonomy(f); tax != "" && !known[tax] {
				out = append(out, c.problem(blueprintPath(s, configPath, bp.Handle), ProblemInvalid,
					fmt.Sprintf("skriveri: field %q of blueprint %q holds terms of taxonomy %q, which does not exist: create it (skriveri:make:taxonomy %s), or set the field's taxonomy to an existing one", n.Path, bp.Handle, tax, tax)))
			}
			return nil
		})
	}
	for _, t := range taxonomies {
		path := taxonomyPath(s, configPath, t.Handle)
		if t.Route != "" && !strings.Contains(t.Route, "{slug}") {
			out = append(out, c.problem(path, ProblemInvalid,
				fmt.Sprintf("skriveri: taxonomy %q has route %q without {slug}, so its terms have no pages: add {slug}, such as \"/%s/{slug}\"", t.Handle, t.Route, t.Handle)))
		}
		if t.Blueprint == "" {
			continue
		}
		bp, err := s.Blueprints().Find(ctx, t.Blueprint)
		if err != nil {
			out = append(out, c.problem(path, ProblemInvalid,
				fmt.Sprintf("skriveri: taxonomy %q uses blueprint %q, which does not exist: create it, or remove the taxonomy's blueprint so its terms have only a title", t.Handle, t.Blueprint)))
			continue
		}
		for _, f := range bp.Fields {
			if content.IsTermReserved(f.Handle) {
				out = append(out, c.problem(blueprintPath(s, configPath, bp.Handle), ProblemInvalid,
					fmt.Sprintf("skriveri: blueprint %q, which taxonomy %q uses, has a field %q, but that is a term attribute: rename the field", bp.Handle, t.Handle, f.Handle)))
			}
		}
	}
	if c.usesDatabase() && len(taxonomies) > 0 {
		if _, err := s.Terms().All(ctx, taxonomies[0].Handle); err != nil {
			out = append(out, Problem{
				Path:    strings.Replace(c.databasePath(), database.Table, database.TermTable, 1),
				Kind:    ProblemUnreadable,
				Message: fmt.Sprintf("skriveri: cannot read the terms in the database (SKRIVERI_DRIVER=database): %v; run migrate to create the %s table", err, database.TermTable),
			})
		}
	}

	return out
}

// taxonomyPath returns where a taxonomy's file lives, as blueprintPath
// does for a blueprint.
func taxonomyPath(s storage.Store, contentPath, handle string) string {
	rel := filepath.Join("taxonomies", handle+".yaml")
	if rooted, ok := s.(interface{ Root() string }); ok {
		return filepath.Join(rooted.Root(), rel)
	}
	if contentPath != "" {
		return filepath.Join(contentPath, rel)
	}

	return rel
}
