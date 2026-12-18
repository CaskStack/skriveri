package skriveri

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"math/rand/v2"
	"slices"
	"sync"
	"time"

	"go.laravel.com/config"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// The limits of a page of submissions.
const (
	defaultSubmissionsLimit = 25
	maxSubmissionsLimit     = 100
)

// SubmissionFilter selects the submissions [CMS.Submissions] lists.
type SubmissionFilter struct {
	// Status is [content.SubmissionSubmitted] or [content.SubmissionSpam].
	// Empty means submitted: spam is listed only when asked for.
	Status string
	// Fake selects fake submissions when true and real ones when false;
	// nil selects both.
	Fake *bool
	// AllSites lists the submissions of every site, not only those of the
	// site the context works in.
	AllSites bool
	// Limit is the most submissions listed: 25 when 0, and at most 100.
	Limit int
	// Offset is how many of the newest submissions are skipped.
	Offset int
}

// submissionStatus returns the status a filter or export selects: submitted
// when empty.
func submissionStatus(status string) (string, error) {
	switch status {
	case "", content.SubmissionSubmitted:
		return content.SubmissionSubmitted, nil
	case content.SubmissionSpam:
		return status, nil
	}

	return "", fmt.Errorf("skriveri: status %q is invalid: use %q or %q", status, content.SubmissionSubmitted, content.SubmissionSpam)
}

// submissionSite returns the storage form of the site a call on submissions
// works in.
func (c *CMS) submissionSite(ctx context.Context, all bool) (string, error) {
	if all {
		return c.scopeSite(ctx, content.AllSites)
	}

	return c.scopeSite(ctx, "")
}

// Submissions returns a page of a form's submissions, newest first, and how
// many there are in all. They are those of the site ctx works in, or of
// every site with [SubmissionFilter.AllSites]. An unknown form is an error
// matching [storage.ErrNotFound]. An actor in ctx needs view on the form's
// submissions.
func (c *CMS) Submissions(ctx context.Context, form string, f SubmissionFilter) ([]*content.Submission, int, error) {
	if err := c.allowSubmissions(ctx, content.ActionView, form); err != nil {
		return nil, 0, err
	}
	if _, err := c.findForm(ctx, form); err != nil {
		return nil, 0, err
	}
	status, err := submissionStatus(f.Status)
	if err != nil {
		return nil, 0, err
	}
	site, err := c.submissionSite(ctx, f.AllSites)
	if err != nil {
		return nil, 0, err
	}
	repo, err := c.SubmissionStore()
	if err != nil {
		return nil, 0, err
	}
	q := storage.SubmissionQuery{Form: form, Site: site, Status: status, Fake: f.Fake}
	total, err := repo.Count(ctx, q)
	if err != nil {
		return nil, 0, err
	}
	q.Limit, q.Offset = f.Limit, max(f.Offset, 0)
	if q.Limit <= 0 {
		q.Limit = defaultSubmissionsLimit
	}
	q.Limit = min(q.Limit, maxSubmissionsLimit)
	list, err := repo.List(ctx, q)
	if err != nil {
		return nil, 0, err
	}

	return list, total, nil
}

// Submission returns one submission of a form, whatever its status. An
// unknown form or submission is an error matching [storage.ErrNotFound],
// and so is one in a site the context may not work in. An actor in ctx
// needs view on the form's submissions.
func (c *CMS) Submission(ctx context.Context, form, id string) (*content.Submission, error) {
	if err := c.allowSubmissions(ctx, content.ActionView, form); err != nil {
		return nil, err
	}

	return c.findSubmission(ctx, form, id)
}

