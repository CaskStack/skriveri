package skriveri

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/console"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
	"github.com/caskstack/skriveri/storage/flatfile"
)

// The skriveri:export and skriveri:import commands move content between
// the active store and a flat-file content directory, through the
// repository interfaces only (storage.Copy), so they work whichever driver
// is in use. Moving from flat files to the database is: set
// SKRIVERI_DRIVER=database, run migrate, then skriveri:import content.

// pathArgument resolves a directory given on the command line against the
// application's base path, as SKRIVERI_CONTENT_PATH is.
func (c *CMS) pathArgument(arg string) (string, error) {
	arg = strings.TrimSpace(arg)
	if arg == "" {
		return "", errors.New("skriveri: the path is empty: give a directory, such as content-export")
	}
	if !filepath.IsAbs(arg) {
		arg = filepath.Join(c.basePath, arg)
	}

	return filepath.Clean(arg), nil
}

// samePath reports whether a and b name the same directory, following
// symbolic links where they exist.
func samePath(a, b string) bool {
	resolve := func(p string) string {
		if abs, err := filepath.Abs(p); err == nil {
			p = abs
		}
		if real, err := filepath.EvalSymlinks(p); err == nil {
			p = real
		}
		return filepath.Clean(p)
	}

	return resolve(a) == resolve(b)
}

// activeEntriesDir returns the directory the active store keeps its entry
// files in, or "" when it keeps entries elsewhere, such as in a database.
func (c *CMS) activeEntriesDir(s storage.Store) string {
	if rooted, ok := s.(interface{ Root() string }); ok {
		return rooted.Root()
	}
	if c.cfg.Store == nil && c.cfg.Driver == DriverFlatFile {
		return c.cfg.ContentPath
	}

	return ""
}

// databaseError returns err, explaining it when entries live in the
// database, whose table migrate may not have created yet.
func (c *CMS) databaseError(err error) error {
	var taken *storage.SlugTakenError
	var ce *commandError
	if errors.As(err, &ce) || !c.usesDatabase() || errors.As(err, &taken) || errors.Is(err, storage.ErrNotFound) {
		return err
	}

	return &commandError{code: codeDatabase, message: c.databaseProblem(err).Message, exit: 1}
}

// keepDefinitions leaves configuration files in place, including reusable
// fieldsets and the blueprints that import them. Saving their definitions
// does nothing. Export and import copy into it when the
// other side is the very directory the active configuration lives in, so
// the copy doesn't rewrite those files and lose their comments and layout.
type keepDefinitions struct{ storage.Store }

func (s keepDefinitions) Collections() storage.CollectionRepository {
	return keptCollections{s.Store.Collections()}
}

func (s keepDefinitions) Blueprints() storage.BlueprintRepository {
	repo := keptBlueprints{s.Store.Blueprints()}
	if sources, ok := repo.BlueprintRepository.(storage.BlueprintSources); ok {
		return keptBlueprintSources{repo, sources}
	}
	return repo
}

func (s keepDefinitions) Taxonomies() storage.TaxonomyRepository {
	return keptTaxonomies{s.Store.Taxonomies()}
}

type keptTaxonomies struct{ storage.TaxonomyRepository }

func (keptTaxonomies) Save(context.Context, *content.Taxonomy) error { return nil }

type keptCollections struct{ storage.CollectionRepository }

func (keptCollections) Save(context.Context, *content.Collection) error { return nil }

type keptBlueprints struct{ storage.BlueprintRepository }

func (keptBlueprints) Save(context.Context, *content.Blueprint) error { return nil }

type keptBlueprintSources struct {
	keptBlueprints
	storage.BlueprintSources
}

func (keptBlueprintSources) SaveFieldset(context.Context, *content.Blueprint) error { return nil }

func (s keepDefinitions) GlobalSets() storage.GlobalSetRepository {
	return keptGlobalSets{s.Store.GlobalSets()}
}

type keptGlobalSets struct{ storage.GlobalSetRepository }

func (keptGlobalSets) Save(context.Context, *content.GlobalSet) error { return nil }

func (s keepDefinitions) Forms() storage.FormRepository {
	return keptForms{s.Store.Forms()}
}

type keptForms struct{ storage.FormRepository }

func (keptForms) Save(context.Context, *content.Form) error { return nil }

