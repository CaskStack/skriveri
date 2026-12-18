package skriveri

import (
	"context"
	"flag"
	"fmt"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/console"

	"github.com/caskstack/skriveri/content"
)

// The commands that change entries: skriveri:entry:create,
// skriveri:entry:update, and skriveri:entry:delete. They call the service
// layer as the create_entry, update_entry, and delete_entry tools do.

// entryTarget finds the entry the command line names: an ID, or a
// collection's handle and a slug.
func (c *CMS) entryTarget(ctx context.Context, con *console.Console, name string) (*content.Entry, error) {
	switch len(con.Args) {
	case 1:
		return c.Entry(ctx, con.Args[0])
	case 2:
		if _, err := c.Collection(ctx, con.Args[0]); err != nil {
			return nil, err
		}
		return c.EntryBySlug(ctx, con.Args[0], con.Args[1])
	}

	return nil, usageError("id", "skriveri: give an entry's ID, or a collection's handle and an entry's slug, such as %s blog hello-world", name)
}

// entryWriteFlags are the attributes the create and update commands take.
type entryWriteFlags struct {
	json    bool
	data    opFlags
	slug    string
	status  string
	date    string
	message string
}

func (f *entryWriteFlags) register(flags *flag.FlagSet, update bool) {
	rest := "; null removes a key"
	if !update {
		rest = ""
	}
	flags.Var(&f.data, "data", `The entry's field values as a JSON object, such as {"title": "Hello"}; repeatable, and the objects are merged in order`+rest+`. Describe the fields with skriveri:schema`)
	flags.StringVar(&f.slug, "slug", "", "The entry's `slug`")
	flags.StringVar(&f.status, "status", "", "The entry's `status`: draft or published")
	flags.StringVar(&f.date, "date", "", "The entry's `date`, RFC 3339 or YYYY-MM-DD, or none for no date")
	flags.StringVar(&f.message, "message", "", "Say what changed and why, for the entry's history when its revisions are on")
	flags.BoolVar(&f.json, "json", false, "Print the entry as skriveri:entry --json does, after the change")
}

// entryCreateCommand creates an entry.
type entryCreateCommand struct {
	cms *CMS
	entryWriteFlags
}

func (*entryCreateCommand) Name() string { return "skriveri:entry:create" }
func (*entryCreateCommand) Description() string {
	return "Create an entry in a collection from --data values; a draft unless --status says otherwise, with a slug derived from data.title when --slug is left out (--json for machine-readable output)"
}

func (cmd *entryCreateCommand) Flags(flags *flag.FlagSet) { cmd.register(flags, false) }

func (*entryCreateCommand) Arguments() []laravel.Argument {
	return []laravel.Argument{{Name: "collection", Description: "The collection's handle, such as blog (required)"}}
}

func (cmd *entryCreateCommand) Run(ctx context.Context, con *console.Console) error {
	return cmd.cms.finish(ctx, con, cmd.json, cmd.run(ctx, con))
}

func (cmd *entryCreateCommand) run(ctx context.Context, con *console.Console) error {
	if err := required(con, "collection", `skriveri:entry:create blog --data '{"title": "Hello"}'`); err != nil {
		return err
	}
	if len(con.Args) != 1 {
		return usageError("collection", "skriveri: give one collection's handle, such as skriveri:entry:create blog --data '...'")
	}
	if _, err := cmd.cms.Collection(ctx, con.Args[0]); err != nil {
		return err
	}
	data, err := previewValues(cmd.data)
	if err != nil {
		return err
	}
	if data == nil {
		data = map[string]any{}
	}
	e := &content.Entry{Collection: con.Args[0], Slug: cmd.slug, Status: content.StatusDraft, Data: data}
	if cmd.status != "" {
		e.Status = content.Status(cmd.status)
	}
	if cmd.date != "" && cmd.date != "none" {
		if e.Date, err = parsePreviewDate(cmd.date); err != nil {
			return err
		}
	}
	if e.Slug == "" {
		title, _ := data["title"].(string)
		if e.Slug = content.Slugify(title); e.Slug == "" {
			return usageError("slug", "skriveri: pass --slug, such as --slug my-first-post: a slug is derived from data.title only when it has letters or digits")
		}
	}
	saved, err := cmd.cms.SaveEntry(consoleChange(ctx, cmd.message), e)
	if err != nil {
		return err
	}

	return cmd.report(ctx, cmd.cms, con, saved, "Created")
}

// entryUpdateCommand changes an entry's attributes and data.
type entryUpdateCommand struct {
	cms *CMS
	editVersionFlags
	entryWriteFlags
}

func (*entryUpdateCommand) Name() string { return "skriveri:entry:update" }
func (*entryUpdateCommand) Description() string {
	return "Change an entry's slug, status, date, and data: only what is passed changes, a data key set to null is removed, and a group, grid, or replicator field is replaced whole (--json for machine-readable output)"
}