// findSubmission returns a submission of a form that the context may work
// with, with no authorization of the action.
func (c *CMS) findSubmission(ctx context.Context, form, id string) (*content.Submission, error) {
	repo, err := c.SubmissionStore()
	if err != nil {
		return nil, err
	}
	if !content.ValidID(id) {
		return nil, &storage.NotFoundError{Kind: content.KindSubmission, Key: id}
	}
	sub, err := repo.Find(ctx, form, id)
	if err != nil {
		return nil, err
	}
	if err := c.checkSite(ctx, sub.Site); err != nil {
		return nil, err
	}

	return sub, nil
}

// DeleteSubmission deletes a submission and the files uploaded with it
// that are still kept, not the assets a stored upload became. An unknown
// submission is an error matching [storage.ErrNotFound]. An actor in ctx
// needs delete on the form's submissions.
func (c *CMS) DeleteSubmission(ctx context.Context, form, id string) error {
	if err := c.allowSubmissions(ctx, content.ActionDelete, form); err != nil {
		return err
	}
	sub, err := c.findSubmission(ctx, form, id)
	if err != nil {
		return err
	}
	repo, err := c.SubmissionStore()
	if err != nil {
		return err
	}
	if err := repo.Delete(ctx, form, id); err != nil {
		return err
	}
	c.discardUploads(ctx, sub)

	return nil
}

// MarkSubmission marks a submission as spam, or as not spam, and returns it
// as it is stored. Marking a spam submission as not spam finalizes it as
// SubmitForm would if it was never finalized (its connections are
// dispatched and the listeners run, once); one that was flagged after it
// was finalized only has its flag cleared. Spam triggers nothing. Marking
// a submission as what it already is changes nothing. The submission is
// claimed, and read again, before it is changed, as a delivery claims it,
// so a change never undoes a delivery's record of what it sent: one that is
// being delivered by another call is refused with a *FormDeliveryError,
// and can be marked once that call is done. An actor in ctx needs edit on
// the form's submissions.
func (c *CMS) MarkSubmission(ctx context.Context, form, id string, spam bool) (*content.Submission, error) {
	if err := c.allowSubmissions(ctx, content.ActionEdit, form); err != nil {
		return nil, err
	}
	sub, err := c.findSubmission(ctx, form, id)
	if err != nil {
		return nil, err
	}
	if sub.Spam() == spam {
		return sub, nil
	}
	unlock, err := c.lockSubmission(ctx, sub.Form, sub.ID)
	if err != nil {
		return nil, err
	}
	release := sync.OnceFunc(unlock)
	defer release()
	repo, err := c.SubmissionStore()
	if err != nil {
		return nil, err
	}
	if sub, err = repo.Find(ctx, sub.Form, sub.ID); err != nil {
		return nil, err
	}
	if sub.Spam() == spam {
		return sub, nil
	}
	if spam {
		sub.Status = content.SubmissionSpam
	} else {
		sub.Status = content.SubmissionSubmitted
	}
	if err := repo.Save(ctx, sub); err != nil {
		return nil, err
	}
	if spam || sub.FinalizedAt != nil {
		return sub, nil
	}
	def, err := c.findForm(ctx, form)
	if err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			// The form is gone, so there is nothing to dispatch to.
			return sub, nil
		}
		return nil, err
	}
	// A failed dispatch is recorded, and RedeliverSubmission tries again;
	// the submission is marked as not spam all the same.
	sctx := c.siteContext(ctx, sub.Site)
	if err := c.deliverClaimed(sctx, def, sub); err == nil {
		release()
		c.runListeners(sctx, def, sub)
	}

	return sub, nil
}

