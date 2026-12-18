---
title: Developer reference
description: Find the field type, console command, template helper or Go method for a specific task.
type: reference
audience: developer
since: "0.8.0"
---

# Developer reference

Start with the question you need to answer. To build a page from scratch, follow the [project guides](project-guides.md). To change a running site, see [deployment and recovery](operations.md).

## What can I store in a blueprint?

Each field needs a `handle` and a `type`. Add `required: true` to reject missing values. Put options under `config`. In a group or grid, `fields` belongs alongside `type`. A replicator uses `sets` there instead.

| Type | Value | Options or behavior |
| --- | --- | --- |
| `text` | A short string | `max_length` |
| `textarea` | Plain text over several lines | `max_length` |
| `markdown` | Markdown source | `max_length`. The field named `content` occupies the file body. |
| `email` | Email address | Validates the address |
| `toggle` | Boolean | Write `true` or `false` without quotes |
| `select` | Option value or list | `options`, `multiple`, `max_items` |
| `date` | Date such as `2026-06-10` | Set `time: true` for an RFC 3339 timestamp |
| `integer` | Whole number | `min`, `max` |
| `slug` | URL segment | `from` names the source field, usually `title` |
| `entries` | List of entry IDs | `collection`, `max_items` |
| `assets` | List of relative paths | `max_items` |
| `terms` | List of term slugs | `taxonomy`, `max_items` |
| `form` | Form handle | `forms` restricts the choices |
| `group` | Object | One set of child fields |
| `grid` | List of rows | `min_rows`, `max_rows` |
| `replicator` | List of typed blocks | `max_sets` |

