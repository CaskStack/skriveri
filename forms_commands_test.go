package skriveri_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri"
	"github.com/caskstack/skriveri/content"
)

// failure is the JSON a command prints for an error.
type failure struct {
	Error map[string]any `json:"error"`
}

// fails runs a command that must fail with an exit status, and returns its
// JSON error.
func fails(t *testing.T, s *formSite, line string, exit int, code string) map[string]any {
	t.Helper()
	res := s.Command(line + " --json").AssertExitCode(exit)
	got := decode[failure](t, res).Error
	if got["code"] != code || got["message"] == "" || !strings.HasPrefix(got["message"].(string), "skriveri: ") {
		t.Fatalf("%s: error = %v, want code %s", line, got, code)
	}

	return got
}

func TestTheFormsAndFormCommands(t *testing.T) {
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := newFormSite(t, driver, formOptions{})
		s.submit(t, validContact())
		for range 2 {
			if _, err := s.cms.GenerateSubmission(s.ctx(), "contact", false); err != nil {
				t.Fatal(err)
			}
		}
		spam := s.submit(t, validContact())
		if _, err := s.cms.MarkSubmission(s.ctx(), "contact", spam.ID, true); err != nil {
			t.Fatal(err)
		}
		s.saveForm(t, "empty", "title: Empty\nstore: false\nfields:\n  - {handle: a, type: text}\nconnections:\n  fake:\n    - {id: c1, label: x}\n")

		list := decode[[]map[string]any](t, s.Command("skriveri:forms --json").AssertSuccessful())
		if len(list) != 2 || list[0]["handle"] != "contact" {
			t.Fatalf("forms = %v", list)
		}
		c := list[0]
		if c["title"] != "Contact" || c["submissions"] != float64(3) || c["spam"] != float64(1) || c["fake"] != float64(2) ||
			c["fields"] != float64(5) || c["stores"] != true || c["latest"] == nil || c["connections"].(map[string]any)["fake"] != float64(1) {
			t.Errorf("contact = %v", c)
		}
		// counts repeats them in the shape list_forms has over MCP, with fake added.
		if n, _ := c["counts"].(map[string]any); n["submitted"] != float64(3) || n["spam"] != float64(1) || n["fake"] != float64(2) || n["latest_at"] == nil {
			t.Errorf("contact counts = %v", c["counts"])
		}
		if e := list[1]; e["stores"] != false || e["submissions"] != float64(0) || e["latest"] != nil || e["counts"].(map[string]any)["submitted"] != float64(0) || e["counts"].(map[string]any)["latest_at"] != nil {
			t.Errorf("empty = %v", e)
		}
		s.Command("skriveri:forms").AssertSuccessful().AssertOutputContains("Contact").AssertOutputContains("not kept").AssertOutputContains("fake 1")

		shown := decode[map[string]any](t, s.Command("skriveri:form contact --json").AssertSuccessful())
		def := shown["definition"].(map[string]any)
		if shown["form"].(map[string]any)["handle"] != "contact" || def["title"] != "Contact" || len(def["sections"].([]any)) != 1 {
			t.Errorf("form = %v", shown)
		}
		schema := shown["schema"].(map[string]any)
		if schema["properties"].(map[string]any)["email"] == nil {
			t.Errorf("schema = %v", schema)
		}
		s.Command("skriveri:form contact").AssertSuccessful().
			AssertOutputContains("3 submitted, 1 spam, 2 fake").
			AssertOutputContains("skriveri::form").
			AssertOutputContains("company").AssertOutputContains("fake")

		got := fails(t, s, "skriveri:form nope", 1, "form_not_found")
		if forms := got["forms"].([]any); len(forms) != 2 || !strings.Contains(got["message"].(string), "contact, empty") {
			t.Errorf("error = %v", got)
		}
		s.Command("skriveri:form nope").AssertExitCode(1).AssertErrorOutputContains("use one of contact, empty")
		fails(t, s, "skriveri:form", 2, "invalid_arguments")
	})
}

