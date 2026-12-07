package skriveri

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/console"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// The console commands. Each prints a tidy table for people and, with
// --json, stable JSON on standard output for scripts and agents, in the
// shapes of docs/control-panel-contract.md. Messages go to standard error.

// commands returns the package's console commands, bound to c.
func (c *CMS) commands() []laravel.Command {
	return c.extendCommands(append([]laravel.Command{
		&collectionsCommand{cms: c},
		&entriesCommand{cms: c},
		&entryCommand{cms: c},
		&schemaCommand{cms: c},
		&doctorCommand{cms: c},
		&makeCollectionCommand{cms: c},
		&exportCommand{cms: c},
		&importCommand{cms: c},
		&assetsCommand{cms: c},
		&assetAddCommand{cms: c},
		&assetDeleteCommand{cms: c},
	}, append(append(c.taxonomyCommands(), c.globalCommands()...), c.revisionCommands()...)...))
}

// WriteJSON writes v to a command's standard output as indented JSON,
// without escaping HTML, as every skriveri:* command's --json output is.
func WriteJSON(con *console.Console, v any) error {
	return writeJSON(con, v)
}

// writeJSON writes v to standard output as indented JSON.
func writeJSON(con *console.Console, v any) error {
	enc := json.NewEncoder(con.Stdout())
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)

	return enc.Encode(v)
}

// Error codes in a command's JSON error. They match the MCP tools' codes
// where the two share a meaning.
const (
	codeInvalidArguments   = "invalid_arguments"
	codeCollectionNotFound = "collection_not_found"
	codeEntryNotFound      = "entry_not_found"
	codeValidationFailed   = "validation_failed"
	codeInvalidConfig      = "invalid_config"
	codeExists             = "exists"
	codeDatabase           = "database_unavailable"
	codeFailed             = "failed"
)

// commandError is a problem a command reports to whoever runs it: a
// message for people, and with --json the object
// {"error": {"code", "message", ...details}} on standard output.
type commandError struct {
	code    string
	message string
	details map[string]any
	// exit is the status the command exits with: 2 for a mistake in the
	// command line, 1 otherwise.
	exit int
}

func (e *commandError) Error() string { return e.message }

// CommandError is a problem a command reports to whoever runs it, which
// [CMS.FinishCommand] prints as a message, or with --json as
// {"error": {"code", "message", ...details}}, before exiting with Exit.
// An extension's commands return one for a mistake that no error of the
// service layer describes.
type CommandError struct {
	// Code is the error's code, such as "invalid_arguments".
	Code string
	// Message says what is wrong and how to fix it, starting
	// "skriveri: ".
	Message string
	// Details are more keys of the JSON error object.
	Details map[string]any
	// Exit is the status the command exits with: 2 for a mistake in the
	// command line, 1 (the default) otherwise.
	Exit int
}

// Error returns the message.
func (e *CommandError) Error() string { return e.Message }

// UsageError returns the error of a mistake in a command line, such as an
// invalid flag value: code invalid_arguments, naming the argument, and
// exit status 2.
func UsageError(argument, message string) *CommandError {
	return &CommandError{Code: codeInvalidArguments, Message: message, Details: map[string]any{"argument": argument}, Exit: 2}
}

// usageError reports a mistake in the command line, such as an invalid
// flag value. The command exits with status 2.
// required returns a usage error naming argument when the command got no
// arguments; example shows a complete command line. Commands declare their
// arguments optional to the framework and check them here, so a missing one
// is reported as the command's other errors are, in JSON with --json.
func required(con *console.Console, argument, example string) error {
	if len(con.Args) > 0 {
		return nil
	}
	return usageError(argument, "skriveri: the %s argument is missing: run it as %s", argument, example)
}

func usageError(argument, format string, args ...any) *commandError {
	return &commandError{
		code:    codeInvalidArguments,
		message: fmt.Sprintf(format, args...),
		details: map[string]any{"argument": argument},
		exit:    2,
	}
}

