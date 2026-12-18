package skriveri

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	laravel "go.laravel.com"
	"go.laravel.com/cache"
	"go.laravel.com/schedule"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
	"github.com/caskstack/skriveri/storage/database"
	"github.com/caskstack/skriveri/storage/flatfile"
)

// Forms: a form is configuration, one YAML file under content/forms that
// holds its fields, its restrictions, and its connections; what visitors
// send to it is runtime data, kept apart from the content (see
// forms_submit.go and forms_submissions.go). This file is the forms'
// definitions, their settings, and their shared state.

// The defaults of the forms' settings.
const (
	// DefaultFormsPath is the path forms take submissions at, unless
	// SKRIVERI_FORMS_PATH says otherwise.
	DefaultFormsPath = "/skriveri/forms"
	// DefaultSubmissionsPath is where the flat-file driver keeps
	// submissions unless SKRIVERI_SUBMISSIONS_PATH says otherwise,
	// relative to the application's base path.
	DefaultSubmissionsPath = "storage/skriveri/submissions"
	// DefaultFormsUploadsPath is the directory on the uploads disk where
	// files visitors upload are kept until connections have used them.
	DefaultFormsUploadsPath = "skriveri/form-uploads"

	defaultFormsRateLimit     = 10
	defaultFormsSpamDays      = 30
	defaultFormsUploadMaxSize = 10 << 20
)

// The built-in export formats.
const (
	// ExportCSV is the handle of the built-in CSV exporter.
	ExportCSV = "csv"
	// ExportJSON is the handle of the built-in JSON exporter.
	ExportJSON = "json"
)

// maxFormFailures is how many recorded failures to dispatch a submission
// or to run a listener [CMS.Problems] remembers.
const maxFormFailures = 10

// formState is what the forms feature keeps on the CMS. Register replaces
// it, so registering twice leaves nothing of the first behind.
type formState struct {
	// mu guards repo, failures, and delivering.
	mu       sync.Mutex
	repo     storage.SubmissionRepository
	failures []Problem
	// delivering holds the IDs of the submissions this process is
	// delivering; see lockSubmission.
	delivering map[string]struct{}
	// limits caches the submission counts access limits are checked
	// against; see forms_limit.go. It is safe for concurrent use.
	limits limitCounts

	// The rest is built by Register and read afterwards.

	// types are the form field types.
	types *content.FormFieldTypes
	// schemaTypes holds the same types as a content registry, which
	// Blueprint.JSONSchema takes.
	schemaTypes *content.FieldTypes
	// settingsTypes are the field types a connector's settings, and the
	// settings extensions add to forms, are described and checked with:
	// the content field types and Config.FieldTypes. Skriveri's
	// connectors add their settings-only field types (form_addresses,
	// form_template, and form_url) to it in builtinFormConnectors.
	settingsTypes *content.FieldTypes
	// connectors holds the built-in connectors and Config.FormConnectors,
	// by handle. Connectors extensions provide are read when used.
	connectors map[string]FormConnector
	// exporters are the export formats, built-in ones first.
	exporters []FormExporter
	// dispatch sends one connection of a form a submission; see
	// forms_connector.go.
	dispatch dispatchFunc
	// uploads keeps visitors' files; see forms_files.go.
	uploads formUploads
	// exportPage is how many submissions an export reads at a time; 0
	// means the default.
	exportPage int
}

// reset replaces the state with next, forgetting the repository and the
// failures, so Register starts afresh.
func (s *formState) reset(next *formState) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.repo, s.failures = nil, nil
	s.limits.reset()
	s.types, s.schemaTypes, s.settingsTypes = next.types, next.schemaTypes, next.settingsTypes
	s.connectors, s.exporters = next.connectors, next.exporters
	s.dispatch, s.uploads, s.exportPage = nil, nil, 0
}

