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
- [Forms](#forms)
- [A field type with fields of its own](#a-field-type-with-fields-of-its-own)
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
| `EntryChecker` | `CheckEntry(ctx, *EntryCheck) error` | Every entry save, before validation, and every [live preview](#live-preview) start and update | Nothing more is checked |
| `GlobalPlacer` | `PlaceGlobal(ctx, set, site) GlobalPlace` | Every read and save of a global set's values | A site's values are its own |
| `EntryPresenter` | `PresentEntry(ctx, surface, entry, out)` | Whenever an entry is turned into JSON or a table; see [Presenting content](#presenting-content) | Skriveri's keys only |
| `GlobalPresenter` | `PresentGlobal(ctx, surface, global, out)` | Whenever a global set's values are turned into JSON | Skriveri's keys only |
| `PanelMiddleware` | `PanelMiddleware() []web.Middleware` | Every panel request, after the gate, before Inertia; and a public request whose `skriveri_preview` names a live preview, to find who is asking (see [Live preview](#live-preview)) | — |
| `PanelRoutes` | `PanelRoutes(*routing.Router)` | When the panel's routes are built | — |
| `PanelSharer` | `PanelShare(r, inertia.Props) error` | Every panel page's shared props | — |
| `PanelPager` | `PanelPage(r, *PanelPage) (*web.Response, error)` | Before a panel page renders | — |
| `CommandFlagger` | `CommandFlags(command, *flag.FlagSet) func(ctx) (ctx, error)` | When a `skriveri:*` command parses its flags | — |
| `MCPExtender` | `MCPContext(ctx) ctx`, `MCPExtension(ctx) mcp.Extension` | Every MCP call; when an MCP server is built | — |
| `ProblemReporter` | `ExtensionProblems(ctx) []Problem` | `cms.Problems`: `skriveri:doctor`, the dashboard, `content_problems` | — |
| `Exporter` | `Export(ctx, dir) (ExportResult, error)` | `skriveri:export`, after the content is written | — |
| `PublicRouter` | `PublicRoutes(route, register)` | `cms.Routes` and `cms.ContentRoutes` | One set of routes at `/` |
| `PublicURLer` | `PublicURL(ctx, site, col, path) string` | Every entry and term URL | The route's path |
| `PublicPager` | `PublicEntry(r, *SiteEntry, *PublicEntryPage) error` | `Show` and `ShowPage`, before the page renders | — |
| `SubmissionChecker` | `CheckSubmission(ctx, *SubmissionCheck) error` | Every form submission, before validation, after the restrictions and the honeypot; see [Forms](#forms) | Nothing more is checked |
| `SubmissionListener` | `FormSubmitted(ctx, form, submission) error` | Every submission once it is finalised; see [Forms](#forms) | — |
| `FormConnectorProvider` | `FormConnectors() []FormConnector` | Whenever a form's connectors are used; see [Forms](#forms) | `email` and `webhook` |
| `FormConfigurer` | `FormConfigFields(form) []FormConfigSection` | A form's settings and `config:`; see [Forms](#forms) | A form has no `config` keys |

The signatures are in `extension.go`, with doc comments that are the reference; this page is the guide.

## Abilities

The service layer names what each call is about to do as an `Ability`, and asks every installed `Authorizer` before it acts. Every one must allow it; the first refusal fails the call.

```go
type Ability struct {
    Action string // view, create, edit, delete, publish, upload, manage, configure, submit, prune, reindex
    Kind   string // entries, terms, globals, assets, asset folders, problems,
                  // collections, global sets, taxonomies, revisions, forms,
                  // submissions, search
    Handle string // the collection, taxonomy, global set, or form, or ""
}
```

`Ability.String()` words it: `edit blog entries`, `upload assets`, `create collections`. The calls and what they ask:

- **Entries:** `view` (reading a collection, its blueprint, its entries), `create`, `edit`, `delete`, and `publish`, which every save that publishes, unpublishes, or changes a published entry asks as well as `create` or `edit`. So a context allowed `edit` but not `publish` writes drafts only.
- **Terms:** `view`, `edit` (saving, renaming, merging), `delete`. **Global values:** `view`, `edit`.
- **Blueprints** require `manage` for reading or changing Structure, including collections, global sets and reusable fieldsets. Use `skriveri.StructureAbility()` for this site-wide administrative permission.
- **Assets:** `view`, `upload`, `delete`; **asset folders:** `manage`. **Problems:** `view`.
- **Collections, global sets, taxonomies:** `create`. **Revisions:** `prune`. **Search:** `reindex` (`skriveri:search:reindex`). Restoring a revision asks what the equivalent save asks.
- **Live preview:** it asks what saving the entry asks, and nothing of its own (see [Live preview](#live-preview)).
- **Forms:** `create`, and `configure` on a form. **Submissions**, with the form as the handle: `view` (reading a form and its submissions, and exporting them), `edit` (marking as spam, making fake ones), `delete`, and `submit`, which the public route asks with no actor. See [Forms](#forms).

Lists leave out what the context may not `view` (collections, global sets, taxonomies in the panel's nav and in `list_collections`) instead of failing.

A refusal is a `*skriveri.ForbiddenError` (`content.ForbiddenError`): `Permission` names what is missing, in the extension's own words, and `Collection`, `Taxonomy`, `Site`, and `Action` what the call was about. The panel answers it with `403` and its `Forbidden` page, the console with the message, and the MCP server with the code `forbidden` and the fields as details. Any other error fails the call as it is.

Who acts is up to the extension: the panel puts the user `Config.User` describes in the request's context (`skriveri.ActorFrom`), and an extension's `PanelMiddleware` or `MCPContext` adds what else it needs, such as the user's roles. The core never interprets the actor. With an `Authorizer` installed, the panel's shared `can` prop says what the user may do; without one it is absent and the panel shows everything.

`cms.Authorize(ctx, a)` and `cms.Can(ctx, a)` ask the installed Authorizers from code of your own.

## Sites

Storage is site-aware whether or not anything uses it: an entry has a `Site` and an `Origin` (the entry it translates), slugs are unique per collection and site, a global set has values per site, and the revisions of global values name their site. The default site is stored as `""`. Collections and global sets have a `sites` list, which the core reads and keeps but gives no meaning to.

A `SiteScoper` gives sites a meaning:

- `ScopeSite(ctx, site)` returns the storage form of the site a call names: `""` for the site the context works in, a site as callers name it (such as `"no"`), or `content.AllSites` for every site. It refuses a site that doesn't exist, or that the context may not work in.
- `AllowSite(ctx, site)` checks a site in its storage form, such as the site of an entry found by ID. The revisions of an entry are checked against its site, and once it is deleted against the site in its newest revision.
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

- The [Content API](content-api.md) uses the same `PublicRouter` to scope its entry routes by site and collection. The names are `skriveri.content.index` and `skriveri.content.show` with the site prefix after `skriveri.content.` when supplied.
- A `PublicRouter` decides how `cms.Routes` adds the routes: it calls `register(router, name, in)` once per router, with a name prefix after `skriveri.site.` (`""` for the first) and a filter of the collections that belong (nil for all).
- A `PublicURLer` decides where content is: it gets the entry's site (storage form), its collection (nil for a term page), and the route's path, and returns the URL, or `""` for no page. `Entry.URL`, `EntryURL`, and the term URLs use it.
- A `PublicPager` adds to the pages `Show` and `ShowPage` render: with `page.Head`, it may merge into the head (`head.Merge`); with `page.Props` (an Inertia page), it may add props. `SiteEntry.Shows(other)` says whether the page would show another entry (published, not in the future), for links to related entries.

View functions of an extension's own are registered in its `Register` with `app.ViewFuncs`. Name them `skriveri*`.

## Live preview

A [live preview](rendering.md#live-preview) shows an entry's public page with values that are not saved. It adds no hook and no `Ability` of its own: it asks the hooks you already have for what a save would ask, so a rule an extension adds to saving holds for previews too.

- **Abilities.** `StartPreview` and `UpdatePreview` ask what a save of the entry with that status asks: `create` on the collection's entries for an entry that was never saved, or `edit` for a stored one, and `publish` as well when the entry is published before or after (a preview of an entry never saved, with no status, is a draft; one of a stored entry has the stored entry's status). `CanPreview` asks the same, and it is what the edit page's `preview` prop uses, so a site scoper that refuses an entry's site also turns the Preview button off with a reason. With the fake extension the tests use, whose roles give `create` and `edit` but not `publish` on a collection, such a user may preview a draft and is refused `publish news entries` for a published page, and one who may only `view` is refused `create` or `edit`. `UpdatePreview` and `EndPreview` accept the actor who started the preview (the same non-empty actor ID) and anyone else who may save the entry; an update asks what saving asks for its status again, even of its owner. `view` is not asked.
- **When the page is shown.** A public request that carries `skriveri_preview` for a live preview runs the control panel's gate (`Config.Authorize`) and then every extension's `PanelMiddleware`, as a panel request does, and the context they give is what the ability check uses: an extension that puts a user's roles or a site in the context from its panel middleware does so here too. The response of that run is thrown away, and a request they refuse gets the page as visitors see it, with no sign a preview exists. Keep a `PanelMiddleware` free of effects that matter to a response, since it runs on a request that is not a panel page; a request whose token is malformed or names no preview does not run it. The actor must be allowed to save the entry as previewed, as it is now: the roles the actor had when the preview started do not matter.
- **`EntryChecker`.** Every start and update runs the checkers with an `EntryCheck` as a save does: `Entry` is a copy of the entry as the preview shows it (its values normalised with the blueprint), and `Previous` is the stored entry, or nil for one never saved. A checker's **error refuses the preview**. What it reports with `check.Fail` is **advisory**: those problems come first in the preview's `Problems` (the panel's note, an agent's `problems`) and the preview still shows. For a new entry, the `Site` a checker leaves on `check.Entry` is the site the preview keeps. Checkers do not run again when the page is shown.
- **Site scoping.** A new entry's site is what the checkers leave on it, passed through the `SiteScoper`'s `ScopeSite`, and kept with the preview; a site the context may not work in refuses the start with `forbidden`. A stored entry's site is its own, which `AllowSite` checks, and a previewed page is shown only on that site's URLs: a preview started on one site is not shown on another's. When the page is shown, the panel middleware's context has to be allowed in that site, as a save would be.
- **URLs.** The preview's link is `EntryURL`'s: a `PublicURLer` that puts a prefix or a host on entry URLs puts it on the link, and one that returns `""` for the entry gives `preview_no_url`.

The `PublicPager` and the other public-site hooks run for a previewed page as they do for any page.

## Forms

[Forms](forms.md) have hooks of their own, and three places to add things.

- A **`SubmissionChecker`** looks at a visitor's submission before it is validated, for every form, after the restrictions and the honeypot (and not at all when the honeypot caught it). `CheckSubmission(ctx, check)` gets `check.Form`, `check.Data` (what the visitor sent, a copy), and `check.Extra` (the request's other keys, such as a CAPTCHA's response, which are never stored). It calls `check.Fail(problems...)` to add field errors to the submission's own, `check.Discard(reason)` to drop it, answered as a success, and kept nowhere, or `check.MarkSpam(reason)` to keep it as spam when the form stores (the visitor again sees a success). An error it returns stops the submission and fails it with that error.
- A **`SubmissionListener`** hears of each submission once it is finalised, kept and sent to its connections, and of one marked as not spam when that finalises it. `FormSubmitted(ctx, form, submission)` gets copies. It is not told of spam. An error doesn't fail the submission: it is logged, and the last ten are listed by `cms.Problems`.
- A **`FormConnectorProvider`** adds connectors: `FormConnectors()` is asked each time connectors are used, so the list may depend on what the extension has set up since `Register`. A handle that is taken is not used, the first one wins, and `cms.Problems` reports it. An application adds its own with `Config.FormConnectors`; a duplicate handle there, or the handle of `email` or `webhook`, fails the start.
- A **`FormConfigurer`** adds settings to forms: `FormConfigFields(form)` returns `[]skriveri.FormConfigSection{{Display, Fields}}`, fields described like a blueprint's, which the form's settings page shows and which are stored under the form's `config:`. They are validated when a form is saved, and a `config` key no installed extension describes is refused. `form` is `""` for a form that isn't made yet.
- **Abilities.** `skriveri.FormAbility(action, form)` is `forms`: `create` (no handle), and `configure` on a form (changing or deleting it). `skriveri.SubmissionAbility(action, form)` is `submissions` with the form as its handle: `view` (reading a form, its submissions, and exporting them), `edit` (marking spam, making fake ones), `delete`, and `submit`, which the public route asks with no actor, so an extension can close forms or hold them to a rule. Words: `configure contact forms`, `view contact submissions`.
- **Field types** that visitors may fill: `Config.FormFieldTypes` takes `content.FormFieldType` values, which add to the 26 built-in types, or replace one of the same name. The interface is `content.FieldType` (`Name`, `Describe`, `Normalize`, `Schema`) plus `Input`, `Coerce` (an HTML post's strings to the value `Normalize` takes), `Display` (a stored value in words, for emails and exports), and `Fake` (a plausible value drawn from the given `*rand.Rand`, and nothing else random). A type that checks its config implements `content.ConfigChecker`. Its view is `resources/views/skriveri/form/fields/<name>.html` in the application (see [Rendering](rendering.md#changing-the-markup)).
- **Exporters:** `Config.FormExporters` takes values with `Handle`, `Title`, `Extension`, `ContentType`, and `Export(ctx, data, w)`. `data.Rows` yields each submission with its stored and worded values, a page at a time; write as you read. `skriveri:submissions:export --format <handle>` and the panel then offer it.

### Connectors

A connector has a `Handle`, `Title`, and `Description`, describes one connection's settings with `Settings(form)`, and sends a submission with `Deliver(ctx, delivery)`. `Settings` returns `content.Field` values, which are checked when a form is saved and drawn by the control panel with its own components, so a connector needs no JavaScript. Besides the content field types there are three for settings: `form_addresses` (email addresses, `Name <address>`, or `field:<handle>` for an email field of the form), `form_template` (text with `{{handle}}` tokens, and a `markdown` option; the connector replaces the tokens itself, as the built-in email connector does), and `form_url` (a URL). A setting must not be named `id`, `enabled`, or `if`: those are the connection's own.

`Deliver` gets a `skriveri.FormDelivery`: the `Form` as it is now, the `Submission`, the connection's validated `Settings`, `Fields` (the fields that apply to the submission, in form order, each with `Handle`, `Label`, `Type`, `Value`, and `Display`), `Files` (the uploads still kept, with `Open`), the `Attempt`, and the `ConnectionID`. A returned error is a failure that is tried again, up to three attempts, with waits of 10 seconds, 1 minute, 5 minutes, and 15 minutes; a connector sets another number by implementing `Attempts() int`. Return `skriveri.PermanentDelivery(err)` for one that will not get better, such as a rejected key, and the job fails at once. A connector that needs setting up, such as one whose service needs a key, implements `Configured() (ok bool, hint string)`, and `skriveri:doctor` reports it with the hint when it is not.

The job reads the connection from the form when it runs, so a connection removed or switched off since is skipped (`skriveri.ErrConnectionGone`). Settings and URLs a connector reaches are the connector's to guard: the built-in webhook refuses non-public addresses, and one that posts to an address an editor can type should too.

### A worked example: a push notification

A connector that sends a one-line notification to an [ntfy](https://ntfy.sh) topic, which an editor chooses per form. The server comes from the application, not from the form.

```go
// ntfy.go
type Ntfy struct {
    Server string // such as "https://ntfy.example.com"
    Client *http.Client
}

func (Ntfy) Handle() string      { return "ntfy" }
func (Ntfy) Title() string       { return "Push notification" }
func (Ntfy) Description() string { return "Sends a one-line notification to an ntfy topic." }

// Configured makes skriveri:doctor say what is missing.
func (n Ntfy) Configured() (bool, string) {
    if n.Server == "" {
        return false, "Set Server on the Ntfy connector in bootstrap/app.go."
    }

    return true, ""
}

func (Ntfy) Settings(form *content.Form) []content.Field {
    return []content.Field{
        {Handle: "topic", Type: "text", Display: "Topic", Required: true},
        {Handle: "message", Type: "form_template", Display: "Message",
            Instructions: "Write {{handle}} for a field's value."},
    }
}

func (n Ntfy) Deliver(ctx context.Context, d skriveri.FormDelivery) error {
    topic, _ := d.Settings["topic"].(string)
    text, _ := d.Settings["message"].(string)
    if text == "" {
        text = "New submission to " + d.Form.Handle
    }
    // The template reaches a connector as it was written: it fills in
    // the {{handle}} tokens itself, here with the values in words.
    pairs := make([]string, 0, 2*len(d.Fields))
    for _, f := range d.Fields {
        pairs = append(pairs, "{{"+f.Handle+"}}", f.Display)
    }
    text = strings.NewReplacer(pairs...).Replace(text)

    req, err := http.NewRequestWithContext(ctx, http.MethodPost,
        n.Server+"/"+url.PathEscape(topic), strings.NewReader(text))
    if err != nil {
        return skriveri.PermanentDelivery(err)
    }
    resp, err := n.Client.Do(req)
    if err != nil {
        return err // tried again
    }
    defer resp.Body.Close()
    if resp.StatusCode == http.StatusUnauthorized {
        return skriveri.PermanentDelivery(fmt.Errorf("skriveri: ntfy refused the request: check the server's access"))
    }
    if resp.StatusCode >= 300 {
        return fmt.Errorf("skriveri: ntfy answered %s", resp.Status)
    }

    return nil
}
```

Install it where the application builds the CMS:

```go
cms := skriveri.New(func(cfg *skriveri.Config) {
    cfg.FormConnectors = []skriveri.FormConnector{
        Ntfy{Server: "https://ntfy.example.com", Client: http.DefaultClient},
    }
})
```

and a form uses it:

```yaml
connections:
  ntfy:
    - id: 01M9J9VSMHD62VQA446E906C2E
      message: "{{name}} wrote in"
      topic: contact
```

## A field type with fields of its own

`Config.FieldTypes` adds [content field types](architecture.md#content-model) to the built-in ones (`skriveri.New(func(cfg *skriveri.Config) { cfg.FieldTypes = append(cfg.FieldTypes, links.Type{}) })`). A type that holds the values of other fields, as `group`, `grid`, and `replicator` do, is a `content.CompoundType`: a `content.FieldType` (`Name`, `Describe`, `Normalize`, `Schema`) with three more methods:

| Method | Does |
| --- | --- |
| `Shape() content.CompoundShape` | Says how the value is laid out: `ShapeGroup` (a `map[string]any` of the field's `fields`), `ShapeGrid` (a list of such maps, the rows), or `ShapeReplicator` (a list of maps tagged with `type`, one of the field's `sets`). It does not depend on the field. |
| `NormalizeWith(types, field, value)` | Checks a non-nil value and returns it in canonical form, normalising each child with its own type from `types`. On failure it returns a `*content.ValidationError` whose errors' `Field` are paths relative to the value (`""` for the value itself, `city`, `2.caption`), or a `*content.FieldError`. |
| `SchemaWith(types, field)` | Returns the JSON Schema of the value, describing each child with its own type from `types`. |

`Normalize` and `Schema` of the interface get no registry, so a type that has none returns an error and an empty schema: every caller in Skriveri that holds a compound type calls `NormalizeWith` and `SchemaWith` instead (`FieldTypes.Normalize(field, value)` does it for you). Build the two methods on the helpers the built-in types are built on:

| Helper | For |
| --- | --- |
| `content.NormalizeCompound(types, shape, field, value)` | Normalises a value of a shape as the built-in types do: every child by its type, empty values left out, limits applied, every failure listed by path. Add your own rules to what it returns. |
| `content.CompoundSchema(types, shape, field)` | The JSON Schema of a value of a shape. |
| `content.DescribeCompound(shape, field)` | A sentence saying what a valid value looks like, for `Describe` and for error messages. |
| `content.CheckCompoundConfig(shape, field)` | Checks the shape's config (`min_rows`, `max_rows`, `max_sets`); call it from `CheckConfig` if the type implements `content.ConfigChecker`. |

`Blueprint.Check`, `Validate`, and `JSONSchema`, the walkers, both storage drivers, the revisions' diff, and the references code use only that interface, so a type you register works wherever a built-in one does:

- **Blueprints.** A field of your type lists `fields:` (a group or grid shape) or `sets:` (a replicator shape) as the built-in ones do, and `Blueprint.Check` applies the same rules to them: handles, nesting at most 4 deep, and the reserved `type` and `enabled` in a set.
- **Storage.** Both drivers store any compound type, because its value has one of the three shapes: the flat-file driver writes the keys in the blueprint's order and nested dates as dates, the database driver keeps JSON, and both read the value back through `NormalizeWith`. A condition or order on the field is answered in memory by the database driver, as for any compound field.
- **Errors.** The paths of your errors are made absolute for you (`links.2.label`), in the panel (`data.links.2.label`), the console, and MCP.
- **The control panel.** The panel's `blueprint` describes the field by its shape: besides `handle`, `type`, `display`, `instructions`, `required`, and `config` it carries `shape` (`"group"`, `"grid"`, or `"replicator"`) and the child `fields` (group and grid shapes) or `sets` (replicator), as for the built-in types. The panel has no component for your type's name, so it edits the field with the one for its shape; register a component of your own for the type to replace it. Its validation messages ("Add at least one row.", "Use 3 rows or fewer."), its history diff (by row, set, or field), and the one-line summaries in the console and the history follow the shape too. A rule of your own keeps the message your `NormalizeWith` gives it.

### A worked example: a links field

A `links` field is a grid of labelled links in which no label is used twice. The blueprint lists the row's fields, so an application can add a `target` or an `icon` to its rows without changing the type; the type adds one rule on top of the grid's own.

```go
package links

import (
	"errors"
	"fmt"

	"github.com/caskstack/skriveri/content"
)

// Type is the "links" field type.
type Type struct{}

func (Type) Name() string                 { return "links" }
func (Type) Shape() content.CompoundShape { return content.ShapeGrid }

func (Type) Describe(f content.Field) string {
	return content.DescribeCompound(content.ShapeGrid, f) + "; no two rows may share a label"
}

// Normalize and Schema are called by code that has no registry; Skriveri
// calls NormalizeWith and SchemaWith.
func (Type) Normalize(content.Field, any) (any, error) {
	return nil, errors.New("links: normalise with NormalizeWith")
}

func (Type) Schema(content.Field) map[string]any { return map[string]any{"type": "array"} }

func (Type) CheckConfig(f content.Field) error {
	return content.CheckCompoundConfig(content.ShapeGrid, f)
}

func (Type) SchemaWith(types *content.FieldTypes, f content.Field) map[string]any {
	return content.CompoundSchema(types, content.ShapeGrid, f)
}

func (Type) NormalizeWith(types *content.FieldTypes, f content.Field, v any) (any, error) {
	out, err := content.NormalizeCompound(types, content.ShapeGrid, f, v)
	if err != nil {
		return nil, err
	}
	rows, _ := out.([]any)
	first := map[string]int{}
	var failed content.ValidationError
	for i, row := range rows {
		label, _ := row.(map[string]any)["label"].(string)
		if label == "" {
			continue
		}
		if j, taken := first[label]; taken {
			failed.Errors = append(failed.Errors, content.FieldError{
				Field:   fmt.Sprintf("%d.label", i),
				Rule:    "label_taken",
				Message: fmt.Sprintf("is %q, which row %d already uses; give each row its own label", label, j),
				Params:  map[string]any{"first": j},
			})
			continue
		}
		first[label] = i
	}
	if len(failed.Errors) > 0 {
		return nil, &failed
	}

	return out, nil
}
```

Register it, and use it in a blueprint:

```yaml
# content/blueprints/page.yaml
title: Page
fields:
  - {handle: title, type: text, required: true}
  - handle: links
    type: links
    config: {max_rows: 8}
    fields:
      - {handle: label, type: text, required: true}
      - {handle: url, type: text, required: true}
```

A page with the label `Docs` in two rows is refused with one error, `links.1.label` (rule `label_taken`, params `{first: 0}`), which the panel shows as `data.links.1.label`. The type's own rule runs after the grid's checks pass: a first row with no `url` is `links.0.url`, and a ninth row is `links` with the rule `max_rows`.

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

A freeze stops every change to entries and global values while `SKRIVERI_FREEZE_UNTIL` is in the future: before a launch, during an audit. Reading is unaffected. It is in the core's tests, as `extension_example_test.go`, so it stays correct.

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

Installed with `NewFreeze(cms)` after `cms` in the packages, a save in the panel answers the `Forbidden` page naming "a change after the freeze (…)", `skriveri:global:set --if-version "$version" --json` fails with the code `forbidden`, `create_entry` returns a `forbidden` tool error, and `skriveri:doctor` reports the freeze. No core code knows about it.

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

## Navigation permissions

An authorizer receives `NavigationAbility(content.ActionCreate, "")` to create a menu, then view, edit and delete with the menu handle. Apply site scope through `SiteScoper`. An entry link also requires permission to view that entry. The panel lists only visible menus. Public views call `PublicNavigation` using the request context.

Custom implementations of `storage.Store` must now implement `Navigations() storage.NavigationRepository`. Delegate to the configuration store as the built-in database driver does. No database migration is required.

## Page trees

Implement `PageTrees() storage.PageTreeRepository` on custom stores. The database driver delegates to its configuration store. The panel, service, commands and MCP tools check the active site and the collection's entry view permission. Reordering additionally requires entry edit permission. This can change public URLs immediately. A write that changes which published pages a hidden ancestor covers also asks for entry publish permission, because it takes pages off the public site or puts them back. Review who may edit a collection before enabling its tree.

A public URL extension receives the assembled nested path. When mounting routes by hand, capture the complete slug path with `{slug...}` and pass it to the normal show handler.
