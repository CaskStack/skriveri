package skriveri_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri"
	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// listener is an extension that records the submissions it is told of.
type listener struct {
	mu   sync.Mutex
	seen []*content.Submission
	err  error
}

func (*listener) ExtensionName() string { return "listener" }

func (l *listener) FormSubmitted(_ context.Context, _ *content.Form, s *content.Submission) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.seen = append(l.seen, s)

	return l.err
}

func (l *listener) count() int {
	l.mu.Lock()
	defer l.mu.Unlock()

	return len(l.seen)
}

func TestMarkingASubmissionAsNotSpamFinalizesItOnce(t *testing.T) {
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		l := &listener{}
		s := newFormSite(t, driver, formOptions{noContact: true, exts: []skriveri.Extension{l}})
		s.saveForm(t, "keeps", "fields:\n  - {handle: name, type: text}\nhoneypot_behavior: spam\nconnections:\n  fake:\n    - {id: conn1}\n")
		ctx := s.ctx()
		bot := named("maybe a person")
		bot.Honeypot = "x"
		_, err := s.cms.SubmitForm(ctx, "keeps", bot)
		spam := asError[*content.SpamError](t, err).Submission
		if spam == nil || len(s.fake.deliveries()) != 0 || l.count() != 0 {
			t.Fatalf("spam triggered something: %v, %d, %d", spam, len(s.fake.deliveries()), l.count())
		}

		// It was never finalized: marking it finalizes it, once.
		s.TravelTo(time.Date(2027, 5, 1, 12, 0, 0, 0, time.UTC))
		ctx = s.ctx()
		got, err := s.cms.MarkSubmission(ctx, "keeps", spam.ID, false)
		if err != nil {
			t.Fatal(err)
		}
		if got.Status != content.SubmissionSubmitted || got.FinalizedAt == nil || !got.FinalizedAt.Equal(time.Date(2027, 5, 1, 12, 0, 0, 0, time.UTC)) {
			t.Errorf("marked = %+v", got)
		}
		if len(s.fake.deliveries()) != 1 || l.count() != 1 {
			t.Fatalf("deliveries = %d, listener = %d, want one each", len(s.fake.deliveries()), l.count())
		}
		if d := s.fake.deliveries()[0]; d.Submission.ID != spam.ID {
			t.Errorf("delivered %s", d.Submission.ID)
		}
		if _, err := s.cms.MarkSubmission(ctx, "keeps", spam.ID, false); err != nil {
			t.Fatal(err)
		}
		if len(s.fake.deliveries()) != 1 || l.count() != 1 {
			t.Errorf("marking it again finalized it again: %d, %d", len(s.fake.deliveries()), l.count())
		}

		// Flagged after it was finalized: only the flag changes.
		s.TravelTo(time.Date(2027, 5, 2, 12, 0, 0, 0, time.UTC))
		ctx = s.ctx()
		flagged, err := s.cms.MarkSubmission(ctx, "keeps", spam.ID, true)
		if err != nil || flagged.Status != content.SubmissionSpam || flagged.FinalizedAt == nil {
			t.Fatalf("flagged = %+v, %v", flagged, err)
		}
		cleared, err := s.cms.MarkSubmission(ctx, "keeps", spam.ID, false)
		if err != nil || cleared.Status != content.SubmissionSubmitted {
			t.Fatalf("cleared = %+v, %v", cleared, err)
		}
		if !cleared.FinalizedAt.Equal(*got.FinalizedAt) {
			t.Errorf("FinalizedAt moved from %v to %v", got.FinalizedAt, cleared.FinalizedAt)
		}
		if len(s.fake.deliveries()) != 1 || l.count() != 1 {
			t.Errorf("clearing the flag finalized again: %d, %d", len(s.fake.deliveries()), l.count())
		}
		stored, _ := s.cms.Submission(ctx, "keeps", spam.ID)
		if stored.Status != content.SubmissionSubmitted {
			t.Errorf("stored status = %s", stored.Status)
		}

		if _, err := s.cms.MarkSubmission(ctx, "keeps", content.NewID(), true); !errors.Is(err, storage.ErrNotFound) {
			t.Errorf("an unknown submission: %v", err)
		}
		if _, err := s.cms.MarkSubmission(ctx, "keeps", "nope", true); !errors.Is(err, storage.ErrNotFound) {
			t.Errorf("a bad ID: %v", err)
		}
	})
}