// newFormState builds the registries Register checks the form settings
// against: the form field types, the connectors, and the exporters. Each
// call builds new ones, which keeps Register repeatable.
func newFormState(cfg *Config) (*formState, error) {
	st := &formState{}
	var err error
	if st.types, err = formFieldTypes(cfg.FormFieldTypes); err != nil {
		return nil, err
	}
	st.schemaTypes = &content.FieldTypes{}
	for _, name := range st.types.Names() {
		t, _ := st.types.Get(name)
		st.schemaTypes.Register(t)
	}
	if st.settingsTypes, err = fieldTypes(cfg.FieldTypes); err != nil {
		return nil, err
	}
	if st.connectors, err = formConnectors(cfg, st.settingsTypes); err != nil {
		return nil, err
	}
	if st.exporters, err = formExporters(cfg); err != nil {
		return nil, err
	}

	return st, nil
}

// formFieldTypes returns a new registry holding the built-in form field
// types and extra.
func formFieldTypes(extra []content.FormFieldType) (*content.FormFieldTypes, error) {
	types := content.NewFormFieldTypes()
	for i, t := range extra {
		if t == nil {
			return nil, fmt.Errorf("skriveri: form field type %d in Config.FormFieldTypes is nil", i)
		}
		if !content.ValidHandle(t.Name()) {
			return nil, fmt.Errorf("skriveri: form field type %d in Config.FormFieldTypes has the name %q, which is invalid: %s", i, t.Name(), content.HandleRule)
		}
		types.Register(t)
	}

	return types, nil
}

// formConnectors returns the built-in connectors and Config.FormConnectors
// by handle. A handle used twice is an error naming both.
func formConnectors(cfg *Config, settingsTypes *content.FieldTypes) (map[string]FormConnector, error) {
	out := map[string]FormConnector{}
	from := map[string]string{}
	for _, conn := range builtinFormConnectors(cfg, settingsTypes) {
		h := conn.Handle()
		out[h], from[h] = conn, fmt.Sprintf("the built-in connector %q", h)
	}
	for i, conn := range cfg.FormConnectors {
		where := fmt.Sprintf("Config.FormConnectors[%d]", i)
		if conn == nil {
			return nil, fmt.Errorf("skriveri: %s is nil: list a connector, or remove it", where)
		}
		h := conn.Handle()
		if !content.ValidHandle(h) {
			return nil, fmt.Errorf("skriveri: %s has the handle %q, which is invalid: %s", where, h, content.HandleRule)
		}
		if other, ok := from[h]; ok {
			return nil, fmt.Errorf("skriveri: %s and %s have the same handle %q: give one of them another handle", where, other, h)
		}
		out[h], from[h] = conn, where
	}

	return out, nil
}

// formExporters returns the built-in exporters and Config.FormExporters.
func formExporters(cfg *Config) ([]FormExporter, error) {
	out := []FormExporter{
		csvExporter{delimiter: []rune(cfg.FormsCSVDelimiter)[0], display: cfg.FormsCSVHeaders == "display"},
		jsonExporter{},
	}
	from := map[string]string{ExportCSV: fmt.Sprintf("the built-in exporter %q", ExportCSV), ExportJSON: fmt.Sprintf("the built-in exporter %q", ExportJSON)}
	for i, e := range cfg.FormExporters {
		where := fmt.Sprintf("Config.FormExporters[%d]", i)
		if e == nil {
			return nil, fmt.Errorf("skriveri: %s is nil: list an exporter, or remove it", where)
		}
		h := e.Handle()
		if !content.ValidHandle(h) {
			return nil, fmt.Errorf("skriveri: %s has the handle %q, which is invalid: %s", where, h, content.HandleRule)
		}
		if other, ok := from[h]; ok {
			return nil, fmt.Errorf("skriveri: %s and %s have the same handle %q: give %s another handle", where, other, h, where)
		}
		from[h] = where
		out = append(out, e)
	}

	return out, nil
}

