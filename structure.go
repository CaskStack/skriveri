package skriveri

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// Structure returns editable definitions. Entry editors and renderers continue
// to use the resolved blueprint, never this source representation.
func (c *CMS) Structure(ctx context.Context) (*StructureCatalog, error) {
	if err := c.Authorize(ctx, StructureAbility()); err != nil {
		return nil, err
	}
	c.structureMu.Lock()
	defer c.structureMu.Unlock()
	s, err := c.Store()
	if err != nil {
		return nil, err
	}
	return c.structureCatalog(ctx, s)
}

func (c *CMS) structureCatalog(ctx context.Context, s storage.Store) (*StructureCatalog, error) {
	sources, ok := s.Blueprints().(storage.BlueprintSources)
	if !ok {
		return nil, invalidStructure("the blueprint repository must implement storage.BlueprintSources to edit definitions")
	}
	bps, err := sources.Sources(ctx)
	if err != nil {
		return nil, err
	}
	sets, err := sources.Fieldsets(ctx)
	if err != nil {
		return nil, err
	}
	cols, err := s.Collections().All(ctx)
	if err != nil {
		return nil, err
	}
	globals, err := s.GlobalSets().All(ctx)
	if err != nil {
		return nil, err
	}
	catalog := &StructureCatalog{FieldTypes: c.types.Names(), Definitions: []StructureDefinition{}}
	add := func(d StructureDefinition) { catalog.Definitions = append(catalog.Definitions, d) }
	for _, b := range bps {
		add(StructureDefinition{Kind: "blueprint", Handle: b.Handle, Title: b.Title, Imports: b.Imports, Fields: editorFields(b.Fields)})
	}
	for _, b := range sets {
		add(StructureDefinition{Kind: "fieldset", Handle: b.Handle, Title: b.Title, Fields: editorFields(b.Fields)})
	}
	for _, col := range cols {
		d := StructureDefinition{Kind: "collection", Handle: col.Handle, Title: col.Title, Blueprint: col.Blueprint, Route: col.Route, Tree: col.Tree, Dated: col.Dated, Sites: col.Sites, Revisions: col.Revisions, RevisionsKeep: col.RevisionsKeep}
		for _, o := range col.Sort {
			d.Sort = append(d.Sort, StructureOrder{o.Field, o.Dir})
		}
		add(d)
	}
	for _, g := range globals {
		add(StructureDefinition{Kind: "global", Handle: g.Handle, Title: g.Title, Blueprint: g.Blueprint, Sites: g.Sites, Revisions: g.Revisions, RevisionsKeep: g.RevisionsKeep})
	}
	data, err := json.Marshal(catalog)
	if err != nil {
		return nil, fmt.Errorf("skriveri: encoding structure: %w", err)
	}
	catalog.Version = fmt.Sprintf("%x", sha256.Sum256(data))
	return catalog, nil
}

// SaveStructure checks the complete source version and all affected content
// before replacing one configuration file. No entry or global value is rewritten.
func (c *CMS) SaveStructure(ctx context.Context, ch StructureChange) (*StructureCatalog, error) {
	if err := c.Authorize(ctx, StructureAbility()); err != nil {
		return nil, err
	}
	c.structureMu.Lock()
	defer c.structureMu.Unlock()
	s, err := c.Store()
	if err != nil {
		return nil, err
	}
	current, err := c.structureCatalog(ctx, s)
	if err != nil {
		return nil, err
	}
	if current.Version != ch.Version {
		return nil, &StructureError{"structure_conflict", "skriveri: the definitions changed, reload Structure and reapply your edits"}
	}
	d := ch.Definition
	if _, err := json.Marshal(d); err != nil {
		return nil, invalidStructure("definition must contain valid JSON values: %v", err)
	}
	if !content.ValidHandle(d.Handle) {
		return nil, invalidStructure("invalid handle %q: %s", d.Handle, content.HandleRule)
	}
	var previous *StructureDefinition
	for i := range current.Definitions {
		old := &current.Definitions[i]
		if old.Kind == d.Kind && old.Handle == d.Handle {
			previous = old
			break
		}
	}
	if ch.Create && previous != nil {
		return nil, invalidStructure("%s %q already exists, choose another handle", d.Kind, d.Handle)
	}
	if !ch.Create && previous == nil {
		return nil, invalidStructure("%s %q does not exist, reload Structure or create it first", d.Kind, d.Handle)
	}
	// Never mistake a skipped definition for a free handle, or a skipped entry
	// for an unused field. Malformed files need repair at their source.
	if pr := c.problemReporter(); pr != nil {
		for _, p := range pr.Problems() {
			if string(p.Kind) == ProblemUnreadable {
				return nil, invalidStructure("fix unreadable content before editing definitions: %s", c.relPath(p.Path))
			}
		}
	}
	if err := c.writeStructure(ctx, s, current, d, previous); err != nil {
		var cfg *content.ConfigError
		if errors.As(err, &cfg) && cfg.File == "" {
			return nil, &StructureError{"structure_invalid", cfg.Error()}
		}
		return nil, err
	}
	return c.structureCatalog(ctx, s)
}

