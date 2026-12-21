// Package docs checks the public manual as part of go test ./...
package docs_test

import (
	"github.com/caskstack/skriveri"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"
	"go.yaml.in/yaml/v3"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestManual(t *testing.T) {
	md := goldmark.New()
	slug := regexp.MustCompile(`[^\pL\pN _-]`)
	anchors := map[string]map[string]bool{}
	type link struct{ from, to string }
	var links []link
	files, _ := filepath.Glob("*.md")
	files = append(files, "plans/roadmap.md", "../README.md", "../starter/README.md", "../example/README.md")
	for _, file := range files {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if strings.HasPrefix(string(b), "---\n") {
			parts := strings.SplitN(string(b), "\n---\n", 2)
			meta := map[string]string{}
			if len(parts) != 2 || yaml.Unmarshal([]byte(parts[0]), &meta) != nil {
				t.Errorf("%s: invalid front matter", file)
				continue
			}
			for _, key := range []string{"title", "description", "audience", "type", "since"} {
				if meta[key] == "" {
					t.Errorf("%s: missing %s", file, key)
				}
			}
			b = []byte(parts[1])
		}
		headings := map[string]bool{}
		anchors[file] = headings
		for _, m := range regexp.MustCompile(`<a (?:name|id)="([^"]+)"`).FindAllSubmatch(b, -1) {
			headings[string(m[1])] = true
		}
		root := md.Parser().Parse(text.NewReader(b))
		_ = ast.Walk(root, func(n ast.Node, enter bool) (ast.WalkStatus, error) {
			if !enter {
				return ast.WalkContinue, nil
			}
			switch v := n.(type) {
			case *ast.Heading:
				s := strings.ToLower(string(v.Text(b)))
				headings[strings.ReplaceAll(slug.ReplaceAllString(s, ""), " ", "-")] = true
			case *ast.Link:
				links = append(links, link{file, string(v.Destination)})
			case *ast.Image:
				links = append(links, link{file, string(v.Destination)})
			}
			return ast.WalkContinue, nil
		})
	}
	for _, l := range links {
		u, err := url.Parse(l.to)
		if err != nil {
			t.Errorf("%s: invalid %q", l.from, l.to)
			continue
		}
		if u.IsAbs() || strings.HasPrefix(u.Path, "/") {
			continue
		}
		dest := l.from
		if u.Path != "" {
			dest = filepath.Join(filepath.Dir(l.from), u.Path)
		}
		if _, err := os.Stat(dest); err != nil {
			t.Errorf("%s: broken link %s", l.from, l.to)
			continue
		}
		if a := anchors[dest]; a != nil && u.Fragment != "" && !a[u.Fragment] {
			t.Errorf("%s: missing anchor %s", l.from, l.to)
		}
	}
}

// TestInstallPinsMatchRelease checks that the install commands in the README and the getting-started guide name the current release.
func TestInstallPinsMatchRelease(t *testing.T) {
	want := "v" + skriveri.Version
	goGet := regexp.MustCompile(`go get github\.com/caskstack/skriveri(@\S*)?`)
	clone := regexp.MustCompile(`--branch (\S+) https://github\.com/CaskStack/skriveri\.git`)
	for _, file := range []string{"../README.md", "getting-started.md"} {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var pins []string
		for _, m := range goGet.FindAllStringSubmatch(string(b), -1) {
			pins = append(pins, strings.TrimPrefix(m[1], "@"))
		}
		for _, m := range clone.FindAllStringSubmatch(string(b), -1) {
			pins = append(pins, m[1])
		}
		if len(pins) == 0 {
			t.Errorf("%s: no install command found", file)
		}
		for _, pin := range pins {
			if pin != want {
				t.Errorf("%s: installs %q, want %s", file, pin, want)
			}
		}
	}
}

// TestUpgradeTable checks the upgrade section of the manual: it lists the release candidates, names no version that was never published, and leads with the general steps rather than a beta note.
func TestUpgradeTable(t *testing.T) {
	b, err := os.ReadFile("README.md")
	if err != nil {
		t.Fatal(err)
	}
	section := string(b)
	start := strings.Index(section, "## Upgrade an existing installation")
	end := strings.Index(section[start+1:], "\n## ")
	if start < 0 || end < 0 {
		t.Fatal("README.md: upgrade section not found")
	}
	section = section[start : start+1+end]
	table := strings.Index(section, "| Target |")
	if table < 0 {
		t.Fatal("README.md: upgrade table not found")
	}
	lead := section[:table]
	if strings.Contains(lead, "v0.17.0") {
		t.Errorf("README.md: upgrade section leads with v0.17.0 advice; put the general steps first")
	}
	rows := map[string]bool{}
	for _, line := range strings.Split(section[table:], "\n") {
		if cells := strings.Split(line, "|"); len(cells) > 2 {
			rows[strings.TrimSpace(cells[1])] = true
		}
	}
	for _, want := range []string{"1.0.0-rc.1", "1.0.0-rc.2", "1.0.0-rc.3", "1.0.0-rc.4"} {
		if !rows[want] {
			t.Errorf("README.md: upgrade table has no row for %s", want)
		}
	}
	if rows["0.16.0"] {
		t.Errorf("README.md: upgrade table lists 0.16.0, which was never published")
	}
}

// TestConsoleReferenceNavigation checks that the console reference lists the navigation commands, and that the install section names the toolchain go.mod declares.
func TestConsoleReferenceNavigation(t *testing.T) {
	b, err := os.ReadFile("../README.md")
	if err != nil {
		t.Fatal(err)
	}
	readme := string(b)
	start := strings.Index(readme, "## Console commands")
	end := strings.Index(readme[start+1:], "\n## ")
	if start < 0 || end < 0 {
		t.Fatal("README.md: console commands section not found")
	}
	section := readme[start : start+1+end]
	cells := map[string]bool{}
	for _, line := range strings.Split(section, "\n") {
		if cols := strings.Split(line, "|"); len(cols) > 2 {
			cells[strings.TrimSpace(cols[1])] = true
		}
	}
	for _, prefix := range []string{"`skriveri:navigations`", "`skriveri:navigation {", "`skriveri:navigation:save", "`skriveri:navigation:delete"} {
		found := false
		for cell := range cells {
			if strings.HasPrefix(cell, prefix) {
				found = true
			}
		}
		if !found {
			t.Errorf("README.md: console reference has no row for %s", prefix)
		}
	}
}

// TestInstallToolchainMatchesGoMod checks that the README names the toolchain go.mod declares.
func TestInstallToolchainMatchesGoMod(t *testing.T) {
	mod, err := os.ReadFile("../go.mod")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?m)^toolchain (\S+)$`).FindSubmatch(mod)
	if m == nil {
		t.Fatal("go.mod: no toolchain line")
	}
	b, err := os.ReadFile("../README.md")
	if err != nil {
		t.Fatal(err)
	}
	if want := "`toolchain " + string(m[1]) + "`"; !strings.Contains(string(b), want) {
		t.Errorf("README.md: install section does not name %s from go.mod", want)
	}
}

// versionKey matches the version key inside a JSON shape in a console row, such as `{id, ..., version, data}`.
var versionKey = regexp.MustCompile(`[{ ,]version[,}]`)

// TestConsoleReferenceVersion checks that the console reference shows the version key the reads return, and that each write that takes --if-version says which read supplies it.
func TestConsoleReferenceVersion(t *testing.T) {
	b, err := os.ReadFile("../README.md")
	if err != nil {
		t.Fatal(err)
	}
	readme := string(b)
	start := strings.Index(readme, "## Console commands")
	end := strings.Index(readme[start+1:], "\n## ")
	if start < 0 || end < 0 {
		t.Fatal("README.md: console commands section not found")
	}
	section := readme[start : start+1+end]
	rows := map[string]string{}
	for _, line := range strings.Split(section, "\n") {
		if cols := strings.Split(line, "|"); len(cols) > 2 {
			rows[strings.TrimSpace(cols[1])] = line
		}
	}
	for _, prefix := range []string{"`skriveri:entry {", "`skriveri:global {"} {
		var row string
		for cell, line := range rows {
			if strings.HasPrefix(cell, prefix) {
				row = line
			}
		}
		if row == "" {
			t.Errorf("README.md: console reference has no row for %s", prefix)
			continue
		}
		if !versionKey.MatchString(row) {
			t.Errorf("README.md: row for %s does not list the version key its JSON returns", prefix)
		}
	}
	for cell, line := range rows {
		if !strings.Contains(line, "Requires `--if-version`") {
			continue
		}
		if !strings.Contains(line, "`version` that `skriveri:entry` prints") && !strings.Contains(line, "`version` that `skriveri:global` prints") {
			t.Errorf("README.md: %s takes --if-version but does not say which read supplies the version", cell)
		}
	}
}

// TestGoWriteAPIsDocumented checks that each Go write API for working copies,
// page trees and menu deletion appears in the guide that covers it.
func TestGoWriteAPIsDocumented(t *testing.T) {
	want := map[string][]string{
		"working-copies.md": {"WorkingCopy", "WorkingCopyBase", "SaveWorkingCopy", "DiscardWorkingCopy", "PublishWorkingCopy"},
		"page-trees.md":     {"PageTree", "SavePageTree", "MovePage"},
		"navigation.md":     {"DeleteNavigation"},
	}
	for file, names := range want {
		body, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range names {
			if !strings.Contains(string(body), "cms."+name) {
				t.Errorf("%s does not document cms.%s", file, name)
			}
		}
	}
}
