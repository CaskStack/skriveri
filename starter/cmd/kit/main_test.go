package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

func TestInstallKits(t *testing.T) {
	t.Chdir("../..")
	for _, kit := range []string{"nord", "fjord", "vingard"} {
		t.Run(kit, func(t *testing.T) {
			dest := filepath.Join(t.TempDir(), "new site")
			args := []string{"--kit", kit, "--dest", dest, "--json"}
			var buf bytes.Buffer
			if err := run(append(args, "--dry-run"), strings.NewReader(""), &buf); err != nil {
				t.Fatal(err)
			}
			var preview plan
			if err := json.Unmarshal(buf.Bytes(), &preview); err != nil || preview.Installed || preview.Requirements == "" {
				t.Fatal(buf.String(), err)
			}
			if _, err := os.Stat(dest); !errors.Is(err, fs.ErrNotExist) {
				t.Fatal("dry run wrote destination")
			}
			buf.Reset()
			if err := run(args, strings.NewReader(""), &buf); err != nil {
				t.Fatal(err)
			}
			var result plan
			if err := json.Unmarshal(buf.Bytes(), &result); err != nil || !result.Installed || !slices.Equal(preview.Files, result.Files) {
				t.Fatal(buf.String(), err)
			}
			for _, path := range []string{".env.example", "go.mod", "content/forms/contact.yaml", "resources/views/home.html", "public/kit.svg", "themes/nord/theme.yaml", "themes/fjord/theme.yaml", "themes/vingard/theme.yaml"} {
				if !slices.Contains(result.Files, path) {
					t.Errorf("missing %s", path)
				}
			}
			for _, path := range preview.Files {
				if path == ".env" || strings.HasPrefix(path, "storage/") && path != "storage/.gitignore" {
					t.Errorf("runtime file %q", path)
				}
				if _, err := os.Stat(filepath.Join(dest, path)); err != nil {
					t.Fatal(err)
				}
			}
			if err := run(args, strings.NewReader(""), io.Discard); err == nil {
				t.Fatal("accepted collision")
			}
		})
	}
}

func TestGuidedConfirmation(t *testing.T) {
	t.Chdir("../..")
	dest := filepath.Join(t.TempDir(), "site")
	input := "nord\n" + dest + "\n"
	var buf bytes.Buffer
	if err := run(nil, strings.NewReader(input), &buf); err == nil || !strings.Contains(buf.String(), ".env.example") {
		t.Fatal("missing review or confirmation", err)
	}
	if err := run(nil, strings.NewReader(input+"yes\n"), io.Discard); err != nil {
		t.Fatal(err)
	}
}

func TestRefuseEditedDistribution(t *testing.T) {
	src := fstest.MapFS{".gitignore": {Data: []byte("local change")}}
	if _, err := load(src, "nord"); err == nil || !strings.Contains(err.Error(), "changed") {
		t.Fatal(err)
	}
}

func TestRejectLink(t *testing.T) {
	src := fstest.MapFS{".gitignore": {Mode: fs.ModeSymlink, Data: []byte(".env")}}
	if _, err := load(src, "nord"); err == nil || !strings.Contains(err.Error(), "regular file") {
		t.Fatal(err)
	}
}

func TestInterruptedInstallAndRetry(t *testing.T) {
	parent := t.TempDir()
	dest := filepath.Join(parent, "site")
	// A file/directory conflict fails during staging regardless of iteration order.
	files := map[string]file{"content": {Data: []byte("file")}, "content/page.md": {Data: []byte("page")}}
	if err := install(dest, files); err == nil {
		t.Fatal("expected staging error")
	}
	if entries, err := os.ReadDir(parent); err != nil || len(entries) != 0 {
		t.Fatal("left partial site", entries, err)
	}
	delete(files, "content")
	if err := install(dest, files); err != nil {
		t.Fatal(err)
	}
	if err := install(dest, map[string]file{}); err == nil {
		t.Fatal("replaced site")
	}
	if data, err := os.ReadFile(filepath.Join(dest, "content/page.md")); err != nil || string(data) != "page" {
		t.Fatal("lost page", err)
	}
}