// checkForms checks the forms' settings, naming the variable of each bad
// one and a valid value, and makes the paths absolute.
func checkForms(cfg *Config, base string) error {
	cfg.FormsPath = "/" + strings.Trim(strings.TrimSpace(cfg.FormsPath), "/")
	if cfg.FormsPath == "/" {
		return errors.New("skriveri: SKRIVERI_FORMS_PATH can't be /: set it to a path such as /skriveri/forms, below which forms take submissions")
	}
	if strings.ContainsAny(cfg.FormsPath, " \t\r\n{}?#") {
		return fmt.Errorf("skriveri: SKRIVERI_FORMS_PATH is %q, which is not a path: use letters, digits, and slashes, such as /skriveri/forms", cfg.FormsPath)
	}
	if cfg.FormsRateLimit < 0 {
		return fmt.Errorf("skriveri: SKRIVERI_FORMS_RATE_LIMIT is %d: set it to how many submissions a client may post per minute, such as %d, or 0 for no limit", cfg.FormsRateLimit, defaultFormsRateLimit)
	}
	if cfg.FormsSpamDays < 0 {
		return fmt.Errorf("skriveri: SKRIVERI_FORMS_SPAM_DAYS is %d: set it to how many days to keep spam, such as %d, or 0 to keep it until it is deleted", cfg.FormsSpamDays, defaultFormsSpamDays)
	}
	if cfg.FormsUploadMaxSize <= 0 {
		return fmt.Errorf("skriveri: SKRIVERI_FORMS_UPLOAD_MAX_SIZE is %d: set it to the most bytes one uploaded file may have, such as %d for 10 MiB", cfg.FormsUploadMaxSize, defaultFormsUploadMaxSize)
	}
	cfg.FormsUploadsDisk = strings.TrimSpace(cfg.FormsUploadsDisk)
	if cfg.FormsUploadsDisk == "" {
		return errors.New(`skriveri: SKRIVERI_FORMS_UPLOADS_DISK is empty: name a private storage disk, such as "local"`)
	}
	up := strings.Trim(strings.TrimSpace(filepath.ToSlash(cfg.FormsUploadsPath)), "/")
	if up == "" || strings.HasPrefix(filepath.ToSlash(cfg.FormsUploadsPath), "/") || slices.Contains(strings.Split(up, "/"), "..") {
		return fmt.Errorf("skriveri: SKRIVERI_FORMS_UPLOADS_PATH is %q: set it to a directory on the uploads disk, such as %s", cfg.FormsUploadsPath, DefaultFormsUploadsPath)
	}
	cfg.FormsUploadsPath = up
	switch d := strings.TrimSpace(cfg.FormsCSVDelimiter); {
	case d == "tab" || d == `\t` || cfg.FormsCSVDelimiter == "\t":
		cfg.FormsCSVDelimiter = "\t"
	case utf8.RuneCountInString(cfg.FormsCSVDelimiter) == 1 && !strings.ContainsAny(cfg.FormsCSVDelimiter, "\"\r\n") && cfg.FormsCSVDelimiter != string(utf8.RuneError):
	case utf8.RuneCountInString(d) == 1 && !strings.ContainsAny(d, "\"\r\n") && d != string(utf8.RuneError):
		cfg.FormsCSVDelimiter = d
	default:
		return fmt.Errorf(`skriveri: SKRIVERI_FORMS_CSV_DELIMITER is %q: use one character that is not a quote or a line break, such as "," or ";", or the word "tab"`, cfg.FormsCSVDelimiter)
	}
	cfg.FormsCSVHeaders = strings.ToLower(strings.TrimSpace(cfg.FormsCSVHeaders))
	switch cfg.FormsCSVHeaders {
	case "handle", "display":
	default:
		return fmt.Errorf(`skriveri: SKRIVERI_FORMS_CSV_HEADERS is %q: use "handle" (the fields' handles as the first row) or "display" (their labels)`, cfg.FormsCSVHeaders)
	}
	// A repeated or blank entry would make the email settings' choices
	// invalid, so each list is trimmed and left with one of each.
	cfg.FormEmailViews = cleanList(cfg.FormEmailViews)
	cfg.FormEmailMailers = cleanList(cfg.FormEmailMailers)
	cfg.FormEmailSenders = cleanList(cfg.FormEmailSenders)
	cfg.SubmissionsPath = strings.TrimSpace(cfg.SubmissionsPath)
	if cfg.SubmissionsPath == "" {
		cfg.SubmissionsPath = DefaultSubmissionsPath
	}
	if !filepath.IsAbs(cfg.SubmissionsPath) {
		cfg.SubmissionsPath = filepath.Join(base, cfg.SubmissionsPath)
	}
	cfg.SubmissionsPath = filepath.Clean(cfg.SubmissionsPath)
	if fi, err := os.Stat(cfg.SubmissionsPath); err == nil && !fi.IsDir() {
		return fmt.Errorf("skriveri: the submissions path %s is a file, not a directory: set SKRIVERI_SUBMISSIONS_PATH to a directory", cfg.SubmissionsPath)
	}

	return nil
}

