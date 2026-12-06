package skriveri

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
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
	return []laravel.Command{
		&collectionsCommand{cms: c},
		&entriesCommand{cms: c},
		&entryCommand{cms: c},
		&schemaCommand{cms: c},
		&doctorCommand{cms: c},
		&makeCollectionCommand{cms: c},
		&exportCommand{cms: c},
		&importCommand{cms: c},
	}
}

// writeJSON writes v to standard output as indented JSON.
func writeJSON(con *console.Console, v any) error {
	enc := json.NewEncoder(con.Stdout())
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)

	return enc.Encode(v)
}

// userError prints a problem the person running the command can fix, such
// as an unknown collection, and exits with status 1 without reporting it
// as an application error.
func userError(con *console.Console, err error) error {
	var notFound *storage.NotFoundError
	var verr *content.ValidationError
	var cerr *content.ConfigError
	if errors.As(err, &notFound) || errors.As(err, &verr) || errors.As(err, &cerr) || errors.Is(err, ErrExists) {
		con.Error(err.Error())
		return console.Exit(1)
	}

	return err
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
	flags.BoolVar(&cmd.json, "json", false, `Print a JSON array of {id, slug, title, status, date, updated_at}; dates are RFC 3339 or null`)
	flags.StringVar(&cmd.status, "status", "", "Only list entries with this `status`: draft or published")
	flags.IntVar(&cmd.limit, "limit", 0, "List at most this many `entries` (0 lists all)")
}

func (*entriesCommand) Arguments() []laravel.Argument {
	return []laravel.Argument{{Name: "collection", Description: "The collection's handle, such as blog", Required: true}}
}

func (cmd *entriesCommand) Run(ctx context.Context, con *console.Console) error {
	q, err := cmd.cms.DefaultQuery(ctx, con.Args[0])
	if err != nil {
		return userError(con, err)
	}
	if cmd.status != "" {
		s := content.Status(cmd.status)
		if !s.Valid() {
			con.Errorf("The status %q is invalid: use draft or published.", cmd.status)
			return console.Exit(2)
		}
		q = q.WithStatus(s)
	}
	if cmd.limit < 0 {
		con.Error("The limit must be 0 (no limit) or more.")
		return console.Exit(2)
	}
	total, err := cmd.cms.CountEntries(ctx, q)
	if err != nil {
		return err
	}
	entries, err := cmd.cms.Entries(ctx, q.WithLimit(cmd.limit))
	if err != nil {
		return err
	}
	list := make([]map[string]any, len(entries))
	rows := make([][]string, len(entries))
	for i, e := range entries {
		list[i] = entrySummaryJSON(e)
		date := ""
		if !e.Date.IsZero() {
			date = formatDate(e.Date, true)
		}
		rows[i] = []string{e.ID, e.Slug, entryTitle(e), status(e), date, e.UpdatedAt.UTC().Format(time.RFC3339)}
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
	flags.BoolVar(&cmd.json, "json", false, `Print a JSON object {id, collection, slug, status, date, created_at, updated_at, data}; date fields in data are YYYY-MM-DD or RFC 3339`)
}

func (*entryCommand) Arguments() []laravel.Argument {
	return []laravel.Argument{{Name: "id", Description: "The entry's ID, a 26-character ULID", Required: true}}
}

func (cmd *entryCommand) Run(ctx context.Context, con *console.Console) error {
	e, err := cmd.cms.Entry(ctx, con.Args[0])
	if err != nil {
		return userError(con, err)
	}
	bp, err := cmd.cms.Blueprint(ctx, e.Collection)
	if err != nil {
		return err
	}
	out := entryJSON(e, bp)
	out["collection"] = e.Collection
	out["created_at"] = e.CreatedAt.UTC().Format(time.RFC3339)
	out["updated_at"] = e.UpdatedAt.UTC().Format(time.RFC3339)
	if cmd.json {
		return writeJSON(con, out)
	}

	date := "-"
	if !e.Date.IsZero() {
		date = formatDate(e.Date, true)
	}
	con.Table([]string{"Attribute", "Value"}, [][]string{
		{"id", e.ID},
		{"collection", e.Collection},
		{"slug", e.Slug},
		{"status", status(e)},
		{"date", date},
		{"created_at", out["created_at"].(string)},
		{"updated_at", out["updated_at"].(string)},
	})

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
	return []laravel.Argument{{Name: "collection", Description: "The collection's handle, such as blog", Required: true}}
}

func (cmd *schemaCommand) Run(ctx context.Context, con *console.Console) error {
	schema, err := cmd.cms.Schema(ctx, con.Args[0])
	if err != nil {
		return userError(con, err)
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
	flags.BoolVar(&cmd.json, "json", false, `Print a JSON array of {path, message}, empty when all is well`)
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
			rows[i] = []string{p.Path, p.Message}
		}
		con.Table([]string{"Path", "Problem"}, rows)
	}
	if len(problems) > 0 {
		con.Errorf("Found %d problems.", len(problems))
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
}

func (*makeCollectionCommand) Name() string { return "skriveri:make:collection" }
func (*makeCollectionCommand) Description() string {
	return "Create a collection and a starter blueprint with title and content fields; never overwrites (--json for machine-readable output)"
}

func (cmd *makeCollectionCommand) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&cmd.json, "json", false, `Print a JSON object {collection, blueprint} in the control panel's Collection and Blueprint shapes`)
	flags.StringVar(&cmd.title, "title", "", "The collection's `title`; made from the handle when unset")
	flags.BoolVar(&cmd.dated, "dated", false, "Give the collection's entries a publication date")
}

func (*makeCollectionCommand) Arguments() []laravel.Argument {
	return []laravel.Argument{{Name: "handle", Description: "The collection's handle, such as blog", Required: true}}
}

func (cmd *makeCollectionCommand) Run(ctx context.Context, con *console.Console) error {
	handle := con.Args[0]
	if !content.ValidHandle(handle) {
		con.Errorf("The handle %q is invalid: %s.", handle, content.HandleRule)
		return console.Exit(2)
	}
	title := strings.TrimSpace(cmd.title)
	if title == "" {
		title = titleize(handle)
	}
	col := &content.Collection{Handle: handle, Title: title, Dated: cmd.dated}
	bp := &content.Blueprint{
		Handle: handle,
		Title:  title,
		Fields: []content.Field{
			{Handle: "title", Type: "text", Display: "Title", Required: true},
			{Handle: "content", Type: "markdown", Display: "Content"},
		},
	}
	if err := cmd.cms.CreateCollection(ctx, col, bp); err != nil {
		return userError(con, err)
	}
	if cmd.json {
		return writeJSON(con, map[string]any{"collection": collectionJSON(col), "blueprint": blueprintJSON(bp, col)})
	}
	con.Successf("Created collection %q with blueprint %q.", handle, handle)

	return nil
}
