package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Decode the documented protocol independently of the installer's plan type.
// Extra JSON fields are compatible, renamed or removed fields are not.
func TestKitProtocol(t *testing.T) {
	t.Chdir("../..")
	for _, kit := range []string{"nord", "fjord", "vingard"} {
		t.Run(kit, func(t *testing.T) {
			dest := filepath.Join(t.TempDir(), "site")
			for _, dry := range []bool{true, false} {
				args := []string{"--kit", kit, "--dest", dest, "--json"}
				if dry {
					args = append(args, "--dry-run")
				}
				var buf bytes.Buffer
				if err := run(args, strings.NewReader(""), &buf); err != nil {
					t.Fatal(err)
				}
				var p struct {
					Kit, Dest, Requirements, Next string
					Files                         []string
					Installed                     *bool
				}
				if err := json.Unmarshal(buf.Bytes(), &p); err != nil {
					t.Fatal(err)
				}
				if p.Kit != kit || p.Dest != dest || p.Requirements == "" || p.Installed == nil || *p.Installed == dry || (p.Next == "") != dry || !slices.IsSorted(p.Files) {
					t.Fatalf("invalid installer response %s", buf.String())
				}
				if dry {
					continue
				}
				var actual []string
				err := filepath.WalkDir(dest, func(path string, d os.DirEntry, err error) error {
					if err != nil {
						return err
					}
					if !d.IsDir() {
						actual = append(actual, filepath.ToSlash(strings.TrimPrefix(path, dest+string(os.PathSeparator))))
					}
					return nil
				})
				if err != nil {
					t.Fatal(err)
				}
				slices.Sort(actual)
				if !slices.Equal(actual, p.Files) {
					t.Fatalf("installed files %v differ from reported files %v", actual, p.Files)
				}
			}
		})
	}
}

// An installed site must carry the agent instructions and the MCP wiring.
func TestKitInstallsAgentFiles(t *testing.T) {
	t.Chdir("../..")
	for _, kit := range []string{"nord", "fjord", "vingard"} {
		t.Run(kit, func(t *testing.T) {
			dest := filepath.Join(t.TempDir(), "site")
			if err := run([]string{"--kit", kit, "--dest", dest}, strings.NewReader(""), &bytes.Buffer{}); err != nil {
				t.Fatal(err)
			}
			for _, name := range []string{"AGENTS.md", "CLAUDE.md", ".mcp.json", "README.md", ".agents/skills/writing-laravel-go-apps/SKILL.md"} {
				if _, err := os.Stat(filepath.Join(dest, filepath.FromSlash(name))); err != nil {
					t.Errorf("%s missing from installed kit: %v", name, err)
				}
			}
			// The skills tell agents to run this script directly.
			script := filepath.Join(dest, ".agents/skills/writing-laravel-go-apps/scripts/docs-path.sh")
			if info, err := os.Stat(script); err != nil || info.Mode()&0111 == 0 {
				t.Errorf("docs-path.sh is not executable: %v %v", info, err)
			}
			readme, err := os.ReadFile(filepath.Join(dest, "README.md"))
			if err != nil {
				t.Fatal(err)
			}
			for _, bad := range []string{"cmd/kit", "](../"} {
				if strings.Contains(string(readme), bad) {
					t.Errorf("installed README.md mentions %q, which an installed site lacks", bad)
				}
			}
		})
	}
}
