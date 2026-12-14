package skriveri

import (
	"context"
	"encoding/json"
	"flag"
	"io"
	"strconv"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/console"

	"github.com/caskstack/skriveri/content"
)

const (
	listNavigations  = "skriveri:navigations"
	getNavigation    = "skriveri:navigation"
	saveNavigation   = "skriveri:navigation:save"
	deleteNavigation = "skriveri:navigation:delete"
)

type navigationCommand struct {
	cms          *CMS
	name         string
	json, yes    bool
	title, items string
}

func (cmd *navigationCommand) Name() string { return cmd.name }

func (cmd *navigationCommand) Description() string {
	switch cmd.name {
	case listNavigations:
		return "List the site's navigation menus"
	case getNavigation:
		return "Show a navigation menu and its ordered items"
	case saveNavigation:
		return "Create or replace a navigation menu with --title and --items (a JSON array)"
	default:
		return "Delete a navigation menu with --yes, keeping the entries it links to"
	}
}

func (cmd *navigationCommand) Arguments() []laravel.Argument {
	if cmd.name == listNavigations {
		return nil
	}
	return []laravel.Argument{{Name: "handle", Description: "The menu handle, such as main (required)"}}
}

func (cmd *navigationCommand) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&cmd.json, "json", false, "Print the result as JSON")
	switch cmd.name {
	case saveNavigation:
		flags.StringVar(&cmd.title, "title", "", "Title of the menu (required)")
		flags.StringVar(&cmd.items, "items", "", `All items in order, such as [{"label":"Home","url":"/"}]. Pass [] to empty the menu`)
	case deleteNavigation:
		flags.BoolVar(&cmd.yes, "yes", false, "Confirm deletion of this menu")
	}
}

func (cmd *navigationCommand) Run(ctx context.Context, con *console.Console) error {
	return cmd.cms.finish(ctx, con, cmd.json, cmd.run(ctx, con))
}

func (cmd *navigationCommand) run(ctx context.Context, con *console.Console) error {
	if cmd.name == listNavigations {
		menus, err := cmd.cms.Navigations(ctx)
		if err != nil {
			return err
		}
		if cmd.json {
			return writeJSON(con, menus)
		}
		rows := make([][]string, len(menus))
		for i, m := range menus {
			rows[i] = []string{m.Handle, m.Title, strconv.Itoa(len(m.Items))}
		}
		con.Table([]string{"Handle", "Title", "Top-level items"}, rows)
		return nil
	}
	if err := required(con, "handle", cmd.name+" main"); err != nil {
		return err
	}
	handle := con.Args[0]
	switch cmd.name {
	case saveNavigation:
		if strings.TrimSpace(cmd.title) == "" {
			return usageError("title", "skriveri: pass --title with a menu title")
		}
		var items []content.NavigationItem
		dec := json.NewDecoder(strings.NewReader(cmd.items))
		dec.UseNumber()
		dec.DisallowUnknownFields()
		if err := dec.Decode(&items); err != nil {
			return usageError("items", "skriveri: pass --items with a JSON array of menu items: %v", err)
		}
		if _, err := dec.Token(); err != io.EOF || items == nil {
			return usageError("items", "skriveri: --items must be one JSON array; use [] to empty the menu")
		}
		menu := &content.Navigation{Handle: handle, Title: cmd.title, Items: items}
		if err := cmd.cms.SaveNavigation(ConsoleContext(ctx, ""), menu); err != nil {
			return err
		}
		if cmd.json {
			return writeJSON(con, menu)
		}
		con.Successf("Saved navigation %q.", handle)
	case deleteNavigation:
		if !cmd.yes {
			return usageError("yes", "skriveri: pass --yes to delete navigation %q", handle)
		}
		if err := cmd.cms.DeleteNavigation(ConsoleContext(ctx, ""), handle); err != nil {
			return err
		}
		if cmd.json {
			return writeJSON(con, map[string]string{"deleted": handle})
		}
		con.Successf("Deleted navigation %q.", handle)
	default:
		menu, err := cmd.cms.Navigation(ctx, handle)
		if err != nil {
			return err
		}
		return writeJSON(con, menu)
	}
	return nil
}
