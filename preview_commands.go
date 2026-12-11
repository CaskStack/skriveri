package skriveri

import (
	"context"
	"encoding/json"
	"flag"
	"maps"
	"strings"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/console"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/mcp"
)

// The preview command: skriveri:entry:preview shows a proposed change to an
// entry's public page without saving it, as the preview_entry and
// end_preview tools do.

// entryPreviewCommand starts, updates, or ends a preview of an entry.
type entryPreviewCommand struct {
	cms    *CMS
	json   bool
	data   opFlags
	slug   string
	status string
	date   string
	token  string
	end    bool
}

func (*entryPreviewCommand) Name() string { return "skriveri:entry:preview" }
func (*entryPreviewCommand) Description() string {
	return "Preview a change to an entry without saving it: print the link to its public page with the --data values, which a person signed in to the control panel can open; --token updates that preview, and --token with --end ends it (--json for machine-readable output)"
}

func (cmd *entryPreviewCommand) Flags(flags *flag.FlagSet) {
	flags.Var(&cmd.data, "data", `The entry's field values as a JSON object, such as {"title": "Hello"}; repeatable, and the objects are merged in order. The whole set the preview shows; omitted with an existing entry, its stored values`)
	flags.StringVar(&cmd.slug, "slug", "", "The entry's `slug`; omitted with an existing entry, its stored slug, otherwise derived from data.title; with --token, omitted keeps the preview's slug")
	flags.StringVar(&cmd.status, "status", "", "The entry's `status`: draft or published; omitted with an existing entry, its stored status, otherwise draft; with --token, omitted keeps the preview's status")
	flags.StringVar(&cmd.date, "date", "", "The entry's `date`, RFC 3339 or YYYY-MM-DD, or none for no date; omitted with an existing entry, its stored date; with --token, omitted keeps the preview's date")
	flags.StringVar(&cmd.token, "token", "", "Update the preview with this `token`, from an earlier run, instead of starting one")
	flags.BoolVar(&cmd.end, "end", false, "With --token, end the preview: its link then shows the page as visitors see it")
	flags.BoolVar(&cmd.json, "json", false, "Print {token, url, expires_at, problems} as the preview_entry tool returns it")
}

func (*entryPreviewCommand) Arguments() []laravel.Argument {
	return []laravel.Argument{
		{Name: "id", Description: "The entry's ID, a 26-character ULID; or the collection's handle, such as blog, followed by the entry's slug; or the handle alone for an entry not saved yet. Leave it out with --token"},
		{Name: "slug", Description: "The entry's slug, when the first argument is the collection's handle"},
	}
}

func (cmd *entryPreviewCommand) Run(ctx context.Context, con *console.Console) error {
	return cmd.cms.finish(ctx, con, cmd.json, cmd.run(ctx, con))
}