// RedeliverSubmission dispatches a stored submission's connections again
// and returns it as it is stored. It is for a submission whose dispatch
// failed, which SubmitForm keeps without a finalized time: the connections
// that were not dispatched are, and when every one is, the submission is
// finalized and the listeners run. A connection already dispatched is not
// dispatched again, and the submission is claimed while it is delivered (as
// SubmitForm claims it for its first dispatch, and MarkSubmission while it
// changes it), so two calls never both send a connection. A submission that
// is spam, already finalized, or being delivered by another call is refused
// with a *FormDeliveryError; the last can be redelivered once that call is
// done. A connection still failing returns one too, the submission keeps
// what was dispatched, and a later call sends only the rest. An actor in
// ctx needs edit on the form's submissions.
func (c *CMS) RedeliverSubmission(ctx context.Context, form, id string) (*content.Submission, error) {
	if err := c.allowSubmissions(ctx, content.ActionEdit, form); err != nil {
		return nil, err
	}
	sub, err := c.findSubmission(ctx, form, id)
	if err != nil {
		return nil, err
	}
	def, err := c.findForm(ctx, form)
	if err != nil {
		return nil, err
	}
	// finalizeSubmission claims the submission and reads it again, and
	// refuses one that is spam or finalized by then.
	if err := c.finalizeSubmission(c.siteContext(ctx, sub.Site), def, sub); err != nil {
		return nil, err
	}

	return sub, nil
}

// PruneResult is how many submissions, and files, a prune deleted.
type PruneResult struct {
	// Retention is how many submissions it deleted for being older than
	// their form's retention_days.
	Retention int `json:"retention"`
	// Spam is how many it deleted for being spam older than
	// [Config.FormsSpamDays].
	Spam int `json:"spam"`
	// Uploads is how many temporary files it deleted for being older than
	// a day.
	Uploads int `json:"uploads"`
}

// PruneSubmissions deletes the submissions that are due to go: those older
// than their form's retention_days, spam older than
// [Config.FormsSpamDays] (SKRIVERI_FORMS_SPAM_DAYS), in every site, and
// the temporary files of uploads that are older than a day, except those
// of a stored submission that is not finalized. An empty form
// prunes every form. The application runs it daily. An actor in ctx needs
// delete on the submissions of each form pruned.
func (c *CMS) PruneSubmissions(ctx context.Context, form string) (PruneResult, error) {
	forms, err := c.pruneForms(ctx, form)
	if err != nil {
		return PruneResult{}, err
	}
	for _, f := range forms {
		if err := c.allowSubmissions(ctx, content.ActionDelete, f.Handle); err != nil {
			return PruneResult{}, err
		}
	}
	site, err := c.scopeSite(ctx, content.AllSites)
	if err != nil {
		return PruneResult{}, err
	}

	res, err := c.prune(ctx, forms, site)
	if err != nil || form != "" {
		return res, err
	}

	return c.pruneOrphanUploads(ctx, forms, res)
}

// pruneOrphanUploads adds to res the files it deleted for forms that no
// longer exist: the temporary files of a form deleted by its file being
// removed, or by an earlier version, older than a day. live is every form
// that does exist.
func (c *CMS) pruneOrphanUploads(ctx context.Context, live []*content.Form, res PruneResult) (PruneResult, error) {
	handles := make([]string, len(live))
	for i, f := range live {
		handles[i] = f.Handle
	}
	n, err := c.forms.uploads.expireOrphans(ctx, handles, clockNow(ctx).Add(-uploadsKeepTime))
	res.Uploads += n

	return res, err
}

// pruneForms returns the forms a prune is about.
func (c *CMS) pruneForms(ctx context.Context, form string) ([]*content.Form, error) {
	if form != "" {
		f, err := c.findForm(ctx, form)
		if err != nil {
			return nil, err
		}

		return []*content.Form{f}, nil
	}
	s, err := c.Store()
	if err != nil {
		return nil, err
	}

	return s.Forms().All(ctx)
}

