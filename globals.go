package skriveri

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"time"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
	"github.com/caskstack/skriveri/storage/database"
)

// The service layer for globals: site-wide values, such as the site's name
// or its footer, edited in one place. A global set is defined in
// content/globals/<handle>.yaml with a title and a blueprint; its values
// are content, stored by the content driver, and validated with the
// blueprint as an entry's data is.

// Global is a global set with its blueprint and values, as [CMS.Global]
// returns it.
type Global struct {
	// Set is the set's definition.
	Set *content.GlobalSet
	// Blueprint is the set's blueprint: an empty one with its handle when
	// the blueprint's file is missing, which [CMS.Problems] reports.
	Blueprint *content.Blueprint
	// Data holds the values by field handle, normalised as an entry's data
	// is. It is empty, not nil, for a set with no values yet.
	Data map[string]any
	// UpdatedAt is when the values last changed, or the zero time when the
	// set has no values yet.
	UpdatedAt time.Time
	// Site is the site the values are in, in its storage form: empty for
	// the default site, the only one without an extension that partitions
	// content by site (see [GlobalPlacer]).
	Site string
	// Inherited lists, sorted, the fields whose values in Data come from
	// another site's values, because Site has none of its own, when a
	// [GlobalPlacer] has the values fall back to that site's field by
	// field. It is empty otherwise.
	Inherited []string
}

// Own returns the values the set has in its own site: Data without the
// inherited ones.
func (g *Global) Own() map[string]any {
	own := make(map[string]any, len(g.Data))
	for k, v := range g.Data {
		if !slices.Contains(g.Inherited, k) {
			own[k] = v
		}
	}

	return own
}

// Title returns the set's title, or its handle made readable.
func (g *Global) Title() string {
	return globalTitle(g.Set)
}

// globalTitle returns a set's title, or its handle made readable when it
// has none.
func globalTitle(set *content.GlobalSet) string {
	if set.Title != "" {
		return set.Title
	}

	return titleize(set.Handle)
}

// Globals returns every global set, sorted by handle. With an actor in
// ctx, it returns only the sets the actor may view.
func (c *CMS) Globals(ctx context.Context) ([]*content.GlobalSet, error) {
	s, err := c.Store()
	if err != nil {
		return nil, err
	}
	sets, err := s.GlobalSets().All(ctx)
	if err != nil {
		return nil, err
	}
	viewable := make([]*content.GlobalSet, 0, len(sets))
	for _, set := range sets {
		ok, err := c.allowed(ctx, GlobalAbility(content.ActionView, set.Handle))
		if err != nil {
			return nil, err
		}
		if ok {
			viewable = append(viewable, set)
		}
	}

	return viewable, nil
}

// Global returns a global set with its blueprint and values. A set that
// has no values yet has empty data, not an error. An unknown set is an
// error matching [storage.ErrNotFound]. An actor in ctx needs view on the
// set.
//
// The values are those of the site ctx works in, as the [SiteScoper] and
// the [GlobalPlacer] decide, with those of the site it inherits from
// filling in the fields it has none of; without them, they are the
// default site's.
func (c *CMS) Global(ctx context.Context, handle string) (*Global, error) {
	if err := c.allowGlobals(ctx, content.ActionView, handle); err != nil {
		return nil, err
	}
	key, err := c.scopeSite(ctx, "")
	if err != nil {
		return nil, err
	}
	s, set, bp, err := c.globalSet(ctx, handle)
	if err != nil {
		return nil, err
	}

	return c.globalIn(ctx, s, set, bp, key)
}

// globalIn returns a set's values in a site, in its storage form, where
// the GlobalPlacer puts them, with the values they inherit filling in
// what they have none of.
func (c *CMS) globalIn(ctx context.Context, s storage.Store, set *content.GlobalSet, bp *content.Blueprint, key string) (*Global, error) {
	place := c.placeGlobal(ctx, set, key)
	own, err := s.Globals().FindInSite(ctx, set.Handle, place.Site)
	if err != nil {
		return nil, err
	}
	if !place.Inherit {
		return &Global{Set: set, Blueprint: bp, Data: own.Data, UpdatedAt: own.UpdatedAt, Site: place.Site}, nil
	}
	base, err := s.Globals().FindInSite(ctx, set.Handle, place.From)
	if err != nil {
		return nil, err
	}
	g := &Global{Set: set, Blueprint: bp, Data: content.CloneData(own.Data), UpdatedAt: own.UpdatedAt, Site: place.Site}
	if g.Data == nil {
		g.Data = map[string]any{}
	}
	for k, v := range base.Data {
		if _, ok := g.Data[k]; !ok {
			g.Data[k] = v
			g.Inherited = append(g.Inherited, k)
		}
	}
	slices.Sort(g.Inherited)

	return g, nil
}

