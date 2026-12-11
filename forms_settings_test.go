package skriveri_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri"
	"github.com/caskstack/skriveri/content"
)

func TestBadFormSettingsStopTheApplicationNamingTheVariable(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "file")
	if err := writeAt(file); err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		configure func(cfg *skriveri.Config)
		want      string
	}{
		"forms path is the root":  {func(c *skriveri.Config) { c.FormsPath = "/" }, "SKRIVERI_FORMS_PATH"},
		"forms path has a space":  {func(c *skriveri.Config) { c.FormsPath = "/a b" }, "SKRIVERI_FORMS_PATH"},
		"negative rate limit":     {func(c *skriveri.Config) { c.FormsRateLimit = -1 }, "SKRIVERI_FORMS_RATE_LIMIT"},
		"negative spam days":      {func(c *skriveri.Config) { c.FormsSpamDays = -1 }, "SKRIVERI_FORMS_SPAM_DAYS"},
		"no upload size":          {func(c *skriveri.Config) { c.FormsUploadMaxSize = 0 }, "SKRIVERI_FORMS_UPLOAD_MAX_SIZE"},
		"no uploads disk":         {func(c *skriveri.Config) { c.FormsUploadsDisk = " " }, "SKRIVERI_FORMS_UPLOADS_DISK"},
		"uploads path escapes":    {func(c *skriveri.Config) { c.FormsUploadsPath = "../x" }, "SKRIVERI_FORMS_UPLOADS_PATH"},
		"uploads path is empty":   {func(c *skriveri.Config) { c.FormsUploadsPath = "" }, "SKRIVERI_FORMS_UPLOADS_PATH"},
		"two character delimiter": {func(c *skriveri.Config) { c.FormsCSVDelimiter = ",," }, "SKRIVERI_FORMS_CSV_DELIMITER"},
		"quote delimiter":         {func(c *skriveri.Config) { c.FormsCSVDelimiter = `"` }, "SKRIVERI_FORMS_CSV_DELIMITER"},
		"unknown headers":         {func(c *skriveri.Config) { c.FormsCSVHeaders = "labels" }, "SKRIVERI_FORMS_CSV_HEADERS"},
		"submissions path a file": {func(c *skriveri.Config) { c.SubmissionsPath = file }, "SKRIVERI_SUBMISSIONS_PATH"},
		"nil connector":           {func(c *skriveri.Config) { c.FormConnectors = []skriveri.FormConnector{nil} }, "FormConnectors"},
		"nil exporter":            {func(c *skriveri.Config) { c.FormExporters = []skriveri.FormExporter{nil} }, "FormExporters"},
		"duplicate connectors": {func(c *skriveri.Config) {
			c.FormConnectors = []skriveri.FormConnector{newFakeConnector("same"), newFakeConnector("same")}
		}, `"same"`},
		"a connector named like a form handle rule": {func(c *skriveri.Config) {
			c.FormConnectors = []skriveri.FormConnector{newFakeConnector("Bad Handle")}
		}, "Bad Handle"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			err := newLaravel(nil, skriveri.New(tc.configure))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want an error containing %q", err, tc.want)
			}
		})
	}
}

func TestFormSettingsComeFromTheEnvironmentAndAreMadeCanonical(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	cms := skriveri.New()
	app, err := laravel.New(laravel.Options{
		Config: laraveltest.Config(),
		Env: config.NewEnv(map[string]string{
			"APP_BASE_PATH":                  base,
			"SKRIVERI_FORMS_PATH":            "forms/in/",
			"SKRIVERI_FORMS_RATE_LIMIT":      "3",
			"SKRIVERI_FORMS_SPAM_DAYS":       "7",
			"SKRIVERI_FORMS_UPLOADS_PATH":    "up/loads/",
			"SKRIVERI_FORMS_CSV_DELIMITER":   "tab",
			"SKRIVERI_FORMS_CSV_HEADERS":     "Display",
			"SKRIVERI_SUBMISSIONS_PATH":      "data/subs",
			"SKRIVERI_FORMS_UPLOAD_MAX_SIZE": "2048",
		}),
		Packages:  []laravel.Package{cms},
		Configure: func(cfg *config.Config, _ *config.Env) { cfg.App.BasePath = base },
	})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	cfg := cms.Config()
	if cfg.FormsPath != "/forms/in" || cfg.FormsRateLimit != 3 || cfg.FormsSpamDays != 7 || cfg.FormsUploadMaxSize != 2048 {
		t.Errorf("config = %+v", cfg)
	}
	if cfg.FormsUploadsPath != "up/loads" || cfg.FormsCSVDelimiter != "\t" || cfg.FormsCSVHeaders != "display" {
		t.Errorf("config = %+v", cfg)
	}
	if want := filepath.Join(base, "data", "subs"); cfg.SubmissionsPath != want {
		t.Errorf("SubmissionsPath = %q, want %q", cfg.SubmissionsPath, want)
	}
}

