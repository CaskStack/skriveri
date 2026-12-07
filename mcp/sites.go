package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/caskstack/skriveri/content"
)

// The sites tools' names.
const (
	ToolListSites     = "list_sites"
	ToolLocalizeEntry = "localize_entry"
)

// SiteService is the part of the service layer the sites tools use. When
// the Service given to [NewServer] implements it too, as
// (*skriveri.CMS).MCPService does, and there is more than one site when
// the server is made, the server has the tools list_sites and
// localize_entry, and the tools that read or write a site's entries and
// global values take a site argument. With one site, the tools are as
// they were before sites; a site added later needs a new server, as the
// public site's routes need a restart.
type SiteService interface {
	// SitesJSON returns {configured, sites: [{handle, title, locale,
	// language, url, default}]}: the sites the context's actor may work
	// in, the default first.
	SitesJSON(ctx context.Context) map[string]any
	// MultiSite reports whether there is more than one site.
	MultiSite(ctx context.Context) bool
	// WithSite returns ctx working in the site with a handle, or a
	// *content.UnknownSiteError.
	WithSite(ctx context.Context, handle string) (context.Context, error)
	// LocalizeEntry creates a draft copy of an entry's original in a site,
	// linked to it, and returns it; a site that has a version already is
	// a *content.LocalizationExistsError.
	LocalizeEntry(ctx context.Context, id, site string) (*content.Entry, error)
	// LocalizationsJSON returns an entry's versions, one per site:
	// [{site, locale, id, slug, status, original, url}].
	LocalizationsJSON(ctx context.Context, id string) ([]map[string]any, error)
}

// siteTools are the tools that take a site argument, and what it does in
// each.
var siteTools = map[string]string{
	ToolListEntries:  "The site whose entries to list, by handle (list_sites lists them); the default site when omitted.",
	ToolGetEntry:     "With collection and slug: the site to find the slug in, by handle; the default site when omitted. An id finds an entry in any site.",
	ToolCreateEntry:  "The site to create the entry in, by handle; the default site when omitted. The collection must be in the site. To translate an entry, use localize_entry instead.",
	ToolGetGlobal:    "The site whose values to read, by handle; the default site when omitted. Outside the default site, a field without a value of the site's own has the default site's, and inherited lists those fields.",
	ToolUpdateGlobal: "The site whose values to change, by handle; the default site when omitted. Outside the default site the values you pass become the site's own, and null makes a field inherit the default site's value again.",
	ToolListRevisions: "With global: the site whose values' history to list, by handle; the default site when omitted. " +
		"With collection and a slug: the site to find the slug in.",
}

// withSite wraps the handler of a tool that takes a site argument: it
// takes the argument out and runs the handler in that site.
func (t *tools) withSite(name string, tool *sdk.Tool, h handler) handler {
	ss, ok := t.svc.(SiteService)
	what, takes := siteTools[name]
	if !ok || !takes || !ss.MultiSite(context.Background()) {
		return h
	}
	if schema, ok := tool.InputSchema.(map[string]any); ok {
		if props, ok := schema["properties"].(map[string]any); ok {
			props["site"] = prop("string", what)
		}
	}

	return func(ctx context.Context, raw json.RawMessage) (*sdk.CallToolResult, error) {
		var args map[string]json.RawMessage
		if err := json.Unmarshal(raw, &args); err != nil || args == nil {
			return h(ctx, raw)
		}
		v, ok := args["site"]
		if !ok {
			return h(ctx, raw)
		}
		var site string
		if err := json.Unmarshal(v, &site); err != nil {
			return nil, invalidArgs("site", "The argument \"site\" must be a site's handle, such as \"no\"; list_sites lists them.")
		}
		delete(args, "site")
		rest, err := json.Marshal(args)
		if err != nil {
			return nil, err
		}
		if site != "" {
			if ctx, err = ss.WithSite(ctx, site); err != nil {
				return nil, err
			}
		}

		return h(ctx, rest)
	}
}

