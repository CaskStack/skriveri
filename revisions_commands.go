package skriveri

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"strings"
	"time"

	"go.laravel.com"
	"go.laravel.com/console"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// The revisions commands: skriveri:entries:deleted, skriveri:revisions, skriveri:revision,
// skriveri:revision:restore, and skriveri:revisions:prune. Their --json
// output has the shapes of docs/control-panel-contract.md (#revisions).

// revisionCommands returns the revisions commands.
func (c *CMS) revisionCommands() []laravel.Command {
	return []laravel.Command{
		&revisionsCommand{cms: c},
		&revisionCommand{cms: c},
		&revisionRestoreCommand{cms: c},
		&revisionsPruneCommand{cms: c},
		&entriesDeletedCommand{cms: c},
	}
}

// consoleChange returns the context a console command changes content
// with: recorded in revisions as made by "console", with message.
func consoleChange(ctx context.Context, message string) context.Context {
	ctx = WithRevisionAuthor(ctx, consoleAuthor)
	if strings.TrimSpace(message) != "" {
		ctx = WithRevisionMessage(ctx, message)
	}

	return ctx
}

// revisionCommandError explains the revision errors the shared
// commandError does not: an unknown revision, and a deleted entry whose
// slug is taken.
func revisionCommandError(err error) error {
	var nf *storage.NotFoundError
	var conflict *RestoreConflictError
	switch {
	case errors.As(err, &nf) && nf.Kind == content.KindRevision:
		return &commandError{
			code:    codeRevisionNotFound,
			message: fmt.Sprintf("skriveri: there is no revision %s: it may have been pruned; list an entry's revisions with skriveri:revisions <collection> <entry>", nf.Key),
			details: map[string]any{"revision": nf.Key},
			exit:    1,
		}
	case errors.As(err, &conflict):
		return &commandError{
			code:    codeSlugTaken,
			message: conflict.Error(),
			details: map[string]any{"collection": conflict.Collection, "entry": conflict.Entry, "slug": conflict.Slug, "held_by": conflict.HeldBy},
			exit:    1,
		}
	}

	return err
}

// revisionsCommand lists the revisions of an entry or a global set.
type revisionsCommand struct {
	cms    *CMS
	json   bool
	global string
	page   int
	limit  int
}

func (*revisionsCommand) Name() string { return "skriveri:revisions" }
func (*revisionsCommand) Description() string {
	return "List the revisions of an entry, or of a global set with --global, newest first (--json for machine-readable output)"
}

func (cmd *revisionsCommand) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&cmd.json, "json", false, `Print a JSON object {revisions: [{id, subject, action, created_at, actor, message, title, slug, status}], pagination: {page, per_page, total}}`)
	flags.StringVar(&cmd.global, "global", "", "List the revisions of this global set, such as site, instead of an entry's")
	flags.IntVar(&cmd.page, "page", 1, "The page to show, from 1")
	flags.IntVar(&cmd.limit, "limit", defaultRevisionsLimit, fmt.Sprintf("How many revisions a page has, from 1 to %d", maxRevisionsLimit))
}

func (*revisionsCommand) Arguments() []laravel.Argument {
	return []laravel.Argument{
		{Name: "collection", Description: "The entry's collection, such as blog (required without --global)"},
		{Name: "entry", Description: "The entry's ID or slug; the ID of a deleted entry works too (required without --global)"},
	}
}

func (cmd *revisionsCommand) Run(ctx context.Context, con *console.Console) error {
	return cmd.cms.finish(ctx, con, cmd.json, revisionCommandError(cmd.run(ctx, con)))
}

