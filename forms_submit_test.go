package skriveri_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri"
	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
	"github.com/caskstack/skriveri/storage/flatfile"
)

func TestASubmissionIsStoredFinalizedAndDelivered(t *testing.T) {
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := newFormSite(t, driver, formOptions{})
		s.TravelTo(time.Date(2027, 3, 10, 9, 30, 0, 0, time.UTC))

		sub := s.submit(t, skriveri.FormInput{
			Data:  map[string]any{"name": "Ada", "email": "ada@example.com", "topic": "support", "message": "Hello."},
			Extra: map[string]string{"captcha": "token"},
		})
		if !content.ValidID(sub.ID) || sub.Form != "contact" || sub.Status != content.SubmissionSubmitted || sub.Fake || sub.Site != "" {
			t.Errorf("submission = %+v", sub)
		}
		if want := time.Date(2027, 3, 10, 9, 30, 0, 0, time.UTC); !sub.CreatedAt.Equal(want) || sub.FinalizedAt == nil || !sub.FinalizedAt.Equal(want) {
			t.Errorf("CreatedAt = %v, FinalizedAt = %v, want %v", sub.CreatedAt, sub.FinalizedAt, want)
		}
		if len(sub.Data) != 4 {
			t.Errorf("data = %v, want the four values and no Extra", sub.Data)
		}

		stored, err := s.cms.Submission(s.ctx(), "contact", sub.ID)
		if err != nil {
			t.Fatal(err)
		}
		if stored.FinalizedAt == nil || stored.Data["name"] != "Ada" || stored.Data["topic"] != "support" {
			t.Errorf("stored = %+v", stored)
		}
		if _, ok := stored.Data["captcha"]; ok {
			t.Error("Extra was stored")
		}

		got := s.fake.deliveries()
		if len(got) != 1 {
			t.Fatalf("%d deliveries, want 1", len(got))
		}
		d := got[0]
		if d.Attempt != 1 || d.Form.Handle != "contact" || d.Submission.ID != sub.ID || d.Settings["label"] != "main" || len(d.Files) != 0 {
			t.Errorf("delivery = %+v", d)
		}
		var handles []string
		for _, f := range d.Fields {
			handles = append(handles, f.Handle)
		}
		if want := []string{"name", "email", "topic", "message"}; !slices.Equal(handles, want) {
			t.Errorf("delivered fields = %v, want %v: company is hidden by its condition", handles, want)
		}
		if f := d.Fields[2]; f.Label != "Topic" || f.Type != "select" || f.Value != "support" || f.Display != "Support" {
			t.Errorf("topic = %+v", f)
		}
	})
}

func TestEveryProblemOfASubmissionIsReportedAtOnce(t *testing.T) {
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := newFormSite(t, driver, formOptions{})
		_, err := s.cms.SubmitForm(s.ctx(), "contact", skriveri.FormInput{
			Data:     map[string]any{"email": "not an email", "topic": "sales", "bogus": 1},
			Problems: []content.FieldError{{Field: "message", Rule: "type", Message: "could not be read"}},
		})
		verr := asError[*content.ValidationError](t, err)
		if verr.Form != "contact" {
			t.Errorf("Form = %q", verr.Form)
		}
		got := fieldRules(err)
		for _, want := range []string{"message:type", "name:required", "email:email", "company:required", "bogus:unknown"} {
			if !slices.Contains(got, want) {
				t.Errorf("problems = %v, missing %s", got, want)
			}
		}
		if got[0] != "message:type" {
			t.Errorf("the caller's problems come first: %v", got)
		}
		if n, _ := s.repo(t).Count(s.ctx(), storage.SubmissionQuery{Form: "contact", Site: content.AllSites}); n != 0 {
			t.Errorf("%d submissions stored", n)
		}
		if len(s.fake.deliveries()) != 0 {
			t.Error("an invalid submission was delivered")
		}
	})
}

func TestFieldsHiddenByAConditionAreNeitherRequiredNorStored(t *testing.T) {
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := newFormSite(t, driver, formOptions{})
		in := validContact()
		in.Data["topic"] = "support"
		in.Data["company"] = "Analytical Engines"
		sub := s.submit(t, in)
		if _, ok := sub.Data["company"]; ok {
			t.Errorf("a hidden field was stored: %v", sub.Data)
		}

		in = validContact()
		in.Data["topic"] = "sales"
		if _, err := s.cms.SubmitForm(s.ctx(), "contact", in); !slices.Contains(fieldRules(err), "company:required") {
			t.Errorf("a shown field is required: %v", err)
		}
		in.Data["company"] = "Analytical Engines"
		if sub := s.submit(t, in); sub.Data["company"] != "Analytical Engines" {
			t.Errorf("data = %v", sub.Data)
		}
	})
}

func TestAnUnknownFormIsNotFound(t *testing.T) {
	t.Parallel()
	s := newFormSite(t, nil, formOptions{})
	if _, err := s.cms.SubmitForm(s.ctx(), "nope", validContact()); !errors.Is(err, storage.ErrNotFound) {
		t.Errorf("SubmitForm = %v", err)
	}
	if err := s.cms.ValidateSubmission(s.ctx(), "nope", validContact()); !errors.Is(err, storage.ErrNotFound) {
		t.Errorf("ValidateSubmission = %v", err)
	}
}

