package skriveri

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/console"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// The taxonomy commands: skriveri:taxonomies, skriveri:terms,
// skriveri:make:taxonomy, and skriveri:term:rename.

// Error codes of the taxonomy commands, as the MCP tools use them.
const (
	codeTermExists = "term_exists"
)

// taxonomyCommands returns the taxonomy commands, bound to c.
func (c *CMS) taxonomyCommands() []laravel.Command {
	return []laravel.Command{
		&taxonomiesCommand{cms: c},
		&termsCommand{cms: c},
		&makeTaxonomyCommand{cms: c},
		&renameTermCommand{cms: c},
	}
}

// taxonomyCommandError explains a missing taxonomy or term, or returns nil.
func (c *CMS) taxonomyCommandError(ctx context.Context, err error) *commandError {
	var notFound *storage.NotFoundError
	if !errors.As(err, &notFound) {
		return nil
	}
	switch notFound.Kind {
	case "taxonomy":
		return c.unknownTaxonomy(ctx, notFound.Key)
	case "term":
		taxonomy, slug, _ := strings.Cut(notFound.Key, "/")
		return &commandError{
			code:    codeTermNotFound,
			message: fmt.Sprintf("skriveri: taxonomy %q has no term %q: no entry uses it and it has no stored data; list the terms with skriveri:terms %s", taxonomy, slug, taxonomy),
			details: map[string]any{"taxonomy": taxonomy, "term": slug},
			exit:    1,
		}
	}

	return nil
}

// unknownTaxonomy explains that no taxonomy has a handle, listing those
// that exist.
func (c *CMS) unknownTaxonomy(ctx context.Context, handle string) *commandError {
	handles := []string{}
	if all, err := c.Taxonomies(ctx); err == nil {
		for _, t := range all {
			handles = append(handles, t.Handle)
		}
	}
	msg := fmt.Sprintf("skriveri: there is no taxonomy %q: ", handle)
	if len(handles) == 0 {
		msg += "there are no taxonomies yet; create one with skriveri:make:taxonomy"
	} else {
		msg += "use one of " + strings.Join(handles, ", ")
	}

	return &commandError{
		code:    codeTaxonomyNotFound,
		message: msg,
		details: map[string]any{"taxonomy": handle, "taxonomies": handles},
		exit:    1,
	}
}

// taxonomiesCommand lists the taxonomies.
type taxonomiesCommand struct {
	cms  *CMS
	json bool
}

func (*taxonomiesCommand) Name() string { return "skriveri:taxonomies" }
func (*taxonomiesCommand) Description() string {
	return "List the taxonomies with their term counts (--json for machine-readable output)"
}

func (cmd *taxonomiesCommand) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&cmd.json, "json", false, `Print a JSON array of {handle, title, route, blueprint, terms}; route and blueprint are null when unset, terms is how many terms there are`)
}

func (cmd *taxonomiesCommand) Run(ctx context.Context, con *console.Console) error {
	return cmd.cms.finish(ctx, con, cmd.json, cmd.run(ctx, con))
}

func (cmd *taxonomiesCommand) run(ctx context.Context, con *console.Console) error {
	all, err := cmd.cms.Taxonomies(ctx)
	if err != nil {
		return err
	}
	list := make([]map[string]any, len(all))
	rows := make([][]string, len(all))
	for i, t := range all {
		_, n, err := cmd.cms.Terms(ctx, t.Handle, TermsOptions{Limit: 1})
		if err != nil {
			return err
		}
		item := taxonomyJSON(t)
		item["terms"] = n
		list[i] = item
		rows[i] = []string{t.Handle, t.TaxonomyTitle(), orDash(t.Route), orDash(t.Blueprint), fmt.Sprint(n)}
	}
	if cmd.json {
		return writeJSON(con, list)
	}
	if len(all) == 0 {
		con.Info("There are no taxonomies yet. Create one with skriveri:make:taxonomy.")
		return nil
	}
	con.Table([]string{"Handle", "Title", "Route", "Blueprint", "Terms"}, rows)

	return nil
}

// orDash returns s, or "-" when s is empty.
func orDash(s string) string {
	if s == "" {
		return "-"
	}

	return s
}

// termsCommand lists a taxonomy's terms.
type termsCommand struct {
	cms       *CMS
	json      bool
	search    string
	sort      string
	desc      bool
	limit     int
	offset    int
	withTotal bool
}

