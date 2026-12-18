package skriveri_test

import (
	"errors"
	"sync"
	"testing"

	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri"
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