func TestValidateSubmissionHasNoEffects(t *testing.T) {
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := newFormSite(t, driver, formOptions{})
		if err := s.cms.ValidateSubmission(s.ctx(), "contact", validContact()); err != nil {
			t.Fatal(err)
		}
		if err := s.cms.ValidateSubmission(s.ctx(), "contact", skriveri.FormInput{}); !slices.Contains(fieldRules(err), "name:required") {
			t.Errorf("an invalid submission: %v", err)
		}
		spam := validContact()
		spam.Honeypot = "bot"
		serr := asError[*content.SpamError](t, s.cms.ValidateSubmission(s.ctx(), "contact", spam))
		if serr.Reason != "honeypot" || serr.Submission != nil {
			t.Errorf("spam = %+v", serr)
		}
		if n, _ := s.repo(t).Count(s.ctx(), storage.SubmissionQuery{Form: "contact", Site: content.AllSites}); n != 0 {
			t.Errorf("%d submissions stored", n)
		}
		if len(s.fake.deliveries()) != 0 {
			t.Error("validating delivered")
		}
	})
}

// --- restrictions ---

// accessForm is a form with a name field and the access block.
func accessForm(access string) string {
	return "fields:\n  - {handle: name, type: text, required: true}\naccess:\n" + access + "connections:\n  fake:\n    - {id: conn1}\n"
}

func named(name string) skriveri.FormInput {
	return skriveri.FormInput{Data: map[string]any{"name": name}}
}

func TestAFormClosesAtItsCloseDate(t *testing.T) {
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := newFormSite(t, driver, formOptions{noContact: true})
		s.saveForm(t, "event", accessForm("  close_at: 2027-01-31T23:59:00Z\n  closed_message: Registration is over.\n"))
		s.TravelTo(time.Date(2027, 1, 31, 23, 58, 0, 0, time.UTC))
		if _, err := s.cms.SubmitForm(s.ctx(), "event", named("early")); err != nil {
			t.Fatalf("before the close date: %v", err)
		}
		if r, err := s.cms.FormRestriction(s.ctx(), "event", false); err != nil || r != nil {
			t.Errorf("FormRestriction before = %v, %v", r, err)
		}

		s.TravelTo(time.Date(2027, 1, 31, 23, 59, 0, 0, time.UTC))
		_, err := s.cms.SubmitForm(s.ctx(), "event", named("late"))
		rerr := asError[*skriveri.FormRestrictedError](t, err)
		if rerr.Code() != skriveri.CodeFormClosed || rerr.Code() != "form_closed" || rerr.Message() != "Registration is over." || rerr.Details()["form"] != "event" {
			t.Errorf("error = %+v", rerr)
		}
		r, err := s.cms.FormRestriction(s.ctx(), "event", true)
		if err != nil || r == nil || r.Code() != "form_closed" {
			t.Errorf("FormRestriction after = %v, %v", r, err)
		}
		if err := s.cms.ValidateSubmission(s.ctx(), "event", named("late")); !errors.As(err, &rerr) {
			t.Errorf("ValidateSubmission = %v", err)
		}
		if got := s.listed(t, "event", skriveri.SubmissionFilter{}); len(got) != 1 {
			t.Errorf("%d submissions, want the early one", len(got))
		}
	})
}

func TestAFormTakesAsManySubmissionsAsItsLimitPerPeriod(t *testing.T) {
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := newFormSite(t, driver, formOptions{noContact: true})
		s.saveForm(t, "total", accessForm("  limit: 2\n"))
		s.saveForm(t, "daily", accessForm("  limit: 1\n  limit_period: day\n  closed_message: Come back tomorrow.\n"))
		s.saveForm(t, "weekly", accessForm("  limit: 1\n  limit_period: week\n"))
		s.saveForm(t, "monthly", accessForm("  limit: 1\n  limit_period: month\n"))
		s.saveForm(t, "free", "fields:\n  - {handle: name, type: text}\nconnections:\n  fake:\n    - {id: conn1}\n")

		// Wednesday, March 10, 2027.
		s.TravelTo(time.Date(2027, 3, 10, 12, 0, 0, 0, time.Local))
		submit := func(form string) error {
			_, err := s.cms.SubmitForm(s.ctx(), form, named("x"))
			return err
		}
		refused := func(form string) {
			t.Helper()
			rerr := asError[*skriveri.FormRestrictedError](t, submit(form))
			if rerr.Code() != "form_limit_reached" {
				t.Errorf("%s: code = %s", form, rerr.Code())
			}
		}
		for _, form := range []string{"daily", "weekly", "monthly", "total", "total"} {
			if err := submit(form); err != nil {
				t.Fatalf("%s: %v", form, err)
			}
		}
		for _, form := range []string{"daily", "weekly", "monthly", "total"} {
			refused(form)
		}
		if err := submit("free"); err != nil {
			t.Errorf("a form with no limit: %v", err)
		}
		rerr := asError[*skriveri.FormRestrictedError](t, submit("daily"))
		if rerr.Message() != "Come back tomorrow." {
			t.Errorf("message = %q", rerr.Message())
		}

		// The next day, only the daily limit has passed.
		s.TravelTo(time.Date(2027, 3, 11, 0, 5, 0, 0, time.Local))
		if err := submit("daily"); err != nil {
			t.Errorf("daily, next day: %v", err)
		}
		refused("weekly")
		refused("monthly")
		// The next Monday starts a new week.
		s.TravelTo(time.Date(2027, 3, 15, 0, 5, 0, 0, time.Local))
		if err := submit("weekly"); err != nil {
			t.Errorf("weekly, next week: %v", err)
		}
		refused("monthly")
		s.TravelTo(time.Date(2027, 4, 1, 0, 5, 0, 0, time.Local))
		if err := submit("monthly"); err != nil {
			t.Errorf("monthly, next month: %v", err)
		}
		refused("total")
	})
}