func TestTheFormFieldTypesCommand(t *testing.T) {
	t.Parallel()
	s := newFormSite(t, nil, formOptions{noContact: true})
	list := decode[[]map[string]any](t, s.Command("skriveri:form:fieldtypes --json").AssertSuccessful())
	byName := map[string]map[string]any{}
	for _, ty := range list {
		byName[ty["name"].(string)] = ty
	}
	for _, name := range []string{"text", "textarea", "email", "select", "upload", "heading"} {
		if byName[name] == nil {
			t.Fatalf("no type %s in %d types", name, len(list))
		}
	}
	if byName["text"]["input"] != true || byName["heading"]["input"] != false || !strings.Contains(byName["text"]["description"].(string), "Takes") {
		t.Errorf("types = %v / %v", byName["text"], byName["heading"])
	}
	if _, ok := byName["select"]["config_keys"].([]any); !ok {
		t.Errorf("select config keys = %v", byName["select"]["config_keys"])
	}
	s.Command("skriveri:form:fieldtypes").AssertSuccessful().AssertOutputContains("textarea").AssertOutputContains("Config keys")
}

func TestMakeForm(t *testing.T) {
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := newFormSite(t, driver, formOptions{noContact: true})

		// By default: name, email, message; --to adds an email connection
		// that replies to the visitor.
		made := decode[map[string]any](t, s.Command("skriveri:make:form contact --to=hello@example.com --json").AssertSuccessful())
		conn := made["connection"].(map[string]any)
		if conn["added"] != true || conn["connector"] != "email" {
			t.Errorf("connection = %v", conn)
		}
		if made["paste"] != `{{template "skriveri::form" (skriveriForm "contact")}}` || made["submissions"] == "" || made["path"] == "" {
			t.Errorf("made = %v", made)
		}
		f, err := s.cms.Form(s.ctx(), "contact")
		if err != nil || len(f.InputFields(s.cms.FormFieldTypes())) != 3 || f.Title != "Contact" || len(f.Connections["email"]) != 1 {
			t.Fatalf("form = %+v, %v", f, err)
		}
		s.Command("skriveri:make:form contact").AssertExitCode(1)
		fails(t, s, "skriveri:make:form contact", 1, "exists")

		s.Command("skriveri:make:form quote --title=Quote").AssertSuccessful().
			AssertErrorOutputContains("skriveri::form").AssertErrorOutputContains("Submissions are kept in").
			AssertErrorOutputContains("sends submissions nowhere")

		// --fields, validated against the registry.
		s.Command(`skriveri:make:form survey --fields=name:name,phone:phone,note:textarea --json`).AssertSuccessful()
		got, err := s.cms.Form(s.ctx(), "survey")
		if err != nil || len(got.InputFields(s.cms.FormFieldTypes())) != 3 {
			t.Fatalf("survey = %+v, %v", got, err)
		}
		bad := fails(t, s, "skriveri:make:form odd --fields=a:nonesuch", 2, "invalid_arguments")
		if !strings.Contains(bad["message"].(string), "textarea") {
			t.Errorf("message = %v", bad["message"])
		}
		fails(t, s, "skriveri:make:form odd --fields=nocolon", 2, "invalid_arguments")
		fails(t, s, "skriveri:make:form odd --fields=a:text,a:text", 2, "invalid_arguments")
		fails(t, s, "skriveri:make:form Bad", 2, "invalid_arguments")
		fails(t, s, "skriveri:make:form", 2, "invalid_arguments")
		if _, err := s.cms.Form(s.ctx(), "odd"); err == nil {
			t.Error("a refused form was written")
		}
	})
}

// TestMakeFormAddsAnEmailConnection checks the connection --to writes
// against the email connector's own settings.
func TestMakeFormAddsAnEmailConnection(t *testing.T) {
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := newFormSite(t, driver, formOptions{noContact: true})
		res := s.Command("skriveri:make:form contact --to=hello@example.com")
		res.AssertSuccessful().AssertErrorOutputContains("hello@example.com").AssertErrorOutputContains("MAIL_MAILER=log")
		f, err := s.cms.Form(s.ctx(), "contact")
		if err != nil || len(f.Connections["email"]) != 1 {
			t.Fatalf("form = %+v, %v", f, err)
		}
		conn := f.Connections["email"][0]
		if conn["id"] == "" || conn["id"] == nil || fmt.Sprint(conn["reply_to"]) != "[field:email]" {
			t.Errorf("connection = %v", conn)
		}
		if err := s.cms.ValidateForm(s.ctx(), f); err != nil {
			t.Errorf("the form make:form wrote is not valid: %v", err)
		}
	})
}

