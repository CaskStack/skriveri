package skriveri

import (
	"context"
	"encoding/json"
	"flag"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/console"

	"github.com/caskstack/skriveri/mcp"
)

const (
	readCopy    = "skriveri:working-copy"
	saveCopy    = readCopy + ":save"
	publishCopy = readCopy + ":publish"
	discardCopy = readCopy + ":discard"
)

type workingCopyCommand struct {
	cms           *CMS
	name          string
	json          bool
	data, message string
	change        mcp.WorkingCopyChange
}

func (cmd *workingCopyCommand) Name() string { return cmd.name }

func (cmd *workingCopyCommand) Description() string {
	switch cmd.name {
	case saveCopy:
		return "Draft or schedule changes to a published entry"
	case publishCopy:
		return "Publish the working copy now and clear its schedule"
	case discardCopy:
		return "Discard the working copy and its schedule without changing the live entry"
	default:
		return "Read a working copy or the live starting point for a new one"
	}
}

func (*workingCopyCommand) Arguments() []laravel.Argument {
	return []laravel.Argument{{Name: "id", Description: "ID of a published entry (required)"}}
}

func (cmd *workingCopyCommand) Flags(f *flag.FlagSet) {
	f.BoolVar(&cmd.json, "json", false, "Print the result as JSON")
	if cmd.name != readCopy {
		f.StringVar(&cmd.change.Version, "version", "", "Version from skriveri:working-copy --json (required)")
	}
	switch cmd.name {
	case saveCopy:
		f.StringVar(&cmd.data, "data", "", "JSON object of fields to replace. Set a field to null to remove it")
		f.StringVar(&cmd.change.Slug, "slug", "", "Proposed slug")
		f.StringVar(&cmd.change.Date, "date", "", "Entry date in RFC 3339 or YYYY-MM-DD, or none to clear")
		f.StringVar(&cmd.change.PublishAt, "publish-at", "", "Future RFC 3339 time or none to cancel (required when already scheduled)")
	case publishCopy:
		f.StringVar(&cmd.message, "message", "", "Reason for publishing, recorded in revision history")
	}
}

func (cmd *workingCopyCommand) Run(ctx context.Context, con *console.Console) error {
	return cmd.cms.finish(ctx, con, cmd.json, cmd.run(ConsoleContext(ctx, cmd.message), con))
}

func (cmd *workingCopyCommand) run(ctx context.Context, con *console.Console) error {
	if err := required(con, "id", cmd.name+" <id>"); err != nil {
		return err
	}
	id := con.Args[0]
	change := cmd.change
	change.ID = id
	if cmd.name != readCopy && strings.TrimSpace(change.Version) == "" {
		return usageError("version", "skriveri: pass --version from skriveri:working-copy --json")
	}
	var out map[string]any
	var err error
	switch cmd.name {
	case publishCopy:
		_, err = cmd.cms.PublishWorkingCopy(ctx, id, change.Version)
		out = map[string]any{"published": id}
	case discardCopy:
		err = cmd.cms.DiscardWorkingCopy(ctx, id, change.Version)
		out = map[string]any{"discarded": id}
	case saveCopy:
		if cmd.data != "" {
			dec := json.NewDecoder(strings.NewReader(cmd.data))
			dec.UseNumber()
			if !json.Valid([]byte(cmd.data)) || dec.Decode(&change.Data) != nil || change.Data == nil {
				return usageError("data", "skriveri: pass --data with one JSON object of field values")
			}
		}
		out, err = cmd.cms.workingCopyForAgent(ctx, id, &change)
	default:
		out, err = cmd.cms.workingCopyForAgent(ctx, id, nil)
	}
	if err != nil {
		return err
	}
	if cmd.json {
		return writeJSON(con, out)
	}
	switch cmd.name {
	case publishCopy:
		con.Successf("Published changes to %s.", id)
	case discardCopy:
		con.Successf("Discarded proposed changes to %s.", id)
	default:
		if out["exists"] == true {
			con.Line("Working copy of " + id)
		} else {
			con.Line("Live starting point for " + id)
		}
		if out["stale"] == true {
			con.Line("The live entry changed. Reconcile your changes before publishing.")
		}
		if at, ok := out["publish_at"].(string); ok {
			con.Line("Scheduled for " + at)
		}
		con.Line("Version " + out["version"].(string))
		return writeJSON(con, out["entry"])
	}
	return nil
}
