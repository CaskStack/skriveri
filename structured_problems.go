package skriveri

import (
	"context"
	"fmt"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// keptSetProblems lists the replicator sets, in entries, global sets, and
// terms, whose type no set of their field has any more, for
// [CMS.Problems]. Each is a [ProblemWarning]: the content is intact and a
// save keeps the set as it is (see [content.UnknownSets]), but the public
// site never shows it, so a developer who renamed or removed a set of a
// blueprint sees what is left behind. A blueprint without a replicator is
// not read.
func (c *CMS) keptSetProblems(ctx context.Context, s storage.Store, cols []*content.Collection) []Problem {
	var out []Problem
	warn := func(path, what string, fields []content.Field, data map[string]any) {
		for _, u := range content.UnknownSets(c.types, fields, data) {
			out = append(out, c.problem(path, ProblemWarning, fmt.Sprintf(
				"skriveri: %s holds a set at %q of the type %q, which no set of its field has any more: the set is kept as it is and never shown on the site; add a set with the handle %q to the blueprint to show it again, or remove it in the control panel",
				what, u.Path, u.Type, u.Type)))
		}
	}
	for _, col := range cols {
		bp, err := blueprintOf(ctx, s, col)
		if err != nil || !hasField(bp.Fields, isReplicator) {
			continue
		}
		_ = scanEntries(ctx, content.NewQuery(col.Handle).WithSite(content.AllSites), s.Entries().Query, func(e *content.Entry) error {
			warn(c.EntryPath(e), fmt.Sprintf("entry %q of collection %q", e.Slug, col.Handle), bp.Fields, e.Data)
			return nil
		})
	}
	held, err := c.holders(ctx, s, isReplicator)
	if err != nil {
		return out
	}
	for _, h := range held {
		what := fmt.Sprintf("global set %q", h.owner)
		if h.kind == holderTerm {
			what = fmt.Sprintf("term %q of taxonomy %q", h.key, h.owner)
		}
		warn(h.path, what, h.bp.Fields, h.data)
	}

	return out
}

// isReplicator reports whether a field defines sets to choose from.
func isReplicator(f content.Field) bool { return len(f.Sets) > 0 }
