package skriveri

import (
	"context"
	"fmt"
	"path"
	"slices"
	"strings"
	"unicode"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// An editor must not install an ambiguous wildcard or duplicate route that
// would prevent the application from registering its routes on restart.
func (c *CMS) checkStructureRoute(ctx context.Context, s storage.Store, cat *StructureCatalog, col *content.Collection) error {
	if col.Route == "" {
		return nil
	}
	prefix, ok := strings.CutSuffix(col.Route, "/{slug}")
	if !ok || path.Clean(col.Route) != col.Route || strings.ContainsAny(prefix, "{}?#%\\") || strings.IndexFunc(prefix, unicode.IsSpace) >= 0 || strings.IndexFunc(prefix, unicode.IsControl) >= 0 {
		return invalidStructure("use a static prefix ending in /{slug} for collection %q, or leave the route empty", col.Handle)
	}
	taxonomies, err := s.Taxonomies().All(ctx)
	if err != nil {
		return err
	}
	for _, tax := range taxonomies {
		if strings.TrimSuffix(tax.Route, "/") == col.Route {
			return invalidStructure("route %q already belongs to taxonomy %q", col.Route, tax.Handle)
		}
	}
	_, bySite := hook[PublicRouter](c)
	for _, d := range cat.Definitions {
		if d.Kind == "collection" && d.Handle != col.Handle && strings.TrimSuffix(d.Route, "/") == col.Route && !(bySite && disjointSites(d.Sites, col.Sites)) {
			return invalidStructure("route %q already belongs to collection %q", col.Route, d.Handle)
		}
	}
	return nil
}

func disjointSites(a, b []string) bool {
	if len(a) == 0 || len(b) == 0 {
		return false
	}
	for _, site := range a {
		if slices.Contains(b, site) {
			return false
		}
	}
	return true
}

func (c *CMS) saveBlueprintSource(ctx context.Context, s storage.Store, cat *StructureCatalog, d StructureDefinition) error {
	src := d.source()
	sets := map[string]*content.Blueprint{}
	var affected []*content.Blueprint
	for _, item := range cat.Definitions {
		if item.Kind == "fieldset" {
			sets[item.Handle] = item.source()
		}
		if d.Kind == "fieldset" && item.Kind == "blueprint" && slices.Contains(item.Imports, d.Handle) {
			affected = append(affected, item.source())
		}
	}
	if d.Kind == "fieldset" {
		if err := src.CheckFieldset(c.types); err != nil {
			return err
		}
		sets[src.Handle] = src
	} else {
		affected = append(affected, src)
	}
	// Check every importer before writing the shared file. This also covers
	// unused blueprints whose local fields would collide with the new fields.
	changed := map[string]*content.Blueprint{}
	for _, source := range affected {
		bp, err := content.ResolveBlueprint(source, sets)
		if err != nil {
			return err
		}
		if err := bp.Check(c.types); err != nil {
			return err
		}
		changed[bp.Handle] = bp
	}
	globals := map[string]*content.Blueprint{}
	for _, owner := range cat.Definitions {
		name := owner.Blueprint
		if name == "" {
			name = owner.Handle
		}
		bp := changed[name]
		if bp == nil {
			continue
		}
		switch owner.Kind {
		case "collection":
			if err := c.checkStructureEntries(ctx, s, owner.Handle, bp); err != nil {
				return err
			}
		case "global":
			globals[owner.Handle] = bp
		}
	}
	if err := c.checkStructureGlobals(ctx, s, globals); err != nil {
		return err
	}
	taxonomies, err := s.Taxonomies().All(ctx)
	if err != nil {
		return err
	}
	for _, tax := range taxonomies {
		bp := changed[tax.Blueprint]
		if bp == nil {
			continue
		}
		for _, f := range bp.Fields {
			if content.IsTermReserved(f.Handle) {
				return invalidStructure("field %q is reserved by taxonomy %q", f.Handle, tax.Handle)
			}
		}
		terms, err := s.Terms().All(ctx, tax.Handle)
		if err != nil {
			return err
		}
		for _, term := range terms {
			if err := c.checkStoredFields(bp, term.Data, "term "+tax.Handle+"/"+term.Slug); err != nil {
				return err
			}
		}
	}
	if d.Kind == "fieldset" {
		return s.Blueprints().(storage.BlueprintSources).SaveFieldset(ctx, src)
	}
	return s.Blueprints().Save(ctx, src)
}

func (c *CMS) checkStructureEntries(ctx context.Context, s storage.Store, handle string, bp *content.Blueprint) error {
	col, err := s.Collections().Find(ctx, handle)
	if err != nil {
		return err
	}
	old, err := blueprintOf(ctx, s, col)
	if err != nil {
		return err
	}
	// Flat files store a Markdown content field as the document body.
	// The very same string may validate as text but disappear on reload.
	before, declared := old.Field("content")
	after, exists := bp.Field("content")
	changesBody := (!declared || before.Type == "markdown") && exists && after.Type != "markdown"
	return scanEntries(ctx, content.NewQuery(handle).WithSite(content.AllSites), s.Entries().Query, func(e *content.Entry) error {
		if changesBody && e.Data["content"] != nil {
			return invalidStructure("entry %s/%s has a Markdown body, migrate content before changing its field type", handle, e.Slug)
		}
		return c.checkStoredFields(bp, e.Data, "entry "+handle+"/"+e.Slug)
	})
}

func (c *CMS) checkStructureGlobals(ctx context.Context, s storage.Store, affected map[string]*content.Blueprint) error {
	if len(affected) == 0 {
		return nil
	}
	values, err := s.Globals().All(ctx)
	if err != nil {
		return err
	}
	for _, v := range values {
		bp := affected[v.Handle]
		if bp == nil {
			continue
		}
		set, err := s.GlobalSets().Find(ctx, v.Handle)
		if err != nil {
			return err
		}
		g, err := c.globalIn(ctx, s, set, bp, v.Site)
		if err != nil {
			return err
		}
		if err := c.checkStoredFields(bp, g.Data, fmt.Sprintf("global %s (site %q)", v.Handle, v.Site)); err != nil {
			return err
		}
	}
	return nil
}

func (c *CMS) checkStoredFields(bp *content.Blueprint, data map[string]any, owner string) error {
	normalized, err := bp.Validate(c.types, data)
	if err != nil {
		return invalidStructure("blueprint %q would invalidate %s: %v", bp.Handle, owner, err)
	}
	if !content.SameData(normalized, data) {
		return invalidStructure("blueprint %q would change stored values on %s, migrate the content before editing", bp.Handle, owner)
	}
	return nil
}
