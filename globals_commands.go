package skriveri

import (
	"context"
	"flag"
	"fmt"
	"sort"
	"strings"

	"go.laravel.com"
	"go.laravel.com/console"
	"go.yaml.in/yaml/v3"

	"github.com/caskstack/skriveri/content"
)

// The globals commands: skriveri:globals, skriveri:global,
// skriveri:global:set, and skriveri:make:global.

// codeGlobalNotFound is the error code for a global set that does not
// exist, in a command's JSON error and in the MCP tools' errors.
const codeGlobalNotFound = "global_not_found"

// globalCommands returns the globals commands.
func (c *CMS) globalCommands() []laravel.Command {
	return []laravel.Command{
		&globalsCommand{cms: c},
		&globalCommand{cms: c},
		&globalSetCommand{cms: c},
		&globalPatchCommand{cms: c},
		&makeGlobalCommand{cms: c},
	}
}

// unknownGlobal explains that no global set has a handle, listing those
// that exist.
func (c *CMS) unknownGlobal(ctx context.Context, handle string) *commandError {
	handles := []string{}
	if sets, err := c.Globals(ctx); err == nil {
		for _, set := range sets {
			handles = append(handles, set.Handle)
		}
	}
	msg := fmt.Sprintf("skriveri: there is no global set %q: ", handle)
	if len(handles) == 0 {
		msg += "there are no global sets yet; create one with skriveri:make:global"
	} else {
		msg += "use one of " + strings.Join(handles, ", ")
	}

	return &commandError{
		code:    codeGlobalNotFound,
		message: msg,
		details: map[string]any{"global": handle, "globals": handles},
		exit:    1,
	}
}

// globalAPIJSON returns fullGlobalJSON of g, with what the
// GlobalPresenters add, as skriveri:global and get_global show it.
func (c *CMS) globalAPIJSON(ctx context.Context, g *Global) map[string]any {
	out := fullGlobalJSON(g)
	out["version"] = GlobalVersion(g)
	return c.presentGlobal(ctx, SurfaceAPI, g, out)
}

// fullGlobalJSON returns a global set with its values, as the commands
// print it: {handle, title, blueprint, updated_at, data}.
func fullGlobalJSON(g *Global) map[string]any {
	out := globalJSON(g)
	out["data"] = dataJSON(g.Data, g.Blueprint)

	return out
}

// globalsCommand lists the global sets.
type globalsCommand struct {
	cms  *CMS
	json bool
}

func (*globalsCommand) Name() string { return "skriveri:globals" }
func (*globalsCommand) Description() string {
	return "List the global sets: site-wide values edited in one place (--json for machine-readable output)"
}

func (cmd *globalsCommand) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&cmd.json, "json", false, `Print a JSON array of {handle, title, blueprint, updated_at}; updated_at is null for a set never saved`)
}

func (cmd *globalsCommand) Run(ctx context.Context, con *console.Console) error {
	return cmd.cms.finish(ctx, con, cmd.json, cmd.run(ctx, con))
}

func (cmd *globalsCommand) run(ctx context.Context, con *console.Console) error {
	sets, err := cmd.cms.Globals(ctx)
	if err != nil {
		return err
	}
	list := make([]map[string]any, len(sets))
	rows := make([][]string, len(sets))
	for i, set := range sets {
		g, err := cmd.cms.Global(ctx, set.Handle)
		if err != nil {
			return err
		}
		list[i] = globalJSON(g)
		saved := "never"
		if !g.UpdatedAt.IsZero() {
			saved = formatDate(g.UpdatedAt, true)
		}
		rows[i] = []string{set.Handle, g.Title(), set.BlueprintHandle(), saved}
	}
	if cmd.json {
		return writeJSON(con, list)
	}
	if len(sets) == 0 {
		con.Info("There are no global sets yet. Create one with skriveri:make:global.")
		return nil
	}
	con.Table([]string{"Handle", "Title", "Blueprint", "Last saved"}, rows)

	return nil
}