func TestSubmitSubmissionsAndTheirCommands(t *testing.T) {
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := newFormSite(t, driver, formOptions{})
		okLine := "skriveri:form:submit contact name=Ada email=ada@example.com message=Hi topic=sales company=Acme"

		// A dry run validates only.
		dry := decode[map[string]any](t, s.Command(okLine+" --dry-run --json").AssertSuccessful())
		if dry["dry_run"] != true || dry["valid"] != true || dry["submission"] != nil {
			t.Errorf("dry = %v", dry)
		}
		if got := s.listed(t, "contact", skriveri.SubmissionFilter{}); len(got) != 0 {
			t.Fatalf("a dry run stored %d", len(got))
		}
		s.Command(okLine + " --dry-run").AssertSuccessful().AssertErrorOutputContains("Nothing was submitted")

		done := decode[map[string]any](t, s.Command(okLine+" --json").AssertSuccessful())
		sub := done["submission"].(map[string]any)
		if done["stored"] != true || sub["data"].(map[string]any)["company"] != "Acme" || sub["status"] != "submitted" || sub["fake"] != false {
			t.Fatalf("submitted = %v", done)
		}
		id := sub["id"].(string)
		if len(s.fake.deliveries()) != 1 {
			t.Errorf("deliveries = %d", len(s.fake.deliveries()))
		}
		s.Command("skriveri:form:submit contact name=Bo email=bo@example.com message=Yo").AssertSuccessful().AssertErrorOutputContains("as submission")

		// Errors: every problem at once, with fields; unknown keys; bad pairs.
		bad := fails(t, s, "skriveri:form:submit contact name=Ada email=nope", 1, "validation_failed")
		errs := bad["errors"].([]any)
		if len(errs) < 2 {
			t.Errorf("errors = %v", errs)
		}
		fails(t, s, "skriveri:form:submit contact name=Ada --dry-run", 1, "validation_failed")
		unknown := fails(t, s, "skriveri:form:submit contact nope=1", 2, "invalid_arguments")
		if !strings.Contains(unknown["message"].(string), "email") {
			t.Errorf("message = %v", unknown["message"])
		}
		fails(t, s, "skriveri:form:submit contact name", 2, "invalid_arguments")
		fails(t, s, "skriveri:form:submit nope a=b", 1, "form_not_found")
		fails(t, s, "skriveri:form:submit", 2, "invalid_arguments")

		// A closed form refuses, with its own code.
		s.saveForm(t, "closed", "access: {close_at: 2000-01-01T00:00:00Z}\nfields:\n  - {handle: a, type: text}\n")
		fails(t, s, "skriveri:form:submit closed a=b", 1, "form_closed")

		// Repeated keys make lists.
		s.saveForm(t, "multi", "fields:\n  - {handle: toppings, type: checkboxes, config: {options: [x, y, z]}}\n")
		m := decode[map[string]any](t, s.Command("skriveri:form:submit multi toppings=x toppings=z --json").AssertSuccessful())
		if got := m["submission"].(map[string]any)["data"].(map[string]any)["toppings"].([]any); len(got) != 2 || got[0] != "x" || got[1] != "z" {
			t.Errorf("toppings = %v", got)
		}

		// skriveri:submissions.
		list := decode[map[string]any](t, s.Command("skriveri:submissions contact --json").AssertSuccessful())
		subs := list["submissions"].([]any)
		if len(subs) != 2 || list["pagination"].(map[string]any)["total"] != float64(2) || list["pagination"].(map[string]any)["limit"] != float64(25) {
			t.Fatalf("submissions = %v", list)
		}
		page := decode[map[string]any](t, s.Command("skriveri:submissions contact --limit=1 --offset=1 --json").AssertSuccessful())
		if got := page["submissions"].([]any); len(got) != 1 || got[0].(map[string]any)["id"] == subs[0].(map[string]any)["id"] || page["pagination"].(map[string]any)["offset"] != float64(1) {
			t.Errorf("page = %v", page)
		}
		s.Command("skriveri:submissions contact").AssertSuccessful().
			AssertOutputContains(id).AssertOutputContains("Your name").AssertOutputContains("Ada").AssertOutputContains("ada@example.com").
			AssertErrorOutputContains("Showing 1-2 of 2")
		fails(t, s, "skriveri:submissions contact --status=live", 2, "invalid_arguments")
		fails(t, s, "skriveri:submissions contact --limit=0", 2, "invalid_arguments")
		fails(t, s, "skriveri:submissions contact --limit=101", 2, "invalid_arguments")
		fails(t, s, "skriveri:submissions contact --offset=-1", 2, "invalid_arguments")
		fails(t, s, "skriveri:submissions nope", 1, "form_not_found")
		fails(t, s, "skriveri:submissions", 2, "invalid_arguments")
		empty := decode[map[string]any](t, s.Command("skriveri:submissions contact --status=spam --json").AssertSuccessful())
		if len(empty["submissions"].([]any)) != 0 {
			t.Errorf("spam = %v", empty)
		}
		s.Command("skriveri:submissions contact --status=spam").AssertSuccessful().AssertErrorOutputContains("no spam submissions")

		// skriveri:submission.
		one := decode[map[string]any](t, s.Command("skriveri:submission contact "+id+" --json").AssertSuccessful())
		fields := one["fields"].([]any)
		if one["id"] != id || one["untrusted"] != true || len(fields) != 5 || fields[0].(map[string]any)["label"] != "Your name" || one["received_at"] == "" {
			t.Fatalf("submission = %v", one)
		}
		s.Command("skriveri:submission contact " + id).AssertSuccessful().AssertOutputContains("Acme").AssertOutputContains("Sales")
		missing := fails(t, s, "skriveri:submission contact 01J00000000000000000000000", 1, "submission_not_found")
		if missing["form"] != "contact" || !strings.Contains(missing["message"].(string), `"contact"`) {
			t.Errorf("error = %v", missing)
		}
		fails(t, s, "skriveri:submission contact nonsense", 1, "submission_not_found")
		fails(t, s, "skriveri:submission nope "+id, 1, "form_not_found")
		fails(t, s, "skriveri:submission contact", 2, "invalid_arguments")

		// skriveri:submission:spam, and --not.
		marked := decode[map[string]any](t, s.Command("skriveri:submission:spam contact "+id+" --json").AssertSuccessful())
		if marked["status"] != "spam" {
			t.Errorf("marked = %v", marked)
		}
		spamList := decode[map[string]any](t, s.Command("skriveri:submissions contact --status=spam --json").AssertSuccessful())
		if len(spamList["submissions"].([]any)) != 1 {
			t.Errorf("spam = %v", spamList)
		}
		s.Command("skriveri:submission:spam contact " + id + " --not").AssertSuccessful().AssertErrorOutputContains("not spam")
		back := decode[map[string]any](t, s.Command("skriveri:submission:spam contact "+id+" --not --json").AssertSuccessful())
		if back["status"] != "submitted" {
			t.Errorf("back = %v", back)
		}
		fails(t, s, "skriveri:submission:spam contact 01J00000000000000000000000", 1, "submission_not_found")
		fails(t, s, "skriveri:submission:spam contact", 2, "invalid_arguments")

		// skriveri:submission:delete.
		s.Command("skriveri:submission:delete contact " + id).AssertSuccessful().AssertErrorOutputContains("Deleted submission")
		fails(t, s, "skriveri:submission:delete contact "+id, 1, "submission_not_found")
		fails(t, s, "skriveri:submission:delete nope "+id, 1, "form_not_found")
		fails(t, s, "skriveri:submission:delete", 2, "invalid_arguments")
		other := s.listed(t, "contact", skriveri.SubmissionFilter{})
		if len(other) != 1 {
			t.Fatalf("left %d", len(other))
		}
		del := decode[map[string]any](t, s.Command("skriveri:submission:delete contact "+other[0].ID+" --json").AssertSuccessful())
		if del["deleted"] != true || del["id"] != other[0].ID || del["form"] != "contact" {
			t.Errorf("deleted = %v", del)
		}
	})
}

