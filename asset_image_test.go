package skriveri_test

import (
	"context"
	"time"

	"bytes"
	"encoding/binary"
	"errors"
	"github.com/caskstack/skriveri"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/url"
	"strings"
	"testing"

	disks "go.laravel.com/storage"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/internal/sharedcache"
)

func TestAssetVariantResizingAndReplacement(t *testing.T) {
	t.Parallel()
	s := assetSite(t)
	ctx := s.ctx()
	disk := disks.From(ctx).Disk("public")
	src := image.NewNRGBA(image.Rect(0, 0, 800, 400))
	source := func(shade uint8) []byte {
		src.SetNRGBA(0, 0, color.NRGBA{R: shade, A: 255})
		var b bytes.Buffer
		if err := png.Encode(&b, src); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	if _, err := s.cms.StoreAsset(ctx, "", "cover.png", bytes.NewReader(source(80))); err != nil {
		t.Fatal(err)
	}
	check := func(rawURL string, w, h int, format string) {
		t.Helper()
		u, err := url.Parse(rawURL)
		if err != nil || !strings.HasPrefix(u.Path, "/storage/assets/") {
			t.Fatalf("unexpected variant URL %q: %v", rawURL, err)
		}
		f, err := disk.ReadStream(ctx, strings.TrimPrefix(u.Path, "/storage/"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		got, kind, err := image.Decode(f)
		if err != nil || kind != format || got.Bounds() != image.Rect(0, 0, w, h) {
			t.Fatalf("variant %s: wanted a %dx%d %s, got %v (%v)", rawURL, w, h, format, kind, err)
		}
		s.Get(u.Path).AssertOK().AssertHeader("Content-Type", "image/"+format)
	}
	thumb, err := s.cms.AssetThumbnail(ctx, "cover.png")
	if err != nil {
		t.Fatal(err)
	}
	check(thumb, 320, 160, "png")
	again, err := s.cms.AssetVariant(ctx, "cover.png", 0, 160)
	if err != nil || again != thumb {
		t.Fatalf("equivalent bounds: %q and %q: %v", again, thumb, err)
	}
	if err := disk.WriteStream(ctx, "assets/cover.png", bytes.NewReader(source(200))); err != nil {
		t.Fatal(err)
	}
	replaced, err := s.cms.AssetThumbnail(ctx, "cover.png")
	if err != nil || replaced == thumb {
		t.Fatalf("stale variant after replacement: %q: %v", replaced, err)
	}
	check(replaced, 320, 160, "png")
	var b bytes.Buffer
	if err := jpeg.Encode(&b, src, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.cms.StoreAsset(ctx, "", "photo.jpg", &b); err != nil {
		t.Fatal(err)
	}
	for _, tc := range [][4]int{{120, 0, 120, 60}, {1024, 768, 800, 400}, {100, 40, 80, 40}} {
		got, err := s.cms.AssetVariant(ctx, "photo.jpg", tc[0], tc[1])
		if err != nil {
			t.Fatal(err)
		}
		check(got, tc[2], tc[3], "jpeg")
	}
	if l, err := s.cms.Assets(ctx, ""); err != nil || len(l.Assets) != 2 || len(l.Folders) != 0 {
		t.Fatalf("cache leaked into the asset listing: %+v, %v", l, err)
	}
}

func TestAssetVariantPreviewBypassesSharedCache(t *testing.T) {
	t.Parallel()
	s := assetSite(t)
	ctx := s.ctx()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 8, 8))); err != nil {
		t.Fatal(err)
	}
	if _, err := s.cms.StoreAsset(ctx, "", "preview.png", &b); err != nil {
		t.Fatal(err)
	}
	original, err := s.cms.AssetURL(ctx, "preview.png")
	if err != nil {
		t.Fatal(err)
	}
	private := sharedcache.Bypass(ctx)
	checkPreview := func() {
		t.Helper()
		got, err := s.cms.AssetVariant(private, "preview.png", 4, 4)
		if err != nil || got != original {
			t.Fatalf("preview URL = %q, want %q: %v", got, original, err)
		}
	}
	checkPreview()
	disk := disks.From(ctx).Disk("public")
	if ok, err := disk.Exists(ctx, "assets/.skriveri-variants"); err != nil || ok {
		t.Fatalf("preview created cache directory: %v, %v", ok, err)
	}
	got, err := s.cms.AssetVariant(ctx, "preview.png", 4, 4)
	if err != nil || got == original {
		t.Fatalf("public variant URL = %q: %v", got, err)
	}
	checkPreview()
}

func TestAssetVariantLimitsAndPermissions(t *testing.T) {
	t.Parallel()
	s := rolesSite(t)
	ctx := s.ctx()
	_, err := s.cms.AssetThumbnail(s.as("reader"), "photo.png")
	wantForbidden(t, "AssetThumbnail", err, "view assets")
	// Change only the dimensions in a valid header. The service should
	// reject it before trying to decode the pixel data.
	var sample bytes.Buffer
	if err := png.Encode(&sample, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	header := sample.Bytes()
	binary.BigEndian.PutUint32(header[16:20], 5000)
	binary.BigEndian.PutUint32(header[20:24], 5000)
	binary.BigEndian.PutUint32(header[29:33], crc32.ChecksumIEEE(header[12:29]))
	if err := disks.From(ctx).Disk("public").WriteStream(ctx, "assets/large.png", bytes.NewReader(header)); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		path string
		w, h int
		want string
	}{
		{"large.png", 180, 180, "megapixels"},
		{"large.png", 0, 0, "dimensions"},
		{"large.png", -1, 4, "dimensions"},
		{"large.png", 8, 2049, "dimensions"},
		{"photo.gif", 100, 100, "JPEG or PNG"},
	} {
		_, err := s.cms.AssetVariant(ctx, tc.path, tc.w, tc.h)
		var ae *content.AssetError
		if !errors.As(err, &ae) || !strings.Contains(ae.Message, tc.want) {
			t.Errorf("%+v: got %v", tc, err)
		}
	}
}

func TestAssetVariantCacheHitDoesNotWaitForTransforms(t *testing.T) {
	t.Parallel()
	s := assetSite(t)
	ctx := s.ctx()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewNRGBA(image.Rect(0, 0, 800, 400))); err != nil {
		t.Fatal(err)
	}
	if _, err := s.cms.StoreAsset(ctx, "", "cover.png", &b); err != nil {
		t.Fatal(err)
	}
	want, err := s.cms.AssetThumbnail(ctx, "cover.png")
	if err != nil {
		t.Fatal(err)
	}
	release := skriveri.HoldImageTransforms(s.cms)
	defer release()
	done := make(chan string, 1)
	go func() {
		got, _ := s.cms.AssetThumbnail(ctx, "cover.png")
		done <- got
	}()
	select {
	case got := <-done:
		if got != want {
			t.Fatalf("got %q, wanted %q", got, want)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a request for an existing variant waited for image transforms in progress")
	}
	cold, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
	defer cancel()
	if _, err := s.cms.AssetVariant(cold, "cover.png", 100, 0); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("a cold variant with every slot busy should stop at the context's deadline, got %v", err)
	}
}
