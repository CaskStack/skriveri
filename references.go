package skriveri

import (
	"context"
	"slices"

	"github.com/caskstack/skriveri/content"
)

// Finding what references what, through the field types that point at
// something else: terms, assets, entries, and forms. A reference may sit
// at the top of a blueprint or inside a group, grid, or replicator; this
// file is the one place that knows how to find both, so terms, assets, and
// forms do not each write their own search.
//
// Cost. A blueprint whose reference fields are all at the top level is
// searched with the repository's own queries, as before: a "contains"
// condition per field, answered by the driver (in SQL, with the database
// driver). A blueprint that nests the reference type cannot be queried,
// because compound values are not queryable, so its collection's entries
// are scanned: every entry of every site and status, read in pages of
// scanPage, each walked with [content.WalkValues]. That is exact and
// linear in the collection's entries and in the size of their compound
// values, and it reads no more than one page at a time while it looks; a
// result holds only the entries that match. An indexed table of references
// is future work.

// scanPage is how many entries a scan reads at once.
const scanPage = 200

// refSpec says what to look for: the fields that can hold a reference, how
// a query finds it at the top level, and the value it must hold.
type refSpec struct {
	// match accepts the fields that can hold the reference.
	match func(content.Field) bool
	// op is the query condition that finds value in a top-level field:
	// Contains for a list field, Eq for a single value.
	op content.Op
	// value is the term slug, asset path, entry ID, or form handle.
	value string
	// public skips the values the public site does not show: those
	// inside a disabled replicator set.
	public bool
}

// holds reports whether a stored value is, or lists, the spec's value.
func (r refSpec) holds(v any) bool {
	if s, ok := v.(string); ok {
		return s == r.value
	}

	return slices.Contains(stringList(v), r.value)
}

// nodes returns the values in data that hold the spec's value, in the
// order the walker visits them: the fields of fields at every depth, but
// for a public spec those inside a disabled set.
func (r refSpec) nodes(types *content.FieldTypes, fields []content.Field, data map[string]any) []content.ValueNode {
	var out []content.ValueNode
	for _, n := range content.FindValues(types, fields, data, r.match) {
		if r.public && n.Disabled {
			continue
		}
		if r.holds(n.Value) {
			out = append(out, n)
		}
	}

	return out
}

// topFields returns the handles of the top-level fields match accepts, in
// blueprint order.
func topFields(fields []content.Field, match func(content.Field) bool) []string {
	var out []string
	for _, f := range fields {
		if match(f) {
			out = append(out, f.Handle)
		}
	}

	return out
}

// nestsMatch reports whether a field match accepts sits inside a compound
// field of fields, at any depth. It is [content.NestsType] for a match
// that is more than a type, such as the terms of one taxonomy.
func nestsMatch(fields []content.Field, match func(content.Field) bool) bool {
	found := false
	_ = content.WalkFields(fields, func(n content.FieldNode) error {
		if len(n.Parents) > 0 && match(n.Field) {
			found = true
		}
		return nil
	})

	return found
}

// entryFinder runs an entry query: the store's, or the CMS's, which checks
// what an actor may view.
type entryFinder func(context.Context, content.EntryQuery) ([]*content.Entry, error)

// scanEntries calls each for every entry q selects, reading them in pages
// of scanPage ordered by ID, so a changing page size or equal sort keys
// never skip or repeat an entry. q should have no limit, offset, or
// orders.
func scanEntries(ctx context.Context, q content.EntryQuery, find entryFinder, each func(*content.Entry) error) error {
	q = q.OrderBy(content.AttrID, content.Asc).WithLimit(scanPage)
	for offset := 0; ; offset += scanPage {
		page, err := find(ctx, q.WithOffset(offset))
		if err != nil {
			return err
		}
		for _, e := range page {
			if err := each(e); err != nil {
				return err
			}
		}
		if len(page) < scanPage {
			return nil
		}
	}
}

// entriesReferencing returns the entries of a collection, in site (a
// handle or [content.AllSites]), whose data holds the spec's value, once
// each. With the reference fields at the top level only, it queries each
// field; where the blueprint nests the reference type it scans the
// collection (see the file's comment). find runs the queries.
func (c *CMS) entriesReferencing(ctx context.Context, find entryFinder, collection, site string, bp *content.Blueprint, r refSpec) ([]*content.Entry, error) {
	base := content.NewQuery(collection).WithSite(site)
	var out []*content.Entry
	if nestsMatch(bp.Fields, r.match) {
		err := scanEntries(ctx, base, find, func(e *content.Entry) error {
			if len(r.nodes(c.types, bp.Fields, e.Data)) > 0 {
				out = append(out, e)
			}
			return nil
		})

		return out, err
	}
	seen := map[string]bool{}
	for _, h := range topFields(bp.Fields, r.match) {
		found, err := find(ctx, base.Where(h, r.op, r.value))
		if err != nil {
			return nil, err
		}
		for _, e := range found {
			if !seen[e.ID] {
				seen[e.ID] = true
				out = append(out, e)
			}
		}
	}

	return out, nil
}

// rewriteReferences returns data with each value the match accepts passed
// through change, and whether any changed. change returns the new value,
// and false to leave the value as it is; a nil new value removes it. A
// top-level compound field that held a change is normalised again, so an
// emptied child leaves no trace in canonical form. data is not modified.
func (c *CMS) rewriteReferences(fields []content.Field, data map[string]any, match func(content.Field) bool, change func(content.ValueNode) (any, bool)) (map[string]any, bool) {
	touched := map[string]bool{}
	out := content.WalkValues(c.types, fields, data, func(n content.ValueNode) (any, bool) {
		if n.Compound || !match(n.Field) {
			return nil, false
		}
		nv, ok := change(n)
		if ok {
			touched[content.PathHandle(n.Path)] = true
		}

		return nv, ok
	})
	if len(touched) == 0 {
		return data, false
	}
	for _, f := range fields {
		if !touched[f.Handle] || !f.Nests() {
			continue
		}
		v, ok := out[f.Handle]
		if !ok {
			continue
		}
		if nv, err := c.types.Normalize(f, v); err == nil {
			out[f.Handle] = nv
		}
	}

	return out, true
}