func TestExportingSubmissionsFromTheConsole(t *testing.T) {
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := newFormSite(t, driver, formOptions{})
		s.submit(t, skriveri.FormInput{Data: map[string]any{"name": "Ada", "email": "ada@example.com", "message": "=1+1"}})

		out := s.Command("skriveri:submissions:export contact").AssertSuccessful().Stdout
		lines := strings.Split(strings.TrimSpace(out), "\n")
		if len(lines) != 2 || !strings.Contains(lines[0], "email") || !strings.Contains(lines[1], "ada@example.com") || strings.Contains(lines[1], ",=1+1") {
			t.Errorf("csv = %q", out)
		}
		cols := s.Command("skriveri:submissions:export contact --columns=email,id").AssertSuccessful().Stdout
		if first := strings.Split(cols, "\n")[0]; strings.Contains(first, "message") || !strings.Contains(first, "email") {
			t.Errorf("columns = %q", first)
		}
		js := decode[any](t, s.Command("skriveri:submissions:export contact --format=json").AssertSuccessful())
		if js == nil {
			t.Error("no json")
		}

		file := filepath.Join(t.TempDir(), "out.csv")
		done := decode[map[string]any](t, s.Command("skriveri:submissions:export contact --output="+file+" --json").AssertSuccessful())
		if done["output"] != file || done["count"] != float64(1) || done["format"] != "csv" {
			t.Errorf("done = %v", done)
		}
		if b, err := os.ReadFile(file); err != nil || !strings.Contains(string(b), "ada@example.com") {
			t.Errorf("file = %q, %v", b, err)
		}
		s.Command("skriveri:submissions:export contact --output=" + file).AssertExitCode(2)
		s.Command("skriveri:submissions:export contact --output=" + file + " --force").AssertSuccessful().AssertErrorOutputContains("Exported 1 submission")

		fails(t, s, "skriveri:submissions:export contact --format=xml", 2, "invalid_arguments")
		bad := fails(t, s, "skriveri:submissions:export contact --columns=nope", 2, "invalid_arguments")
		if !strings.Contains(bad["message"].(string), "email") {
			t.Errorf("message = %v", bad["message"])
		}
		fails(t, s, "skriveri:submissions:export contact --status=live", 2, "invalid_arguments")
		fails(t, s, "skriveri:submissions:export nope", 1, "form_not_found")
		fails(t, s, "skriveri:submissions:export", 2, "invalid_arguments")
	})
}

