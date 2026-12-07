package skriveri

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	laravel "go.laravel.com"
	"go.laravel.com/console"

	"github.com/caskstack/skriveri/content"
)

// Commands about sites: skriveri:sites lists them, skriveri:entry:localize
// translates an entry for one, and the entry and global commands take
// --site to work in one.

// siteCommands returns the commands about sites.
func (c *CMS) siteCommands() []laravel.Command {
	return []laravel.Command{
		&sitesCommand{cms: c},
		&localizeCommand{cms: c},
	}
}

// siteFlag adds --site to a command's flags.
func siteFlag(flags *flag.FlagSet, site *string, what string) {
	flags.StringVar(site, "site", "", "Work in the site with this `handle`, as sites.yaml names it: "+what+" (the default site when unset)")
}

// inSite returns ctx working in the site a --site flag names, or ctx
// itself when it names none.
func (c *CMS) inSite(ctx context.Context, site string) (context.Context, error) {
	if site == "" {
		return ctx, nil
	}

	return c.WithSite(ctx, site)
}

// runInSite runs run in the site a --site flag names.
func (c *CMS) runInSite(ctx context.Context, site string, run func(ctx context.Context) error) error {
	ctx, err := c.inSite(ctx, site)
	if err != nil {
		return err
	}

	return run(ctx)
}

// siteCommandError explains a site error for whoever runs a command, or
// returns nil for any other error.
func siteCommandError(err error) *commandError {
	var unknown *content.UnknownSiteError
	var exists *content.LocalizationExistsError
	switch {
	case errors.As(err, &unknown):
		return &commandError{
			code:    content.CodeSiteNotFound,
			message: unknown.Error(),
			details: map[string]any{"site": unknown.Site, "sites": unknown.Sites},
			exit:    1,
		}
	case errors.As(err, &exists):
		return &commandError{
			code:    content.CodeLocalizationExists,
			message: exists.Error(),
			details: map[string]any{"collection": exists.Collection, "origin": exists.Origin, "site": exists.Site, "entry": exists.Entry, "slug": exists.Slug},
			exit:    1,
		}
	}

	return nil
}

// siteListJSON returns a site as skriveri:sites --json and the list_sites
// tool show it.
func siteListJSON(s *content.Site, def string) map[string]any {
	return map[string]any{
		"handle":   s.Handle,
		"title":    s.Title,
		"locale":   s.Locale,
		"language": s.Language(),
		"url":      s.URL,
		"default":  s.Handle == def,
	}
}

// sitesJSON returns what skriveri:sites --json and list_sites show:
// {configured, sites}.
func (c *CMS) sitesJSON(ctx context.Context) map[string]any {
	_, configured, _ := c.siteConfig()
	def := c.DefaultSite(ctx).Handle
	list := []map[string]any{}
	for _, s := range c.AccessibleSites(ctx) {
		list = append(list, siteListJSON(s, def))
	}

	return map[string]any{"configured": configured, "sites": list}
}

// sitesCommand lists the sites.
type sitesCommand struct {
	cms  *CMS
	json bool
}

func (*sitesCommand) Name() string { return "skriveri:sites" }
func (*sitesCommand) Description() string {
	return "List the sites sites.yaml defines, the default first (--json for machine-readable output)"
}

func (cmd *sitesCommand) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&cmd.json, "json", false, `Print a JSON object {configured, sites: [{handle, title, locale, language, url, default}]}; configured is false without sites.yaml, when the one site is the implicit "default"`)
}

func (cmd *sitesCommand) Run(ctx context.Context, con *console.Console) error {
	return cmd.cms.finish(ctx, con, cmd.json, cmd.run(ctx, con))
}

func (cmd *sitesCommand) run(ctx context.Context, con *console.Console) error {
	out := cmd.cms.sitesJSON(ctx)
	if cmd.json {
		return writeJSON(con, out)
	}
	sites := out["sites"].([]map[string]any)
	rows := make([][]string, len(sites))
	for i, s := range sites {
		def := ""
		if s["default"].(bool) {
			def = "yes"
		}
		rows[i] = []string{s["handle"].(string), s["title"].(string), s["locale"].(string), s["url"].(string), def}
	}
	con.Table([]string{"Handle", "Title", "Locale", "URL", "Default"}, rows)
	if !out["configured"].(bool) {
		con.Info("There is no sites.yaml, so the installation has one site. Define more in sites.yaml.")
	}

	return nil
}

