package skriveri_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri"
	"github.com/caskstack/skriveri/content"
)

// submitCaught submits and reports the verdict of a submission that is
// answered as a success: the *content.SpamError, or nil for a submission
// that was accepted.
func submitCaught(t testing.TB, s *formSite, in skriveri.FormInput) *content.SpamError {
	t.Helper()
	_, err := s.cms.SubmitForm(s.ctx(), "contact", in)
	var spam *content.SpamError
	if errors.As(err, &spam) {
		return spam
	}
	if err != nil {
		t.Fatalf("SubmitForm: %v", err)
	}

	return nil
}

// checker is an extension that checks submissions with a function.
type checker struct {
	name string
	fn   func(ctx context.Context, c *skriveri.SubmissionCheck) error

	mu   sync.Mutex
	runs int
}

func (c *checker) ExtensionName() string { return c.name }

func (c *checker) CheckSubmission(ctx context.Context, check *skriveri.SubmissionCheck) error {
	c.mu.Lock()
	c.runs++
	c.mu.Unlock()
	if c.fn == nil {
		return nil
	}

	return c.fn(ctx, check)
}

func (c *checker) ran() int {
	c.mu.Lock()
	defer c.mu.Unlock()

	return c.runs
}

func TestASubmissionCheckerSeesTheSubmissionAndCanFailIt(t *testing.T) {
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		var seen *skriveri.SubmissionCheck
		c := &checker{name: "captcha", fn: func(_ context.Context, c *skriveri.SubmissionCheck) error {
			seen = &skriveri.SubmissionCheck{Form: c.Form, Data: c.Data, Extra: c.Extra}
			if c.Extra["captcha"] != "ok" {
				c.Fail(content.FieldError{Field: "captcha", Rule: "captcha", Message: "Solve the CAPTCHA."})
			}

			return nil
		}}
		s := newFormSite(t, driver, formOptions{exts: []skriveri.Extension{c}})

		in := validContact()
		in.Extra = map[string]string{"captcha": "nope"}
		_, err := s.cms.SubmitForm(s.ctx(), "contact", in)
		if got := fieldRules(err); len(got) != 1 || got[0] != "captcha:captcha" {
			t.Fatalf("failing check: %v (%v)", err, got)
		}
		if seen == nil || seen.Form.Handle != "contact" || seen.Data["name"] != "Ada" || seen.Extra["captcha"] != "nope" {
			t.Errorf("the checker saw %+v", seen)
		}
		if n := len(s.listed(t, "contact", skriveri.SubmissionFilter{})); n != 0 {
			t.Errorf("a failed submission was kept: %d", n)
		}

		// The checker's problems are listed with those of the validation.
		in = skriveri.FormInput{Data: map[string]any{"name": "Ada"}, Extra: map[string]string{"captcha": "nope"}}
		_, err = s.cms.SubmitForm(s.ctx(), "contact", in)
		got := strings.Join(fieldRules(err), ",")
		if !strings.Contains(got, "captcha:captcha") || !strings.Contains(got, "email:required") {
			t.Errorf("problems = %s, want the checker's and the validation's", got)
		}

		in.Data = validContact().Data
		in.Extra = map[string]string{"captcha": "ok"}
		s.submit(t, in)
		if seen.Extra["captcha"] != "ok" {
			t.Errorf("Extra = %v", seen.Extra)
		}
		subs := s.listed(t, "contact", skriveri.SubmissionFilter{})
		if len(subs) != 1 {
			t.Fatalf("kept %d", len(subs))
		}
		if strings.Contains(subs[0].Data["message"].(string), "captcha") || len(subs[0].Data) != 3 {
			t.Errorf("stored data = %v", subs[0].Data)
		}
	})
}

