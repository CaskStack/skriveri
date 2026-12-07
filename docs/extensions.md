# Extensions

An extension changes what Skriveri does from the inside: who may do what, which part of the content a call works in, and what the control panel, the console, the MCP server, and the public site show. It plugs into the same service layer the panel, the console, and agents use, so a rule an extension adds holds for all three.

[Skriveri Pro](#skriveri-pro) (roles and permissions, and several sites) is built on this seam and nothing else: whatever it does, an extension of your own can do.

- [The shape of an extension](#the-shape-of-an-extension)
- [Installing one](#installing-one)
- [The hooks](#the-hooks)
- [Abilities](#abilities)
- [Sites](#sites)
- [Presenting content](#presenting-content)
- [The control panel](#the-control-panel)
- [The console](#the-console)
- [The MCP server](#the-mcp-server)
- [The public site](#the-public-site)
- [Helpers](#helpers)
- [A worked example: a content freeze](#a-worked-example-a-content-freeze)
- [Rules](#rules)
- [Skriveri Pro](#skriveri-pro)

## The shape of an extension

An extension is a value that implements `skriveri.Extension`:

```go
type Extension interface {
    ExtensionName() string // names it in messages, such as "audit"
}
```

and any of the hook interfaces below. Skriveri finds the hooks with type assertions, so an extension implements only the ones it needs. With no extension installed, every hook has a default that keeps Skriveri as it is: every call is allowed, content is in one site, and nothing is added.

An extension that needs settings, routes, commands, views, or migrations of its own is a Laravel Go package as well (`laravel.Package`), and adds them in its own `Register`.

## Installing one

`cms.Extend(ext)` installs an extension. By convention the extension's constructor takes the CMS and calls it, and the application lists the extension after the CMS when it is also a package:

```go
cms := skriveri.New()
app, err := laravel.New(laravel.Options{
    Packages: []laravel.Package{
        cms,
        freeze.New(cms), // calls cms.Extend; a package too, so listed after cms
    },
})
```

- Extensions run in the order they were installed. Installing the same value twice installs it once.
- A package's `Register` runs after Skriveri's, so `cms.Config()` holds Skriveri's settings by then. Skriveri reads an extension's hooks when it uses them, not at `Register`, so an extension's own settings are in place by the time any request, command, or MCP call runs. The MCP route's server is built with the application's routes, after every package's `Register`.
- At most one installed extension may be a `SiteScoper`, a `GlobalPlacer`, or a `PublicRouter`: the application fails to start otherwise, naming them.

## The hooks

| Hook | Signature | Called when | Default without one |
| --- | --- | --- | --- |
| `Authorizer` | `Authorize(ctx, Ability) error` | Before every call to the service layer acts; see [Abilities](#abilities) | Everything is allowed |
| `SiteScoper` | `ScopeSite(ctx, site) (string, error)`, `AllowSite(ctx, site) error`, `InSite(ctx, site) context.Context` | Every call that reads or writes entries, global values, or their revisions; see [Sites](#sites) | One site, stored as `""` |
| `EntryChecker` | `CheckEntry(ctx, *EntryCheck) error` | Every entry save, before validation | Nothing more is checked |
| `GlobalPlacer` | `PlaceGlobal(ctx, set, site) GlobalPlace` | Every read and save of a global set's values | A site's values are its own |
| `EntryPresenter` | `PresentEntry(ctx, surface, entry, out)` | Whenever an entry is turned into JSON or a table; see [Presenting content](#presenting-content) | Skriveri's keys only |
| `GlobalPresenter` | `PresentGlobal(ctx, surface, global, out)` | Whenever a global set's values are turned into JSON | Skriveri's keys only |
| `PanelMiddleware` | `PanelMiddleware() []web.Middleware` | Every panel request, after the gate, before Inertia | — |
| `PanelRoutes` | `PanelRoutes(*routing.Router)` | When the panel's routes are built | — |
| `PanelSharer` | `PanelShare(r, inertia.Props) error` | Every panel page's shared props | — |
| `PanelPager` | `PanelPage(r, *PanelPage) (*web.Response, error)` | Before a panel page renders | — |
| `CommandFlagger` | `CommandFlags(command, *flag.FlagSet) func(ctx) (ctx, error)` | When a `skriveri:*` command parses its flags | — |
| `MCPExtender` | `MCPContext(ctx) ctx`, `MCPExtension(ctx) mcp.Extension` | Every MCP call; when an MCP server is built | — |
| `ProblemReporter` | `ExtensionProblems(ctx) []Problem` | `cms.Problems`: `skriveri:doctor`, the dashboard, `content_problems` | — |
| `Exporter` | `Export(ctx, dir) (ExportResult, error)` | `skriveri:export`, after the content is written | — |
| `PublicRouter` | `PublicRoutes(route, register)` | `cms.Routes` | One set of routes at `/` |
| `PublicURLer` | `PublicURL(ctx, site, col, path) string` | Every entry and term URL | The route's path |
| `PublicPager` | `PublicEntry(r, *SiteEntry, *PublicEntryPage) error` | `Show` and `ShowPage`, before the page renders | — |

The signatures are in `extension.go`, with doc comments that are the reference; this page is the guide.

## Abilities

The service layer names what each call is about to do as an `Ability`, and asks every installed `Authorizer` before it acts. Every one must allow it; the first refusal fails the call.

```go
type Ability struct {
    Action string // view, create, edit, delete, publish, upload, manage, create, prune
    Kind   string // entries, terms, globals, assets, asset folders, problems,
                  // collections, global sets, taxonomies, revisions
    Handle string // the collection, taxonomy, or global set, or ""
}
```

`Ability.String()` words it: `edit blog entries`, `upload assets`, `create collections`. The calls and what they ask:

- **Entries:** `view` (reading a collection, its blueprint, its entries), `create`, `edit`, `delete`, and `publish`, which every save that publishes, unpublishes, or changes a published entry asks as well as `create` or `edit`. So a context allowed `edit` but not `publish` writes drafts only.
- **Terms:** `view`, `edit` (saving, renaming, merging), `delete`. **Global values:** `view`, `edit`.
- **Assets:** `view`, `upload`, `delete`; **asset folders:** `manage`. **Problems:** `view`.
- **Collections, global sets, taxonomies:** `create`. **Revisions:** `prune`. Restoring a revision asks what the equivalent save asks.

Lists leave out what the context may not `view` (collections, global sets, taxonomies in the panel's nav and in `list_collections`) instead of failing.

A refusal is a `*skriveri.ForbiddenError` (`content.ForbiddenError`): `Permission` names what is missing, in the extension's own words, and `Collection`, `Taxonomy`, `Site`, and `Action` what the call was about. The panel answers it with `403` and its `Forbidden` page, the console with the message, and the MCP server with the code `forbidden` and the fields as details. Any other error fails the call as it is.

Who acts is up to the extension: the panel puts the user `Config.User` describes in the request's context (`skriveri.ActorFrom`), and an extension's `PanelMiddleware` or `MCPContext` adds what else it needs, such as the user's roles. The core never interprets the actor. With an `Authorizer` installed, the panel's shared `can` prop says what the user may do; without one it is absent and the panel shows everything.

`cms.Authorize(ctx, a)` and `cms.Can(ctx, a)` ask the installed Authorizers from code of your own.

## Sites

Storage is site-aware whether or not anything uses it: an entry has a `Site` and an `Origin` (the entry it translates), slugs are unique per collection and site, a global set has values per site, and the revisions of global values name their site. The default site is stored as `""`. Collections and global sets have a `sites` list, which the core reads and keeps but gives no meaning to.

A `SiteScoper` gives sites a meaning:

- `ScopeSite(ctx, site)` returns the storage form of the site a call names: `""` for the site the context works in, a site as callers name it (such as `"no"`), or `content.AllSites` for every site. It refuses a site that doesn't exist, or that the context may not work in.
- `AllowSite(ctx, site)` checks a site in its storage form, such as the site of an entry found by ID.
- `InSite(ctx, site)` returns a context working in a site, as the core does when it restores a revision of another site's entry.

An `EntryChecker` sees every entry save, with the stored entry when it is an update. It reports problems with `check.Fail`, which join the save's `*content.ValidationError`, and may change the entry: a new entry is saved in the site the checker leaves on it. An update never changes an entry's site or origin, whatever the checker does.

A `GlobalPlacer` decides where a global set's values are in a site: which site's values are read and saved (`Site`), whether another site's (`From`) fill in the fields that have no value of their own (`Inherit`, listed in `Global.Inherited`), and whether a save is refused there (`Refuse`).

With one site and no `SiteScoper`, all of this is pass-through.

## Presenting content

Entries and global sets are presented on four surfaces:

| Surface | Where |
| --- | --- |
| `SurfacePanel` | The control panel's pages |
| `SurfaceAPI` | The console's `--json` output and the MCP tools |
| `SurfaceConsole` | The console's tables: `skriveri:entry` shows a row for each key added to an empty map |
| `SurfacePublic` | The public site's Inertia props (`ShowPage`) |

Presenters add keys to `out`, which already holds Skriveri's own. Don't change or remove those: clients rely on them.

## The control panel

- `PanelMiddleware` runs on every panel route after the gate has let the user in (the user is the actor) and before Inertia.
- `PanelRoutes` adds routes inside the gate, under the panel's path. Name them `skriveri.<something>`; the router adds `skriveri.`.
- `PanelSharer` changes the props every page receives, such as to add a switcher or leave items out of `nav`.
- `PanelPager` sees a page before it renders: `Component` (such as `Entries/Edit`), `Props`, and the page's `Collection`, `Entry`, or `Global`. It may change the props, or answer with a response instead, such as a redirect.

The panel is a built React bundle, so an extension can't add components. It renders a set of generic props instead, which any extension may send (see [the contract](control-panel-contract.md#props-extensions-send)):

| Prop | Page | Shows |
| --- | --- | --- |
| `switcher` | every page (shared) | A select in the sidebar between contexts the panel works in, such as sites |
| `versions` | `Entries/Edit` | A panel listing an entry's related versions, with a form to create one |
| `live_url` | `Entries/Edit` | A link to the entry on the public site |
| `fallback` | `Globals/Edit` | Which fields show another context's values, and those values |
| `readonly_reason` | `Globals/Edit` | Why the values can't be changed here; the form is read-only |
| `details` | `Globals/Edit` | More rows for the page's details |

## The console

A `CommandFlagger` adds flags to Skriveri's own commands: `CommandFlags` is called with the command's name (such as `skriveri:entries`) and its flag set, and returns a function that turns the flags into the context the command runs in, or nil for a command it adds nothing to. An error from that function fails the command as the command's own errors do, as JSON with `--json`.

Commands of an extension's own are registered in its `Register` with `app.Commands`. Name them `skriveri:*` when they belong with Skriveri's. `cms.FinishCommand` ends one as Skriveri's do (a JSON error with `--json`, the right exit code), `skriveri.WriteJSON` prints JSON as they do, `skriveri.UsageError` reports a missing argument, and `skriveri.ConsoleContext` gives a change the console as its author and a revision message.

An `Exporter` writes into the directory `skriveri:export` writes, after the content, and returns keys to add to `--json` output and lines to print. `skriveri:import` doesn't call extensions.

## The MCP server

An `MCPExtender`:

- `MCPContext(ctx)` returns the context every MCP call runs in, over HTTP and stdio, such as one acting with a role.
- `MCPExtension(ctx)` returns an `mcp.Extension`: `Tools` to add (each with `Writes` set if it changes content, so `SKRIVERI_MCP_READONLY` leaves it out), `Instructions` to add to the server's, and `Wrap`, which wraps every tool's handler and may change the tool's description and schema, such as to add an argument.

The `mcp` package exports what Skriveri's own tools use: `Success`, `Decode`, `ObjectSchema`, `Prop`, `MessageProp`, `RequireArg`, `InvalidArgs`, `WithMessage`, `EntryJSON`, `AddProp`, `TakeArg` (take an argument out before the wrapped handler sees it), `Failure`, `Restructure` (change a result's structured content and its text together), and the tools' names (`mcp.ToolGetEntry` and so on). An error with a `Code()` becomes a tool error with that code, and with `Details()`, those fields.

## The public site

- A `PublicRouter` decides how `cms.Routes` adds the routes: it calls `register(router, name, in)` once per router, with a name prefix after `skriveri.site.` (`""` for the first) and a filter of the collections that belong (nil for all).
- A `PublicURLer` decides where content is: it gets the entry's site (storage form), its collection (nil for a term page), and the route's path, and returns the URL, or `""` for no page. `Entry.URL`, `EntryURL`, and the term URLs use it.
- A `PublicPager` adds to the pages `Show` and `ShowPage` render: with `page.Head`, it may merge into the head (`head.Merge`); with `page.Props` (an Inertia page), it may add props. `SiteEntry.Shows(other)` says whether the page would show another entry (published, not in the future), for links to related entries.

View functions of an extension's own are registered in its `Register` with `app.ViewFuncs`. Name them `skriveri*`.

## Helpers

Besides the service layer, the core exports what its own panel, console, and MCP code use, so an extension answers as Skriveri does:

| Helper | For |
| --- | --- |
| `cms.PanelEntry(r)` | The collection and entry a panel route's `{collection}` and `{entry}` name, or the response (404, Forbidden) to answer with |
| `cms.PanelContext(r, message)` | The context of a panel change: the user as the revision author, and a message |
| `skriveri.PanelInvalid(r, errors)` | Back to the page with errors, or 422 JSON |
| `cms.PanelFailure(r, err)` | Forbidden, 404, or the error page for an error |
| `skriveri.PanelSentence(msg)` | A service message worded for under a field |
| `cms.EntryJSON(ctx, e)`, `skriveri.DataJSON(data, bp)` | An entry, or values, as the API presents them |
| `cms.DefinitionPath`, `EntryPath`, `EntriesPath`, `GlobalValuesPath`, `RelPath` | Where content is, for a problem's path |
| `skriveri.DecodeStrict`, `skriveri.EncodeYAML` | YAML as Skriveri's configuration files read and write it |
| `skriveri.WithActor`, `ActorFrom` | The actor in a context |

## A worked example: a content freeze

A freeze stops every change to entries and global values while `SKRIVERI_FREEZE_UNTIL` is in the future: before a launch, during an audit. Reading is unaffected. It is in the core's tests, as `example_extension_test.go`, so it stays correct.

```go
type Freeze struct {
    cms   *skriveri.CMS
    until time.Time
}

func NewFreeze(cms *skriveri.CMS) *Freeze {
    f := &Freeze{cms: cms}
    cms.Extend(f)
    return f
}

func (f *Freeze) ExtensionName() string { return "freeze" }

// Register reads the setting. It assigns, so registering again starts afresh.
func (f *Freeze) Register(app *laravel.Registrar) error {
    f.until = time.Time{}
    if v := app.Env().String("SKRIVERI_FREEZE_UNTIL", ""); v != "" {
        t, err := time.Parse(time.RFC3339, v)
        if err != nil {
            return fmt.Errorf("skriveri: SKRIVERI_FREEZE_UNTIL is %q, not a time: use one such as 2027-01-04T09:00:00Z", v)
        }
        f.until = t
    }
    return nil
}

func (f *Freeze) frozen() bool { return time.Now().Before(f.until) }

// Authorize refuses every change to entries and global values while frozen:
// in the panel, the console, MCP, and code of your own alike.
func (f *Freeze) Authorize(_ context.Context, a skriveri.Ability) error {
    if !f.frozen() || a.Action == "view" || (a.Kind != skriveri.AbilityEntries && a.Kind != skriveri.AbilityGlobals) {
        return nil
    }
    return &skriveri.ForbiddenError{Permission: "a change after the freeze (" + f.until.Format(time.RFC3339) + ")",
        Collection: a.Handle, Action: a.Action}
}

// PresentEntry tells API clients until when an entry is frozen.
func (f *Freeze) PresentEntry(_ context.Context, surface string, _ *content.Entry, out map[string]any) {
    if surface != skriveri.SurfaceAPI {
        return
    }
    out["frozen_until"] = nil
    if f.frozen() {
        out["frozen_until"] = f.until.Format(time.RFC3339)
    }
}

// PanelPage makes a global set's page read-only, and says why.
func (f *Freeze) PanelPage(_ *web.Request, page *skriveri.PanelPage) (*web.Response, error) {
    if f.frozen() && page.Component == "Globals/Edit" {
        page.Props["readonly_reason"] = "Content is frozen until " + f.until.Format("2 January 15:04 MST") + "."
    }
    return nil, nil
}

// ExtensionProblems makes skriveri:doctor and the dashboard report the freeze.
func (f *Freeze) ExtensionProblems(context.Context) []skriveri.Problem {
    if !f.frozen() {
        return nil
    }
    return []skriveri.Problem{{Path: "SKRIVERI_FREEZE_UNTIL", Kind: skriveri.ProblemInvalid,
        Message: "content is frozen until " + f.until.Format(time.RFC3339) + ": unset SKRIVERI_FREEZE_UNTIL to lift the freeze"}}
}

// MCPContext and MCPExtension tell agents of the freeze when a session starts.
func (f *Freeze) MCPContext(ctx context.Context) context.Context { return ctx }

func (f *Freeze) MCPExtension(context.Context) mcp.Extension {
    if !f.frozen() {
        return mcp.Extension{}
    }
    return mcp.Extension{Instructions: "Content is frozen until " + f.until.Format(time.RFC3339) +
        ": read, but do not try to change entries or global values."}
}
```

Installed with `NewFreeze(cms)` after `cms` in the packages, a save in the panel answers the `Forbidden` page naming "a change after the freeze (…)", `skriveri:global:set --json` fails with the code `forbidden`, `create_entry` returns a `forbidden` tool error, and `skriveri:doctor` reports the freeze. No core code knows about it.

## Rules

- **Go through the service layer.** An extension reads and writes content with the `CMS` methods (or `cms.Store()` for what has no method, as Pro's problem checks do), never files or SQL directly.
- **Errors say what to fix.** Return typed errors that name what failed and what a valid value looks like, prefixed `skriveri:`; give them `Code()` and `Details()` so the MCP server and `--json` output carry them.
- **No global state.** Keep settings on the extension value, assigned in `Register` (which must be repeatable), or in the context.
- **Describe changes for agents.** A tool an extension adds, or an argument it adds to Skriveri's, has a description an agent can act on, and an error an agent can recover from.
- **One of each exclusive hook.** Two `SiteScoper`s, `GlobalPlacer`s, or `PublicRouter`s stop the application.

## Skriveri Pro

Skriveri Pro (`github.com/caskstack/skriveri-pro`, commercial) is an extension in a module of its own. It adds:

- **Roles and permissions**: `roles.yaml`, a closed list of permissions per collection, taxonomy, global set, and asset action, the publish rule, roles for agents (`SKRIVERI_MCP_ROLE`), and `skriveri:roles`, `skriveri:permissions`, `skriveri:make:role`. It is an `Authorizer`, `PanelMiddleware` (the user's roles), `MCPExtender` (the MCP role), and `ProblemReporter`.
- **Several sites**: `sites.yaml`, linked translations, global values that fall back to the default site's, site permissions, the panel's site switcher and translations panel, per-site public routes with hreflang links, `skriveri:sites`, `skriveri:entry:localize`, `--site`, and the `list_sites` and `localize_entry` tools. It uses every hook but `Authorizer`.

It is installed as any extension is:

```go
cms := skriveri.New()
pro := skriveripro.New(cms, func(cfg *skriveripro.Config) {
    cfg.Access = func(r *web.Request) (skriveripro.Access, error) {
        u := r.User[models.User]()
        return skriveripro.Access{Roles: u.CMSRoles, Super: u.IsAdmin}, nil
    }
})
// Packages: []laravel.Package{cms, pro}
```