// globalCommand shows a global set's values.
type globalCommand struct {
	cms  *CMS
	json bool
}

func (*globalCommand) Name() string { return "skriveri:global" }
func (*globalCommand) Description() string {
	return "Show a global set's values (--json for machine-readable output)"
}

func (cmd *globalCommand) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&cmd.json, "json", false, `Print a JSON object {handle, title, blueprint, updated_at, version, data}; date fields in data are YYYY-MM-DD or RFC 3339`)
}

func (*globalCommand) Arguments() []laravel.Argument {
	return []laravel.Argument{{Name: "handle", Description: "The global set's handle, such as site (required)"}}
}

func (cmd *globalCommand) Run(ctx context.Context, con *console.Console) error {
	return cmd.cms.finish(ctx, con, cmd.json, cmd.run(ctx, con))
}

func (cmd *globalCommand) run(ctx context.Context, con *console.Console) error {
	if err := required(con, "handle", "skriveri:global site"); err != nil {
		return err
	}
	g, err := cmd.cms.Global(ctx, con.Args[0])
	if err != nil {
		return err
	}
	out := cmd.cms.globalAPIJSON(ctx, g)
	if cmd.json {
		return writeJSON(con, out)
	}
	printGlobal(con, cmd.cms.FieldTypes(), g, out["data"].(map[string]any))

	return nil
}