// cleanList trims a list's items and drops blank and repeated ones
// (SKRIVERI_FORMS_EMAIL_VIEWS, _MAILERS, and _SENDERS, or the Config
// fields they set).
func cleanList(in []string) []string {
	var out []string
	for _, item := range in {
		if item = strings.TrimSpace(item); item != "" && !slices.Contains(out, item) {
			out = append(out, item)
		}
	}

	return out
}

// registerForms installs what the forms feature adds to the application:
// the built-in wiring of connectors and uploads, and the daily prune of
// old submissions.
func (c *CMS) registerForms(app *laravel.Registrar) {
	c.installFormBuiltins()
	app.Jobs(pruneSubmissionsJob{}, formDeliveryJob{})
	app.Schedule(func(_ context.Context, s *schedule.Schedule) {
		// 03:17 keeps clear of the hours when sites are busy and of the
		// minute everything else is scheduled at.
		s.Job(pruneSubmissionsJob{}).DailyAt("03:17")
	})
}

// FormFieldTypes returns the form field types forms are validated with:
// the built-in types and those in [Config.FormFieldTypes].
func (c *CMS) FormFieldTypes() *content.FormFieldTypes {
	return c.forms.types
}

// SubmissionStore returns the submission repository: [Config.Submissions]
// when it is set; otherwise, with the database driver, the
// skriveri_submissions table, and with the flat-file driver (or a store of
// the application's) YAML files under [Config.SubmissionsPath].
func (c *CMS) SubmissionStore() (storage.SubmissionRepository, error) {
	if c.types == nil {
		return nil, errNotRegistered
	}
	c.forms.mu.Lock()
	defer c.forms.mu.Unlock()
	if c.forms.repo != nil {
		return c.forms.repo, nil
	}
	var repo storage.SubmissionRepository
	switch {
	case c.cfg.Submissions != nil:
		repo = c.cfg.Submissions
	case c.usesDatabase():
		var opts []database.Option
		if c.cfg.DatabaseConnection != "" {
			opts = append(opts, database.WithConnection(c.cfg.DatabaseConnection))
		}
		repo = database.NewSubmissions(opts...)
	default:
		repo = flatfile.NewSubmissions(c.cfg.SubmissionsPath)
	}
	counting := limitCountingRepo{SubmissionRepository: repo, limits: &c.forms.limits}
	c.forms.repo = counting
	if limited, ok := repo.(storage.LimitedSubmissionRepository); ok {
		c.forms.repo = limitedRepo{counting, limited}
	}

	return c.forms.repo, nil
}

// submissionsPath names where submissions are kept, for problems.
func (c *CMS) submissionsPath() string {
	switch {
	case c.cfg.Submissions != nil:
		return "Config.Submissions"
	case c.usesDatabase():
		if c.cfg.DatabaseConnection != "" {
			return "database connection " + c.cfg.DatabaseConnection + ", table " + database.SubmissionsTable
		}
		return "database, table " + database.SubmissionsTable
	}

	return c.relPath(c.cfg.SubmissionsPath)
}

// formPath returns where a form's definition is, for a problem's path.
func (c *CMS) formPath(handle string) string {
	return c.DefinitionPath("forms", handle)
}

// --- authorization ---

// allowSubmissions checks that ctx may take an action on a form's
// submissions. A refusal names the form.
func (c *CMS) allowSubmissions(ctx context.Context, action content.EntryAction, form string) error {
	return withForm(c.Authorize(ctx, SubmissionAbility(action, form)), form)
}

