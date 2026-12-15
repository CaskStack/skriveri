package contentgit

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

type checkout struct {
	t         *testing.T
	dir, root string
}

func initRepo(t *testing.T) checkout {
	t.Helper()
	c := checkout{t: t, dir: t.TempDir()}
	c.root = filepath.Join(c.dir, "content")
	if err := os.Mkdir(c.root, 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	c.git("init", "-q")
	c.git("config", "user.name", "Test")
	c.git("config", "user.email", "test@example.test")
	return c
}

func (c checkout) git(args ...string) string {
	c.t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = c.dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		c.t.Fatalf("git %v: %s (%v)", args, out, err)
	}
	return strings.TrimSuffix(string(out), "\n")
}

func (c checkout) write(file, value string) string {
	c.t.Helper()
	path := filepath.Join(c.dir, file)
	if err := os.WriteFile(path, []byte(value), 0644); err != nil {
		c.t.Fatal(err)
	}
	return path
}

func (c checkout) commit(paths ...string) {
	c.t.Helper()
	if err := Commit(c.t.Context(), c.root, paths, "Åsa Smith", "editor@example.test"); err != nil {
		c.t.Fatal(err)
	}
}

func TestCommit(t *testing.T) {
	c := initRepo(t)
	if err := Check(t.Context(), c.root); err != nil {
		t.Fatal(err)
	}
	entry := c.write("content/first.md", "entry")
	c.commit(entry)
	if got := c.git("log", "-1", "--format=%an <%ae> %cn %s"); got != "Åsa Smith <editor@example.test> Skriveri Skriveri: update content/first.md" {
		t.Fatal(got)
	}
	if got := c.git("status", "--porcelain"); got != "" {
		t.Fatal(got)
	}
	c.commit(entry)
	if got := c.git("rev-list", "--count", "HEAD"); got != "1" {
		t.Fatal(got)
	}
	c.write("content/first.md", "edited")
	c.commit(entry)
	if got := c.git("show", "HEAD:content/first.md"); got != "edited" {
		t.Fatal(got)
	}
	next := filepath.Join(c.root, "next.md")
	if err := os.Rename(entry, next); err != nil {
		t.Fatal(err)
	}
	c.commit(entry, next)
	if got := c.git("ls-tree", "-r", "--name-only", "HEAD"); got != "content/next.md" {
		t.Fatal(got)
	}
	if err := os.Remove(next); err != nil {
		t.Fatal(err)
	}
	c.commit(next)
	c.commit(next)
	if got := c.git("rev-list", "--count", "HEAD"); got != "4" {
		t.Fatal(got)
	}
	if got := c.git("status", "--porcelain"); got != "" {
		t.Fatal(got)
	}
}

func TestIndexIsolation(t *testing.T) {
	c := initRepo(t)
	c.write("one", "1")
	c.write("content/other.md", "unchanged")
	c.git("add", ".")
	c.git("commit", "-qm", "initial")
	c.write("one", "staged")
	c.write("content/other.md", "also staged")
	c.git("add", ".")
	c.write("one", "modified again")
	c.write("content/other.md", "work in progress")
	c.write("content/untracked.md", "notes")
	before := c.git("status", "--porcelain")
	entry := c.write("content/*.md", "literal")
	c.commit(entry)
	if got := c.git("status", "--porcelain"); got != before {
		t.Fatalf("status %q, want %q", got, before)
	}
	if got := c.git("show", ":one"); got != "staged" {
		t.Fatal(got)
	}
	if got := c.git("show", "HEAD:content/other.md"); got != "unchanged" {
		t.Fatal(got)
	}
	if got := c.git("diff", "--name-only", "HEAD^", "HEAD"); got != "content/*.md" {
		t.Fatal(got)
	}
	head := c.git("rev-parse", "HEAD")
	err := Commit(t.Context(), c.root, []string{entry, filepath.Join(c.root, "other.md")}, "Editor", "editor@example.test")
	if err == nil || !strings.Contains(err.Error(), "staged") {
		t.Fatalf("staged edit: %v", err)
	}
	if got := c.git("rev-parse", "HEAD"); got != head {
		t.Fatal(got)
	}
	if got := c.git("status", "--porcelain"); got != before {
		t.Fatal(got)
	}
}

func TestGuards(t *testing.T) {
	c := initRepo(t)
	c.git("commit", "--allow-empty", "-qm", "initial")
	head := c.git("rev-parse", "HEAD")
	c.write(".gitignore", "ignore.md\n")
	outside := c.write("outside", "private")
	link := filepath.Join(c.root, "alias")
	if err := os.Symlink(c.dir, link); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{outside, c.root, filepath.Join(link, "outside"), link, c.write("content/ignore.md", "ignored")} {
		if err := Commit(t.Context(), c.root, []string{path}, "Editor", "editor@example.test"); err == nil {
			t.Fatalf("accepted %q", path)
		}
	}
	file := c.write("content/post.md", "post")
	if err := Commit(t.Context(), c.root, []string{file}, "editor\nother", "editor@example.test"); err == nil {
		t.Fatal("invalid author accepted")
	}
	for _, marker := range []string{"index.lock", "MERGE_HEAD", "REVERT_HEAD", "CHERRY_PICK_HEAD", "rebase-merge", "sequencer"} {
		path := c.write(".git/"+marker, "busy")
		if err := Check(t.Context(), c.root); err == nil {
			t.Fatal(marker)
		}
		if err := Commit(t.Context(), c.root, []string{file}, "Editor", "editor@example.test"); err == nil {
			t.Fatal(marker)
		}
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}
	if got := c.git("rev-parse", "HEAD"); got != head {
		t.Fatal(got)
	}
	c.git("checkout", "-q", "--detach")
	if err := Check(t.Context(), c.root); err == nil {
		t.Fatal("detached HEAD")
	}
	if err := Check(t.Context(), t.TempDir()); err == nil {
		t.Fatal("not a working tree")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := Check(ctx, c.root); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestNoGitProgramsOrInheritedIndex(t *testing.T) {
	c := initRepo(t)
	for _, hook := range []string{"pre-commit", "reference-transaction", "post-index-change"} {
		path := c.write(".git/hooks/"+hook, "#!/bin/sh\ntouch ran-hook\nexit 1\n")
		if err := os.Chmod(path, 0755); err != nil {
			t.Fatal(err)
		}
	}
	c.git("config", "filter.custom.clean", "touch ran-filter; cat")
	c.write(".gitattributes", "*.md filter=custom\n")
	other := filepath.Join(c.dir, "other-index")
	t.Setenv("GIT_INDEX_FILE", other)
	t.Setenv("GIT_DIR", filepath.Join(c.dir, "missing"))
	c.commit(c.write("content/entry.md", "entry"))
	for _, file := range []string{"ran-hook", "ran-filter", "other-index"} {
		if _, err := os.Stat(filepath.Join(c.dir, file)); !errors.Is(err, os.ErrNotExist) {
			t.Fatal(file, err)
		}
	}
}