func (cmd *entryUpdateCommand) Flags(flags *flag.FlagSet) {
	cmd.editVersionFlags.register(flags)
	cmd.entryWriteFlags.register(flags, true)
}

func (*entryUpdateCommand) Arguments() []laravel.Argument {
	return []laravel.Argument{
		{Name: "id", Description: "The entry's ID, a 26-character ULID; or the collection's handle, such as blog, followed by the entry's slug (required)"},
		{Name: "slug", Description: "The entry's slug, when the first argument is the collection's handle"},
	}
}

func (cmd *entryUpdateCommand) Run(ctx context.Context, con *console.Console) error {
	return cmd.cms.finish(ctx, con, cmd.json, cmd.run(ctx, con))
}

func (cmd *entryUpdateCommand) run(ctx context.Context, con *console.Console) error {
	const example = `skriveri:entry:update <id> --if-version <version> --data '{"title": "New title"}'`
	if err := required(con, "id", example); err != nil {
		return err
	}
	data, err := previewValues(cmd.data)
	if err != nil {
		return err
	}
	if cmd.slug == "" && cmd.status == "" && cmd.date == "" && data == nil {
		return usageError("data", "skriveri: nothing to change: pass at least one of --slug, --status, --date, or --data")
	}
	e, err := cmd.cms.entryTarget(ctx, con, "skriveri:entry:update")
	if err != nil {
		return err
	}
	ctx, err = cmd.editVersionFlags.guard(ctx)
	if err != nil {
		return err
	}
	if cmd.slug != "" {
		e.Slug = cmd.slug
	}
	if cmd.status != "" {
		e.Status = content.Status(cmd.status)
	}
	switch cmd.date {
	case "":
	case "none":
		e.Date = time.Time{}
	default:
		if e.Date, err = parsePreviewDate(cmd.date); err != nil {
			return err
		}
	}
	if e.Data == nil {
		e.Data = map[string]any{}
	}
	for k, v := range data {
		if v == nil {
			delete(e.Data, k)
			continue
		}
		e.Data[k] = v
	}
	saved, err := cmd.cms.SaveEntry(consoleChange(ctx, cmd.message), e)
	if err != nil {
		return err
	}

	return cmd.report(ctx, cmd.cms, con, saved, "Updated")
}

// entryDeleteCommand deletes an entry.
type entryDeleteCommand struct {
	cms     *CMS
	json    bool
	message string
}

func (*entryDeleteCommand) Name() string { return "skriveri:entry:delete" }
func (*entryDeleteCommand) Description() string {
	return "Delete an entry; with revisions on, it can be restored with skriveri:revision:restore (--json for machine-readable output)"
}

func (cmd *entryDeleteCommand) Flags(flags *flag.FlagSet) {
	flags.StringVar(&cmd.message, "message", "", "Say why, for the entry's history when its revisions are on")
	flags.BoolVar(&cmd.json, "json", false, "Print {deleted: {id, collection, slug, title}}, as the delete_entry tool returns it")
}

func (*entryDeleteCommand) Arguments() []laravel.Argument {
	return []laravel.Argument{
		{Name: "id", Description: "The entry's ID, a 26-character ULID; or the collection's handle, such as blog, followed by the entry's slug (required)"},
		{Name: "slug", Description: "The entry's slug, when the first argument is the collection's handle"},
	}
}

func (cmd *entryDeleteCommand) Run(ctx context.Context, con *console.Console) error {
	return cmd.cms.finish(ctx, con, cmd.json, cmd.run(ctx, con))
}

func (cmd *entryDeleteCommand) run(ctx context.Context, con *console.Console) error {
	if err := required(con, "id", "skriveri:entry:delete <id>"); err != nil {
		return err
	}
	e, err := cmd.cms.entryTarget(ctx, con, "skriveri:entry:delete")
	if err != nil {
		return err
	}
	if err := cmd.cms.DeleteEntry(consoleChange(ctx, cmd.message), e.ID); err != nil {
		return err
	}
	if cmd.json {
		summary := entrySummaryJSON(e, clockNow(ctx))
		return writeJSON(con, map[string]any{"deleted": map[string]any{"id": e.ID, "collection": e.Collection, "slug": e.Slug, "title": summary["title"]}})
	}
	con.Successf("Deleted entry %s (%s/%s).", e.ID, e.Collection, e.Slug)

	return nil
}

// report prints a saved entry: as skriveri:entry --json does, or a line.
func (f *entryWriteFlags) report(ctx context.Context, cms *CMS, con *console.Console, saved *content.Entry, verb string) error {
	out, err := cms.EntryJSON(ctx, saved)
	if err != nil {
		return err
	}
	if f.json {
		return writeJSON(con, out)
	}
	con.Successf("%s entry %s (%s/%s, %s).", verb, saved.ID, saved.Collection, saved.Slug, fmt.Sprint(out["status"]))

	return nil
}
