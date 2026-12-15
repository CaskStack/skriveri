package skriveri

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"io/fs"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/internal/sharedcache"
)

const (
	variantMaxSide  = 2048
	sourceMaxSide   = 16384
	sourceMaxPixels = 16_000_000
	sourceMaxBytes  = 16 << 20
)

// AssetThumbnail fits a JPEG or PNG inside 320 by 240 pixels.
func (c *CMS) AssetThumbnail(ctx context.Context, p string) (string, error) {
	return c.AssetVariant(ctx, p, 320, 240)
}

// AssetVariant returns the public URL of a cached JPEG or PNG, preserving
// aspect ratio without enlarging the source. Pass zero for one unconstrained
// dimension. Sizes come from trusted application code or authorized editors.
// Live previews use the original asset URL so unpublished edits never
// read or populate the shared variant cache.
func (c *CMS) AssetVariant(ctx context.Context, p string, width, height int) (string, error) {
	if err := c.allowAssets(ctx, "view"); err != nil {
		return "", err
	}
	if err := content.CheckAssetPath(p, "path", false); err != nil {
		return "", err
	}
	if width < 0 || height < 0 || width > variantMaxSide || height > variantMaxSide || width+height == 0 {
		return "", &content.AssetError{
			Code: content.AssetPathInvalid, Field: "size", Path: p, Index: -1,
			Message: fmt.Sprintf("to resize %q, use dimensions from 1 to %d pixels and optionally leave one at zero", p, variantMaxSide),
		}
	}
	invalid := func(message string) error {
		return &content.AssetError{Code: content.AssetTypeNotAllowed, Field: "path", Path: p, Index: -1, Message: fmt.Sprintf("cannot resize %q: %s", p, message)}
	}
	ext := content.AssetExtension(p)
	if ext == "jpg" {
		ext = "jpeg"
	}
	if ext != "jpeg" && ext != "png" {
		return "", invalid("choose a JPEG or PNG file")
	}

	// Bound concurrent memory use per application and avoid duplicate work
	// when multiple requests hit a cold cache.
	c.imageMu.Lock()
	defer c.imageMu.Unlock()
	if err := ctx.Err(); err != nil {
		return "", err
	}
	disk, err := c.readyDisk(ctx, false)
	if err != nil {
		return "", err
	}
	file, err := disk.ReadStream(ctx, c.diskPath(p))
	if errors.Is(err, fs.ErrNotExist) {
		return "", assetNotFound("path", p, "asset")
	}
	if err != nil {
		return "", err
	}
	data, err := io.ReadAll(io.LimitReader(file, sourceMaxBytes+1))
	file.Close()
	if err != nil {
		return "", err
	}
	if len(data) > sourceMaxBytes {
		return "", &content.AssetError{Code: content.AssetTooLarge, Field: "path", Path: p, Index: -1, MaxBytes: sourceMaxBytes, Message: fmt.Sprintf("cannot resize %q: choose a file of at most 16 MiB", p)}
	}
	// Use only these two decoders, even if the host application registers
	// other formats with image.RegisterFormat.
	config, decode := jpeg.DecodeConfig, jpeg.Decode
	if ext == "png" {
		config, decode = png.DecodeConfig, png.Decode
	}
	cfg, err := config(bytes.NewReader(data))
	if err != nil {
		return "", invalid("choose a readable JPEG or PNG with a matching extension")
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > sourceMaxSide || cfg.Height > sourceMaxSide || cfg.Width*cfg.Height > sourceMaxPixels {
		return "", invalid("choose an image up to 16 megapixels with each side at most 16384 pixels")
	}
	if sharedcache.Bypassed(ctx) {
		return disk.URL(ctx, c.diskPath(p))
	}
	w, h := variantSize(cfg.Width, cfg.Height, width, height)
	// Hash the exact bytes we decode. A replacement can have the same name,
	// byte count and modification time. Equivalent bounds share one result.
	key := c.diskPath(fmt.Sprintf(".skriveri-variants/v1-%x-%dx%d.%s", sha256.Sum256(data), w, h, ext))
	if ok, err := disk.Exists(ctx, key); err != nil {
		return "", err
	} else if ok {
		return disk.URL(ctx, key)
	}

	src, err := decode(bytes.NewReader(data))
	if err != nil {
		return "", invalid("the image data could not be decoded")
	}
	dst, err := resizeVariant(ctx, src, w, h)
	if err != nil {
		return "", err
	}
	var buf bytes.Buffer
	if ext == "jpeg" {
		err = jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 85})
	} else {
		err = png.Encode(&buf, dst)
	}
	if err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if err := disk.WriteStream(ctx, key, bytes.NewReader(buf.Bytes())); err != nil {
		_ = disk.Delete(context.WithoutCancel(ctx), key)
		return "", err
	}
	return disk.URL(ctx, key)
}

func variantSize(sw, sh, w, h int) (int, int) {
	if w == 0 || w > sw {
		w = min(sw, variantMaxSide)
	}
	if h == 0 || h > sh {
		h = min(sh, variantMaxSide)
	}
	if w*sh <= h*sw {
		return w, max(1, (w*sh+sw/2)/sw)
	}
	return max(1, (h*sw+sh/2)/sh), h
}

// Average each destination pixel's source rectangle in premultiplied
// color space so transparent edges retain their color after shrinking.
func resizeVariant(ctx context.Context, src image.Image, w, h int) (image.Image, error) {
	sw, sh := src.Bounds().Dx(), src.Bounds().Dy()
	if sw == w && sh == h {
		return src, nil
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		top, bottom := y*sh/h, (y+1)*sh/h
		for x := range w {
			left, right := x*sw/w, (x+1)*sw/w
			var red, green, blue, alpha uint64
			for sy := top; sy < bottom; sy++ {
				for sx := left; sx < right; sx++ {
					r, g, b, a := src.At(sx, sy).RGBA()
					red += uint64(r)
					green += uint64(g)
					blue += uint64(b)
					alpha += uint64(a)
				}
			}
			div := uint64((right-left)*(bottom-top)) * 257
			channel := func(v uint64) uint8 { return uint8((v + div/2) / div) }
			dst.SetRGBA(x, y, color.RGBA{R: channel(red), G: channel(green), B: channel(blue), A: channel(alpha)})
		}
	}
	return dst, nil
}