func TestDeletingASubmissionAndListingThem(t *testing.T) {
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := newFormSite(t, driver, formOptions{})
		var ids []string
		for i := range 5 {
			s.TravelTo(time.Date(2027, 3, 10, 9, i, 0, 0, time.UTC))
			ids = append(ids, s.submit(t, validContact()).ID)
		}
		ctx := s.ctx()
		page, total, err := s.cms.Submissions(ctx, "contact", skriveri.SubmissionFilter{Limit: 2, Offset: 1})
		if err != nil || total != 5 || len(page) != 2 || page[0].ID != ids[3] || page[1].ID != ids[2] {
			t.Errorf("page = %v, total %d, %v: want newest first", page, total, err)
		}
		if all, _, _ := s.cms.Submissions(ctx, "contact", skriveri.SubmissionFilter{}); len(all) != 5 {
			t.Errorf("the default page holds %d", len(all))
		}
		if _, _, err := s.cms.Submissions(ctx, "contact", skriveri.SubmissionFilter{Status: "weird"}); err == nil {
			t.Error("a bad status was accepted")
		}
		if _, _, err := s.cms.Submissions(ctx, "nope", skriveri.SubmissionFilter{}); !errors.Is(err, storage.ErrNotFound) {
			t.Errorf("an unknown form: %v", err)
		}

		if err := s.cms.DeleteSubmission(ctx, "contact", ids[0]); err != nil {
			t.Fatal(err)
		}
		if _, err := s.cms.Submission(ctx, "contact", ids[0]); !errors.Is(err, storage.ErrNotFound) {
			t.Errorf("after deleting: %v", err)
		}
		if err := s.cms.DeleteSubmission(ctx, "contact", ids[0]); !errors.Is(err, storage.ErrNotFound) {
			t.Errorf("deleting twice: %v", err)
		}
		if got := s.listed(t, "contact", skriveri.SubmissionFilter{}); len(got) != 4 {
			t.Errorf("%d left", len(got))
		}
	})
}

// --- prune ---

func TestPruneDeletesWhatIsDue(t *testing.T) {
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := newFormSite(t, driver, formOptions{noContact: true, env: map[string]string{"SKRIVERI_FORMS_SPAM_DAYS": "7"}})
		s.saveForm(t, "kept", "honeypot_behavior: spam\nfields:\n  - {handle: name, type: text}\n")
		s.saveForm(t, "short", "retention_days: 30\nhoneypot_behavior: spam\nfields:\n  - {handle: name, type: text}\n")
		day := func(d int) time.Time { return time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC).AddDate(0, 0, d) }
		add := func(form string, d int, spam bool) {
			t.Helper()
			s.TravelTo(day(d))
			in := named("x")
			in.Honeypot = map[bool]string{true: "bot"}[spam]
			_, err := s.cms.SubmitForm(s.ctx(), form, in)
			if spam {
				asError[*content.SpamError](t, err)
			} else if err != nil {
				t.Fatal(err)
			}
		}
		// Today is day 100.
		for _, form := range []string{"kept", "short"} {
			add(form, 0, false)  // 100 days old
			add(form, 80, false) // 20 days old
			add(form, 99, false) // yesterday
			add(form, 10, true)  // old spam
			add(form, 97, true)  // spam, 3 days old
		}
		s.TravelTo(day(100))
		ctx := s.ctx()

		res, err := s.cms.PruneSubmissions(ctx, "short")
		if err != nil {
			t.Fatal(err)
		}
		if res.Retention != 1 || res.Spam != 1 || res.Uploads != 0 {
			t.Errorf("result = %+v, want 1 old submission (30 days), 1 old spam", res)
		}
		count := func(form, status string) int {
			n, err := s.repo(t).Count(ctx, storage.SubmissionQuery{Form: form, Site: content.AllSites, Status: status})
			if err != nil {
				t.Fatal(err)
			}
			return n
		}
		if got := []int{count("short", "submitted"), count("short", "spam"), count("kept", "submitted"), count("kept", "spam")}; !slices.Equal(got, []int{2, 1, 3, 2}) {
			t.Errorf("after pruning short: %v", got)
		}
		res, err = s.cms.PruneSubmissions(ctx, "")
		if err != nil || res.Retention != 0 || res.Spam != 1 {
			t.Errorf("every form: %+v, %v", res, err)
		}
		if got := []int{count("short", "submitted"), count("short", "spam"), count("kept", "submitted"), count("kept", "spam")}; !slices.Equal(got, []int{2, 1, 3, 1}) {
			t.Errorf("after pruning every form: %v", got)
		}
		if _, err := s.cms.PruneSubmissions(ctx, "nope"); !errors.Is(err, storage.ErrNotFound) {
			t.Errorf("an unknown form: %v", err)
		}
	})
}