func (cmd *revisionsCommand) run(ctx context.Context, con *console.Console) error {
	if cmd.page < 1 {
		return usageError("page", "skriveri: --page must be 1 or more; got %d", cmd.page)
	}
	if cmd.limit < 1 || cmd.limit > maxRevisionsLimit {
		return usageError("limit", "skriveri: --limit must be from 1 to %d; got %d", maxRevisionsLimit, cmd.limit)
	}
	var subject content.RevisionSubject
	setTitle := ""
	if cmd.global != "" {
		if len(con.Args) > 0 {
			return usageError("global", "skriveri: give --global or a collection and an entry, not both")
		}
		g, err := cmd.cms.Global(ctx, cmd.global)
		if err != nil {
			return err
		}
		subject, setTitle = content.GlobalSiteSubject(g.Set.Handle, g.Site), g.Title()
	} else {
		const example = "skriveri:revisions blog hello-world, or skriveri:revisions --global=site"
		if err := required(con, "collection", example); err != nil {
			return err
		}
		if len(con.Args) < 2 {
			return usageError("entry", "skriveri: the entry argument is missing: run it as %s", example)
		}
		id, err := cmd.cms.entryRef(ctx, con.Args[0], con.Args[1])
		if err != nil {
			return err
		}
		subject = content.EntrySubject(con.Args[0], id)
	}
	list, total, err := cmd.cms.Revisions(ctx, subject, RevisionOptions{Limit: cmd.limit, Offset: (cmd.page - 1) * cmd.limit})
	if err != nil {
		return err
	}
	if cmd.json {
		out := make([]map[string]any, len(list))
		for i, rev := range list {
			out[i] = revisionJSON(rev, revisionTitle(rev, setTitle))
		}
		return writeJSON(con, map[string]any{
			"revisions":  out,
			"pagination": map[string]any{"page": cmd.page, "per_page": cmd.limit, "total": total},
		})
	}
	if total == 0 {
		con.Info(fmt.Sprintf("%s has no revisions. Turn them on with revisions: true in its collection's or global set's file.", subject))
		return nil
	}
	rows := make([][]string, len(list))
	for i, rev := range list {
		rows[i] = []string{rev.ID, string(rev.Action), rev.CreatedAt.UTC().Format("2006-01-02 15:04:05"), orDash(rev.ActorName), orDash(rev.Message)}
	}
	con.Table([]string{"ID", "Action", "When (UTC)", "By", "Message"}, rows)
	if total > len(list) {
		con.Infof("Showing %d of %d revisions; see more with --page=%d.", len(list), total, cmd.page+1)
	}

	return nil
}

// entryRef returns the ID of the entry a command line names: an ID, which
// may be a deleted entry's, or the slug of an entry of the collection.
func (c *CMS) entryRef(ctx context.Context, collection, ref string) (string, error) {
	if _, err := c.Collection(ctx, collection); err != nil {
		return "", err
	}
	if content.ValidID(ref) {
		return ref, nil
	}
	e, err := c.EntryBySlug(ctx, collection, ref)
	if err != nil {
		return "", err
	}

	return e.ID, nil
}

// revisionCommand shows one revision, or how it differs from another
// version.
type revisionCommand struct {
	cms     *CMS
	json    bool
	diff    bool
	against string
}

func (*revisionCommand) Name() string { return "skriveri:revision" }
func (*revisionCommand) Description() string {
	return "Show a revision's snapshot, or with --diff how it differs from the current version (--json for machine-readable output)"
}

func (cmd *revisionCommand) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&cmd.json, "json", false, `Print a JSON object {revision: {..., snapshot: {slug, status, date, data}}}, with diff: {revision, against, older, newer, changes: [{field, change, old, new, label, type, lines?, items?}]} when --diff is given`)
	flags.BoolVar(&cmd.diff, "diff", false, "Compare the revision with another version")
	flags.StringVar(&cmd.against, "against", AgainstCurrent, "With --diff: current, previous, or another revision's ID")
}

func (*revisionCommand) Arguments() []laravel.Argument {
	return []laravel.Argument{{Name: "id", Description: "The revision's ID (required)"}}
}

func (cmd *revisionCommand) Run(ctx context.Context, con *console.Console) error {
	return cmd.cms.finish(ctx, con, cmd.json, revisionCommandError(cmd.run(ctx, con)))
}

