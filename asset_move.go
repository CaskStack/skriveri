package skriveri

import (
	"context"
	"errors"
	"fmt"
	"path"
	"slices"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// MoveAsset moves or renames an asset, changing its live references in
// assets fields (including nested fields). Raw URLs and historical snapshots
// are not rewritten. The caller must be able to edit every affected owner.
// The target path must be free, safe to upload, and keep the same extension.
func (c *CMS) MoveAsset(ctx context.Context, from, to string) (*Asset, error) {
	for _, action := range []string{"view", "upload", "delete"} {
		if err := c.allowAssets(ctx, action); err != nil {
			return nil, err
		}
	}
	if err := content.CheckAssetPath(from, "path", false); err != nil {
		return nil, err
	}
	if err := content.CheckAssetPath(to, "to", false); err != nil {
		return nil, err
	}
	if path.Dir(from) != path.Dir(to) {
		if err := c.allowAssetFolders(ctx); err != nil {
			return nil, err
		}
	}
	name := path.Base(to)
	if content.AssetExtension(path.Base(from)) != content.AssetExtension(name) || content.SafeAssetName(name) != name {
		return nil, moveConflict(to, "keep the extension and use a safe lowercase file name")
	}
	disk, err := c.readyDisk(ctx, false)
	if err != nil {
		return nil, err
	}
	s, err := c.Store()
	if err != nil {
		return nil, err
	}
	c.assetMu.Lock()
	defer c.assetMu.Unlock()

	src, dst := c.diskPath(from), c.diskPath(to)
	if ok, err := disk.Exists(ctx, src); err != nil {
		return nil, err
	} else if !ok {
		return nil, assetNotFound("path", from, "asset")
	}
	if ok, err := disk.Exists(ctx, dst); err != nil {
		return nil, err
	} else if ok {
		return nil, moveConflict(to, "a file already exists there")
	}
	if ok, err := disk.DirectoryExists(ctx, dst); err != nil {
		return nil, err
	} else if ok {
		return nil, moveConflict(to, "a folder already exists there")
	}

	owners, err := c.assetMoveOwners(ctx, s, from, to)
	if err != nil {
		return nil, err
	}
	// Leave the original available until every live reference points at the
	// new copy. In particular, a failed write must never lose the only file.
	stream, err := disk.ReadStream(ctx, src)
	if err != nil {
		return nil, err
	}
	file, err := c.prepareUpload(AssetUpload{Name: name, Content: stream})
	if file != nil {
		defer file.close()
	}
	if err != nil {
		stream.Close()
		return nil, err
	}
	err = disk.WriteStream(ctx, dst, file.content)
	stream.Close()
	cleanup := context.WithoutCancel(ctx)
	if err != nil {
		return nil, errors.Join(err, disk.Delete(cleanup, dst))
	}
	// A failed move can leave the destination or updated references behind.
	defer c.ClearStaticCache()
	if err := c.moveAssetMetadata(ctx, from, to); err != nil {
		return nil, errors.Join(err, disk.Delete(cleanup, dst))
	}
	var changed []holder
	rollback := func(cause error) (*Asset, error) {
		var undo error
		for _, h := range slices.Backward(changed) {
			_, err := c.rewriteAssetOwner(cleanup, s, h, to, from)
			undo = errors.Join(undo, err)
		}
		undo = errors.Join(undo, c.moveAssetMetadata(cleanup, to, from))
		// A store can report an error after committing a write. Keep the
		// copy if any reference survived or the scan itself fails.
		undo = errors.Join(undo, c.checkAssetMoveRemoval(cleanup, s, to))
		if undo != nil {
			return nil, errors.Join(cause, fmt.Errorf("skriveri: rollback incomplete, both asset copies retained: %w", undo))
		}
		return nil, errors.Join(cause, disk.Delete(cleanup, dst))
	}
	asset, err := c.assetInfo(ctx, disk, to)
	if err != nil {
		return rollback(err)
	}
	for _, h := range owners {
		saved, err := c.rewriteAssetOwner(ctx, s, h, from, to)
		if err != nil {
			return rollback(err)
		}
		if saved {
			changed = append(changed, h)
		}
	}
	// Content saves do not take assetMu. Check for references added after
	// preflight, including on owners that did not need a rewrite.
	if err := c.checkAssetMoveRemoval(ctx, s, from); err != nil {
		return rollback(err)
	}
	if err := disk.Delete(ctx, src); err != nil {
		// A remote delete may have succeeded despite the reported error.
		if exists, check := disk.Exists(cleanup, src); check != nil || !exists {
			return nil, fmt.Errorf("skriveri: moved references and kept destination, verify original file: %w", errors.Join(err, check))
		}
		return rollback(err)
	}
	return asset, nil
}

func (c *CMS) checkAssetMoveRemoval(ctx context.Context, s storage.Store, p string) error {
	owners, err := c.assetMoveOwners(ctx, s, p, "")
	if err != nil {
		return err
	}
	if len(owners) != 0 {
		return &content.AssetError{Code: "asset_move_conflict", Field: "path", Index: -1, Path: p,
			Message: fmt.Sprintf("references to %q changed during the move, retry the move", p)}
	}
	return nil
}

func moveConflict(to, reason string) error {
	return &content.AssetError{Code: content.AssetPathInvalid, Field: "to", Index: -1, Path: to,
		Message: fmt.Sprintf("cannot move the asset to %q: %s", to, reason)}
}

func assetField(f content.Field) bool { return f.Type == "assets" }

// Unlike AssetReferences, a move must search across all sites and owners,
// including those the caller cannot see. Reject any inaccessible reference
// before writing anything. A dangling target reference would silently adopt
// unrelated bytes and make the inverse rewrite ambiguous. An empty to
// skips that check when verifying the path about to be removed.
func (c *CMS) assetMoveOwners(ctx context.Context, s storage.Store, from, to string) ([]holder, error) {
	src := refSpec{match: assetField, op: content.Contains, value: from}
	dst := refSpec{match: assetField, op: content.Contains, value: to}
	conflict := moveConflict(to, "another field already references this destination")
	cols, err := s.Collections().All(ctx)
	if err != nil {
		return nil, err
	}
	var owners []holder
	for _, col := range cols {
		bp, err := s.Blueprints().Find(ctx, col.BlueprintHandle())
		if err != nil {
			return nil, err
		}
		if !hasField(bp.Fields, assetField) {
			continue
		}
		q := content.NewQuery(col.Handle).WithSite(content.AllSites)
		err = scanEntries(ctx, q, s.Entries().Query, func(e *content.Entry) error {
			if to != "" && len(dst.nodes(c.types, bp.Fields, e.Data)) > 0 {
				return conflict
			}
			if len(src.nodes(c.types, bp.Fields, e.Data)) == 0 {
				return nil
			}
			if err := c.allowEntryRewrite(ctx, e); err != nil {
				return err
			}
			owners = append(owners, holder{kind: ReferenceEntry, key: e.ID, site: e.Site, owner: col.Handle, bp: bp})
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	others, err := c.holders(ctx, s, assetField)
	if err != nil {
		return nil, err
	}
	for _, h := range others {
		if to != "" && len(dst.nodes(c.types, h.bp.Fields, h.data)) > 0 {
			return nil, conflict
		}
		if len(src.nodes(c.types, h.bp.Fields, h.data)) == 0 {
			continue
		}
		switch h.kind {
		case holderGlobal:
			if err := c.checkSite(ctx, h.site); err != nil {
				return nil, err
			}
			for _, action := range []content.EntryAction{content.ActionView, content.ActionEdit} {
				if err := c.allowGlobals(c.siteContext(ctx, h.site), action, h.owner); err != nil {
					return nil, err
				}
			}
		case holderTerm:
			for _, action := range []content.TermAction{content.TermView, content.TermEdit} {
				if err := c.allowTerms(ctx, action, h.owner); err != nil {
					return nil, err
				}
			}
		}
		owners = append(owners, h)
	}
	return owners, nil
}

// allowEntryRewrite checks that ctx may change e in place, as a rewrite of
// its references does: work in its site, view its collection's entries,
// and save e (edit, and publish where e is published).
func (c *CMS) allowEntryRewrite(ctx context.Context, e *content.Entry) error {
	if err := c.checkSite(ctx, e.Site); err != nil {
		return err
	}
	ctx = c.siteContext(ctx, e.Site)
	if err := c.allowEntries(ctx, content.ActionView, e.Collection); err != nil {
		return err
	}
	return c.allowSave(ctx, e)
}

// Reuse the term rename writers for fresh reads, revision recording and
// preservation of unrelated edits. Only change exact paths in typed fields.
func (c *CMS) rewriteAssetOwner(ctx context.Context, s storage.Store, h holder, from, to string) (bool, error) {
	ctx = WithRevisionMessage(ctx, fmt.Sprintf("Asset %q moved to %q", from, to))
	rewrite := func(data *map[string]any) bool {
		var changed bool
		*data, changed = c.rewriteReferences(h.bp.Fields, *data, assetField, func(n content.ValueNode) (any, bool) {
			items := stringList(n.Value)
			if !slices.Contains(items, from) {
				return nil, false
			}
			out := slices.Clone(items)
			for i, item := range out {
				if item == from {
					out[i] = to
				}
			}
			return out, true
		})
		return changed
	}
	switch h.kind {
	case holderGlobal:
		return c.saveGlobalTermRewrite(ctx, s, h.owner, h.site, func(v *content.GlobalValues) bool { return rewrite(&v.Data) })
	case holderTerm:
		return c.saveTermDataRewrite(ctx, s, h.owner, h.key, func(t *content.Term) bool { return rewrite(&t.Data) })
	default:
		var denied error
		saved, err := c.saveTermRewrite(ctx, s, h.key, func(e *content.Entry) bool {
			if e.Site != h.site || e.Collection != h.owner {
				denied = errors.New("skriveri: entry scope changed during asset move, retry the move")
				return false
			}
			denied = c.allowEntryRewrite(ctx, e)
			return denied == nil && rewrite(&e.Data)
		})
		return saved, errors.Join(err, denied)
	}
}
