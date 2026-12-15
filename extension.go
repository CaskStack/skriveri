package skriveri

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"slices"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/console"
	"go.laravel.com/inertia"
	"go.laravel.com/routing"
	"go.laravel.com/validation"
	"go.laravel.com/web"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/mcp"
	"github.com/caskstack/skriveri/storage"
)

// Extensions. An extension changes what Skriveri does from the inside:
// who may do what, which part of the content a call works in, what the
// control panel, the console, the MCP server, and the public site show.
// It is a value that implements [Extension] and any of the hook
// interfaces below; [CMS.Extend] installs it. An extension that also
// needs routes, commands, views, or migrations of its own is a Laravel
// package as well, and adds them through its own Register. See
// docs/extensions.md.
//
// With no extension installed, every hook has a default that keeps
// Skriveri as it is: every call is allowed, content is in one site, and
// nothing is added.

// Extension is a value that extends a CMS. It implements any of the hook
// interfaces: [Authorizer], [SiteScoper], [EntryChecker], [GlobalPlacer],
// [EntryPresenter], [GlobalPresenter], [PanelMiddleware], [PanelRoutes],
// [PanelSharer], [PanelPager], [CommandFlagger], [MCPExtender],
// [ProblemReporter], [Exporter], [PublicRouter], [PublicURLer],
// [PublicPager], [SubmissionChecker], [SubmissionListener],
// [FormConnectorProvider], and [FormConfigurer].
type Extension interface {
	// ExtensionName names the extension in messages, such as "audit".
	ExtensionName() string
}

// Extend installs extensions. Call it before the application starts,
// typically from the extension's own constructor, which receives the
// CMS:
//
//	cms := skriveri.New()
//	audit := auditlog.New(cms) // calls cms.Extend(audit)
//
// Extensions run in the order they were installed. Installing the same
// value twice installs it once. At most one installed extension may be a
// [SiteScoper], a [GlobalPlacer], or a [PublicRouter]; Register fails
// otherwise.
func (c *CMS) Extend(exts ...Extension) {
	for _, e := range exts {
		if e != nil && !slices.Contains(c.extensions, e) {
			c.extensions = append(c.extensions, e)
		}
	}
}

// Extensions returns the installed extensions, in order.
func (c *CMS) Extensions() []Extension {
	return slices.Clone(c.extensions)
}

// checkExtensions checks, at Register, that at most one extension takes
// each hook that only one may take.
func (c *CMS) checkExtensions() error {
	one := func(what string, is func(Extension) bool) error {
		var names []string
		for _, e := range c.extensions {
			if is(e) {
				names = append(names, e.ExtensionName())
			}
		}
		if len(names) > 1 {
			return fmt.Errorf("skriveri: the extensions %s are each a %s, and only one may be: install one of them", strings.Join(names, ", "), what)
		}
		return nil
	}
	if err := one("SiteScoper", func(e Extension) bool { _, ok := e.(SiteScoper); return ok }); err != nil {
		return err
	}
	if err := one("GlobalPlacer", func(e Extension) bool { _, ok := e.(GlobalPlacer); return ok }); err != nil {
		return err
	}

	return one("PublicRouter", func(e Extension) bool { _, ok := e.(PublicRouter); return ok })
}

// hooks returns the installed extensions that implement T.
func hooks[T any](c *CMS) []T {
	var out []T
	for _, e := range c.extensions {
		if h, ok := e.(T); ok {
			out = append(out, h)
		}
	}

	return out
}

// hook returns the first installed extension that implements T.
func hook[T any](c *CMS) (T, bool) {
	for _, e := range c.extensions {
		if h, ok := e.(T); ok {
			return h, true
		}
	}
	var zero T

	return zero, false
}