// globalSet returns the store, a set's definition, and its blueprint.
func (c *CMS) globalSet(ctx context.Context, handle string) (storage.Store, *content.GlobalSet, *content.Blueprint, error) {
	s, err := c.Store()
	if err != nil {
		return nil, nil, nil, err
	}
	set, err := s.GlobalSets().Find(ctx, handle)
	if err != nil {
		return nil, nil, nil, err
	}
	bp, err := s.Blueprints().Find(ctx, set.BlueprintHandle())
	if errors.Is(err, storage.ErrNotFound) {
		bp, err = &content.Blueprint{Handle: set.BlueprintHandle()}, nil
	}
	if err != nil {
		return nil, nil, nil, err
	}

	return s, set, bp, nil
}

// GlobalSchema returns the JSON Schema (draft 2020-12) of a global set's
// values, so an agent can learn what they must be before it writes them.
// An actor in ctx needs view on the set.
func (c *CMS) GlobalSchema(ctx context.Context, handle string) (map[string]any, error) {
	g, err := c.Global(ctx, handle)
	if err != nil {
		return nil, err
	}
	schema := g.Blueprint.JSONSchema(c.types)
	if _, ok := schema["title"]; !ok {
		schema["title"] = g.Title()
	}

	return schema, nil
}

// SaveGlobal validates a global set's values with its blueprint and stores
// them, replacing what was stored, and returns the set as stored. data is
// the whole set of values: a field it leaves out has no value afterwards.
//
// Empty values (null, "", and empty lists) mean "no value": they are
// dropped, so a required field rejects them. Every problem is returned at
// once as a *content.ValidationError naming the global set and its
// blueprint. Saving values that are unchanged changes nothing, UpdatedAt
// included. An unknown set is an error matching [storage.ErrNotFound].
//
// An actor in ctx needs edit on the set, checked before validation.
// A direct replacement is unconditional unless ctx carries a version
// from [WithExpectedVersion].
//
// The values are saved in the site ctx works in, as the [SiteScoper] and
// the [GlobalPlacer] decide. Where they inherit another site's values,
// data holds the site's own values, its overrides: a field it leaves out
// inherits the other site's value, and the values are validated together
// with the inherited ones, so a required field may be inherited.
//
// When the set's revisions are on, a save that changes its values records
// a revision, with the message [WithRevisionMessage] gives.
func (c *CMS) SaveGlobal(ctx context.Context, handle string, data map[string]any) (*Global, error) {
	g, _, err := c.saveGlobal(ctx, handle, data)

	return g, err
}

// saveGlobal saves a set's values as SaveGlobal does, and returns the
// revision it recorded, if any.
func (c *CMS) saveGlobal(ctx context.Context, handle string, data map[string]any) (*Global, *content.Revision, error) {
	// Only the repository mutation consumes this precondition. Hooks and
	// revision recording may perform unrelated writes.
	writeCtx := ctx
	ctx = storage.WithoutExpectedVersion(ctx)
	if err := c.allowGlobals(ctx, content.ActionEdit, handle); err != nil {
		return nil, nil, err
	}
	key, err := c.scopeSite(ctx, "")
	if err != nil {
		return nil, nil, err
	}
	s, values, err := c.checkGlobal(ctx, handle, key, data, nil)
	if err != nil {
		return nil, nil, err
	}
	history := c.globalHistory(ctx, s, values.Handle, values.Site)
	repo := s.Globals()
	if err := requireVersioning(writeCtx, repo); err != nil {
		return nil, nil, err
	}
	if err := repo.Save(writeCtx, values); err != nil {
		return nil, nil, err
	}
	g, err := c.Global(ctx, handle)
	if err != nil {
		return nil, nil, err
	}

	return g, history.recordGlobal(ctx, g.Own()), nil
}

// UpdateGlobal changes some of a global set's values and keeps the rest,
// then validates and stores them as [CMS.SaveGlobal] does. A nil value in
// changes clears its field; where the values inherit another site's, it
// clears the site's override, so the field inherits the other site's
// value again. An actor in ctx needs edit on the set.
//
// A concurrent change between read and write returns [ErrVersionConflict].
// Use [WithExpectedVersion] to protect an earlier read by the caller.
func (c *CMS) UpdateGlobal(ctx context.Context, handle string, changes map[string]any) (*Global, error) {
	if err := c.allowGlobals(ctx, content.ActionEdit, handle); err != nil {
		return nil, err
	}
	g, err := c.Global(ctx, handle)
	if err != nil {
		return nil, err
	}
	ctx, err = protectSnapshot(ctx, GlobalVersion(g))
	if err != nil {
		return nil, err
	}
	data := g.Own()
	for k, v := range changes {
		if v == nil {
			delete(data, k)
			continue
		}
		data[k] = v
	}

	return c.SaveGlobal(ctx, handle, data)
}