func (s keepDefinitions) Navigations() storage.NavigationRepository {
	return keptNavigations{s.Store.Navigations()}
}

func (s keepDefinitions) PageTrees() storage.PageTreeRepository {
	return keptPageTrees{s.Store.PageTrees()}
}

type keptPageTrees struct{ storage.PageTreeRepository }

func (keptPageTrees) Save(context.Context, *content.PageTree) error { return nil }

type keptNavigations struct{ storage.NavigationRepository }

func (keptNavigations) Save(context.Context, *content.Navigation) error { return nil }

// configDir reports whether dir is the content path, where the active
// store's collections and blueprints live.
func (c *CMS) configDir(dir string) bool {
	return c.cfg.Store == nil && samePath(dir, c.cfg.ContentPath)
}

// transferCounts counts what a copy covers.
type transferCounts struct {
	Collections int `json:"collections"`
	Blueprints  int `json:"blueprints"`
	Fieldsets   int `json:"fieldsets,omitempty"`
	Taxonomies  int `json:"taxonomies"`
	// Terms counts the stored terms: those with a title or fields.
	Terms int `json:"terms"`
	// Globals counts the global sets that have values.
	Globals     int `json:"globals"`
	Forms       int `json:"forms,omitempty"`
	Navigations int `json:"navigations,omitempty"`
	PageTrees   int `json:"page_trees,omitempty"`
}

func countDefinitions(ctx context.Context, s storage.Store) (transferCounts, error) {
	cols, err := s.Collections().All(ctx)
	if err != nil {
		return transferCounts{}, err
	}
	bps, err := s.Blueprints().All(ctx)
	if err != nil {
		return transferCounts{}, err
	}

	fieldsets := 0
	if sources, ok := s.Blueprints().(storage.BlueprintSources); ok {
		sets, err := sources.Fieldsets(ctx)
		if err != nil {
			return transferCounts{}, err
		}
		fieldsets = len(sets)
	}

	taxes, err := s.Taxonomies().All(ctx)
	if err != nil {
		return transferCounts{}, err
	}
	terms := 0
	for _, t := range taxes {
		list, err := s.Terms().All(ctx, t.Handle)
		if err != nil {
			return transferCounts{}, err
		}
		terms += len(list)
	}
	globals, err := s.Globals().All(ctx)
	if err != nil {
		return transferCounts{}, err
	}

	forms, err := s.Forms().All(ctx)
	if err != nil {
		return transferCounts{}, err
	}

	menus, err := s.Navigations().All(ctx)
	if err != nil {
		return transferCounts{}, err
	}
	trees, err := s.PageTrees().All(ctx)
	if err != nil {
		return transferCounts{}, err
	}
	return transferCounts{
		Collections: len(cols), Blueprints: len(bps), Fieldsets: fieldsets,
		Taxonomies: len(taxes), Terms: terms, Globals: len(globals), Forms: len(forms),
		Navigations: len(menus), PageTrees: len(trees),
	}, nil
}

// exportCommand writes the active store's content to a flat-file content
// directory.
type exportCommand struct {
	cms  *CMS
	json bool
	revs revisionTransfer
}

func (*exportCommand) Name() string { return "skriveri:export" }
func (*exportCommand) Description() string {
	return "Write every collection, blueprint, fieldset, taxonomy, term, global set, form definition, and entry to a flat-file content directory, ready to commit to Git (--json for machine-readable output)"
}

func (cmd *exportCommand) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&cmd.json, "json", false, `Print a JSON object {path, collections, blueprints, fieldsets, taxonomies, terms, globals, forms, navigations, page_trees, entries} of what was written; empty fieldset, form, navigation and page tree counts are omitted, terms counts the stored terms, globals the global sets with values, and revisions, with --with-revisions, the revisions written`)
	cmd.revs.flags(flags, "Also write the revisions (the history of entries and global sets), to --revisions-path")
}

func (*exportCommand) Arguments() []laravel.Argument {
	return []laravel.Argument{{Name: "path", Description: "The directory to write to, such as content-export; relative to the application's base path. It is created if needed. Required."}}
}

func (cmd *exportCommand) Run(ctx context.Context, con *console.Console) error {
	return cmd.cms.finish(ctx, con, cmd.json, cmd.run(ctx, con))
}