func TestSpamIsKeptWhenTheSpamDaysAreZero(t *testing.T) {
	t.Parallel()
	s := newFormSite(t, nil, formOptions{noContact: true, env: map[string]string{"SKRIVERI_FORMS_SPAM_DAYS": "0"}})
	s.saveForm(t, "f", "honeypot_behavior: spam\nfields:\n  - {handle: name, type: text}\n")
	s.TravelTo(time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC))
	in := named("x")
	in.Honeypot = "bot"
	_, _ = s.cms.SubmitForm(s.ctx(), "f", in)
	s.TravelTo(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC))
	res, err := s.cms.PruneSubmissions(s.ctx(), "")
	if err != nil || res.Spam != 0 {
		t.Errorf("result = %+v, %v", res, err)
	}
	if got := s.listed(t, "f", skriveri.SubmissionFilter{Status: content.SubmissionSpam}); len(got) != 1 {
		t.Errorf("%d spam kept", len(got))
	}
}

func TestThePruneJobIsScheduledAndRuns(t *testing.T) {
	t.Parallel()
	s := newFormSite(t, nil, formOptions{noContact: true})
	s.saveForm(t, "short", "retention_days: 1\nfields:\n  - {handle: name, type: text}\n")
	s.TravelTo(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC))
	if _, err := s.cms.SubmitForm(s.ctx(), "short", named("x")); err != nil {
		t.Fatal(err)
	}
	s.TravelTo(time.Date(2027, 1, 10, 0, 0, 0, 0, time.UTC))
	s.Command("schedule:list").AssertSuccessful().AssertOutputContains("pruneSubmissionsJob")
	if err := skriveri.RunPruneJob(s.ctx()); err != nil {
		t.Fatal(err)
	}
	if got := s.listed(t, "short", skriveri.SubmissionFilter{}); len(got) != 0 {
		t.Errorf("%d submissions left", len(got))
	}
}

// --- fake submissions ---

func TestFakeSubmissionsPassTheFormsValidationAndRespectItsConditions(t *testing.T) {
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := newFormSite(t, driver, formOptions{})
		s.saveForm(t, "rich", `fields:
  - {handle: name, type: name, required: true}
  - {handle: email, type: email, required: true}
  - {handle: rating, type: rating, required: true}
  - {handle: when, type: date}
  - {handle: kind, type: radio, required: true, config: {options: [a, b, c]}}
  - handle: extra
    type: text
    required: true
    if: {rules: [{field: kind, is: equals, value: a}]}
  - {handle: toppings, type: checkboxes, config: {options: [x, y, z], min_items: 1}}
  - {handle: cv, type: upload}
  - {handle: ok, type: toggle}
`)
		form, _ := s.cms.Form(s.ctx(), "rich")
		types := s.cms.FormFieldTypes()
		seen := map[string]int{}
		for i := range 40 {
			s.TravelTo(time.Date(2027, 3, 10, 9, 0, i, 0, time.UTC))
			sub, err := s.cms.GenerateSubmission(s.ctx(), "rich", false)
			if err != nil {
				t.Fatal(err)
			}
			if !sub.Fake || sub.Status != content.SubmissionSubmitted || !content.ValidID(sub.ID) {
				t.Fatalf("submission = %+v", sub)
			}
			if _, err := form.Validate(types, sub.Data); err != nil {
				t.Fatalf("fake data %v: %v", sub.Data, err)
			}
			_, hasExtra := sub.Data["extra"]
			if (sub.Data["kind"] == "a") != hasExtra {
				t.Fatalf("extra = %v with kind %v: conditions are not respected", sub.Data["extra"], sub.Data["kind"])
			}
			seen[sub.Data["kind"].(string)]++
		}
		if len(seen) < 2 {
			t.Errorf("only %v kinds were made", seen)
		}
		if len(s.fake.deliveries()) != 0 {
			t.Error("fake submissions without workflows were delivered")
		}
		fakes := true
		if n, _ := s.repo(t).Count(s.ctx(), storage.SubmissionQuery{Form: "rich", Site: content.AllSites, Fake: &fakes}); n != 40 {
			t.Errorf("%d fake submissions stored", n)
		}
	})
}

