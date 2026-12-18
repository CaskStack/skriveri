package skriveri

import (
	"bytes"
	"cmp"
	"context"

	"github.com/caskstack/skriveri/mcp"
)

// Asset and asset editing adapters for the MCP server.

var (
	_ mcp.AssetReferenceReader = mcpService{}
	_ mcp.AssetFolderService   = mcpService{}
)

func (s mcpService) AssetReferencesJSON(ctx context.Context, path string) (map[string]any, error) {
	refs, err := s.CMS.AssetReferences(ctx, path)
	if err != nil {
		return nil, err
	}

	return assetReferencesJSON(path, refs, s.CMS.cfg.ControlPanelPath), nil
}

func (s mcpService) CreateAssetFolderJSON(ctx context.Context, dir, name string) (map[string]any, error) {
	f, err := s.CMS.CreateAssetFolder(ctx, dir, name)
	if err != nil {
		return nil, err
	}

	return map[string]any{"folder": assetFolderJSON(*f)}, nil
}

func (s mcpService) DeleteAssetFolderJSON(ctx context.Context, path string) (map[string]any, error) {
	if err := s.CMS.DeleteAssetFolder(ctx, path); err != nil {
		return nil, err
	}

	return map[string]any{"deleted": path}, nil
}

func (s mcpService) ListAssetsJSON(ctx context.Context, dir string) (map[string]any, error) {
	listing, err := s.CMS.Assets(ctx, dir)
	if err != nil {
		return nil, err
	}

	return assetListingJSON(listing), nil
}

func (s mcpService) UploadAssetJSON(ctx context.Context, dir, name string, data []byte) (map[string]any, error) {
	a, err := s.CMS.StoreAsset(ctx, dir, name, bytes.NewReader(data))
	if err != nil {
		return nil, err
	}

	return assetJSON(a), nil
}

func (s mcpService) DeleteAssetJSON(ctx context.Context, path string) (map[string]any, error) {
	// Look up what names the file first: a failed lookup after the delete
	// would report an error for a file that is gone.
	refs, err := s.CMS.AssetReferences(ctx, path)
	if err != nil {
		return nil, err
	}
	if err := s.CMS.DeleteAsset(ctx, path); err != nil {
		return nil, err
	}
	list := make([]map[string]any, len(refs))
	for i, ref := range refs {
		list[i] = map[string]any{"kind": cmp.Or(ref.Kind, ReferenceEntry), "collection": ref.Collection, "id": ref.ID, "slug": ref.Slug, "title": ref.Title, "field": ref.Field, "site": ref.Site}
	}

	return map[string]any{"deleted": path, "references": list}, nil
}

func (s mcpService) SetAssetMetadataJSON(ctx context.Context, path, alt, caption string) (map[string]any, error) {
	a, err := s.CMS.SetAssetMetadata(ctx, path, alt, caption)
	if err != nil {
		return nil, err
	}
	return assetJSON(a), nil
}

func (s mcpService) MoveAssetJSON(ctx context.Context, path, to string) (map[string]any, error) {
	a, err := s.CMS.MoveAsset(ctx, path, to)
	if err != nil {
		return nil, err
	}
	return assetJSON(a), nil
}