func (cmd *exportCommand) run(ctx context.Context, con *console.Console) error {
	if err := required(con, "path", "skriveri:export content-export"); err != nil {
		return err
	}
	dir, err := cmd.cms.pathArgument(con.Args[0])
	if err != nil {
		return usageError("path", "%s", err.Error())
	}
	src, err := cmd.cms.Store()
	if err != nil {
		return err
	}
	if active := cmd.cms.activeEntriesDir(src); active != "" && samePath(dir, active) {
		return usageError("path", "skriveri: %s is the active content directory, which already holds these entries: export to another directory, such as content-export", dir)
	}
	if fi, err := os.Stat(dir); err == nil && !fi.IsDir() {
		return usageError("path", "skriveri: %s is a file, not a directory: give a directory to export to", dir)
	}
	files, err := flatfile.Open(dir, flatfile.WithoutWatching(), flatfile.WithFieldTypes(cmd.cms.types))
	if err != nil {
		return err
	}
	defer files.Close()
	var dst storage.Store = files
	shared := cmd.cms.configDir(dir)
	if shared {
		// The collections and blueprints are already there.
		dst = keepDefinitions{files}
	}
	revDir, err := cmd.revs.dir(cmd.cms, dir)
	if err != nil {
		return err
	}
	n, err := storage.Copy(ctx, dst, src)
	if err != nil {
		return cmd.cms.databaseError(fmt.Errorf("skriveri: export to %s stopped after %d entries: %w", dir, n, err))
	}
	revs := 0
	if revDir != "" {
		from, err := cmd.cms.RevisionStore()
		if err != nil {
			return err
		}
		if revs, err = storage.CopyRevisions(ctx, flatfile.NewRevisions(revDir), from); err != nil {
			return cmd.cms.databaseError(fmt.Errorf("skriveri: exporting the revisions to %s stopped after %d: %w", revDir, revs, err))
		}
	}
	counts, err := countDefinitions(ctx, src)
	if err != nil {
		return err
	}
	if shared {
		counts.Fieldsets, counts.Forms, counts.Navigations, counts.PageTrees = 0, 0, 0, 0
	}
	var extra []ExportResult
	for _, h := range hooks[Exporter](cmd.cms) {
		res, err := h.Export(ctx, dir)
		if err != nil {
			return err
		}
		extra = append(extra, res)
	}
	if cmd.json {
		out := map[string]any{"path": dir, "collections": counts.Collections, "blueprints": counts.Blueprints, "taxonomies": counts.Taxonomies, "terms": counts.Terms, "globals": counts.Globals, "entries": n}
		if counts.Fieldsets > 0 {
			out["fieldsets"] = counts.Fieldsets
		}
		if counts.Forms > 0 {
			out["forms"] = counts.Forms
		}
		if counts.PageTrees > 0 {
			out["page_trees"] = counts.PageTrees
		}
		if counts.Navigations > 0 {
			out["navigations"] = counts.Navigations
		}
		if revDir != "" {
			out["revisions"], out["revisions_path"] = revs, revDir
		}
		for _, res := range extra {
			for k, v := range res.JSON {
				out[k] = v
			}
		}
		return writeJSON(con, out)
	}
	for _, res := range extra {
		for _, line := range res.Lines {
			con.Info(line)
		}
	}
	con.Successf("Exported %d entries, %d collections, %d blueprints, and the values of %d global sets to %s.", n, counts.Collections, counts.Blueprints, counts.Globals, dir)
	if counts.Fieldsets > 0 {
		con.Infof("Exported %s.", plural(counts.Fieldsets, "fieldset", "fieldsets"))
	}
	if counts.PageTrees > 0 {
		con.Infof("Exported %s.", plural(counts.PageTrees, "page tree", "page trees"))
	}
	if counts.Navigations > 0 {
		con.Infof("Exported %s.", plural(counts.Navigations, "menu", "menus"))
	}
	if counts.Forms > 0 {
		con.Infof("Exported %s.", plural(counts.Forms, "form definition", "form definitions"))
	}
	if counts.Taxonomies > 0 {
		con.Infof("Exported %d taxonomies and %d stored terms.", counts.Taxonomies, counts.Terms)
	}
	if revDir != "" {
		con.Successf("Exported %s to %s.", plural(revs, "revision", "revisions"), revDir)
	}

	return nil
}