// commandError explains err for whoever runs a command, or returns nil
// when err is not one they can fix, such as a failed write.
func (c *CMS) commandError(ctx context.Context, err error) *commandError {
	var ce *commandError
	var exported *CommandError
	var notFound *storage.NotFoundError
	var verr *content.ValidationError
	var cerr *content.ConfigError
	if errors.As(err, &exported) {
		return &commandError{code: exported.Code, message: exported.Message, details: exported.Details, exit: cmp.Or(exported.Exit, 1)}
	}
	if ae := assetCommandError(err); ae != nil {
		return ae
	}
	if te := c.taxonomyCommandError(ctx, err); te != nil {
		return te
	}

	switch {
	case errors.As(err, &ce):
		return ce
	case errors.As(err, &notFound) && notFound.Kind == "collection":
		return c.unknownCollection(ctx, notFound.Key)
	case errors.As(err, &notFound) && notFound.Kind == content.KindGlobalSet:
		return c.unknownGlobal(ctx, notFound.Key)
	case errors.As(err, &notFound) && notFound.Kind == "entry":
		return &commandError{
			code:    codeEntryNotFound,
			message: fmt.Sprintf("skriveri: there is no entry %s: list a collection's entries with skriveri:entries <collection>", notFound.Key),
			details: map[string]any{"key": notFound.Key},
			exit:    1,
		}
	case errors.As(err, &verr):
		list := make([]map[string]any, len(verr.Errors))
		for i, fe := range verr.Errors {
			list[i] = map[string]any{"field": fe.Field, "rule": fe.Rule, "message": fe.Message}
		}
		return &commandError{code: codeValidationFailed, message: err.Error(), details: map[string]any{"errors": list}, exit: 1}
	case errors.As(err, &cerr):
		return &commandError{
			code:    codeInvalidConfig,
			message: err.Error(),
			details: map[string]any{"kind": cerr.Kind, "handle": cerr.Handle, "problems": cerr.Problems},
			exit:    1,
		}
	case asForbidden(err) != nil:
		ferr := asForbidden(err)
		return &commandError{code: content.CodeForbidden, message: err.Error(), details: map[string]any{"permission": ferr.Permission}, exit: 1}
	case errors.Is(err, ErrExists):
		return &commandError{code: codeExists, message: err.Error(), exit: 1}
	}
	var coded interface {
		error
		Code() string
		Message() string
	}
	if errors.As(err, &coded) {
		// Any other error that names its own code, such as an
		// extension's: its message, prefixed as the commands' are.
		ce := &commandError{code: coded.Code(), message: "skriveri: " + coded.Message(), exit: 1}
		if d, ok := coded.(interface{ Details() map[string]any }); ok {
			ce.details = d.Details()
		}
		return ce
	}

	return nil
}

// unknownCollection explains that no collection has a handle, listing
// those that exist.
func (c *CMS) unknownCollection(ctx context.Context, handle string) *commandError {
	handles := []string{}
	if cols, err := c.Collections(ctx); err == nil {
		for _, col := range cols {
			handles = append(handles, col.Handle)
		}
	}
	msg := fmt.Sprintf("skriveri: there is no collection %q: ", handle)
	if len(handles) == 0 {
		msg += "there are no collections yet; create one with skriveri:make:collection"
	} else {
		msg += "use one of " + strings.Join(handles, ", ")
	}

	return &commandError{
		code:    codeCollectionNotFound,
		message: msg,
		details: map[string]any{"collection": handle, "collections": handles},
		exit:    1,
	}
}

// finish reports the error a command's work returned. A problem the person
// running the command can fix is printed, as text or, with --json, as a
// JSON error object on standard output, and the command exits with status
// 1 (or 2 for a mistake in the command line) without reporting an
// application error. Any other error is returned, so the application
// reports it as usual; with --json its JSON error object is printed first.
func (c *CMS) finish(ctx context.Context, con *console.Console, asJSON bool, err error) error {
	return c.FinishCommand(ctx, con, asJSON, err)
}