// The kinds of [Ability].
const (
	// AbilityEntries is an action on a collection's entries: view,
	// create, edit, delete, or publish ([content.EntryAction]).
	AbilityEntries = "entries"
	// AbilityTerms is an action on a taxonomy's terms: view, edit, or
	// delete ([content.TermAction]).
	AbilityTerms = "terms"
	// AbilityGlobals is an action on a global set's values: view or edit.
	AbilityGlobals = "globals"
	// AbilityAssets is an action on assets: view, upload, or delete.
	AbilityAssets = "assets"
	// AbilityAssetFolders is managing asset folders: creating and
	// deleting them, and uploading into one that does not exist.
	AbilityAssetFolders = "asset folders"
	// AbilityProblems is seeing what is wrong with the content.
	AbilityProblems = "problems"
	// AbilityCollections is creating collections.
	AbilityCollections = "collections"
	// AbilityGlobalSets is creating global sets.
	AbilityGlobalSets = "global sets"
	// AbilityTaxonomies is creating taxonomies.
	AbilityTaxonomies = "taxonomies"
	// AbilityRevisions is pruning revisions.
	AbilityRevisions = "revisions"
	// AbilitySearch is maintaining the search index: reindex.
	AbilitySearch = "search"
	// AbilityNavigation is creating menus, or viewing, editing or deleting one by handle.
	AbilityNavigation = "navigation"
	// AbilityForms is an action on forms: create, and with a form as its
	// handle, configure (change its definition, delete it).
	AbilityForms = "forms"
	// AbilitySubmissions is an action on a form's submissions, with the
	// form as its handle: view, edit (mark as spam or not), delete, or
	// submit (the visitor's call, usually with no actor).
	AbilitySubmissions = "submissions"
)

// Ability is one thing a call to the service layer is about to do, which
// an [Authorizer] allows or refuses: an action, on a kind of thing, and
// for entries, terms, and global sets the handle of the collection,
// taxonomy, or set. The service layer asks before it acts:
//
//   - entries: view (reading a collection, its blueprint, and its
//     entries), create, edit, delete, and publish, which every save that
//     publishes an entry, unpublishes one, or changes a published one asks
//     for as well as create or edit;
//   - terms: view, edit (saving, renaming, and merging), and delete;
//   - globals: view and edit;
//   - assets: view, upload, and delete; asset folders: manage;
//   - problems: view;
//   - collections, global sets, and taxonomies: create; revisions: prune;
//     search: reindex;
//   - navigation: create, and view, edit, or delete by handle;
//   - forms: create, and configure on a form; submissions, with the form
//     as the handle: view (reading a form, its submissions, and exporting
//     them), edit (marking as spam, making fake ones), delete, and submit,
//     which the public site asks with no actor.
type Ability struct {
	// Action is what the call does, such as "view", "edit", "publish",
	// "upload", "manage", "create", or "prune".
	Action string
	// Kind is what it does it to: one of the Ability constants.
	Kind string
	// Handle is the collection, taxonomy, or global set, or "".
	Handle string
}

// String names the ability in words, such as "edit blog entries",
// "upload assets", "manage asset folders", or "create collections".
func (a Ability) String() string {
	if a.Handle == "" {
		return a.Action + " " + a.Kind
	}

	return a.Action + " " + a.Handle + " " + a.Kind
}

// EntryAbility returns the ability of an action on a collection's entries.
func EntryAbility(action content.EntryAction, collection string) Ability {
	return Ability{Action: string(action), Kind: AbilityEntries, Handle: collection}
}

// TermAbility returns the ability of an action on a taxonomy's terms.
func TermAbility(action content.TermAction, taxonomy string) Ability {
	return Ability{Action: string(action), Kind: AbilityTerms, Handle: taxonomy}
}

// GlobalAbility returns the ability of an action (view or edit) on a
// global set's values.
func GlobalAbility(action content.EntryAction, set string) Ability {
	return Ability{Action: string(action), Kind: AbilityGlobals, Handle: set}
}

// NavigationAbility returns the ability to create menus (empty handle)
// or to view, edit or delete the named menu.
func NavigationAbility(action content.EntryAction, handle string) Ability {
	return Ability{Action: string(action), Kind: AbilityNavigation, Handle: handle}
}

// FormAbility returns the ability of an action on a form: create with no
// handle, or configure on the form with its handle.
func FormAbility(action content.EntryAction, form string) Ability {
	return Ability{Action: string(action), Kind: AbilityForms, Handle: form}
}

// SubmissionAbility returns the ability of an action (view, edit, delete,
// or submit) on a form's submissions.
func SubmissionAbility(action content.EntryAction, form string) Ability {
	return Ability{Action: string(action), Kind: AbilitySubmissions, Handle: form}
}