// localizeCommand creates an entry's version in another site.
type localizeCommand struct {
	cms     *CMS
	json    bool
	message string
}

func (*localizeCommand) Name() string { return "skriveri:entry:localize" }
func (*localizeCommand) Description() string {
	return "Translate an entry for another site: create a draft copy of the original there, linked to it (--json for machine-readable output)"
}

func (cmd *localizeCommand) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&cmd.json, "json", false, `Print the new entry as skriveri:entry --json does`)
	flags.StringVar(&cmd.message, "message", "", `Say why, for the entry's history when its collection's revisions are on`)
}

func (*localizeCommand) Arguments() []laravel.Argument {
	return []laravel.Argument{
		{Name: "id", Description: "The ID of the entry, or of any of its localisations (required)"},
		{Name: "site", Description: "The handle of the site to translate it for, such as no (required)"},
	}
}

func (cmd *localizeCommand) Run(ctx context.Context, con *console.Console) error {
	return cmd.cms.finish(ctx, con, cmd.json, cmd.run(ctx, con))
}

func (cmd *localizeCommand) run(ctx context.Context, con *console.Console) error {
	const example = "skriveri:entry:localize 01HZX3K8ZQ6Y4V3M2N1P0R9S8T no"
	if err := required(con, "id", example); err != nil {
		return err
	}
	if len(con.Args) < 2 {
		return usageError("site", "skriveri: the site argument is missing: run it as %s", example)
	}
	e, err := cmd.cms.LocalizeEntry(consoleChange(ctx, cmd.message), con.Args[0], con.Args[1])
	if err != nil {
		return err
	}
	bp, err := cmd.cms.Blueprint(ctx, e.Collection)
	if err != nil {
		return err
	}
	if cmd.json {
		return writeJSON(con, cmd.cms.fullEntryJSON(e, bp, clockNow(ctx)))
	}
	con.Successf("Created entry %s in site %q, a draft of %s with slug %q: translate it, then publish it.", e.ID, con.Args[1], e.Origin, e.Slug)

	return nil
}

// exportSites copies sites.yaml, when there is one, into a directory an
// export writes, and returns the path it wrote, or "" with no sites.yaml
// or when the directory is the one sites.yaml is in. Like the collections
// and blueprints, it is configuration that goes with the content: the
// entries' sites mean nothing without it. skriveri:import leaves the
// installation's own sites.yaml alone.
func (c *CMS) exportSites(dir string) (string, error) {
	if c.sites == nil || c.sites.path == "" {
		return "", nil
	}
	data, err := os.ReadFile(c.sites.path)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("skriveri: reading %s to export it: %w", c.sites.path, err)
	}
	to := filepath.Join(dir, content.SitesFile)
	if samePath(filepath.Dir(to), filepath.Dir(c.sites.path)) {
		return "", nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(to, data, 0o644); err != nil {
		return "", fmt.Errorf("skriveri: exporting the sites to %s: %w", to, err)
	}

	return to, nil
}

// siteRows returns the entry table's rows about sites: its site and
// origin, with several sites, and none with one.
func (c *CMS) siteRows(ctx context.Context, e *content.Entry) [][]string {
	if !c.MultiSite(ctx) {
		return nil
	}
	origin := "-"
	if e.Origin != "" {
		origin = e.Origin
	}

	return [][]string{{"site", c.siteHandle(e.Site)}, {"origin", origin}}
}

// siteGlobalJSON returns fullGlobalJSON of g, with several sites with the
// values' site and the fields inherited from the default site.
func (c *CMS) siteGlobalJSON(ctx context.Context, g *Global) map[string]any {
	out := fullGlobalJSON(g)
	if c.MultiSite(ctx) {
		out["site"] = c.siteHandle(g.Site)
		out["inherited"] = append([]string{}, g.Inherited...)
	}

	return out
}

// localizationsJSON returns an entry's versions for get_entry: one per
// site, {site, locale, id, slug, status, original, url}.
func (c *CMS) localizationsJSON(ctx context.Context, id string) ([]map[string]any, error) {
	locs, err := c.Localizations(ctx, id)
	if err != nil {
		return nil, err
	}
	out := make([]map[string]any, len(locs))
	for i, l := range locs {
		out[i] = map[string]any{
			"site": l.Site, "locale": l.Locale, "id": l.Entry.ID, "slug": l.Entry.Slug,
			"status": status(l.Entry), "original": l.Original, "url": stringOrNull(l.URL),
		}
	}

	return out, nil
}