// importCommand copies a flat-file content directory into the active
// store.
type importCommand struct {
	cms    *CMS
	json   bool
	dryRun bool
	revs   revisionTransfer
}

func (*importCommand) Name() string { return "skriveri:import" }
func (*importCommand) Description() string {
	return "Copy the collections, blueprints, fieldsets, taxonomies, terms, global sets, form definitions, and entries of a flat-file content directory into the active store (--dry-run to preview, --json for machine-readable output)"
}

func (cmd *importCommand) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&cmd.json, "json", false, `Print a JSON object {path, dry_run, collections, blueprints, fieldsets, taxonomies, terms, globals, forms, navigations, page_trees, entries: {total, created, updated, unchanged}, conflicts, skipped}; empty fieldset, form, navigation and page tree counts are omitted, terms counts the stored terms, and globals the global sets with values`)
	flags.BoolVar(&cmd.dryRun, "dry-run", false, "Report what the import would change without changing anything")
	cmd.revs.flags(flags, "Also copy the revisions (the history of entries and global sets) from --revisions-path into the active revision store")
}

func (*importCommand) Arguments() []laravel.Argument {
	return []laravel.Argument{{Name: "path", Description: "The content directory to read, such as content; relative to the application's base path (required)"}}
}

// importPlan is what an import changes.
type importPlan struct {
	Path        string         `json:"path"`
	DryRun      bool           `json:"dry_run"`
	Collections int            `json:"collections"`
	Blueprints  int            `json:"blueprints"`
	Fieldsets   int            `json:"fieldsets,omitempty"`
	Taxonomies  int            `json:"taxonomies"`
	Terms       int            `json:"terms"`
	Globals     int            `json:"globals"`
	Forms       int            `json:"forms,omitempty"`
	Navigations int            `json:"navigations,omitempty"`
	PageTrees   int            `json:"page_trees,omitempty"`
	Entries     importCounts   `json:"entries"`
	Conflicts   []slugConflict `json:"conflicts"`
	Skipped     []Problem      `json:"skipped"`
	// Revisions counts the revisions read, with --with-revisions; the
	// active store's are kept, so copying again adds only what is new.
	Revisions *int `json:"revisions,omitempty"`
	// entries are the source's entries, in collection order.
	entries []*content.Entry
}

// importCounts counts the entries an import creates, updates, and leaves
// unchanged.
type importCounts struct {
	Total     int `json:"total"`
	Created   int `json:"created"`
	Updated   int `json:"updated"`
	Unchanged int `json:"unchanged"`
}

// slugConflict is an entry to import whose slug another entry of the
// active store already uses.
type slugConflict struct {
	ID         string `json:"id"`
	Collection string `json:"collection"`
	Slug       string `json:"slug"`
	// TakenBy is the ID of the active store's entry with the slug.
	TakenBy string `json:"taken_by"`
	Message string `json:"message"`
}

func (cmd *importCommand) Run(ctx context.Context, con *console.Console) error {
	return cmd.cms.finish(ctx, con, cmd.json, cmd.run(ctx, con))
}

