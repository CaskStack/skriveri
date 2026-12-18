package mcp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/caskstack/skriveri/content"
)

// The asset tools' names.
const (
	ToolListAssets  = "list_assets"
	ToolUploadAsset = "upload_asset"
	ToolDeleteAsset = "delete_asset"
	// ToolListAssetReferences is served when the service implements
	// AssetReferenceReader.
	ToolListAssetReferences = "list_asset_references"
	// ToolCreateAssetFolder and ToolDeleteAssetFolder are served when the
	// service implements AssetFolderService.
	ToolCreateAssetFolder = "create_asset_folder"
	ToolDeleteAssetFolder = "delete_asset_folder"
)

// MaxUploadBytes is the most bytes a file sent to upload_asset may have,
// once decoded from base64: 5 MiB. The application's own limit
// (SKRIVERI_ASSET_MAX_SIZE) applies too.
const MaxUploadBytes = 5 << 20

// AssetService is the part of the service layer the asset tools use. When
// the Service given to [NewServer] implements it too, as
// (*skriveri.CMS).MCPService does, the server has the tools list_assets,
// upload_asset, and delete_asset. Each presents assets in the control
// panel contract's shapes, and fails with a *content.AssetError (or
// *content.AssetUploadError) the tools report with its code.
type AssetService interface {
	// ListAssetsJSON lists a folder below the assets root ("" for the
	// root): {dir, folders: [{name, path}], assets: [Asset]}.
	ListAssetsJSON(ctx context.Context, dir string) (map[string]any, error)
	// UploadAssetJSON stores a file in a folder under a safe, free name and
	// returns it as an Asset: {path, name, dir, url, size, mime, kind,
	// modified_at, width?, height?}.
	UploadAssetJSON(ctx context.Context, dir, name string, data []byte) (map[string]any, error)
	// DeleteAssetJSON deletes an asset and returns {deleted: path,
	// references: [{kind, collection, id, slug, title, field, site}]}, the
	// entries, global sets' values (kind "global"; collection, id, and slug
	// are the set's handle), and terms (kind "term"; collection is the
	// taxonomy, id and slug the term's slug) that still name it.
	DeleteAssetJSON(ctx context.Context, path string) (map[string]any, error)
}

// AssetReferenceReader is the optional part of the service layer behind
// list_asset_references. It is a separate interface so that AssetService,
// which others implement, gains no method. When the Service given to
// [NewServer] implements it as well as AssetService, as
// (*skriveri.CMS).MCPService does, the server has the tool, in read-only
// mode too.
type AssetReferenceReader interface {
	// AssetReferencesJSON lists what names the asset at path, whether or not
	// the file exists: {path, references: [{kind, site, collection,
	// collection_title, id, slug, title, field, field_display, edit_url}]},
	// with the entries, global sets' values (kind "global"), and terms (kind
	// "term") as in delete_asset's result.
	AssetReferencesJSON(ctx context.Context, path string) (map[string]any, error)
}

// AssetFolderService is the optional part of the service layer behind
// create_asset_folder and delete_asset_folder, served when the Service
// given to [NewServer] implements it, as (*skriveri.CMS).MCPService does,
// unless the server is read-only. It is separate so that AssetService
// gains no method.
type AssetFolderService interface {
	// CreateAssetFolderJSON creates a folder in dir ("" for the assets
	// root) under a safe, free name and returns {folder: {name, path}}. A
	// parent folder that does not exist is created too.
	CreateAssetFolderJSON(ctx context.Context, dir, name string) (map[string]any, error)
	// DeleteAssetFolderJSON deletes an empty folder and returns {deleted:
	// path}. A folder that holds files or folders is a folder_not_empty
	// error.
	DeleteAssetFolderJSON(ctx context.Context, path string) (map[string]any, error)
}

