package skriveri

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"unicode/utf8"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// AssetMetadata holds plain text shared by every use of an asset.
type AssetMetadata struct {
	Alt     string `yaml:"alt" json:"alt"`
	Caption string `yaml:"caption" json:"caption"`
}

type assetMetadataFile struct {
	Path          string `yaml:"path"`
	AssetMetadata `yaml:",inline"`
}

func (m AssetMetadata) check(p string) error {
	check := func(field, value string, limit int) error {
		if !utf8.ValidString(value) || strings.ContainsRune(value, 0) || utf8.RuneCountInString(value) > limit {
			return &content.AssetError{
				Code: "asset_metadata_invalid", Field: field, Path: p, Index: -1,
				Message: fmt.Sprintf("use valid UTF-8 text without NUL and at most %d characters for %s", limit, field),
			}
		}
		return nil
	}
	if err := check("alt", m.Alt, 512); err != nil {
		return err
	}
	return check("caption", m.Caption, 4096)
}

// SetAssetMetadata replaces both text fields. Two empty strings remove the
// metadata. Editing requires the ability to view and upload assets. A
// version from [WithExpectedVersion] limits the change to the metadata
// [AssetVersion] gave; otherwise it fails with a *VersionConflictError.
func (c *CMS) SetAssetMetadata(ctx context.Context, p, alt, caption string) (*Asset, error) {
	if err := c.allowAssets(ctx, "upload"); err != nil {
		return nil, err
	}
	c.assetMu.Lock()
	defer c.assetMu.Unlock()
	a, err := c.Asset(ctx, p)
	if err != nil {
		return nil, err
	}
	if err := storage.CheckVersion(ctx, AssetVersion(a)); err != nil {
		return nil, err
	}
	m := AssetMetadata{Alt: alt, Caption: caption}
	if err := m.check(p); err != nil {
		return nil, err
	}
	if err := c.writeAssetMetadata(ctx, p, m); err != nil {
		return nil, fmt.Errorf("skriveri: saving metadata for %q: %w", p, err)
	}
	c.ClearStaticCache()
	a.Alt, a.Caption = m.Alt, m.Caption
	return a, nil
}

// AssetVersion returns the version of an asset's metadata: its path, alt
// text and caption. Pass it to [WithExpectedVersion] before
// [CMS.SetAssetMetadata].
func AssetVersion(a *Asset) string {
	if a == nil {
		return ""
	}
	return storage.AssetMetadataVersion(a.Path, a.Alt, a.Caption)
}

// Disk paths are case-sensitive and may be longer than a local filename.
// Keep the original path in each YAML file and never use it as a local path.
func assetMetadataName(p string) string {
	return fmt.Sprintf("%x.yaml", sha256.Sum256([]byte(p)))
}

func (c *CMS) assetMetadataDir(create bool) (*os.Root, error) {
	if create {
		if err := os.MkdirAll(c.cfg.ContentPath, 0755); err != nil {
			return nil, err
		}
	}
	root, err := os.OpenRoot(c.cfg.ContentPath)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	if create {
		if err := root.MkdirAll("asset-metadata", 0700); err != nil {
			return nil, err
		}
	}
	return root.OpenRoot("asset-metadata")
}

func (c *CMS) assetMetadata(ctx context.Context, p string) (AssetMetadata, error) {
	var empty AssetMetadata
	if err := ctx.Err(); err != nil {
		return empty, err
	}
	dir, err := c.assetMetadataDir(false)
	if errors.Is(err, fs.ErrNotExist) {
		return empty, nil
	}
	if err != nil {
		return empty, err
	}
	defer dir.Close()
	data, err := dir.ReadFile(assetMetadataName(p))
	if errors.Is(err, fs.ErrNotExist) {
		return empty, nil
	}
	if err != nil {
		return empty, err
	}
	var file assetMetadataFile
	if err := content.DecodeStrict(data, &file); err != nil {
		return empty, fmt.Errorf("skriveri: reading metadata for %q: %w", p, err)
	}
	if file.Path != p {
		return empty, fmt.Errorf("skriveri: metadata path %q does not match asset %q", file.Path, p)
	}
	if err := file.check(p); err != nil {
		return empty, err
	}
	return file.AssetMetadata, nil
}

func (c *CMS) writeAssetMetadata(ctx context.Context, p string, m AssetMetadata) error {
	if m == (AssetMetadata{}) {
		return c.deleteAssetMetadata(ctx, p)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	data, err := content.EncodeYAML(assetMetadataFile{Path: p, AssetMetadata: m})
	if err != nil {
		return err
	}
	dir, err := c.assetMetadataDir(true)
	if err != nil {
		return err
	}
	defer dir.Close()
	name := ".skriveri-" + rand.Text() + ".tmp"
	tmp, err := dir.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer dir.Remove(name)
	_, err = tmp.Write(data)
	if err == nil {
		err = tmp.Sync()
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return dir.Rename(name, assetMetadataName(p))
}

func (c *CMS) deleteAssetMetadata(ctx context.Context, p string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	dir, err := c.assetMetadataDir(false)
	if err == nil {
		defer dir.Close()
		err = dir.Remove(assetMetadataName(p))
	}
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// The caller holds assetMu. Restore the initial state if the source
// metadata cannot be removed after writing the destination.
func (c *CMS) moveAssetMetadata(ctx context.Context, from, to string) error {
	if from == to {
		return nil
	}
	target, err := c.assetMetadata(ctx, to)
	if err != nil {
		return err
	}
	if target != (AssetMetadata{}) {
		return fmt.Errorf("skriveri: metadata already exists for %q, choose another destination", to)
	}
	m, err := c.assetMetadata(ctx, from)
	if err != nil || m == (AssetMetadata{}) {
		return err
	}
	if err := c.writeAssetMetadata(ctx, to, m); err != nil {
		return err
	}
	if err := c.deleteAssetMetadata(ctx, from); err != nil {
		return errors.Join(err, c.deleteAssetMetadata(context.WithoutCancel(ctx), to))
	}
	return nil
}
