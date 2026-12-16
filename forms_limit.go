package skriveri

import (
	"context"
	"sync"
	"time"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// limitCountLifetime is how long a counted number of submissions is reused
// by the pages that show a form with an access limit.
const limitCountLifetime = 5 * time.Second

// limitCountMargin is how close to its limit a form must be, in
// submissions, for a POST to count them for real instead of trusting the
// cached number.
const limitCountMargin = 10

// limitCounts caches, for each form with an access limit, how many real,
// submitted submissions it has in the current limit period.
//
// Why this and not nothing: the limit is checked whenever a page shows the
// form and on every POST, and the flat-file driver answers a count by
// reading every submission file of the form. A page that is shown a
// hundred times a second would read them a hundred times a second.
//
// Why it is safe to be a little stale: the cache lives on the CMS, for
// [limitCountLifetime], and is dropped as soon as the service layer changes
// the form's submissions (limitCountingRepo wraps the repository, so a save,
// delete, mark, prune, or clearing of fakes all do it). What it cannot see
// is another process writing the same store, which it is wrong about for
// at most the lifetime. A page showing "closed" or "open" a few seconds
// late is harmless. This is only a preflight check. The final admission
// count never uses this cache, even when far below the limit.
//
// A count that was started before an invalidation does not store its
// result, so a write that lands while it counts is never hidden.
type limitCounts struct {
	mu      sync.Mutex
	entries map[string]*limitEntry
}

// limitEntry is the cached count of one form.
type limitEntry struct {
	// Used only with custom repositories lacking atomic admissions.
	admit sync.Mutex
	// gen is bumped by every invalidation.
	gen uint64
	// valid says n is a count made for since, at counted.
	valid   bool
	n       int
	since   time.Time
	counted time.Time
}

// invalidate drops form's cached count.
func (l *limitCounts) invalidate(form string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	e := l.entry(form)
	e.gen++
	e.valid = false
}

// reset drops every count.
func (l *limitCounts) reset() {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, e := range l.entries {
		e.gen++
		e.valid = false
	}
}

// entry returns form's entry, making it. The caller holds mu.
func (l *limitCounts) entry(form string) *limitEntry {
	if l.entries == nil {
		l.entries = map[string]*limitEntry{}
	}
	e := l.entries[form]
	if e == nil {
		e = &limitEntry{}
		l.entries[form] = e
	}

	return e
}

// realSubmissions counts form's real, submitted submissions since a time.
// With strict, a cached number is used only when it is more than
// [limitCountMargin] below limit; otherwise (and with no fresh number) it
// counts for real and caches the result.
func (c *CMS) realSubmissions(ctx context.Context, form string, since time.Time, limit int, strict bool) (int, error) {
	now := clockNow(ctx)
	l := &c.forms.limits
	l.mu.Lock()
	e := l.entry(form)
	if e.valid && e.since.Equal(since) && now.Sub(e.counted) < limitCountLifetime && now.Sub(e.counted) >= 0 &&
		(!strict || e.n < limit-limitCountMargin) {
		n := e.n
		l.mu.Unlock()

		return n, nil
	}
	gen := e.gen
	l.mu.Unlock()

	repo, err := c.SubmissionStore()
	if err != nil {
		return 0, err
	}
	real := false
	n, err := repo.Count(ctx, storage.SubmissionQuery{
		Form:   form,
		Site:   content.AllSites,
		Status: content.SubmissionSubmitted,
		Fake:   &real,
		Since:  since,
	})
	if err != nil {
		return 0, err
	}
	l.mu.Lock()
	if e := l.entry(form); e.gen == gen {
		e.valid, e.n, e.since, e.counted = true, n, since, now
	}
	l.mu.Unlock()

	return n, nil
}

// saveSubmission is the only admission point for new, real responses.
// Keep validation, uploads and external delivery outside the lock.
func (c *CMS) saveSubmission(ctx context.Context, form *content.Form, s *content.Submission, now time.Time) error {
	repo, err := c.SubmissionStore()
	if err != nil {
		return err
	}
	if form.Access == nil || form.Access.Limit <= 0 {
		return repo.Save(ctx, s)
	}
	since := limitPeriodStart(now, form.Access.LimitPeriod)
	limit := form.Access.Limit
	if limited, ok := repo.(storage.LimitedSubmissionRepository); ok {
		saved, err := limited.SaveWithinLimit(ctx, s, since, limit)
		if err != nil || saved {
			return err
		}
		return formFull(form)
	}
	// Legacy custom repositories can coordinate callers of this CMS only.
	l := &c.forms.limits
	l.mu.Lock()
	entry := l.entry(s.Form)
	l.mu.Unlock()
	entry.admit.Lock()
	defer entry.admit.Unlock()
	real := false
	n, err := repo.Count(ctx, storage.SubmissionQuery{Form: s.Form, Site: content.AllSites, Status: content.SubmissionSubmitted, Fake: &real, Since: since})
	if err != nil {
		return err
	}
	if n >= limit {
		l.invalidate(s.Form)
		return formFull(form)
	}
	return repo.Save(ctx, s)
}

func formFull(form *content.Form) *FormRestrictedError {
	return &FormRestrictedError{Form: form.Handle, Restriction: CodeFormLimitReached, Text: cmpOr(form.Access.ClosedMessage, "This form is no longer taking submissions.")}
}

// Preserve the optional cross-process admission capability when wrapping
// repositories, including the invalidation on a capacity refusal.
type limitedRepo struct {
	limitCountingRepo
	limited storage.LimitedSubmissionRepository
}

func (r limitedRepo) SaveWithinLimit(ctx context.Context, s *content.Submission, since time.Time, limit int) (bool, error) {
	saved, err := r.limited.SaveWithinLimit(ctx, s, since, limit)
	if s != nil {
		r.limits.invalidate(s.Form)
	}
	return saved, err
}

// limitCountingRepo is the submission repository the service layer uses: it
// forgets a form's cached count whenever the form's submissions change.
type limitCountingRepo struct {
	storage.SubmissionRepository
	limits *limitCounts
}

func (r limitCountingRepo) Save(ctx context.Context, s *content.Submission) error {
	err := r.SubmissionRepository.Save(ctx, s)
	r.limits.invalidate(s.Form)

	return err
}

func (r limitCountingRepo) Delete(ctx context.Context, form, id string) error {
	err := r.SubmissionRepository.Delete(ctx, form, id)
	r.limits.invalidate(form)

	return err
}

func (r limitCountingRepo) DeleteWhere(ctx context.Context, q storage.SubmissionQuery) (int, error) {
	n, err := r.SubmissionRepository.DeleteWhere(ctx, q)
	r.limits.invalidate(q.Form)

	return n, err
}

// CheckSubmissions forwards to the repository when it is a
// [storage.SubmissionChecker], so that wrapping it does not hide the
// check from skriveri:doctor; one that is not has nothing to report.
func (r limitCountingRepo) CheckSubmissions(ctx context.Context) ([]storage.SubmissionProblem, error) {
	if checker, ok := r.SubmissionRepository.(storage.SubmissionChecker); ok {
		return checker.CheckSubmissions(ctx)
	}

	return nil, nil
}