// allowForm checks that ctx may take an action (configure) on a form. A
// refusal names the form.
func (c *CMS) allowForm(ctx context.Context, action content.EntryAction, form string) error {
	return withForm(c.Authorize(ctx, FormAbility(action, form)), form)
}

// withForm returns a refusal naming form, when it does not already.
func withForm(err error, form string) error {
	var ferr *ForbiddenError
	if form != "" && errors.As(err, &ferr) && ferr.Form == "" {
		named := *ferr
		named.Form = form

		return &named
	}

	return err
}

// --- definitions ---

// Forms returns every form, sorted by handle. With an actor in ctx, it
// returns only the forms the actor may view (view their submissions).
func (c *CMS) Forms(ctx context.Context) ([]*content.Form, error) {
	s, err := c.Store()
	if err != nil {
		return nil, err
	}
	forms, err := s.Forms().All(ctx)
	if err != nil {
		return nil, err
	}
	viewable := make([]*content.Form, 0, len(forms))
	for _, f := range forms {
		ok, err := c.allowed(ctx, SubmissionAbility(content.ActionView, f.Handle))
		if err != nil {
			return nil, err
		}
		if ok {
			viewable = append(viewable, f)
		}
	}

	return viewable, nil
}

// Form returns a form's definition. An unknown form is an error matching
// [storage.ErrNotFound]. An actor in ctx needs view on the form's
// submissions.
func (c *CMS) Form(ctx context.Context, handle string) (*content.Form, error) {
	if err := c.allowSubmissions(ctx, content.ActionView, handle); err != nil {
		return nil, err
	}

	return c.findForm(ctx, handle)
}

// findForm returns a form's definition, with no authorization.
func (c *CMS) findForm(ctx context.Context, handle string) (*content.Form, error) {
	s, err := c.Store()
	if err != nil {
		return nil, err
	}

	return s.Forms().Find(ctx, handle)
}

// FormSchema returns the JSON Schema (draft 2020-12) of a submission's
// data to a form, so an agent can learn what a submission may contain. A
// field that applies only when a condition is met is not required in it:
// the form's conditions are not expressible in the schema, and validation
// enforces them. An actor in ctx needs view on the form's submissions.
func (c *CMS) FormSchema(ctx context.Context, handle string) (map[string]any, error) {
	f, err := c.Form(ctx, handle)
	if err != nil {
		return nil, err
	}
	schema := f.Blueprint(c.forms.types).JSONSchema(c.forms.schemaTypes)
	if _, ok := schema["title"]; !ok {
		schema["title"] = cmp.Or(f.Title, titleize(f.Handle))
	}

	return schema, nil
}

// SaveForm checks a form and stores its definition, which is a YAML file,
// replacing the one there is. create says the form is new: it needs the
// create permission and fails with an error matching [ErrExists] when the
// handle is taken. Otherwise the form must exist, and the call needs
// configure on it.
//
// The form is checked as [content.Form.Check] checks it, and each of its
// connections by its connector: a connection whose connector is not
// registered, or whose settings the connector refuses, is a
// *content.ConfigError listing every problem, each saying what a valid
// value looks like. The values of settings that extensions add (the form's
// Config) are checked by those extensions' fields, and stored in their
// normalised form.
//
// A version from [WithExpectedVersion] limits the save to the stored form
// as [storage.FormVersion] fingerprints it; otherwise it fails with a
// *VersionConflictError.
func (c *CMS) SaveForm(ctx context.Context, form *content.Form, create bool) error {
	if form == nil {
		return errors.New("skriveri: SaveForm needs a form")
	}
	if create {
		if err := c.Authorize(ctx, FormAbility(content.ActionCreate, "")); err != nil {
			return err
		}
	} else if err := c.allowForm(ctx, content.ActionConfigure, form.Handle); err != nil {
		return err
	}
	clean, err := c.checkForm(ctx, form)
	if err != nil {
		return err
	}
	s, err := c.Store()
	if err != nil {
		return err
	}
	c.formMu.Lock()
	defer c.formMu.Unlock()
	stored, err := s.Forms().Find(ctx, clean.Handle)
	switch {
	case err == nil && create:
		return &existsError{fmt.Sprintf("skriveri: form %q already exists: choose another handle, or save it without create to change it", clean.Handle)}
	case err != nil && (!errors.Is(err, storage.ErrNotFound) || !create):
		return err
	case err != nil:
		stored = nil
	}
	if err := storage.CheckVersion(ctx, storage.FormVersion(stored)); err != nil {
		return err
	}

	return s.Forms().Save(storage.WithoutExpectedVersion(ctx), clean)
}

