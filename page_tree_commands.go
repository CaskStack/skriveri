package skriveri

import (
	"context"
	"encoding/json"
	"flag"
	"io"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/console"

	"github.com/caskstack/skriveri/content"
)

type pageTreeCommand struct {
	cms    *CMS
	name   string
	json   bool
	items  string
	parent string
	index  int
}

func (cmd *pageTreeCommand) Name() string { return cmd.name }

func (cmd *pageTreeCommand) Description() string {
	switch cmd.name {
	case "skriveri:tree:save":
		return "Replace the ordered page tree with the full --items JSON array"
	case "skriveri:page:move":
		return "Move a page and its descendants to --index under --parent or at the root"
	default:
		return "Show the ordered page tree for this collection and site"
	}
}

func (cmd *pageTreeCommand) Arguments() []laravel.Argument {
	args := []laravel.Argument{{Name: "collection", Description: "The handle of a collection with tree enabled (required)"}}
	if cmd.name == "skriveri:page:move" {
		args = append(args, laravel.Argument{Name: "entry", Description: "ID of the page to move (required)"})
	}
	return args
}

func (cmd *pageTreeCommand) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&cmd.json, "json", false, "Print the result as JSON")
	switch cmd.name {
	case "skriveri:tree:save":
		flags.StringVar(&cmd.items, "items", "", "All pages as a JSON array of objects with entry and optional children")
	case "skriveri:page:move":
		flags.StringVar(&cmd.parent, "parent", "", "New parent entry ID. Omit to move to the root")
		flags.IntVar(&cmd.index, "index", -1, "Zero-based sibling position after removing the moving page (required)")
	}
}

func (cmd *pageTreeCommand) Run(ctx context.Context, con *console.Console) error {
	return cmd.cms.finish(ctx, con, cmd.json, cmd.run(ctx, con))
}

func (cmd *pageTreeCommand) run(ctx context.Context, con *console.Console) error {
	if err := required(con, "collection", cmd.name+" pages"); err != nil {
		return err
	}
	collection := con.Args[0]
	switch cmd.name {
	case "skriveri:page:move":
		if len(con.Args) < 2 {
			return usageError("entry", "skriveri: pass the ID of the page to move after the collection handle")
		}
		if cmd.index < 0 {
			return usageError("index", "skriveri: pass --index with a nonnegative position, starting at 0")
		}
		entry := con.Args[1]
		if err := cmd.cms.MovePage(ConsoleContext(ctx, ""), collection, entry, cmd.parent, cmd.index); err != nil {
			return err
		}
		if cmd.json {
			return writeJSON(con, map[string]string{"moved": entry})
		}
		con.Successf("Moved page %s.", entry)
	case "skriveri:tree:save":
		tree := &content.PageTree{Collection: collection}
		dec := json.NewDecoder(strings.NewReader(cmd.items))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&tree.Items); err != nil {
			return usageError("items", "skriveri: pass --items with the full page tree array: %v", err)
		}
		if _, err := dec.Token(); err != io.EOF || tree.Items == nil {
			return usageError("items", "skriveri: --items must be one JSON array")
		}
		if err := cmd.cms.SavePageTree(ConsoleContext(ctx, ""), tree); err != nil {
			return err
		}
		if cmd.json {
			return writeJSON(con, tree)
		}
		con.Successf("Saved the page tree for %q.", collection)
	default:
		tree, err := cmd.cms.PageTree(ctx, collection)
		if err != nil {
			return err
		}
		return writeJSON(con, tree)
	}
	return nil
}
