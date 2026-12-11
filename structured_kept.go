package skriveri

import (
	"fmt"

	"github.com/caskstack/skriveri/content"
)

// keptSetsJSON lists the replicator sets in data whose type no set of the
// field has any more, in the shape the control panel's pages carry as
// `kept_sets` (docs/control-panel-contract.md#sets-whose-type-left-the-blueprint).
// The list is never nil, so the prop is always an array.
//
// The sets stay in the page's data, exactly as stored, so a client that
// sends the data back unchanged keeps them (see [content.HeldSets]); this
// list only says which they are, so the client can show each read-only.
func (c *CMS) keptSetsJSON(fields []content.Field, data map[string]any) []map[string]any {
	out := []map[string]any{}
	for _, u := range content.UnknownSets(c.types, fields, data) {
		out = append(out, map[string]any{
			"path":  u.Path,
			"field": u.DefinitionPath,
			"type":  u.Type,
			"message": fmt.Sprintf("Kept as it is and not shown on the site: its type %q is no longer in the blueprint. "+
				"Remove it, or ask a developer to add the block type %q back.", u.Type, u.Type),
		})
	}

	return out
}