func (cmd *importCommand) run(ctx context.Context, con *console.Console) error {
	if err := required(con, "path", "skriveri:import content"); err != nil {
		return err
	}
	dir, err := cmd.cms.pathArgument(con.Args[0])
	if err != nil {
		return usageError("path", "%s", err.Error())
	}
	fi, err := os.Stat(dir)
	if err != nil || !fi.IsDir() {
		return usageError("path", "skriveri: %s is not a directory: give a flat-file content directory, one with collections/ and blueprints/ in it, such as content", dir)
	}
	dst, err := cmd.cms.Store()
	if err != nil {
		return err
	}
	if active := cmd.cms.activeEntriesDir(dst); active != "" && samePath(dir, active) {
		return usageError("path", "skriveri: %s is the active content directory, so its entries are already in the active store: there is nothing to import; to move them to the database, set SKRIVERI_DRIVER=database and run migrate first", dir)
	}
	src, err := flatfile.Open(dir, flatfile.WithoutWatching(), flatfile.WithFieldTypes(cmd.cms.types))
	if err != nil {
		return err
	}
	defer src.Close()

	plan, err := planImport(ctx, dst, src)
	if err != nil {
		return cmd.cms.databaseError(err)
	}
	plan.Path, plan.DryRun = dir, cmd.dryRun
	for i, p := range plan.Skipped {
		plan.Skipped[i].Path = cmd.cms.relPath(p.Path)
	}
	if cmd.cms.configDir(dir) {
		// Importing the entry files beside the active configuration, as
		// when moving to the database: the collections and blueprints are
		// already in place, so they are not rewritten.
		dst = keepDefinitions{dst}
		plan.Collections, plan.Blueprints, plan.Fieldsets, plan.Taxonomies = 0, 0, 0, 0
		plan.Forms, plan.Navigations, plan.PageTrees = 0, 0, 0
	}
	revDir, err := cmd.revs.dir(cmd.cms, dir)
	if err != nil {
		return err
	}
	if revDir != "" {
		if fi, err := os.Stat(revDir); err != nil || !fi.IsDir() {
			return usageError("revisions-path", "skriveri: %s is not a directory of revisions: give the directory skriveri:export --with-revisions wrote them to with --revisions-path", revDir)
		}
	}
	if len(plan.Skipped) > 0 {
		first := plan.Skipped[0]
		return invalidImport(fmt.Errorf("%s: %s", first.Path, first.Message))
	}
	if err := cmd.cms.checkImport(ctx, src, plan); err != nil {
		return invalidImport(err)
	}
	if revDir != "" {
		n, err := cmd.revs.importFrom(ctx, cmd.cms, revDir, false)
		if err != nil {
			return invalidImport(err)
		}
		plan.Revisions = &n
	}
	if len(plan.Conflicts) == 0 && !cmd.dryRun {
		progress, err := storage.CopyWithProgress(ctx, dst, src)
		if err != nil {
			return plan.interrupted(err, progress, 0)
		}
		if revDir != "" {
			n, err := cmd.revs.importFrom(ctx, cmd.cms, revDir, true)
			if err != nil {
				progress.Phase = "revisions"
				return plan.interrupted(err, progress, n)
			}
		}
	}

	if cmd.json {
		if err := writeJSON(con, plan); err != nil {
			return err
		}
	} else {
		cmd.report(con, plan)
	}
	if len(plan.Conflicts) > 0 {
		con.Errorf("Nothing was imported: %d entries use a slug that another entry already uses in the active store. Rename one of each pair, or delete the active store's entry, and import again.", len(plan.Conflicts))
		return console.Exit(1)
	}

	return nil
}

// report prints the plan for people.
func (cmd *importCommand) report(con *console.Console, plan *importPlan) {
	for _, p := range plan.Skipped {
		con.Warnf("Skipped %s: %s", p.Path, p.Message)
	}
	for _, c := range plan.Conflicts {
		con.Error(c.Message)
	}
	if len(plan.Conflicts) > 0 {
		return
	}
	e := plan.Entries
	verb := "Imported"
	if plan.DryRun {
		verb = "Would import"
	}
	con.Table([]string{"Entries", "Count"}, [][]string{
		{"created", fmt.Sprint(e.Created)},
		{"updated", fmt.Sprint(e.Updated)},
		{"unchanged", fmt.Sprint(e.Unchanged)},
		{"total", fmt.Sprint(e.Total)},
	})
	if plan.Fieldsets > 0 {
		con.Infof("%s %s.", verb, plural(plan.Fieldsets, "fieldset", "fieldsets"))
	}
	if plan.PageTrees > 0 {
		con.Infof("%s %s.", verb, plural(plan.PageTrees, "page tree", "page trees"))
	}
	if plan.Navigations > 0 {
		con.Infof("%s %s.", verb, plural(plan.Navigations, "menu", "menus"))
	}
	if plan.Forms > 0 {
		con.Infof("%s %s.", verb, plural(plan.Forms, "form definition", "form definitions"))
	}
	if plan.Globals > 0 {
		con.Infof("%s the values of %d global sets.", verb, plan.Globals)
	}
	if plan.Revisions != nil {
		con.Infof("%s %s.", verb, plural(*plan.Revisions, "revision", "revisions"))
	}
	if plan.Collections+plan.Blueprints > 0 {
		con.Successf("%s %d entries, %d collections, and %d blueprints from %s.", verb, e.Total, plan.Collections, plan.Blueprints, plan.Path)
	} else {
		con.Successf("%s %d entries from %s.", verb, e.Total, plan.Path)
	}
	if plan.Terms > 0 {
		con.Infof("%s %d stored terms.", verb, plan.Terms)
	}
	if plan.DryRun {
		con.Info("This was a dry run: nothing changed. Run the command again without --dry-run to import.")
	}
}

