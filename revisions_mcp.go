package skriveri

import (
	"context"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/mcp"
)

// mcpService implements mcp.RevisionService.
var (
	_ mcp.RevisionService    = mcpService{}
	_ mcp.DeletedEntryReader = mcpService{}
)

func (s mcpService) DeletedEntriesJSON(ctx context.Context, collection string) (map[string]any, error) {
	list, err := s.DeletedEntries(ctx, collection)
	if err != nil {
		return nil, err
	}

	return map[string]any{"collection": collection, "entries": deletedEntriesJSON(list)}, nil
}

func (mcpService) WithRevisionMessage(ctx context.Context, message string) context.Context {
	return WithRevisionMessage(ctx, message)
}

func (s mcpService) RevisionsJSON(ctx context.Context, collection, entry, global string, limit, offset int) (map[string]any, error) {
	var subject content.RevisionSubject
	setTitle := ""
	if global != "" {
		g, err := s.Global(ctx, global)
		if err != nil {
			return nil, err
		}
		subject, setTitle = content.GlobalSiteSubject(g.Set.Handle, g.Site), g.Title()
	} else {
		id, err := s.entryRef(ctx, collection, entry)
		if err != nil {
			return nil, err
		}
		subject = content.EntrySubject(collection, id)
	}
	list, total, err := s.Revisions(ctx, subject, RevisionOptions{Limit: limit, Offset: offset})
	if err != nil {
		return nil, err
	}
	out := make([]map[string]any, len(list))
	for i, rev := range list {
		out[i] = revisionJSON(rev, revisionTitle(rev, setTitle))
	}

	return map[string]any{"revisions": out, "total": total}, nil
}

func (s mcpService) RevisionJSON(ctx context.Context, id, against string) (map[string]any, error) {
	d, err := s.DiffRevision(ctx, id, against)
	if err != nil {
		return nil, err
	}
	title := s.revisionSubjectTitle(ctx, d.Revision)

	return map[string]any{
		"revision": revisionDetailJSON(d.Revision, d.Blueprint, title),
		"diff":     revisionDiffJSON(s.FieldTypes(), d, title),
	}, nil
}

func (s mcpService) RestoreRevisionJSON(ctx context.Context, id string) (map[string]any, error) {
	res, err := s.RestoreRevision(ctx, id)
	if err != nil {
		return nil, err
	}
	title := s.revisionSubjectTitle(ctx, res.Revision)
	var recorded any
	if res.Recorded != nil {
		recorded = revisionJSON(res.Recorded, revisionTitle(res.Recorded, title))
	}
	out := map[string]any{
		"restored":  revisionJSON(res.Revision, title),
		"recorded":  recorded,
		"dropped":   nonNil(res.Dropped),
		"recreated": res.Recreated,
	}
	switch {
	case res.Entry != nil:
		bp, err := s.Blueprint(ctx, res.Entry.Collection)
		if err != nil {
			return nil, err
		}
		out["entry"] = s.fullEntryJSON(ctx, res.Entry, bp)
	case res.Global != nil:
		out["global"] = fullGlobalJSON(res.Global)
	}

	return out, nil
}
