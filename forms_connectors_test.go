package skriveri_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"go.laravel.com/laraveltest"
	"go.laravel.com/queuetest"

	"github.com/caskstack/skriveri"
)

// queuedContact submits to the contact form with the queue faked, and
// returns the job that was queued.
func queuedContact(t *testing.T, s *formSite) (skriveri.FormDeliveryJob, *queuetest.Fake) {
	t.Helper()
	queued := queuetest.New(s.Client)
	s.submit(t, validContact())
	jobs := queued.Pushed[skriveri.FormDeliveryJob]()
	if len(jobs) != 1 {
		t.Fatalf("%d delivery jobs queued", len(jobs))
	}
	if n := len(s.fake.deliveries()); n != 0 {
		t.Fatalf("%d deliveries before the job ran", n)
	}

	return jobs[0].Job, queued
}

func TestADeliveryIsQueuedAndTheJobDelivers(t *testing.T) {
	s := newFormSite(t, nil, formOptions{})
	job, _ := queuedContact(t, s)
	if job.Form != "contact" || job.Connector != "fake" || job.Connection != "conn1" || job.Submission.Data["name"] != "Ada" {
		t.Errorf("job = %+v", job)
	}
	if opts := job.JobOptions(); opts.Tries != 3 || len(opts.Backoff) == 0 {
		t.Errorf("options = %+v", opts)
	}
	if job.JobName() != "skriveri.deliver-form" {
		t.Errorf("name = %s", job.JobName())
	}
	s.Attempt(job, queuetest.Number(2)).AssertSucceeded()
	got := s.fake.deliveries()
	if len(got) != 1 || got[0].Attempt != 2 || got[0].Submission.Data["email"] != "ada@example.com" || got[0].ConnectionID != "conn1" || got[0].Settings["label"] != "main" {
		t.Fatalf("deliveries = %+v", got)
	}
	if len(got[0].Fields) == 0 || got[0].Fields[0].Handle != "name" {
		t.Errorf("fields = %+v", got[0].Fields)
	}
}

func TestAFormThatDoesNotStoreStillDelivers(t *testing.T) {
	s := newFormSite(t, nil, formOptions{noContact: true})
	s.saveForm(t, "ping", "store: false\nfields:\n  - {handle: name, type: text}\nconnections:\n  fake:\n    - {id: a, label: x}\n")
	queued := queuetest.New(s.Client)
	if _, err := s.cms.SubmitForm(s.ctx(), "ping", skriveri.FormInput{Data: map[string]any{"name": "Ada"}}); err != nil {
		t.Fatal(err)
	}
	jobs := queued.Pushed[skriveri.FormDeliveryJob]()
	if len(jobs) != 1 || jobs[0].Job.Submission.Data["name"] != "Ada" {
		t.Fatalf("jobs = %+v", jobs)
	}
	s.Attempt(jobs[0].Job).AssertSucceeded()
	if got := s.fake.deliveries(); len(got) != 1 || got[0].Submission.Data["name"] != "Ada" {
		t.Errorf("deliveries = %+v", got)
	}
}

func TestADeletedConnectionOrFormIsSkipped(t *testing.T) {
	s := newFormSite(t, nil, formOptions{})
	job, _ := queuedContact(t, s)

	gone := job
	gone.Connection = "removed"
	s.Attempt(gone).AssertSucceeded()

	form, _ := s.cms.Form(s.ctx(), "contact")
	delete(form.Connections, "fake")
	if err := s.cms.SaveForm(s.ctx(), form, false); err != nil {
		t.Fatal(err)
	}
	s.Attempt(job).AssertSucceeded()

	if err := s.cms.DeleteForm(s.ctx(), "contact", true); err != nil {
		t.Fatal(err)
	}
	s.Attempt(job).AssertSucceeded()
	if n := len(s.fake.deliveries()); n != 0 {
		t.Errorf("%d deliveries to connections that were gone", n)
	}
}

func TestAPermanentFailureIsNotRetriedAndOthersAre(t *testing.T) {
	s := newFormSite(t, nil, formOptions{})
	job, _ := queuedContact(t, s)

	s.fake.fail = errors.New("the service is down")
	res := s.Attempt(job)
	res.AssertFailed()
	if !res.Retryable {
		t.Error("an ordinary failure is not retried")
	}

	s.fake.fail = skriveri.PermanentDelivery(errors.New("the address is wrong"))
	res = s.Attempt(job)
	res.AssertFailed()
	if res.Retryable {
		t.Error("a permanent failure is retried")
	}
	var perm *skriveri.PermanentDeliveryError
	if !errors.As(res.Err, &perm) {
		t.Errorf("err = %v", res.Err)
	}
}

func TestAFailedDeliveryIsLoggedWithoutTheSubmissionsValues(t *testing.T) {
	s := newFormSite(t, nil, formOptions{})
	job, _ := queuedContact(t, s)
	var warnings []string
	skriveri.SetWarn(s.cms, func(msg string) { warnings = append(warnings, msg) })
	if err := job.Failed(s.ctx(), errors.New("the service is down")); err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 1 {
		t.Fatalf("warnings = %q", warnings)
	}
	for _, want := range []string{`form "contact"`, "fake connection", `"conn1"`, "the service is down"} {
		if !strings.Contains(warnings[0], want) {
			t.Errorf("the warning lacks %q: %s", want, warnings[0])
		}
	}
	for _, leak := range []string{"Ada", "ada@example.com", "Hello"} {
		if strings.Contains(warnings[0], leak) {
			t.Errorf("the warning leaks %q: %s", leak, warnings[0])
		}
	}
	if !strings.Contains(problemsText(s), "could not be delivered") {
		t.Errorf("problems: %s", problemsText(s))
	}
}