func (*termsCommand) Name() string { return "skriveri:terms" }
func (*termsCommand) Description() string {
	return "List a taxonomy's terms with how many entries use each (--json for machine-readable output)"
}

func (cmd *termsCommand) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&cmd.json, "json", false, `Print a JSON array of {slug, title, count, stored, updated_at}; count is how many entries use the term, stored whether it has stored data`)
	flags.StringVar(&cmd.search, "search", "", "Only list terms whose title or slug contains this `text`, ignoring case")
	flags.StringVar(&cmd.sort, "sort", TermSortTitle, "Order by `title`, slug, or count")
	flags.BoolVar(&cmd.desc, "desc", false, "Reverse the order (with --sort=count, the most used first)")
	flags.IntVar(&cmd.limit, "limit", 0, "List at most this many `terms` (0 lists all)")
	flags.IntVar(&cmd.offset, "offset", 0, "Skip this many `terms` before listing, for paging with --limit")
	flags.BoolVar(&cmd.withTotal, "with-total", false, `With --json, print {terms, pagination: {total, limit, offset}} instead of the bare array, so a page says how many terms match`)
}

func (*termsCommand) Arguments() []laravel.Argument {
	return []laravel.Argument{{Name: "taxonomy", Description: "The taxonomy's handle, such as tags (required)"}}
}

func (cmd *termsCommand) Run(ctx context.Context, con *console.Console) error {
	return cmd.cms.finish(ctx, con, cmd.json, cmd.run(ctx, con))
}

func (cmd *termsCommand) run(ctx context.Context, con *console.Console) error {
	if err := required(con, "taxonomy", "skriveri:terms tags"); err != nil {
		return err
	}
	switch cmd.sort {
	case TermSortTitle, TermSortSlug, TermSortCount:
	default:
		return usageError("sort", "skriveri: cannot sort terms by %q: use title, slug, or count", cmd.sort)
	}
	if cmd.limit < 0 {
		return usageError("limit", "skriveri: the limit must be 0 (no limit) or more")
	}
	if cmd.offset < 0 {
		return usageError("offset", "skriveri: the offset must be 0 or more")
	}
	list, total, err := cmd.cms.Terms(ctx, con.Args[0], TermsOptions{Search: cmd.search, Sort: cmd.sort, Desc: cmd.desc, Limit: cmd.limit, Offset: cmd.offset})
	if err != nil {
		return err
	}
	if cmd.json {
		out := make([]map[string]any, len(list))
		for i, sum := range list {
			out[i] = termSummaryJSON(sum)
		}
		if cmd.withTotal {
			return writeJSON(con, map[string]any{"terms": out, "pagination": map[string]any{"total": total, "limit": cmd.limit, "offset": cmd.offset}})
		}
		return writeJSON(con, out)
	}
	if len(list) == 0 {
		if total > 0 {
			con.Infof("No terms of %s are left past offset %d; it has %d.", con.Args[0], cmd.offset, total)
		} else if cmd.search != "" {
			con.Infof("No terms of %s match %q.", con.Args[0], cmd.search)
		} else {
			con.Infof("Taxonomy %s has no terms yet. Entries add terms as they use them.", con.Args[0])
		}
		return nil
	}
	rows := make([][]string, len(list))
	for i, sum := range list {
		rows[i] = []string{sum.Slug, sum.Title, fmt.Sprint(sum.Count), yesNo(sum.Stored)}
	}
	con.Table([]string{"Slug", "Title", "Entries", "Stored"}, rows)
	if len(list) < total {
		if cmd.offset > 0 {
			con.Infof("Showing %d of %d terms, from offset %d.", len(list), total, cmd.offset)
		} else {
			con.Infof("Showing %d of %d terms.", len(list), total)
		}
	}

	return nil
}

// makeTaxonomyCommand creates a taxonomy.
type makeTaxonomyCommand struct {
	cms       *CMS
	json      bool
	title     string
	route     string
	blueprint string
}

func (*makeTaxonomyCommand) Name() string { return "skriveri:make:taxonomy" }
func (*makeTaxonomyCommand) Description() string {
	return "Create a taxonomy, such as tags, optionally with a --route for its terms' pages and a --blueprint for their fields; never overwrites (--json for machine-readable output)"
}

