package flatfile

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// SaveWithinLimit serializes the final count and save across processes.
// The lock lives outside the per-form directories, so it cannot look like
// a response or make a form appear to have submissions.
func (r *Submissions) SaveWithinLimit(ctx context.Context, s *content.Submission, since time.Time, limit int) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if s == nil || limit <= 0 || s.Fake || s.Spam() {
		return false, errors.New("skriveri: expected a real submission and a positive form limit")
	}
	if err := s.Check(); err != nil {
		return false, err
	}
	if err := os.MkdirAll(r.dir, 0700); err != nil {
		return false, err
	}
	path := filepath.Join(r.dir, "."+s.Form+".lock")
	unlock, err := lockForm(ctx, path)
	if err != nil {
		return false, fmt.Errorf("skriveri: cannot lock form %q for submission: %w", s.Form, err)
	}
	defer unlock()
	// Count reads every matching response. Stop at the limit and fail
	// closed on unreadable files instead of treating them as free places.
	refs, err := r.refs(storage.SubmissionQuery{Form: s.Form, Site: content.AllSites})
	if err != nil {
		return false, err
	}
	for _, x := range refs {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		sub, err := readSubmission(r.dir, r.refPath(x))
		if err != nil {
			return false, err
		}
		if !sub.Spam() && !sub.Fake && !sub.CreatedAt.Before(since) {
			limit--
			if limit == 0 {
				return false, nil
			}
		}
	}
	err = r.Save(ctx, s)
	return err == nil, err
}

func lockForm(ctx context.Context, path string) (func(), error) {
	wait, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	for {
		unlock, err := tryFormLock(path)
		if err != nil || unlock != nil {
			return unlock, err
		}
		select {
		case <-wait.Done():
			return nil, wait.Err()
		case <-time.After(10 * time.Millisecond):
		}
	}
}