// ValidateForm checks a form exactly as [CMS.SaveForm] does, without
// storing it, and returns the *content.ConfigError that lists every
// problem, or nil when SaveForm would accept it. An actor in ctx needs the
// permission SaveForm would ask for: configure on a form that exists, and
// create forms for one that does not.
func (c *CMS) ValidateForm(ctx context.Context, form *content.Form) error {
	if form == nil {
		return errors.New("skriveri: ValidateForm needs a form")
	}
	s, err := c.Store()
	if err != nil {
		return err
	}
	if _, err := s.Forms().Find(ctx, form.Handle); err == nil {
		if err := c.allowForm(ctx, content.ActionConfigure, form.Handle); err != nil {
			return err
		}
	} else if errors.Is(err, storage.ErrNotFound) {
		if err := c.Authorize(ctx, FormAbility(content.ActionCreate, "")); err != nil {
			return err
		}
	} else {
		return err
	}
	_, err = c.checkForm(ctx, form)

	return err
}

// checkForm checks a form's definition, its connections, and its config,
// and returns a copy of it with the config normalised. Every problem is in
// the returned *content.ConfigError.
func (c *CMS) checkForm(ctx context.Context, form *content.Form) (*content.Form, error) {
	clean := form.Clone()
	var problems []string
	if err := clean.Check(c.forms.types); err != nil {
		var cerr *content.ConfigError
		if !errors.As(err, &cerr) {
			return nil, err
		}
		problems = append(problems, cerr.Problems...)
		if cerr.Err != nil && len(cerr.Problems) == 0 {
			problems = append(problems, cerr.Err.Error())
		}
	}
	problems = append(problems, c.connectionProblems(clean)...)
	config, configProblems := c.checkFormConfig(clean)
	problems = append(problems, configProblems...)
	if len(problems) > 0 {
		return nil, &content.ConfigError{Kind: content.KindForm, Handle: form.Handle, Problems: problems}
	}
	clean.Config = config

	return clean, nil
}

// DeleteForm deletes a form's definition. A form that has submissions is
// not deleted unless withSubmissions says that they go with it, which
// deletes them as well (every site's, and the files that were uploaded
// with them); without it the call fails with a *FormHasSubmissionsError.
// An unknown form is an error matching [storage.ErrNotFound]. An actor in
// ctx needs configure on the form, and with withSubmissions delete on its
// submissions as well.
func (c *CMS) DeleteForm(ctx context.Context, handle string, withSubmissions bool) error {
	if err := c.allowForm(ctx, content.ActionConfigure, handle); err != nil {
		return err
	}
	if withSubmissions {
		if err := c.allowSubmissions(ctx, content.ActionDelete, handle); err != nil {
			return err
		}
	}
	// The lock SaveForm checks a version under: a save that found the form
	// must not write it back after it is deleted.
	c.formMu.Lock()
	defer c.formMu.Unlock()
	if _, err := c.findForm(ctx, handle); err != nil {
		return err
	}
	repo, err := c.SubmissionStore()
	if err != nil {
		return err
	}
	site, err := c.scopeSite(ctx, content.AllSites)
	if err != nil {
		return err
	}
	q := storage.SubmissionQuery{Form: handle, Site: site}
	n, err := repo.Count(ctx, q)
	if err != nil {
		return err
	}
	if n > 0 && !withSubmissions {
		return &FormHasSubmissionsError{Form: handle, Count: n}
	}
	if n > 0 {
		if _, err := repo.DeleteWhere(ctx, q); err != nil {
			return err
		}
	}
	// A form that keeps no submissions still has temporary files, for its
	// connections, so they go with the form whether or not it has any.
	if err := c.forms.uploads.discardForm(ctx, handle); err != nil {
		c.formFailed(ctx, handle, fmt.Sprintf("the files uploaded to form %q could not be deleted: %v", handle, err))
	}
	s, err := c.Store()
	if err != nil {
		return err
	}

	return s.Forms().Delete(ctx, handle)
}