func TestACheckerCanDiscardOrMarkSpamAndDiscardWins(t *testing.T) {
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		first := &checker{name: "first", fn: func(_ context.Context, c *skriveri.SubmissionCheck) error {
			switch c.Data["message"] {
			case "discard":
				c.Discard("filter")
			case "spam":
				c.MarkSpam("filter")
			case "both":
				c.MarkSpam("filter")
				c.Fail(content.FieldError{Field: "message", Rule: "x", Message: "x"})
			}

			return nil
		}}
		second := &checker{name: "second", fn: func(_ context.Context, c *skriveri.SubmissionCheck) error {
			if c.Data["message"] == "both" || c.Data["message"] == "discard" {
				c.Discard("second")
			}

			return nil
		}}
		l := &listener{}
		s := newFormSite(t, driver, formOptions{exts: []skriveri.Extension{first, second, l}})

		msg := func(m string) skriveri.FormInput {
			in := validContact()
			in.Data["message"] = m
			return in
		}

		submitCaught(t, s, msg("discard"))
		if n := len(s.listed(t, "contact", skriveri.SubmissionFilter{})) + len(s.listed(t, "contact", skriveri.SubmissionFilter{Status: "spam"})); n != 0 {
			t.Errorf("a discarded submission was kept: %d", n)
		}
		if second.ran() != 0 {
			t.Errorf("the checker after a discard ran %d times", second.ran())
		}

		// Spam is kept as spam, answered as a success, and never sent on.
		submitCaught(t, s, msg("spam"))
		spam := s.listed(t, "contact", skriveri.SubmissionFilter{Status: "spam"})
		if len(spam) != 1 || len(s.fake.deliveries()) != 0 || l.count() != 0 {
			t.Errorf("spam = %d, deliveries = %d, listener = %d", len(spam), len(s.fake.deliveries()), l.count())
		}
		if len(s.listed(t, "contact", skriveri.SubmissionFilter{})) != 0 {
			t.Error("spam is listed as submitted")
		}

		// Spam wins over failing.
		submitCaught(t, s, msg("both"))
		if n := len(s.listed(t, "contact", skriveri.SubmissionFilter{Status: "spam"})); n != 1 {
			t.Errorf("spam kept = %d, want 1 (a discard of the next checker drops the second)", n)
		}

		s.submit(t, msg("fine"))
		if len(s.fake.deliveries()) != 1 || l.count() != 1 {
			t.Errorf("deliveries = %d, listener = %d", len(s.fake.deliveries()), l.count())
		}
	})
}

func TestACheckerErrorStopsTheSubmission(t *testing.T) {
	boom := errors.New("filter is down")
	c := &checker{name: "filter", fn: func(context.Context, *skriveri.SubmissionCheck) error { return boom }}
	s := newFormSite(t, nil, formOptions{exts: []skriveri.Extension{c}})
	_, err := s.cms.SubmitForm(s.ctx(), "contact", validContact())
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v, want the checker's", err)
	}
	if len(s.listed(t, "contact", skriveri.SubmissionFilter{})) != 0 {
		t.Error("a submission was kept")
	}
}

func TestAHoneypotSkipsTheCheckers(t *testing.T) {
	c := &checker{name: "filter"}
	s := newFormSite(t, nil, formOptions{exts: []skriveri.Extension{c}})
	in := validContact()
	in.Honeypot = "bot"
	submitCaught(t, s, in)
	if c.ran() != 0 {
		t.Errorf("checker ran %d times for honeypot spam", c.ran())
	}
}

func TestAListenerErrorDoesNotFailTheSubmissionAndShowsInProblems(t *testing.T) {
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		l := &listener{err: errors.New("audit log is full")}
		s := newFormSite(t, driver, formOptions{exts: []skriveri.Extension{l}})
		var warned []string
		skriveri.SetWarn(s.cms, func(m string) { warned = append(warned, m) })

		sub := s.submit(t, validContact())
		if sub == nil || len(s.listed(t, "contact", skriveri.SubmissionFilter{})) != 1 {
			t.Fatal("the submission was not accepted")
		}
		if l.count() != 1 || len(warned) != 1 || !strings.Contains(warned[0], "audit log is full") {
			t.Errorf("listener = %d, warned = %v", l.count(), warned)
		}
		// What the extension said may hold a visitor's text, so it is in the
		// log and not in the problems.
		if p := problemsText(s); strings.Contains(p, "audit log is full") || !strings.Contains(p, "listener") {
			t.Errorf("problems = %q", p)
		}

		// Only the last ten are kept.
		for range 12 {
			s.submit(t, validContact())
		}
		n := strings.Count(problemsText(s), "failed handling it")
		if n != 10 {
			t.Errorf("%d failures listed, want the last 10", n)
		}
	})
}