func TestTheLimitCountsNeitherSpamNorFakeSubmissions(t *testing.T) {
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := newFormSite(t, driver, formOptions{noContact: true})
		s.saveForm(t, "once", "fields:\n  - {handle: name, type: text}\nhoneypot_behavior: spam\naccess:\n  limit: 1\nconnections:\n  fake:\n    - {id: conn1}\n")
		spam := named("bot")
		spam.Honeypot = "x"
		for range 3 {
			asError[*content.SpamError](t, func() error { _, err := s.cms.SubmitForm(s.ctx(), "once", spam); return err }())
		}
		if _, err := s.cms.GenerateSubmission(s.ctx(), "once", false); err != nil {
			t.Fatal(err)
		}
		if _, err := s.cms.SubmitForm(s.ctx(), "once", named("a person")); err != nil {
			t.Fatalf("spam and fake submissions counted towards the limit: %v", err)
		}
		if _, err := s.cms.SubmitForm(s.ctx(), "once", named("another")); !errors.As(err, new(*skriveri.FormRestrictedError)) {
			t.Errorf("the limit: %v", err)
		}
	})
}

func TestAFormThatRequiresLoginRefusesGuests(t *testing.T) {
	t.Parallel()
	s := newFormSite(t, nil, formOptions{noContact: true})
	s.saveForm(t, "members", accessForm("  require_login: true\n  login_message: Please sign in first.\n"))
	rerr := asError[*skriveri.FormRestrictedError](t, func() error { _, err := s.cms.SubmitForm(s.ctx(), "members", named("x")); return err }())
	if rerr.Code() != "login_required" || rerr.Message() != "Please sign in first." {
		t.Errorf("error = %+v", rerr)
	}
	in := named("x")
	in.Authenticated = true
	if _, err := s.cms.SubmitForm(s.ctx(), "members", in); err != nil {
		t.Errorf("signed in: %v", err)
	}
	if r, _ := s.cms.FormRestriction(s.ctx(), "members", false); r == nil || r.Code() != "login_required" {
		t.Errorf("FormRestriction = %v", r)
	}
	if r, _ := s.cms.FormRestriction(s.ctx(), "members", true); r != nil {
		t.Errorf("FormRestriction signed in = %v", r)
	}
	// The default messages.
	s.saveForm(t, "plain", accessForm("  require_login: true\n  close_at: 2000-01-01T00:00:00Z\n"))
	_, err := s.cms.SubmitForm(s.ctx(), "plain", named("x"))
	if rerr := asError[*skriveri.FormRestrictedError](t, err); rerr.Message() != "This form is closed." {
		t.Errorf("default closed message = %q", rerr.Message())
	}
}

// --- spam ---

func TestAClosedFormRefusesBeforeTheHoneypotIsLookedAt(t *testing.T) {
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := newFormSite(t, driver, formOptions{noContact: true})
		s.saveForm(t, "shut", "fields:\n  - {handle: name, type: text}\nhoneypot_behavior: spam\naccess:\n  close_at: 2000-01-01T00:00:00Z\n")
		in := named("bot")
		in.Honeypot = "gotcha"
		_, err := s.cms.SubmitForm(s.ctx(), "shut", in)
		asError[*skriveri.FormRestrictedError](t, err)
		if errors.As(err, new(*content.SpamError)) {
			t.Error("the honeypot was looked at first")
		}
		if got := s.listed(t, "shut", skriveri.SubmissionFilter{Status: content.SubmissionSpam}); len(got) != 0 {
			t.Errorf("%d spam submissions kept by a closed form", len(got))
		}
	})
}