func TestFakeAndPruneFromTheConsole(t *testing.T) {
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := newFormSite(t, driver, formOptions{})
		made := decode[map[string]any](t, s.Command("skriveri:submissions:fake contact --count=3 --json").AssertSuccessful())
		subs := made["submissions"].([]any)
		if len(subs) != 3 || subs[0].(map[string]any)["fake"] != true {
			t.Fatalf("made = %v", made)
		}
		if len(s.fake.deliveries()) != 0 {
			t.Error("delivered without --workflows")
		}
		s.Command("skriveri:submissions:fake contact --workflows").AssertSuccessful().AssertErrorOutputContains("Made 1 fake submission").AssertErrorOutputContains("connections were run")
		if len(s.fake.deliveries()) != 1 {
			t.Errorf("deliveries = %d", len(s.fake.deliveries()))
		}
		fails(t, s, "skriveri:submissions:fake contact --delete --workflows", 2, "invalid_arguments")
		fails(t, s, "skriveri:submissions:fake contact --count=0", 2, "invalid_arguments")
		fails(t, s, "skriveri:submissions:fake nope", 1, "form_not_found")
		fails(t, s, "skriveri:submissions:fake", 2, "invalid_arguments")

		real := s.submit(t, validContact())
		del := decode[map[string]any](t, s.Command("skriveri:submissions:fake contact --delete --json").AssertSuccessful())
		if del["deleted"] != float64(4) || del["form"] != "contact" {
			t.Errorf("deleted = %v", del)
		}
		if got := s.listed(t, "contact", skriveri.SubmissionFilter{}); len(got) != 1 || got[0].ID != real.ID {
			t.Errorf("left = %v", got)
		}
		s.Command("skriveri:submissions:fake contact --delete").AssertSuccessful().AssertErrorOutputContains("Deleted 0 fake submissions")

		// Prune: nothing is due, then a form's retention.
		pruned := decode[map[string]any](t, s.Command("skriveri:submissions:prune --json").AssertSuccessful())
		if pruned["retention"] != float64(0) || pruned["spam"] != float64(0) || pruned["uploads"] != float64(0) {
			t.Errorf("pruned = %v", pruned)
		}
		s.Command("skriveri:submissions:prune contact").AssertSuccessful().AssertErrorOutputContains("Nothing was due")
		fails(t, s, "skriveri:submissions:prune nope", 1, "form_not_found")
	})

	// Fake submissions are for the local environment.
	t.Run("not local", func(t *testing.T) {
		t.Parallel()
		s := newFormSite(t, nil, formOptions{with: []laraveltest.Option{laraveltest.Env(map[string]string{"APP_ENV": "production"})}})
		fails(t, s, "skriveri:submissions:fake contact", 1, "fake_submissions_local_only")
		fails(t, s, "skriveri:submissions:fake contact --delete", 1, "fake_submissions_local_only")
	})
}