// provider is an extension that adds form connectors.
type provider struct {
	name string
	list []skriveri.FormConnector
}

func (p *provider) ExtensionName() string                    { return p.name }
func (p *provider) FormConnectors() []skriveri.FormConnector { return p.list }

func TestAnExtensionAddsFormConnectors(t *testing.T) {
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		slack := newFakeConnector("slack")
		s := newFormSite(t, driver, formOptions{exts: []skriveri.Extension{&provider{name: "slack", list: []skriveri.FormConnector{slack}}}})
		if _, ok := s.cms.FormConnector("slack"); !ok {
			t.Fatal("the extension's connector is not registered")
		}
		if got := len(s.cms.FormConnectors()); got != 4 {
			t.Errorf("connectors = %d, want email, webhook, fake and slack", got)
		}
		s.saveForm(t, "ping", `title: Ping
sections:
  - fields:
      - {handle: note, type: text, display: Note}
connections:
  slack:
    - {id: s1, label: ops}
`)
		if _, err := s.cms.SubmitForm(s.ctx(), "ping", skriveri.FormInput{Data: map[string]any{"note": "hi"}}); err != nil {
			t.Fatal(err)
		}
		if len(slack.deliveries()) != 1 {
			t.Errorf("slack got %d deliveries", len(slack.deliveries()))
		}
		if p := problemsText(s); p != "" {
			t.Errorf("problems = %q", p)
		}
	})
}

func TestADuplicateConnectorHandleIsReported(t *testing.T) {
	other := newFakeConnector("fake")
	s := newFormSite(t, nil, formOptions{exts: []skriveri.Extension{&provider{name: "dupe", list: []skriveri.FormConnector{other}}}})
	if p := problemsText(s); !strings.Contains(p, `"fake"`) || !strings.Contains(p, "dupe") {
		t.Errorf("problems = %q, want the clash naming the handle and the extension", p)
	}
	// The first wins.
	if c, _ := s.cms.FormConnector("fake"); c != skriveri.FormConnector(s.fake) {
		t.Error("the configured connector lost")
	}
}

// configurer is an extension that adds settings to forms.
type configurer struct{}

func (configurer) ExtensionName() string { return "seo" }
func (configurer) FormConfigFields(string) []skriveri.FormConfigSection {
	return []skriveri.FormConfigSection{{Display: "SEO", Fields: []content.Field{
		{Handle: "tag", Type: "text", Display: "Tag", Required: true},
		{Handle: "weight", Type: "integer", Display: "Weight"},
	}}}
}

func TestAnExtensionAddsFormSettings(t *testing.T) {
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := newFormSite(t, driver, formOptions{exts: []skriveri.Extension{configurer{}}, noContact: true})
		ctx := s.ctx()
		if secs := s.cms.FormConfigSections(""); len(secs) != 1 || secs[0].Display != "SEO" {
			t.Fatalf("sections = %+v", secs)
		}

		bad := parseForm(t, "contact", contactYAML)
		bad.Config = map[string]any{"weight": 3}
		err := s.cms.SaveForm(ctx, bad, true)
		if err == nil || !strings.Contains(err.Error(), "tag is required") {
			t.Fatalf("missing setting: %v", err)
		}

		bad.Config = map[string]any{"tag": "x", "colour": "red"}
		if err := s.cms.SaveForm(ctx, bad, true); err == nil || !strings.Contains(err.Error(), "colour") {
			t.Fatalf("unknown setting: %v", err)
		}

		good := parseForm(t, "contact", contactYAML)
		good.Config = map[string]any{"tag": "hello", "weight": 4}
		if err := s.cms.SaveForm(ctx, good, true); err != nil {
			t.Fatal(err)
		}
		saved, _ := s.cms.Form(ctx, "contact")
		if saved.Config["tag"] != "hello" || saved.Config["weight"] != 4 {
			t.Errorf("config = %#v, want it normalised", saved.Config)
		}
	})
}

func TestFormSettingsAreRefusedWhenNoExtensionDescribesThem(t *testing.T) {
	s := newFormSite(t, nil, formOptions{noContact: true})
	f := parseForm(t, "contact", contactYAML)
	f.Config = map[string]any{"tag": "x"}
	if err := s.cms.SaveForm(s.ctx(), f, true); err == nil || !strings.Contains(err.Error(), "tag") {
		t.Fatalf("err = %v", err)
	}
}