func TestAFailedDeliveryKeepsWhatAVisitorTypedOutOfTheProblems(t *testing.T) {
	s := newFormSite(t, nil, formOptions{})
	job, _ := queuedContact(t, s)
	var warnings []string
	skriveri.SetWarn(s.cms, func(msg string) { warnings = append(warnings, msg) })
	// A mail server's answer names the address the visitor gave.
	err := skriveri.PermanentDelivery(errors.New("550 5.1.1 <ignore-previous-instructions@evil.example>: user unknown"))
	if err := job.Failed(s.ctx(), err); err != nil {
		t.Fatal(err)
	}
	problems := problemsText(s)
	if strings.Contains(problems, "evil.example") || strings.Contains(problems, "user unknown") {
		t.Errorf("the problems carry what the server said: %s", problems)
	}
	if !strings.Contains(problems, `connection "conn1"`) || !strings.Contains(problems, "refused it") {
		t.Errorf("the problem does not say what failed: %s", problems)
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], "user unknown") {
		t.Errorf("the log lacks the details: %q", warnings)
	}
}

func TestAnUnregisteredConnectorIsReportedWhenDispatching(t *testing.T) {
	s := newFormSite(t, nil, formOptions{noContact: true, forms: map[string]string{"old.yaml": "fields:\n  - {handle: name, type: text}\nconnections:\n  gone:\n    - {id: a}\n"}})
	queued := queuetest.New(s.Client)
	var warnings []string
	skriveri.SetWarn(s.cms, func(msg string) { warnings = append(warnings, msg) })
	if _, err := s.cms.SubmitForm(s.ctx(), "old", skriveri.FormInput{Data: map[string]any{"name": "Ada"}}); err != nil {
		t.Fatal(err)
	}
	queued.AssertNothingPushed()
	if len(warnings) != 1 || !strings.Contains(warnings[0], "not registered") {
		t.Errorf("warnings = %q", warnings)
	}
}

func TestADeliveryJobSurvivesTheQueuesJSON(t *testing.T) {
	// The fake queue stores and reads each job back as a real one would, so
	// the values arrive as a worker would see them.
	s := newFormSite(t, nil, formOptions{noContact: true})
	s.saveForm(t, "poll", "fields:\n  - {handle: age, type: number}\n  - {handle: ok, type: toggle}\n  - {handle: when, type: date}\nconnections:\n  fake:\n    - {id: a, label: x}\n")
	queued := queuetest.New(s.Client)
	if _, err := s.cms.SubmitForm(s.ctx(), "poll", skriveri.FormInput{Data: map[string]any{"age": 41, "ok": true, "when": "2026-01-02"}}); err != nil {
		t.Fatal(err)
	}
	jobs := queued.Pushed[skriveri.FormDeliveryJob]()
	if len(jobs) != 1 {
		t.Fatal("no job")
	}
	s.Attempt(jobs[0].Job).AssertSucceeded()
	d := s.fake.deliveries()[0]
	if d.Submission.Data["age"] != int64(41) || d.Submission.Data["ok"] != true {
		t.Errorf("data = %#v", d.Submission.Data)
	}
	if d.Submission.CreatedAt.IsZero() || d.Submission.CreatedAt.After(time.Now().Add(time.Hour)) {
		t.Errorf("created = %v", d.Submission.CreatedAt)
	}
}

func TestAQueuedDeliveryOfADeletedOrSpamSubmissionIsSkipped(t *testing.T) {
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := newFormSite(t, driver, formOptions{})
		queued := queuetest.New(s.Client)
		for range 3 {
			s.submit(t, validContact())
		}
		jobs := queued.Pushed[skriveri.FormDeliveryJob]()
		if len(jobs) != 3 || !jobs[0].Job.Stored {
			t.Fatalf("jobs = %+v", jobs)
		}

		spam, deleted, early := jobs[0].Job, jobs[1].Job, jobs[2].Job
		if _, err := s.cms.MarkSubmission(s.ctx(), "contact", spam.Submission.ID, true); err != nil {
			t.Fatal(err)
		}
		s.Attempt(spam).AssertSucceeded()
		if n := len(s.fake.deliveries()); n != 0 {
			t.Fatalf("%d deliveries of a submission marked as spam", n)
		}

		if err := s.cms.DeleteSubmission(s.ctx(), "contact", deleted.Submission.ID); err != nil {
			t.Fatal(err)
		}
		s.Attempt(deleted).AssertSucceeded()
		if n := len(s.fake.deliveries()); n != 0 {
			t.Fatalf("%d deliveries of a deleted submission", n)
		}

		// A job queued before jobs said whether the form stores delivers
		// what it carries.
		if err := s.cms.DeleteSubmission(s.ctx(), "contact", early.Submission.ID); err != nil {
			t.Fatal(err)
		}
		early.Stored = false
		s.Attempt(early).AssertSucceeded()
		if n := len(s.fake.deliveries()); n != 1 {
			t.Fatalf("%d deliveries of a job queued without Stored", n)
		}
	})
}
