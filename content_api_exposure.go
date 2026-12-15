package skriveri

import (
	"context"
	"slices"

	"github.com/caskstack/skriveri/content"
)

// ContentExposure compares the built-in field paths a v0.12 feed could
// expose with those of a proposed explicit selection. Each list is sorted.
// Unmatched contains proposed paths that do not select a built-in leaf.
type ContentExposure struct {
	Before    []string `json:"before"`
	After     []string `json:"after"`
	Added     []string `json:"added"`
	Removed   []string `json:"removed"`
	Unmatched []string `json:"unmatched"`
}

// ContentExposure reviews a migration from v0.12 top-level handles to
// [CMS.ContentRoutes] definition paths. It requires view permission on the
// collection. Both selections use today's resolved blueprint, without
// reading entries or changing the feed. Save the report before editing the
// blueprint if you need a historical record.
func (c *CMS) ContentExposure(ctx context.Context, collection string, previous, proposed []string) (ContentExposure, error) {
	bp, err := c.Blueprint(ctx, collection)
	if err != nil {
		return ContentExposure{}, err
	}
	old, next := contentPathSet(previous), contentPathSet(proposed)
	report := ContentExposure{Before: []string{}, After: []string{}, Added: []string{}, Removed: []string{}, Unmatched: []string{}}
	c.contentLeaves(bp, func(path string) {
		before, after := old[content.PathHandle(path)], next[path]
		if before {
			report.Before = append(report.Before, path)
		}
		if after {
			report.After = append(report.After, path)
			delete(next, path)
		}
		if before && !after {
			report.Removed = append(report.Removed, path)
		}
		if after && !before {
			report.Added = append(report.Added, path)
		}
	})
	for path := range next {
		report.Unmatched = append(report.Unmatched, path)
	}
	for _, paths := range [][]string{report.Before, report.After, report.Added, report.Removed, report.Unmatched} {
		slices.Sort(paths)
	}
	return report, nil
}

func contentPathSet(paths []string) map[string]bool {
	set := make(map[string]bool, len(paths))
	for _, path := range paths {
		set[path] = true
	}
	return set
}

// Use the same eligibility rules for migration reports and live feeds.
// An application may replace even a built-in compound under its usual
// name. Omit the entire subtree when its wire format is unknown.
func (c *CMS) contentLeaves(bp *content.Blueprint, visit func(string)) {
	custom := make(map[string]bool, len(c.cfg.FieldTypes))
	for _, t := range c.cfg.FieldTypes {
		custom[t.Name()] = true
	}
	_ = content.WalkFields(bp.Fields, func(n content.FieldNode) error {
		if _, ok := c.types.Get(n.Field.Type); !ok || custom[n.Field.Type] {
			return content.SkipChildren
		}
		switch n.Field.Type {
		case content.GroupFieldType, content.GridFieldType, content.ReplicatorFieldType:
			return nil
		default:
			visit(n.Path)
			return content.SkipChildren
		}
	})
}
