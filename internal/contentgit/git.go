// Package contentgit records individual flat-file writes in a local Git checkout.
package contentgit

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unicode"
)

type repo struct {
	ctx      context.Context
	top, dir string
	env      []string
}

// Check reports whether root is in a Git checkout ready for content commits.
// It neither writes the index nor creates a repository.
func Check(ctx context.Context, root string) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	_, err := open(ctx, root)
	return err
}

func open(ctx context.Context, root string) (*repo, error) {
	if !filepath.IsAbs(root) {
		return nil, errors.New("Git requires an absolute content directory")
	}
	resolved, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, fmt.Errorf("check Git content directory: %w", err)
	}
	// Ignore inherited Git overrides, in particular a parent's index,
	// working tree, alternate object store, author or configuration.
	r := &repo{ctx: ctx, top: resolved}
	for _, v := range os.Environ() {
		if !strings.HasPrefix(strings.ToUpper(v), "GIT_") {
			r.env = append(r.env, v)
		}
	}
	r.env = append(r.env, "GIT_LITERAL_PATHSPECS=1", "GIT_OPTIONAL_LOCKS=0", "GIT_ALLOW_PROTOCOL=", "GIT_NO_LAZY_FETCH=1", "GIT_TERMINAL_PROMPT=0")
	info, err := r.run("", nil, "rev-parse", "--show-toplevel", "--absolute-git-dir")
	if err != nil {
		return nil, fmt.Errorf("Git content history needs Git on PATH and a local working tree: %w", err)
	}
	top, dir, ok := strings.Cut(info, "\n")
	if !ok || !filepath.IsAbs(top) || !filepath.IsAbs(dir) || strings.Contains(dir, "\n") {
		return nil, errors.New("cannot determine Git working tree")
	}
	r.top, r.dir = top, dir
	if branch, err := r.run("", nil, "symbolic-ref", "-q", "HEAD"); err != nil || !strings.HasPrefix(branch, "refs/heads/") {
		return nil, errors.New("check out a local Git branch before recording content changes")
	}
	for _, marker := range []string{"index.lock", "MERGE_HEAD", "CHERRY_PICK_HEAD", "REVERT_HEAD", "REBASE_HEAD", "rebase-apply", "rebase-merge", "sequencer", "BISECT_LOG"} {
		if _, err := os.Lstat(filepath.Join(dir, marker)); !errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("finish the current Git operation before recording content changes (%s)", marker)
		}
	}
	if _, err := r.run("", nil, "diff", "--cached", "--no-ext-diff", "--quiet", "--diff-filter=U"); err != nil {
		return nil, fmt.Errorf("check the Git index and resolve any conflicts: %w", err)
	}
	return r, nil
}

