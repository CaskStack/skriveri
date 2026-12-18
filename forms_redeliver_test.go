package skriveri_test

import (
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri"
	"github.com/caskstack/skriveri/content"
)

// twoConnectionsYAML sends a submission to two connectors: fake, then
// flaky, in the order of their handles.
const twoConnectionsYAML = `title: Two
sections:
  - fields:
      - {handle: name, type: name, display: Name, required: true}
      - handle: cv
        type: upload
        display: CV
        config: {max_files: 2}
connections:
  fake:
    - {id: first, label: a}
  flaky:
    - {id: second, label: b}
`

func newTwoConnectionSite(t *testing.T, driver []laraveltest.Option) (*formSite, *fakeConnector, *skriveri.FakeUploads) {
	t.Helper()
	flaky := newFakeConnector("flaky")
	s := newFormSite(t, driver, formOptions{noContact: true, configure: func(cfg *skriveri.Config) {
		cfg.FormConnectors = append(cfg.FormConnectors, flaky)
	}})
	s.saveForm(t, "two", twoConnectionsYAML)
	u := &skriveri.FakeUploads{MovePath: "forms/two"}
	skriveri.SetUploads(s.cms, u)

	return s, flaky, u
}

func submitTwo(t *testing.T, s *formSite) string {
	t.Helper()
	sub, err := s.cms.SubmitForm(s.ctx(), "two", skriveri.FormInput{
		Data:  map[string]any{"name": "Ada"},
		Files: map[string][]skriveri.FormFile{"cv": {formFile("cv.txt", "hello")}},
	})
	if err != nil {
		t.Fatal(err)
	}

	return sub.ID
}

func TestRedeliveryOnlySendsTheConnectionsThatFailed(t *testing.T) {
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s, flaky, _ := newTwoConnectionSite(t, driver)
		flaky.fail = errors.New("down")
		id := submitTwo(t, s)

		stored, err := s.cms.Submission(s.ctx(), "two", id)
		if err != nil || stored.FinalizedAt != nil || len(stored.Dispatched) != 1 || stored.Dispatched[0] != "first" {
			t.Fatalf("stored = %+v, %v; want first dispatched, not finalized", stored, err)
		}
		for range 2 {
			if _, err := s.cms.RedeliverSubmission(s.ctx(), "two", id); err == nil {
				t.Fatal("redelivery while a connection is down succeeded")
			}
		}
		if n := len(s.fake.deliveries()); n != 1 {
			t.Fatalf("the connection that succeeded was delivered %d times, want 1", n)
		}
		flaky.fail = nil
		got, err := s.cms.RedeliverSubmission(s.ctx(), "two", id)
		if err != nil || got.FinalizedAt == nil {
			t.Fatalf("redelivery = %+v, %v", got, err)
		}
		if len(s.fake.deliveries()) != 1 || len(flaky.deliveries()) != 1 {
			t.Fatalf("deliveries = %d and %d, want 1 and 1", len(s.fake.deliveries()), len(flaky.deliveries()))
		}
	})
}

func TestRedeliveryKeepsTheFilesMovedToTheAssets(t *testing.T) {
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s, flaky, u := newTwoConnectionSite(t, driver)
		flaky.fail = errors.New("down")
		id := submitTwo(t, s)

		stored, _ := s.cms.Submission(s.ctx(), "two", id)
		list := uploadList(t, stored.Data["cv"])
		if len(list) != 1 || list[0]["path"] != "forms/two/cv.txt" {
			t.Fatalf("the moved path was not kept: %#v", stored.Data["cv"])
		}
		for range 2 {
			_, _ = s.cms.RedeliverSubmission(s.ctx(), "two", id)
		}
		flaky.fail = nil
		if _, err := s.cms.RedeliverSubmission(s.ctx(), "two", id); err != nil {
			t.Fatal(err)
		}
		moves := 0
		for _, call := range u.Recorded() {
			if call == "move cv.txt" {
				moves++
			}
		}
		if moves != 1 {
			t.Fatalf("the file was moved to the assets %d times, want 1: %v", moves, u.Recorded())
		}
	})
}

func TestASubmissionWhoseFilesCannotBeMovedIsNotDeliveredWithoutThem(t *testing.T) {
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s, flaky, u := newTwoConnectionSite(t, driver)
		u.FinalizeErr = errors.New("the uploads disk is gone")
		id := submitTwo(t, s)
		stored, _ := s.cms.Submission(s.ctx(), "two", id)
		if stored.FinalizedAt != nil || len(s.fake.deliveries()) != 0 || len(flaky.deliveries()) != 0 {
			t.Fatalf("delivered without its files: %+v", stored)
		}
		u.FinalizeErr = nil
		got, err := s.cms.RedeliverSubmission(s.ctx(), "two", id)
		if err != nil || got.FinalizedAt == nil || len(s.fake.deliveries()) != 1 || len(flaky.deliveries()) != 1 {
			t.Fatalf("redelivery = %+v, %v", got, err)
		}
	})
}

