package storage

import (
	"context"
	"fmt"
	"time"

	"github.com/caskstack/skriveri/content"
)

// FormRepository reads and writes form definitions, which are
// configuration, as global set definitions are: always files, whatever
// driver stores the content.
//
// Methods return copies: changing a returned form does not change the
// store until it is passed to Save. All methods are safe for concurrent
// use.
type FormRepository interface {
	// All returns every form, sorted by handle.
	All(ctx context.Context) ([]*content.Form, error)
	// Find returns the form with the given handle, or a *NotFoundError
	// with Kind content.KindForm.
	Find(ctx context.Context, handle string) (*content.Form, error)
	// Save creates or replaces a form definition. An invalid definition
	// returns a *content.ConfigError.
	Save(ctx context.Context, f *content.Form) error
	// Delete removes a form definition, or returns a *NotFoundError with
	// Kind content.KindForm when there is none. Its submissions are not
	// touched: they are runtime data, which the submission repository
	// owns.
	Delete(ctx context.Context, handle string) error
}

// SubmissionRepository stores what visitors sent to forms. Submissions are
// runtime data, not content, so a driver may keep them apart from the
// content: the flat-file driver writes them outside the content directory
// (see flatfile.NewSubmissions), and the database driver keeps them in a
// table (see database.NewSubmissions).
//
// A submission's ID is a ULID, so IDs sort in the order submissions were
// made, and IDs are unique across forms. Methods return copies. All
// methods are safe for concurrent use.
type SubmissionRepository interface {
	// Save creates a submission, or replaces the one with its ID. It
	// assigns an ID (a ULID) when s.ID is empty, sets CreatedAt to now when
	// it is zero, and sets an empty Status to content.SubmissionSubmitted,
	// all written back to s; times are stored in UTC, truncated to the
	// second. s.Data is stored in plain form (content.PlainData). A
	// submission whose ID is already stored replaces the stored one, which
	// is how its status changes and its FinalizedAt is set; its Dispatched
	// list is stored and replaced the same way. An invalid
	// submission is an error (content.Submission.Check).
	Save(ctx context.Context, s *content.Submission) error
	// Find returns the submission with the given ID in a form, in any
	// site, or a *NotFoundError with Kind content.KindSubmission.
	Find(ctx context.Context, form, id string) (*content.Submission, error)
	// List returns the submissions q selects, newest (highest ID) first,
	// skipping q.Offset of them and returning at most q.Limit (all when
	// Limit is 0). A query that selects none has none, not an error. An
	// empty q.Form selects the submissions of every form.
	List(ctx context.Context, q SubmissionQuery) ([]*content.Submission, error)
	// Count returns how many submissions q selects, ignoring its Limit and
	// Offset.
	Count(ctx context.Context, q SubmissionQuery) (int, error)
	// Delete removes a submission, or returns a *NotFoundError with Kind
	// content.KindSubmission when there is none.
	Delete(ctx context.Context, form, id string) error
	// DeleteWhere deletes the submissions q selects, ignoring its Limit and
	// Offset, and returns how many it deleted. It refuses a query without
	// a Form, so that one mistake cannot empty every form.
	DeleteWhere(ctx context.Context, q SubmissionQuery) (int, error)
	// Forms returns the handles of the forms that have submissions in any
	// site, sorted.
	Forms(ctx context.Context) ([]string, error)
}

// LimitedSubmissionRepository is an optional admission check for forms with
// a positive access limit. Implementations serialize competing admissions to
// the same form across all writers sharing a store, including the first one.
// SaveWithinLimit counts real submitted responses across sites since the
// inclusive period start (zero for all time). It returns false, nil without
// saving when full. Otherwise it saves a new real response as Save does.
// Use ordinary Save for moderation, imports, fake responses and finalization.
type LimitedSubmissionRepository interface {
	SaveWithinLimit(ctx context.Context, s *content.Submission, since time.Time, limit int) (bool, error)
}