// registerAssets adds the asset tools when the service has them, leaving
// out those that change assets when readOnly is set.
func (t *tools) registerAssets(add func(*sdk.Tool, handler), readOnly bool) {
	if _, ok := t.svc.(AssetService); !ok {
		return
	}
	no, yes := false, true
	add(&sdk.Tool{
		Name:        ToolListAssets,
		Title:       "List assets",
		Description: "List a folder of assets (uploaded files such as images and PDFs): its folders and its files, each with path, name, dir, url (its public URL), alt text, caption, size in bytes, mime, kind (image, video, audio, document, or other), modified_at, and for JPEG, PNG, and GIF images width and height. An entry's assets field holds asset paths, such as \"images/cover.jpg\", relative to the assets root.",
		InputSchema: objectSchema(map[string]any{
			"dir":    prop("string", "The folder, relative to the assets root, such as \"images\" or \"images/2024\"; the root when omitted or \"\"."),
			"limit":  map[string]any{"type": "integer", "minimum": 1, "description": "At most this many files; all of them when omitted. The result's total is how many the folder holds."},
			"offset": map[string]any{"type": "integer", "minimum": 0, "default": 0, "description": "How many files to skip, for paging with limit."},
		}),
		Annotations: &sdk.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true, OpenWorldHint: &no},
	}, t.listAssets)
	if _, ok := t.svc.(AssetReferenceReader); ok {
		add(&sdk.Tool{
			Name:        ToolListAssetReferences,
			Title:       "List what uses an asset",
			Description: "List the entries, global sets, and terms whose assets fields name a path, at any depth, whether or not the file exists: each has kind (entry, global, or term), collection (the set's handle for a global, the taxonomy for a term), id, slug, title, field (the field's path in its blueprint), and site. Use it before delete_asset or move_asset to know what a change touches.",
			InputSchema: objectSchema(map[string]any{
				"path": prop("string", "The asset's path, relative to the assets root, such as \"images/cover.jpg\"."),
			}, "path"),
			Annotations: &sdk.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true, OpenWorldHint: &no},
		}, t.listAssetReferences)
	}
	if readOnly {
		return
	}
	if _, ok := t.svc.(AssetFolderService); ok {
		add(&sdk.Tool{
			Name:        ToolCreateAssetFolder,
			Title:       "Create an asset folder",
			Description: "Create an empty folder in the assets and return it. The name is made safe as an uploaded file's is, and a name that is taken gets -2, -3, and so on, so use the returned path. A missing parent folder is created too. upload_asset creates its folder by itself, so you need this only for an empty one.",
			InputSchema: objectSchema(map[string]any{
				"dir":  prop("string", "The folder to create it in, relative to the assets root; the root when omitted."),
				"name": prop("string", "The new folder's name, such as \"2024\". It is a single name, not a path."),
			}, "name"),
			Annotations: &sdk.ToolAnnotations{DestructiveHint: &no, OpenWorldHint: &no},
		}, t.createAssetFolder)
		add(&sdk.Tool{
			Name:        ToolDeleteAssetFolder,
			Title:       "Delete an asset folder",
			Description: "Delete an empty folder from the assets. A folder that holds files or folders fails with folder_not_empty: list_assets shows what is in it, and delete_asset removes files. The assets root can't be deleted.",
			InputSchema: objectSchema(map[string]any{
				"path": prop("string", "The folder's path, relative to the assets root, such as \"images/2024\"."),
			}, "path"),
			Annotations: &sdk.ToolAnnotations{DestructiveHint: &yes, OpenWorldHint: &no},
		}, t.deleteAssetFolder)
	}
	t.registerAssetEdits(add)
	add(&sdk.Tool{
		Name:        ToolUploadAsset,
		Title:       "Upload an asset",
		Description: fmt.Sprintf("Store a file in the assets and return it with its path and public URL; put the path in an entry's assets field to use it. Send the file's bytes base64-encoded in content: at most %d MiB once decoded, and no more than the site's own limit. name is the file's name with its extension, such as \"cover.jpg\"; it is made safe (lowercase, spaces to hyphens, other characters dropped), and a name that is taken gets -2, -3, and so on, so use the returned path. A name with a slash, or one that starts with a dot, is refused. Only the site's allowed types may be uploaded (by default images, PDFs, text, audio, video, ZIP, and Office files; never SVG, HTML, or scripts), and an image, PDF, audio, or video file must really be what its extension says. The folder is created when missing.", MaxUploadBytes>>20),
		InputSchema: objectSchema(map[string]any{
			"dir":     prop("string", "The folder to store it in, relative to the assets root, such as \"images\"; the root when omitted."),
			"name":    prop("string", "The file's name with its extension, such as \"cover.jpg\"."),
			"content": prop("string", fmt.Sprintf("The file's bytes, base64-encoded (standard alphabet, padding optional): at most %d MiB once decoded.", MaxUploadBytes>>20)),
		}, "name", "content"),
		Annotations: &sdk.ToolAnnotations{DestructiveHint: &no, OpenWorldHint: &no},
	}, t.uploadAsset)
	add(&sdk.Tool{
		Name:        ToolDeleteAsset,
		Title:       "Delete an asset",
		Description: "Delete an asset for good. Entries that name it keep the path, which then points at nothing: the result lists them in references, so you can update them with update_entry.",
		InputSchema: objectSchema(map[string]any{
			"path": prop("string", "The asset's path, relative to the assets root, such as \"images/cover.jpg\"."),
		}, "path"),
		Annotations: &sdk.ToolAnnotations{DestructiveHint: &yes, OpenWorldHint: &no},
	}, t.deleteAsset)
}

