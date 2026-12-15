package skriveri

import (
	"bytes"
	"cmp"
	"context"
)

// The assets part of mcp.AssetService, which the MCP server's list_assets,
// upload_asset, and delete_asset tools call.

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
	if err := s.CMS.DeleteAsset(ctx, path); err != nil {
		return nil, err
	}
	refs, err := s.CMS.AssetReferences(ctx, path)
	if err != nil {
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
