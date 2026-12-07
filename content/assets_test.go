package content_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/caskstack/skriveri/content"
)

func TestSafeAssetName(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"cover.jpg":               "cover.jpg",
		"Cover Photo.JPG":         "cover-photo.jpg",
		"Café Menu.PDF":           "cafe-menu.pdf",
		"  Blåbær   syltetøy.png": "blabaer-syltetoy.png",
		"Straße.txt":              "strasse.txt",
		"a  -  b.txt":             "a-b.txt",
		"report.final.v2.pdf":     "report.final.v2.pdf",
		"..hidden.txt":            "hidden.txt",
		".env":                    "env",
		"-_-x.txt":                "x.txt",
		"weird!@#$%^&*().txt":     "weird.txt",
		"photo.J P G":             "photo.jpg",
		"under_score.md":          "under_score.md",
		"no-extension":            "no-extension",
		"日本.png":                  "",
		"   ":                     "",
		`C:\Users\me\a.txt`:       "cusersmea.txt",
	} {
		if got := content.SafeAssetName(in); got != want {
			t.Errorf("SafeAssetName(%q) = %q, want %q", in, got, want)
		}
	}
	long := content.SafeAssetName(strings.Repeat("a", 300) + ".jpeg")
	if len(long) > 120 || !strings.HasSuffix(long, ".jpeg") {
		t.Errorf("a long name became %q", long)
	}
	if got := content.AssetNameWithSuffix("cover.jpg", 2); got != "cover-2.jpg" {
		t.Errorf("AssetNameWithSuffix = %q", got)
	}
	if got := content.AssetNameWithSuffix("readme", 3); got != "readme-3" {
		t.Errorf("AssetNameWithSuffix = %q", got)
	}
}

func TestCheckAssetPath(t *testing.T) {
	t.Parallel()
	for _, p := range []string{"cover.jpg", "images/cover.jpg", "a/b/c", "file-name_1.v2.txt", "Mixed Case.JPG"} {
		if err := content.CheckAssetPath(p, "path", false); err != nil {
			t.Errorf("CheckAssetPath(%q) = %v", p, err)
		}
	}
	if err := content.CheckAssetPath("", "dir", true); err != nil {
		t.Errorf("the root dir: %v", err)
	}
	for _, p := range []string{"", "/a", "../a", "a/../b", "a/..", "./a", "a/./b", `a\b`, ".env", "a/.git/b", "a//b", "a/", "a\nb", ".", ".."} {
		err := content.CheckAssetPath(p, "path", false)
		var aerr *content.AssetError
		if !errors.As(err, &aerr) || aerr.Code != content.AssetPathInvalid || aerr.Field != "path" || aerr.Path != p {
			t.Errorf("CheckAssetPath(%q) = %v, want asset_path_invalid", p, err)
			continue
		}
		if !strings.Contains(err.Error(), "such as") {
			t.Errorf("the message doesn't say what a valid path looks like: %v", err)
		}
	}
	// The field type's check is the looser one stored paths have always
	// had.
	if !content.ValidAssetPath("images/.keep") || content.ValidAssetPath("../a") {
		t.Error("ValidAssetPath changed")
	}
}

func TestAssetContentMatches(t *testing.T) {
	t.Parallel()
	html := []byte("<!DOCTYPE html><script>alert(1)</script>")
	matches := map[string][]byte{
		"jpg":  []byte("\xff\xd8\xff\xe0\x00\x10JFIF"),
		"png":  []byte("\x89PNG\r\n\x1a\n\x00"),
		"gif":  []byte("GIF89a\x01\x00"),
		"webp": []byte("RIFF\x00\x00\x00\x00WEBPVP8 "),
		"avif": []byte("\x00\x00\x00\x1cftypavif\x00\x00\x00\x00avifmif1"),
		"pdf":  []byte("%PDF-1.7\n"),
		"mp3":  []byte("ID3\x04\x00"),
		"wav":  []byte("RIFF\x00\x00\x00\x00WAVEfmt "),
		"ogg":  []byte("OggS\x00\x02"),
		"m4a":  []byte("\x00\x00\x00\x20ftypM4A \x00\x00\x00\x00"),
		"mp4":  []byte("\x00\x00\x00\x18ftypmp42\x00\x00\x00\x00"),
		"mov":  []byte("\x00\x00\x00\x14ftypqt  \x00\x00\x00\x00"),
		"webm": []byte("\x1a\x45\xdf\xa3\x01"),
	}
	for ext, head := range matches {
		if ok, _ := content.AssetContentMatches(ext, head); !ok {
			t.Errorf("a real %s doesn't match", ext)
		}
		ok, what := content.AssetContentMatches(ext, html)
		if ok || what == "" {
			t.Errorf("HTML named .%s matches (%q)", ext, what)
		}
	}
	if ok, what := content.AssetContentMatches("png", html); ok || what != "a PNG image" {
		t.Errorf("png: %v %q", ok, what)
	}
	// Text and office files aren't checked.
	for _, ext := range []string{"txt", "csv", "md", "zip", "docx", "unknown"} {
		if ok, _ := content.AssetContentMatches(ext, html); !ok {
			t.Errorf("%s was checked", ext)
		}
	}
	if content.AssetMIME("jpg") != "image/jpeg" || content.AssetKind("mov") != content.KindVideo || content.AssetKind("zip") != content.KindOther || content.AssetMIME("xyz") != "application/octet-stream" {
		t.Error("the type table changed")
	}
	for _, ext := range content.DefaultAssetExtensions {
		if ext == "svg" || ext == "html" || ext == "js" || ext == "htm" {
			t.Errorf("active content %q is allowed by default", ext)
		}
	}
}

func TestCheckAssetName(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"cover.jpg", "Cover Photo.JPG", "a..b.txt", "日本.png", "x"} {
		if err := content.CheckAssetName(name, "name"); err != nil {
			t.Errorf("CheckAssetName(%q) = %v", name, err)
		}
	}
	for _, name := range []string{"../x", "a/b.txt", `a\b.txt`, "..", ".", " .. ", ".env", "..hidden.txt", "x/..", "a\x00b"} {
		err := content.CheckAssetName(name, "file")
		var aerr *content.AssetError
		if !errors.As(err, &aerr) || aerr.Code != content.AssetPathInvalid || aerr.Field != "file" {
			t.Errorf("CheckAssetName(%q) = %v, want asset_path_invalid on file", name, err)
		}
	}
}
