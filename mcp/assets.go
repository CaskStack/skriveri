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
			"dir": prop("string", "The folder, relative to the assets root, such as \"images\" or \"images/2024\"; the root when omitted or \"\"."),
		}),
		Annotations: &sdk.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true, OpenWorldHint: &no},
	}, t.listAssets)
	if readOnly {
		return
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
		Dir string `json:"dir"`
	}
	if err := decode(raw, &args); err != nil {
		return nil, err
	}
	out, err := t.svc.(AssetService).ListAssetsJSON(ctx, args.Dir)
	if err != nil {
		return nil, err
	}
	folders, _ := out["folders"].([]map[string]any)
	assets, _ := out["assets"].([]map[string]any)
	where := "the assets root"
	if args.Dir != "" {
		where = fmt.Sprintf("folder %q", args.Dir)
	}

	return success(fmt.Sprintf("%s holds %s and %s.", strings.ToUpper(where[:1])+where[1:], plural(len(folders), "folder", "folders"), plural(len(assets), "file", "files")), out), nil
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
