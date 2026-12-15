package skriveri

import (
	"context"
	"encoding/json"

	"github.com/caskstack/skriveri/content"
)

// PatchGlobal applies a patch to a global set's values and saves the result
// once, as [CMS.SaveGlobal] does, returning the set as stored. It is
// [CMS.PatchEntry] for global sets: the same operations, preconditions, and
// errors, with a *PatchError naming the set in its Global. The paths' first
// segment is a field of the set's blueprint, and Patch.IfUpdatedAt is the
// set's updated_at (a set that has never been saved has none, so the
// precondition refuses it).
//
// An actor in ctx needs edit on the set. Where the set inherits another
// site's values, the operations see the site's own values only: a field it
// inherits is changed by setting the whole field, which overrides it.
func (c *CMS) PatchGlobal(ctx context.Context, handle string, patch Patch) (*Global, error) {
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
	if err := checkIfUpdatedAt(patch.IfUpdatedAt, g.UpdatedAt); err != nil {
		err.Global = handle
		return nil, err
	}
	data, perr := applyPatch(c.FieldTypes(), g.Blueprint, g.Own(), patch.Operations, false)
	if perr != nil {
		perr.Global = handle
		return nil, perr
	}

	return c.SaveGlobal(ctx, handle, data)
}

// PatchGlobalJSON applies the operations (JSON, as [ParsePatchOps] reads
// them) to a global set as [CMS.PatchGlobal] does, and returns the set as
// get_global shows it.
func (s mcpService) PatchGlobalJSON(ctx context.Context, handle, ifUpdatedAt string, ops json.RawMessage) (map[string]any, error) {
	parsed, err := ParsePatchOps(ops)
	if err != nil {
		return nil, err
	}
	g, err := s.PatchGlobal(ctx, handle, Patch{Operations: parsed, IfUpdatedAt: ifUpdatedAt})
	if err != nil {
		return nil, err
	}

	return s.globalAPIJSON(ctx, g), nil
}