A field with `max_items: 1` still stores a list for entries, assets and terms. If a form needs a file input, use the separate [form field types](forms.md#field-types). A content field of type `form` chooses which form appears on the page.

In the starter directory, inspect the actual site before generating content.

```bash
go run . skriveri:structure --json
go run . skriveri:schema pages
go run . skriveri:entry pages about --json
```

Compare the entry data with the schema. If a field comes from a reusable fieldset, change the [source definition](structure.md) once and check every blueprint that uses it.

## Which command should I use?

Run these names after `go run .` in your application. Prefix each name with `skriveri:`, for example `go run . skriveri:collections --json`. Data commands support JSON for automation. Keep standard error separate and check the exit status. The MCP server uses standard input and output for its protocol.

| Task | Command names after the prefix | Arguments and results |
| --- | --- | --- |
| Inspect and validate | `collections`, `schema`, `doctor`, `structure` | [Console reference](../README.md#console-commands) |
| Create or edit structure | `make:collection`, `structure:save` | [Blueprints](structure.md#go-console-and-mcp) |
| Find and change entries | `entries`, `entry`, `entry:patch`, `entry:preview` | [Patch paths](agents.md#patching-values) |
| Prepare publication | `working-copy`, `working-copy:save`, `working-copy:publish`, `working-copy:discard`, `publish-due` | [Draft versions](agents.md#working-copies) |
| Arrange pages | `tree`, `tree:save`, `page:move` | [Trees](page-trees.md#automate-changes) |
| Edit menus | `navigations`, `navigation`, `navigation:save`, `navigation:delete` | [Menus](navigation.md#console-and-go) |
| Organize terms | `make:taxonomy`, `taxonomies`, `terms`, `term:rename` | [Taxonomies](../README.md#taxonomies) |
| Change shared values | `make:global`, `globals`, `global`, `global:set`, `global:patch` | [Globals](../README.md#global-sets) |
| Manage media | `assets`, `asset:add`, `asset:metadata`, `asset:move`, `asset:variant`, `asset:delete` | [Asset commands](../README.md#console-commands) |
| Review history | `revisions`, `revision`, `revision:restore`, `revisions:prune` | [History](../README.md#revisions) |
| Define forms | `forms`, `form`, `make:form`, `form:fieldtypes`, `form:delete`, `form:submit` | [Forms](forms.md#console-commands) |
| Process responses | `submissions`, `submission`, `submission:spam`, `submission:delete`, `submissions:export`, `submissions:fake`, `submissions:prune` | [Submissions](forms.md#console-commands) |
| Transfer or index | `export`, `import`, `search:reindex` | [Recovery](operations.md#restore-a-backup) |
| Connect a local agent | `mcp` | [Agent setup](agents.md) |

## What belongs in the template?

Use the data already passed to the [view](rendering.md#views) for the current page. Use named helpers to fetch related public content.

| Need | Template expression | Details |
| --- | --- | --- |
| Recent articles | `{{range skriveriEntries "blog" 5}}` | [Queries and Markdown](rendering.md#view-functions) |
| A named page | `{{with skriveriEntry "pages" "about"}}` | An unavailable entry skips the block |
| Render a Markdown value | `{{skriveriMarkdown .Notice}}` | [HTML handling](rendering.md#markdown-and-safety) |
| Shared values | `{{with skriveriGlobal "site"}}` | [Globals](rendering.md#globals) |
| Asset URL or resized image | `skriveriAssetURL`, `skriveriAssetVariant` | [Assets](rendering.md#assets) |
| Tags and topics | `skriveriTerms`, `skriveriTerm` | [Taxonomies](rendering.md#taxonomies) |
| Nested blocks | `skriveriBlocks` | [Structured fields](rendering.md#structured-content) |
| Menu or sidebar | `skriveriNavigation`, `skriveriPageTree` | [Menus](navigation.md) and [trees](page-trees.md) |
| Render a form | `skriveriForm` | [Forms](rendering.md#forms) |
| Show public responses | `skriveriSubmissions` | Use only for deliberately public fields. Never render private contact requests. |

Close each `range` and `with` with `{{end}}`. If several helpers repeat the same query, consider loading that data once in the handler.

## Which Go API belongs in my handler?

Use the application's request context for calls into the service. The database driver uses that context to find its connection.

| Task | Entry points |
| --- | --- |
| Install the CMS or obtain it from a request | `skriveri.New`, `skriveri.From` |
| Serve HTML or Inertia | [Show, Index, ShowPage, IndexPage](rendering.md#routes) |
| Look up public content | `cms.Published` with [content.NewQuery](full-text-search.md#query-a-public-site), or `cms.PublishedByPath` for a tree |
| Generate paths and trails | `cms.EntryURL`, `cms.EntryURLs`, `cms.Breadcrumbs`, `cms.BreadcrumbTrails`, `cms.PublicPageTree` |
| Inspect an editor's data | `cms.Collection`, `cms.Blueprint`, `cms.Schema`, `cms.EntryBySlug`, `cms.SearchEntries` |
| Validate and persist changes | [SaveEntry](../README.md#using-content-from-go), [PatchEntry](agents.md#patching-values) |
| Install an extension | [Extend and hook interfaces](extensions.md#the-hooks) |

Editor lookups can return drafts. Use the public methods for visitor requests and leave hidden blocks out of public search.

For exact signatures and exported names, ask Go for the version your application has installed. These commands also work with a local workspace.

```bash
go list -m github.com/caskstack/skriveri
go doc -all github.com/caskstack/skriveri
go doc github.com/caskstack/skriveri.CMS.Published
go doc -all github.com/caskstack/skriveri/content
go doc -all github.com/caskstack/skriveri/storage
go doc -all github.com/caskstack/skriveri/mcp
```

## Where are the defaults?

- [Environment variables](../README.md#settings) cover storage, paths, watching, panel access, asset limits, rendering and HTTP MCP.
- [Form settings](forms.md#settings) include private uploads, spam retention and CSV options.
- [Agent settings](agents.md#settings) distinguish local clients from HTTP access.
- [Control panel access](../README.md#who-can-use-the-control-panel) explains how to install an application gate. [Abilities](extensions.md#abilities) describes what an extension can authorize.
