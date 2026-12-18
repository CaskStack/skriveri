package skriveri

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	laravel "go.laravel.com"
	"go.laravel.com/console"

	"github.com/caskstack/skriveri/content"
)

// The asset commands share JSON shapes and errors across transports.
// With --json they print the control panel
// contract's shapes, and errors as {"error": {"code", "message", ...}} with
// the asset error codes the panel and the MCP tools use.

// assetCommandError explains an asset error for whoever runs a command,
// or returns nil when err is not one.
func assetCommandError(err error) *commandError {
	var upErr *content.AssetUploadError
	var aerr *content.AssetError
	switch {
	case errors.As(err, &upErr) && len(upErr.Files) > 0:
		aerr = upErr.Files[0]
	case errors.As(err, &aerr):
	default:
		return nil
	}
	details := map[string]any{}
	if aerr.Field != "" {
		details["field"] = aerr.Field
	}
	if aerr.Path != "" {
		details["path"] = aerr.Path
	}
	if aerr.MaxBytes > 0 {
		details["max_bytes"] = aerr.MaxBytes
	}
	if len(aerr.Allowed) > 0 {
		details["allowed"] = aerr.Allowed
	}

	return &commandError{code: aerr.Code, message: aerr.Error(), details: details, exit: 1}
}

// assetsCommand lists a folder of assets.
type assetsCommand struct {
	cms  *CMS
	json bool
}

func (*assetsCommand) Name() string { return "skriveri:assets" }
func (*assetsCommand) Description() string {
	return "List a folder of assets, the assets root unless given (--json for machine-readable output)"
}

func (cmd *assetsCommand) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&cmd.json, "json", false, `Print {dir, folders: [{name, path}], assets: [{path, name, dir, url, size, mime, kind, modified_at, width?, height?}]}`)
}

func (*assetsCommand) Arguments() []laravel.Argument {
	return []laravel.Argument{{Name: "dir", Description: `The folder, relative to the assets root, such as images; the root unless given`}}
}

func (cmd *assetsCommand) Run(ctx context.Context, con *console.Console) error {
	return cmd.cms.finish(ctx, con, cmd.json, cmd.run(ctx, con))
}

func (cmd *assetsCommand) run(ctx context.Context, con *console.Console) error {
	dir := ""
	if len(con.Args) > 0 {
		dir = con.Args[0]
	}
	listing, err := cmd.cms.Assets(ctx, dir)
	if err != nil {
		return err
	}
	if cmd.json {
		return writeJSON(con, assetListingJSON(listing))
	}
	if len(listing.Folders) == 0 && len(listing.Assets) == 0 {
		con.Info("There are no assets here yet. Add one with skriveri:asset:add <file>.")
		return nil
	}
	rows := make([][]string, 0, len(listing.Folders)+len(listing.Assets))
	for _, f := range listing.Folders {
		rows = append(rows, []string{f.Path + "/", "folder", "", ""})
	}
	for _, a := range listing.Assets {
		rows = append(rows, []string{a.Path, a.Kind, formatBytes(a.Size), a.URL})
	}
	con.Table([]string{"Path", "Kind", "Size", "URL"}, rows)

	return nil
}

// assetAddCommand uploads a file from the local disk.
type assetAddCommand struct {
	cms  *CMS
	json bool
	to   string
	name string
}

func (*assetAddCommand) Name() string { return "skriveri:asset:add" }
func (*assetAddCommand) Description() string {
	return "Add a file to the assets, under a safe name that never overwrites (--json for machine-readable output)"
}

func (cmd *assetAddCommand) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&cmd.json, "json", false, `Print the stored asset: {path, name, dir, url, size, mime, kind, modified_at, width?, height?}`)
	flags.StringVar(&cmd.to, "to", "", "The `folder` to add it to, relative to the assets root, such as images; created when missing")
	flags.StringVar(&cmd.name, "name", "", "The file `name` to store it under, made safe; the file's own name unless given")
}

func (*assetAddCommand) Arguments() []laravel.Argument {
	return []laravel.Argument{{Name: "file", Description: "The file to add, relative to the application's directory (required)"}}
}