func TestTwoRedeliveriesAtOnceDeliverOnce(t *testing.T) {
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s, flaky, _ := newTwoConnectionSite(t, driver)
		flaky.fail = errors.New("down")
		id := submitTwo(t, s)
		flaky.fail = nil

		inside, release := make(chan struct{}), make(chan struct{})
		var once sync.Once
		flaky.block = func() {
			once.Do(func() { close(inside) })
			<-release
		}
		var wg sync.WaitGroup
		var first error
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, first = s.cms.RedeliverSubmission(s.ctx(), "two", id)
		}()
		<-inside
		_, err := s.cms.RedeliverSubmission(s.ctx(), "two", id)
		if _, ok := err.(*skriveri.FormDeliveryError); !ok {
			t.Errorf("a redelivery during another = %v, want a *FormDeliveryError", err)
		}
		close(release)
		wg.Wait()
		if first != nil {
			t.Fatalf("the first redelivery: %v", first)
		}
		if len(flaky.deliveries()) != 1 || len(s.fake.deliveries()) != 1 {
			t.Fatalf("deliveries = %d and %d, want 1 and 1", len(s.fake.deliveries()), len(flaky.deliveries()))
		}
		// Marking it as not spam, now that it is delivered, sends nothing.
		if _, err := s.cms.MarkSubmission(s.ctx(), "two", id, true); err != nil {
			t.Fatal(err)
		}
		if _, err := s.cms.MarkSubmission(s.ctx(), "two", id, false); err != nil {
			t.Fatal(err)
		}
		if len(flaky.deliveries()) != 1 {
			t.Fatalf("flagging and unflagging delivered again: %d", len(flaky.deliveries()))
		}
	})
}

// blockFirst makes c's first delivery wait until release is closed, and
// closes inside once it waits; later deliveries do not wait.
func blockFirst(c *fakeConnector) (inside, release chan struct{}) {
	inside, release = make(chan struct{}), make(chan struct{})
	var once sync.Once
	c.block = func() {
		first := false
		once.Do(func() {
			first = true
			close(inside)
		})
		if first {
			<-release
		}
	}

	return inside, release
}

func TestARedeliveryDuringTheFirstDispatchIsRefused(t *testing.T) {
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s, flaky, _ := newTwoConnectionSite(t, driver)
		inside, release := blockFirst(flaky)
		var wg sync.WaitGroup
		var submitted error
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, submitted = s.cms.SubmitForm(s.ctx(), "two", skriveri.FormInput{
				Data:  map[string]any{"name": "Ada"},
				Files: map[string][]skriveri.FormFile{"cv": {formFile("cv.txt", "hello")}},
			})
		}()
		<-inside
		// The submission is stored, and its first connection sent, while
		// the second waits.
		list := s.listed(t, "two", skriveri.SubmissionFilter{})
		if len(list) != 1 {
			t.Fatalf("stored %d submissions, want 1", len(list))
		}
		id := list[0].ID
		_, err := s.cms.RedeliverSubmission(s.ctx(), "two", id)
		var derr *skriveri.FormDeliveryError
		if !errors.As(err, &derr) {
			t.Errorf("a redelivery during the first dispatch = %v, want a *FormDeliveryError", err)
		}
		_, err = s.cms.MarkSubmission(s.ctx(), "two", id, true)
		if !errors.As(err, &derr) {
			t.Errorf("marking as spam during the first dispatch = %v, want a *FormDeliveryError", err)
		}
		close(release)
		wg.Wait()
		if submitted != nil {
			t.Fatalf("SubmitForm: %v", submitted)
		}
		if len(s.fake.deliveries()) != 1 || len(flaky.deliveries()) != 1 {
			t.Fatalf("deliveries = %d and %d, want 1 and 1", len(s.fake.deliveries()), len(flaky.deliveries()))
		}
		stored, err := s.cms.Submission(s.ctx(), "two", id)
		if err != nil || stored.FinalizedAt == nil || stored.Spam() || len(stored.Dispatched) != 2 {
			t.Fatalf("stored = %+v, %v; want both dispatched, finalized, not spam", stored, err)
		}
	})
}