func TestPruneDeletesOldSubmissionsFromTheConsole(t *testing.T) {
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := newFormSite(t, driver, formOptions{})
		s.saveForm(t, "short", "retention_days: 1\nfields:\n  - {handle: a, type: text}\n")
		s.Command("skriveri:form:submit short a=x").AssertSuccessful()
		s.TravelTo(s.Now().AddDate(0, 0, 3))
		pruned := decode[map[string]any](t, s.Command("skriveri:submissions:prune short --json").AssertSuccessful())
		if pruned["retention"] != float64(1) {
			t.Errorf("pruned = %v", pruned)
		}
		s.Command("skriveri:submissions:prune").AssertSuccessful()
	})
}

func TestDeletingAFormFromTheConsole(t *testing.T) {
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := newFormSite(t, driver, formOptions{})
		s.submit(t, validContact())
		got := fails(t, s, "skriveri:form:delete contact", 1, "form_has_submissions")
		if got["submissions"] != float64(1) || got["form"] != "contact" {
			t.Errorf("error = %v", got)
		}
		if _, err := s.cms.Form(s.ctx(), "contact"); err != nil {
			t.Fatalf("the form was deleted: %v", err)
		}
		done := decode[map[string]any](t, s.Command("skriveri:form:delete contact --with-submissions --json").AssertSuccessful())
		if done["deleted"] != true || done["with_submissions"] != true || done["form"] != "contact" {
			t.Errorf("done = %v", done)
		}
		if _, err := s.cms.Form(s.ctx(), "contact"); err == nil {
			t.Error("the form is still there")
		}
		fails(t, s, "skriveri:form:delete contact", 1, "form_not_found")
		fails(t, s, "skriveri:form:delete", 2, "invalid_arguments")

		s.saveForm(t, "plain", "fields:\n  - {handle: a, type: text}\n")
		s.Command("skriveri:form:delete plain").AssertSuccessful().AssertErrorOutputContains(`Deleted form "plain".`)
	})
}

func TestDoctorShowsTheFormsProblems(t *testing.T) {
	t.Parallel()
	s := newFormSite(t, nil, formOptions{forms: map[string]string{
		"broken.yaml": "fields:\n  - {handle: a, type: nonesuch}\n",
	}})
	res := s.Command("skriveri:doctor --json").AssertExitCode(1)
	problems := decode[[]map[string]any](t, res)
	found := false
	for _, p := range problems {
		if strings.Contains(p["path"].(string), "broken") && strings.Contains(p["message"].(string), "nonesuch") {
			found = true
		}
	}
	if !found {
		t.Errorf("problems = %v", problems)
	}
	s.Command("skriveri:doctor").AssertExitCode(1).AssertOutputContains("broken")
}

func TestTheConsolePrintsStoredControlCharactersAsReplacements(t *testing.T) {
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := newFormSite(t, driver, formOptions{})
		// Stored behind the field types' back, as an older version or
		// another writer could have.
		sub := &content.Submission{Form: "contact", Status: content.SubmissionSubmitted, Data: map[string]any{
			"name": "Eve\x1b[2J‮gnp", "email": "eve@example.com", "message": "line\x1b[31m one\nline two⁧",
		}}
		if err := s.repo(t).Save(s.ctx(), sub); err != nil {
			t.Fatal(err)
		}
		for _, line := range []string{"skriveri:submissions contact", "skriveri:submission contact " + sub.ID} {
			out := s.Command(line).AssertSuccessful().Stdout
			for _, r := range out {
				if r == '\x1b' || r == '‮' || r == '⁧' {
					t.Errorf("%s printed %U", line, r)
				}
			}
			if !strings.Contains(out, "Eve") {
				t.Errorf("%s did not print the value: %s", line, out)
			}
		}
		// --json stays exact.
		raw := decode[map[string]any](t, s.Command("skriveri:submission contact "+sub.ID+" --json").AssertSuccessful())
		if raw["data"].(map[string]any)["name"] != "Eve\x1b[2J‮gnp" {
			t.Errorf("json name = %q", raw["data"].(map[string]any)["name"])
		}
	})
}
