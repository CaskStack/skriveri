# Skriveri architecture

Skriveri is a CMS for Laravel Go in the way Statamic is a CMS for Laravel PHP: a package an application installs, which brings a content model, a storage layer, a control panel, public rendering helpers, and an MCP server for agents.

This document records the decisions, how the pieces fit, what is built, its known limits, and what comes next. Everything described below is **Built** unless it is listed under [What's next](#whats-next).

## Decisions

| Decision | Choice | Why |
| --- | --- | --- |
| Shape | A Laravel Go package (`laravel.Package`), installed with `go get` and one line in `bootstrap/app.go` | It is the framework's own extension point and covers routes, views, assets, migrations, commands, jobs, and services. A starter kit comes later. |
| Module path | `github.com/caskstack/skriveri` | Lowercase, as Go imports expect. It can move to a custom domain before 1.0. |
| Licence | MIT core; Skriveri Pro (`github.com/caskstack/skriveri-pro`) is a separate, commercial module | Pro holds roles and permissions and several sites. It is built only on the core's documented extension seam, so whatever it does an application's own extension can do, and the core never depends on it. |
| Content storage | Flat files and a database, behind one interface, chosen by `SKRIVERI_DRIVER` | Flat files in Git are the main draw; a database suits larger sites. |
| Configuration storage | Always files | Blueprints, collections, and site settings belong in version control whichever content driver is in use. |
| Control panel | Inertia and React, pre-built and embedded | It matches what new Laravel Go applications ship with, and applications need no Node to install Skriveri. |
| Public site rendering | Laravel's HTML views plus Go helpers, with Inertia page handlers too | The application's handlers stay in charge of routing. |
| Go version | 1.27 | Laravel Go's minimum. |
| Assets | Files on a Laravel Go storage disk (`public` by default), through the framework's `storage` package; entries hold paths | The framework already abstracts local and S3 disks and serves public disks at `/storage`, so Skriveri needs no file interface or route of its own. Paths keep content files plain and portable. |
| Agent access | An MCP server in the MIT core, off by default over HTTP and token-protected; an extension may limit what it may do (Pro: one role for agents, `SKRIVERI_MCP_ROLE`) | Being operable by agents is the reason to choose Skriveri. Permissions per agent (per token), approval workflows, and audit logs are left for a paid tier. |
| Users | The application's own; `Config.User` describes the signed-in one (ID, name, email) | Laravel Go applications already have users and sign-in. Skriveri has no user table, so it works with any user model and either driver. What a user may do is an extension's business (Pro: `Config.Access` gives the roles). |
| Extensions | Values installed with `cms.Extend` that implement any of a set of hook interfaces (`extension.go`, [extensions.md](extensions.md)), found by type assertion; at most one `SiteScoper`, `GlobalPlacer`, and `PublicRouter` | One seam for the service layer, the panel, the console, MCP, and the public site keeps a rule an extension adds true everywhere, as the service layer does for the core's own rules. Small optional interfaces let an extension implement only what it needs, and let hooks be added without breaking extensions. |
| Enforcement | In the service layer: each call names what it does as an `Ability` ("edit blog entries", "upload assets") and asks every installed `Authorizer`; with none, everything is allowed | One check covers the panel, the MCP server, and Go callers. The core decides *what* a call does and an extension decides *whether* it may, so roles, a content freeze, or an approval workflow plug in alike. |
| Sites in storage | Neutral and in the core: `Entry.Site`, `Entry.Origin`, per-site global values and revision subjects, `EntryQuery.Site`/`AllSites`, `FindBySlugInSite`, the database columns, and both drivers' contract tests | Moving the storage to Pro would need a second migration and driver code outside the drivers, and an installation that adds or drops Pro would have to move files or rows. Without an extension the site is always `""` and nothing changes. |
| The default site in storage | An empty site: entries at `collections/<c>/<slug>.md` and `site = ''` in the database; other sites' in `collections/<c>/<site>/` and `site = '<handle>'` | Adding sites to an existing installation moves no file and updates no row: what is there is the default site's. |
| The site of a call | A `SiteScoper` decides it, from the call's context, and whether the context may work there; without one, the site is the one named, `""` by default | The core passes the site through every entry, global, and revision call; Pro puts it in the context (`WithSite`, the panel's switcher, `--site`, the MCP `site` argument). |
| `sites:` on collections and global sets | Parsed and kept by the core (`Collection.Sites`, `GlobalSet.Sites`, `InSite`), interpreted only by an extension | The configuration files are decoded strictly, so the key must be known to the core; reading it is harmless, and keeps one file format whether or not Pro is installed. |
| The panel's extension UI | Generic props the core's built bundle renders, not components an extension injects: a shared `switcher`, an entry's `versions` and `live_url`, a global set's `fallback`, `readonly_reason`, and `details` | The panel ships pre-built and embedded, so an extension can't ship React of its own without a plugin loader, a second build, and a fragile internal API. Generic, documented props keep the contract testable from Go. Per component: the site switcher became `switcher`; the localisations panel `versions`; the site badge on an entry's page is drawn from `switcher`; the entry's site URL `live_url`; the inherited-globals editor `fallback`; the read-only notice for a set outside the site `readonly_reason`; the site row in the details `details`; the translate action a route of Pro's (`PanelRoutes`) that `versions.create` posts to. |
| What a form is | Configuration: one YAML file with its fields inline, `content/forms/<handle>.yaml`, no separate blueprint | One file is what the builder saves, what an agent writes, and what a reviewer reads in a diff. `Form.Blueprint()` derives a `*content.Blueprint`, so validation, JSON Schema, and typed errors are reused. Like collections, forms are files whichever driver is in use. |
| Form field types | A registry of their own (`content.FormFieldTypes`, 26 types), not the content field types | A visitor's input needs types content has no use for (rating, ranking, upload, yes/no), an HTML input, a way to read an HTML post, a way to word a value for people, and fake data. Content types stay editors' tools. Applications add types with `Config.FormFieldTypes`. |
| What a submission is | Runtime data, not content: kept like revisions, outside the content directory (`SKRIVERI_SUBMISSIONS_PATH`, or the `skriveri_submissions` table) | Personal data from strangers must not land in Git, be watched by the flat-file store, or be published by a deploy. `storage.SubmissionRepository` has both drivers and passes `storagetest.RunSubmissions`; `skriveri:export` does not copy submissions. |
| Connections | Connectors (`FormConnector`; `email` and `webhook` built in), each enabled connection whose conditions match is one queued job, retried with backoff | One failing destination doesn't fail the visitor's submission or stop the others. The job carries the submission, so a form with `store: false` still delivers, and reads the connection when it runs. |
| Connector settings in the panel | Described as `content.Field` values, plus three settings-only field types: `form_addresses`, `form_template`, and `form_url` | The panel is a built bundle and extensions can't ship React, so a custom connector is fully usable with no JavaScript of its own. |
| Uploads | Kept on a private disk, never public, until a connection has used them or a day has passed; copied to the assets only when the field says `store: true` | A visitor's file is untrusted until someone decides to keep it. Checks on size, extension, and content run before anything is written. |
| Submission values | Untrusted wherever they go: escaped in views, the panel, and emails; guarded against formulas in CSV; marked `untrusted` for agents; no IP address or user agent stored | Strangers type them, and an agent that reads one could be told to act. Not storing what identifies a visitor leaves less to protect. |
| `group` fields | Show their fields in a `<fieldset>` and store the values flat, by handle | Handles are unique across a form, so conditions, columns, and emails need no nesting. |
| Forms and Statamic's | The same shape as Statamic 6's Forms (builder, 26 field types, sections, conditions, connections, restrictions, honeypot and spam, fake submissions, export); no multi-page forms, charts, hosted form URL, or ready-made connectors for services | A connector is an interface, a submission has a status string, and extensions have hooks (`SubmissionChecker`, `SubmissionListener`, `FormConnectorProvider`, `FormConfigurer`), so what Statamic sells as Forms Pro an extension can add. |
| Structured fields | Three compound field types, `group`, `grid`, and `replicator`, and no rich-text editor | Markdown is Skriveri's rich text. A replicator with a `markdown` set between other sets gives text mixed with blocks without a second text format or an editor dependency. An application can register a compound type of its own. |
| Compound definitions | Lists in the blueprint file: `fields:` on a group or grid, `sets:` on a replicator, each set `{handle, display, instructions, fields}` | Lists, as everywhere in Skriveri, so order is the file's order. |
| Compound values | Plain maps and lists: a group is a map, a grid and a replicator are lists of maps. A set holds its set's handle under `type` and `enabled: false` when hidden. No stored row ids | They are what both drivers already decode nested data to, and files stay clean. Without ids a diff and an error name a row by its position. |
| Paths | A failing nested value is named by a dotted path, `blocks.2.caption`, in `FieldError.Field`; a field definition by its definition path, `blocks.image.caption` | The first segment is still the top-level handle, so callers that only know top-level fields keep working. The panel keys errors `data.<path>`; MCP and the console print the path. |
| One traversal | `content.WalkFields` over definitions and `content.WalkValues` over values, each with its paths, for code that looks inside compound values | The reference code, the panel's options and nested dates, and the revisions' presentation reach nested values the same way, so a rule is fixed in one place. The diff and the public site's view model follow the definitions with walks of their own. |
| Canonical form of compound values | Normalised at every depth by the field type registry on write and on read; files write nested keys in blueprint order and nested dates and numbers as top-level ones | A nested date is a `time.Time` from either driver, and a save that changes nothing changes nothing. The contract tests compare compound values at every depth across drivers. |
| Compound fields in queries | Not queryable: a condition or order on one follows the reference evaluator's rules, which the database driver answers in memory. No dotted-path queries. Search looks inside them: a search field that is a compound field matches when a string at any depth contains the text, the rule a top-level field follows; text in hidden sets only with `SearchHidden` | Values are objects and lists, and both drivers must agree. A page built from blocks must be findable, and an editor's hidden draft text must never surface an entry on the public site. |
| References inside compound values | Found by scanning a collection's entries with the walker, when its blueprint nests the reference type; queried as before when every reference field is at the top level. Global sets' values and terms' data are always walked | Exact. An indexed table of references is future work. |
| Limits | At most 4 compound fields nested, and 500 rows or sets in a list; a grid's `min_rows` and `max_rows`, and a replicator's `max_sets`. `Blueprint.Check` refuses a definition that breaks them, and normalisation a value | A list or nesting without a bound makes every walker, driver, and panel page do unbounded work, so the bounds are checked, not assumed. |
| Rendering blocks | A template renders a replicator with `skriveriBlocks`, each set through the application's view `blocks/<set handle>` | Go templates cannot call a template by a computed name. A set with no view fails in `local` and renders nothing elsewhere. |
| Package layout | One root package, `skriveri`, with files named feature first; code moves to a package under `internal/` only when it has a real boundary | See [Package layout](#package-layout). |

## Package layout

**Decision (0.2.x).** The root package stays one package. Its files are methods on `*skriveri.CMS` that share unexported state (the store, the field type registry, the site state, the revision state), and splitting it into subpackages such as `panel`, `console`, and `site` would mean exporting that state or passing it through new interfaces, which would widen the public API to make the repository look tidier. Instead:

- **Files are named feature first**, so a feature's files sort together: `<feature>.go` is its service layer, and `<feature>_panel.go`, `<feature>_commands.go`, `<feature>_mcp.go`, `<feature>_site.go`, and `<feature>_present.go` its control panel handlers, console commands, MCP wiring, public site, and JSON shapes. Where one feature's code reaches into another's it is named for the one that owns it (`taxonomies_globals.go`: rewriting terms in global sets). Tests sit beside their source (`<feature>_panel_test.go`). Files that serve every feature keep names of their own: `skriveri.go`, `store.go`, `extension.go`, `actor.go`, `present.go`, `panel.go`, `panel_messages.go`, `commands.go`, `mcp.go`, `site.go`, `site_published.go`, and the cross-cutting tests (`database_test.go` with `forEachDriver`, `fixtures_test.go`).
- **Code moves to `internal/` only with a real boundary**: it needs neither `*CMS` nor the root's unexported types, becomes a small package with a narrow API, imports nothing back from the root, and exports nothing from the root that wasn't exported before. An exported root name it held stays in the root with the same signature. So far that is the Markdown renderer (`internal/markdown`). The panel's validation wording (`panel_messages.go`) stays: it shares the root's `selectOptions`, `sentence`, `formatBytes`, and the date rule with the panel, the asset service, the console, and the extension helpers, and moving them would make a grab-bag package. The asset name, type, and signature checks already live in `content`; what is left in `assets.go` works on the CMS's disk and settings.
- **Revisit after 1.0.** If the root keeps growing, consider subpackages for the panel, the console, and the public site then, when the API they need from the root is known and stable.

```
skriveri.go          The package: Config, New, Register, From; driver settings.
store.go             Opening and closing the content store; Problems.
extension.go         The extension seam: Extension, Extend, the hooks, Ability,
                     Authorize, and the helpers extensions use.
actor.go             Users and actors (WithActor, ActorFrom).
present.go           Content in the control panel contract's JSON shapes.
panel.go             The control panel's routes, gate, shared props, and dashboard.
panel_messages.go    The panel's validation messages, worded for people.
commands.go          Registers the skriveri:* commands, their shared helpers,
                     and skriveri:doctor.
mcp.go               The MCP server's route, the skriveri:mcp command, and the
                     entry half of the MCP service.
site.go              Public site handlers (Show, Index, ShowPage, IndexPage),
                     CMS.Routes, the view functions, and CMS.Markdown.
site_published.go    Which entries the public site shows (Published).
entries.go           The service layer for collections and entries (see below);
                     entries_panel.go, entries_commands.go (collections, entries,
                     entry, schema, make:collection), and entries_site.go
                     (SiteEntry, the view model, and entry URLs) use it.
assets.go            The assets service: listing, uploads, folders, references;
                     assets_panel.go (the asset browser and its JSON endpoints),
                     assets_commands.go, and assets_mcp.go use it.
taxonomies.go        The taxonomy service: taxonomies, terms, counts, rename;
                     taxonomies_panel.go, taxonomies_commands.go,
                     taxonomies_mcp.go, and taxonomies_site.go (term pages,
                     SiteTerm, the term view functions) use it.
                     taxonomies_problems.go, taxonomies_globals.go, and
                     taxonomies_revisions.go: its problems, and renames
                     that reach global sets and revisions.
globals.go           Globals in the service layer; globals_panel.go,
                     globals_site.go, globals_commands.go, and globals_mcp.go
                     use them.
revisions.go         Revisions in the service layer; revisions_panel.go,
                     revisions_commands.go, revisions_mcp.go, and
                     revisions_present.go use them.
transfer_commands.go skriveri:export and skriveri:import; transfer_revisions.go
                     carries revisions with --with-revisions.
references.go        What references what (terms, assets, entries, forms) at any
                     depth: a query where every reference field is at the top
                     level, a scan where a blueprint nests one; rewriting terms.
structured_kept.go   The panel's `kept_sets` prop; structured_problems.go: the warning
                     for a set whose type left the blueprint (see Structured content).
structured_site.go   SiteValues: a group, a row, or a block on the public site, and
                     the Inertia props of nested values; entries_site.go,
                     globals_site.go, and taxonomies_site.go offer Group, Rows, and
                     Blocks through it. structured_blocks_site.go: skriveriBlocks.
forms.go             Forms in the service layer (see below); forms_panel.go,
                     forms_commands.go, forms_mcp.go, forms_site.go,
                     forms_site_route.go (the submit route), forms_present.go,
                     and forms_schema.go use it.
forms_field.go       The `form` content field: panel options, Problems, .Form on the
                     site's entries and global sets.
forms_submit.go      SubmitForm: restrictions, honeypot, checks, validation,
                     storing, uploads, connections. forms_submissions.go:
                     submissions, pruning, fake ones. forms_export.go: export.
forms_connector.go   Connectors and the delivery pipeline; forms_connectors.go
                     (the job and settings types), forms_email.go, and
                     forms_webhook.go are the built-in connectors.
forms_files.go       Uploads: forms_files.go checks files, forms_uploads.go
                     keeps them. forms_problems.go, forms_messages.go, and
                     forms_panel_messages.go: its problems and wording.
internal/markdown/   Markdown rendering for the public site, cached.
mcp/                 The MCP server: tools (assets.go: the asset tools;
                     taxonomies.go: the term tools),
                     resources, errors, HTTP handler.
views/               Embedded HTML views (namespace "skriveri"), the form
                     partial and field views among them.
dist/                The control panel's built bundle, committed.
resources/           The control panel's React source, and its Node tooling
                     (package.json, vite.config.ts, tsconfig.json), which
                     builds to dist/.
content/             Entry, Collection, Blueprint, EntryQuery, the
                     built-in field types, and the asset rules (names,
                     paths, types, signatures, AssetError), the actions
                     a call does and ForbiddenError, and Collection.Sites;
                     fieldtypes_compound.go (group, grid, replicator, and
                     CompoundType), walk.go (WalkFields, WalkValues), and
                     path.go (value and definition paths);
                     forms.go, forms_conditions.go, and forms_fieldtypes*.go:
                     Form, Submission, conditions, and the form field types.
storage/             The repository interfaces, Compose, and Copy.
storage/storagetest/ The contract tests both drivers pass.
storage/flatfile/    The flat-file driver and its in-memory index.
storage/database/    The database driver; migrations/ holds its migration.
```

## The service layer

Methods on `*skriveri.CMS` are the one API to content. The control panel's handlers, the console commands, the MCP server, and the public site helpers call them and nothing else, so a rule added there holds everywhere:

- Reading: `Collections`, `Collection`, `Blueprint` (a collection's blueprint; an empty one when its file is missing, which `Problems` reports), `Schema` (JSON Schema of an entry's data), `DefaultQuery` (the collection's sort, or newest first for a dated collection), `Entries`, `CountEntries`, `SearchEntries`, `Entry`, `EntryBySlug`, `LookupEntries` (a collection's entries by ID, at most 100; an ID with no entry in the collection is nil).
- Public reading: `Published` and `PublishedBySlug` return only entries that are published and not dated in the future, by the application's clock.
- Writing: `SaveEntry` checks the slug, status, and date, drops empty values (`content.IsEmpty`: `null`, `""`, and `[]` mean "no value", so a required field rejects them; a group whose values are all empty is empty too, and nested empty values are dropped at every depth, see [Structured content](#structured-content)), and validates and normalises the data with `Blueprint.Validate`. It returns every problem at once as a `*content.ValidationError` naming the collection, entry, and blueprint, and storage errors such as `*storage.SlugTakenError` unchanged. An entry can't move between collections. Creating an entry in a dated collection without a date dates it now, by the application's clock, in UTC; updating never adds a date. A save that changes nothing changes nothing: the flat-file driver compares what each version would write, not the file, so a hand-written file stays byte-identical and `updated_at` stays put, and the database driver compares the values. `ValidateEntry` runs the same checks without saving, and takes problems the caller found itself while reading its input (a date the MCP server or the panel could not parse), listing them among the attribute problems; so a caller that can't build the whole entry still reports everything wrong with it in one `*content.ValidationError`. `DeleteEntry`, and `CreateCollection`, which never overwrites (`ErrExists`) and takes the collection's route, checked as a collection file's is (`skriveri:make:collection --route`).
- Assets: `AssetsAvailable`, `Assets` (a folder's folders and files, hiding dot-names), `Asset`, `LookupAssets` (at most 100 paths; unknown or invalid ones are nil), `StoreAsset` and `StoreAssets`, `CreateAssetFolder`, `DeleteAsset`, `DeleteAssetFolder` (only when empty, dot-files aside), `AssetReferences` (the entries whose fields name a path), and `AssetURL`. Every path is checked with `content.CheckAssetPath` (relative, no `.`, `..`, or dot-prefixed segment, no backslash) and every name with `content.CheckAssetName` (one segment, no leading dot) before the disk is touched; refusals are `*content.AssetError` values with a code (`asset_path_invalid`, `asset_not_found`, `asset_type_not_allowed`, `asset_too_large`, `folder_not_empty`, `assets_unavailable`), the field, the path, and for types the allowed extensions. `StoreAssets` checks every file first (an allowed extension, the size limit, content that matches its extension by magic bytes for images, PDF, audio, and video) and stores none when any fails (`*content.AssetUploadError`). Names are made safe (lowercase, accents folded, spaces to hyphens) and never overwrite: a taken name, file or folder, gets `-2`, `-3`, and so on, chosen under a mutex on the `CMS`.
- Globals: `Globals`, `Global`, `GlobalSchema`, `SaveGlobal`, `UpdateGlobal`, `ValidateGlobal`, and `CreateGlobal`; see [Globals](#globals).
- Revisions: `Revisions`, `Revision`, `DiffRevision`, `RestoreRevision`, `DeletedEntries`, `PruneRevisions`, and `RevisionStore`, with `WithRevisionMessage` and `WithRevisionAuthor` for the context; see [Revisions](#revisions).
- Forms: `Forms`, `Form`, `SaveForm`, `DeleteForm`, `SubmitForm`, `ValidateSubmission`, `Submissions`, `MarkSubmission`, `PruneSubmissions`, `ExportSubmissions`, and the rest; see [Forms](#forms).
- Extensions: `Extend`, `Extensions`, `Authorize`, and `Can`; see [extensions.md](extensions.md).
- `Problems`, `Store`, `FieldTypes`, `Close`, `MCPService`, `EntryURL`, `Markdown`.

**Authorization.** A call acts for the actor in its context (`WithActor`, `ActorFrom`): the panel puts the `Config.User` user there, and extensions add what else they need (Pro: the user's roles, or the MCP role). The core never interprets the actor. Each method names what it is about to do as an `Ability` and asks the installed `Authorizer`s first: `Collections` leaves out collections the context can't view; `Collection`, `Blueprint`, `Entries`, `CountEntries` (and so `SearchEntries`), `EntryBySlug`, `Entry`, and `LookupEntries` ask `view`; `SaveEntry` and `ValidateEntry` ask `create` for a new entry or `edit` for an existing one, and also `publish` when the entry is published before or after the save (a new entry without a status counts as published, as storage stores it), before validation; `DeleteEntry` asks `delete`; `CreateCollection`, `CreateGlobal`, and `CreateTaxonomy` ask `create` on their kind; `Globals` leaves out the global sets the context can't view, `Global` and `GlobalSchema` ask `view` on the set, and `SaveGlobal`, `UpdateGlobal`, and `ValidateGlobal` `edit`. The asset methods ask `view`, `upload` (and `manage` asset folders to upload into a folder that doesn't exist), `delete`, or `manage` asset folders. `Problems` returns nothing to a context that may not `view problems`. A refusal is the `Authorizer`'s error, normally a `*content.ForbiddenError` (aliased `skriveri.ForbiddenError`) with the code `forbidden`, what is missing in the extension's words, and the collection and action. With no `Authorizer` installed, every call is allowed, and the panel sends no `can` prop.

**References.** Where an entry, a global set's values, or a term's data points at a term, an asset, an entry, or a form, `references.go` finds it by field type, at the top level or inside a group, grid, or replicator at any depth. A taxonomy's own blueprint may hold `terms`, `form`, and `assets` fields, so a term can hold references like an entry. Global sets' values and terms are read through `holders` (always walked: they are small, and few). Renaming or deleting a term, counting a term's entries, `AssetReferences`, and the problems that report a missing form all use it.

- **Query or scan.** A collection whose reference fields are all at the top level is searched with the repository's own queries, one `contains` condition per field, which the database driver answers in SQL. A collection whose blueprint nests the reference type cannot be queried, because compound values are not queryable, so its entries are scanned: every entry of every site and status, 200 at a time ordered by ID, each walked with `content.WalkValues`. Each page starts after the last ID of the one before (an `id > last` condition), so an entry saved or deleted while a scan runs never makes it skip another. The scan is exact and linear in the collection's entries and the size of their compound values; it holds one page at a time, and a result holds only the entries that match.
- **Counting.** A term's usage is the number of entries that hold it anywhere. The counts of a terms listing count an entry once for each terms field, by definition path, that holds the slug: a grid of ten rows that each hold `go` is one use of `go`, as are the image sets of a replicator that all hold it. `AssetReferences` likewise gives one reference for each assets field of an entry, global set, or term, with a `Kind` (`entry`, `global`, `term`), and `Field` is the field's definition path (`blocks.image.photo`).
- **Rewriting.** `RenameTerm` and `DeleteTerm` change the term in every terms field of the taxonomy that holds it, at the top level and inside compound fields, in entries, in global sets (which are always walked: they are a small document for each site), and in the stored data of terms whose taxonomy's blueprint has such a field. A compound field that changed is normalised again (leniently, as stored data is read), so an emptied row leaves no trace. Stored term data is moved with the term. Every entry, set, and term is read again just before it is rewritten, and the rewrite is applied to that fresh copy, so an edit saved since the entries were found is kept; one that no longer holds the term, or no longer exists, is skipped.
- **Cost.** Term-count listings on a collection that nests a terms field scan it on every call; there is no cache across requests. A public term page reads such a collection once, whole (`publishedAll`), however many pages it has, and a view's `skriveriTerm` calls share one count per render. `Problems` reads each entry of a collection that has a `form` field, at any depth, and every global set and term whose blueprint has one, to find forms that no longer exist. An indexed table of references is future work.

`SearchEntries` matches the title or slug ignoring case. It sets the query's `Search` and hands the query to the store, which filters, counts, and pages, so the panel, the MCP server, and the console see the same results.

Every method takes a context. With the database driver the context must carry the application (a request's, command's, job's, or test client's), because the driver queries the database the context carries; the flat-file driver ignores it.

Console commands (`skriveri:collections`, `entries`, `entry`, `schema`, `doctor`, `make:collection`, `export`, `import`, `mcp`, `assets`, `asset:add`, `asset:delete`, `taxonomies`, `terms`, `make:taxonomy`, `term:rename`, `globals`, `global`, `global:set`, `make:global`, `revisions`, `revision`, `revision:restore`, `revisions:prune`, `forms`, `form`, `form:fieldtypes`, `make:form`, `form:delete`, `form:submit`, `submissions`, `submission`, `submission:delete`, `submission:spam`, `submissions:export`, `submissions:prune`, `submissions:fake`) print tables, and stable JSON with `--json`, in the control panel contract's shapes. `skriveri:entry` takes an entry's ID, or a collection and a slug. With `--json`, an error is JSON too, `{"error": {"code", "message", ...}}` on standard output, with a non-zero exit (2 for wrong arguments, 1 otherwise). An unknown collection's error lists the collections there are.

## Configuration and the store's lifecycle

- `Register` reads every `SKRIVERI_*` setting, and fails the application's start for what it can check without opening anything: an unknown `SKRIVERI_DRIVER`, a `SKRIVERI_DB_CONNECTION` that names no connection in `config.Database.Connections`, an empty content path, a content path that is a file, an invalid field type in `Config.FieldTypes`, MCP settings such as a missing or short token, and two extensions that each take a hook only one may (`SiteScoper`, `GlobalPlacer`, `PublicRouter`). Each call builds a fresh field type registry and assigns its settings and lists, so `Register` stays repeatable.
- **Driver selection.** `SKRIVERI_DRIVER` is `flatfile` (the default) or `database`. With `flatfile`, the store is `flatfile.Open(SKRIVERI_CONTENT_PATH)`. With `database`, it is `database.NewStore(flatfile.Open(path, flatfile.WithoutEntries()), database.WithFieldTypes(...), database.WithConnection(SKRIVERI_DB_CONNECTION))`: collections and blueprints from the files, entries from the database. `Config.Store` overrides both; Skriveri never closes a store it was given.
- **Migrations are always registered.** `Register` calls `app.Migrations(migrations.All...)` with either driver. Migrations only run when someone runs `migrate` (or a test uses `laraveltest.RefreshDatabase`), so an application with only flat files and no database is unaffected; one with a database gets an empty `skriveri_entries` table, and can switch to the database driver, and fill it with `skriveri:import`, without a code change.
- The store opens lazily, on the first call that reads content, under a mutex, so it opens once per `CMS` value however many goroutines ask, and an application that never reads content (most tests) opens no watcher. A failed open is returned with the path and setting to fix, and the next call tries again. Opening the database store touches no database: each query uses the context's.
- Laravel Go gives packages no shutdown hook of their own, and `App.Close` closes only the framework's resources. Skriveri registers a tick, `skriveri:close-store`, with `RunOnShutdown` and an interval so long it never runs otherwise, so the watcher closes when a server, queue worker, or long-running command stops. Closing needs no context, so it is the same for both drivers. One-off commands don't run ticks and simply exit. Code that builds an application by hand, as tests do, calls `(*CMS).Close`.
- `Problems` lists files the store could not read (with the database driver, only collection and blueprint files: entry files are not read), collections and global sets whose blueprint is missing, global values that break their blueprint (kind `invalid`), what the installed `ProblemReporter` extensions report (after the core's own), a store that cannot open, and with the database driver a database Skriveri cannot use, found by counting one collection's entries, with a hint to run `migrate`, and an assets disk that is missing from `config.Storage`, has no public URLs, or can't be listed (kind `unreadable`, path `storage disk <name>, directory <path>`). Each problem has a kind: `unreadable` (the file was skipped and is not on the site), `invalid` (the file was loaded and is still shown, but has values its blueprint doesn't allow), `warning` (nothing is lost, but a developer should look: a replicator set whose type is no longer in the blueprint, in an entry, global set, or term; `skriveri:doctor` does not fail on warnings alone), or `missing` (the content directory does not exist, so there is no content; the message names the path and says to run from the application's directory or set `APP_BASE_PATH` or `SKRIVERI_CONTENT_PATH`). `skriveri:mcp` also writes that as a one-line warning on standard error when it starts. Paths inside the application's base path are relative to it. The dashboard, `skriveri:doctor`, and the `content_problems` tool all show them.

## The control panel

The panel is an Inertia application of its own, separate from any Inertia frontend the host application has:

- Its routes join the application's `web` group under `SKRIVERI_CP_PATH` (`/cp` by default), so they get sessions, encrypted cookies, and CSRF protection.
- The route group adds its own `inertia.Middleware` with the root view `skriveri::cp` and the root element id `skriveri`. When the application has Inertia middleware too, the panel's runs inside it and replaces its root view and shared props for the panel's routes only.
- The React source in `resources/js` builds with Vite, run from `resources/`, to `dist/app.js` and `dist/style.css`. `dist/` is committed and embedded, and Laravel serves it at `/vendor/skriveri/`.
- **Assets.** `GET {cp}/assets` is an Inertia page; the browser's other calls are JSON endpoints in a `Router.JSON()` group (browse, lookup, references, upload, delete, and folders), so even the framework's own refusals (`413`, `419`, `401`, `403`) answer JSON. Uploads are multipart (`files[]`), limited per route with `web.Limits`. They need the CSRF token like any other write: the panel's root view carries it in `<meta name="csrf-token">`, and fetch calls send it as `X-CSRF-TOKEN`. Errors are `{message, code, errors?}`, worded for people (`panel_messages.go`).
- **Resilience.** The shared props never fail: when the collections can't be read (the store can't open, say), `nav` is empty. The dashboard then lists the open error, or a database that isn't migrated, among its problems, with counts of zero, so the panel explains what to fix instead of answering `500`. The collection and entry pages redirect there, with an error flash, when the content can't be read.

Consequences to keep in mind:

- **Asset version.** The panel leaves `inertia.Middleware.Version` unset, so it reports the application's own Vite manifest hash. An application's Inertia middleware checks each visit's version before the panel's runs, so the two must agree; a different panel version would turn every panel navigation into a full page load. Asset URLs carry a content hash, so browsers still fetch a new bundle after an upgrade.
- **Sign-in.** A gate middleware runs first on the panel's route group, so it covers every panel route, and before the panel's Inertia work. `Config.Authorize` decides who may use the panel. When it is nil, the panel is open in the `local` environment (`config.App.Env`) and answers `403` in every other, like Laravel's first-party dashboards. When it is set, a guest fails with `auth.ErrUnauthenticated` (a redirect to the route named `login`, or a `401` without one, exactly as `auth.Authenticate` answers), and a signed-in user for whom `Authorize` returns false gets a `403`; an error from it fails the request. The gate checks for a guest with `auth.ID` rather than adding `auth.Authenticate`, which panics in an application without `auth.Session`. A refused Inertia visit answers `409` with `X-Inertia-Location`, so the browser reloads the page in full and shows the login or error page rather than the panel's client trying to render one of the application's pages. Panel pages receive a `user` prop: without `Config.User`, the signed-in user's `id` (from `auth.ID`), since the framework has no generic way to read a name or email from an application's user type; with it, the `id`, `name`, and `email` it returns. With an `Authorizer` installed, a `can` prop says what the user may do, and the panel hides what they can't. After `Authorize`, the gate calls `Config.User` (an error fails the request) and puts the user in the request's context as the actor. A `*content.ForbiddenError` from the service layer answers `403`: the `Forbidden` Inertia page, or `{message, code: "forbidden", permission}` for JSON clients. The assets under `/vendor/skriveri/` stay public.
- **Pages.** The routes, pages, and props are fixed by [control-panel-contract.md](control-panel-contract.md). Saves take a JSON body, decoded with exact numbers so integer fields keep their value (the browser itself holds integers exactly only up to 2^53). The routes that save content (entries, global sets, terms) take request limits sized for a full list of 500 sets (`panelContentLimits` in `panel.go`: 30000 JSON members and elements, 8 MiB), since the framework counts every member and element, and its default of 1000 refused a page of about 170 sets. A failed save redirects back with errors keyed `slug`, `status`, `date`, or `data.<field>` in the session, as the framework's validation does, but without flashing the submitted input as old input: Inertia keeps the form's state itself, and an entry's body can exceed what a cookie session holds. Messages are worded for people from the failed rule and the field's config (`panel_messages.go`, using `content.FieldError`'s `Params`); the MCP server, the console, and the Go API keep the precise messages. JSON clients get a `422`. Successful saves and deletes flash a `success` message with `inertia.Flash`. A relationship field searches its target collection through two JSON endpoints, `entries/search` and `entries/lookup`, built on `SearchEntries` and `LookupEntries`; the edit page sends only the entries a field already links to, so a collection of any size can be linked to.

## Content model

- **Collection**: a named set of entries (`blog`, `pages`), with a route pattern, a default sort, and a blueprint.
- **Blueprint**: the fields an entry has, defined in YAML under the application's `content/blueprints/`.
- **Entry**: an id (ULID), collection, slug, status, date, and a map of field values.
- **Field type**: validates, stores, and presents one kind of value: text, textarea, markdown, email, toggle, select, date, integer, slug, entries (relationship), assets (paths), terms (term slugs), and form (a form's handle); and the compound types group, grid, and replicator, whose values hold other fields' values (see [Structured content](#structured-content)). Applications add more through `Config.FieldTypes`.
- **Taxonomy** and **term**: see [Taxonomies](#taxonomies).

### Structured content

Three field types nest other fields, in entries, global sets, and terms alike:

| Type | Defined with | Value | Config |
| --- | --- | --- | --- |
| `group` | `fields` | A map of its fields' values: an address, an SEO block. | none |
| `grid` | `fields` | A list of rows, each a map of the same fields' values: a cast list, opening hours. | `min_rows`, `max_rows` |
| `replicator` | `sets` | A list of sets, each a map tagged with its set's handle under `type`: a page of text, image, and quote blocks. | `max_sets` |

Their children can be any registered field type, compound ones included. A replicator's set is `{handle, display, instructions, fields}`. There is no rich-text editor: text between blocks is a `markdown` set. The form builder's own `group` layout field is a different thing, from another registry (see [forms.md](forms.md)).

A blueprint defines them as lists, so order is the file's order (`content.Field.Fields` and `Field.Sets`, a `[]content.FieldSet`):

```yaml
title: Page
fields:
  - handle: title
    type: text
    required: true
  - handle: address
    type: group
    display: Address
    fields:
      - {handle: street, type: text}
      - {handle: city, type: text, required: true}
  - handle: cast
    type: grid
    config: {min_rows: 0, max_rows: 20}
    fields:
      - {handle: actor, type: text, required: true}
      - {handle: character, type: text}
  - handle: blocks
    type: replicator
    config: {max_sets: 50}
    sets:
      - handle: text
        display: Text
        fields:
          - {handle: body, type: markdown, required: true}
      - handle: image
        display: Image
        fields:
          - {handle: photo, type: assets, config: {max_items: 1}}
          - {handle: caption, type: text}
      - handle: signup
        display: Sign-up form
        fields:
          - {handle: form, type: form}
```

and an entry's front matter holds the values:

```yaml
title: The show
address:
  street: 123 Main Street
  city: Oslo
cast:
  - actor: Mark Hamill
    character: Luke Skywalker
blocks:
  - type: text
    body: |
      Let's talk about the show.
  - type: image
    photo: [night-manager.jpg]
    caption: The Night Manager
  - type: signup
    enabled: false
    form: newsletter
```

`enabled: false` hides a set from the public site without deleting it; it is left out when true. `type` and `enabled` are reserved handles inside a set, so no field of a set may have them. A Markdown field named `content` inside a compound field is an ordinary field: only the top-level one is a flat file's body.

**The canonical form.** `Blueprint.Validate` (and so `SaveEntry`, `SaveGlobal`, and `SaveTerm`) normalises every child with its own type and returns:

- a group as a `map[string]any` of its fields' non-empty values, never nil;
- a grid as an `[]any` of rows, each a `map[string]any`; a row left empty is dropped, before its fields' `required` rules apply, as is a group inside a compound value that is not required and holds nothing (a required one is refused as a whole);
- a replicator as an `[]any` of sets, each a `map[string]any` with `type`, `enabled: false` only when the set is hidden, and the set's non-empty values; a set is never dropped for being empty, because its `type` is a value. A set whose `type` names no set of the field is refused (`set_type`) unless the stored version already holds it unchanged: see below.

Empty values are left out at every depth, as the service layer leaves them out at the top: `IsEmpty` counts a group whose values are all empty, and a list of only empty rows, as empty, so a required compound field rejects them. A grid's `min_rows` applies once the grid has a row that is not empty; an empty grid is no value, refused only when the field is required. Input may come as any map with string keys, as `[]any` or `[]map[string]any`, and with leaf values in any form their type accepts; a key the field does not define is an error, not dropped silently.

**Sets whose type left the blueprint.** When a developer removes or renames a set, stored entries keep sets of the old type. Refusing every save until an editor deletes them would make a blueprint mistake cost content, so `SaveEntry`, `SaveGlobal`, and `SaveTerm` call `Blueprint.ValidateKeeping(types, data, held)` with `held`, the sets of an unknown type the stored entry, global set (its own values and those it inherits), or term holds (`content.HeldSetsOf`, from `content.UnknownSets`). A set whose `type` is a non-empty string naming no set of its field is **kept exactly as stored**, in its position, with its keys and values untouched (the stored copy is returned, not the incoming one, so a number or date in another form changes nothing), when `held` has a set of the same type in the same field (the same definition path, any row) that is equal to it by `content.SameData`, which compares numbers and times in plain form, so a set that went through JSON still matches. Anything else with an unknown `type` is refused with `set_type` as before: a set in a new entry (so creating an entry with an unknown type is refused), a new set, a changed one, a typo. That comparison is the safeguard against an editor or an agent introducing a typo. A set with a missing, empty, or non-string `type` is never kept, whatever is stored. The registry carries the stored sets to a compound type's `NormalizeWith` (a view of `FieldTypes` that reads through to the real one), so `CompoundType` has no new method and a type of your own that builds on `NormalizeCompound` gets this for free; there is no global state. A kept set is never rendered on the public site (it logs the same mismatch it logs for any set the field does not have), and it counts for `max_sets`. `Problems` reports each as a `warning` (`ProblemWarning`; `skriveri:doctor` prints it and exits 0 if there is nothing else), naming the entry, the value path, and the type, with both drivers: it reads each entry of a collection whose blueprint has a replicator, and every global set and term whose blueprint has one. The panel's edit pages carry `kept_sets` so a client can show each read-only (see the contract). `RestoreRevision` prunes the revision's snapshot with `content.PruneDataKeeping`, which keeps a set of an unknown type only when the current version still holds it unchanged, and drops the rest, listing them in `Dropped`.

**Keys a field no longer defines** (in a group, a grid's row, or a known set) are treated as the top-level keys of an entry are: a save refuses them (`unknown`, naming the fields that exist), and restoring a revision drops them and lists them. They are not kept: only a whole set of an unknown type is, because its keys cannot be checked against anything.

**What `Blueprint.Check` refuses**, each problem naming the field by its definition path: `fields` on a type that takes none, or `sets` on anything but a replicator; a group or grid without fields; a replicator without sets, or a set without fields; a field with both `fields` and `sets`; duplicate or invalid child or set handles; `type` or `enabled` as a field handle in a set; an all-digit child or set handle (a digit segment in a path is always a position); config that is out of range (`min_rows` above `max_rows`, a limit above 500, a limit that is not a whole number); and compound fields nested deeper than 4, where a compound field at the top is at depth 1. `Blueprint.JSONSchema` is the contract for agents: a group is an object, a grid an array of objects, and a replicator an array whose items are `oneOf` the set schemas, each with `type` as a `const`; see [agents.md](agents.md#structured-content).

**Paths.** A value is named by a *value path*, whose segments are field handles with a list item's position (from 0) after a grid or replicator: `address.city`, `cast.0.actor`, `blocks.2.caption`. A field's definition is named by a *definition path*, with a set's handle after a replicator and nothing for a grid's rows: `address.city`, `cast.actor`, `blocks.image.caption`. Handles never contain a dot, and child and set handles are never all digits, so a segment of digits is always a position and a path is read without its blueprint. `content.DefinitionPath` maps a value path to its definition path (reading each set's `type` from the data); `Blueprint.FieldAt` and `SetAt` find a definition; `Entry.ValueAt` and `content.ValueAt` find a value; `JoinPath`, `SplitPath`, `PathHandle`, `PathParent`, `PathBase`, and `PathIndex` take paths apart. `FieldError.Field` is a value path, and the walkers below give both paths for each node.

**One traversal.** `content.WalkFields` visits every field definition at every depth, a compound field before its children; `content.WalkValues` visits every non-nil value in data, with its field, definition path, value path, the set it is in, and the compound fields above it, and may replace a value (it returns data itself when nothing changed, and otherwise a copy that shares every untouched map and list with the original). `FindValues` collects the values whose field matches, `ValueNode.Disabled` marks a value inside a disabled set (the public site's term pages and counts skip those; the panel, problems, and renaming or deleting terms do not), `PruneData` leaves out what the fields no longer define, and `NestsType` says whether a type sits inside a compound field. The reference code (terms, assets, forms), the panel's options and its nested dates, and the revisions' presentation use them. The revision diff (`content.DiffFields`) and the public site (`SiteValues` and the Inertia props, in `structured_site.go`) follow the definitions with walks of their own. `WalkValues` never panics on stored data of the wrong kind: a value of the wrong kind is visited and not walked into.

**A compound type of your own.** The three built-in types are implementations of `content.CompoundType`, a `FieldType` with `Shape()` (`ShapeGroup`, `ShapeGrid`, or `ShapeReplicator`), `NormalizeWith(types, field, value)`, and `SchemaWith(types, field)`, which reach the registry that a plain `Normalize` cannot. `Blueprint.Check`, `Validate`, `JSONSchema`, the walkers, the drivers, and the diff use only that interface, so a type an application registers works everywhere a built-in one does, and both drivers store it, because every compound value has one of the three shapes. See [extensions.md](extensions.md#a-field-type-with-fields-of-its-own).

**Diffs.** `content.DiffFields` compares two versions by blueprint: a changed compound field carries `FieldChange.Children`, with value paths: a group's fields, and a list's rows or sets compared **by content**, since they have no ids. A longest common subsequence of equal items (equal in every key and value, as their JSON encodes them) is what stayed; of the rest, an equal item that sits elsewhere is `moved`, then left-over items of the same set type (any row, for a grid) pair in order as `changed` with the changes of their fields, and the rest are `added` or `removed`. Each item change carries `FieldChange.Item`, its old and new positions (`-1` where the version has none). The result is deterministic, listed in the order of the newer list with removals after the run they belong to, and bounded: the table is O(n·m) for lists of at most 500 items, with a guard (`maxDiffCells`, as for lines) that falls back to the common start and end. Removing block 2 of 10 is one removed item.

## Storage

Everything reads and writes content through repository interfaces, never files or SQL directly:

```go
type EntryRepository interface {
    Find(ctx context.Context, id string) (*Entry, error)
    FindBySlug(ctx context.Context, collection, slug string) (*Entry, error)
    Query(ctx context.Context, q EntryQuery) ([]*Entry, error)
    Count(ctx context.Context, q EntryQuery) (int, error)
    Save(ctx context.Context, e *Entry) error
    Delete(ctx context.Context, id string) error
}
```

- `EntryQuery` is a small, closed set of operations (where, where-in, contains, comparisons, order, limit, offset, status, and search) that both drivers support exactly. No raw SQL. `Search` is one phrase, trimmed and lowercased with `strings.ToLower`, matched as a substring of the string values of `SearchFields` (the slug and `title` by default); lists, numbers, and times never match. A search field that is a compound field is searched inside, at every depth, by the same rule (`content.SearchTexts`, built on `WalkValues`): nested text, textarea, markdown, slug, single select, and form values match, nested lists (terms, entries, assets, a multiple select), numbers, toggles, and dates do not, nor do a set's `type` and `enabled` or keys the blueprint does not define. Text inside a set hidden from the site (`enabled: false`, at any depth below it) matches only when the query sets `SearchHidden` (`WithSearchHidden(true)`): editors' searches (the panel, the console, MCP) should set it; the public site's must not, and the default leaves it off, so a query that forgets it hides text rather than revealing it. Looking inside needs the blueprint, so the reference evaluator is `EntryQuery.ApplyWith` (and `MatchWith`), given the field types and the collection's blueprint; `Apply` and `Match`, which have none, search top-level strings only. `EntryQuery.ApplyWith` is the reference evaluator: the contract suite's query matrix runs every operator over every kind of stored value, odd ones included, and compares each driver's `Query` and `Count` with it.
- **Flat-file driver**: Markdown files with YAML front matter. An in-memory index is built when the store opens and kept fresh by watching the directory, so a `git pull` shows up without a restart. Opening never creates the root directory: a missing root is an empty store, reported as `missing`, so an application started from the wrong directory says so instead of quietly creating an empty `content/` there. The first save creates the directories it needs. While the root is missing the watcher watches the nearest directory above it, and starts watching the root once it appears, whoever creates it; if the root is removed, the store empties and waits for it again. A file without an `id` or timestamps gets them written back in exactly the canonical form a save writes; that form wins over keeping the front matter's comments and key order.
- **Database driver**: one `skriveri_entries` table with the common columns and a JSON column for field values, so editing a blueprint needs no migration. SQLite, PostgreSQL, MySQL 8, and MariaDB 10.11+ are tested. Text columns compare byte-wise (`C` on PostgreSQL, `utf8mb4_0900_bin` on MySQL, `utf8mb4_nopad_bin` on MariaDB), as Go does.
  - **Queries run in SQL.** Conditions and orders on attributes, and on data fields of the built-in field types and keys the blueprint doesn't define, translate to each database's JSON functions; then ordering, limit, offset, and `Count` run in SQL and only the page is read. Numbers compare as numbers within ±2^53; lists match `contains`, `eq`, and `in` element by element; dates compare as Skriveri writes them (`YYYY-MM-DDTHH:MM:SSZ`, which sorts as time). Comparisons across kinds, and orders over mixed kinds, follow the evaluator's rules.
  - **Search** uses a `search` column, maintained on save, holding each top-level string of `data` lowercased in Go; SQL tests it byte-wise (`instr`, `strpos`, or `instr` on binary), so case folding is Go's on every database and `%` and `_` are plain characters. A migration adds the column and fills it for existing entries. For each compound field the column holds, under the field's handle, the strings `content.SearchTexts` finds in the value as the driver reads it back (normalised through the blueprint), lowercased and joined with U+001F; under `<handle>:hidden` those in hidden sets; and under `<handle>:fp` a fingerprint of the field's definition (types, configs, and sets at every depth, not labels). A search inside a compound field runs in SQL only when every row the query covers has the current fingerprint (checked by the same probe as canonical values), the field and everything in it are built-in types, and the text does not contain U+001F (which could span two strings); otherwise it runs in memory with the evaluator. So rows indexed before this version, or before their blueprint changed the field, are answered correctly, only slower, until they are saved again (an unchanged save rewrites just the column) or `(*database.Entries).Reindex` rebuilds them.
  - **The in-memory fallback.** SQL is exact only on values in the form Skriveri writes them. Before a query on data fields, one probe query looks for an entry it could select whose fields aren't in that form (a fractional number in an integer field, a date in another form, a list with a non-string item, a number beyond ±2^53, and so on, typically after a blueprint change or a hand edit). If it finds one, that query loads the rows the rest of its SQL selects and finishes in memory with the evaluator. So do queries on a field type the application registered, queries comparing a field with a value of another kind (a time with a text field), and orders by a list field. A test observer (`WithPlanObserver`) checks which path a query took.
- **Compound values** are stored by both drivers in the canonical form of [Structured content](#structured-content), at every depth, for entries, global set values, and terms. A driver needs to know nothing of a compound type beyond its registry entry: the value is a map, or a list of maps.
  - **Flat files** write each nested key in the blueprint's order: a group's and a row's fields in the field's order, a set's `type`, then `enabled` (only when false), then its fields in the set's order; keys the blueprint does not define come after, sorted. Lists are block style (an empty list is `[]`, an empty map `{}`). Nested dates and numbers are written as top-level ones are: a date at midnight UTC as `YYYY-MM-DD`, any other as RFC 3339 in UTC, and a string that would read back as another kind (`"yes"`, `"123"`, `"2024-05-01"`) is quoted. The entry above is written as:

    ```markdown
    ---
    id: 01HZY3N7Q8V9W0X1Y2Z3A4B5C6
    status: published
    created_at: 2024-06-01T12:00:00Z
    updated_at: 2024-06-01T12:00:00Z
    title: The show
    address:
      street: 123 Main Street
      city: Oslo
    cast:
      - actor: Mark Hamill
        character: Luke Skywalker
    blocks:
      - type: text
        body: Let's talk about the show.
      - type: image
        photo:
          - night-manager.jpg
        caption: The Night Manager
      - type: signup
        enabled: false
        form: newsletter
    ---
    ```

  - **Database.** The values are in the JSON `data` column. Every time at any depth is written in UTC to the second (lists of objects as a Go caller gives them, `[]map[string]any`, included), and object keys are sorted, so equal values are the same bytes whatever form they arrive in. A save compares what is stored with what it would store, so one that changes nothing writes nothing. A value saved in another form (a nested date as text) and then in its canonical form counts as a change for the database driver, which compares what it stores; the flat-file driver compares the entry as its index holds it, normalised, and does not. The service always saves canonical values, so this only shows to a caller that gives a store values of its own.
  - **Reading.** Both drivers pass each compound value through the field type registry when they read it, so a nested date is a `time.Time` from either, and an application's own compound type is normalised too. A value its type refuses is normalised leaf by leaf (`FieldTypes.NormalizeStored`): what the blueprint still accepts comes back in canonical form, so both drivers return the same Go types, and only what fails, such as a grid holding an object, a key the fields no longer define, or text where a number belongs, is kept exactly as decoded: the entry still loads, reads, and queries, and saving it as read changes nothing. A set whose `type` is a string no set has is kept as decoded and is no error here (see [Sets whose type left the blueprint](#sets-whose-type-left-the-blueprint)). With flat files, `Problems` lists the file as `invalid` and names the path of each failing value (`field "blocks.1.seats": must be a whole number`); with the database driver nothing reports it, because `Problems` does not read entry rows. The public site logs a warning and leaves out what it cannot read.
  - **Queries.** A condition or order on a compound field, and `CountItems` of one, is planned in memory: the query's other conditions run in SQL, and the rows they select are loaded and finished with the reference evaluator, as for a field of an application's own type. A search over a compound field reads the `search` column in SQL (see Search above), falling back to memory as described there. Queries that touch no compound field run in SQL as before.
  - **Copy.** `storage.Copy` and so `skriveri:export` and `skriveri:import` carry compound values: a copy from flat files to the database and back writes the same files byte for byte, and a file written by hand comes back in canonical form.
- `storage.Compose` joins a configuration store (flat files with `WithoutEntries`) with any entry repository; the database driver's `NewStore` is built on it.
- One contract test suite (`storage/storagetest`) runs against both drivers, and the database driver's tests include a file to database to file round trip.
- `storage.Copy` copies blueprints, collections, taxonomies, global set definitions and values, stored terms, and entries between any two stores, keeping IDs, slugs, statuses, dates, data, and `created_at`; `updated_at` becomes the time of the copy. `skriveri:export` copies the active store into a flat-file directory; `skriveri:import` copies a flat-file directory into the active store, after a plan that counts created, updated, and unchanged entries (`--dry-run` stops there) and refuses, changing nothing, when an entry's slug is taken by an entry the source doesn't have. When either side is the active content directory, its collection, blueprint, taxonomy, and global set files are left as they are written. Both report the taxonomies, stored terms, and global sets with values they copied (`taxonomies`, `terms`, `globals` in `--json`).

## Globals

A global set holds site-wide values edited in one place, such as the site's name, its footer, or its social links.

- **Definition (configuration, always a file).** `content/globals/<handle>.yaml` holds the set's `title` and `blueprint`. The blueprint defaults to the set's own handle, so the `site` set uses `content/blueprints/site.yaml`, exactly as a collection's does; one blueprint per set, with the same field types and validation as entries. `storage.GlobalSetRepository` reads and writes definitions.
- **Values (content, switchable).** `storage.GlobalRepository` (`Find`, `All`, `Save`) holds them. A set with no values reads as empty data, never as an error; an undefined set is `storage.ErrNotFound` (kind `global set`). The repository checks only that the keys are handles; the service validates with the blueprint. The flat-file driver writes `content/globals/<handle>/values.yaml`: plain YAML, keys in blueprint order and then any others sorted, Markdown as a block string, and no timestamps (`UpdatedAt` is the file's modification time, which a save sets). A save that changes nothing writes nothing, and saving no values for a set that has none creates no file. Values for a set that isn't defined, and values that aren't a YAML mapping, are problems of kind `unreadable`. The database driver keeps one row per set in `skriveri_globals` (`handle` primary key, byte-wise collation; `data` JSON; `updated_at`), added by its own migration. `storage.Compose` takes the values from the configuration store unless `storage.WithGlobals` gives a repository, as the database driver's `NewStore` does.
- **Service.** `SaveGlobal` replaces every value and validates them as `SaveEntry` validates data: empty values are dropped, and every problem is returned at once as a `*content.ValidationError` whose `Global` names the set. `UpdateGlobal` changes only the fields it is given (nil clears one), which the console's `skriveri:global:set` and the MCP tool `update_global` use. `CreateGlobal` writes a definition and its blueprint and never overwrites.
- **Panel.** A "Globals" section in the sidebar lists the sets the user may view; `GET {cp}/globals/{global}` is a page per set with the entry editor's field components, and `PUT` saves every value. Without `edit` the page is read-only. The `can` prop has `globals`. See [control-panel-contract.md](control-panel-contract.md#globals).
- **Site.** `skriveriGlobal "site"` returns a `*SiteGlobal` with `Get`, `Has`, `HTML` (Markdown rendered and cached by set, field, and update time), `Assets`, `Asset`, and `Related`. Each render reads a set once however often a template asks for it; the flat-file driver serves it from its index and the database driver reads one row. See [rendering.md](rendering.md#globals).
- **Copying.** `storage.Copy` copies definitions and values; `skriveri:export` and `skriveri:import` report how many sets had values.

## Revisions

A revision is an immutable snapshot of an entry or a global set's values, taken when it changes, so a person or an agent can see what changed, who changed it and why, and bring an earlier version back.

- **Opt-in, per collection and global set.** `revisions: true` in `collections/<handle>.yaml` or `globals/<handle>.yaml` turns them on; `revisions_keep: N` keeps the newest N of each entry or set (50 unless set; 0 keeps all). Turning them on is configuration, so it lives in the files, whichever driver stores content.
- **What a revision holds** (`content.Revision`): an ID (a ULID, so revisions sort in the order they were taken), the subject (`entry` with its collection and entry ID, or `global` with the set's handle), the action (`created`, `updated`, `published`, `unpublished`, `restored`, or `deleted`), `created_at` (UTC, to the second), `actor_id` and `actor_name`, an optional message, and the snapshot: an entry's slug, status, date, and `created_at`, and the data in plain form (`content.PlainData`: times as RFC 3339 text, whole numbers as integers, so a snapshot reads the same from YAML and JSON).
- **Recording.** `SaveEntry`, `DeleteEntry`, `SaveGlobal`, and `UpdateGlobal` record a revision after the store write succeeds, when the subject's revisions are on. A save that changes nothing (the same slug, status, date, and data) records nothing. The author comes from `WithRevisionAuthor` (the console commands use `console`, the MCP server `MCP`), or else the context's actor (the panel's user: their name, or email, or ID; without `Config.User`, the signed-in user's ID); the message from `WithRevisionMessage`, so no method signature changed. Pruning to `revisions_keep` follows each recording.
- **A recording failure does not fail the change.** The content is already saved when the revision is written, and failing the save then would report a change as failed that did happen, inviting a retry that changes nothing. So the failure is logged (`slog`, at error level), kept (the last ten) and listed by `Problems` with the subject named, and the save succeeds. The history then has a gap, which the problem says. The alternative, writing the revision first, would leave a revision of a change that failed validation or the slug check.
- **Storage** goes through `storage.RevisionRepository` (`Add`, `Find`, `List`, `Count`, `Prune`, `Deleted`, `Subjects`), contract-tested on both drivers (`storagetest.RunRevisions`). Revisions never change: adding an ID that exists does nothing, which makes copying idempotent.
  - **Flat files.** One YAML file per revision at `<SKRIVERI_REVISIONS_PATH>/entries/<collection>/<entry>/<id>.yaml` or `.../globals/<handle>/<id>.yaml`, written atomically. The default path is `storage/skriveri/revisions`, **outside the content directory**: content files are what people commit and review in Git, and Git is already their history; putting dozens of snapshots per entry beside them would bury the diffs people read, grow the repository with every save, and make the flat-file store's watcher and index see files that aren't content. Revisions are local history of this installation, like a database's, so they live with the application's other runtime files. Keys come in a fixed order (`id`, `subject`, `collection`, `entry` or `global`, `action`, `created_at`, `actor_id`, `actor_name`, `message`, `slug`, `status`, `date`, `entry_created_at`, `data` with sorted keys), so a file is plain and predictable. A file whose place doesn't match its contents is unreadable.
  - **Database.** A `skriveri_revisions` table (its own migration): `id` (ULID primary key, byte-wise), `subject` (`entry` or `global`), `handle` (collection or set), `entry` (`''` for a set), `action`, `actor_id`, `actor_name`, `message` (text), `snapshot` (JSON: slug, status, date, entry_created_at, data), and `created_at`, with an index on `(subject, handle, entry, id)`. Listing is newest first by ID; `Deleted` finds each entry's newest revision with a correlated `max(id)`.
- **Restoring** (`RestoreRevision`) saves the snapshot through the normal save path, so it is validated against the current blueprint (a `*content.ValidationError` when a field became required, say), and needs the permissions that edit needs, including `publish` when the entry is published before or after. Values the blueprint no longer has, at any depth, are dropped (`content.PruneData`) and listed in the result by value path: a field (`summary`), a child field (`cast.1.since`), or a set whose type the replicator no longer has (`blocks.0`). An ordinary save still refuses them. The restore records a revision with the action `restored` and, unless the context gives one, a message naming the revision. Restoring a deleted entry's revision recreates it with its ID, slug, and `created_at`, and needs `create`; when another entry has its slug now, it fails with a `*RestoreConflictError` naming that entry (it matches `storage.ErrSlugTaken`) and nothing changes.
- **Comparing** (`DiffRevision`) compares a revision with the current version (the default), the revision before it, or another revision of the same subject: an entry's slug, status, and date, then each data field in blueprint order and then others by handle, with `added`, `removed`, or `changed` and the plain old and new values. Markdown and textarea fields, and any text over one line, also get a line diff (longest common subsequence, after trimming the common start and end). A changed compound field carries the changes inside it, by value path (see [Structured content](#structured-content)).
- **Terms.** A `terms` field's change lists the slugs added and removed (`FieldChange.Added` and `Removed`, `items` in JSON), as any list of strings does. `RenameTerm` and `DeleteTerm` record a revision of each entry and global set they rewrite, where revisions are on, by the actor who renamed or deleted, with an automatic message (`Term "workflow" renamed to "git-workflow"`, `Term "x" removed`) followed by the caller's own message, if any. A restored `terms` value is slugified and de-duplicated as any save's is, so restoring brings back terms renamed or deleted since.
- **Authorization.** Viewing history asks `view` on the collection or set; restoring asks what the equivalent save asks (`create` for a deleted entry). `PruneRevisions` asks `prune revisions`.
- **Panel.** Entry and global set pages with revisions on get a "What changed?" field, sent as the save's `message`, and a History panel that loads pages of revisions from a JSON endpoint. A revision opens in a dialog that compares it with the current version or the one before it and restores it after a confirm step. Each collection with revisions has a Deleted entries page. See [control-panel-contract.md](control-panel-contract.md#revisions).
- **Console and agents.** `skriveri:revisions`, `skriveri:revision` (`--diff`), `skriveri:revision:restore`, and `skriveri:revisions:prune`, all with `--json`; `skriveri:global:set --message`. The MCP tools `list_revisions`, `get_revision`, and `restore_revision` (left out when read-only), and a `message` argument on `create_entry`, `update_entry`, `delete_entry`, and `update_global`.
- **Copying.** `storage.Copy` leaves revisions alone; `storage.CopyRevisions` copies them. `skriveri:export` and `skriveri:import` move them only with `--with-revisions`, as flat files in the export's `revisions/` directory (or `--revisions-path`), which the flat-file store doesn't read.
- **Doctor.** Unreadable revision files or rows are problems of kind `unreadable`, and so is a revisions path that can't be written while any collection or set records revisions, or a database without the table.

## Public site rendering

The application declares its content routes in `routes/web.go` with handlers Skriveri provides: `Show` and `Index` render the application's HTML views with a `ShowData` or `IndexData` (`SiteEntry` values with URLs, titles, rendered Markdown, and related entries), and `ShowPage` and `IndexPage` render Inertia pages. They show only public entries. `(*CMS).Routes` mounts `Show` and `Index` for every collection whose route has `{slug}`. Laravel matches routes before it serves `public/`, so when no entry matches, `Show` serves the file from `public/` that its route hides (such as `/robots.txt` under `/{slug}`). `Index` and `IndexPage` answer `404` past the last page. View functions (`skriveriEntries`, `skriveriEntry`, `skriveriMarkdown`, `skriveriAssetURL`) and `SiteEntry.Assets`/`Asset` read content from any view, through the render's context. Markdown renders with goldmark, without raw HTML unless `SKRIVERI_MARKDOWN_UNSAFE_HTML` is on, into a bounded cache keyed by the entry, field, and source. See [rendering.md](rendering.md).

## The MCP server

The `mcp` package builds a Model Context Protocol server on the service layer (the `mcp.Service` interface, which `(*CMS).MCPService` returns): tools to list collections, get a collection with its blueprint and JSON Schema, list, search, and get entries, create, update, and delete entries, list, upload (base64, at most 5 MiB), and delete assets, list and update global sets, list, compare, and restore revisions, list content problems, and manage forms and read their submissions, and two resources. Tool errors are structured (`validation_failed`, `slug_taken`, and so on) and say what to fix. The `skriveri:mcp` command serves it over standard input and output; when `SKRIVERI_MCP_ENABLED` is on, a bare route serves it over Streamable HTTP, statelessly, behind a bearer token of at least 32 characters, with a rate limit, a body limit, and a timeout. A read-only mode leaves out the write tools. See [agents.md](agents.md).

## Taxonomies

A taxonomy, such as `tags`, groups entries by terms. It is configuration: `content/taxonomies/{handle}.yaml`, with `title`, an optional `route` with `{slug}` (such as `/tags/{slug}`), and an optional `blueprint` for its terms' fields, in that key order:

```yaml
title: Tags
route: /tags/{slug}
blueprint: tag
```

An entry holds terms in a `terms` field (`config: {taxonomy: tags, max_items: 5}`), as a list of term slugs in the order given. Saving slugifies each value with the same rules as an entry slug (`Laravel Go` becomes `laravel-go`) and drops duplicates, so typing a new term into an entry creates it. A term **exists** when an entry uses it or it is stored; it is **stored** when it has a title or field values: one file, `content/taxonomies/{handle}/{slug}.md`, Markdown with YAML front matter (`title`, `created_at`, `updated_at`, then the blueprint's fields in blueprint order, then unknown keys sorted; a `markdown` field named `content` is the body), or one row of the database driver's `skriveri_terms` table (`taxonomy` varchar(64) and `slug` varchar(200), the primary key; `title` varchar(255); `data` JSON; `created_at`, `updated_at`), with byte-wise collations as the entries table has. A term without a stored title is titled from its slug (`laravel-go` gives `Laravel Go`).

- **Repositories.** `storage.TaxonomyRepository` (`All`, `Find`, `Save`, `Delete`, which refuses while terms are stored) and `storage.TermRepository` (`All`, `Find`, `Save`, `Delete`) are in both drivers and in the contract suite. `EntryRepository.CountItems` counts the entries per term, with a grouped SQL query on the database driver and from the index on flat files. Renames are the service's work: it rewrites the entries and moves the stored data with these methods.
- **Service.** `Taxonomies`, `Taxonomy`, `TaxonomyBlueprint`, `TermSchema` (JSON Schema of a term), `CreateTaxonomy`, `Terms` (search on slug and title; sort by `title`, `slug`, or `count`; paged), `Term`, `TermUsage`, `TermEntries`, `SaveTerm` and `ValidateTerm` (the blueprint's rules; a `*content.ValidationError` naming the taxonomy and term), `RenameTerm` (rewrites every entry that uses the term, and moves its stored data; onto an existing term only with `merge`, else `ErrExists`), and `DeleteTerm` (the stored data, and by default the slug from every entry). Counts are over every entry, whatever its status, ignoring the actor's collection permissions; the site counts only public entries.
- **Authorization.** `view`, `edit`, and `delete` on a taxonomy's terms. Renaming asks `edit`. Typing a new term into an entry asks only the entry's own abilities. A refusal is a `*content.ForbiddenError` with the taxonomy set.
- **Panel.** A "Taxonomies" sidebar section; a terms list with search, sort by title, slug, or count, and pages; a term page to edit the title and fields, rename (with merge), and delete, each confirm stating how many entries change; and a tag combobox for `terms` fields backed by `GET {cp}/taxonomies/{handle}/terms/search`. See [control-panel-contract.md](control-panel-contract.md#taxonomies).
- **Site.** `cms.Routes` adds a term page (view `{handle}.show`, the file `views/{handle}/show.html`) at the taxonomy's route and an index (view `{handle}.index`) at the route without `/{slug}`, each answering 404 until its view exists; `ShowTerm`, `TermIndex`, `ShowTermPage`, and `TermIndexPage` are the standalone handlers. `SiteEntry.Terms`, `skriveriTerms`, and `skriveriTerm` read terms in views. See [rendering.md](rendering.md#taxonomies).
- **Console and MCP.** `skriveri:taxonomies`, `skriveri:terms`, `skriveri:make:taxonomy`, and `skriveri:term:rename`, all with `--json`; the MCP tools `list_taxonomies`, `list_terms`, `save_term`, `rename_term`, and `delete_term`. See [agents.md](agents.md).
- **Problems.** `Problems` (so `skriveri:doctor`, the dashboard, and `content_problems`) reports an unreadable or invalid taxonomy or term file, a term file whose name isn't a slug, a term directory without a taxonomy file, a `terms` field naming a taxonomy that doesn't exist, a taxonomy route without `{slug}`, a taxonomy naming a missing blueprint, and a term blueprint field named like a term attribute.

## Forms

A form is `content/forms/<handle>.yaml`: its settings, access rules, fields (flat, or in sections), and connections. The reference is [forms.md](forms.md); this is how it fits the rest.

- **Repositories.** `storage.FormRepository` (`All`, `Find`, `Save`, `Delete`) is the files in both drivers, so the panel's builder and `SaveForm` write the same YAML as a person would. `storage.SubmissionRepository` keeps submissions: flat files under `SKRIVERI_SUBMISSIONS_PATH` (`<form>/<id>.yaml`), or the `skriveri_submissions` table, which `Register` always migrates like the others. Both pass the contract tests.
- **Service.** `SubmitForm` is the one path a submission takes, from the public route, `skriveri:form:submit`, and Go callers alike: the form's restrictions, the honeypot, the `SubmissionChecker` extensions, validation with the form's derived blueprint (conditions decide which fields apply), uploads, storing, then finalising, which dispatches the connections and tells the `SubmissionListener`s. `store: false` forms keep nothing and deliver only through their jobs. A submission caught as spam is answered as a success.
- **Connections.** One queued job per connection, `skriveri.deliver-form`, retried with backoff; failures are recorded in `Problems`, never with the submission's values.
- **Site.** `POST {SKRIVERI_FORMS_PATH}/{form}` is registered by `Register` in the `web` group, with a per-client rate limit and per-form body limits. The partial `skriveri::form`, with a view for each field type, draws a form; `form.js` only adds field conditions and nicer inputs. See [rendering.md](rendering.md#forms).
- **Panel.** A "Forms" sidebar section: a builder, connections, settings, and a submissions list with spam review, export, and fake submissions. See [control-panel-contract.md](control-panel-contract.md#forms).
- **Console and MCP.** `skriveri:forms`, `form`, `form:fieldtypes`, `make:form`, `form:delete`, `form:submit`, `submissions`, `submission`, `submission:delete`, `submission:spam`, `submissions:export`, `submissions:prune`, and `submissions:fake`, with `--json`; the MCP tools `list_forms`, `get_form`, `list_form_field_types`, `save_form`, `delete_form`, `list_submissions`, `get_submission`, `mark_submission`, and `delete_submission`, which mark every submission's values `untrusted`. See [agents.md](agents.md#forms).
- **Authorization.** The ability kinds `forms` (`create`, and `configure` on a form) and `submissions` (`view`, `edit`, `delete`, and the public route's `submit`).
- **Retention.** A daily job, `skriveri.prune-submissions`, deletes spam after `SKRIVERI_FORMS_SPAM_DAYS`, submissions older than a form's `retention_days`, and form uploads after a day.
- **The `form` field type.** An entry or global set names the form a page shows, in a blueprint field `{handle: form, type: form}` (optionally `config: {forms: [handles]}`); the value is the handle, a plain string in both drivers. Like an `entries` link, and unlike a `terms` field that creates what it names, saving does not check that the form exists: a form deleted later must not block saves or break the page. The public site's `.Entry.Form "field"` (and `.Form` on a global set) draws nothing for an empty field or a missing form, the panel sends the select's choices in the page's `options.forms` (no endpoint: there are few forms), and `Problems` reports a field naming a form that does not exist. Code: `forms_field.go`, `content/forms_reference.go`.
- **Problems.** `Problems` reports a form file that is invalid, a connection whose connector isn't installed or whose settings are invalid, a `{{token}}` or `field:` that names no field, settings an extension adds that are invalid, a connector that isn't configured, a submission store that can't be read or written (with the database driver, run `migrate`), a bad uploads disk, and the last ten delivery and listener failures.

## Sites in storage

Storage knows sites whether or not an extension uses them; without one, every site is `""` and nothing below is visible. Skriveri Pro's several sites (`sites.yaml`, translations, the site switcher, per-site routes) are built on it; see [extensions.md](extensions.md#sites).

- **Entries.** `Entry.Site` and `Entry.Origin` (the ID of the entry it translates). Slugs are unique per `(collection, site)`. An update never changes an entry's site or origin; an `EntryChecker` may put a new entry in a site and check its origin.
- **Storage.** Flat files: `collections/<c>/<site>/<slug>.md`, `origin` right after `id` in the front matter; global values in `globals/<g>/values.yaml` (default site) and `globals/<g>/<site>.yaml`; revisions of another site's values in `.../globals/<g>/<site>/`. Database: migration `2026_12_10_000000_add_sites_to_skriveri_tables` adds `site` (default `''`) and nullable `origin` to `skriveri_entries` with a unique index on `(collection, site, slug)` and an index on `origin`, makes `skriveri_globals`' key `(handle, site)`, and adds `site` to `skriveri_revisions` and its subject index. Both drivers pass the contract suite's site tests. `cms.EntryPath`, `EntriesPath`, and `GlobalValuesPath` say where they are.
- **Queries.** `EntryQuery.Site` selects one site, in storage form; `content.AllSites` (`"*"`) every site; `origin` is a query attribute. The service passes the site through the `SiteScoper`, which resolves an empty one to the context's and checks access. `AllSites` is used by export, `storage.Copy`, asset references, term usage and renames (a term is shared, so renaming it must reach every site), and the panel's counts of a term's entries; the public site's term pages count the current site's entries only. `FindBySlugInSite` finds a slug in one site; `FindBySlug` means the default site.
- **Globals.** A `GlobalPlacer` says where a set's values are in the call's site, and whether another site's fill in the fields they lack (`Global.Inherited`; `Global.Own()` is the site's own). A save then stores exactly the values given, validated together with the inherited ones. Each site's values have their own history (`content.GlobalSiteSubject`).
- **Export and import.** `storage.Copy` carries every site's entries (with origins) and global values; `Exporter` extensions write their configuration beside them (Pro: `sites.yaml`), and `skriveri:import`'s slug conflict check is per site.
- **Restoring.** A revision of another site's entry or values is restored in that site's context (`SiteScoper.InSite`).

## Known limits

- **Search is a substring test, not full-text search.** One phrase, case-insensitive, over the slug and title by default, or the fields a query names, compound fields searched inside; no ranking, stemming, or per-word matching, and a phrase never spans two nested values. The flat-file driver scans its in-memory index, walking each entry's compound values for a search over a compound field (linear in the size of the collection's compound values); the database driver scans the collection's rows in SQL (no full-text index), which is fast for tens of thousands of entries per collection. The `search` column now also holds the text of compound fields, roughly doubling the stored size of an entry's nested text, plus a 16-character fingerprint per compound field per row.
- **Searches inside compound fields fall back to memory** on the database driver for rows indexed before this version or before their blueprint changed that field's definition, until they are saved or `Reindex`ed; for fields of an application's own type inside them; and for a text containing U+001F. `Reindex` is a Go method only: no console command calls it yet.
- **Database queries fall back to memory** on stored values not in Skriveri's form, on fields of application-registered types, on compound fields, and on orders by list fields (see Storage). Such a query reads every row its SQL part selects. Data fields have no indexes.
- **The search column needs `migrate`** after upgrading; until it runs, the database driver's saves and searches fail with an unknown-column error, and `Problems`, which counts entries without searching, does not notice.
- **`cms.Routes` needs a restart** to pick up a new collection or a changed collection route; entries need none. It replaces hand-written routes for the same collection rather than adding to them: an application that has both stops at startup with a route pattern conflict.
- **Assets** have no rename or move, metadata (alt text, captions), thumbnails or image editing, or per-asset permissions. "Never overwrite" is checked within one process: storage disks have no create-if-absent write, so two servers storing the same name at the same moment can collide. Width and height are read for JPEG, PNG, and GIF only. Listings stat every file, and read each image's header for its size, which is one request per file on S3; S3 disks are untested. `AssetReferences` reads every collection with an assets field, by query or, where a blueprint nests one, by scan, and then every global set's values and term whose blueprint has an assets field. The content check sniffs magic bytes for binary formats only: text, Office, and ZIP files are trusted by extension, and SVG is not allowed by default.
- **Authorization** is per ability: an `Authorizer` learns the collection, taxonomy, or set, but not the entry or the fields a call changes. Actors are recorded only in revisions, where they are on (there is no audit log).
- **Taxonomies** are flat: no parent terms or hierarchy. A taxonomy is shared by every collection; a `terms` field can't limit which collections use it, and its counts are over every collection. Terms are ordered by title, slug, or count only, with no manual order. Renaming or deleting a used term rewrites each entry that uses it, then each global set whose values hold it, then each term whose data holds it, one save at a time (each recorded as a revision where revisions are on) and not in a transaction: an error part way stops with what was changed so far, and the message says to run it again. Counts are of entries only: a term that only a global set or another term's data holds has no count, and is not found by rename or delete. Counts read every entry's terms (grouped SQL on the database driver), with no cache. A taxonomy's site views are `{handle}.show` and `{handle}.index`, the same names a collection with the same handle would use. `cms.Routes` needs a restart to pick up a new taxonomy route.
- **Globals** have one set of values for every environment (no per-environment values), and keep a history only with revisions on. `UpdateGlobal` reads and writes the values in two steps, so of two updates at the same moment the later wins for every field.
- **Revisions** are not working copies: there are no drafts of a published entry, and no scheduled publishing of a revision. The panel compares a revision with the current version or the one before it, not two chosen revisions (`DiffRevision`, the console, and `get_revision` can). Revisions are not localised, and term data has no history. History starts with the first change after `revisions: true` is set: entries that existed before have no revision of how they were until they change. Without `Config.User` or a sign-in, a panel change has no author, and the panel shows none. Recording follows the write, so a crash between the two leaves a change without its revision, and two saves at the same moment each record what they saw before. `skriveri:doctor` checks database rows incrementally by ID, so rows with older IDs imported by another process are checked by the next process. Recording a revision is not part of the save's transaction.
- **The `form` field** does not check at save that its form exists, so a page can name a form that was deleted; the page then shows no form and `Problems` says so. It holds one form (no list), and `skriveriForm` on a handle that names no form is still an error: use `.Entry.Form` for a field's value. The panel's select lists the forms the user may view, so a user who may view none sees an empty select.
- **Forms** are one page: no multi-page forms and no partial submissions (a `Status` string leaves room for an extension to add one), no charts, no hosted URL for a form, and no connectors for services such as Google Sheets or Mailchimp beyond email and webhooks. Submissions are not searchable beyond their status, and `skriveri:export` and `skriveri:import` do not carry them. Delivery is retried, so a destination may receive a submission twice. The submit route's rate limit is one count for all forms, per client. A recipient in a form file is fixed or `field:<handle>`; it can't read the environment.
- **Structured fields** (group, grid, replicator):
  - Compound values cannot be queried. A condition or order on one follows the reference evaluator's rules, the database driver answers it in memory, and there are no dotted-path queries. `Search` looks inside a compound field only when the query names it in `SearchFields`; the default fields are the slug and title. Text in hidden sets needs `SearchHidden`. Terms and global sets have no data search to extend: terms are searched by slug and title, global sets not at all.
  - A blueprint that nests a reference type (terms, assets, entries, or form) is scanned, not queried, wherever Skriveri looks for references: the scan is linear in the collection's entries, and term-count listings on such a collection scan every time. `Problems` reads every entry of a collection that has a `form` field.
  - Compound fields nest at most 4 deep and a list holds at most 500 rows or sets, whatever its config says.
  - Rows and sets have no ids: a diff compares them by content. Two edits that are far apart in a list of one set type can be paired the other way round (a removed block and a changed block of the same type in a list are told apart only by their order), and a block removed and another of the same type added elsewhere reads as one changed block. A list that is reordered reads as moves of some of its items, not of all.
  - `update_entry`, `update_global`, `save_term`, and `skriveri:global:set` replace a compound field whole: there is no way to change one row, so an agent sends the field's full value.
  - A grid's `min_rows` applies only once it has a row that is not empty; a grid with none is refused only when it is `required`.
  - A restore's dropped values are reported by value path (`summary`, `cast.1.since`, `blocks.0`), not by field handle.
  - There is no rich-text editor: text between blocks is a `markdown` set.
  - A value saved in another form and then in its canonical form counts as a change in the database driver and not in the flat-file driver (see Storage); only a caller that gives a store its own values can do this.
- **The panel's extension UI** is a fixed set of generic props (see [the contract](control-panel-contract.md#props-extensions-send)): an extension can't add pages to the panel's bundle, only routes, props, and redirects.

## What's built

1. Package skeleton, the control panel shell, sign-in and authorization.
2. Content types, the repository interfaces, and the contract test suite.
3. The flat-file driver with its index and watcher.
4. Collections and entries in the control panel (list, search, create, edit, delete) with every built-in field type; the service layer and console commands.
5. The database driver, passing the same contract tests on SQLite and PostgreSQL; driver selection; export and import.
6. Public rendering: handlers, the view model, view functions, Inertia page handlers, and `cms.Routes`.
7. The MCP server over stdio and HTTP.
8. Assets: uploads to a storage disk, the panel's asset browser, the asset commands and MCP tools, and asset URLs in views.
9. Users and authorization: `Config.User`, the actor in the service layer, the panel's `can` prop and `Forbidden` page. (Roles themselves moved to Skriveri Pro in 0.2.0.)
10. Relationship field search: the panel's `entries/search` and `entries/lookup` endpoints, `LookupEntries` in the service layer, and a searchable combobox for `entries` fields.
11. Taxonomies: taxonomy files, the `terms` field type, stored terms in both drivers, the term service, the panel's term pages and tag combobox, term pages and view functions on the site, the taxonomy commands and MCP tools, and terms in export and import.
12. Globals: global sets with their values in both drivers, the panel's Globals pages, `skriveriGlobal`, the globals commands and MCP tools, and export and import.
13. Revisions: history with restore for entries and global sets, in both drivers; the panel's History panel, diffs, and Deleted entries page; the revisions commands and MCP tools; and `--with-revisions` for export and import.
14. Sites in storage: sites on entries, global values, and revisions in both drivers, with origins. (Several sites moved to Skriveri Pro in 0.2.0.)
15. The extension seam (0.2.0): `Extension` and its hooks for the service layer, the panel, the console, MCP, and the public site, with the panel's generic props; roles and several sites moved to Skriveri Pro on top of it.
16. Forms: form files with 26 field types, conditions, and access rules; the public submit route and the `skriveri::form` partial; submissions in both drivers with spam, retention, export, and fake submissions; email and webhook connections as queued jobs, and uploads; the panel's builder and submissions pages; the forms commands and MCP tools; and extension hooks for checks, listeners, connectors, and settings.
17. Structured content: `group`, `grid`, and `replicator` fields, in entries, global sets, and terms, to four levels deep. The definitions, values, limits, paths, walkers, JSON Schema, and nested diff in `content`; canonical storage in both drivers, with the contract tests; terms, assets, and forms found at any depth, by query or scan; errors named by path in the panel's Go side, the console, and the MCP tools; `.Group`, `.Rows`, `.Blocks`, and `skriveriBlocks` on the public site; and `content.CompoundType`, for an application's own type.

## What's next

In this order:

1. Navigation and page trees: editor-managed menus (a tree of links to entries or URLs, an item's extra fields a group), and an ordered parent and child structure for a collection with nested URLs.
2. Asset metadata and image transforms: alt text and captions, rename and move, thumbnails, and resized images on demand with a cache.
3. Live preview: the public page for an entry rendered from unsaved values, beside the editor.
4. A blueprint editor and fieldsets: edit blueprints, collections, and global sets in the panel, and reusable field groups imported into blueprints.
5. Working copies and scheduled publishing: draft changes to a published entry, publishing at a time, and comparing two chosen revisions in the panel.
6. Full-text search (PostgreSQL `tsvector`, MySQL `FULLTEXT`, SQLite FTS5) behind the same `Search` field, over the text the `search` column already gathers from compound values, and indexes on often-queried data fields.
7. Git integration: commit panel and agent changes to the content directory, with the editor as author, for the flat-file driver.
8. Static caching: serve rendered pages from a cache, invalidated on save.
9. A content API: a read-only JSON API for headless use, over the same service layer and authorisation.
10. Redirects and SEO fields: a redirects list editors manage, and a standard SEO group for blueprints.

Not yet placed in that order: hierarchical and per-collection taxonomies; and forms (a contact form in the starter kit, once a release with forms is published, since the kit requires a published version; multi-page forms and partial submissions, charts of submissions, a hosted URL for a form, searching submissions, localised field labels, and carrying submissions in `skriveri:export`).

## Tracking Laravel Go

Laravel Go is in beta and its APIs may change before 1.0. Skriveri pins a specific `go.laravel.com` version in `go.mod`, and each upgrade follows the `docs/upgrade.md` bundled with the new release.