// Authorizer decides whether the context of a call may do what it is
// about to do. Every installed Authorizer must allow an ability for the
// call to go ahead; with none, every call is allowed.
type Authorizer interface {
	// Authorize returns nil to allow the ability, and otherwise the error
	// the call fails with: a *ForbiddenError for a refusal, which the
	// control panel answers with 403, the MCP server with the code
	// forbidden, and the console with its message. Any other error fails
	// the call as it is, such as a configuration that cannot be read.
	Authorize(ctx context.Context, a Ability) error
}

// Authorize returns nil when every installed [Authorizer] allows an
// ability in ctx, and otherwise the first refusal.
func (c *CMS) Authorize(ctx context.Context, a Ability) error {
	for _, h := range hooks[Authorizer](c) {
		if err := h.Authorize(ctx, a); err != nil {
			return err
		}
	}

	return nil
}

// Can reports whether ctx may do an ability; see [CMS.Authorize].
func (c *CMS) Can(ctx context.Context, a Ability) bool {
	return c.Authorize(ctx, a) == nil
}

// authorizes reports whether an Authorizer is installed, so the panel
// says what its user may do.
func (c *CMS) authorizes() bool {
	_, ok := hook[Authorizer](c)

	return ok
}

// allowed reports whether ctx may do a, returning a refusal as false and
// any other error as an error, for the lists that leave out what the
// context may not see.
func (c *CMS) allowed(ctx context.Context, a Ability) (bool, error) {
	err := c.Authorize(ctx, a)
	var ferr *ForbiddenError
	switch {
	case err == nil:
		return true, nil
	case errors.As(err, &ferr):
		return false, nil
	}

	return false, err
}

// SiteScoper partitions content by site. Entries, global values, and the
// revisions of global values carry a site in storage
// ([content.Entry.Site]): an empty site is the default one, which is the
// only one there is without a SiteScoper. A SiteScoper decides which site
// each call works in, and who may work in which.
type SiteScoper interface {
	// ScopeSite returns the storage form of the site a call works in,
	// given the site it names: "" for the site its context works in, a
	// site as callers name it, or [content.AllSites] for every site. It
	// refuses a site that does not exist or that the context may not work
	// in.
	ScopeSite(ctx context.Context, site string) (string, error)
	// AllowSite returns nil when the context may work in a site, given in
	// its storage form, such as the site of an entry it found by ID, and
	// otherwise the error to fail with.
	AllowSite(ctx context.Context, site string) error
	// InSite returns ctx working in a site, given in its storage form.
	InSite(ctx context.Context, site string) context.Context
}

// scopeSite returns the storage form of the site a call names; see
// [SiteScoper.ScopeSite]. Without a SiteScoper, it is the site as named:
// "" is the default site.
func (c *CMS) scopeSite(ctx context.Context, site string) (string, error) {
	if s, ok := hook[SiteScoper](c); ok {
		return s.ScopeSite(ctx, site)
	}

	return site, nil
}

// scopeQuery returns q with its site scoped; see scopeSite.
func (c *CMS) scopeQuery(ctx context.Context, q content.EntryQuery) (content.EntryQuery, error) {
	site, err := c.scopeSite(ctx, q.Site)
	if err != nil {
		return q, err
	}
	q.Site = site

	return q, nil
}

// checkSite checks that ctx may work in a site, in its storage form.
// Without a SiteScoper, it may.
func (c *CMS) checkSite(ctx context.Context, site string) error {
	if s, ok := hook[SiteScoper](c); ok {
		return s.AllowSite(ctx, site)
	}

	return nil
}

// siteContext returns ctx working in a site, in its storage form.
func (c *CMS) siteContext(ctx context.Context, site string) context.Context {
	if s, ok := hook[SiteScoper](c); ok {
		return s.InSite(ctx, site)
	}

	return ctx
}

// EntryCheck is an entry about to be saved, which each [EntryChecker]
// checks before the service layer validates its data.
type EntryCheck struct {
	// Collection is the entry's collection.
	Collection *content.Collection
	// Entry is the entry to save, a copy the checker may change. Its Site
	// is as the caller gave it: a new entry is created in the site a
	// checker leaves there, and an existing entry keeps the site and
	// origin it has whatever the checker leaves.
	Entry *content.Entry
	// Previous is the entry as stored, or nil when Entry is new.
	Previous *content.Entry

	problems []content.FieldError
}