func TestAFilledHoneypotIsSpam(t *testing.T) {
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := newFormSite(t, driver, formOptions{noContact: true})
		s.saveForm(t, "ignores", "fields:\n  - {handle: name, type: text}\nconnections:\n  fake:\n    - {id: conn1}\n")
		s.saveForm(t, "keeps", "fields:\n  - {handle: name, type: text}\nhoneypot_behavior: spam\nconnections:\n  fake:\n    - {id: conn1}\n")
		s.saveForm(t, "custom", "fields:\n  - {handle: name, type: text}\nhoneypot: website\nhoneypot_behavior: spam\n")
		s.saveForm(t, "off", "fields:\n  - {handle: name, type: text}\nhoneypot: \"\"\n")
		bot := named("bot")
		bot.Honeypot = "buy now"

		_, err := s.cms.SubmitForm(s.ctx(), "ignores", bot)
		serr := asError[*content.SpamError](t, err)
		if serr.Reason != "honeypot" || serr.Submission != nil || serr.Code() != "spam" {
			t.Errorf("ignore: %+v", serr)
		}
		_, err = s.cms.SubmitForm(s.ctx(), "keeps", bot)
		serr = asError[*content.SpamError](t, err)
		if serr.Submission == nil || serr.Submission.Status != content.SubmissionSpam || serr.Submission.FinalizedAt != nil || serr.Submission.Data["name"] != "bot" {
			t.Fatalf("spam: %+v", serr.Submission)
		}
		spam := s.listed(t, "keeps", skriveri.SubmissionFilter{Status: content.SubmissionSpam})
		if len(spam) != 1 || spam[0].ID != serr.Submission.ID {
			t.Errorf("spam listed = %v", spam)
		}
		if got := s.listed(t, "keeps", skriveri.SubmissionFilter{}); len(got) != 0 {
			t.Errorf("spam among the submitted: %v", got)
		}
		if got := s.listed(t, "ignores", skriveri.SubmissionFilter{Status: content.SubmissionSpam}); len(got) != 0 {
			t.Errorf("an ignored submission was kept: %v", got)
		}
		if len(s.fake.deliveries()) != 0 {
			t.Error("spam was delivered")
		}
		// An invalid spam submission is still answered as spam.
		_, err = s.cms.SubmitForm(s.ctx(), "keeps", skriveri.FormInput{Data: map[string]any{"bogus": 1}, Honeypot: "x"})
		if serr := asError[*content.SpamError](t, err); serr.Submission != nil {
			t.Errorf("invalid spam was kept: %+v", serr.Submission)
		}

		// The honeypot is the form's own name, and can be off.
		custom := named("a")
		custom.Honeypot = "filled"
		_, err = s.cms.SubmitForm(s.ctx(), "custom", custom)
		asError[*content.SpamError](t, err)
		if _, err := s.cms.SubmitForm(s.ctx(), "off", custom); err != nil {
			t.Errorf("a form with no honeypot: %v", err)
		}
	})
}

// --- connections ---

func TestAFailingConnectionDoesNotFailAStoredSubmission(t *testing.T) {
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		var warned []string
		s := newFormSite(t, driver, formOptions{noContact: true})
		skriveri.SetWarn(s.cms, func(msg string) { warned = append(warned, msg) })
		s.fake.fail = errors.New("the service is down")
		s.saveForm(t, "contact", contactYAML)

		sub := s.submit(t, validContact())
		if sub.FinalizedAt != nil {
			t.Error("a submission that could not be dispatched was finalized")
		}
		stored, err := s.cms.Submission(s.ctx(), "contact", sub.ID)
		if err != nil || stored.FinalizedAt != nil {
			t.Errorf("stored = %+v, %v", stored, err)
		}

		// Redelivery fails while the service is down, then delivers, once.
		if _, err := s.cms.RedeliverSubmission(s.ctx(), "contact", sub.ID); err == nil {
			t.Error("redelivery to a service that is down succeeded")
		}
		s.fake.fail = nil
		before := len(s.fake.deliveries())
		got, err := s.cms.RedeliverSubmission(s.ctx(), "contact", sub.ID)
		if err != nil || got.FinalizedAt == nil || len(s.fake.deliveries()) != before+1 {
			t.Fatalf("redelivery = %+v, %v, deliveries %d, want %d", got, err, len(s.fake.deliveries()), before+1)
		}
		if _, err := s.cms.RedeliverSubmission(s.ctx(), "contact", sub.ID); err == nil || len(s.fake.deliveries()) != before+1 {
			t.Errorf("a delivered submission was delivered again: %v", err)
		}
		s.fake.fail = errors.New("the service is down")
		if len(warned) != 2 || !strings.Contains(warned[0], "the service is down") || !strings.Contains(warned[0], "fake[0]") {
			t.Errorf("warnings = %q", warned)
		}
		text := problemsText(s)
		// The service's words are in the log; the problem says what failed.
		if strings.Contains(text, "the service is down") || !strings.Contains(text, "could not be dispatched") || !strings.Contains(text, "forms/contact.yaml") {
			t.Errorf("Problems = %s", text)
		}
	})
}

func TestFormFailuresAreSharedThroughTheCache(t *testing.T) {
	s := newFormSite(t, nil, formOptions{noContact: true})
	skriveri.SetWarn(s.cms, func(string) {})
	s.fake.fail = errors.New("the service is down")
	s.saveForm(t, "contact", contactYAML)
	s.submit(t, validContact())

	// Another process (a doctor run) has none of this one's memory.
	skriveri.ForgetFormFailuresInMemory(s.cms)
	if text := problemsText(s); !strings.Contains(text, "could not be dispatched") {
		t.Errorf("Problems = %s", text)
	}
}

func TestFormFailuresTheCacheMissedAreListedWithItsOwn(t *testing.T) {
	s := newFormSite(t, nil, formOptions{noContact: true})
	skriveri.SetWarn(s.cms, func(string) {})
	s.fake.fail = errors.New("the service is down")
	s.saveForm(t, "contact", contactYAML)
	s.submit(t, validContact())

	// A failure met while the cache did not answer is in memory only; the
	// cache, answering again, holds the others.
	missed := skriveri.Problem{Path: "forms/contact.yaml", Kind: skriveri.ProblemUnreadable, Message: "skriveri: a failure the cache missed"}
	skriveri.RecordFormFailureInMemory(s.cms, missed)
	text := problemsText(s)
	if !strings.Contains(text, "could not be dispatched") || !strings.Contains(text, missed.Message) {
		t.Errorf("Problems = %s", text)
	}
	if n := strings.Count(text, "could not be dispatched"); n != 1 {
		t.Errorf("the failure in both the cache and memory is listed %d times: %s", n, text)
	}
}