// ValidateGlobal checks a global set's values exactly as [CMS.SaveGlobal]
// does, without storing them, and returns every problem at once as a
// *content.ValidationError, or nil when SaveGlobal would accept them.
// problems are what the caller found wrong while reading its own input,
// such as a value it could not parse; they are listed first. An actor in
// ctx needs edit on the set.
func (c *CMS) ValidateGlobal(ctx context.Context, handle string, data map[string]any, problems ...content.FieldError) error {
	if err := c.allowGlobals(ctx, content.ActionEdit, handle); err != nil {
		return err
	}
	key, err := c.scopeSite(ctx, "")
	if err != nil {
		return err
	}
	_, _, err = c.checkGlobal(ctx, handle, key, data, problems)

	return err
}

// checkGlobal validates and normalises a set's values in a site, in its
// storage form, for saving where the GlobalPlacer puts them. Where they
// inherit another site's values, they are validated with those filling in
// the fields they leave out, and only problems with their own fields, or
// fields neither has, are reported.
func (c *CMS) checkGlobal(ctx context.Context, handle, key string, data map[string]any, problems []content.FieldError) (storage.Store, *content.GlobalValues, error) {
	s, set, bp, err := c.globalSet(ctx, handle)
	if err != nil {
		return nil, nil, err
	}
	verr := &content.ValidationError{Global: set.Handle, Blueprint: bp.Handle}
	verr.Errors = append(verr.Errors, problems...)
	place := c.placeGlobal(ctx, set, key)
	if len(place.Refuse) > 0 {
		verr.Errors = append(verr.Errors, place.Refuse...)
		return nil, nil, verr
	}
	own := withoutEmpty(data)
	check := own
	var base map[string]any
	if place.Inherit {
		values, err := s.Globals().FindInSite(ctx, set.Handle, place.From)
		if err != nil {
			return nil, nil, err
		}
		base = values.Data
		check = content.CloneData(withoutEmpty(base))
		for k, v := range own {
			check[k] = v
		}
	}
	// A set of a type the blueprint dropped that is stored already, in these
	// values or in those they inherit, does not block the save.
	storedData := []map[string]any{base}
	if stored, err := s.Globals().FindInSite(ctx, set.Handle, place.Site); err == nil {
		storedData = append(storedData, stored.Data)
	}
	clean, err := bp.ValidateKeeping(c.types, check, content.HeldSetsOf(c.types, bp.Fields, storedData...))
	if err != nil {
		var dataErr *content.ValidationError
		if !errors.As(err, &dataErr) {
			return nil, nil, err
		}
		for _, fe := range dataErr.Errors {
			// Inheritance is per top-level key: an error at any depth of a
			// compound value belongs to the key it is in.
			top := content.PathHandle(fe.Field)
			_, mine := own[top]
			_, inherited := base[top]
			if mine || !inherited {
				verr.Errors = append(verr.Errors, fe)
			}
		}
	}
	if err == nil && c.cfg.Redirects && handle == "redirects" {
		if _, invalid := redirectRules(clean["rules"]); len(invalid) > 0 {
			verr.Errors = append(verr.Errors, invalid...)
		}
	}
	if len(verr.Errors) > 0 {
		return nil, nil, verr
	}
	clean = withoutEmpty(clean)
	if place.Inherit {
		for k := range clean {
			if _, ok := own[k]; !ok {
				delete(clean, k)
			}
		}
	}

	return s, &content.GlobalValues{Handle: set.Handle, Site: place.Site, Data: clean}, nil
}