// prune deletes what is due from forms' submissions in a site, in its
// storage form.
func (c *CMS) prune(ctx context.Context, forms []*content.Form, site string) (PruneResult, error) {
	var res PruneResult
	if len(forms) == 0 {
		return res, nil
	}
	repo, err := c.SubmissionStore()
	if err != nil {
		return res, err
	}
	now := clockNow(ctx)
	for _, f := range forms {
		if c.cfg.FormsSpamDays > 0 {
			n, err := repo.DeleteWhere(ctx, storage.SubmissionQuery{Form: f.Handle, Site: site, Status: content.SubmissionSpam, Before: now.AddDate(0, 0, -c.cfg.FormsSpamDays)})
			res.Spam += n
			if err != nil {
				return res, err
			}
		}
		if f.RetentionDays > 0 {
			n, err := repo.DeleteWhere(ctx, storage.SubmissionQuery{Form: f.Handle, Site: site, Before: now.AddDate(0, 0, -f.RetentionDays)})
			res.Retention += n
			if err != nil {
				return res, err
			}
		}
		// The files of a submission that is not finalized are kept
		// whatever their age: a redelivery moves those that say store:
		// true into the assets, and hands the others to the connections.
		keep, err := unfinalizedIDs(ctx, repo, f.Handle)
		if err != nil {
			return res, err
		}
		n, err := c.forms.uploads.expire(ctx, f.Handle, now.Add(-uploadsKeepTime), keep)
		res.Uploads += n
		if err != nil {
			return res, err
		}
	}

	return res, nil
}

// unfinalizedIDs returns the IDs of a form's stored submissions, in every
// site, that are not finalized.
func unfinalizedIDs(ctx context.Context, repo storage.SubmissionRepository, form string) (map[string]bool, error) {
	list, err := repo.List(ctx, storage.SubmissionQuery{Form: form, Site: content.AllSites, Unfinalized: true})
	if err != nil {
		return nil, err
	}
	keep := make(map[string]bool, len(list))
	for _, s := range list {
		keep[s.ID] = true
	}

	return keep, nil
}

// pruneSubmissionsJob is the scheduled job that prunes every form's
// submissions each day. It is no one's call, so it asks no permission.
type pruneSubmissionsJob struct{}

// JobName names the job in the queue, whatever the type is called.
func (pruneSubmissionsJob) JobName() string { return "skriveri.prune-submissions" }

// Handle prunes every form's submissions.
func (pruneSubmissionsJob) Handle(ctx context.Context) error {
	c := From(ctx)
	s, err := c.Store()
	if err != nil {
		return err
	}
	forms, err := s.Forms().All(ctx)
	if err != nil {
		return err
	}
	res, err := c.prune(ctx, forms, content.AllSites)
	if err != nil {
		return err
	}
	_, err = c.pruneOrphanUploads(ctx, forms, res)

	return err
}

// --- fake submissions ---

// FakeSubmissionsError reports a call that makes or deletes fake
// submissions outside the local environment, where it is refused so that
// production data is never replaced by made-up data. Its code is
// "fake_submissions_local_only".
type FakeSubmissionsError struct {
	// Environment is the environment the application runs in.
	Environment string
}

// Code returns "fake_submissions_local_only".
func (e *FakeSubmissionsError) Code() string { return "fake_submissions_local_only" }

// Message says what to do, without the "skriveri:" prefix.
func (e *FakeSubmissionsError) Message() string {
	return fmt.Sprintf("fake submissions are for trying out a form on a developer's machine, and this application runs in the %q environment, not %q: submit the form instead, or run this where APP_ENV is local", e.Environment, config.Local)
}

// Details names the environment.
func (e *FakeSubmissionsError) Details() map[string]any {
	return map[string]any{"environment": e.Environment}
}

// Error implements error.
func (e *FakeSubmissionsError) Error() string { return "skriveri: " + e.Message() }

// requireLocal returns a *FakeSubmissionsError unless the application runs
// in the local environment.
func requireLocal(ctx context.Context) (err error) {
	env := "unknown"
	defer func() {
		if recover() != nil {
			err = &FakeSubmissionsError{Environment: env}
		}
	}()
	if e := config.From(ctx).App.Env; e == config.Local {
		return nil
	} else {
		env = string(e)
	}

	return &FakeSubmissionsError{Environment: env}
}

