package skriveri

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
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
	perms, err := c.permissionsOf(ctx)
	if err != nil {
		return nil, err
	}
	if perms == nil {
		return sets, nil
	}
	viewable := make([]*content.GlobalSet, 0, len(sets))
	for _, set := range sets {
		if perms.CanGlobals(content.ActionView, set.Handle) {
			viewable = append(viewable, set)
		}
	}

	return viewable, nil
}

// Global returns a global set with its blueprint and values. A set that
// has no values yet has empty data, not an error. An unknown set is an
// error matching [storage.ErrNotFound]. An actor in ctx needs view on the
// set ("view site globals", or "view globals").
func (c *CMS) Global(ctx context.Context, handle string) (*Global, error) {
	if err := c.allowGlobals(ctx, content.ActionView, handle); err != nil {
		return nil, err
	}
	s, set, bp, err := c.globalSet(ctx, handle)
	if err != nil {
		return nil, err
	}
	values, err := s.Globals().Find(ctx, set.Handle)
	if err != nil {
		return nil, err
	}

	return &Global{Set: set, Blueprint: bp, Data: values.Data, UpdatedAt: values.UpdatedAt}, nil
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
// An actor in ctx needs edit on the set ("edit site globals", or "edit
// globals"), checked before validation.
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
	if err := c.allowGlobals(ctx, content.ActionEdit, handle); err != nil {
		return nil, nil, err
	}
	s, values, err := c.checkGlobal(ctx, handle, data, nil)
	if err != nil {
		return nil, nil, err
	}
	history := c.globalHistory(ctx, s, values.Handle)
	if err := s.Globals().Save(ctx, values); err != nil {
		return nil, nil, err
	}
	g, err := c.Global(ctx, handle)
	if err != nil {
		return nil, nil, err
	}

	return g, history.recordGlobal(ctx, g), nil
}

// UpdateGlobal changes some of a global set's values and keeps the rest,
// then validates and stores them as [CMS.SaveGlobal] does. A nil value in
// changes clears its field. An actor in ctx needs edit on the set.
//
// The values are read and written in two steps, so of two updates at the
// same moment, the later one wins for every field.
func (c *CMS) UpdateGlobal(ctx context.Context, handle string, changes map[string]any) (*Global, error) {
	if err := c.allowGlobals(ctx, content.ActionEdit, handle); err != nil {
		return nil, err
	}
	g, err := c.Global(ctx, handle)
	if err != nil {
		return nil, err
	}
	data := content.CloneData(g.Data)
	if data == nil {
		data = map[string]any{}
	}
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
	_, _, err := c.checkGlobal(ctx, handle, data, problems)

	return err
}

// checkGlobal validates and normalises a set's values for saving.
func (c *CMS) checkGlobal(ctx context.Context, handle string, data map[string]any, problems []content.FieldError) (storage.Store, *content.GlobalValues, error) {
	s, set, bp, err := c.globalSet(ctx, handle)
	if err != nil {
		return nil, nil, err
	}
	verr := &content.ValidationError{Global: set.Handle, Blueprint: bp.Handle}
	verr.Errors = append(verr.Errors, problems...)
	clean, err := bp.Validate(c.types, withoutEmpty(data))
	if err != nil {
		var dataErr *content.ValidationError
		if !errors.As(err, &dataErr) {
			return nil, nil, err
		}
		verr.Errors = append(verr.Errors, dataErr.Errors...)
	}
	if len(verr.Errors) > 0 {
		return nil, nil, verr
	}

	return s, &content.GlobalValues{Handle: set.Handle, Data: withoutEmpty(clean)}, nil
}

// CreateGlobal creates a global set and its blueprint. It refuses, with an
// error matching [ErrExists], when either already exists, so it never
// overwrites configuration. An invalid definition returns a
// *content.ConfigError. The set has no values until they are first saved.
// An actor in ctx needs the super permission.
func (c *CMS) CreateGlobal(ctx context.Context, set *content.GlobalSet, bp *content.Blueprint) error {
	if err := c.allowSuper(ctx, "create global sets"); err != nil {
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
	s, err := c.Store()
	if err != nil {
		return err
	}
	if _, err := s.GlobalSets().Find(ctx, set.Handle); err == nil {
		return &existsError{fmt.Sprintf("skriveri: global set %q already exists: choose another handle", set.Handle)}
	} else if !errors.Is(err, storage.ErrNotFound) {
		return err
	}
	if _, err := s.Blueprints().Find(ctx, bp.Handle); err == nil {
		return &existsError{fmt.Sprintf("skriveri: blueprint %q already exists: choose another handle, or create the global set by hand with blueprint: %s", bp.Handle, bp.Handle)}
	} else if !errors.Is(err, storage.ErrNotFound) {
		return err
	}
	if err := s.Blueprints().Save(ctx, bp); err != nil {
		return err
	}

	return s.GlobalSets().Save(ctx, set)
}

// allowGlobals checks that the actor in ctx may take an action (view or
// edit) on a global set's values.
func (c *CMS) allowGlobals(ctx context.Context, action content.EntryAction, set string) error {
	perms, err := c.permissionsOf(ctx)
	if err != nil || perms == nil || perms.CanGlobals(action, set) {
		return err
	}

	return &ForbiddenError{Permission: content.GlobalPermission(action, set), Action: string(action)}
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
// read, and the roles' globals permissions that name a set that does not
// exist.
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
		if _, err := bp.Validate(c.types, withoutEmpty(values.Data)); err != nil {
			var verr *content.ValidationError
			if errors.As(err, &verr) {
				verr.Global = set.Handle
			}
			out = append(out, c.problem(c.globalValuesPath(s, configPath, set.Handle), ProblemInvalid, err.Error()))
		}
	}
	if c.roles != nil {
		if roles, err := c.roles.Roles(ctx); err == nil {
			for _, r := range roles {
				for _, msg := range r.CheckGlobals(handles) {
					out = append(out, Problem{Path: c.rolesPath(), Kind: ProblemInvalid, Message: msg})
				}
			}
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