func (d StructureDefinition) source() *content.Blueprint {
	return &content.Blueprint{Handle: d.Handle, Title: d.Title, Imports: d.Imports, Fields: sourceFields(d.Fields)}
}

func (c *CMS) writeStructure(ctx context.Context, s storage.Store, cat *StructureCatalog, d StructureDefinition, old *StructureDefinition) error {
	collectionOnly := d.Route != "" || d.Tree || d.Dated || len(d.Sort) != 0
	switch d.Kind {
	case "fieldset", "blueprint":
		if collectionOnly || d.Blueprint != "" || len(d.Sites) != 0 || d.Revisions || d.RevisionsKeep != nil {
			return invalidStructure("use only title, fields and blueprint imports on %s %q", d.Kind, d.Handle)
		}
		return c.saveBlueprintSource(ctx, s, cat, d)
	case "collection", "global":
		if len(d.Imports) != 0 || len(d.Fields) != 0 {
			return invalidStructure("define fields and imports on the blueprint for %s %q", d.Kind, d.Handle)
		}
		if old != nil && !slices.Equal(old.Sites, d.Sites) {
			return invalidStructure("preserve sites when editing %s %q, change site membership in configuration", d.Kind, d.Handle)
		}
	default:
		return invalidStructure("choose blueprint, fieldset, collection or global as the definition kind")
	}
	bpName := d.Blueprint
	if bpName == "" {
		bpName = d.Handle
	}
	bp, err := s.Blueprints().Find(ctx, bpName)
	if errors.Is(err, storage.ErrNotFound) {
		return invalidStructure("create blueprint %q before assigning it to %s %q", bpName, d.Kind, d.Handle)
	}
	if err != nil {
		return err
	}
	if err := bp.Check(c.types); err != nil {
		return err
	}
	if d.Kind == "global" {
		if collectionOnly {
			return invalidStructure("global %q cannot have collection settings", d.Handle)
		}
		g := &content.GlobalSet{Handle: d.Handle, Title: d.Title, Blueprint: d.Blueprint, Sites: d.Sites, Revisions: d.Revisions, RevisionsKeep: d.RevisionsKeep}
		if err := g.Check(); err != nil {
			return err
		}
		if old != nil && old.Blueprint != d.Blueprint {
			if err := c.checkStructureGlobals(ctx, s, map[string]*content.Blueprint{g.Handle: bp}); err != nil {
				return err
			}
		}
		return s.GlobalSets().Save(ctx, g)
	}
	col := &content.Collection{Handle: d.Handle, Title: d.Title, Blueprint: d.Blueprint, Route: d.Route, Tree: d.Tree, Dated: d.Dated, Sites: d.Sites, Revisions: d.Revisions, RevisionsKeep: d.RevisionsKeep}
	for _, o := range d.Sort {
		col.Sort = append(col.Sort, content.Order{Field: o.Field, Dir: o.Dir})
	}
	if err := col.Check(); err != nil {
		return err
	}
	if old == nil || old.Route != d.Route || old.Tree != d.Tree {
		if err := c.checkStructureRoute(ctx, s, cat, col); err != nil {
			return err
		}
	}
	if old != nil && old.Blueprint != d.Blueprint {
		if err := c.checkStructureEntries(ctx, s, col.Handle, bp); err != nil {
			return err
		}
	}
	return s.Collections().Save(ctx, col)
}

// A missing fieldset hides the expanded blueprint from readers, but the
// corresponding source handle remains occupied for creation commands.
var errBlueprintTaken = errors.New("skriveri: blueprint source already exists")

func blueprintAvailable(ctx context.Context, repo storage.BlueprintRepository, handle string) error {
	if sources, ok := repo.(storage.BlueprintSources); ok {
		all, err := sources.Sources(ctx)
		if err != nil {
			return err
		}
		for _, b := range all {
			if b.Handle == handle {
				return errBlueprintTaken
			}
		}
		return nil
	}
	_, err := repo.Find(ctx, handle)
	if errors.Is(err, storage.ErrNotFound) {
		return nil
	}
	if err == nil {
		return errBlueprintTaken
	}
	return err
}
