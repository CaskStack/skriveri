package skriveri

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"path"
	"strings"

	"go.laravel.com/web"

	"github.com/caskstack/skriveri/content"
)

// Redirect is a single exact local path change.
type Redirect struct {
	From   string
	To     string
	Status int
}

// Redirects returns the current site's redirects in editorial order, or
// none when disabled. As with Global, an actor needs view on the set.
// Recheck the complete list on read since an import or a direct file edit
// need not pass through SaveGlobal.
func (c *CMS) Redirects(ctx context.Context) ([]Redirect, error) {
	if !c.cfg.Redirects {
		return nil, nil
	}
	g, err := c.Global(ctx, "redirects")
	if err != nil {
		return nil, err
	}
	rules, invalid := redirectRules(g.Data["rules"])
	if len(invalid) > 0 {
		return nil, &content.ValidationError{Global: g.Set.Handle, Blueprint: g.Blueprint.Handle, Errors: invalid}
	}
	return rules, nil
}

func redirectRules(value any) ([]Redirect, []content.FieldError) {
	rows, ok := value.([]any)
	if value != nil && !ok {
		return nil, []content.FieldError{{Field: "rules", Rule: "redirect_list", Message: "Use a grid of redirect rules."}}
	}
	var invalid []content.FieldError
	problem := func(index int, field, rule, message string) {
		invalid = append(invalid, content.FieldError{Field: fmt.Sprintf("rules.%d.%s", index, field), Rule: rule, Message: message})
	}
	rules := make([]Redirect, len(rows))
	sources := make(map[string]bool, len(rows))
	for i, raw := range rows {
		row, _ := raw.(map[string]any)
		r := &rules[i]
		r.From, _ = row["from"].(string)
		r.To, _ = row["to"].(string)
		const help = "Use a local path like /news/item with letters A-Z or a-z, digits, dots, underscores, tildes and hyphens, without a trailing slash except for /."
		if !redirectPath(r.From) {
			problem(i, "from", "redirect_path", help)
		} else if sources[r.From] {
			problem(i, "from", "redirect_duplicate", "Use each source path only once.")
		}
		sources[r.From] = true
		if !redirectPath(r.To) {
			problem(i, "to", "redirect_path", help)
		}
		switch row["status"] {
		case "301":
			r.Status = http.StatusMovedPermanently
		case "302":
			r.Status = http.StatusFound
		default:
			problem(i, "status", "redirect_status", "Choose 301 (permanent) or 302 (temporary).")
		}
	}
	// A destination must be final. This also excludes cycles of any length.
	for i, r := range rules {
		if sources[r.To] {
			problem(i, "to", "redirect_chain", "Choose a final destination that is not itself a redirect source.")
		}
	}
	return rules, invalid
}

// Restrict both sides to canonical, unescaped paths so a browser cannot
// reinterpret a destination as an authority or resolve it to another rule.
func redirectPath(p string) bool {
	if !strings.HasPrefix(p, "/") || path.Clean(p) != p {
		return false
	}
	for _, ch := range p {
		if !(ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || ch >= '0' && ch <= '9' || strings.ContainsRune("/-._~", ch)) {
			return false
		}
	}
	return true
}

// RedirectMiddleware applies redirects before rendering or consulting the
// HTML cache. [CMS.Routes] installs it automatically when enabled. Attach it
// to additional public content routes after site selection.
// The application still handles unmatched paths, previews, and requests
// where the rules are unavailable or invalid. Query strings are never copied.
func (c *CMS) RedirectMiddleware() web.Middleware {
	return web.MiddlewareFunc(func(r *web.Request, next web.Next) *web.Response {
		if !c.cfg.Redirects || (r.Method != http.MethodGet && r.Method != http.MethodHead) || r.URL.Query().Has(PreviewParameter) || c.previewIn(r) != nil {
			return next(r)
		}
		rules, err := c.Redirects(r)
		if err != nil {
			var invalid *content.ValidationError
			if errors.As(err, &invalid) {
				slog.WarnContext(r, "skriveri: redirects are not applied because the rules are invalid: "+err.Error())
			}
			return next(r)
		}
		requestPath := r.URL.EscapedPath()
		for _, rule := range rules {
			if rule.From == requestPath {
				return web.Redirect(rule.To).WithStatus(rule.Status).WithHeader("Cache-Control", "no-store")
			}
		}
		return next(r)
	})
}