func (t *tools) listAssets(ctx context.Context, raw json.RawMessage) (*sdk.CallToolResult, error) {
	var args struct {
		Dir    string      `json:"dir"`
		Limit  json.Number `json:"limit"`
		Offset json.Number `json:"offset"`
	}
	if err := decode(raw, &args); err != nil {
		return nil, err
	}
	limit, err := intArg("limit", args.Limit, 0, 1, -1)
	if err != nil {
		return nil, err
	}
	offset, err := intArg("offset", args.Offset, 0, 0, -1)
	if err != nil {
		return nil, err
	}
	out, err := t.svc.(AssetService).ListAssetsJSON(ctx, args.Dir)
	if err != nil {
		return nil, err
	}
	folders, _ := out["folders"].([]map[string]any)
	assets, _ := out["assets"].([]map[string]any)
	total := len(assets)
	out["total"] = total
	offset = min(offset, len(assets))
	assets = assets[offset:]
	if limit > 0 && limit < len(assets) {
		assets = assets[:limit]
	}
	out["assets"] = assets
	if limit > 0 || offset > 0 {
		out["limit"], out["offset"] = limit, offset
		out["pagination"] = pageInfo(total, limit, offset)
	}
	where := "the assets root"
	if args.Dir != "" {
		where = fmt.Sprintf("folder %q", args.Dir)
	}

	text := fmt.Sprintf("%s holds %s and %s.", strings.ToUpper(where[:1])+where[1:], plural(len(folders), "folder", "folders"), plural(total, "file", "files"))
	if len(assets) < total {
		text += fmt.Sprintf(" Showing %d from offset %d.", len(assets), offset)
	}

	return success(text, out), nil
}

func (t *tools) listAssetReferences(ctx context.Context, raw json.RawMessage) (*sdk.CallToolResult, error) {
	var args struct {
		Path string `json:"path"`
	}
	if err := decode(raw, &args); err != nil {
		return nil, err
	}
	if err := requireArg("path", args.Path, `"images/cover.jpg"`); err != nil {
		return nil, err
	}
	out, err := t.svc.(AssetReferenceReader).AssetReferencesJSON(ctx, args.Path)
	if err != nil {
		return nil, err
	}
	refs, _ := out["references"].([]map[string]any)

	return success(fmt.Sprintf("%s name %s.", plural(len(refs), "document", "documents"), args.Path), out), nil
}

func (t *tools) createAssetFolder(ctx context.Context, raw json.RawMessage) (*sdk.CallToolResult, error) {
	var args struct {
		Dir  string `json:"dir"`
		Name string `json:"name"`
	}
	if err := decode(raw, &args); err != nil {
		return nil, err
	}
	if err := requireArg("name", args.Name, `"2024"`); err != nil {
		return nil, err
	}
	out, err := t.svc.(AssetFolderService).CreateAssetFolderJSON(ctx, args.Dir, args.Name)
	if err != nil {
		return nil, err
	}
	folder, _ := out["folder"].(map[string]any)

	return success(fmt.Sprintf("Created the folder %v.", folder["path"]), out), nil
}

func (t *tools) deleteAssetFolder(ctx context.Context, raw json.RawMessage) (*sdk.CallToolResult, error) {
	var args struct {
		Path string `json:"path"`
	}
	if err := decode(raw, &args); err != nil {
		return nil, err
	}
	if err := requireArg("path", args.Path, `"images/2024"`); err != nil {
		return nil, err
	}
	out, err := t.svc.(AssetFolderService).DeleteAssetFolderJSON(ctx, args.Path)
	if err != nil {
		return nil, err
	}

	return success(fmt.Sprintf("Deleted the folder %s.", args.Path), out), nil
}