// Fail adds problems to the save's *content.ValidationError.
func (c *EntryCheck) Fail(problems ...content.FieldError) {
	c.problems = append(c.problems, problems...)
}

// EntryChecker checks an entry before it is saved, and may adjust it,
// such as to put a new entry in a site or to check its origin.
type EntryChecker interface {
	// CheckEntry reports what is wrong with check's entry with
	// [EntryCheck.Fail]. An error stops the save with that error.
	CheckEntry(ctx context.Context, check *EntryCheck) error
}

// GlobalPlace says where a global set's values are in one site: which
// site's values are read and saved, and which, if any, fill in the fields
// those have none of.
type GlobalPlace struct {
	// Site is the storage form of the site whose values are read and
	// saved.
	Site string
	// Inherit, when set, fills in the fields Site has no value of from
	// the values in From, and lists them in [Global.Inherited]; a save
	// stores only Site's own values, validated together with those.
	Inherit bool
	From    string
	// Refuse, when not empty, refuses saving the values here, with these
	// problems.
	Refuse []content.FieldError
}

// GlobalPlacer decides where a global set's values are in the site a call
// works in. Without one, a set's values are the site's own.
type GlobalPlacer interface {
	// PlaceGlobal returns where set's values are in site, in its storage
	// form.
	PlaceGlobal(ctx context.Context, set *content.GlobalSet, site string) GlobalPlace
}

// placeGlobal returns where set's values are in site.
func (c *CMS) placeGlobal(ctx context.Context, set *content.GlobalSet, site string) GlobalPlace {
	if p, ok := hook[GlobalPlacer](c); ok {
		return p.PlaceGlobal(ctx, set, site)
	}

	return GlobalPlace{Site: site}
}

// The surfaces an entry or global set is presented on.
const (
	// SurfacePanel is the control panel's pages.
	SurfacePanel = "panel"
	// SurfaceAPI is the console's --json output and the MCP tools.
	SurfaceAPI = "api"
	// SurfacePublic is the public site's Inertia props.
	SurfacePublic = "public"
	// SurfaceConsole is the console's tables: skriveri:entry shows a row
	// for each key added to an empty map on it.
	SurfaceConsole = "console"
)

// EntryPresenter adds to an entry's JSON on a surface.
type EntryPresenter interface {
	// PresentEntry adds keys to out, the JSON of e on surface (one of the
	// Surface constants). Skriveri's own keys are already in out.
	PresentEntry(ctx context.Context, surface string, e *content.Entry, out map[string]any)
}

// GlobalPresenter adds to a global set's JSON on a surface.
type GlobalPresenter interface {
	// PresentGlobal adds keys to out, the JSON of g on surface.
	PresentGlobal(ctx context.Context, surface string, g *Global, out map[string]any)
}

// presentEntry runs the EntryPresenters on out.
func (c *CMS) presentEntry(ctx context.Context, surface string, e *content.Entry, out map[string]any) map[string]any {
	for _, h := range hooks[EntryPresenter](c) {
		h.PresentEntry(ctx, surface, e, out)
	}

	return out
}

// presentGlobal runs the GlobalPresenters on out.
func (c *CMS) presentGlobal(ctx context.Context, surface string, g *Global, out map[string]any) map[string]any {
	for _, h := range hooks[GlobalPresenter](c) {
		h.PresentGlobal(ctx, surface, g, out)
	}

	return out
}

// PanelMiddleware adds middleware to the control panel's routes. It runs
// after the panel's gate, which has put the user in the request's
// context as the actor (see [WithActor]), and before the panel's Inertia
// middleware, in the order the extensions were installed.
type PanelMiddleware interface {
	PanelMiddleware() []web.Middleware
}

// PanelRoutes adds routes to the control panel, inside its gate and
// middleware, under its path. Name them skriveri.<something>; the
// router already prefixes "skriveri.".
type PanelRoutes interface {
	PanelRoutes(panel *routing.Router)
}