// FormHasSubmissionsError reports a form that was not deleted because it
// has submissions, which would be lost with it. Its code is
// "form_has_submissions".
type FormHasSubmissionsError struct {
	// Form is the form's handle.
	Form string
	// Count is how many submissions it has.
	Count int
}

// Code returns "form_has_submissions".
func (e *FormHasSubmissionsError) Code() string { return "form_has_submissions" }

// Message says what to do, without the "skriveri:" prefix.
func (e *FormHasSubmissionsError) Message() string {
	return fmt.Sprintf("form %q has %d submission%s, which deleting it would delete as well: export them first if you need them, then delete the form with its submissions", e.Form, e.Count, plural(e.Count, "", "s"))
}

// Details returns the form and the number of submissions.
func (e *FormHasSubmissionsError) Details() map[string]any {
	return map[string]any{"form": e.Form, "submissions": e.Count}
}

// Error implements error.
func (e *FormHasSubmissionsError) Error() string { return "skriveri: " + e.Message() }

// --- extension settings ---

// FormConfigSection groups the fields an extension adds to a form's
// settings; see [FormConfigurer].
type FormConfigSection struct {
	// Display is the section's heading in the form's settings.
	Display string
	// Fields are the settings, described and checked as a blueprint's
	// fields are. Their values are stored under the form's config.
	Fields []content.Field
}

// FormConfigSections returns what the [FormConfigurer] extensions add to
// a form's settings, in the order the extensions were installed.
func (c *CMS) FormConfigSections(form string) []FormConfigSection {
	var out []FormConfigSection
	for _, h := range hooks[FormConfigurer](c) {
		out = append(out, h.FormConfigFields(form)...)
	}

	return out
}

// formConfigBlueprint returns the fields extensions add to a form as one
// blueprint, or nil when there are none.
func (c *CMS) formConfigBlueprint(form string) *content.Blueprint {
	bp := &content.Blueprint{Handle: "form-config"}
	for _, sec := range c.FormConfigSections(form) {
		bp.Fields = append(bp.Fields, sec.Fields...)
	}
	if len(bp.Fields) == 0 {
		return nil
	}

	return bp
}

// checkFormConfig checks the values of the settings extensions add, and
// returns them normalised with the problems it found.
func (c *CMS) checkFormConfig(form *content.Form) (map[string]any, []string) {
	bp := c.formConfigBlueprint(form.Handle)
	if bp == nil {
		if len(form.Config) == 0 {
			return form.Config, nil
		}
		keys := make([]string, 0, len(form.Config))
		for k := range form.Config {
			keys = append(keys, k)
		}
		slices.Sort(keys)

		return form.Config, []string{fmt.Sprintf("config has %s, but no installed extension adds settings to forms: remove config, or install the extension that uses it", quoteKeys(keys))}
	}
	if err := bp.Check(c.forms.settingsTypes); err != nil {
		return form.Config, []string{fmt.Sprintf("the settings extensions add to forms are invalid: %v", err)}
	}
	clean, err := bp.Validate(c.forms.settingsTypes, form.Config)
	if err == nil {
		if len(clean) == 0 {
			clean = nil
		}
		return clean, nil
	}
	var verr *content.ValidationError
	if !errors.As(err, &verr) {
		return form.Config, []string{err.Error()}
	}
	var problems []string
	for _, fe := range verr.Errors {
		problems = append(problems, fmt.Sprintf("config: %s %s", fe.Field, fe.Message))
	}

	return form.Config, problems
}

