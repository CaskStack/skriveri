package skriveri

import (
	"context"
	"encoding/json"
	"flag"
	"strings"

	"go.laravel.com/console"
)

// Both commands use the same source definitions as the panel. Keep imports
// separate from local fields so reading and saving never inlines a fieldset.
type structureCommand struct {
	cms                 *CMS
	save, json, create  bool
	version, definition string
}

func (cmd *structureCommand) Name() string {
	if cmd.save {
		return "skriveri:structure:save"
	}
	return "skriveri:structure"
}

func (cmd *structureCommand) Description() string {
	if cmd.save {
		return "Save one complete definition at the catalog version from skriveri:structure"
	}
	return "List blueprint, fieldset, collection and global set definitions"
}

func (cmd *structureCommand) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&cmd.json, "json", false, "Print the catalog as JSON")
	if cmd.save {
		flags.StringVar(&cmd.version, "version", "", "Current version from skriveri:structure --json (required)")
		flags.StringVar(&cmd.definition, "definition", "", "One complete JSON definition including kind and handle (required)")
		flags.BoolVar(&cmd.create, "create", false, "Create a new definition instead of replacing an existing one")
	}
}

func (cmd *structureCommand) Run(ctx context.Context, con *console.Console) error {
	return cmd.cms.finish(ctx, con, cmd.json, cmd.run(ctx, con))
}

func (cmd *structureCommand) run(ctx context.Context, con *console.Console) error {
	ctx = ConsoleContext(ctx, "")
	if cmd.save {
		if strings.TrimSpace(cmd.version) == "" {
			return usageError("version", "skriveri: pass --version from skriveri:structure --json")
		}
		change := StructureChange{Version: cmd.version, Create: cmd.create}
		if !strings.HasPrefix(strings.TrimSpace(cmd.definition), "{") {
			return usageError("definition", "skriveri: pass --definition with one JSON object")
		}
		if err := json.Unmarshal([]byte(cmd.definition), &change.Definition); err != nil {
			return usageError("definition", "skriveri: invalid --definition: %v", err)
		}
		catalog, err := cmd.cms.SaveStructure(ctx, change)
		if err != nil {
			return err
		}
		if cmd.json {
			return writeJSON(con, catalog)
		}
		con.Successf("Saved %s %q. Catalog version %s.", change.Definition.Kind, change.Definition.Handle, catalog.Version)
		return nil
	}

	catalog, err := cmd.cms.Structure(ctx)
	if err != nil {
		return err
	}
	if cmd.json {
		return writeJSON(con, catalog)
	}
	rows := make([][]string, len(catalog.Definitions))
	for i, d := range catalog.Definitions {
		rows[i] = []string{d.Kind, d.Handle, d.Title}
	}
	con.Table([]string{"Kind", "Handle", "Title"}, rows)
	con.Infof("Catalog version %s. Use --json for full definitions and field types.", catalog.Version)
	return nil
}