// FinishCommand reports the error a command's work returned, as the
// skriveri:* commands do. A problem the person running the command can
// fix (an error of the service layer, a [*CommandError], or any error with
// Code and Message methods) is printed, as text or, with asJSON, as a JSON
// error object on standard output, and the command exits with status 1
// (or 2 for a mistake in the command line) without reporting an
// application error. Any other error is returned, so the application
// reports it as usual; with asJSON its JSON error object is printed first.
// An extension's commands end their Run with it.
func (c *CMS) FinishCommand(ctx context.Context, con *console.Console, asJSON bool, err error) error {
	var exit *console.ExitError
	if err == nil || errors.As(err, &exit) {
		// A command that chose its exit status has said what it had to.
		return err
	}
	ce := c.commandError(ctx, err)
	if ce == nil {
		if asJSON {
			_ = writeJSON(con, map[string]any{"error": map[string]any{"code": codeFailed, "message": err.Error()}})
		}
		return err
	}
	if asJSON {
		obj := map[string]any{"code": ce.code, "message": ce.message}
		for k, v := range ce.details {
			obj[k] = v
		}
		if err := writeJSON(con, map[string]any{"error": obj}); err != nil {
			return err
		}
	} else {
		con.Error(ce.message)
	}

	return console.Exit(ce.exit)
}

// collectionsCommand lists the collections.
type collectionsCommand struct {
	cms  *CMS
	json bool
}

func (*collectionsCommand) Name() string { return "skriveri:collections" }
func (*collectionsCommand) Description() string {
	return "List the content collections with their entry counts (--json for machine-readable output)"
}

func (cmd *collectionsCommand) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&cmd.json, "json", false, `Print a JSON array of {handle, title, dated, route, blueprint, count}`)
}

func (cmd *collectionsCommand) Run(ctx context.Context, con *console.Console) error {
	return cmd.cms.finish(ctx, con, cmd.json, cmd.run(ctx, con))
}

func (cmd *collectionsCommand) run(ctx context.Context, con *console.Console) error {
	cols, err := cmd.cms.Collections(ctx)
	if err != nil {
		return err
	}
	list := make([]map[string]any, len(cols))
	rows := make([][]string, len(cols))
	for i, col := range cols {
		n, err := cmd.cms.CountEntries(ctx, content.NewQuery(col.Handle))
		if err != nil {
			return err
		}
		item := collectionJSON(col)
		item["count"] = n
		list[i] = item
		rows[i] = []string{col.Handle, collectionTitle(col), yesNo(col.Dated), col.BlueprintHandle(), fmt.Sprint(n)}
	}
	if cmd.json {
		return writeJSON(con, list)
	}
	if len(cols) == 0 {
		con.Info("There are no collections yet. Create one with skriveri:make:collection.")
		return nil
	}
	con.Table([]string{"Handle", "Title", "Dated", "Blueprint", "Entries"}, rows)

	return nil
}

// statusText is an entry's status for people: draft, published, or
// scheduled for a published entry dated after now.
func statusText(e *content.Entry, now time.Time) string {
	if scheduled(e, now) {
		return "scheduled"
	}

	return status(e)
}

// problemKindText describes a problem's kind for people.
func problemKindText(kind string) string {
	switch kind {
	case ProblemUnreadable:
		return "unreadable (skipped)"
	case ProblemInvalid:
		return "invalid (still in use)"
	case ProblemMissing:
		return "missing (no content)"
	}

	return kind
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}

	return "no"
}

// entriesCommand lists a collection's entries.
type entriesCommand struct {
	cms    *CMS
	json   bool
	status string
	limit  int
}

func (*entriesCommand) Name() string { return "skriveri:entries" }
func (*entriesCommand) Description() string {
	return "List a collection's entries in its default order (--json for machine-readable output)"
}

