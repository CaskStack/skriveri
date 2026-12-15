package skriveri

import (
	"net/url"
	"strings"

	"go.laravel.com/head"
	"go.laravel.com/web"
)

// SEOHead applies the optional seo group to an entry's default metadata.
// Use WithHead(SEOHead) on a public route, or call SEOHead from a custom
// WithHead callback before setting application-specific metadata. See
// docs/examples/seo-redirects/fieldsets/seo.yaml for the reusable fieldset.
//
// Blank text, invalid canonical URLs and unusable images leave existing
// defaults alone. The noindex hint does not change publication or access.
func SEOHead(_ *web.Request, e *SiteEntry) head.Head {
	h := entryHead(e)
	seo, ok := e.Data["seo"].(map[string]any)
	if !ok {
		return h
	}

	text := func(key string) string {
		s, _ := seo[key].(string)
		return strings.TrimSpace(s)
	}
	if title := text("title"); title != "" {
		h.Title = title
	}
	if description := text("description"); description != "" {
		h.Description = description
	}
	if canonical := text("canonical"); validCanonical(canonical) {
		h.Canonical = head.CanonicalURL(canonical)
	}
	if seo["noindex"] == true {
		h.Robots = "noindex, follow"
	}
	if seo["image"] == nil || e.p == nil {
		return h
	}
	group, err := e.Group("seo")
	if err != nil || group == nil {
		return h
	}
	if img, err := group.Asset("image"); err == nil && img != nil && img.IsImage && img.URL != "" {
		h.Images = []head.Image{{URL: img.URL, Alt: img.Alt}}
		h.TwitterCard = "summary_large_image"
	}

	return h
}

func validCanonical(raw string) bool {
	if raw == "" || strings.ContainsAny(raw, "\\ #") {
		return false
	}
	u, err := url.Parse(raw)

	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" && u.User == nil
}
