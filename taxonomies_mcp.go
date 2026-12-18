package skriveri

import (
	"context"
	"errors"
	"time"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/mcp"
	"github.com/caskstack/skriveri/storage"
)

// The taxonomy tools' half of mcpService: it implements
// mcp.TaxonomyService with the service layer's term methods.

var (
	_ mcp.TaxonomyService = mcpService{}
	_ mcp.TermReader      = mcpService{}
)

func (s mcpService) ListTaxonomiesJSON(ctx context.Context) ([]map[string]any, error) {
	all, err := s.CMS.Taxonomies(ctx)
	if err != nil {
		return nil, err
	}
	list := make([]map[string]any, len(all))
	for i, t := range all {
		_, n, err := s.CMS.Terms(ctx, t.Handle, TermsOptions{Limit: 1})
		if err != nil {
			return nil, err
		}
		schema, err := s.CMS.TermSchema(ctx, t.Handle)
		if err != nil {
			return nil, err
		}
		item := taxonomyJSON(t)
		item["terms"] = n
		item["schema"] = schema
		list[i] = item
	}

	return list, nil
}

func (s mcpService) ListTermsJSON(ctx context.Context, taxonomy, search string, limit, offset int) (map[string]any, error) {
	list, total, err := s.CMS.Terms(ctx, taxonomy, TermsOptions{Search: search, Sort: TermSortCount, Desc: true, Limit: limit, Offset: offset})
	if err != nil {
		return nil, err
	}
	terms := make([]map[string]any, len(list))
	for i, sum := range list {
		terms[i] = termSummaryJSON(sum)
		terms[i]["version"] = sum.Version
	}

	return map[string]any{"taxonomy": taxonomy, "total": total, "terms": terms}, nil
}

func (s mcpService) SaveTermJSON(ctx context.Context, taxonomy, slug string, title *string, data map[string]any) (map[string]any, error) {
	term := &content.Term{Taxonomy: taxonomy, Slug: slug, Data: map[string]any{}}
	// Only what is passed changes: start from the stored term, if any.
	if old, err := s.CMS.Term(ctx, taxonomy, slug); err == nil {
		term = old
	} else if asForbidden(err) != nil {
		// The edit permission is what to report.
		if err := s.CMS.allowTerms(ctx, content.TermEdit, taxonomy); err != nil {
			return nil, err
		}
	}
	if title != nil {
		term.Title = *title
	}
	if term.Data == nil {
		term.Data = map[string]any{}
	}
	for k, v := range data {
		if v == nil {
			delete(term.Data, k)
		} else {
			term.Data[k] = v
		}
	}
	saved, err := s.CMS.SaveTerm(ctx, term)
	if err != nil {
		return nil, err
	}
	return s.termJSON(ctx, taxonomy, saved)
}

// GetTermJSON returns a term without saving it.
func (s mcpService) GetTermJSON(ctx context.Context, taxonomy, slug string) (map[string]any, error) {
	term, err := s.CMS.Term(ctx, taxonomy, slug)
	if err != nil {
		return nil, err
	}

	return s.termJSON(ctx, taxonomy, term)
}

// termJSON is a term as get_term and save_term return it.
func (s mcpService) termJSON(ctx context.Context, taxonomy string, saved *content.Term) (map[string]any, error) {
	bp, err := s.CMS.TaxonomyBlueprint(ctx, taxonomy)
	if err != nil {
		return nil, err
	}
	n, err := s.CMS.TermUsage(ctx, taxonomy, saved.Slug)
	if err != nil {
		return nil, err
	}

	// A term with no stored data has the version list_terms gives it.
	version := storage.TermVersion(saved)
	if saved.CreatedAt.IsZero() {
		version = storage.TermVersion(nil)
	}

	return map[string]any{
		"taxonomy":   taxonomy,
		"slug":       saved.Slug,
		"title":      saved.Title,
		"data":       dataJSON(saved.Data, bp),
		"count":      n,
		"created_at": termTime(saved.CreatedAt),
		"updated_at": termTime(saved.UpdatedAt),
		"version":    version,
	}, nil
}

func (s mcpService) RenameTermJSON(ctx context.Context, taxonomy, from, to string, merge bool) (map[string]any, error) {
	merged := false
	if merge && from != to && content.ValidSlug(to) {
		if _, err := s.CMS.Term(ctx, taxonomy, to); err == nil {
			merged = true
		}
	}
	n, err := s.CMS.RenameTerm(ctx, taxonomy, from, to, merge)
	if errors.Is(err, ErrExists) {
		return nil, &mcp.TermExistsError{Taxonomy: taxonomy, From: from, To: to}
	}
	if err != nil {
		return nil, err
	}

	return map[string]any{"taxonomy": taxonomy, "from": from, "to": to, "merged": merged, "entries": n}, nil
}

func (s mcpService) DeleteTermJSON(ctx context.Context, taxonomy, slug string, removeFromEntries bool) (map[string]any, error) {
	n, err := s.CMS.DeleteTerm(ctx, taxonomy, slug, removeFromEntries)
	if err != nil {
		return nil, err
	}

	return map[string]any{"taxonomy": taxonomy, "deleted": slug, "entries": n}, nil
}

// termTime formats a term's timestamp, or null for a term with no stored
// data, whose timestamps are zero.
func termTime(t time.Time) any {
	if t.IsZero() {
		return nil
	}

	return t.UTC().Format(time.RFC3339)
}