// PanelSharer adds to the props every control panel page receives, or
// changes them, such as to leave a collection out of nav.
type PanelSharer interface {
	PanelShare(r *web.Request, props inertia.Props) error
}

// The helpers below let an extension's panel routes answer as the panel's
// own do.

// PanelEntry returns the collection and the entry a panel route's
// {collection} and {entry} parameters name, or the response to answer
// with instead: 404 for an unknown collection or entry, or one the user
// may not view, and the Forbidden page or an error page otherwise.
func (c *CMS) PanelEntry(r *web.Request) (*content.Collection, *content.Entry, *web.Response) {
	return c.routeEntry(r)
}

// PanelContext returns the context a change a panel request makes runs
// in: its revisions record the user as their author, and message, when
// set, as their message.
func (c *CMS) PanelContext(r *web.Request, message string) context.Context {
	return c.panelChange(r, message)
}

// PanelInvalid answers a panel request whose input is invalid: back to the
// page with the errors, as a form's, or 422 with them as JSON.
func PanelInvalid(r *web.Request, invalid validation.Errors) *web.Response {
	return invalidResponse(r, invalid)
}

// PanelFailure answers a panel request that failed with err: the Forbidden
// page (or 403 JSON) for a refusal, 404 for something that does not
// exist, and the error page otherwise.
func (c *CMS) PanelFailure(r *web.Request, err error) *web.Response {
	if ferr := asForbidden(err); ferr != nil {
		return forbidden(r, ferr)
	}
	if errors.Is(err, storage.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	}

	return c.unavailable(r, err)
}

// PanelSentence words a message of the service layer as the panel shows
// it under a field: a sentence, capitalised and with a full stop.
func PanelSentence(msg string) string {
	return sentence(msg)
}

// ConsoleContext returns the context a change a console command makes
// runs in: its revisions record the console as their author, and
// message, when set, as their message, as the skriveri:* commands'
// --message flag does.
func ConsoleContext(ctx context.Context, message string) context.Context {
	return consoleChange(ctx, message)
}

// PanelPage is a control panel page about to be rendered.
type PanelPage struct {
	// Component is the page's Inertia component, such as "Entries/Edit".
	Component string
	// Props are the page's props, which the extension may change.
	Props inertia.Props
	// Collection is the page's collection, on the entry pages.
	Collection *content.Collection
	// Entry is the page's entry, on the edit page of an existing entry.
	Entry *content.Entry
	// Global is the page's global set, on its page.
	Global *Global
}

// PanelPager changes a control panel page before it is rendered.
type PanelPager interface {
	// PanelPage may change page's props. A non-nil response answers the
	// request instead, such as a redirect.
	PanelPage(r *web.Request, page *PanelPage) (*web.Response, error)
}

// render renders a control panel page after the PanelPagers have seen it.
func (c *CMS) render(r *web.Request, page *PanelPage) *web.Response {
	for _, h := range hooks[PanelPager](c) {
		res, err := h.PanelPage(r, page)
		if err != nil {
			return c.unavailable(r, err)
		}
		if res != nil {
			return res
		}
	}

	return inertia.Render(page.Component, page.Props)
}

// CommandFlagger adds flags to Skriveri's console commands.
type CommandFlagger interface {
	// CommandFlags adds flags to the command with a name, such as
	// "skriveri:entries", and returns what to do with them before the
	// command runs: a function that returns the context the command runs
	// in, or an error to fail with. It returns nil for a command it adds
	// nothing to.
	CommandFlags(command string, flags *flag.FlagSet) func(ctx context.Context) (context.Context, error)
}

// commandFlags is what the CommandFlaggers added to one command's flags.
type commandFlags []func(context.Context) (context.Context, error)

// extensionFlags adds the CommandFlaggers' flags to a command's.
func (c *CMS) extensionFlags(command string, flags *flag.FlagSet) commandFlags {
	var out commandFlags
	for _, h := range hooks[CommandFlagger](c) {
		if f := h.CommandFlags(command, flags); f != nil {
			out = append(out, f)
		}
	}

	return out
}

// apply returns the context the command runs in.
func (f commandFlags) apply(ctx context.Context) (context.Context, error) {
	for _, fn := range f {
		var err error
		if ctx, err = fn(ctx); err != nil {
			return ctx, err
		}
	}

	return ctx, nil
}