func (cmd *revisionCommand) run(ctx context.Context, con *console.Console) error {
	if err := required(con, "id", "skriveri:revision 01JBX5Q1N7M3G6T2C8V4W9Y0Z1"); err != nil {
		return err
	}
	d, err := cmd.cms.DiffRevision(ctx, con.Args[0], cmd.against)
	if err != nil {
		if strings.Contains(err.Error(), "compare revisions of the same") {
			return usageError("against", "%v", err)
		}
		return err
	}
	title := cmd.cms.revisionSubjectTitle(ctx, d.Revision)
	if cmd.json {
		out := map[string]any{"revision": revisionDetailJSON(d.Revision, d.Blueprint, title)}
		if cmd.diff {
			out["diff"] = revisionDiffJSON(cmd.cms.FieldTypes(), d, title)
		}
		return writeJSON(con, out)
	}
	rev := d.Revision
	attrs := [][]string{
		{"id", rev.ID},
		{"of", rev.Subject.String()},
		{"action", string(rev.Action)},
		{"created_at", rev.CreatedAt.UTC().Format(time.RFC3339)},
		{"by", orDash(rev.ActorName)},
		{"message", orDash(rev.Message)},
	}
	if rev.Subject.Kind == content.SubjectEntry {
		attrs = append(attrs, []string{"slug", rev.Slug}, []string{"status", string(rev.Status)})
	}
	con.Table([]string{"Attribute", "Value"}, attrs)
	con.NewLine()
	if !cmd.diff {
		data := dataJSON(rev.Data, d.Blueprint)
		var rows [][]string
		var long []string
		for _, k := range content.SortedKeys(data) {
			if s, ok := data[k].(string); ok && strings.Contains(s, "\n") {
				long = append(long, k)
				continue
			}
			rows = append(rows, []string{k, tableValue(cmd.cms.FieldTypes(), d.Blueprint, k, data[k])})
		}
		if len(rows) > 0 {
			con.Table([]string{"Field", "Value"}, rows)
		}
		for _, k := range long {
			con.NewLine()
			con.Line(k + ":")
			con.Line(data[k].(string))
		}
		return nil
	}
	if len(d.Changes) == 0 {
		con.Info("No differences.")
		return nil
	}
	for _, ch := range revisionDiffJSON(cmd.cms.FieldTypes(), d, title)["changes"].([]map[string]any) {
		con.Line(fmt.Sprintf("%s (%s)", ch["field"], ch["change"]))
		if lines, ok := ch["lines"].([]content.DiffLine); ok {
			for _, l := range lines {
				prefix := "  "
				switch l.Op {
				case content.LineDelete:
					prefix = "- "
				case content.LineInsert:
					prefix = "+ "
				}
				con.Line(prefix + l.Text)
			}
		} else if items, ok := ch["items"].(map[string]any); ok {
			added, removed := items["added"].([]string), items["removed"].([]string)
			for _, s := range removed {
				con.Line("- " + s)
			}
			for _, s := range added {
				con.Line("+ " + s)
			}
			if len(added) == 0 && len(removed) == 0 {
				con.Line("  same items in a new order: " + valueText(ch["new"]))
			}
		} else {
			if ch["change"] != content.ChangeAdded {
				con.Line("- " + valueText(ch["old"]))
			}
			if ch["change"] != content.ChangeRemoved {
				con.Line("+ " + valueText(ch["new"]))
			}
		}
		// What happened to a list's rows and sets, by content.
		if kids, ok := ch["children"].([]map[string]any); ok {
			for _, kid := range kids {
				if line := itemChangeText(kid); line != "" {
					con.Line("  " + line)
				}
			}
		}
		con.NewLine()
	}

	return nil
}

// itemChangeText describes the change of a list's row or set in a revision
// diff in one line, such as "moved 3rd set (Image): position 2 to 0", or ""
// for a change that is not a list item's.
func itemChangeText(kid map[string]any) string {
	_, hasOld := kid["old_position"]
	_, hasNew := kid["new_position"]
	if !hasOld || !hasNew {
		return ""
	}
	line := fmt.Sprintf("%v %v", kid["change"], kid["label"])
	switch {
	case kid["old_position"] != nil && kid["new_position"] != nil && kid["old_position"] != kid["new_position"]:
		line += fmt.Sprintf(": position %v to %v", kid["old_position"], kid["new_position"])
	case kid["old_position"] != nil && kid["new_position"] == nil:
		line += fmt.Sprintf(": was at position %v", kid["old_position"])
	}

	return line
}

// revisionRestoreCommand restores a revision.
type revisionRestoreCommand struct {
	cms     *CMS
	json    bool
	message string
}

func (*revisionRestoreCommand) Name() string { return "skriveri:revision:restore" }
func (*revisionRestoreCommand) Description() string {
	return "Make a revision the current version of its entry or global set again, validated with the current blueprint; a deleted entry is created again (--json for machine-readable output)"
}

func (cmd *revisionRestoreCommand) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&cmd.json, "json", false, `Print a JSON object {restored, recorded, dropped, recreated}`)
	flags.StringVar(&cmd.message, "message", "", `Say why, for the history; by default it names the revision restored`)
}

func (*revisionRestoreCommand) Arguments() []laravel.Argument {
	return []laravel.Argument{{Name: "id", Description: "The revision's ID (required)"}}
}

func (cmd *revisionRestoreCommand) Run(ctx context.Context, con *console.Console) error {
	return cmd.cms.finish(ctx, con, cmd.json, revisionCommandError(cmd.run(ctx, con)))
}