func (cmd *makeTaxonomyCommand) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&cmd.json, "json", false, `Print the taxonomy as a JSON object {handle, title, route, blueprint}`)
	flags.StringVar(&cmd.title, "title", "", "The taxonomy's `title`; made from the handle when unset")
	flags.StringVar(&cmd.route, "route", "", "The `pattern` of its terms' pages, such as /tags/{slug}; none when unset")
	flags.StringVar(&cmd.blueprint, "blueprint", "", "The `handle` of an existing blueprint for the terms' fields besides their title; none when unset")
}

func (*makeTaxonomyCommand) Arguments() []laravel.Argument {
	return []laravel.Argument{{Name: "handle", Description: "The taxonomy's handle, such as tags (required)"}}
}

func (cmd *makeTaxonomyCommand) Run(ctx context.Context, con *console.Console) error {
	return cmd.cms.finish(ctx, con, cmd.json, cmd.run(ctx, con))
}

func (cmd *makeTaxonomyCommand) run(ctx context.Context, con *console.Console) error {
	if err := required(con, "handle", "skriveri:make:taxonomy tags --route=/tags/{slug}"); err != nil {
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
	tax := &content.Taxonomy{Handle: handle, Title: title, Route: strings.TrimSpace(cmd.route), Blueprint: strings.TrimSpace(cmd.blueprint)}
	if err := cmd.cms.CreateTaxonomy(ctx, tax); err != nil {
		return err
	}
	if cmd.json {
		return writeJSON(con, taxonomyJSON(tax))
	}
	con.Successf("Created taxonomy %q.", handle)
	con.Infof("Add a field of type terms with config taxonomy: %s to a blueprint to tag its entries.", handle)
	if tax.Route != "" {
		con.Infof("Its terms' pages follow %s.", tax.Route)
	}

	return nil
}

// renameTermCommand renames a term in every entry that uses it.
type renameTermCommand struct {
	cms   *CMS
	json  bool
	merge bool
}

func (*renameTermCommand) Name() string { return "skriveri:term:rename" }
func (*renameTermCommand) Description() string {
	return "Give a term a new slug in every entry that uses it, moving its stored data; --merge combines it with an existing term (--json for machine-readable output)"
}

func (cmd *renameTermCommand) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&cmd.json, "json", false, `Print a JSON object {taxonomy, from, to, merged, entries}; entries is how many entries changed`)
	flags.BoolVar(&cmd.merge, "merge", false, "When a term with the new slug exists, merge the two, keeping that term's data")
}

func (*renameTermCommand) Arguments() []laravel.Argument {
	return []laravel.Argument{
		{Name: "taxonomy", Description: "The taxonomy's handle, such as tags (required)"},
		{Name: "from", Description: "The term's slug now (required)"},
		{Name: "to", Description: "The term's new slug (required)"},
	}
}

func (cmd *renameTermCommand) Run(ctx context.Context, con *console.Console) error {
	return cmd.cms.finish(ctx, con, cmd.json, cmd.run(ctx, con))
}

func (cmd *renameTermCommand) run(ctx context.Context, con *console.Console) error {
	const example = "skriveri:term:rename tags golang go"
	if len(con.Args) < 3 {
		names := []string{"taxonomy", "from", "to"}
		return usageError(names[len(con.Args)], "skriveri: the %s argument is missing: run it as %s", names[len(con.Args)], example)
	}
	taxonomy, from, to := con.Args[0], con.Args[1], con.Args[2]
	merged := false
	if cmd.merge && from != to {
		if _, err := cmd.cms.Term(ctx, taxonomy, to); err == nil {
			merged = true
		}
	}
	n, err := cmd.cms.RenameTerm(consoleChange(ctx, ""), taxonomy, from, to, cmd.merge)
	if errors.Is(err, ErrExists) {
		return &commandError{code: codeTermExists, message: err.Error() + " (add --merge)", details: map[string]any{"taxonomy": taxonomy, "term": to}, exit: 1}
	}
	if err != nil {
		return err
	}
	if cmd.json {
		return writeJSON(con, map[string]any{"taxonomy": taxonomy, "from": from, "to": to, "merged": merged, "entries": n})
	}
	verb := "Renamed"
	if merged {
		verb = "Merged"
	}
	con.Successf("%s term %q of %s to %q; %s changed.", verb, from, taxonomy, to, count(int64(n), "entry", "entries"))

	return nil
}
