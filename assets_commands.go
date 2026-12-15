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

// The asset commands: skriveri:assets, skriveri:asset:add, and
// skriveri:asset:delete. With --json they print the control panel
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
			switch ref.Kind {
			case ReferenceGlobal:
				con.Line(fmt.Sprintf("  global set %s%s, field %s", ref.Collection, siteSuffix(ref.Site), ref.Field))
			case ReferenceTerm:
				con.Line(fmt.Sprintf("  term %s/%s, field %s", ref.Collection, ref.Slug, ref.Field))
			default:
				con.Line(fmt.Sprintf("  %s/%s (%s), field %s", ref.Collection, ref.Slug, ref.ID, ref.Field))
			}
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
