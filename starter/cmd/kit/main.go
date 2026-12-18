// Command kit creates a new, standalone application from a clean starter.
package main

import (
	"bufio"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Only reviewed distribution files are eligible. Never walk an installed
// site's content, storage or public directories looking for things to copy.
//
//go:generate go run refresh.go
//go:embed files.sha256
var manifest string

const requirements = "Go 1.27.1+, module downloads or a populated Go cache, and a new directory under an existing writable parent. SQLite is included."
const next = "Inside the new site, run:\ncp .env.example .env\ngo run . key:generate\ngo run . migrate\ngo run . user:create you@example.com\ngo run . serve\nOpen http://127.0.0.1:8000/cp and publish your first page under Pages."

type plan struct {
	Kit          string   `json:"kit"`
	Dest         string   `json:"dest"`
	Requirements string   `json:"requirements"`
	Files        []string `json:"files"`
	Installed    bool     `json:"installed"`
	Next         string   `json:"next,omitempty"`
}

func main() {
	args := os.Args[1:]
	if err := run(args, os.Stdin, os.Stdout); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return
		}
		if slices.Contains(args, "--json") {
			json.NewEncoder(os.Stderr).Encode(map[string]string{"error": err.Error()})
		} else {
			fmt.Fprintln(os.Stderr, "skriveri:", err)
		}
		os.Exit(1)
	}
}

func run(args []string, in io.Reader, out io.Writer) error {
	p := plan{Requirements: requirements}
	flags := flag.NewFlagSet("kit", flag.ContinueOnError)
	flags.SetOutput(out)
	flags.StringVar(&p.Kit, "kit", "", "nord (editorial), fjord (software) or vingard (hospitality)")
	flags.StringVar(&p.Dest, "dest", "", "new site directory")
	dry := flags.Bool("dry-run", false, "show files without installing")
	machine := flags.Bool("json", false, "print JSON")
	if err := flags.Parse(args); err != nil {
		return err
	}
	guided := len(args) == 0
	scanner := bufio.NewScanner(in)
	ask := func(prompt string) string {
		fmt.Fprint(out, prompt)
		if !scanner.Scan() {
			return ""
		}
		return strings.TrimSpace(scanner.Text())
	}
	if guided {
		fmt.Fprintln(out, "Nord — editorial\nFjord — software\nVingård — hospitality")
		p.Kit = ask("Choose nord, fjord or vingard: ")
		p.Dest = ask("New site directory: ")
	}
	switch p.Kit {
	case "nord", "fjord", "vingard":
	default:
		return errors.New("choose --kit nord, fjord or vingard")
	}
	if p.Dest == "" || flags.NArg() != 0 {
		return errors.New("specify --dest with a new directory")
	}
	dest, err := filepath.Abs(p.Dest)
	if err != nil {
		return err
	}
	p.Dest = dest
	if err := available(dest); err != nil {
		return err
	}
	root, err := os.OpenRoot(".")
	if err != nil {
		return err
	}
	defer root.Close()
	files, err := load(root.FS(), p.Kit)
	if err != nil {
		return err
	}
	for name := range files {
		p.Files = append(p.Files, name)
	}
	slices.Sort(p.Files)
	if !*machine {
		fmt.Fprintf(out, "%s\n%s → %s\n%s\n", requirements, p.Kit, dest, strings.Join(p.Files, "\n"))
	}
	if guided && ask("Type yes to install: ") != "yes" {
		return errors.New("cancelled without installing")
	}
	if !*dry {
		if err := install(dest, files); err != nil {
			return err
		}
		p.Installed = true
		p.Next = next
		if !*machine {
			fmt.Fprintln(out, next)
		}
	}
	if *machine {
		return json.NewEncoder(out).Encode(p)
	}
	return nil
}

func available(dest string) error {
	if _, err := os.Lstat(dest); err == nil {
		return fmt.Errorf("%s already exists, choose a new directory", dest)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	parent, err := os.Stat(filepath.Dir(dest))
	if err != nil {
		return err
	}
	if !parent.IsDir() {
		return errors.New("destination parent must be a directory")
	}
	return nil
}

// A file to install: its bytes, and whether the source is executable, as the
// agent skills run docs-path.sh directly.
type file struct {
	Data []byte
	Exec bool
}

// Verify the same bytes that will be written, including the other kits'
// presets for switching styles. Entries in the manifest never overlap.
func load(src fs.FS, kit string) (map[string]file, error) {
	files := map[string]file{}
	for line := range strings.Lines(manifest) {
		sum, path, ok := strings.Cut(strings.TrimSuffix(line, "\n"), "  ")
		if !ok || !fs.ValidPath(path) {
			return nil, errors.New("invalid kit manifest")
		}
		name := path
		if rest, found := strings.CutPrefix(path, "kits/"); found {
			id, rel, _ := strings.Cut(rest, "/")
			if id != kit && rel != "themes/"+id+"/theme.yaml" {
				continue
			}
			name = rel
		}
		if !filepath.IsLocal(name) || files[name].Data != nil {
			return nil, fmt.Errorf("invalid kit path %q", name)
		}
		info, err := fs.Lstat(src, path)
		if err != nil {
			return nil, fmt.Errorf("run from a clean starter directory: %w", err)
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("%s must be a regular file", path)
		}
		b, err := fs.ReadFile(src, path)
		if err != nil {
			return nil, err
		}
		if fmt.Sprintf("%x", sha256.Sum256(b)) != sum {
			return nil, fmt.Errorf("%s changed, use a clean checkout", path)
		}
		files[name] = file{Data: b, Exec: info.Mode()&0111 != 0}
	}
	return files, nil
}

// Stage beside the destination so a failed copy leaves no partial site.
// A killed process can leave a private temporary sibling, never reused.
func install(dest string, files map[string]file) error {
	dir, err := os.MkdirTemp(filepath.Dir(dest), ".skriveri-kit-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	for name, src := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			return err
		}
		perm := os.FileMode(0644)
		if src.Exec {
			perm = 0755
		}
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, perm)
		if err != nil {
			return err
		}
		_, err = f.Write(src.Data)
		if err := errors.Join(err, f.Close()); err != nil {
			return err
		}
		// The process umask may have cleared the execute bit.
		if err := os.Chmod(path, perm); err != nil {
			return err
		}
	}
	if err := available(dest); err != nil {
		return err
	}
	return os.Rename(dir, dest)
}
