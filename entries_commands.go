package skriveri

import (
	"context"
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
)

// The collection and entry commands: skriveri:collections, skriveri:entries,
// skriveri:entry, skriveri:schema, and skriveri:make:collection. The
// helpers every command shares, and skriveri:doctor, are in commands.go.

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
	flags.BoolVar(&cmd.json, "json", false, `Print a JSON array of {handle, title, dated, route, blueprint, count}, with tree: true for hierarchical collections`)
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
		rows[i] = []string{col.Handle, collectionTitle(col), yesNo(col.Dated), yesNo(col.Tree), col.BlueprintHandle(), fmt.Sprint(n)}
	}
	if cmd.json {
		return writeJSON(con, list)
	}
	if len(cols) == 0 {
		con.Info("There are no collections yet. Create one with skriveri:make:collection.")
		return nil
	}
	con.Table([]string{"Handle", "Title", "Dated", "Tree", "Blueprint", "Entries"}, rows)

	return nil
}

// entriesCommand lists a collection's entries.
type entriesCommand struct {
	cms       *CMS
	json      bool
	status    string
	search    string
	fullText  bool
	limit     int
	offset    int
	withTotal bool
}

func (*entriesCommand) Name() string { return "skriveri:entries" }
func (*entriesCommand) Description() string {
	return "List a collection's entries in its default order (--json for machine-readable output)"
}