func (cmd *assetAddCommand) Run(ctx context.Context, con *console.Console) error {
	return cmd.cms.finish(ctx, con, cmd.json, cmd.run(ctx, con))
}

func (cmd *assetAddCommand) run(ctx context.Context, con *console.Console) error {
	if err := required(con, "file", "skriveri:asset:add photos/cover.jpg --to=images"); err != nil {
		return err
	}
	src, err := cmd.cms.pathArgument(con.Args[0])
	if err != nil {
		return usageError("file", "%s", err.Error())
	}
	f, err := os.Open(src)
	if err != nil {
		return usageError("file", "skriveri: cannot read the file %s: %v", src, err)
	}
	defer f.Close()
	if info, err := f.Stat(); err != nil || !info.Mode().IsRegular() {
		return usageError("file", "skriveri: %s is not a file: give the path of a file to add, such as photos/cover.jpg", src)
	}
	name := cmd.name
	if name == "" {
		name = filepath.Base(src)
	}
	a, err := cmd.cms.StoreAsset(ctx, cmd.to, name, f)
	if err != nil {
		return err
	}
	if cmd.json {
		return writeJSON(con, assetJSON(a))
	}
	con.Successf("Added %s (%s): %s", a.Path, formatBytes(a.Size), a.URL)

	return nil
}

// assetDeleteCommand deletes an asset.
type assetDeleteCommand struct {
	cms  *CMS
	json bool
}

func (*assetDeleteCommand) Name() string { return "skriveri:asset:delete" }
func (*assetDeleteCommand) Description() string {
	return "Delete an asset; entries that use it keep the path (--json for machine-readable output)"
}

func (cmd *assetDeleteCommand) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&cmd.json, "json", false, `Print {deleted: path, references: [{kind, collection, id, slug, title, field, site}]}, the entries, global sets, and terms that still name it`)
}

func (*assetDeleteCommand) Arguments() []laravel.Argument {
	return []laravel.Argument{{Name: "path", Description: "The asset's path, relative to the assets root, such as images/cover.jpg (required)"}}
}

func (cmd *assetDeleteCommand) Run(ctx context.Context, con *console.Console) error {
	return cmd.cms.finish(ctx, con, cmd.json, cmd.run(ctx, con))
}

func (cmd *assetDeleteCommand) run(ctx context.Context, con *console.Console) error {
	if err := required(con, "path", "skriveri:asset:delete images/cover.jpg"); err != nil {
		return err
	}
	p := con.Args[0]
	if err := cmd.cms.DeleteAsset(ctx, p); err != nil {
		return err
	}
	refs, err := cmd.cms.AssetReferences(ctx, p)
	if err != nil {
		return err
	}
	if cmd.json {
		list := make([]map[string]any, len(refs))
		for i, ref := range refs {
			list[i] = map[string]any{"kind": cmp.Or(ref.Kind, ReferenceEntry), "collection": ref.Collection, "id": ref.ID, "slug": ref.Slug, "title": ref.Title, "field": ref.Field, "site": ref.Site}
		}
		return writeJSON(con, map[string]any{"deleted": p, "references": list})
	}
	con.Successf("Deleted %s.", p)
	if len(refs) > 0 {
		one, many := "entry", "entries"
		for _, ref := range refs {
			if ref.Kind != "" && ref.Kind != ReferenceEntry {
				one, many = "document", "documents"
			}
		}
		con.Warn(fmt.Sprintf("%s still name it; edit them to remove it:", plural(len(refs), one, many)))
		for _, ref := range refs {
			con.Line("  " + assetReferenceLine(ref))
		}
	}

	return nil
}

// siteSuffix returns " (site handle)" for a document in a site other than
// the default, and "" for the default.
func siteSuffix(site string) string {
	if site == "" {
		return ""
	}

	return " (site " + site + ")"
}

type assetEditCommand struct {
	cms     *CMS
	name    string
	json    bool
	alt     *string
	caption *string
	to      string
	width   int
	height  int
}

