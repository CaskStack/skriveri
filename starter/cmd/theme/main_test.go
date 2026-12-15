package main

import (
	"bytes"
	"os"
	"slices"
	"strings"
	"testing"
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
		if _, err := render("demo", []byte(strings.Replace(good, pair[0], pair[1], 1))); err == nil {
			t.Error(pair)
		}
	}
}