func (t *tools) uploadAsset(ctx context.Context, raw json.RawMessage) (*sdk.CallToolResult, error) {
	var args struct {
		Dir     string `json:"dir"`
		Name    string `json:"name"`
		Content string `json:"content"`
	}
	if err := decode(raw, &args); err != nil {
		return nil, err
	}
	if err := requireArg("name", args.Name, `"cover.jpg"`); err != nil {
		return nil, err
	}
	encoded := strings.Map(func(r rune) rune {
		if r == ' ' || r == '\n' || r == '\r' || r == '\t' {
			return -1
		}
		return r
	}, args.Content)
	if encoded == "" {
		return nil, invalidArgs("content", "The argument \"content\" is required: the file's bytes, base64-encoded.")
	}
	if base64.RawStdEncoding.DecodedLen(len(strings.TrimRight(encoded, "="))) > MaxUploadBytes {
		return nil, &toolError{
			Code:    content.AssetTooLarge,
			Message: fmt.Sprintf("The file is larger than the %d MiB upload_asset takes. A person can add a larger file with the skriveri:asset:add command or the control panel.", MaxUploadBytes>>20),
			Details: map[string]any{"name": args.Name, "max_bytes": MaxUploadBytes},
		}
	}
	data, err := base64.RawStdEncoding.DecodeString(strings.TrimRight(encoded, "="))
	if err != nil {
		return nil, invalidArgs("content", "The argument \"content\" is not valid base64 (%v): encode the file's bytes with the standard base64 alphabet.", err)
	}
	asset, err := t.svc.(AssetService).UploadAssetJSON(ctx, args.Dir, args.Name, data)
	if err != nil {
		return nil, err
	}

	return success(fmt.Sprintf("Stored %s (%v bytes) at %s.", asset["path"], asset["size"], asset["url"]), map[string]any{"asset": asset}), nil
}

func (t *tools) deleteAsset(ctx context.Context, raw json.RawMessage) (*sdk.CallToolResult, error) {
	var args struct {
		Path string `json:"path"`
	}
	if err := decode(raw, &args); err != nil {
		return nil, err
	}
	if err := requireArg("path", args.Path, `"images/cover.jpg"`); err != nil {
		return nil, err
	}
	out, err := t.svc.(AssetService).DeleteAssetJSON(ctx, args.Path)
	if err != nil {
		return nil, err
	}
	summary := fmt.Sprintf("Deleted %s.", args.Path)
	if refs, _ := out["references"].([]map[string]any); len(refs) > 0 {
		// Global sets and terms may name it too: call them documents then.
		one, many := "entry", "entries"
		for _, ref := range refs {
			if kind, _ := ref["kind"].(string); kind != "" && kind != "entry" {
				one, many = "document", "documents"
			}
		}
		summary += fmt.Sprintf(" %s still name it: update them to remove it.", plural(len(refs), one, many))
	}

	return success(summary, out), nil
}

// assetFailure turns an asset error into a tool error, or returns nil when
// err is not one.
func assetFailure(err error) *toolError {
	var upErr *content.AssetUploadError
	var aerr *content.AssetError
	switch {
	case errors.As(err, &upErr) && len(upErr.Files) > 0:
		aerr = upErr.Files[0]
	case errors.As(err, &aerr):
	default:
		return nil
	}
	msg := strings.ToUpper(aerr.Message[:1]) + aerr.Message[1:] + "."
	switch aerr.Code {
	case content.AssetNotFound:
		msg += " list_assets lists what there is."
	case content.AssetsUnavailable:
		msg += " A person must fix the site's settings; content_problems reports it too."
	}
	details := map[string]any{"field": orNull(aerr.Field), "path": orNull(aerr.Path)}
	if len(aerr.Allowed) > 0 {
		details["allowed"] = aerr.Allowed
	}
	if aerr.MaxBytes > 0 {
		details["max_bytes"] = aerr.MaxBytes
	}

	return &toolError{Code: aerr.Code, Message: msg, Details: details}
}

// Additional asset tools for services supporting metadata, moves and image variants.
const (
	ToolSetAssetMetadata = "set_asset_metadata"
	ToolMoveAsset        = "move_asset"
	ToolAssetVariant     = "asset_variant"
)

// AssetEditService extends AssetService without requiring custom services
// providing only the original three asset tools to implement new methods.
type AssetEditService interface {
	AssetService
	SetAssetMetadataJSON(ctx context.Context, path, alt, caption string) (map[string]any, error)
	MoveAssetJSON(ctx context.Context, path, to string) (map[string]any, error)
	AssetVariant(ctx context.Context, path string, width, height int) (string, error)
}

