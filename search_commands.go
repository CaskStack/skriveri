package skriveri

import (
	"context"
	"flag"

	laravel "go.laravel.com"
	"go.laravel.com/console"
)

// searchReindexCommand brings the search index up to date.
type searchReindexCommand struct {
	cms  *CMS
	json bool
}

func (*searchReindexCommand) Name() string { return "skriveri:search:reindex" }
func (*searchReindexCommand) Description() string {
	return "Bring the search index of a collection's entries, or of every collection's, up to date after an upgrade or a blueprint change; searches are correct without it, only slower (--json for machine-readable output)"
}

func (cmd *searchReindexCommand) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&cmd.json, "json", false, `Print a JSON object {collection, reindexed}: the collection ("" for all) and how many entries were changed; 0 with the flat-file driver, which keeps no index`)
}

func (*searchReindexCommand) Arguments() []laravel.Argument {
	return []laravel.Argument{{Name: "collection", Description: "The collection to reindex, such as blog (default: every collection)"}}
}

func (cmd *searchReindexCommand) Run(ctx context.Context, con *console.Console) error {
	return cmd.cms.finish(ctx, con, cmd.json, cmd.run(ctx, con))
}

func (cmd *searchReindexCommand) run(ctx context.Context, con *console.Console) error {
	collection := ""
	if len(con.Args) > 0 {
		collection = con.Args[0]
	}
	n, err := cmd.cms.ReindexSearch(ctx, collection)
	if err != nil {
		return err
	}
	if cmd.json {
		return writeJSON(con, map[string]any{"collection": collection, "reindexed": n})
	}
	con.Successf("Reindexed %s.", plural(n, "entry", "entries"))

	return nil
}