func TestEveryDueConnectionIsDispatchedOnce(t *testing.T) {
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := newFormSite(t, driver, formOptions{noContact: true, configure: func(cfg *skriveri.Config) {
			cfg.FormConnectors = append(cfg.FormConnectors, newFakeConnector("other"))
		}})
		s.saveForm(t, "routed", `fields:
  - {handle: kind, type: select, config: {options: [a, b]}}
connections:
  fake:
    - {id: always, label: always}
    - {id: only-a, label: a, if: {rules: [{field: kind, is: equals, value: a}]}}
    - {id: off, label: off, enabled: false}
  other:
    - {id: only-b, label: b, if: {rules: [{field: kind, is: equals, value: b}]}}
`)
		labels := func() []string {
			var out []string
			for _, d := range s.fake.deliveries() {
				out = append(out, d.Settings["label"].(string))
			}
			return out
		}
		if _, err := s.cms.SubmitForm(s.ctx(), "routed", skriveri.FormInput{Data: map[string]any{"kind": "a"}}); err != nil {
			t.Fatal(err)
		}
		if got := labels(); !slices.Equal(got, []string{"always", "a"}) {
			t.Errorf("kind a: %v", got)
		}
		if _, err := s.cms.SubmitForm(s.ctx(), "routed", skriveri.FormInput{Data: map[string]any{"kind": "b"}}); err != nil {
			t.Fatal(err)
		}
		if got := labels(); !slices.Equal(got, []string{"always", "a", "always"}) {
			t.Errorf("kind b: %v", got)
		}
	})
}

func TestAFormThatStoresNothingNeedsAConnectionThatWorks(t *testing.T) {
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := newFormSite(t, driver, formOptions{noContact: true})
		s.saveForm(t, "relay", "store: false\nfields:\n  - {handle: name, type: text}\nconnections:\n  fake:\n    - {id: conn1}\n")
		s.saveForm(t, "nowhere", "store: false\nfields:\n  - {handle: name, type: text}\n")
		s.saveForm(t, "routed", "store: false\nfields:\n  - {handle: name, type: text}\nconnections:\n  fake:\n    - {id: conn1, if: {rules: [{field: name, is: equals, value: yes}]}}\n")

		sub, err := s.cms.SubmitForm(s.ctx(), "relay", named("Ada"))
		if err != nil {
			t.Fatal(err)
		}
		if !content.ValidID(sub.ID) || sub.FinalizedAt == nil || sub.Data["name"] != "Ada" {
			t.Errorf("submission = %+v", sub)
		}
		if got := s.fake.deliveries(); len(got) != 1 || got[0].Submission.ID != sub.ID {
			t.Errorf("deliveries = %v", got)
		}
		if n, _ := s.repo(t).Count(s.ctx(), storage.SubmissionQuery{Form: "relay", Site: content.AllSites}); n != 0 {
			t.Errorf("%d submissions stored by a form that stores none", n)
		}

		// No connection at all: the submission would be lost.
		_, err = s.cms.SubmitForm(s.ctx(), "nowhere", named("Ada"))
		derr := asError[*skriveri.FormDeliveryError](t, err)
		if derr.Code() != "form_delivery_failed" || !strings.Contains(derr.Error(), "no enabled connection") {
			t.Errorf("error = %v", derr)
		}
		// Conditions that send it nowhere are the form's own choice.
		if _, err := s.cms.SubmitForm(s.ctx(), "routed", named("no")); err != nil {
			t.Errorf("a submission no condition sends on: %v", err)
		}

		// The connection fails.
		s.fake.fail = errors.New("refused")
		before := len(s.fake.deliveries())
		_, err = s.cms.SubmitForm(s.ctx(), "relay", named("Ada"))
		derr = asError[*skriveri.FormDeliveryError](t, err)
		if len(derr.Errors) != 1 || !strings.Contains(derr.Message(), "refused") || derr.Details()["form"] != "relay" {
			t.Errorf("error = %+v", derr)
		}
		if len(s.fake.deliveries()) != before {
			t.Error("a failed delivery was recorded")
		}
		if got := fieldRules(err); got != nil {
			t.Errorf("%v", got)
		}
	})
}

func TestAnUnregisteredConnectorFailsTheDispatchOnly(t *testing.T) {
	t.Parallel()
	s := newFormSite(t, nil, formOptions{noContact: true})
	// A connector that was removed after the form was saved.
	writeFile(t, s.dir, "forms/old.yaml", "fields:\n  - {handle: name, type: text}\nconnections:\n  gone:\n    - {id: a}\n")
	reloadStore(t, s.site)
	if _, err := s.cms.SubmitForm(s.ctx(), "old", named("x")); err != nil {
		t.Fatalf("a stored submission to a form with a missing connector: %v", err)
	}
	if text := problemsText(s); !strings.Contains(text, `no connector "gone"`) || !strings.Contains(text, "could not be dispatched") {
		t.Errorf("Problems = %s", text)
	}
}

