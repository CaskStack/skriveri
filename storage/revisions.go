package storage

import (
	"context"
	"fmt"

	"github.com/caskstack/skriveri/content"
)

// RevisionRepository stores revisions: immutable snapshots of entries and
// global sets' values, taken when they change (see [content.Revision]).
// Revisions are history, not content, so a driver may keep them apart
// from the content: the flat-file driver writes them outside the content
// directory.
//
// Methods return copies. All methods are safe for concurrent use, and
// revisions added at the same moment are all kept.
type RevisionRepository interface {
	// Add stores a revision. It assigns an ID (a ULID, so revisions sort
	// in the order they were added) when r.ID is empty, and sets CreatedAt
	// to now when it is zero, both written back to r; times are stored in
	// UTC, truncated to the second. r.Data is stored in plain form
	// ([content.PlainData]). A revision whose ID is already stored is left
	// as it is: revisions never change. An invalid revision is an error
	// ([content.Revision.Check]).
	Add(ctx context.Context, r *content.Revision) error
	// Find returns the revision with the given ID, or a *NotFoundError
	// with Kind content.KindRevision.
	Find(ctx context.Context, id string) (*content.Revision, error)
	// List returns a subject's revisions, newest (highest ID) first,
	// skipping page.Offset of them and returning at most page.Limit (all
	// when Limit is 0). A subject without revisions has none, not an
	// error.
	List(ctx context.Context, subject content.RevisionSubject, page RevisionPage) ([]*content.Revision, error)
	// Count returns how many revisions a subject has.
	Count(ctx context.Context, subject content.RevisionSubject) (int, error)
	// Prune deletes a subject's revisions but the newest keep, and returns
	// how many it deleted. keep 0 deletes none.
	Prune(ctx context.Context, subject content.RevisionSubject, keep int) (int, error)
	// Deleted returns, for each entry of a collection whose newest
	// revision is a deletion ([content.RevisionDeleted]), that revision,
	// newest first.
	Deleted(ctx context.Context, collection string) ([]*content.Revision, error)
	// Subjects returns every subject that has revisions: entries sorted by
	// collection and ID, then global sets by handle.
	Subjects(ctx context.Context) ([]content.RevisionSubject, error)
}

// RevisionPage selects a page of a subject's revisions.
type RevisionPage struct {
	// Limit is the most revisions to return; 0 returns them all.
	Limit int
	// Offset is how many of the newest to skip.
	Offset int
}

// RevisionProblem is a revision a [RevisionChecker] could not read, or a
// place it cannot write revisions to.
type RevisionProblem struct {
	// Path is the file, or a description of the row, with the problem.
	Path string
	// Err says what is wrong.
	Err error
	// Unwritable is set when revisions cannot be written there at all,
	// rather than one being unreadable.
	Unwritable bool
}

// RevisionChecker is implemented by revision repositories that can report
// revisions they cannot read, and whether they can write, for
// skriveri:doctor.
type RevisionChecker interface {
	// CheckRevisions returns what is wrong with the stored revisions. The
	// error is for a check that could not run at all, such as a database
	// without the revisions table.
	CheckRevisions(ctx context.Context) ([]RevisionProblem, error)
}

// CopyRevisions copies every revision from src to dst, keeping their IDs,
// times, authors, and snapshots, and returns how many it copied. A
// revision dst already has is left as it is, so copying again adds only
// what is new. It stops at the first error.
func CopyRevisions(ctx context.Context, dst, src RevisionRepository) (int, error) {
	subjects, err := src.Subjects(ctx)
	if err != nil {
		return 0, fmt.Errorf("skriveri: copy: cannot list the subjects of the revisions: %w", err)
	}
	n := 0
	for _, subject := range subjects {
		// A page can come back short when a driver skips a revision it
		// cannot read, so page to the count, not to the first short page.
		// Revisions are listed newest first, so one added while copying
		// shifts the older ones to later offsets: count again at the end
		// and go on while the subject has grown. A revision seen twice
		// because of that shift is copied once.
		total, err := src.Count(ctx, subject)
		if err != nil {
			return n, fmt.Errorf("skriveri: copy: cannot count the revisions of %s: %w", subject, err)
		}
		seen := map[string]bool{}
		for offset := 0; ; offset += copyPage {
			if offset >= total {
				total, err = src.Count(ctx, subject)
				if err != nil {
					return n, fmt.Errorf("skriveri: copy: cannot count the revisions of %s: %w", subject, err)
				}
				if offset >= total {
					break
				}
			}
			page, err := src.List(ctx, subject, RevisionPage{Limit: copyPage, Offset: offset})
			if err != nil {
				return n, fmt.Errorf("skriveri: copy: cannot read the revisions of %s: %w", subject, err)
			}
			for _, r := range page {
				if seen[r.ID] {
					continue
				}
				seen[r.ID] = true
				if err := dst.Add(ctx, r); err != nil {
					return n, fmt.Errorf("skriveri: copy: cannot save revision %s of %s: %w", r.ID, subject, err)
				}
				n++
			}
		}
	}

	return n, nil
}
