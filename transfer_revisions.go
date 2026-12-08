package skriveri

import (
	"context"
	"flag"
	"fmt"
	"path/filepath"

	"github.com/caskstack/skriveri/storage"
	"github.com/caskstack/skriveri/storage/flatfile"
)

// revisionTransfer is the --with-revisions and --revisions-path flags of
// skriveri:export and skriveri:import. Revisions are history, not content,
// so they move only when asked for, as flat files in a directory of their
// own: by default the revisions directory inside the exported content
// directory, which the flat-file store does not read.
type revisionTransfer struct {
	with bool
	path string
}

// defaultTransferDir is where export writes revisions, and import reads
// them, inside the content directory given.
const defaultTransferDir = "revisions"

func (t *revisionTransfer) flags(flags *flag.FlagSet, usage string) {
	flags.BoolVar(&t.with, "with-revisions", false, usage)
	flags.StringVar(&t.path, "revisions-path", "", "With --with-revisions: the directory of the revisions; "+defaultTransferDir+" inside the content directory unless set, relative to the application's base path")
}

// dir returns the directory revisions move to or from, or "" without
// --with-revisions. It refuses the directory the active revisions are
// kept in.
func (t *revisionTransfer) dir(c *CMS, contentDir string) (string, error) {
	if !t.with {
		if t.path != "" {
			return "", usageError("revisions-path", "skriveri: --revisions-path is used only with --with-revisions: add --with-revisions to move the revisions too")
		}
		return "", nil
	}
	dir := filepath.Join(contentDir, defaultTransferDir)
	if t.path != "" {
		var err error
		if dir, err = c.pathArgument(t.path); err != nil {
			return "", usageError("revisions-path", "%s", err.Error())
		}
	}
	if c.cfg.Revisions == nil && !c.usesDatabase() && samePath(dir, c.cfg.RevisionsPath) {
		return "", usageError("revisions-path", "skriveri: %s is where the active revisions are kept (SKRIVERI_REVISIONS_PATH): give another directory with --revisions-path", dir)
	}

	return dir, nil
}

// importFrom copies the revisions in dir into the active revision store,
// or, when write is false, only counts them, and returns how many there
// are.
func (t *revisionTransfer) importFrom(ctx context.Context, c *CMS, dir string, write bool) (int, error) {
	src := flatfile.NewRevisions(dir)
	if !write {
		subjects, err := src.Subjects(ctx)
		if err != nil {
			return 0, err
		}
		n := 0
		for _, s := range subjects {
			count, err := src.Count(ctx, s)
			if err != nil {
				return n, err
			}
			n += count
		}
		return n, nil
	}
	dst, err := c.RevisionStore()
	if err != nil {
		return 0, err
	}
	n, err := storage.CopyRevisions(ctx, dst, src)
	if err != nil {
		return n, fmt.Errorf("skriveri: importing the revisions from %s stopped after %d: %w", dir, n, err)
	}

	return n, nil
}
