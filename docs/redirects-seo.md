---
title: Redirects and SEO fields
description: Keep old links working and give editors control of page titles, descriptions, canonical URLs and sharing images.
type: how-to
audience: developer
since: "0.12.0"
---

# Redirects and SEO fields

Use a temporary redirect to test a moved page, then give the destination a search title without changing its heading. Both features are optional and work independently on flat files and databases. You need access to application code and content configuration, plus permission to edit the relevant global set and entries.

## Upgrade from v0.11.0

Back up content and configuration. From the application directory, run the following with Go 1.27.1 or later. No migration or reindex is required.

```bash
go get github.com/caskstack/skriveri@v0.12.0
go test ./...
```

Existing sites keep their current routing and metadata until you enable these features. For a fresh [starter](getting-started.md) checkout at v0.12.0, run `go work init . ..` in `starter/` to use the tagged source if you have no workspace yet.

## Install the example files

Run these commands from the application directory with the default content path. Check for existing handles first. The commands preserve existing files. If you already have a `redirects` set or `seo` group, reconcile its fields with the examples before enabling the feature.

```bash
src="$(go list -m -f '{{.Dir}}' github.com/caskstack/skriveri)/docs/examples/seo-redirects"
mkdir -p content/globals content/blueprints content/fieldsets
cp -n "$src/globals/redirects.yaml" content/globals/
cp -n "$src/blueprints/redirects.yaml" content/blueprints/
cp -n "$src/fieldsets/seo.yaml" content/fieldsets/
```

The [global set](examples/seo-redirects/globals/redirects.yaml) enables revision history. Its [blueprint](examples/seo-redirects/blueprints/redirects.yaml) supplies the grid. The [SEO fieldset](examples/seo-redirects/fieldsets/seo.yaml) can be imported into multiple blueprints.

## Redirect a moved page

1. Set `SKRIVERI_REDIRECTS_ENABLED=true` in `.env` or set `cfg.Redirects = true` in the Skriveri configuration callback. Run `go run . skriveri:doctor --json` and restart the application.
2. In **Globals → Redirects**, add a row with **Old path** `/old-about`, **New path** `/about` and **Redirect type** **302 — Temporary**. Save.
3. Run `curl -i 'http://127.0.0.1:8000/old-about?ref=test'`. Expect status 302 and `Location: /about`. Visit the destination and check that it works. Change to **301 — Permanent** when the move is final. Remove the row and save to stop redirecting.

On v0.13.0 or later, follow the [upgrade steps](content-integrity.md) first. On an empty training site you can replace the entire list with the same example from the console.

```bash
# For v0.13.0 and later, use jq to read the version before each edit.
version=$(go run . skriveri:global redirects --json | jq -er .version)
go run . skriveri:global:set redirects rules '[{"from":"/old-about","to":"/about","status":"302"}]' --json --if-version "$version"
version=$(go run . skriveri:global redirects --json | jq -er .version)
go run . skriveri:global:patch redirects --op '{"op":"set","path":"rules.0.status","value":"301"}' --json --if-version "$version"
```

The same fields work with [agent patches](agents.md#patching-values). A duplicate source, redirect chain or loop fails validation. If a destination moves again, change all old paths to point directly to the new destination.

- Use exact, case-sensitive local paths starting with one slash. Segments accept ASCII letters, digits, dots, underscores, hyphens and tildes. Avoid empty segments, dot segments, trailing slashes except the root, encoded characters, queries and fragments. Destinations are not checked for existence.
- Only GET and HEAD requests matching routes mounted by `cms.Routes` are checked. A rule takes precedence over an existing page and the HTML cache. The incoming query is discarded. Requests carrying `skriveri_preview` bypass redirects.
- A rule does not register a route. For an old URL outside the current route patterns, attach `route.Middleware(cms.RedirectMiddleware()).Get("/legacy/about", handler)` to a public fallback handler after site selection. Keep login, control panel and other private routes separate.
- Each eligible request reads the current site's global set. If the set is inaccessible or invalid, the original handler runs.  An invalid set logs a warning on each such request that names the failing rules. Inspect `cms.Redirects(ctx)` for errors and verify the caller can view the set. Disable the setting and restart to turn off all rules without deleting them.

## Set search and sharing metadata

1. Add `imports: [seo]` at the top level of `content/blueprints/pages.yaml`. For an existing imports list, append `seo` once. Repeat for other collections as needed.
2. For routes with default metadata, use `cms.Routes(route, skriveri.WithHead(skriveri.SEOHead))`. If you already have a head callback, keep it. In the starter's `site/site.go`, name the first parameter of `EntryHead` `r` and replace the initial title assignment and description loop with `h := skriveri.SEOHead(r, e)`. Keep the blog article type, dates and `return h`. Rebuild and restart.
3. Edit **About** under **Pages**. Under **Search and sharing**, set **Search title** to “Visit the studio” and add a **Meta description**. Choose **Save live** or **Save** and inspect the page source at `/about`. The browser title and sharing metadata should change while the visible heading remains “About”.

Blank fields use the entry title and the first nonblank description, excerpt or summary. **Canonical URL** accepts a full HTTP or HTTPS URL without credentials or a fragment. An invalid value leaves the default canonical setting in place. **Sharing image** uses an image asset and its alternative text and requests a large Twitter card. Set the public application URL correctly and check that a signed-out visitor can load the image.

**Ask search engines to omit this page** sets `noindex, follow`. Visitors can still read the page. This does not change sitemaps, feeds or the [Content API](content-api.md). Use draft status for unpublished work. Clear the overrides to restore defaults. To roll back code, remove the helper and middleware references before downgrading and keep a copy of the content and field definitions.