// --- dates and the clock ---

func TestADateBoundedByTodayUsesTheApplicationsClock(t *testing.T) {
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := newFormSite(t, driver, formOptions{noContact: true})
		s.saveForm(t, "booking", `fields:
  - {handle: arrival, type: date, required: true, config: {min: today}}
  - {handle: birthday, type: date, config: {max: today}}
`)
		s.TravelTo(time.Date(2027, 3, 10, 22, 0, 0, 0, time.Local))
		in := func(arrival, birthday string) skriveri.FormInput {
			d := map[string]any{"arrival": arrival}
			if birthday != "" {
				d["birthday"] = birthday
			}
			return skriveri.FormInput{Data: d}
		}
		submit := func(arrival, birthday string) error {
			_, err := s.cms.SubmitForm(s.ctx(), "booking", in(arrival, birthday))
			return err
		}
		if err := submit("2027-03-10", "2027-03-10"); err != nil {
			t.Errorf("today: %v", err)
		}
		if err := submit("2027-03-09", ""); !slices.Equal(fieldRules(err), []string{"arrival:min"}) {
			t.Errorf("yesterday: %v", err)
		}
		if err := submit("2027-03-11", "2027-03-11"); !slices.Equal(fieldRules(err), []string{"birthday:max"}) {
			t.Errorf("tomorrow: %v", err)
		}
		// A day later, the same dates mean something else.
		s.TravelTo(time.Date(2027, 3, 11, 1, 0, 0, 0, time.Local))
		if err := submit("2027-03-10", ""); !slices.Equal(fieldRules(err), []string{"arrival:min"}) {
			t.Errorf("a day later: %v", err)
		}
		if err := submit("2027-03-11", "2027-03-11"); err != nil {
			t.Errorf("a day later, today: %v", err)
		}
	})
}

// --- site scoping and authorization ---

func TestASubmissionIsInTheSiteTheContextWorksIn(t *testing.T) {
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := newFormSite(t, driver, formOptions{exts: []skriveri.Extension{fakeShelves{}}})
		inB := fakeShelves{}.InSite(s.ctx(), "b")

		main, err := s.cms.SubmitForm(s.ctx(), "contact", validContact())
		if err != nil {
			t.Fatal(err)
		}
		b, err := s.cms.SubmitForm(inB, "contact", validContact())
		if err != nil {
			t.Fatal(err)
		}
		if main.Site != "" || b.Site != "b" {
			t.Errorf("sites = %q, %q", main.Site, b.Site)
		}
		list, total, err := s.cms.Submissions(inB, "contact", skriveri.SubmissionFilter{})
		if err != nil || total != 1 || list[0].ID != b.ID {
			t.Errorf("shelf b lists %v (%d), %v", list, total, err)
		}
		_, total, err = s.cms.Submissions(inB, "contact", skriveri.SubmissionFilter{AllSites: true})
		if err != nil || total != 2 {
			t.Errorf("every site lists %d, %v", total, err)
		}
		if _, err := s.cms.Submission(s.ctx(), "contact", b.ID); err != nil {
			t.Errorf("a submission of shelf b by ID: %v", err)
		}
		// A limit is the form's, over every site.
		s.saveForm(t, "capped", accessForm("  limit: 1\n"))
		if _, err := s.cms.SubmitForm(inB, "capped", named("a")); err != nil {
			t.Fatal(err)
		}
		_, err = s.cms.SubmitForm(s.ctx(), "capped", named("b"))
		asError[*skriveri.FormRestrictedError](t, err)
	})
}

// formRoles are the roles of the authorization tests.
var formRoles = fakeRoles{
	"visitor":  {"submit contact submissions"},
	"reader":   {"view contact submissions"},
	"editor":   {"edit contact submissions"},
	"cleaner":  {"delete contact submissions"},
	"designer": {"create forms", "configure contact forms"},
	"creator":  {"create forms"},
}

