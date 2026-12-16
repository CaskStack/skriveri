---
title: Override a starter template
description: Install an escaped quote block with a host fallback and verify the result in development and production.
type: how-to
audience: developer
since: "1.0.0-rc.1"
---

# Override a starter template

A developer installs public views as Go HTML templates in the application's `resources/views/` directory. Keep them under version control. Only trusted code may select or render a template. The control panel edits field values. Neither a content field nor a preset can supply a path, a template or a template function.

## Find the view

| Surface | Starter lookup |
| --- | --- |
| Layout | The page calls `layout.html`. Its default head calls `{{head}}`. A page replacing the head must keep that call for SEO and social metadata. |
| Home and pages | The root route uses `home.html`. A page at `/{slug}` uses `pages/show.html`. |
| Collection | The blog uses `blog/index.html` for the list and `blog/show.html` for an entry. |
| Partial | Home and the index call `partials.post-card`, the view at `partials/post-card.html`. |
| Blocks | `skriveriBlocks` looks up `blocks/<set>.html` for each enabled block. The quote host view tries `overrides/blocks/quote.html` before its own markup. |

The quote is the optional override in this starter. Other surfaces use the host views directly. Adding a directory named after a theme does not change lookup. A missing host block raises an error locally. Elsewhere Skriveri skips that block and reports a content problem. A syntax error in an installed template must be fixed before deployment.

## Try the quote override

1. Start the base starter and open `/building-blocks`. Find the attribution below the quotation. The [override](../starter/resources/views/overrides/blocks/quote.html) uses a figure and caption.
2. With debug mode enabled, move that file outside the views directory and reload. The [host block](../starter/resources/views/blocks/quote.html) still shows the attribution in a paragraph. Restore the file and reload to see the caption again.
3. To adapt the override, edit the markup around `{{.Get "text"}}` and `{{.Get "cite"}}`. Leave those values to Go's contextual escaping. The [view helper](../starter/site/site.go) trusts only the rendered result from one fixed view. It propagates rendering failures.
4. Run `go test -race ./tests/feature -run QuoteOverride` from the standalone starter. These tests cover the override, fallback, missing host block, navigation, form, canonical link, description and authenticated preview of HTML-like text. The default example tests expect the bundled caption markup and the base sample content.

Debug mode reads local views from disk when present. With debug off, rebuild and deploy the binary to change embedded templates. Invalidate any shared HTML cache after deploying or rolling back. To roll back, restore the earlier files and rebuild, or redeploy the previous binary. This changes no entries. In the distribution checkout, refresh the [kit manifest](../starter/cmd/kit/files.sha256) with `go generate ./cmd/kit` from `starter/` after reviewing a shipped file change. See the [designer guide](starter-kits.md) for a new block type.