func (cmd *assetEditCommand) Name() string { return cmd.name }

func (cmd *assetEditCommand) Description() string {
	switch cmd.name {
	case "skriveri:asset:metadata":
		return "Replace an asset's alt text and caption"
	case "skriveri:asset:move":
		return "Rename or move an asset to a free path"
	default:
		return "Return the URL of a cached JPEG or PNG variant"
	}
}

func (*assetEditCommand) Arguments() []laravel.Argument {
	return []laravel.Argument{{Name: "path", Description: "The asset path relative to the assets root (required)"}}
}

func (cmd *assetEditCommand) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&cmd.json, "json", false, "Print the result as JSON")
	switch cmd.name {
	case "skriveri:asset:metadata":
		cmd.alt, cmd.caption = nil, nil
		flags.Func("alt", "Alt text (required, use --alt= to clear)", func(v string) error {
			cmd.alt = &v
			return nil
		})
		flags.Func("caption", "Caption (required, use --caption= to clear)", func(v string) error {
			cmd.caption = &v
			return nil
		})
	case "skriveri:asset:move":
		flags.StringVar(&cmd.to, "to", "", "Full destination path relative to the assets root (required)")
	default:
		flags.IntVar(&cmd.width, "width", 0, "Maximum width in pixels (1–2048). Omit to fit by height")
		flags.IntVar(&cmd.height, "height", 0, "Maximum height in pixels (1–2048). Omit to fit by width")
	}
}

func (cmd *assetEditCommand) Run(ctx context.Context, con *console.Console) error {
	return cmd.cms.finish(ctx, con, cmd.json, cmd.run(ctx, con))
}

func (cmd *assetEditCommand) run(ctx context.Context, con *console.Console) error {
	if err := required(con, "path", cmd.name+" images/cover.jpg"); err != nil {
		return err
	}
	p := con.Args[0]
	var a *Asset
	var err error
	switch cmd.name {
	case "skriveri:asset:metadata":
		if cmd.alt == nil || cmd.caption == nil {
			return usageError("metadata", "skriveri: pass both --alt and --caption, using an empty value to clear a field")
		}
		a, err = cmd.cms.SetAssetMetadata(ctx, p, *cmd.alt, *cmd.caption)
	case "skriveri:asset:move":
		if cmd.to == "" {
			return usageError("to", "skriveri: pass the destination path, such as --to=images/cover.jpg")
		}
		a, err = cmd.cms.MoveAsset(ctx, p, cmd.to)
	default:
		url, err := cmd.cms.AssetVariant(ctx, p, cmd.width, cmd.height)
		if err != nil {
			return err
		}
		if cmd.json {
			return writeJSON(con, map[string]string{"url": url})
		}
		con.Line(url)
		return nil
	}
	if err != nil {
		return err
	}
	if cmd.json {
		return writeJSON(con, assetJSON(a))
	}
	con.Successf("Updated %s: %s", a.Path, a.URL)
	return nil
}

// assetReferencesCommand lists what uses an asset.
type assetReferencesCommand struct {
	cms  *CMS
	json bool
}

func (*assetReferencesCommand) Name() string { return "skriveri:asset:references" }
func (*assetReferencesCommand) Description() string {
	return "List the entries, global sets, and terms that name an asset (--json for machine-readable output)"
}

func (cmd *assetReferencesCommand) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&cmd.json, "json", false, `Print {path, references: [{kind, site, collection, collection_title, id, slug, title, field, field_display, edit_url}]}`)
}

func (*assetReferencesCommand) Arguments() []laravel.Argument {
	return []laravel.Argument{{Name: "path", Description: "The asset's path, relative to the assets root, such as images/cover.jpg (required)"}}
}

func (cmd *assetReferencesCommand) Run(ctx context.Context, con *console.Console) error {
	return cmd.cms.finish(ctx, con, cmd.json, cmd.run(ctx, con))
}