// extendCommands returns the commands with the CommandFlaggers' flags, or
// as they are when neither flags nor Git attribution are needed.
func (c *CMS) extendCommands(cmds []laravel.Command) []laravel.Command {
	if !c.cfg.GitEnabled && len(hooks[CommandFlagger](c)) == 0 {
		return cmds
	}
	out := make([]laravel.Command, len(cmds))
	for i, cmd := range cmds {
		out[i] = &extendedCommand{Command: cmd, cms: c}
	}

	return out
}

// extendedCommand is a command with the flags the CommandFlaggers add.
// It runs the command in the context they return; an error they return
// fails the command as the command's own errors do, as JSON when it has
// --json set.
type extendedCommand struct {
	laravel.Command
	cms   *CMS
	flags *flag.FlagSet
	ext   commandFlags
}

// Flags adds the command's flags, then the extensions'.
func (x *extendedCommand) Flags(flags *flag.FlagSet) {
	if f, ok := x.Command.(interface{ Flags(*flag.FlagSet) }); ok {
		f.Flags(flags)
	}
	x.flags = flags
	x.ext = x.cms.extensionFlags(x.Name(), flags)
}

// Arguments returns the command's arguments.
func (x *extendedCommand) Arguments() []laravel.Argument {
	if a, ok := x.Command.(interface{ Arguments() []laravel.Argument }); ok {
		return a.Arguments()
	}

	return nil
}

// Run runs the command in the context the extensions' flags give.
func (x *extendedCommand) Run(ctx context.Context, con *console.Console) error {
	ctx, err := x.ext.apply(ctx)
	if err != nil {
		asJSON := false
		if x.flags != nil {
			if f := x.flags.Lookup("json"); f != nil {
				asJSON = f.Value.String() == "true"
			}
		}
		return x.cms.FinishCommand(ctx, con, asJSON, err)
	}

	if x.cms.cfg.GitEnabled {
		ctx = context.WithValue(ctx, gitSource{}, "console")
	}
	return x.Command.Run(ctx, con)
}

// MCPExtender extends the MCP server: the context of every call it
// serves, and its tools.
type MCPExtender interface {
	// MCPContext returns the context an MCP call runs in, such as one
	// that limits what the call may do.
	MCPContext(ctx context.Context) context.Context
	// MCPExtension returns what to add to a server being built: tools, a
	// wrapper of every tool's handler, and instructions. The HTTP route's
	// server is built with the application's routes, after every
	// package's Register; skriveri:mcp builds its own when it starts.
	MCPExtension(ctx context.Context) mcp.Extension
}

// ProblemReporter adds problems to [CMS.Problems], and so to
// skriveri:doctor, the dashboard, and the content_problems tool.
type ProblemReporter interface {
	ExtensionProblems(ctx context.Context) []Problem
}

// ExportResult is what an [Exporter] added to an export.
type ExportResult struct {
	// JSON holds keys skriveri:export --json adds to its output.
	JSON map[string]any
	// Lines are lines skriveri:export prints.
	Lines []string
}

// Exporter adds to what skriveri:export writes.
type Exporter interface {
	// Export writes what the extension exports into dir, the export's
	// directory, after the content is exported.
	Export(ctx context.Context, dir string) (ExportResult, error)
}

// PublicRouter decides how [CMS.Routes] adds the public site's routes:
// register adds them to a router, and name starts their names after
// "skriveri.site.", such as "no." for a second site's ("" for the
// first). collection says whether a collection's routes belong in the
// router; nil means every collection's.
type PublicRouter interface {
	PublicRoutes(route *routing.Router, register func(route *routing.Router, name string, collection func(*content.Collection) bool))
}

// PublicURLer decides where content is on the public site.
type PublicURLer interface {
	// PublicURL returns the URL of a path on the public site for content
	// in a site, in its storage form: of an entry of col, or of a term
	// page when col is nil. An empty URL means the content has no page.
	PublicURL(ctx context.Context, site string, col *content.Collection, path string) string
}

