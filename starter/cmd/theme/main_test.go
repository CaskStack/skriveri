package main

import (
	"bytes"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	"app/internal/preset"
)

func read(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestSwitchAndRestore(t *testing.T) {
	dir := t.TempDir()
	for _, path := range []string{"themes/nord", "themes/classic", "public/css", "content"} {
		if err := os.MkdirAll(dir+"/"+path, 0755); err != nil {
			t.Fatal(err)
		}
	}
	const css = "public/css/theme.css"
	for _, path := range []string{"themes/nord/theme.yaml", "themes/classic/theme.yaml", css} {
		if err := os.WriteFile(dir+"/"+path, read(t, "../../"+path), 0644); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(dir)
	write := func(path, s string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(s), 0644); err != nil {
			t.Fatal(err)
		}
	}
	write("content/page.md", "keep me")
	if _, err := run([]string{"activate", "classic"}); err != nil {
		t.Fatal(err)
	}
	original := read(t, css)
	names, err := run([]string{"list"})
	if err != nil || !slices.Equal(names, []string{"classic", "nord"}) {
		t.Fatal(names, err)
	}
	if _, err = run([]string{"check", "nord"}); err != nil || !bytes.Equal(read(t, css), original) {
		t.Fatal("check", err)
	}
	for _, name := range []string{"nord", "nord", "classic"} {
		if _, err = run([]string{"activate", name}); err != nil {
			t.Fatal(err)
		}
		if name == "nord" {
			for _, want := range []string{"#16605b", "#81d9c8", "--font-serif", "43rem", "0.2rem"} {
				if !bytes.Contains(read(t, css), []byte(want)) {
					t.Fatal(want)
				}
			}
		}
	}
	if !bytes.Equal(read(t, css), original) || string(read(t, "content/page.md")) != "keep me" {
		t.Fatal("restore changed starter")
	}
	write("themes/nord/theme.yaml", "invalid: true")
	for _, name := range []string{"../classic", "nord", "missing", "/tmp", "a*/body"} {
		if _, err = run([]string{"activate", name}); err == nil || !bytes.Equal(read(t, css), original) {
			t.Fatal(name)
		}
	}
	write(css, "custom")
	if _, err = run([]string{"activate", "classic"}); err == nil || string(read(t, css)) != "custom" {
		t.Fatal("lost custom css")
	}
}

func TestRejectInvalidPresets(t *testing.T) {
	good := string(read(t, "../../themes/nord/theme.yaml"))
	for _, pair := range [][2]string{
		{"version: 1", "version: 2"}, {"version: 1", "version: 1\nextra: true"}, {"#16605b", "#ffffff"}, {"#81d9c8", "#222222"}, {"#16605b", "red; }"}, {"serif", "url(evil)"}, {"43", "1000"}, {"0.2", ".nan"}, {"0.2", "-1"}, {"0.2", "0.2\n---\nversion: 1"},
	} {
		if _, err := preset.Render("demo", []byte(strings.Replace(good, pair[0], pair[1], 1))); err == nil {
			t.Error(pair)
		}
	}
}

func TestManagement(t *testing.T) {
	original, err := preset.Render("classic", []byte(scaffold))
	if err != nil {
		t.Fatal(err)
	}
	trusted := read(t, "../../themes/nord/theme.yaml")
	t.Chdir(t.TempDir())
	for _, dir := range []string{"themes", "public/css", "vendor-theme"} {
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
	}
	for path, data := range map[string][]byte{target: original, "vendor-theme/theme.yaml": trusted, "vendor-theme/evil.go": []byte("not a manifest")} {
		if err := os.WriteFile(path, data, 0644); err != nil {
			t.Fatal(err)
		}
	}
	call := func(want string, args ...string) {
		t.Helper()
		var out, stderr bytes.Buffer
		status := execute(append(args, "--json"), &out, &stderr)
		if want == "" {
			var failure map[string]string
			if status != 1 || out.Len() != 0 || json.Unmarshal(stderr.Bytes(), &failure) != nil || failure["error"] == "" {
				t.Fatalf("expected JSON error for %v: %s %s", args, out.String(), stderr.String())
			}
			return
		}
		if status != 0 || stderr.Len() != 0 || strings.TrimSpace(out.String()) != want {
			t.Fatalf("%v: %s %s", args, out.String(), stderr.String())
		}
	}
	call("", "rollback")
	call(`{"action":"scaffold","themes":["demo"]}`, "scaffold", "demo")
	call("", "scaffold", "demo")
	call(`{"action":"install","themes":["sea"]}`, "install", "sea", "vendor-theme/theme.yaml")
	call("", "install", "sea", "vendor-theme/theme.yaml")
	if _, err := os.Stat("themes/sea/evil.go"); !os.IsNotExist(err) {
		t.Fatal("unexpected package file")
	}
	call(`{"action":"check","themes":["sea"]}`, "check", "sea")
	call(`{"action":"list","themes":["demo","sea"]}`, "list")
	call(`{"action":"preview","path":"storage/theme-preview/sea.html","themes":["sea"]}`, "preview", "sea")
	if !bytes.Contains(read(t, previewPath("sea")), []byte("#16605b")) || !bytes.Equal(read(t, target), original) {
		t.Fatal("preview changed the site or omitted the preset")
	}
	for _, p := range []string{"../theme.yaml", "/theme.yaml", "vendor-theme/../vendor-theme/theme.yaml", "vendor-theme/evil.go", `C:\project/theme.yaml`} {
		call("", "install", "invalid", p)
	}
	if err := os.Symlink("vendor-theme", "link"); err == nil {
		call("", "install", "alias", "link/theme.yaml")
	}
	if err := os.WriteFile("vendor-theme/theme.yaml", []byte("version: 2"), 0644); err != nil {
		t.Fatal(err)
	}
	call("", "install", "invalid", "vendor-theme/theme.yaml")
	if _, err := os.Stat("themes/invalid"); !os.IsNotExist(err) {
		t.Fatal("created incompatible theme")
	}
	call(`{"action":"activate","themes":["sea"]}`, "activate", "sea")
	call(`{"action":"activate","themes":["sea"]}`, "activate", "sea")
	if bytes.Equal(read(t, target), original) {
		t.Fatal("did not switch")
	}
	call(`{"action":"rollback","themes":["classic"]}`, "rollback")
	if !bytes.Equal(read(t, target), original) {
		t.Fatal("incorrect rollback")
	}
	if err := os.WriteFile(backup, append(read(t, backup), []byte("body{display:none}")...), 0600); err != nil {
		t.Fatal(err)
	}
	call("", "rollback")
	if !bytes.Equal(read(t, target), original) {
		t.Fatal("accepted modified backup")
	}
	if _, err := preset.Render("a*/b", trusted); err == nil {
		t.Fatal("invalid name accepted by renderer")
	}
}
