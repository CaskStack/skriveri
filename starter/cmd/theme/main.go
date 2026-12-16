// Command theme manages trusted presets in a local starter checkout.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"regexp"
	"strings"

	"app/internal/preset"
)

func main() {
	if execute(os.Args[1:], os.Stdout, os.Stderr) != 0 {
		os.Exit(1)
	}
}

func execute(args []string, out, stderr io.Writer) int {
	machine := len(args) > 0 && args[len(args)-1] == "--json"
	if machine {
		args = args[:len(args)-1]
	}
	names, err := run(args)
	if err != nil {
		if machine {
			json.NewEncoder(stderr).Encode(map[string]string{"error": err.Error()})
		} else {
			fmt.Fprintln(stderr, err)
		}
		return 1
	}
	if machine {
		result := map[string]any{"action": args[0], "themes": names}
		if args[0] == "preview" {
			result["path"] = previewPath(names[0])
		}
		json.NewEncoder(out).Encode(result)
		return 0
	}
	for _, name := range names {
		fmt.Fprintln(out, name)
	}
	if args[0] == "preview" {
		fmt.Fprintln(out, previewPath(names[0]))
	}
	return 0
}

const (
	target   = "public/css/theme.css"
	backup   = "storage/theme-rollback.css"
	scaffold = `version: 1
accent: "#b4441c"
dark_accent: "#f0895c"
headings: sans
measure: 40
radius: 0.6
`
)

func run(args []string) ([]string, error) {
	root, err := os.OpenRoot(".")
	if err != nil {
		return nil, err
	}
	defer root.Close()
	if len(args) == 1 && args[0] == "list" {
		if err := safe(root, "themes"); err != nil {
			return nil, err
		}
		dirs, err := fs.ReadDir(root.FS(), "themes")
		if err != nil {
			return nil, err
		}
		names := []string{}
		for _, d := range dirs {
			if d.IsDir() && preset.ValidName(d.Name()) {
				if _, err := compile(root, d.Name()); err != nil {
					return nil, err
				}
				names = append(names, d.Name())
			}
		}
		return names, nil
	}
	if len(args) == 1 && args[0] == "rollback" {
		css, err := readFile(root, backup)
		if err != nil {
			return nil, err
		}
		name, err := generated(css)
		if err != nil {
			return nil, err
		}
		return []string{name}, activate(root, css)
	}
	if len(args) < 2 || len(args) > 3 || (len(args) == 3) != (args[0] == "install") {
		return nil, fmt.Errorf("usage: go run ./cmd/theme list | scaffold NAME | install NAME PATH/theme.yaml | check NAME | preview NAME | activate NAME | rollback [--json]")
	}
	name := args[1]
	if !preset.ValidName(name) {
		return nil, fmt.Errorf("invalid theme name %q", name)
	}
	switch args[0] {
	case "scaffold", "install":
		data := []byte(scaffold)
		if args[0] == "install" {
			if path.Base(args[2]) != "theme.yaml" {
				return nil, fmt.Errorf("install requires a local theme.yaml")
			}
			data, err = readFile(root, args[2])
			if err != nil {
				return nil, err
			}
		}
		if _, err = preset.Render(name, data); err != nil {
			return nil, err
		}
		dir := "themes/" + name
		if err = safe(root, dir); err != nil {
			return nil, err
		}
		if err = root.Mkdir(dir, 0755); err != nil {
			return nil, err
		}
		if err = write(root, dir+"/theme.yaml", data, 0644); err != nil {
			root.Remove(dir)
			return nil, err
		}
	case "check", "preview", "activate":
		css, err := compile(root, name)
		if err != nil {
			return nil, err
		}
		if args[0] == "activate" {
			return []string{name}, activate(root, css)
		}
		if args[0] == "preview" {
			return []string{name}, preview(root, name, css)
		}
	default:
		return nil, fmt.Errorf("unknown theme command %q", args[0])
	}
	return []string{name}, nil
}

// Keep both source and destination paths inside this project, including
// links that might otherwise point from a theme to the public directory.
func safe(root *os.Root, p string) error {
	if !fs.ValidPath(p) || p == "." || strings.ContainsAny(p, "\\:") {
		return fmt.Errorf("invalid project path %q", p)
	}
	for part := p; part != "."; part = path.Dir(part) {
		info, err := root.Lstat(part)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing symbolic link %s", part)
		}
	}
	return nil
}

func readFile(root *os.Root, p string) ([]byte, error) {
	if err := safe(root, p); err != nil {
		return nil, err
	}
	info, err := root.Lstat(p)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > 16384 {
		return nil, fmt.Errorf("%s must be a regular file of at most 16 KiB", p)
	}
	return root.ReadFile(p)
}