// publicURL runs the PublicURLers over a path.
func (c *CMS) publicURL(ctx context.Context, site string, col *content.Collection, path string) string {
	for _, h := range hooks[PublicURLer](c) {
		if path == "" {
			return ""
		}
		path = h.PublicURL(ctx, site, col, path)
	}

	return path
}

// PublicEntryPage is a public page about to show an entry. [Show] and
// [ShowPage] pass one with Head set, unless the handler leaves the page's
// head alone ([WithoutHead]), so the extension may merge into the head
// with head.Merge; [ShowPage] then passes one with its Inertia props,
// which the extension may add to.
type PublicEntryPage struct {
	// Props are the Inertia props of a [ShowPage] page, or nil.
	Props map[string]any
	// Head says whether the page's head may be added to.
	Head bool
}

// PublicPager adds to the public site's pages of an entry, such as links
// to the entry in other languages.
type PublicPager interface {
	// PublicEntry adds to page, the page of e. An error fails the request.
	PublicEntry(r *web.Request, e *SiteEntry, page *PublicEntryPage) error
}

// publicPage runs the PublicPagers on a page of e.
func (c *CMS) publicPage(r *web.Request, e *SiteEntry, page *PublicEntryPage) error {
	for _, h := range hooks[PublicPager](c) {
		if err := h.PublicEntry(r, e, page); err != nil {
			return err
		}
	}

	return nil
}

// SubmissionCheck is a visitor's submission about to be validated, which
// each [SubmissionChecker] looks at: the values as the visitor sent them,
// and the other keys of the request.
type SubmissionCheck struct {
	// Form is the form's definition, a copy.
	Form *content.Form
	// Data is what the visitor sent, by field handle, before validation: a
	// copy the checker may read.
	Data map[string]any
	// Extra holds the request's other keys, such as a CAPTCHA's response,
	// which are never stored.
	Extra map[string]string

	problems  []content.FieldError
	discarded *string
	spam      *string
}

// Fail adds problems to the submission's *content.ValidationError, which
// lists them with the problems of its validation.
func (c *SubmissionCheck) Fail(problems ...content.FieldError) {
	c.problems = append(c.problems, problems...)
}

// Discard drops the submission: it is answered as a success, as spam is, and
// kept nowhere. The checkers after this one do not run.
func (c *SubmissionCheck) Discard(reason string) {
	c.discarded = &reason
}

// MarkSpam marks the submission as spam: it is answered as a success,
// stored with the status spam when the form stores (and not finalized), and
// otherwise dropped.
func (c *SubmissionCheck) MarkSpam(reason string) {
	c.spam = &reason
}

// SubmissionChecker checks a submission to a form before it is validated,
// such as to verify a CAPTCHA or ask a spam filter. It runs after the
// restrictions and the honeypot, and for every form.
type SubmissionChecker interface {
	// CheckSubmission reports what it finds with check's [SubmissionCheck.Fail],
	// [SubmissionCheck.Discard], and [SubmissionCheck.MarkSpam]. An error
	// stops the submission, which fails with it.
	CheckSubmission(ctx context.Context, check *SubmissionCheck) error
}

// SubmissionListener is told of each submission once it is finalized: kept,
// and sent to its connections. It also hears of a submission marked as not
// spam, once, when it is finalized then. It is not told of spam.
type SubmissionListener interface {
	// FormSubmitted handles a submission; form and s are copies. An error
	// does not fail the submission, which is accepted: it is logged and
	// listed by [CMS.Problems], the last ten of them.
	FormSubmitted(ctx context.Context, form *content.Form, s *content.Submission) error
}

// FormConnectorProvider adds connectors that forms may send their
// submissions to. It is asked each time the connectors are used, so the
// connectors it returns may depend on what the extension has set up since
// Register. A connector whose handle is taken is not used, and
// [CMS.Problems] reports it.
type FormConnectorProvider interface {
	FormConnectors() []FormConnector
}

// FormConfigurer adds settings to forms, which the form's settings page
// shows in sections of their own, and which are stored in the form's YAML
// under config.
type FormConfigurer interface {
	// FormConfigFields returns the sections of fields the extension adds
	// to the form with a handle ("" for a form that is not made yet). The
	// fields are checked when a form is saved, and a key of the form's
	// config that no installed extension describes is refused.
	FormConfigFields(form string) []FormConfigSection
}