// GenerateSubmission makes a submission of made-up values to a form, for
// trying out its connections and the pages that show submissions, and
// returns it. Each field gets a plausible value from its type
// ([content.FormFieldType.Fake]); a field whose conditions are not met gets
// none, so the values pass the form's validation. The same clock gives the
// same values. The submission is marked fake, is not subject to the
// form's restrictions, and is stored when the form stores. With workflows
// its connections are dispatched and the listeners run, as for a real one;
// without, nothing is sent. It fails with a *FakeSubmissionsError unless
// the application runs in the local environment. An actor in ctx needs
// edit on the form's submissions.
func (c *CMS) GenerateSubmission(ctx context.Context, form string, workflows bool) (*content.Submission, error) {
	if err := c.allowSubmissions(ctx, content.ActionEdit, form); err != nil {
		return nil, err
	}
	if err := requireLocal(ctx); err != nil {
		return nil, err
	}
	def, err := c.findForm(ctx, form)
	if err != nil {
		return nil, err
	}
	site, err := c.scopeSite(ctx, "")
	if err != nil {
		return nil, err
	}
	now := clockNow(ctx)
	h := fnv.New64a()
	_, _ = h.Write([]byte(form))
	r := rand.New(rand.NewPCG(uint64(now.UnixNano()), h.Sum64()))
	data, err := c.fakeData(def, r)
	if err != nil {
		return nil, err
	}
	sub := &content.Submission{
		ID:        newSubmissionID(now),
		Form:      form,
		Site:      site,
		Status:    content.SubmissionSubmitted,
		Fake:      true,
		CreatedAt: now.UTC().Truncate(time.Second),
		Data:      data,
	}
	if def.Stores() {
		repo, err := c.SubmissionStore()
		if err != nil {
			return nil, err
		}
		if err := repo.Save(ctx, sub); err != nil {
			return nil, err
		}
	}
	if workflows {
		c.finalizeSubmission(ctx, def, sub)
	}

	return sub.Clone(), nil
}

// fakeData returns made-up values for a form's fields that apply, which the
// form validates.
func (c *CMS) fakeData(form *content.Form, r *rand.Rand) (map[string]any, error) {
	data := map[string]any{}
	for _, ff := range form.InputFields(c.forms.types) {
		// A field applies by the values of the fields above it, which
		// are all there are so far.
		if !slices.ContainsFunc(form.Visible(c.forms.types, data), func(v content.FormField) bool { return v.Handle == ff.Handle }) {
			continue
		}
		ft, ok := c.forms.types.Get(ff.Type)
		if !ok {
			continue
		}
		if v := ft.Fake(ff.Field, r); v != nil {
			data[ff.Handle] = v
		}
	}
	clean, err := form.Validate(c.forms.types, data)
	if err != nil {
		return nil, fmt.Errorf("skriveri: the made-up values for form %q are not valid for it (%w): fix the form, or the field type that made them", form.Handle, err)
	}

	return clean, nil
}

// DeleteFakeSubmissions deletes the fake submissions of a form, in the site
// the context works in, and returns how many it deleted. It fails with a
// *FakeSubmissionsError unless the application runs in the local
// environment. An actor in ctx needs delete on the form's submissions.
func (c *CMS) DeleteFakeSubmissions(ctx context.Context, form string) (int, error) {
	if err := c.allowSubmissions(ctx, content.ActionDelete, form); err != nil {
		return 0, err
	}
	if err := requireLocal(ctx); err != nil {
		return 0, err
	}
	if _, err := c.findForm(ctx, form); err != nil {
		return 0, err
	}
	site, err := c.scopeSite(ctx, "")
	if err != nil {
		return 0, err
	}
	repo, err := c.SubmissionStore()
	if err != nil {
		return 0, err
	}
	fake := true

	return repo.DeleteWhere(ctx, storage.SubmissionQuery{Form: form, Site: site, Fake: &fake})
}