func TestEveryFormCallAsksTheAuthorizer(t *testing.T) {
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := newFormSite(t, driver, formOptions{exts: []skriveri.Extension{formRoles}})
		sub := s.submit(t, validContact())
		var ferr *skriveri.ForbiddenError
		refuses := func(name string, err error, permission string) {
			t.Helper()
			if !errors.As(err, &ferr) {
				t.Errorf("%s: error = %v, want a forbidden error", name, err)
				return
			}
			if ferr.Form != "contact" && !strings.HasSuffix(name, "(create)") {
				t.Errorf("%s: the refusal names form %q", name, ferr.Form)
			}
			if ferr.Permission != permission {
				t.Errorf("%s: permission = %q, want %q", name, ferr.Permission, permission)
			}
		}
		stranger := withRoles(s.ctx(), "nobody")
		_, err := s.cms.SubmitForm(stranger, "contact", validContact())
		refuses("SubmitForm", err, "submit contact submissions")
		refuses("ValidateSubmission", s.cms.ValidateSubmission(stranger, "contact", validContact()), "submit contact submissions")
		_, err = s.cms.FormRestriction(stranger, "contact", false)
		refuses("FormRestriction", err, "submit contact submissions")
		_, err = s.cms.Form(stranger, "contact")
		refuses("Form", err, "view contact submissions")
		_, err = s.cms.FormSchema(stranger, "contact")
		refuses("FormSchema", err, "view contact submissions")
		_, _, err = s.cms.Submissions(stranger, "contact", skriveri.SubmissionFilter{})
		refuses("Submissions", err, "view contact submissions")
		_, err = s.cms.Submission(stranger, "contact", sub.ID)
		refuses("Submission", err, "view contact submissions")
		refuses("ExportSubmissions", s.cms.ExportSubmissions(stranger, "contact", skriveri.ExportOptions{}, new(strings.Builder)), "view contact submissions")
		refuses("DeleteSubmission", s.cms.DeleteSubmission(stranger, "contact", sub.ID), "delete contact submissions")
		_, err = s.cms.MarkSubmission(stranger, "contact", sub.ID, true)
		refuses("MarkSubmission", err, "edit contact submissions")
		_, err = s.cms.GenerateSubmission(stranger, "contact", false)
		refuses("GenerateSubmission", err, "edit contact submissions")
		_, err = s.cms.DeleteFakeSubmissions(stranger, "contact")
		refuses("DeleteFakeSubmissions", err, "delete contact submissions")
		_, err = s.cms.PruneSubmissions(stranger, "contact")
		refuses("PruneSubmissions", err, "delete contact submissions")
		refuses("SaveForm(configure)", s.cms.SaveForm(stranger, parseForm(t, "contact", contactYAML), false), "configure contact forms")
		refuses("DeleteForm", s.cms.DeleteForm(stranger, "contact", false), "configure contact forms")
		refuses("DeleteForm(with)", s.cms.DeleteForm(withRoles(s.ctx(), "designer"), "contact", true), "delete contact submissions")
		refuses("SaveForm(create)", s.cms.SaveForm(stranger, parseForm(t, "new", contactYAML), true), "create forms")
		refuses("ValidateForm(create)", s.cms.ValidateForm(stranger, parseForm(t, "new", contactYAML)), "create forms")
		refuses("ValidateForm(configure)", s.cms.ValidateForm(stranger, parseForm(t, "contact", contactYAML)), "configure contact forms")

		// And each role's one permission lets its call through.
		if _, err := s.cms.SubmitForm(withRoles(s.ctx(), "visitor"), "contact", validContact()); err != nil {
			t.Errorf("a visitor submits: %v", err)
		}
		if _, err := s.cms.Form(withRoles(s.ctx(), "reader"), "contact"); err != nil {
			t.Errorf("a reader reads: %v", err)
		}
		if _, err := s.cms.MarkSubmission(withRoles(s.ctx(), "editor"), "contact", sub.ID, true); err != nil {
			t.Errorf("an editor marks: %v", err)
		}
		if err := s.cms.DeleteSubmission(withRoles(s.ctx(), "cleaner"), "contact", sub.ID); err != nil {
			t.Errorf("a cleaner deletes: %v", err)
		}
		if err := s.cms.SaveForm(withRoles(s.ctx(), "creator"), parseForm(t, "new", contactYAML), true); err != nil {
			t.Errorf("a creator creates: %v", err)
		}
		if err := s.cms.SaveForm(withRoles(s.ctx(), "designer"), parseForm(t, "contact", contactYAML), false); err != nil {
			t.Errorf("a designer configures: %v", err)
		}
	})
}

func TestFormsLeavesOutTheFormsTheContextMayNotView(t *testing.T) {
	t.Parallel()
	roles := fakeRoles{"reader": {"view contact submissions"}}
	s := newFormSite(t, nil, formOptions{exts: []skriveri.Extension{roles}})
	s.saveForm(t, "secret", contactYAML)
	forms, err := s.cms.Forms(withRoles(s.ctx(), "reader"))
	if err != nil || len(forms) != 1 || forms[0].Handle != "contact" {
		t.Errorf("Forms = %v, %v", forms, err)
	}
	if forms, _ := s.cms.Forms(s.ctx()); len(forms) != 2 {
		t.Errorf("without roles, Forms = %d", len(forms))
	}
}

func TestSubmissionAndFormAbilitiesAreNamedAsDocumented(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		a    skriveri.Ability
		want string
	}{
		{skriveri.FormAbility(content.ActionCreate, ""), "create forms"},
		{skriveri.FormAbility(content.ActionConfigure, "contact"), "configure contact forms"},
		{skriveri.SubmissionAbility(content.ActionSubmit, "contact"), "submit contact submissions"},
		{skriveri.SubmissionAbility(content.ActionView, "contact"), "view contact submissions"},
	} {
		if got := tc.a.String(); got != tc.want {
			t.Errorf("%+v = %q, want %q", tc.a, got, tc.want)
		}
	}
}

// countingSubmissions counts how often the submissions are counted.
type countingSubmissions struct {
	storage.SubmissionRepository
	counts atomic.Int64
}

func (c *countingSubmissions) Count(ctx context.Context, q storage.SubmissionQuery) (int, error) {
	c.counts.Add(1)

	return c.SubmissionRepository.Count(ctx, q)
}