// quoteKeys writes keys as a quoted, comma separated list.
func quoteKeys(keys []string) string {
	q := make([]string, len(keys))
	for i, k := range keys {
		q[i] = strconv.Quote(k)
	}

	return strings.Join(q, ", ")
}

// --- recorded failures ---

// formFailed logs a failure that did not fail the call that met it, such
// as a connection that could not be dispatched for a submission that is
// saved, and keeps it for [CMS.Problems].
func (c *CMS) formFailed(ctx context.Context, form, msg string) {
	c.formFailedDetail(ctx, form, msg, nil)
}

// formFailedDetail is formFailed for a failure whose error err may carry
// text a visitor chose: an address the mail server answers about, a file's
// name, a reply a web server sent. msg names what failed and nothing a
// visitor typed. The problem [CMS.Problems] lists, which agents read
// through the MCP problems tool, holds msg and the kind of failure
// ([failureKind]) only; the log (or [CMS.warn]) also gets err's text, for
// the person who looks for the cause.
func (c *CMS) formFailedDetail(ctx context.Context, form, msg string, err error) {
	problem := "skriveri: " + msg
	logged := problem
	if err != nil {
		problem += ": " + failureKind(err) + " (the details are in the application log)"
		logged += ": " + err.Error()
	}
	c.recordFormFailure(ctx, Problem{Path: c.relPath(c.formPath(form)), Kind: ProblemUnreadable, Message: problem})
	if c.warn != nil {
		c.warn(logged)
		return
	}
	logFormFailure(ctx, logged, form)
}

// formFailuresKey is the cache key of the recorded failures, shared by the
// processes of an application: a queue worker's failure reaches the
// skriveri:doctor command another process runs.
const formFailuresKey = "skriveri:forms:failures"

// formFailuresTTL is how long a recorded failure stays in the cache.
const formFailuresTTL = 30 * 24 * time.Hour

// recordFormFailure keeps p for [CMS.Problems]: in memory, and in the
// application's cache when ctx carries it, so a failure on a queue worker
// is seen by every process. Only the last [maxFormFailures] are kept. Two
// processes failing at the same moment can lose one of the two.
func (c *CMS) recordFormFailure(ctx context.Context, p Problem) {
	c.forms.mu.Lock()
	c.forms.failures = append(c.forms.failures, p)
	if len(c.forms.failures) > maxFormFailures {
		c.forms.failures = c.forms.failures[len(c.forms.failures)-maxFormFailures:]
	}
	c.forms.mu.Unlock()
	_ = withCache(func() error {
		list, _, err := cache.Get[[]Problem](ctx, formFailuresKey)
		if err != nil {
			list = nil
		}
		list = append(list, p)
		if len(list) > maxFormFailures {
			list = list[len(list)-maxFormFailures:]
		}

		return cache.Put(ctx, formFailuresKey, list, formFailuresTTL)
	})
}

// recordedFormFailures returns the failures to list: those in the
// application's cache, then those this process met that the cache does not
// hold (it did not answer when they were recorded, say).
func (c *CMS) recordedFormFailures(ctx context.Context) []Problem {
	var shared []Problem
	_ = withCache(func() error {
		var err error
		shared, _, err = cache.Get[[]Problem](ctx, formFailuresKey)
		if err != nil {
			shared = nil
		}

		return nil
	})
	c.forms.mu.Lock()
	defer c.forms.mu.Unlock()
	out := slices.Clone(shared)
	for _, p := range c.forms.failures {
		if !slices.Contains(shared, p) {
			out = append(out, p)
		}
	}

	return out
}

// failureKind says what kind of failure err is, in words that hold nothing
// from err's text, which may hold what a visitor typed.
func failureKind(err error) string {
	var perm *PermanentDeliveryError
	var blocked *blockedAddressError
	var netErr net.Error
	switch {
	case errors.As(err, &blocked):
		return "the address is not a public one"
	case errors.Is(err, context.DeadlineExceeded):
		return "it timed out"
	case errors.As(err, &netErr):
		return "the connection could not be made"
	case errors.As(err, &perm):
		return "the connector refused it, and a retry would not change that"
	}

	return "it failed"
}