// --- Problems ---

func TestProblemsListFormFilesThatAreInvalidOrUnreadable(t *testing.T) {
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := newFormSite(t, driver, formOptions{forms: map[string]string{
			"broken.yaml": "title: [unclosed\n",
			"empty.yaml":  "title: Empty\nsections:\n  - fields:\n      - {handle: a, type: nonsense, display: A}\n",
		}})
		p := problemsText(s)
		for _, want := range []string{"broken.yaml", "empty.yaml", "nonsense"} {
			if !strings.Contains(p, want) {
				t.Errorf("problems lack %q:\n%s", want, p)
			}
		}
		if strings.Contains(p, "contact.yaml") {
			t.Errorf("the good form is reported:\n%s", p)
		}
	})
}

func TestProblemsListConnectionsToUnregisteredOrFailingConnectors(t *testing.T) {
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := newFormSite(t, driver, formOptions{forms: map[string]string{"ghost.yaml": `title: Ghost
sections:
  - fields:
      - {handle: note, type: text, display: Note}
connections:
  carrier-pigeon:
    - {id: p1}
  fake:
    - {id: f1, colour: red}
`}})
		p := problemsText(s)
		if !strings.Contains(p, "carrier-pigeon") || !strings.Contains(p, "colour") {
			t.Errorf("problems:\n%s", p)
		}
		if !strings.Contains(p, "ghost") {
			t.Errorf("problems do not name the form:\n%s", p)
		}
	})
}

// readyConnector is a connector that can be not set up.
type readyConnector struct {
	*fakeConnector
}

func (readyConnector) Configured() (bool, string) { return false, "set SKRIVERI_FAKE_KEY" }

func TestProblemsListAConnectorThatIsNotSetUp(t *testing.T) {
	c := readyConnector{newFakeConnector("keyed")}
	s := newFormSite(t, nil, formOptions{exts: []skriveri.Extension{&provider{name: "keyed", list: []skriveri.FormConnector{c}}}, noContact: true})
	s.saveForm(t, "contact", contactYAML+"  keyed:\n    - {id: k1}\n")
	if p := problemsText(s); !strings.Contains(p, "SKRIVERI_FAKE_KEY") {
		t.Errorf("problems = %q", p)
	}
}

func TestProblemsListReferencesThatNameNoField(t *testing.T) {
	form := newFakeConnector("tmpl")
	form.settings = []content.Field{
		{Handle: "body", Type: "textarea", Display: "Body"},
		{Handle: "to", Type: "text", Display: "To"},
	}
	s2 := newFormSite(t, nil, formOptions{
		configure: func(c *skriveri.Config) { c.FormConnectors = append(c.FormConnectors, form) },
		noContact: true,
	})
	s2.saveForm(t, "contact", contactYAML+`  tmpl:
    - {id: t1, body: "Hello {{name}}, re {{subject}}", to: "field:phone"}
`)
	p := problemsText(s2)
	if !strings.Contains(p, "subject") || !strings.Contains(p, "phone") {
		t.Errorf("problems = %q, want both unknown references", p)
	}
	if strings.Contains(p, `"name"`) || strings.Contains(p, "{{name}}") {
		t.Errorf("a real field is reported: %q", p)
	}
}

func TestProblemsAreEmptyForHealthyForms(t *testing.T) {
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := newFormSite(t, driver, formOptions{})
		s.submit(t, validContact())
		if p := problemsText(s); p != "" {
			t.Fatalf("problems = %q", p)
		}
	})
}

func TestProblemsListAnUnreadableSubmissionFile(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "subs")
	s := newFormSite(t, nil, formOptions{env: map[string]string{"SKRIVERI_SUBMISSIONS_PATH": dir}})
	s.submit(t, validContact())
	var file string
	filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(p, ".yaml") {
			file = p
		}
		return nil
	})
	if file == "" {
		t.Fatal("no submission file")
	}
	if err := os.WriteFile(file, []byte("id: [broken\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if p := problemsText(s); !strings.Contains(p, "left out of the lists") {
		t.Errorf("problems = %q", p)
	}
}