func (cmd *entriesCommand) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&cmd.json, "json", false, `Print a JSON array of {id, slug, title, status, scheduled, date, updated_at}; dates are RFC 3339 or null`)
	flags.StringVar(&cmd.status, "status", "", "Only list entries with this `status`: draft or published")
	flags.BoolVar(&cmd.fullText, "full-text", false, "Match every whole word in --search across the slug, top-level text fields and nested text, including hidden blocks")
	flags.StringVar(&cmd.search, "search", "", "Only list entries that contain this `text`, ignoring case, in the slug, the title, or any text inside a group, grid, or replicator field, hidden blocks included")
	flags.IntVar(&cmd.limit, "limit", 0, "List at most this many `entries` (0 lists all)")
	flags.IntVar(&cmd.offset, "offset", 0, "Skip this many `entries` before listing, for paging with --limit")
	flags.BoolVar(&cmd.withTotal, "with-total", false, `With --json, print {entries, pagination: {total, limit, offset}} instead of the bare array, so a page says how many entries match`)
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
	if cmd.offset < 0 {
		return usageError("offset", "skriveri: the offset must be 0 or more")
	}
	entries, total, err := cmd.cms.SearchEntries(ctx, q.WithLimit(cmd.limit).WithOffset(cmd.offset).WithFullText(cmd.fullText), cmd.search)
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
		if cmd.withTotal {
			return writeJSON(con, map[string]any{"entries": list, "pagination": map[string]any{"total": total, "limit": cmd.limit, "offset": cmd.offset}})
		}
		return writeJSON(con, list)
	}
	if len(entries) == 0 {
		if total > 0 {
			con.Infof("No entries are left past offset %d; %d match.", cmd.offset, total)
			return nil
		}
		con.Info("No entries match.")
		return nil
	}
	con.Table([]string{"ID", "Slug", "Title", "Status", "Date", "Updated"}, rows)
	if len(entries) < total {
		if cmd.offset > 0 {
			con.Infof("Showing %d of %d entries, from offset %d.", len(entries), total, cmd.offset)
		} else {
			con.Infof("Showing %d of %d entries.", len(entries), total)
		}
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
	flags.BoolVar(&cmd.json, "json", false, `Print a JSON object {id, collection, slug, status, scheduled, date, created_at, updated_at, version, data}; date fields in data are YYYY-MM-DD or RFC 3339`)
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
		{"version", EntryVersion(e)},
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
	var long, nested []string
	for _, k := range append(keys, rest...) {
		if s, ok := data[k].(string); ok && strings.Contains(s, "\n") {
			long = append(long, k)
			continue
		}
		if _, ok := compoundField(cmd.cms.FieldTypes(), bp, k); ok {
			nested = append(nested, k)
		}
		rows = append(rows, []string{k, tableValue(cmd.cms.FieldTypes(), bp, k, data[k])})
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
	for _, k := range nested {
		con.NewLine()
		f, _ := bp.Field(k)
		printCompound(con, cmd.cms.FieldTypes(), f, data[k])
	}

	return nil
}

// opFlags collects the values of a repeatable --op flag.
type opFlags []string

func (o *opFlags) String() string     { return strings.Join(*o, " ") }
func (o *opFlags) Set(v string) error { *o = append(*o, v); return nil }

// patchOps parses the operations the --op flags hold.
func patchOps(ops opFlags) ([]PatchOp, error) {
	if len(ops) == 0 {
		return nil, usageError("op", "skriveri: give at least one --op, such as --op '{\"op\": \"set\", \"path\": \"blocks.2.caption\", \"value\": \"New caption\"}' (a JSON object, or a list of them)")
	}
	raw := make([][]byte, len(ops))
	for i, o := range ops {
		raw[i] = []byte(o)
	}

	return ParsePatchOps(raw...)
}

// entryPatchCommand changes single values inside an entry's data.
type entryPatchCommand struct {
	editVersionFlags
	cms         *CMS
	json        bool
	ops         opFlags
	ifUpdatedAt string
	message     string
}

func (*entryPatchCommand) Name() string { return "skriveri:entry:patch" }
func (*entryPatchCommand) Description() string {
	return "Change single values inside an entry's data with --op operations (set, remove, insert, move, test) on value paths such as blocks.2.caption; applied in order, validated and saved once, or not at all (--json for machine-readable output)"
}

func (cmd *entryPatchCommand) Flags(flags *flag.FlagSet) {
	cmd.editVersionFlags.register(flags)
	flags.Var(&cmd.ops, "op", `An operation as JSON, repeatable, or a JSON list of them: {"op": "set", "path": "blocks.2.caption", "value": "New"}; {"op": "remove", "path": "blocks.2"}; {"op": "insert", "path": "blocks", "index": 3, "value": {"type": "text", "body": "..."}}; {"op": "move", "path": "blocks", "from": 3, "to": 0}; {"op": "test", "path": "blocks.2.type", "value": "image"}; any operation may carry "test": {"path": ..., "value": ...} as a precondition`)
	flags.StringVar(&cmd.ifUpdatedAt, "if-updated-at", "", "Refuse the patch unless the entry's updated_at is still this RFC 3339 time, as you read it")
	flags.BoolVar(&cmd.json, "json", false, `Print the entry as skriveri:entry --json does, after the change`)
	flags.StringVar(&cmd.message, "message", "", `Say what changed and why, for the entry's history when its revisions are on`)
}

func (*entryPatchCommand) Arguments() []laravel.Argument {
	return []laravel.Argument{
		{Name: "id", Description: "The entry's ID, a 26-character ULID; or the collection's handle, such as blog, followed by the entry's slug (required)"},
		{Name: "slug", Description: "The entry's slug, when the first argument is the collection's handle"},
	}
}

func (cmd *entryPatchCommand) Run(ctx context.Context, con *console.Console) error {
	return cmd.cms.finish(ctx, con, cmd.json, cmd.run(ctx, con))
}

func (cmd *entryPatchCommand) run(ctx context.Context, con *console.Console) error {
	const example = `skriveri:entry:patch <id> --if-version <version> --op '{"op": "set", "path": "blocks.2.caption", "value": "New caption"}'`
	if err := required(con, "id", example); err != nil {
		return err
	}
	ops, err := patchOps(cmd.ops)
	if err != nil {
		return err
	}
	var e *content.Entry
	switch len(con.Args) {
	case 1:
		e, err = cmd.cms.Entry(ctx, con.Args[0])
	case 2:
		if _, err := cmd.cms.Collection(ctx, con.Args[0]); err != nil {
			return err
		}
		e, err = cmd.cms.EntryBySlug(ctx, con.Args[0], con.Args[1])
	default:
		return usageError("id", "skriveri: give an entry's ID, or a collection's handle and an entry's slug, such as skriveri:entry:patch blog hello-world --if-version <version> --op '...'")
	}
	if err != nil {
		return err
	}
	ctx, err = cmd.editVersionFlags.guard(ctx)
	if err != nil {
		return err
	}
	saved, err := cmd.cms.PatchEntry(consoleChange(ctx, cmd.message), e.ID, Patch{Operations: ops, IfUpdatedAt: cmd.ifUpdatedAt})
	if err != nil {
		return err
	}
	if cmd.json {
		out, err := cmd.cms.EntryJSON(ctx, saved)
		if err != nil {
			return err
		}
		return writeJSON(con, out)
	}
	con.Successf("Patched entry %s (%s/%s): %s applied.", saved.ID, saved.Collection, saved.Slug, plural(len(ops), "operation", "operations"))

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

// makeCollectionCommand creates a collection and its starter blueprint.
type makeCollectionCommand struct {
	cms   *CMS
	json  bool
	title string
	dated bool
	tree  bool
	route string
}

func (*makeCollectionCommand) Name() string { return "skriveri:make:collection" }
func (*makeCollectionCommand) Description() string {
	return "Create a collection and a starter blueprint with title and content fields, optionally with a --route for its entries' URLs; never overwrites (--json for machine-readable output)"
}

func (cmd *makeCollectionCommand) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&cmd.json, "json", false, `Print a JSON object {collection, blueprint} in the control panel's Collection and Blueprint shapes`)
	flags.StringVar(&cmd.title, "title", "", "The collection's `title`; made from the handle when unset")
	flags.BoolVar(&cmd.tree, "tree", false, "Order pages in a tree. If set, --route must end in /{slug} after a static prefix")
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
	col := &content.Collection{Handle: handle, Title: title, Dated: cmd.dated, Tree: cmd.tree, Route: strings.TrimSpace(cmd.route)}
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
		return writeJSON(con, map[string]any{"collection": collectionJSON(col), "blueprint": blueprintJSON(cmd.cms.FieldTypes(), bp, col)})
	}
	con.Successf("Created collection %q with blueprint %q.", handle, handle)
	if col.Route != "" {
		con.Infof("Its entries' URLs follow %s.", col.Route)
	}

	return nil
}