func (cmd *entryPreviewCommand) run(ctx context.Context, con *console.Console) error {
	const example = `skriveri:entry:preview <id> --data '{"title": "New title"}'`
	if cmd.end {
		if cmd.token == "" {
			return usageError("token", "skriveri: --end ends a preview, so give its --token")
		}
		if err := cmd.cms.EndPreview(ctx, cmd.token); err != nil {
			return previewCommandError(err)
		}
		if cmd.json {
			return writeJSON(con, map[string]any{"ended": true})
		}
		con.Successf("Ended the preview: its link shows the page as visitors see it.")

		return nil
	}
	if cmd.token == "" && len(con.Args) == 0 {
		return required(con, "id", example)
	}
	values, err := previewValues(cmd.data)
	if err != nil {
		return err
	}
	stored, collection, err := cmd.target(ctx, con)
	if err != nil {
		return err
	}
	in := PreviewInput{Collection: collection, Values: values, Slug: cmd.slug, Status: content.Status(cmd.status)}
	if cmd.token != "" {
		// An update changes what it is given: the preview keeps the rest.
		in.KeepSlug, in.KeepStatus, in.KeepDate = cmd.slug == "", cmd.status == "", cmd.date == ""
	}
	if stored != nil {
		in.Entry, in.Collection = stored.ID, stored.Collection
		if in.Values == nil {
			in.Values = stored.Data
		}
		if in.Slug == "" {
			in.Slug = stored.Slug
		}
		if in.Status == "" {
			in.Status = stored.Status
		}
	} else if in.Status == "" {
		in.Status = content.StatusDraft
	}
	if cmd.date == "none" {
		in.Date = time.Time{}
	} else if cmd.date != "" {
		d, err := parsePreviewDate(cmd.date)
		if err != nil {
			return err
		}
		in.Date = d
	} else if stored != nil {
		in.Date = stored.Date
	}
	if cmd.token != "" && in.Values == nil {
		return usageError("data", "skriveri: give --data: an update replaces the values the preview shows, and without an entry there are no stored values to show instead")
	}

	var res *Preview
	if cmd.token != "" {
		res, err = cmd.cms.UpdatePreview(ctx, cmd.token, in)
	} else {
		res, err = cmd.cms.StartPreview(ctx, in)
	}
	if err != nil {
		return previewCommandError(err)
	}
	out := mcp.PreviewJSON(previewResultOf(res))
	if cmd.json {
		return writeJSON(con, out)
	}
	con.Line(res.URL)
	con.Line("Expires " + res.ExpiresAt.UTC().Format(time.RFC3339) + ".")
	if res.Problems != nil {
		for _, fe := range res.Problems.Errors {
			con.Line(fe.Field + ": " + fe.Message)
		}
	}

	return nil
}

// target returns the stored entry the command names, or nil for an entry not
// saved yet, with the collection's handle (empty when the command names no
// entry, as with --token alone).
func (cmd *entryPreviewCommand) target(ctx context.Context, con *console.Console) (*content.Entry, string, error) {
	switch len(con.Args) {
	case 0:
		return nil, "", nil
	case 1:
		if content.ValidID(con.Args[0]) {
			e, err := cmd.cms.Entry(ctx, con.Args[0])
			if err != nil {
				return nil, "", err
			}

			return e, e.Collection, nil
		}
		if _, err := cmd.cms.Collection(ctx, con.Args[0]); err != nil {
			return nil, "", err
		}

		return nil, con.Args[0], nil
	case 2:
		if _, err := cmd.cms.Collection(ctx, con.Args[0]); err != nil {
			return nil, "", err
		}
		e, err := cmd.cms.EntryBySlug(ctx, con.Args[0], con.Args[1])
		if err != nil {
			return nil, "", err
		}

		return e, e.Collection, nil
	}

	return nil, "", usageError("id", "skriveri: give an entry's ID, or a collection's handle and an entry's slug, such as skriveri:entry:preview blog hello-world --data '...'")
}

// previewValues merges the --data flags, in order, into the values a preview
// shows; nil when there are none.
func previewValues(data opFlags) (map[string]any, error) {
	if len(data) == 0 {
		return nil, nil
	}
	out := map[string]any{}
	for _, d := range data {
		dec := json.NewDecoder(strings.NewReader(d))
		dec.UseNumber()
		var obj map[string]any
		if err := dec.Decode(&obj); err != nil || obj == nil {
			return nil, usageError("data", "skriveri: --data must be a JSON object of field values, such as --data '{\"title\": \"Hello\"}'; %q is not one", d)
		}
		maps.Copy(out, obj)
	}

	return out, nil
}

// parsePreviewDate reads a --date flag: RFC 3339, or YYYY-MM-DD for midnight
// UTC.
func parsePreviewDate(s string) (time.Time, error) {
	if d, err := time.Parse(time.RFC3339, s); err == nil {
		return d, nil
	}
	if d, err := time.Parse(time.DateOnly, s); err == nil {
		return d, nil
	}

	return time.Time{}, usageError("date", "skriveri: the date %q is not a date: use RFC 3339, such as \"2024-05-01T14:30:00Z\", or YYYY-MM-DD for midnight UTC", s)
}

// previewCommandError returns err as a command reports a preview's failure:
// with the code of a *PreviewUnavailableError or *PreviewNotFoundError, and
// err itself otherwise.
func previewCommandError(err error) error {
	if code, message, ok := previewCode(err); ok {
		return &CommandError{Code: code, Message: message, Exit: 1}
	}

	return err
}