// printGlobal prints a set's values for people: one row per field in
// blueprint order, then any others, with long text after the table.
func printGlobal(con *console.Console, types *content.FieldTypes, g *Global, data map[string]any) {
	saved := "never"
	if !g.UpdatedAt.IsZero() {
		saved = formatDate(g.UpdatedAt, true)
	}
	con.Table([]string{"Attribute", "Value"}, [][]string{
		{"handle", g.Set.Handle},
		{"title", g.Title()},
		{"blueprint", g.Blueprint.Handle},
		{"updated_at", saved},
		{"version", GlobalVersion(g)},
	})
	var keys []string
	for _, f := range g.Blueprint.Fields {
		if _, ok := data[f.Handle]; ok {
			keys = append(keys, f.Handle)
		}
	}
	var rest []string
	for k := range data {
		if _, ok := g.Blueprint.Field(k); !ok {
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
		if _, ok := compoundField(types, g.Blueprint, k); ok {
			nested = append(nested, k)
		}
		rows = append(rows, []string{k, tableValue(types, g.Blueprint, k, data[k])})
	}
	if len(rows) == 0 && len(long) == 0 {
		con.NewLine()
		con.Infof("The set has no values yet. Set one with skriveri:global:set %s <field> <value> --if-version <version>.", g.Set.Handle)
		return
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
		f, _ := g.Blueprint.Field(k)
		printCompound(con, types, f, data[k])
	}
}

// globalSetCommand sets one field of a global set.
type globalSetCommand struct {
	editVersionFlags
	cms     *CMS
	json    bool
	message string
}

func (*globalSetCommand) Name() string { return "skriveri:global:set" }
func (*globalSetCommand) Description() string {
	return "Set one field of a global set, validated with its blueprint; the value is read as YAML or JSON, and null clears the field (--json for machine-readable output)"
}

func (cmd *globalSetCommand) Flags(flags *flag.FlagSet) {
	cmd.editVersionFlags.register(flags)
	flags.BoolVar(&cmd.json, "json", false, `Print the set as skriveri:global --json does, after the change`)
	flags.StringVar(&cmd.message, "message", "", `Say what changed and why, for the set's history when its revisions are on`)
}

func (*globalSetCommand) Arguments() []laravel.Argument {
	return []laravel.Argument{
		{Name: "handle", Description: "The global set's handle, such as site (required)"},
		{Name: "field", Description: "The field's handle, such as site_name (required)"},
		{Name: "value", Description: `The value, read as YAML or JSON: text as it is, true, 42, [a, b], or ["a", "b"]; null or "" clears the field (required)`},
	}
}

func (cmd *globalSetCommand) Run(ctx context.Context, con *console.Console) error {
	return cmd.cms.finish(ctx, con, cmd.json, cmd.run(ctx, con))
}

func (cmd *globalSetCommand) run(ctx context.Context, con *console.Console) error {
	const example = `skriveri:global:set site site_name "My site" --if-version <version>`
	if err := required(con, "handle", example); err != nil {
		return err
	}
	if len(con.Args) < 2 {
		return usageError("field", "skriveri: the field argument is missing: run it as %s", example)
	}
	if len(con.Args) < 3 {
		return usageError("value", "skriveri: the value argument is missing: run it as %s, or give null to clear the field", example)
	}
	if len(con.Args) > 3 {
		return usageError("value", "skriveri: give the value as one argument, quoted when it has spaces: run it as %s", example)
	}
	handle, field, raw := con.Args[0], con.Args[1], con.Args[2]
	g, err := cmd.cms.Global(ctx, handle)
	if err != nil {
		return err
	}
	value, err := parseGlobalValue(g.Blueprint, field, raw)
	if err != nil {
		return usageError("value", "skriveri: %v", err)
	}
	ctx, err = cmd.editVersionFlags.guard(ctx)
	if err != nil {
		return err
	}
	g, err = cmd.cms.UpdateGlobal(consoleChange(ctx, cmd.message), handle, map[string]any{field: value})
	if err != nil {
		return err
	}
	out := cmd.cms.globalAPIJSON(ctx, g)
	if cmd.json {
		return writeJSON(con, out)
	}
	if value == nil {
		con.Successf("Cleared %s in global set %q.", field, handle)
	} else {
		con.Successf("Set %s in global set %q.", field, handle)
	}

	return nil
}

// globalPatchCommand changes single values inside a global set.
type globalPatchCommand struct {
	editVersionFlags
	cms         *CMS
	json        bool
	ops         opFlags
	ifUpdatedAt string
	message     string
}

func (*globalPatchCommand) Name() string { return "skriveri:global:patch" }
func (*globalPatchCommand) Description() string {
	return "Change single values inside a global set with --op operations (set, remove, insert, move, test) on value paths such as links.1.label; applied in order, validated and saved once, or not at all (--json for machine-readable output)"
}

func (cmd *globalPatchCommand) Flags(flags *flag.FlagSet) {
	cmd.editVersionFlags.register(flags)
	flags.Var(&cmd.ops, "op", `An operation as JSON, repeatable, or a JSON list of them, as skriveri:entry:patch takes: {"op": "set", "path": "links.1.label", "value": "Contact us"}`)
	flags.StringVar(&cmd.ifUpdatedAt, "if-updated-at", "", "Refuse the patch unless the set's updated_at is still this RFC 3339 time, as you read it")
	flags.BoolVar(&cmd.json, "json", false, `Print the set as skriveri:global --json does, after the change`)
	flags.StringVar(&cmd.message, "message", "", `Say what changed and why, for the set's history when its revisions are on`)
}

func (*globalPatchCommand) Arguments() []laravel.Argument {
	return []laravel.Argument{{Name: "handle", Description: "The global set's handle, such as site (required)"}}
}

func (cmd *globalPatchCommand) Run(ctx context.Context, con *console.Console) error {
	return cmd.cms.finish(ctx, con, cmd.json, cmd.run(ctx, con))
}

func (cmd *globalPatchCommand) run(ctx context.Context, con *console.Console) error {
	if err := required(con, "handle", `skriveri:global:patch site --if-version <version> --op '{"op": "set", "path": "links.1.label", "value": "Contact us"}'`); err != nil {
		return err
	}
	ops, err := patchOps(cmd.ops)
	if err != nil {
		return err
	}
	ctx, err = cmd.editVersionFlags.guard(ctx)
	if err != nil {
		return err
	}
	g, err := cmd.cms.PatchGlobal(consoleChange(ctx, cmd.message), con.Args[0], Patch{Operations: ops, IfUpdatedAt: cmd.ifUpdatedAt})
	if err != nil {
		return err
	}
	if cmd.json {
		return writeJSON(con, cmd.cms.globalAPIJSON(ctx, g))
	}
	con.Successf("Patched global set %q: %s applied.", con.Args[0], plural(len(ops), "operation", "operations"))

	return nil
}

// textTypes are the field types whose values are text: a value given for
// one on the command line is taken as it is when YAML would read it as a
// number, a boolean, or a date.
var textTypes = map[string]bool{"text": true, "textarea": true, "markdown": true, "slug": true, "select": true}

// parseGlobalValue reads a value given on the command line as YAML (JSON
// is YAML). null, ~, and an empty value mean no value. For a text field,
// a value that YAML reads as a number, boolean, or date is taken as the
// text it is, so "2024" sets the text "2024".
func parseGlobalValue(bp *content.Blueprint, field, raw string) (any, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	var v any
	if err := yaml.Unmarshal([]byte(raw), &v); err != nil {
		return nil, fmt.Errorf("the value %q is not valid YAML or JSON: %v; quote text that starts with [ or {", raw, err)
	}
	if v == nil {
		return nil, nil
	}
	if f, ok := bp.Field(field); ok && textTypes[f.Type] && !(f.Type == "select" && isList(v)) {
		switch v.(type) {
		case map[string]any, []any:
		default:
			return raw, nil
		}
	}

	return v, nil
}

// isList reports whether v is a YAML sequence.
func isList(v any) bool {
	_, ok := v.([]any)
	return ok
}

// makeGlobalCommand creates a global set and its starter blueprint.
type makeGlobalCommand struct {
	cms   *CMS
	json  bool
	title string
}

func (*makeGlobalCommand) Name() string { return "skriveri:make:global" }
func (*makeGlobalCommand) Description() string {
	return "Create a global set and a starter blueprint for its values, with title and content fields; never overwrites (--json for machine-readable output)"
}

func (cmd *makeGlobalCommand) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&cmd.json, "json", false, `Print a JSON object {global, blueprint} in the control panel's GlobalSet and Blueprint shapes`)
	flags.StringVar(&cmd.title, "title", "", "The global set's `title`; made from the handle when unset")
}