func TestTheLimitIsNotCountedAgainOnEveryPageButIsOnEveryPostNearIt(t *testing.T) {
	repo := &countingSubmissions{SubmissionRepository: flatfile.NewSubmissions(t.TempDir())}
	s := newFormSite(t, nil, formOptions{noContact: true, configure: func(c *skriveri.Config) { c.Submissions = repo }})
	s.saveForm(t, "far", accessForm("  limit: 100\n"))
	s.saveForm(t, "near", accessForm("  limit: 3\n"))
	s.TravelTo(time.Date(2027, 3, 10, 12, 0, 0, 0, time.UTC))
	show := func(form string) {
		t.Helper()
		if r, err := s.cms.FormRestriction(s.ctx(), form, false); err != nil || r != nil {
			t.Fatalf("FormRestriction(%s) = %v, %v", form, r, err)
		}
	}

	// A page that shows the form counts once for the pages that follow.
	repo.counts.Store(0)
	for range 20 {
		show("far")
	}
	if n := repo.counts.Load(); n != 1 {
		t.Errorf("20 page views counted %d times, want 1", n)
	}
	// A change through the service layer is seen at once.
	if _, err := s.cms.SubmitForm(s.ctx(), "far", named("x")); err != nil {
		t.Fatal(err)
	}
	repo.counts.Store(0)
	show("far")
	show("far")
	if n := repo.counts.Load(); n != 1 {
		t.Errorf("after a submission, 2 page views counted %d times, want 1", n)
	}
	// The count is not trusted for long.
	s.Travel(6 * time.Second)
	show("far")
	if n := repo.counts.Load(); n != 2 {
		t.Errorf("after the lifetime, counted %d times, want 2", n)
	}

	// Near its limit, a form counts for real on every POST, and a page
	// view sees a submission made through the service layer at once.
	for i := range 3 {
		show("near")
		if _, err := s.cms.SubmitForm(s.ctx(), "near", named("x")); err != nil {
			t.Fatalf("submission %d: %v", i+1, err)
		}
	}
	_, err := s.cms.SubmitForm(s.ctx(), "near", named("x"))
	if rerr := asError[*skriveri.FormRestrictedError](t, err); rerr.Code() != "form_limit_reached" {
		t.Errorf("code = %s", rerr.Code())
	}
	if r, err := s.cms.FormRestriction(s.ctx(), "near", false); err != nil || r == nil {
		t.Errorf("the page of a full form = %v, %v", r, err)
	}
	// Deleting a submission opens the form again, at once.
	list := s.listed(t, "near", skriveri.SubmissionFilter{})
	if err := s.cms.DeleteSubmission(s.ctx(), "near", list[0].ID); err != nil {
		t.Fatal(err)
	}
	show("near")
	if _, err := s.cms.SubmitForm(s.ctx(), "near", named("x")); err != nil {
		t.Errorf("after a delete: %v", err)
	}
}

func TestConcurrentSubmissionsAndPageViewsAreRaceFree(t *testing.T) {
	s := newFormSite(t, nil, formOptions{noContact: true})
	s.saveForm(t, "busy", accessForm("  limit: 50\n"))
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 5 {
				_, _ = s.cms.FormRestriction(s.ctx(), "busy", false)
				_, _ = s.cms.SubmitForm(s.ctx(), "busy", named("x"))
			}
		}()
	}
	wg.Wait()
}

// Pause the first caller between the access check and the save. The
// second caller takes the last place before the first resumes.
func TestFormLimitRecheckedAtAdmission(t *testing.T) {
	test := func(t *testing.T, driver []laraveltest.Option, configure func(*skriveri.Config)) {
		arrived, resume := make(chan struct{}), make(chan struct{})
		var paused atomic.Bool
		gate := &checker{name: "gate", fn: func(ctx context.Context, _ *skriveri.SubmissionCheck) error {
			if paused.CompareAndSwap(false, true) {
				close(arrived)
				select {
				case <-resume:
				case <-ctx.Done():
					return ctx.Err()
				}
			}
			return nil
		}}
		s := newFormSite(t, driver, formOptions{noContact: true, exts: []skriveri.Extension{gate}, configure: configure})
		s.saveForm(t, "seats", accessForm("  limit: 1\n  closed_message: All booked.\n"))
		ctx, cancel := context.WithTimeout(s.ctx(), 20*time.Second)
		defer cancel()
		done := make(chan error, 1)
		go func() {
			_, err := s.cms.SubmitForm(ctx, "seats", named("first"))
			done <- err
		}()
		select {
		case <-arrived:
		case err := <-done:
			t.Fatalf("first submission returned before validation: %v", err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		_, err := s.cms.SubmitForm(ctx, "seats", named("second"))
		close(resume)
		first := <-done
		if err != nil {
			t.Fatal(err)
		}
		var restricted *skriveri.FormRestrictedError
		if !errors.As(first, &restricted) || restricted.Code() != "form_limit_reached" || restricted.Message() != "All booked." {
			t.Fatalf("first submission: %v, want configured limit refusal", first)
		}
		if got := s.listed(t, "seats", skriveri.SubmissionFilter{}); len(got) != 1 || got[0].Data["name"] != "second" {
			t.Fatalf("stored responses: %+v", got)
		}
		if len(s.fake.deliveries()) != 1 {
			t.Fatal("expected only the accepted response to be delivered")
		}
	}
	t.Run("custom", func(t *testing.T) {
		repo := &countingSubmissions{SubmissionRepository: flatfile.NewSubmissions(t.TempDir())}
		test(t, nil, func(c *skriveri.Config) { c.Submissions = repo })
	})
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) { test(t, driver, nil) })
}