func compile(root *os.Root, name string) ([]byte, error) {
	p := "themes/" + name + "/theme.yaml"
	data, err := readFile(root, p)
	if err != nil {
		return nil, err
	}
	css, err := preset.Render(name, data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", p, err)
	}
	return css, nil
}

func previewPath(name string) string { return "storage/theme-preview/" + name + ".html" }

func preview(root *os.Root, name string, css []byte) error {
	p := previewPath(name)
	if err := safe(root, p); err != nil {
		return err
	}
	if err := root.MkdirAll(path.Dir(p), 0700); err != nil {
		return err
	}
	// Both interpolations are validated by preset.Render. No live site data
	// or routes are needed to inspect the standalone sample.
	html := fmt.Appendf(nil, `<!doctype html>
<html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline'">
<title>%s preview</title><style>
:root{--font-serif:Georgia,serif;--font-sans:system-ui,sans-serif;--paper:#fbfaf7;color:#1d1c1a}
@media(prefers-color-scheme:dark){:root{--paper:#17181c;color:#ebe7df}}
body{background:var(--paper);font:1.1rem/1.6 var(--font-sans);max-width:var(--measure);margin:3rem auto;padding:1rem}
a{color:var(--accent)}button{color:var(--paper);background:var(--accent);border:0;padding:1em;border-radius:var(--radius)}
%s</style><main><h1>Theme preview</h1><p>Check the heading, reading width, corner radius and <a href="#sample">accent color</a>. Change your system appearance to see the other palette.</p><button id="sample" type="button">Sample button</button></main></html>`, name, css)
	return write(root, p, html, 0600)
}

// Only replace or restore stylesheets that round trip through the renderer.
// This also preserves a previous design after its source YAML has changed.
func generated(css []byte) (string, error) {
	pattern := regexp.MustCompile(`(?s)^/\* Generated by cmd/theme from themes/([a-z0-9-]+)/theme.yaml \*/.*?--accent: (#[0-9a-fA-F]{6});.*?--measure: ([0-9]+)rem;.*?--radius: ([0-9.e+-]+)rem;.*?--font-(sans|serif).*?--accent: (#[0-9a-fA-F]{6});`)
	if m := pattern.FindStringSubmatch(string(css)); m != nil {
		data := fmt.Appendf(nil, "version: 1\naccent: %q\nmeasure: %s\nradius: %s\nheadings: %s\ndark_accent: %q\n", m[2], m[3], m[4], m[5], m[6])
		if rendered, err := preset.Render(m[1], data); err == nil && bytes.Equal(css, rendered) {
			return m[1], nil
		}
	}
	return "", fmt.Errorf("refusing custom or damaged theme CSS")
}

func activate(root *os.Root, css []byte) error {
	old, err := readFile(root, target)
	if os.IsNotExist(err) {
		return write(root, target, css, 0644)
	}
	if err != nil || bytes.Equal(old, css) {
		return err
	}
	if _, err := generated(old); err != nil {
		return err
	}
	if err := safe(root, backup); err != nil {
		return err
	}
	if err := root.MkdirAll("storage", 0700); err != nil {
		return err
	}

	// Finish both writes before replacing either file. Keep the prior
	// rollback untouched until the new stylesheet is in place.
	next, err := stage(root, target, css, 0644)
	if err != nil {
		return err
	}
	previous, err := stage(root, backup, old, 0600)
	if err != nil {
		root.Remove(next)
		return err
	}
	return commitTheme(root, next, previous, old)
}

func commitTheme(root *os.Root, next, previous string, old []byte) error {
	if err := root.Rename(next, target); err != nil {
		root.Remove(next)
		root.Remove(previous)
		return err
	}
	if err := root.Rename(previous, backup); err != nil {
		// The two destinations can be on different filesystems. If even
		// the repair fails, retain the staged CSS for manual recovery.
		if restore := write(root, target, old, 0644); restore != nil {
			return errors.Join(err, fmt.Errorf("restore %s from %s manually: %w", target, previous, restore))
		}
		root.Remove(previous)
		return err
	}
	return nil
}

func write(root *os.Root, p string, data []byte, mode os.FileMode) error {
	tmp, err := stage(root, p, data, mode)
	if err != nil {
		return err
	}
	if err := root.Rename(tmp, p); err != nil {
		root.Remove(tmp)
		return err
	}
	return nil
}

func stage(root *os.Root, p string, data []byte, mode os.FileMode) (string, error) {
	if err := safe(root, p); err != nil {
		return "", err
	}
	tmp := p + ".tmp"
	f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return "", err
	}
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	if err := errors.Join(err, f.Close()); err != nil {
		root.Remove(tmp)
		return "", err
	}
	return tmp, nil
}