func TestRegisterIsRepeatableWithForms(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeConfig(t, dir)
	fake := newFakeConnector("fake")
	cms := skriveri.New(func(cfg *skriveri.Config) { cfg.FormConnectors = []skriveri.FormConnector{fake} })
	t.Cleanup(func() { cms.Close() })
	env := laraveltest.Env(map[string]string{
		"SKRIVERI_CONTENT_PATH":     dir,
		"SKRIVERI_WATCH":            "false",
		"APP_ENV":                   "local",
		"SKRIVERI_SUBMISSIONS_PATH": filepath.Join(t.TempDir(), "subs"),
	})

	var clients []*laraveltest.Client
	for range 3 {
		clients = append(clients, laraveltest.New(t, laravel.Options{Packages: []laravel.Package{cms}}, env))
	}
	if n := len(cms.Config().FormConnectors); n != 1 {
		t.Errorf("Config.FormConnectors has %d connectors after three registrations", n)
	}
	if n := len(cms.FormConnectors()); n != 3 {
		t.Errorf("connectors = %d, want email, webhook, and one of its own", n)
	}
	ctx := clients[2].Context()
	if err := cms.SaveForm(ctx, parseForm(t, "contact", contactYAML), true); err != nil {
		t.Fatal(err)
	}
	if _, err := cms.SubmitForm(ctx, "contact", validContact()); err != nil {
		t.Fatal(err)
	}
	if n := len(fake.deliveries()); n != 1 {
		t.Errorf("deliveries = %d, want 1", n)
	}
}

func TestProblemsNameASubmissionsPathThatCannotBeWritten(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "file")
	if err := writeAt(file); err != nil {
		t.Fatal(err)
	}
	s := newFormSite(t, nil, formOptions{env: map[string]string{"SKRIVERI_SUBMISSIONS_PATH": filepath.Join(file, "below")}})
	if p := problemsText(s); !strings.Contains(p, "can't be written") || !strings.Contains(p, "SKRIVERI_SUBMISSIONS_PATH") {
		t.Errorf("problems = %q", p)
	}
}

func TestProblemsSayToMigrateWhenTheSubmissionsTableIsMissing(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeConfig(t, dir)
	if err := os.MkdirAll(filepath.Join(dir, "forms"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "forms", "contact.yaml"), []byte(contactYAML), 0o644); err != nil {
		t.Fatal(err)
	}
	client, cms := newCMS(t, dir, func(cfg *skriveri.Config) {
		cfg.FormConnectors = []skriveri.FormConnector{newFakeConnector("fake")}
	}, local, withSQLite, laraveltest.Env(map[string]string{"SKRIVERI_DRIVER": "database", "DATABASE_URL": "sqlite::memory:"}))

	var found string
	for _, p := range cms.Problems(client.Context()) {
		if strings.Contains(p.Message, "submissions") {
			found = p.Message
		}
	}
	if !strings.Contains(found, "migrate") {
		t.Errorf("problems do not say to migrate: %q", found)
	}
}

func TestTheFormDefinitionSchemaDescribesAFormFile(t *testing.T) {
	t.Parallel()
	s := newFormSite(t, nil, formOptions{})
	schema := s.cms.FormDefinitionSchema()
	raw, err := json.Marshal(schema)
	if err != nil {
		t.Fatalf("the schema is not JSON: %v", err)
	}
	text := string(raw)
	if schema["$schema"] != content.JSONSchemaDialect {
		t.Errorf("$schema = %v", schema["$schema"])
	}
	props := schema["properties"].(map[string]any)
	for _, key := range []string{"title", "store", "honeypot", "honeypot_behavior", "success", "redirect", "retention_days", "access", "sections", "fields", "connections", "config"} {
		if _, ok := props[key]; !ok {
			t.Errorf("the schema lacks the key %q", key)
		}
	}
	for _, want := range []string{"textarea", "equals", "close_at", "limit_period", `"fake"`, "label"} {
		if !strings.Contains(text, want) {
			t.Errorf("the schema does not mention %q", want)
		}
	}
	// Every registered field type is in it.
	for _, name := range s.cms.FormFieldTypes().Names() {
		if !strings.Contains(text, `"`+name+`"`) {
			t.Errorf("the schema lacks the field type %q", name)
		}
	}
}