func (cmd *entriesCommand) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&cmd.json, "json", false, `Print a JSON array of {id, slug, title, status, scheduled, date, updated_at}; dates are RFC 3339 or null`)
	flags.StringVar(&cmd.status, "status", "", "Only list entries with this `status`: draft or published")
	flags.IntVar(&cmd.limit, "limit", 0, "List at most this many `entries` (0 lists all)")
}

func (*entriesCommand) Arguments() []laravel.Argument {
	return []laravel.Argument{{Name: "collection", Description: "The collection's handle, such as blog (required)"}}
}

func (cmd *entriesCommand) Run(ctx context.Context, con *console.Console) error {
	return cmd.cms.finish(ctx, con, cmd.json, cmd.run(ctx, con))
}

func (cmd *entriesCommand) run(ctx context.Context, con *console.Console) error {
	if err := required(con, "collection", "skriveri:entries blog"); err != nil {
		return err
	}
	q, err := cmd.cms.DefaultQuery(ctx, con.Args[0])
	if err != nil {
		return err
	}
	if cmd.status != "" {
		s := content.Status(cmd.status)
		if !s.Valid() {
			return usageError("status", "skriveri: the status %q is invalid: use draft or published", cmd.status)
		}
		q = q.WithStatus(s)
	}
	if cmd.limit < 0 {
		return usageError("limit", "skriveri: the limit must be 0 (no limit) or more")
	}
	total, err := cmd.cms.CountEntries(ctx, q)
	if err != nil {
		return err
	}
	entries, err := cmd.cms.Entries(ctx, q.WithLimit(cmd.limit))
	if err != nil {
		return err
	}
	now := clockNow(ctx)
	list := make([]map[string]any, len(entries))
	rows := make([][]string, len(entries))
	for i, e := range entries {
		list[i] = entrySummaryJSON(e, now)
		date := ""
		if !e.Date.IsZero() {
			date = formatDate(e.Date, true)
		}
		rows[i] = []string{e.ID, e.Slug, entryTitle(e), statusText(e, now), date, e.UpdatedAt.UTC().Format(time.RFC3339)}
	}
	if cmd.json {
		return writeJSON(con, list)
	}
	if len(entries) == 0 {
		con.Info("No entries match.")
		return nil
	}
	con.Table([]string{"ID", "Slug", "Title", "Status", "Date", "Updated"}, rows)
	if len(entries) < total {
		con.Infof("Showing %d of %d entries.", len(entries), total)
	}

	return nil
}

// entryCommand shows one entry.
type entryCommand struct {
	cms  *CMS
	json bool
}

func (*entryCommand) Name() string { return "skriveri:entry" }
func (*entryCommand) Description() string {
	return "Show an entry and its data (--json for machine-readable output)"
}

func (cmd *entryCommand) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&cmd.json, "json", false, `Print a JSON object {id, collection, slug, status, scheduled, date, created_at, updated_at, data}; date fields in data are YYYY-MM-DD or RFC 3339`)
}

func (*entryCommand) Arguments() []laravel.Argument {
	return []laravel.Argument{
		{Name: "id", Description: "The entry's ID, a 26-character ULID; or the collection's handle, such as blog, followed by the entry's slug (required)"},
		{Name: "slug", Description: "The entry's slug, when the first argument is the collection's handle"},
	}
}

func (cmd *entryCommand) Run(ctx context.Context, con *console.Console) error {
	return cmd.cms.finish(ctx, con, cmd.json, cmd.run(ctx, con))
}

