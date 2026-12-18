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