func TestFakeSubmissionsAreDeterministicForAClock(t *testing.T) {
	t.Parallel()
	s := newFormSite(t, nil, formOptions{})
	s.Freeze()
	a, err := s.cms.GenerateSubmission(s.ctx(), "contact", false)
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.cms.GenerateSubmission(s.ctx(), "contact", false)
	if err != nil {
		t.Fatal(err)
	}
	if a.ID == b.ID || len(a.Data) == 0 {
		t.Fatalf("submissions = %+v, %+v", a, b)
	}
	for k, v := range a.Data {
		if got := b.Data[k]; got != v {
			t.Errorf("%s: %v, then %v", k, v, got)
		}
	}
}

func TestFakeSubmissionsWithWorkflowsRunTheConnections(t *testing.T) {
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		l := &listener{}
		s := newFormSite(t, driver, formOptions{exts: []skriveri.Extension{l}})
		sub, err := s.cms.GenerateSubmission(s.ctx(), "contact", true)
		if err != nil {
			t.Fatal(err)
		}
		if sub.FinalizedAt == nil || len(s.fake.deliveries()) != 1 || !s.fake.deliveries()[0].Submission.Fake || l.count() != 1 {
			t.Errorf("sub = %+v, deliveries = %d", sub, len(s.fake.deliveries()))
		}
		stored, err := s.cms.Submission(s.ctx(), "contact", sub.ID)
		if err != nil || stored.FinalizedAt == nil {
			t.Errorf("stored = %+v, %v", stored, err)
		}
	})
}

func TestFakeSubmissionsAreDeletedAloneAndOnlyLocally(t *testing.T) {
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := newFormSite(t, driver, formOptions{})
		real := s.submit(t, validContact())
		for range 3 {
			if _, err := s.cms.GenerateSubmission(s.ctx(), "contact", false); err != nil {
				t.Fatal(err)
			}
		}
		n, err := s.cms.DeleteFakeSubmissions(s.ctx(), "contact")
		if err != nil || n != 3 {
			t.Errorf("deleted %d, %v", n, err)
		}
		if got := s.listed(t, "contact", skriveri.SubmissionFilter{}); len(got) != 1 || got[0].ID != real.ID {
			t.Errorf("left = %v", got)
		}
		if _, err := s.cms.DeleteFakeSubmissions(s.ctx(), "nope"); !errors.Is(err, storage.ErrNotFound) {
			t.Errorf("an unknown form: %v", err)
		}
	})
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := newFormSite(t, driver, formOptions{with: []laraveltest.Option{laraveltest.Env(map[string]string{"APP_ENV": "production"})}})
		_, err := s.cms.GenerateSubmission(s.ctx(), "contact", false)
		ferr := asError[*skriveri.FakeSubmissionsError](t, err)
		if ferr.Environment != "production" || ferr.Code() != "fake_submissions_local_only" || !strings.Contains(ferr.Error(), "local") {
			t.Errorf("error = %+v", ferr)
		}
		_, err = s.cms.DeleteFakeSubmissions(s.ctx(), "contact")
		asError[*skriveri.FakeSubmissionsError](t, err)
		if got := s.listed(t, "contact", skriveri.SubmissionFilter{}); len(got) != 0 {
			t.Errorf("%d submissions made", len(got))
		}
	})
}

func TestAFakeSubmissionToAFormThatStoresNothingIsNotKept(t *testing.T) {
	t.Parallel()
	s := newFormSite(t, nil, formOptions{noContact: true})
	s.saveForm(t, "relay", "store: false\nfields:\n  - {handle: name, type: text, required: true}\nconnections:\n  fake:\n    - {id: conn1}\n")
	sub, err := s.cms.GenerateSubmission(s.ctx(), "relay", true)
	if err != nil || sub.Data["name"] == nil {
		t.Fatalf("sub = %+v, %v", sub, err)
	}
	if len(s.fake.deliveries()) != 1 {
		t.Errorf("%d deliveries", len(s.fake.deliveries()))
	}
	if n, _ := s.repo(t).Count(s.ctx(), storage.SubmissionQuery{Form: "relay", Site: content.AllSites}); n != 0 {
		t.Errorf("%d stored", n)
	}
}