// CreateGlobal creates a global set and its blueprint. It refuses, with an
// error matching [ErrExists], when either already exists, so it never
// overwrites configuration. An invalid definition returns a
// *content.ConfigError. The set has no values until they are first saved.
// An actor in ctx needs the super permission.
func (c *CMS) CreateGlobal(ctx context.Context, set *content.GlobalSet, bp *content.Blueprint) error {
	if err := c.Authorize(ctx, Ability{Action: "create", Kind: AbilityGlobalSets}); err != nil {
		return err
	}
	if set == nil || bp == nil {
		return errors.New("skriveri: CreateGlobal needs a global set and a blueprint")
	}
	if set.BlueprintHandle() != bp.Handle {
		return fmt.Errorf("skriveri: global set %q uses blueprint %q, not %q", set.Handle, set.BlueprintHandle(), bp.Handle)
	}
	if err := set.Check(); err != nil {
		return err
	}
	if err := bp.Check(c.types); err != nil {
		return err
	}
	c.structureMu.Lock()
	defer c.structureMu.Unlock()
	s, err := c.Store()
	if err != nil {
		return err
	}
	if _, err := s.GlobalSets().Find(ctx, set.Handle); err == nil {
		return &existsError{fmt.Sprintf("skriveri: global set %q already exists: choose another handle", set.Handle)}
	} else if !errors.Is(err, storage.ErrNotFound) {
		return err
	}
	if err := blueprintAvailable(ctx, s.Blueprints(), bp.Handle); errors.Is(err, errBlueprintTaken) {
		return &existsError{fmt.Sprintf("skriveri: blueprint %q already exists: choose another handle, or create the global set by hand with blueprint: %s", bp.Handle, bp.Handle)}
	} else if err != nil {
		return err
	}
	if err := s.Blueprints().Save(ctx, bp); err != nil {
		return err
	}
	if err := s.GlobalSets().Save(ctx, set); err != nil {
		// Leave no blueprint behind that nothing uses.
		if delErr := s.Blueprints().Delete(ctx, bp.Handle); delErr != nil {
			return errors.Join(err, fmt.Errorf("skriveri: could not remove blueprint %q again: %w", bp.Handle, delErr))
		}

		return err
	}

	return nil
}

// globalHandles returns the handles of every global set, whatever the
// actor in ctx may view.
func (c *CMS) globalHandles(ctx context.Context) ([]string, error) {
	s, err := c.Store()
	if err != nil {
		return nil, err
	}
	sets, err := s.GlobalSets().All(ctx)
	if err != nil {
		return nil, err
	}
	handles := make([]string, len(sets))
	for i, set := range sets {
		handles[i] = set.Handle
	}

	return handles, nil
}

// globalProblems lists what is wrong with the global sets, for
// [CMS.Problems]: a set whose blueprint does not exist, values that break
// the blueprint (kind invalid: they are still used), values that cannot be
// read. A replicator set of a type the blueprint no longer has does not
// break it: it is kept, and reported as a warning by keptSetProblems.
func (c *CMS) globalProblems(ctx context.Context, s storage.Store, configPath string) []Problem {
	sets, err := s.GlobalSets().All(ctx)
	if err != nil {
		return []Problem{c.problem(c.cfg.ContentPath, ProblemUnreadable, err.Error())}
	}
	var out []Problem
	handles := make([]string, len(sets))
	for i, set := range sets {
		handles[i] = set.Handle
		bp, err := s.Blueprints().Find(ctx, set.BlueprintHandle())
		if errors.Is(err, storage.ErrNotFound) {
			out = append(out, c.problem(blueprintPath(s, configPath, set.BlueprintHandle()), ProblemInvalid,
				fmt.Sprintf("skriveri: global set %q uses blueprint %q, which does not exist: create it, or set the global set's blueprint to an existing one", set.Handle, set.BlueprintHandle())))
			bp = &content.Blueprint{Handle: set.BlueprintHandle()}
		} else if err != nil {
			continue
		}
		values, err := s.Globals().Find(ctx, set.Handle)
		if err != nil {
			if c.usesDatabase() {
				out = append(out, Problem{
					Path:    c.globalValuesPath(s, configPath, set.Handle),
					Kind:    ProblemUnreadable,
					Message: fmt.Sprintf("skriveri: cannot read the values of global set %q from the database: %v; run migrate to create the %s table", set.Handle, err, database.GlobalsTable),
				})
				break
			}
			continue
		}
		if len(values.Data) == 0 {
			continue
		}
		// A set of a type the blueprint dropped is kept, as a save keeps
		// it: it is a warning (see keptSetProblems), not invalid.
		held := content.HeldSetsOf(c.types, bp.Fields, values.Data)
		if _, err := bp.ValidateKeeping(c.types, withoutEmpty(values.Data), held); err != nil {
			var verr *content.ValidationError
			if errors.As(err, &verr) {
				verr.Global = set.Handle
			}
			out = append(out, c.problem(c.globalValuesPath(s, configPath, set.Handle), ProblemInvalid, err.Error()))
		}
	}
	return out
}

// globalValuesPath names where a set's values live, for a problem: its
// values file, or with the database driver its row.
func (c *CMS) globalValuesPath(s storage.Store, contentPath, handle string) string {
	if c.usesDatabase() {
		where := "database"
		if c.cfg.DatabaseConnection != "" {
			where = "database connection " + c.cfg.DatabaseConnection
		}
		return where + ", table " + database.GlobalsTable + ", global set " + handle
	}
	rel := filepath.Join("globals", handle, "values.yaml")
	if rooted, ok := s.(interface{ Root() string }); ok {
		return filepath.Join(rooted.Root(), rel)
	}
	if contentPath != "" {
		return filepath.Join(contentPath, rel)
	}

	return rel
}