// registerSites adds the sites tools when the service has them, leaving
// out localize_entry when readOnly is set.
func (t *tools) registerSites(add func(*sdk.Tool, handler), readOnly bool) {
	if ss, ok := t.svc.(SiteService); !ok || !ss.MultiSite(context.Background()) {
		return
	}
	no := false
	add(&sdk.Tool{
		Name:        ToolListSites,
		Title:       "List sites",
		Description: "List the sites: the languages or markets this installation publishes, each with a handle, title, locale, language, url (a path prefix such as \"/no\", or an absolute URL), and whether it is the default. configured is false when there is no sites.yaml and the one site is the implicit \"default\". Tools that read or write a site's entries or global values take a site argument with a handle from this list.",
		InputSchema: objectSchema(nil),
		Annotations: &sdk.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true, OpenWorldHint: &no},
	}, t.listSites)
	if readOnly {
		return
	}
	add(&sdk.Tool{
		Name:        ToolLocalizeEntry,
		Title:       "Translate an entry for another site",
		Description: "Create an entry's version in another site: a draft copy of the original's slug, date, and data, linked to it, which you then translate with update_entry and publish when you are asked to. id may name the original or any of its versions. The slug is the original's when it is free in the site. Fails with localization_exists, naming the existing entry, when the site has a version already; update that one instead.",
		InputSchema: objectSchema(map[string]any{
			"id":      prop("string", "The ID of the entry, or of any of its versions."),
			"site":    prop("string", "The handle of the site to translate it for, such as \"no\"; list_sites lists them."),
			"message": messageProp("entry"),
		}, "id", "site"),
		Annotations: &sdk.ToolAnnotations{DestructiveHint: &no, OpenWorldHint: &no},
	}, t.localizeEntry)
}

func (t *tools) listSites(ctx context.Context, raw json.RawMessage) (*sdk.CallToolResult, error) {
	if err := decode(raw, &struct{}{}); err != nil {
		return nil, err
	}
	out := t.svc.(SiteService).SitesJSON(ctx)
	sites, _ := out["sites"].([]map[string]any)
	handles := make([]string, len(sites))
	for i, s := range sites {
		handles[i], _ = s["handle"].(string)
	}

	return success(fmt.Sprintf("%s: %s.", plural(len(sites), "site", "sites"), strings.Join(handles, ", ")), out), nil
}

func (t *tools) localizeEntry(ctx context.Context, raw json.RawMessage) (*sdk.CallToolResult, error) {
	var args struct {
		ID      string `json:"id"`
		Site    string `json:"site"`
		Message string `json:"message"`
	}
	if err := decode(raw, &args); err != nil {
		return nil, err
	}
	if err := requireArg("id", args.ID, `"01HZY3N7Q8V9W0X1Y2Z3A4B5C6"`); err != nil {
		return nil, err
	}
	if err := requireArg("site", args.Site, `"no"`); err != nil {
		return nil, err
	}
	e, err := t.svc.(SiteService).LocalizeEntry(t.withMessage(ctx, args.Message), args.ID, args.Site)
	if err != nil {
		return nil, err
	}
	out, err := t.entryJSON(ctx, e)
	if err != nil {
		return nil, err
	}

	return success(fmt.Sprintf("Created entry %s in site %q, a draft of %s (%s/%s): translate its data with update_entry.", e.ID, args.Site, e.Origin, e.Collection, e.Slug), map[string]any{"entry": out}), nil
}

// localizations returns an entry's versions for get_entry, or nil with one
// site.
func (t *tools) localizations(ctx context.Context, id string) ([]map[string]any, error) {
	ss, ok := t.svc.(SiteService)
	if !ok || !ss.MultiSite(ctx) {
		return nil, nil
	}

	return ss.LocalizationsJSON(ctx, id)
}

// siteFailure maps the site errors to tool errors, or returns nil.
func siteFailure(err error) *toolError {
	var unknown *content.UnknownSiteError
	var exists *content.LocalizationExistsError
	switch {
	case errors.As(err, &unknown):
		return &toolError{
			Code:    content.CodeSiteNotFound,
			Message: unknown.Message() + ". list_sites lists the sites.",
			Details: map[string]any{"site": unknown.Site, "sites": unknown.Sites},
		}
	case errors.As(err, &exists):
		return &toolError{
			Code:    content.CodeLocalizationExists,
			Message: exists.Message(),
			Details: map[string]any{"collection": exists.Collection, "origin": exists.Origin, "site": exists.Site, "entry": exists.Entry, "slug": exists.Slug},
		}
	}

	return nil
}

// siteInstructions returns what the server's instructions say about
// sites: nothing with one site.
func siteInstructions(svc Service, readOnly bool) string {
	ss, ok := svc.(SiteService)
	if !ok || !ss.MultiSite(context.Background()) {
		return ""
	}
	s := "\nThis installation has several sites, such as languages; list_sites lists them. Entries and global values belong to one site: pass site to list_entries, get_entry (with a slug), create_entry, get_global, update_global, and list_revisions to work in a site other than the default. An entry's translations are linked to it: get_entry lists them in localizations, and each has origin, the ID of the original."
	if !readOnly {
		s += " To translate an entry, call localize_entry with its ID and the site, which creates a draft copy, then change the copy's data with update_entry; publish only when you are asked to."
	}

	return s + "\n"
}