// Commit records only paths, the absolute file names just written or removed
// by one repository mutation. The caller holds the store's write lock.
func Commit(ctx context.Context, root string, paths []string, name, email string) error {
	if len(paths) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if invalid(name) || invalid(email) {
		return errors.New("set a Git author name and email without control characters or angle brackets")
	}
	r, err := open(ctx, root)
	if err != nil {
		return err
	}
	r.env = append(r.env, "GIT_AUTHOR_NAME="+name, "GIT_AUTHOR_EMAIL="+email, "GIT_COMMITTER_NAME=Skriveri", "GIT_COMMITTER_EMAIL=skriveri@localhost")

	// Hold Git's normal index lock. One temporary index starts at HEAD
	// and builds the commit. A second preserves the user's staging area,
	// applying the very same blob IDs to it before the branch advances.
	index := filepath.Join(r.dir, "index")
	lock := index + ".lock"
	f, err := os.OpenFile(lock, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0666)
	if err != nil {
		return fmt.Errorf("lock Git index: %w", err)
	}
	defer func() {
		if lock != "" {
			os.Remove(lock)
		}
	}()
	err = copyIndex(f, index)
	if err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(r.dir, "skriveri-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	isolated := filepath.Join(tmp, "index")
	head, err := r.run("", nil, "rev-parse", "--verify", "--quiet", "HEAD")
	if failedWithOne(err) {
		head = ""
	} else if err != nil {
		return err
	}
	base := head
	if base == "" {
		base = "--empty"
	}
	if _, err := r.run(isolated, nil, "read-tree", base); err != nil {
		return err
	}
	if st, err := os.Stat(lock); err != nil {
		return err
	} else if st.Size() == 0 {
		if _, err := r.run(lock, nil, "read-tree", "--empty"); err != nil {
			return err
		}
	}

	var files []string
	for _, path := range paths {
		file, err := r.file(root, path)
		if err != nil {
			return err
		}
		if _, err := r.run("", nil, "diff", "--cached", "--quiet", "--ita-visible-in-index", "--no-ext-diff", "--", file); err != nil {
			return fmt.Errorf("check staged changes to %q before recording content: %w", file, err)
		}
		if err := r.stage(file, isolated, lock); err != nil {
			return err
		}
		files = append(files, file)
	}
	if _, err := r.run(isolated, nil, "diff", "--cached", "--quiet", "--no-ext-diff"); !failedWithOne(err) {
		return err // unchanged, or Git could not compare the trees
	}
	tree, err := r.run(isolated, nil, "write-tree")
	if err != nil {
		return err
	}
	args := []string{"commit-tree", tree, "-m", "Skriveri: update " + strings.Join(files, ", ")}
	if head != "" {
		args = append(args, "-p", head)
	}
	commit, err := r.run(isolated, nil, args...)
	if err != nil {
		return err
	}
	// An empty old value requires an unborn branch. Otherwise refuse to
	// overwrite any commit made while the new tree was being prepared.
	if _, err := r.run("", nil, "update-ref", "-m", "Skriveri: update content", "HEAD", commit, head); err != nil {
		return err
	}
	if err := os.Rename(lock, index); err != nil {
		return fmt.Errorf("Git committed %s but could not refresh the index: %w", commit, err)
	}
	lock = "" // another writer may acquire it immediately
	return nil
}

func invalid(s string) bool {
	return strings.TrimSpace(s) == "" || strings.ContainsAny(s, "<>") || strings.IndexFunc(s, unicode.IsControl) >= 0
}

func copyIndex(dst *os.File, path string) error {
	src, err := os.Open(path)
	if err == nil {
		defer src.Close()
		_, err = io.Copy(dst, src)
	} else if errors.Is(err, fs.ErrNotExist) {
		err = nil
	}
	return errors.Join(err, dst.Close())
}

func (r *repo) file(root, path string) (string, error) {
	rel, err := filepath.Rel(root, path)
	if err != nil || rel == "." || !filepath.IsLocal(rel) || invalid(rel) {
		return "", errors.New("Git changes must be files inside the content directory")
	}
	resolved, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", err
	}
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		if strings.EqualFold(part, ".git") {
			return "", errors.New("cannot record Git metadata as content")
		}
		resolved = filepath.Join(resolved, part)
		st, err := os.Lstat(resolved)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		if err == nil && st.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("cannot record symbolic link %q", rel)
		}
	}
	file, err := filepath.Rel(r.top, resolved)
	if err != nil || !filepath.IsLocal(file) {
		return "", errors.New("Git path outside working tree")
	}
	return filepath.ToSlash(file), nil
}

// Hash the file directly. No clean filters, external diff programs, or
// pathspec expansion should run on behalf of an editor.
func (r *repo) stage(file string, indexes ...string) error {
	path := filepath.Join(r.top, file)
	st, err := os.Lstat(path)
	args := []string{"update-index", "--force-remove", "--", file}
	if err == nil {
		if !st.Mode().IsRegular() {
			return fmt.Errorf("Git content %q must be a regular file", file)
		}
		ignored, err := r.run("", nil, "ls-files", "--others", "--ignored", "--exclude-standard", "-z", "--", file)
		if err != nil {
			return err
		}
		if ignored != "" {
			return fmt.Errorf("Git ignores %q; review your ignore rules", file)
		}
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		defer f.Close()
		if got, err := f.Stat(); err != nil || !os.SameFile(st, got) {
			return fmt.Errorf("Git content %q changed while opening it", file)
		}
		blob, err := r.run("", f, "hash-object", "-w", "--no-filters", "--stdin")
		if err != nil {
			return err
		}
		mode := "100644"
		if st.Mode()&0100 != 0 {
			mode = "100755"
		}
		args = []string{"update-index", "--add", "--cacheinfo", mode, blob, file}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	for _, index := range indexes {
		if _, err := r.run(index, nil, args...); err != nil {
			return err
		}
	}
	return nil
}

func (r *repo) run(index string, stdin io.Reader, args ...string) (string, error) {
	opts := []string{"--no-replace-objects", "-c", "core.hooksPath=" + os.DevNull, "-c", "core.fsmonitor=false", "-c", "commit.gpgSign=false", "-c", "gc.auto=0"}
	cmd := exec.CommandContext(r.ctx, "git", append(opts, args...)...)
	cmd.Dir = r.top
	cmd.Env = r.env
	if index != "" {
		cmd.Env = append(cmd.Env, "GIT_INDEX_FILE="+index)
	}
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stdin = stdin
	if err := cmd.Run(); err != nil {
		if r.ctx.Err() != nil {
			return "", r.ctx.Err()
		}
		return "", fmt.Errorf("git %s: %w", args[0], err)
	}
	return strings.TrimSuffix(out.String(), "\n"), nil
}

func failedWithOne(err error) bool {
	var exit *exec.ExitError
	return errors.As(err, &exit) && exit.ExitCode() == 1
}