func (cmd *entryCommand) run(ctx context.Context, con *console.Console) error {
	var e *content.Entry
	var err error
	switch len(con.Args) {
	case 1:
		e, err = cmd.cms.Entry(ctx, con.Args[0])
	case 2:
		if _, err := cmd.cms.Collection(ctx, con.Args[0]); err != nil {
			return err
		}
		e, err = cmd.cms.EntryBySlug(ctx, con.Args[0], con.Args[1])
	default:
		return usageError("id", "skriveri: give an entry's ID, or a collection's handle and an entry's slug, such as skriveri:entry blog hello-world")
	}
	if err != nil {
		return err
	}
	bp, err := cmd.cms.Blueprint(ctx, e.Collection)
	if err != nil {
		return err
	}
	now := clockNow(ctx)
	out := cmd.cms.fullEntryJSON(ctx, e, bp)
	if cmd.json {
		return writeJSON(con, out)
	}

	date := "-"
	if !e.Date.IsZero() {
		date = formatDate(e.Date, true)
	}
	con.Table([]string{"Attribute", "Value"}, append([][]string{
		{"id", e.ID},
		{"collection", e.Collection},
		{"slug", e.Slug},
		{"status", statusText(e, now)},
		{"date", date},
		{"created_at", out["created_at"].(string)},
		{"updated_at", out["updated_at"].(string)},
	}, extraRows(cmd.cms.presentEntry(ctx, SurfaceConsole, e, map[string]any{}))...))

	// Fields in blueprint order, then any others; long text after the table.
	data := out["data"].(map[string]any)
	var keys []string
	for _, f := range bp.Fields {
		if _, ok := data[f.Handle]; ok {
			keys = append(keys, f.Handle)
		}
	}
	var rest []string
	for k := range data {
		if _, ok := bp.Field(k); !ok {
			rest = append(rest, k)
		}
	}
	sort.Strings(rest)
	var rows [][]string
	var long []string
	for _, k := range append(keys, rest...) {
		if s, ok := data[k].(string); ok && strings.Contains(s, "\n") {
			long = append(long, k)
			continue
		}
		rows = append(rows, []string{k, valueText(data[k])})
	}
	if len(rows) > 0 {
		con.NewLine()
		con.Table([]string{"Field", "Value"}, rows)
	}
	for _, k := range long {
		con.NewLine()
		con.Line(k + ":")
		con.Line(data[k].(string))
	}

	return nil
}

// extraRows returns a row for each key of out, sorted: what the
// presenters of extensions added on SurfaceConsole. A null value is "-".
func extraRows(out map[string]any) [][]string {
	keys := slices.Sorted(maps.Keys(out))
	rows := make([][]string, len(keys))
	for i, k := range keys {
		v := "-"
		if out[k] != nil {
			v = valueText(out[k])
		}
		rows[i] = []string{k, v}
	}

	return rows
}

// valueText writes a data value on one line: strings as they are, other
// values as JSON.
func valueText(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprint(v)
	}

	return string(b)
}

// schemaCommand prints a collection's JSON Schema.
type schemaCommand struct {
	cms  *CMS
	json bool
}

func (*schemaCommand) Name() string { return "skriveri:schema" }
func (*schemaCommand) Description() string {
	return "Print the JSON Schema (draft 2020-12) of an entry's data in a collection"
}

func (cmd *schemaCommand) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&cmd.json, "json", false, "Accepted for consistency; the schema is always JSON")
}

func (*schemaCommand) Arguments() []laravel.Argument {
	return []laravel.Argument{{Name: "collection", Description: "The collection's handle, such as blog (required)"}}
}

func (cmd *schemaCommand) Run(ctx context.Context, con *console.Console) error {
	// The schema is always JSON, so its errors are too.
	return cmd.cms.finish(ctx, con, true, cmd.run(ctx, con))
}

func (cmd *schemaCommand) run(ctx context.Context, con *console.Console) error {
	if err := required(con, "collection", "skriveri:schema blog"); err != nil {
		return err
	}
	schema, err := cmd.cms.Schema(ctx, con.Args[0])
	if err != nil {
		return err
	}

	return writeJSON(con, schema)
}

// doctorCommand reports content problems.
type doctorCommand struct {
	cms  *CMS
	json bool
}