// SubmissionQuery selects submissions.
type SubmissionQuery struct {
	// Form is the handle of the form whose submissions to select. It may
	// be empty for List and Count (every form), but not for DeleteWhere.
	Form string
	// Site is "" for the default site, a site's handle, or
	// content.AllSites for every site.
	Site string
	// Status is content.SubmissionSubmitted or content.SubmissionSpam, or
	// "" for any.
	Status string
	// Fake selects fake submissions when true and real ones when false; nil
	// selects both.
	Fake *bool
	// Since selects submissions created at or after it; zero for no lower
	// bound.
	Since time.Time
	// Before selects submissions created before it; zero for no upper
	// bound.
	Before time.Time
	// BeforeID selects submissions whose ID sorts before it, the order
	// List returns them in (newest ID first): a cursor that pages without
	// an offset, so a submission saved or deleted between two pages does
	// not repeat or hide another. Empty for no bound.
	BeforeID string
	// Unfinalized selects only the submissions whose FinalizedAt is nil:
	// those whose connections have not all been dispatched.
	Unfinalized bool
	// Limit is the most submissions List returns; 0 returns them all.
	Limit int
	// Offset is how many of the newest List skips.
	Offset int
}

// Check reports a query that cannot select anything because of what it
// names: a form that is not a handle, a site that is neither "", a site
// handle, nor content.AllSites, or a status that is neither of the two. It
// is what drivers check before they build a path or a statement from the
// query, so a form or site is never used before it is known to be safe.
func (q SubmissionQuery) Check() error {
	if q.Form != "" && !content.ValidHandle(q.Form) {
		return fmt.Errorf("skriveri: submission query: form handle %q is invalid: %s", q.Form, content.HandleRule)
	}
	if q.Site != "" && q.Site != content.AllSites && !content.ValidSiteHandle(q.Site) {
		return fmt.Errorf("skriveri: submission query: site %q is invalid: use a site handle, %q for every site, or an empty site for the default site", q.Site, content.AllSites)
	}
	switch q.Status {
	case "", content.SubmissionSubmitted, content.SubmissionSpam:
	default:
		return fmt.Errorf("skriveri: submission query: status %q is invalid: use %q, %q, or leave it empty for any", q.Status, content.SubmissionSubmitted, content.SubmissionSpam)
	}

	return nil
}

// Matches reports whether a submission is one q selects, ignoring Limit
// and Offset: the semantics every driver implements, for drivers that
// filter in Go and for tests that compare a driver with them. A submission
// with an empty status counts as submitted.
func (q SubmissionQuery) Matches(s *content.Submission) bool {
	if q.Form != "" && s.Form != q.Form {
		return false
	}
	if q.Site != content.AllSites && s.Site != q.Site {
		return false
	}
	if q.Status != "" {
		status := s.Status
		if status == "" {
			status = content.SubmissionSubmitted
		}
		if status != q.Status {
			return false
		}
	}
	if q.Fake != nil && s.Fake != *q.Fake {
		return false
	}
	if !q.Since.IsZero() && s.CreatedAt.Before(q.Since) {
		return false
	}
	if !q.Before.IsZero() && !s.CreatedAt.Before(q.Before) {
		return false
	}
	if q.BeforeID != "" && s.ID >= q.BeforeID {
		return false
	}
	if q.Unfinalized && s.FinalizedAt != nil {
		return false
	}

	return true
}

// SubmissionProblem is a submission a [SubmissionChecker] could not read,
// or a place it cannot write submissions to.
type SubmissionProblem struct {
	// Path is the file, or a description of the row, with the problem.
	Path string
	// Err says what is wrong.
	Err error
	// Unwritable is set when submissions cannot be written there at all,
	// rather than one being unreadable.
	Unwritable bool
}

// SubmissionChecker is implemented by submission repositories that can
// report submissions they cannot read, and whether they can write, for
// skriveri:doctor.
type SubmissionChecker interface {
	// CheckSubmissions returns what is wrong with the stored submissions.
	// The error is for a check that could not run at all, such as a
	// database without the submissions table.
	CheckSubmissions(ctx context.Context) ([]SubmissionProblem, error)
}