func (*makeGlobalCommand) Arguments() []laravel.Argument {
	return []laravel.Argument{{Name: "handle", Description: "The global set's handle, such as site (required)"}}
}

func (cmd *makeGlobalCommand) Run(ctx context.Context, con *console.Console) error {
	return cmd.cms.finish(ctx, con, cmd.json, cmd.run(ctx, con))
}

func (cmd *makeGlobalCommand) run(ctx context.Context, con *console.Console) error {
	if err := required(con, "handle", "skriveri:make:global site"); err != nil {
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
	set := &content.GlobalSet{Handle: handle, Title: title}
	bp := &content.Blueprint{
		Handle: handle,
		Title:  title,
		Fields: []content.Field{
			{Handle: "title", Type: "text", Display: "Title"},
			{Handle: "content", Type: "markdown", Display: "Content"},
		},
	}
	if err := cmd.cms.CreateGlobal(ctx, set, bp); err != nil {
		return err
	}
	if cmd.json {
		g := &Global{Set: set, Blueprint: bp, Data: map[string]any{}}
		return writeJSON(con, map[string]any{"global": globalJSON(g), "blueprint": blueprintJSON(cmd.cms.FieldTypes(), bp, nil)})
	}
	con.Successf("Created global set %q with blueprint %q.", handle, handle)
	con.Infof("Edit its fields in the blueprint, then set values with skriveri:global:set %s <field> <value> --if-version <version>, or in the control panel.", handle)

	return nil
}