// planImport works out what copying src into dst changes, and which
// entries' slugs are already taken in dst, including unsafe swaps.
func planImport(ctx context.Context, dst, src storage.Store) (*importPlan, error) {
	counts, err := countDefinitions(ctx, src)
	if err != nil {
		return nil, err
	}
	plan := &importPlan{
		Collections: counts.Collections, Blueprints: counts.Blueprints, Fieldsets: counts.Fieldsets,
		Taxonomies: counts.Taxonomies, Terms: counts.Terms, Globals: counts.Globals, Forms: counts.Forms,
		Navigations: counts.Navigations, PageTrees: counts.PageTrees,
		Conflicts: []slugConflict{}, Skipped: []Problem{},
	}
	if pr, ok := src.(problemReporter); ok {
		for _, p := range pr.Problems() {
			plan.Skipped = append(plan.Skipped, Problem{Path: p.Path, Message: p.Err.Error(), Kind: string(p.Kind)})
		}
	}
	cols, err := src.Collections().All(ctx)
	if err != nil {
		return nil, err
	}

	for _, col := range cols {
		list, err := src.Entries().Query(ctx, content.NewQuery(col.Handle).WithSite(content.AllSites))
		if err != nil {
			return nil, err
		}

		plan.entries = append(plan.entries, list...)
	}
	for _, e := range plan.entries {
		plan.Entries.Total++
		existing, err := dst.Entries().Find(ctx, e.ID)
		switch {
		case errors.Is(err, storage.ErrNotFound):
			plan.Entries.Created++
		case err != nil:
			return nil, err
		case existing.Collection != e.Collection || existing.Site != e.Site || existing.Origin != e.Origin:
			return nil, invalidImport(fmt.Errorf("entry %s conflicts with its destination collection, site or origin", e.ID))
		case sameEntry(existing, e):
			plan.Entries.Unchanged++
			continue
		default:
			plan.Entries.Updated++
		}
		if existing != nil && existing.Collection == e.Collection && existing.Site == e.Site && existing.Slug == e.Slug {
			continue
		}
		holder, err := dst.Entries().FindBySlugInSite(ctx, e.Collection, e.Site, e.Slug)
		switch {
		case errors.Is(err, storage.ErrNotFound):
		case err != nil:
			return nil, err
		case holder.ID != e.ID:
			plan.Conflicts = append(plan.Conflicts, slugConflict{
				ID: e.ID, Collection: e.Collection, Slug: e.Slug, TakenBy: holder.ID,
				Message: slugConflictMessage(e, holder.ID),
			})
		}
	}

	return plan, nil
}

// slugConflictMessage says that e cannot be imported because entry
// holder has its slug.
func slugConflictMessage(e *content.Entry, holder string) string {
	if e.Site != "" {
		return fmt.Sprintf("skriveri: entry %s (%s/%s/%s) cannot be imported: entry %s already uses the slug %q in collection %q in site %q", e.ID, e.Collection, e.Site, e.Slug, holder, e.Slug, e.Collection, e.Site)
	}

	return fmt.Sprintf("skriveri: entry %s (%s/%s) cannot be imported: entry %s already uses the slug %q in collection %q", e.ID, e.Collection, e.Slug, holder, e.Slug, e.Collection)
}

// sameEntry reports whether saving b over a would change nothing a store
// keeps: the collection, site, origin, slug, status, date, and data. Data
// is compared in plain form ([content.SameData]), at every depth, so the
// same value read by two drivers compares equal, a time in any location
// among them.
func sameEntry(a, b *content.Entry) bool {
	if a.Collection != b.Collection || a.Site != b.Site || a.Origin != b.Origin || a.Slug != b.Slug || status(a) != status(b) || !a.Date.Equal(b.Date) {
		return false
	}

	return content.SameData(a.Data, b.Data)
}