func (*doctorCommand) Name() string { return "skriveri:doctor" }
func (*doctorCommand) Description() string {
	return "Check the content for problems; exits with status 1 when there are any (--json for machine-readable output)"
}

func (cmd *doctorCommand) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&cmd.json, "json", false, `Print a JSON array of {path, message, kind}, empty when all is well; kind is unreadable (the file was skipped), invalid (it is in use, with values that break its blueprint), or missing (the content directory was not found)`)
}

func (cmd *doctorCommand) Run(ctx context.Context, con *console.Console) error {
	problems := cmd.cms.Problems(ctx)
	if cmd.json {
		if problems == nil {
			problems = []Problem{}
		}
		if err := writeJSON(con, problems); err != nil {
			return err
		}
	} else if len(problems) > 0 {
		rows := make([][]string, len(problems))
		for i, p := range problems {
			rows[i] = []string{p.Path, problemKindText(p.Kind), p.Message}
		}
		con.Table([]string{"Path", "Kind", "Problem"}, rows)
	}
	if len(problems) > 0 {
		if len(problems) == 1 {
			con.Error("Found 1 problem.")
		} else {
			con.Errorf("Found %d problems.", len(problems))
		}
		return console.Exit(1)
	}
	if !cmd.json {
		con.Success("No problems found.")
	}

	return nil
}

// makeCollectionCommand creates a collection and its starter blueprint.
type makeCollectionCommand struct {
	cms   *CMS
	json  bool
	title string
	dated bool
	route string
}

func (*makeCollectionCommand) Name() string { return "skriveri:make:collection" }
func (*makeCollectionCommand) Description() string {
	return "Create a collection and a starter blueprint with title and content fields, optionally with a --route for its entries' URLs; never overwrites (--json for machine-readable output)"
}

func (cmd *makeCollectionCommand) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&cmd.json, "json", false, `Print a JSON object {collection, blueprint} in the control panel's Collection and Blueprint shapes`)
	flags.StringVar(&cmd.title, "title", "", "The collection's `title`; made from the handle when unset")
	flags.BoolVar(&cmd.dated, "dated", false, "Give the collection's entries a publication date")
	flags.StringVar(&cmd.route, "route", "", "The `pattern` of its entries' URLs, such as /blog/{slug}, which gives entries a URL on the site; none when unset")
}

func (*makeCollectionCommand) Arguments() []laravel.Argument {
	return []laravel.Argument{{Name: "handle", Description: "The collection's handle, such as blog (required)"}}
}

func (cmd *makeCollectionCommand) Run(ctx context.Context, con *console.Console) error {
	return cmd.cms.finish(ctx, con, cmd.json, cmd.run(ctx, con))
}

func (cmd *makeCollectionCommand) run(ctx context.Context, con *console.Console) error {
	if err := required(con, "handle", "skriveri:make:collection news"); err != nil {
		return err
	}
	handle := con.Args[0]
	if !content.ValidHandle(handle) {
		return usageError("handle", "skriveri: the handle %q is invalid: %s", handle, content.HandleRule)
	}
	title := strings.TrimSpace(cmd.title)
	if title == "" {
		title = titleize(handle)
	}
	col := &content.Collection{Handle: handle, Title: title, Dated: cmd.dated, Route: strings.TrimSpace(cmd.route)}
	bp := &content.Blueprint{
		Handle: handle,
		Title:  title,
		Fields: []content.Field{
			{Handle: "title", Type: "text", Display: "Title", Required: true},
			{Handle: "content", Type: "markdown", Display: "Content"},
		},
	}
	if err := cmd.cms.CreateCollection(ctx, col, bp); err != nil {
		return err
	}
	if cmd.json {
		return writeJSON(con, map[string]any{"collection": collectionJSON(col), "blueprint": blueprintJSON(bp, col)})
	}
	con.Successf("Created collection %q with blueprint %q.", handle, handle)
	if col.Route != "" {
		con.Infof("Its entries' URLs follow %s.", col.Route)
	}

	return nil
}
