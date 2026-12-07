# Multi-site

One Skriveri installation can publish several sites: languages (English and Norwegian), or markets (`example.com` and `example.no`). Each site has its own entries and its own global values; an entry's translations are linked to it, so the public site can offer a language switcher and `hreflang` links, and the control panel, the console, and agents can find and create them.

An installation without `sites.yaml` has one site and works exactly as it did before multi-site. Adding the file later needs no migration and moves no file.

## Defining the sites

`content/sites.yaml` lists the sites in order. The first is the **default site**.

```yaml
# content/sites.yaml
en:
  title: English
  locale: en-GB
  url: /
no:
  title: Norsk
  locale: nb-NO
  url: /no
```

- The key is the site's handle: lowercase letters, digits, and hyphens or underscores (`en`, `no`, `en-us`).
- `locale` is a BCP 47 language tag. It becomes `<html lang>`, the `hreflang` of the site's alternate links, and `og:locale`.
- `url` is a path prefix (`/`, `/no`) or an absolute URL (`https://example.no`, or `https://example.com/no`). A site with an absolute URL answers only for its host.
- `title` names the site in the panel and in language switchers; it defaults to the handle.

Two sites can't share a URL, and one site's path can't lie under another's (`/no` and `/no/nn`), except under `/`. `skriveri:doctor` reports a broken file; while it is broken, Skriveri keeps using the sites of the last version it could read. The file is read again when it changes, but the public routes are built at startup, so a new site needs a restart to be routed.

`skriveri:sites` lists them (`--json` for machine-readable output).

## Which collections and global sets are in which site

A collection or a global set is in the default site only, unless it lists its sites:

```yaml
# content/collections/blog.yaml
title: Blog
dated: true
route: /blog/{slug}
sites: [en, "no"]
```

```yaml
# content/globals/site.yaml
title: Site settings
sites: [en, "no"]
```

Quote `"no"`: YAML 1.1 readers take a bare `no` for false. Taxonomies, their terms, assets, blueprints, and roles are shared by every site.

## Entries and translations

Every entry belongs to one site. A translation is an entry of its own, with its own ID, slug, status, date, and data, and an `origin`: the ID of the entry it translates. The original has no origin. An original has at most one translation per site, and slugs are unique per collection and site, so the English and the Norwegian post can both be `hello`.

On disk, the default site's entries stay where they always were, and another site's go in a directory named after it:

```
content/collections/blog/hello.md       # en, the default site
content/collections/blog/no/hello.md    # no
```

```markdown
---
id: 01JC9W2V4T6X8Z0B2D4F6H8K0M
origin: 01JC9W1Q3S5U7W9Y1A3C5E7G9J
title: Hei
...
---
```

The database driver keeps `site` (empty for the default site) and `origin` columns on `skriveri_entries`, with a unique index on `(collection, site, slug)`.

**Translating.** Creating a translation copies the original's slug (when it is free in that site), date, and data into a draft in the other site. Translate it, then publish it. From each surface:

- Panel: the entry's page has a Localisations panel with "Translate for Norsk".
- Console: `skriveri:entry:localize <id> no`.
- Agents: the `localize_entry` tool, then `update_entry`.
- Go: `cms.LocalizeEntry(ctx, id, "no")`.

`cms.Localizations(ctx, id)` lists an entry's versions, one per site.

## Global values

Each site has its own values for a global set. Outside the default site, a field without a value of the site's own **inherits** the default site's, field by field. So a Norwegian site can override the tagline and keep the English site's logo. The default site's values stay in `content/globals/site/values.yaml`; another site's own values are in `content/globals/site/no.yaml`.

In the panel, an inherited field shows the default site's value, marked "Inherited from English", with an Override button; an overridden field has a button to use the default site's value again. On the console, `skriveri:global:set --site=no site tagline null` clears the override.

## The public site

`cms.Routes(route)` registers each routed collection and taxonomy once per site it is in, under the site's prefix or for its host. The route names are as before for the default site; another site's routes carry its handle (`skriveri.site.no.blog.show`). For routes of your own, `cms.SiteRoutes` calls you once per site:

```go
cms.SiteRoutes(route, func(route *routing.Router, site *content.Site) {
	route.View("/", "home", nil).Name("home")                                  // "/" and "/no"
	route.Get("/blog/{slug}", skriveri.Show("blog", "blog.show")).Name("blog.show") // no.blog.show for no
})
```

A request on a site's routes works in that site. `Show`, `Index`, `skriveriEntries`, `skriveriGlobal`, and the term pages all read that site's content, with no change to the views. A post that has no published Norwegian version answers 404 under `/no`.

The layout uses the site's locale and offers the other sites' home pages. An entry's view overrides that with the entry's own versions:

```html
<!-- layout.html -->
<!DOCTYPE html>
<html lang="{{skriveriLang}}">
<head>{{head}}</head>
<body>
  <nav aria-label="Language">
    {{block "languages" .}}{{range skriveriSites}}<a href="{{.URL}}" hreflang="{{.Locale}}"{{if .Current}} aria-current="true"{{end}}>{{.Title}}</a>{{end}}{{end}}
  </nav>
  {{block "content" .}}{{end}}
</body>
</html>
```