func TestMarkingASubmissionDuringARedeliveryIsRefused(t *testing.T) {
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s, flaky, _ := newTwoConnectionSite(t, driver)
		flaky.fail = errors.New("down")
		id := submitTwo(t, s)
		flaky.fail = nil
		inside, release := blockFirst(flaky)
		var wg sync.WaitGroup
		var redelivered error
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, redelivered = s.cms.RedeliverSubmission(s.ctx(), "two", id)
		}()
		<-inside
		_, err := s.cms.MarkSubmission(s.ctx(), "two", id, true)
		var derr *skriveri.FormDeliveryError
		if !errors.As(err, &derr) {
			t.Errorf("marking as spam during a redelivery = %v, want a *FormDeliveryError", err)
		}
		close(release)
		wg.Wait()
		if redelivered != nil {
			t.Fatalf("the redelivery: %v", redelivered)
		}
		stored, err := s.cms.Submission(s.ctx(), "two", id)
		if err != nil || stored.FinalizedAt == nil || len(stored.Dispatched) != 2 {
			t.Fatalf("stored = %+v, %v; want both dispatched and finalized", stored, err)
		}
		// Once the redelivery is done, marking it works, and keeps what
		// the redelivery recorded.
		got, err := s.cms.MarkSubmission(s.ctx(), "two", id, true)
		if err != nil || !got.Spam() || got.FinalizedAt == nil || len(got.Dispatched) != 2 {
			t.Fatalf("marking after the redelivery = %+v, %v", got, err)
		}
		if len(s.fake.deliveries()) != 1 || len(flaky.deliveries()) != 1 {
			t.Fatalf("deliveries = %d and %d, want 1 and 1", len(s.fake.deliveries()), len(flaky.deliveries()))
		}
	})
}

func TestASubmissionThatCannotBeClaimedIsKeptWithoutDispatching(t *testing.T) {
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		// The cache that holds the claims does not answer.
		s := newFormSite(t, driver, formOptions{noContact: true, env: map[string]string{
			"CACHE_STORE": "redis",
			"REDIS_URL":   "redis://127.0.0.1:1?dial_timeout=50ms&max_retries=-1",
		}})
		var warnings []string
		var mu sync.Mutex
		skriveri.SetWarn(s.cms, func(msg string) {
			mu.Lock()
			defer mu.Unlock()
			warnings = append(warnings, msg)
		})
		s.saveForm(t, "contact", contactYAML)
		sub, err := s.cms.SubmitForm(s.ctx(), "contact", validContact())
		if err != nil {
			t.Fatalf("SubmitForm: %v", err)
		}
		if n := len(s.fake.deliveries()); n != 0 {
			t.Fatalf("an unclaimed submission was delivered %d times", n)
		}
		stored, err := s.cms.Submission(s.ctx(), "contact", sub.ID)
		if err != nil || stored.FinalizedAt != nil || len(stored.Dispatched) != 0 {
			t.Fatalf("stored = %+v, %v; want kept, not dispatched", stored, err)
		}
		mu.Lock()
		defer mu.Unlock()
		want := "skriveri:submission:redeliver contact " + sub.ID
		found := false
		for _, w := range warnings {
			found = found || strings.Contains(w, want)
		}
		if !found {
			t.Errorf("no warning says to run %q: %q", want, warnings)
		}
	})
}

func TestDoctorNamesStoredSubmissionsThatWereNotDispatched(t *testing.T) {
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := newFormSite(t, driver, formOptions{})
		repo := s.repo(t)
		now := time.Now().UTC().Truncate(time.Second)
		finalized := now.Add(-time.Hour)
		save := func(sub *content.Submission) *content.Submission {
			t.Helper()
			sub.Form = "contact"
			sub.Data = map[string]any{"name": "Ada", "email": "ada@example.com", "message": "Hello."}
			if err := repo.Save(s.ctx(), sub); err != nil {
				t.Fatal(err)
			}
			return sub
		}
		// Written to the store alone, as another process that could not
		// reach the cache would leave it: nothing in this process, nor in
		// its cache, recorded a failure.
		stuck := save(&content.Submission{CreatedAt: now.Add(-2 * time.Hour)})
		inSite := save(&content.Submission{Site: "no", CreatedAt: now.Add(-3 * time.Hour)})
		recent := save(&content.Submission{CreatedAt: now.Add(-time.Minute)})
		done := save(&content.Submission{CreatedAt: now.Add(-2 * time.Hour), FinalizedAt: &finalized})
		spam := save(&content.Submission{Status: content.SubmissionSpam, CreatedAt: now.Add(-2 * time.Hour)})
		fake := save(&content.Submission{Fake: true, CreatedAt: now.Add(-2 * time.Hour)})

		var messages []string
		for _, p := range s.cms.Problems(s.ctx()) {
			messages = append(messages, p.Message)
		}
		all := strings.Join(messages, "\n")
		for _, sub := range []*content.Submission{stuck, inSite} {
			if want := "skriveri:submission:redeliver contact " + sub.ID; !strings.Contains(all, want) {
				t.Errorf("the problems do not say to run %q:\n%s", want, all)
			}
		}
		for name, sub := range map[string]*content.Submission{"a recent": recent, "a finalized": done, "a spam": spam, "a fake": fake} {
			if strings.Contains(all, sub.ID) {
				t.Errorf("the problems name %s submission:\n%s", name, all)
			}
		}

		// Once redelivered, it is reported no more.
		if _, err := s.cms.RedeliverSubmission(s.ctx(), "contact", stuck.ID); err != nil {
			t.Fatal(err)
		}
		for _, p := range s.cms.Problems(s.ctx()) {
			if strings.Contains(p.Message, stuck.ID) {
				t.Errorf("a redelivered submission is still reported: %s", p.Message)
			}
		}
	})
}