func (t *tools) registerAssetEdits(add func(*sdk.Tool, handler)) {
	svc, ok := t.svc.(AssetEditService)
	if !ok {
		return
	}
	no, yes := false, true
	path := func() map[string]any {
		return prop("string", "Existing asset path relative to the assets root, such as images/cover.jpg.")
	}
	add(&sdk.Tool{
		Name:        ToolSetAssetMetadata,
		Title:       "Set asset metadata",
		Description: "Replace the asset's alt text and caption. Read list_assets first to retain existing values, and pass the asset's version as if_version. Empty strings clear fields.",
		InputSchema: objectSchema(map[string]any{
			"path":       path(),
			"alt":        prop("string", "Alternative text for screen readers."),
			"caption":    prop("string", "Caption for display with the asset."),
			"if_version": ifVersionProp("list_assets"),
		}, "path", "alt", "caption"),
		Annotations: &sdk.ToolAnnotations{DestructiveHint: &yes, IdempotentHint: true, OpenWorldHint: &no},
	}, func(ctx context.Context, raw json.RawMessage) (*sdk.CallToolResult, error) {
		var args struct {
			Path      string  `json:"path"`
			Alt       *string `json:"alt"`
			Caption   *string `json:"caption"`
			IfVersion *string `json:"if_version"`
		}
		if err := decode(raw, &args); err != nil {
			return nil, err
		}
		if err := requireArg("path", args.Path, "images/cover.jpg"); err != nil {
			return nil, err
		}
		if args.Alt == nil {
			return nil, invalidArgs("alt", "Provide alt text or an empty string to clear it.")
		}
		if args.Caption == nil {
			return nil, invalidArgs("caption", "Provide a caption or an empty string to clear it.")
		}
		ctx, err := withIfVersion(ctx, args.IfVersion, "list_assets")
		if err != nil {
			return nil, err
		}
		asset, err := svc.SetAssetMetadataJSON(ctx, args.Path, *args.Alt, *args.Caption)
		if err != nil {
			return nil, err
		}
		return success("Asset metadata saved.", map[string]any{"asset": asset}), nil
	})
	add(&sdk.Tool{
		Name:        ToolMoveAsset,
		Title:       "Move an asset",
		Description: "Rename or move an asset to a free path. Update any hard-coded URLs separately.",
		InputSchema: objectSchema(map[string]any{
			"path": path(),
			"to":   prop("string", "Full destination path with the same file extension."),
		}, "path", "to"),
		Annotations: &sdk.ToolAnnotations{DestructiveHint: &yes, OpenWorldHint: &no},
	}, func(ctx context.Context, raw json.RawMessage) (*sdk.CallToolResult, error) {
		var args struct {
			Path string `json:"path"`
			To   string `json:"to"`
		}
		if err := decode(raw, &args); err != nil {
			return nil, err
		}
		if err := requireArg("path", args.Path, "images/cover.jpg"); err != nil {
			return nil, err
		}
		if err := requireArg("to", args.To, "images/hero.jpg"); err != nil {
			return nil, err
		}
		asset, err := svc.MoveAssetJSON(ctx, args.Path, args.To)
		if err != nil {
			return nil, err
		}
		return success("Asset moved.", map[string]any{"asset": asset}), nil
	})
	bound := func() map[string]any {
		return map[string]any{"type": "integer", "minimum": 0, "maximum": 2048, "description": "Maximum pixels. Zero or omitted leaves this dimension proportional."}
	}
	add(&sdk.Tool{
		Name:        ToolAssetVariant,
		Title:       "Resize an image",
		Description: "Return the public URL of a cached JPEG or PNG variant. Give at least one positive dimension. The original stays unchanged.",
		InputSchema: objectSchema(map[string]any{
			"path":   path(),
			"width":  bound(),
			"height": bound(),
		}, "path"),
		Annotations: &sdk.ToolAnnotations{DestructiveHint: &no, IdempotentHint: true, OpenWorldHint: &no},
	}, func(ctx context.Context, raw json.RawMessage) (*sdk.CallToolResult, error) {
		var args struct {
			Path   string `json:"path"`
			Width  int    `json:"width"`
			Height int    `json:"height"`
		}
		if err := decode(raw, &args); err != nil {
			return nil, err
		}
		if err := requireArg("path", args.Path, "images/cover.jpg"); err != nil {
			return nil, err
		}
		url, err := svc.AssetVariant(ctx, args.Path, args.Width, args.Height)
		if err != nil {
			return nil, err
		}
		return success("Image variant ready.", map[string]any{"url": url}), nil
	})
}