func (cmd *assetReferencesCommand) run(ctx context.Context, con *console.Console) error {
	if err := required(con, "path", "skriveri:asset:references images/cover.jpg"); err != nil {
		return err
	}
	p := con.Args[0]
	refs, err := cmd.cms.AssetReferences(ctx, p)
	if err != nil {
		return err
	}
	if cmd.json {
		return writeJSON(con, assetReferencesJSON(p, refs, cmd.cms.cfg.ControlPanelPath))
	}
	if len(refs) == 0 {
		con.Info(p + " is not named by any entry, global set, or term.")
		return nil
	}
	for _, ref := range refs {
		con.Line(assetReferenceLine(ref))
	}

	return nil
}

// assetReferenceLine words one reference for a person.
func assetReferenceLine(ref AssetReference) string {
	switch ref.Kind {
	case ReferenceGlobal:
		return fmt.Sprintf("global set %s%s, field %s", ref.Collection, siteSuffix(ref.Site), ref.Field)
	case ReferenceTerm:
		return fmt.Sprintf("term %s/%s, field %s", ref.Collection, ref.Slug, ref.Field)
	}

	return fmt.Sprintf("%s/%s (%s), field %s", ref.Collection, ref.Slug, ref.ID, ref.Field)
}

// assetFolderCreateCommand creates a folder in the assets.
type assetFolderCreateCommand struct {
	cms  *CMS
	json bool
	in   string
}

func (*assetFolderCreateCommand) Name() string { return "skriveri:asset:folder:create" }
func (*assetFolderCreateCommand) Description() string {
	return "Create an empty asset folder under a safe name that never reuses a taken one (--json for machine-readable output)"
}

func (cmd *assetFolderCreateCommand) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&cmd.json, "json", false, `Print {folder: {name, path}}`)
	flags.StringVar(&cmd.in, "in", "", "The `folder` to create it in, relative to the assets root, such as images; created when missing. The root unless given")
}

func (*assetFolderCreateCommand) Arguments() []laravel.Argument {
	return []laravel.Argument{{Name: "name", Description: "The new folder's name, such as 2024 (required)"}}
}

func (cmd *assetFolderCreateCommand) Run(ctx context.Context, con *console.Console) error {
	return cmd.cms.finish(ctx, con, cmd.json, cmd.run(ctx, con))
}

func (cmd *assetFolderCreateCommand) run(ctx context.Context, con *console.Console) error {
	if err := required(con, "name", "skriveri:asset:folder:create 2024 --in=images"); err != nil {
		return err
	}
	f, err := cmd.cms.CreateAssetFolder(ctx, cmd.in, con.Args[0])
	if err != nil {
		return err
	}
	if cmd.json {
		return writeJSON(con, map[string]any{"folder": assetFolderJSON(*f)})
	}
	con.Successf("Created the folder %s.", f.Path)

	return nil
}

// assetFolderDeleteCommand deletes an empty asset folder.
type assetFolderDeleteCommand struct {
	cms  *CMS
	json bool
}

func (*assetFolderDeleteCommand) Name() string { return "skriveri:asset:folder:delete" }
func (*assetFolderDeleteCommand) Description() string {
	return "Delete an empty asset folder (--json for machine-readable output)"
}

func (cmd *assetFolderDeleteCommand) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&cmd.json, "json", false, `Print {deleted: path}`)
}

func (*assetFolderDeleteCommand) Arguments() []laravel.Argument {
	return []laravel.Argument{{Name: "path", Description: "The folder's path, relative to the assets root, such as images/2024 (required)"}}
}

func (cmd *assetFolderDeleteCommand) Run(ctx context.Context, con *console.Console) error {
	return cmd.cms.finish(ctx, con, cmd.json, cmd.run(ctx, con))
}

func (cmd *assetFolderDeleteCommand) run(ctx context.Context, con *console.Console) error {
	if err := required(con, "path", "skriveri:asset:folder:delete images/2024"); err != nil {
		return err
	}
	p := con.Args[0]
	if err := cmd.cms.DeleteAssetFolder(ctx, p); err != nil {
		return err
	}
	if cmd.json {
		return writeJSON(con, map[string]any{"deleted": p})
	}
	con.Successf("Deleted the folder %s.", p)

	return nil
}