```html
<!-- blog/show.html -->
{{template "layout" .}}
{{define "languages"}}{{range .Entry.Localizations}}<a href="{{.URL}}" hreflang="{{.Locale}}"{{if .Current}} aria-current="true"{{end}}>{{.Title}}</a>{{end}}{{end}}
{{define "content"}}…{{end}}
```

Keep `.Entry` out of the layout itself: an index or term page's data has no `Entry` field, and the template fails on it.

A site's own links need its prefix: `{{skriveriSite.Prefix}}/blog` is `/blog` in a site at `/` and `/no/blog` in one at `/no`.

- `.Entry.Localizations` lists the post's versions that the public site shows: published, not dated in the future, and in a routed site. It is empty when no other site has a version, so the switcher disappears.
- `skriveriSites` lists every site's home page.
- `skriveriSite` is the current site, with `.Handle`, `.Title`, `.Locale`, `.Language`, and `.URL`.

`Show` adds `<link rel="alternate" hreflang="…">` for each version, `x-default` for the default site's, and `og:locale` to the page's head, with absolute URLs. `ShowPage` sends the versions as the Inertia prop `localizations`. `cms.EntryURL` includes the site's prefix or host.

## The control panel

With more than one site, the sidebar has a site switcher, and the panel works in one site at a time. The switcher remembers its choice in a cookie, and `?site=no` on any panel URL picks a site. The panel shows only that site's entries, searches, relationship pickers, deleted entries, and global values, and the nav lists only the collections and global sets in it. An entry's page always opens in the entry's site, and links to its versions in the other sites. URLs without `?site=` work as before. See [the contract](control-panel-contract.md#sites).

## Permissions

- `access sites` lets a role work in every site.
- `access <site> site`, such as `access no site`, lets it work in one site.
- `super` covers every site.

A role with no site permission at all works in the **default site only**, so an existing `roles.yaml` keeps working unchanged when sites are added. A role with a site permission works only in the sites it names, so a translator can have `access no site` without touching English. Site permissions are in addition to the collection and global permissions. Translating an entry needs `create` on the collection and access to both the original's site and the target site.

```yaml
# content/roles.yaml
translator:
  permissions: [view blog entries, create blog entries, edit blog entries, access no site]
```

## Console and agents

The entry, global, and revision commands take `--site=<handle>`; without it they work in the default site. `skriveri:sites` and `skriveri:entry:localize` are new, and `skriveri:entry --json` shows `site` and `origin`.

With more than one site, the MCP server has `list_sites` and `localize_entry`. `list_entries`, `get_entry` (with a slug), `create_entry`, `get_global`, `update_global`, and `list_revisions` take a `site` argument. `get_entry` lists an entry's versions in `localizations`. A typical translation by an agent:

1. `list_sites`
2. `localize_entry {"id": "…", "site": "no"}`
3. `update_entry {"id": "<new id>", "data": {"title": "Hei", "content": "…"}}`

With one site, the tools and their arguments are as they were. The server reads the sites when it starts, so restart `skriveri:mcp` (or the application, for the HTTP route) after adding sites.

## Export and import

`skriveri:export` writes the entries of every site, with their origins, and the global values of every site; it copies `sites.yaml` too. `skriveri:import` imports them, but leaves the installation's own `sites.yaml` as it is: copy the file yourself when the installation should have the sites.

## Problems the doctor reports

- A broken `sites.yaml`.
- A collection or global set that names a site `sites.yaml` doesn't define.
- An entry in a site `sites.yaml` doesn't define (a directory under the collection, or rows), or in a site its collection isn't in.
- An `origin` that doesn't exist, is in another collection, is itself a translation, or is in the same site.
- Two translations of one entry in the same site.
- Global values for an undefined site, or for a site the set isn't in.

## Limits

- **No field-level inheritance for entries.** A translation is a full copy; changing the original doesn't change it, and there are no "synced" fields.
- **Terms are shared and their titles aren't translated.** A term page counts and lists only the current site's entries.
- **One locale per site.** There's no fallback chain between sites other than globals' fallback to the default site.
- **Assets are shared.** There's no per-site folder or permission.
- **No automatic translation.** An agent can translate through `localize_entry` and `update_entry`, but Skriveri doesn't call one.
- **The default site's locale without `sites.yaml` is `en`.** Laravel Go's configuration has no application locale to read.
- **New sites need a restart** to be routed on the public site and offered over MCP. The panel and the service pick them up at once.
- **Renaming a site's handle** is a content change. With flat files, rename the `collections/<c>/<old>/` directories and `globals/<g>/<old>.yaml` files. With the database, run `UPDATE skriveri_entries SET site = 'new' WHERE site = 'old'`, and the same on `skriveri_globals` and `skriveri_revisions`. Then change `sites.yaml`, the collections' and sets' `sites:`, and `roles.yaml`.
- **Making another site the default** (reordering `sites.yaml`) changes which entries are stored as the default site's: the default site is stored as empty. Move the files or rows as for a rename.