func (cmd *revisionRestoreCommand) run(ctx context.Context, con *console.Console) error {
	if err := required(con, "id", "skriveri:revision:restore 01JBX5Q1N7M3G6T2C8V4W9Y0Z1"); err != nil {
		return err
	}
	res, err := cmd.cms.RestoreRevision(consoleChange(ctx, cmd.message), con.Args[0])
	if err != nil {
		return err
	}
	title := cmd.cms.revisionSubjectTitle(ctx, res.Revision)
	if cmd.json {
		var recorded any
		if res.Recorded != nil {
			recorded = revisionJSON(res.Recorded, revisionTitle(res.Recorded, title))
		}
		return writeJSON(con, map[string]any{
			"restored":  revisionJSON(res.Revision, title),
			"recorded":  recorded,
			"dropped":   nonNil(res.Dropped),
			"recreated": res.Recreated,
		})
	}
	switch {
	case res.Recreated:
		con.Successf("Restored deleted entry %s (%s).", res.Revision.Subject.Entry, title)
	case res.Recorded == nil:
		con.Info("That version is the same as the current one, so nothing changed.")
	default:
		con.Successf("Restored %s to the version of %s.", res.Revision.Subject, res.Revision.CreatedAt.UTC().Format("2006-01-02 15:04 UTC"))
	}
	if len(res.Dropped) > 0 {
		con.Warn(droppedNote(res.Dropped))
	}

	return nil
}

// revisionsPruneCommand deletes old revisions.
type revisionsPruneCommand struct {
	cms  *CMS
	json bool
	keep int
}

func (*revisionsPruneCommand) Name() string { return "skriveri:revisions:prune" }
func (*revisionsPruneCommand) Description() string {
	return "Delete old revisions past what each collection or global set keeps (revisions_keep), or past --keep (--json for machine-readable output)"
}

func (cmd *revisionsPruneCommand) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&cmd.json, "json", false, `Print a JSON object {pruned}`)
	flags.IntVar(&cmd.keep, "keep", 0, "Keep this many revisions of each entry and global set, instead of what each keeps")
}

func (cmd *revisionsPruneCommand) Run(ctx context.Context, con *console.Console) error {
	return cmd.cms.finish(ctx, con, cmd.json, cmd.run(ctx, con))
}

func (cmd *revisionsPruneCommand) run(ctx context.Context, con *console.Console) error {
	if cmd.keep < 0 {
		return usageError("keep", "skriveri: --keep must be 1 or more; got %d", cmd.keep)
	}
	n, err := cmd.cms.PruneRevisions(ctx, cmd.keep)
	if err != nil {
		return err
	}
	if cmd.json {
		return writeJSON(con, map[string]any{"pruned": n})
	}
	con.Successf("Pruned %s.", plural(n, "revision", "revisions"))

	return nil
}

// entriesDeletedCommand lists a collection's deleted entries.
type entriesDeletedCommand struct {
	cms  *CMS
	json bool
}

func (*entriesDeletedCommand) Name() string { return "skriveri:entries:deleted" }
func (*entriesDeletedCommand) Description() string {
	return "List a collection's deleted entries, newest first; skriveri:revision:restore brings one back (--json for machine-readable output)"
}

func (cmd *entriesDeletedCommand) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&cmd.json, "json", false, `Print {collection, entries: [{id, subject, action, created_at, actor, message, title, slug, status, date}]}: the revision of each deletion, whose id skriveri:revision:restore takes`)
}

func (*entriesDeletedCommand) Arguments() []laravel.Argument {
	return []laravel.Argument{{Name: "collection", Description: "The collection's handle, such as blog (required)"}}
}

func (cmd *entriesDeletedCommand) Run(ctx context.Context, con *console.Console) error {
	return cmd.cms.finish(ctx, con, cmd.json, revisionCommandError(cmd.run(ctx, con)))
}

func (cmd *entriesDeletedCommand) run(ctx context.Context, con *console.Console) error {
	if err := required(con, "collection", "skriveri:entries:deleted blog"); err != nil {
		return err
	}
	handle := con.Args[0]
	list, err := cmd.cms.DeletedEntries(ctx, handle)
	if err != nil {
		return err
	}
	if cmd.json {
		return writeJSON(con, map[string]any{"collection": handle, "entries": deletedEntriesJSON(list)})
	}
	if len(list) == 0 {
		con.Info(fmt.Sprintf("%s has no deleted entries to restore: none were deleted while its revisions were on, or they were restored.", handle))
		return nil
	}
	rows := make([][]string, len(list))
	for i, rev := range list {
		rows[i] = []string{rev.Subject.Entry, revisionTitle(rev, ""), rev.CreatedAt.UTC().Format("2006-01-02 15:04:05"), orDash(rev.ActorName), rev.ID}
	}
	con.Table([]string{"Entry", "Title", "Deleted (UTC)", "By", "Revision"}, rows)

	return nil
}
