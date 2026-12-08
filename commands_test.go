package skriveri_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri"
)

// decode decodes a command's JSON output.
func decode[T any](t *testing.T, res *laraveltest.CommandResult) T {
	t.Helper()
	var v T
	if err := json.Unmarshal([]byte(res.Stdout), &v); err != nil {
		t.Fatalf("output is not JSON: %v\n%s", err, res.Stdout)
	}

	return v
}

// With --json, every command's errors are a JSON object on standard
// output, and the command still fails.
func TestCommandErrorsAreJSONWithTheJSONFlag(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	type failure struct {
		Error map[string]any `json:"error"`
	}
	for _, tc := range []struct {
		line string
		code string
		exit int
	}{
		{"skriveri:entries news --json", "collection_not_found", 1},
		{"skriveri:entries blog --status=live --json", "invalid_arguments", 2},
		{"skriveri:entry 01HZY3N7Q8V9W0X1Y2Z3A4B5C6 --json", "entry_not_found", 1},
		{"skriveri:entry news hello --json", "collection_not_found", 1},
		{"skriveri:entry blog nope --json", "entry_not_found", 1},
		{"skriveri:schema news", "collection_not_found", 1},
		{"skriveri:make:collection blog --json", "exists", 1},
		{"skriveri:make:collection Bad --json", "invalid_arguments", 2},
		{"skriveri:export " + filepath.Join(s.dir, "blueprints", "blog.yaml") + " --json", "invalid_arguments", 2},
		{"skriveri:import no-such-dir --json", "invalid_arguments", 2},
		// A missing argument too: the commands check their own arguments.
		{"skriveri:entries --json", "invalid_arguments", 2},
		{"skriveri:entry --json", "invalid_arguments", 2},
		{"skriveri:schema", "invalid_arguments", 2},
		{"skriveri:make:collection --json", "invalid_arguments", 2},
		{"skriveri:export --json", "invalid_arguments", 2},
		{"skriveri:import --json", "invalid_arguments", 2},
	} {
		res := s.Command(tc.line).AssertExitCode(tc.exit)
		got := decode[failure](t, res)
		if got.Error["code"] != tc.code || got.Error["message"] == "" {
			t.Errorf("%s: got %v, want code %s", tc.line, got, tc.code)
		}
		if tc.code == "collection_not_found" {
			if list, _ := got.Error["collections"].([]any); len(list) != 2 {
				t.Errorf("%s: collections = %v", tc.line, got.Error["collections"])
			}
		}
	}
}

func TestTheDoctorCommand(t *testing.T) {
	t.Parallel()
	s := newSite(t)

	s.Command("skriveri:doctor").AssertSuccessful().AssertErrorOutputContains("No problems found.")
	if got := decode[[]any](t, s.Command("skriveri:doctor --json").AssertSuccessful()); len(got) != 0 {
		t.Fatalf("got %v", got)
	}

	writeFile(t, s.dir, "collections/blog/broken.md", "---\nid: nope\n---\n")
	reloadStore(t, s)

	s.Command("skriveri:doctor").
		AssertExitCode(1).
		AssertOutputContains("broken.md").
		AssertOutputContains("unreadable").
		AssertErrorOutputContains("Found 1 problem.")
	got := decode[[]map[string]string](t, s.Command("skriveri:doctor --json").AssertExitCode(1))
	if len(got) != 1 || !strings.HasSuffix(got[0]["path"], "broken.md") || !strings.Contains(got[0]["message"], "not a valid ID") || got[0]["kind"] != "unreadable" {
		t.Fatalf("got %v", got)
	}

	// An entry with a value its blueprint rejects is read, and invalid.
	writeFile(t, s.dir, "collections/blog/broken.md", "---\ntitle: Fine\nviews: lots\n---\n")
	reloadStore(t, s)
	s.Command("skriveri:doctor").AssertExitCode(1).AssertOutputContains("invalid (still in use)")
	got = decode[[]map[string]string](t, s.Command("skriveri:doctor --json").AssertExitCode(1))
	if len(got) != 1 || got[0]["kind"] != "invalid" {
		t.Fatalf("got %v", got)
	}
}

// In an application run from the wrong directory, or one with no content
// yet, the content directory is missing: doctor says so, and fails.
func TestTheDoctorCommandReportsAMissingContentDirectory(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "content")
	client, cms := newCMS(t, dir, nil)

	client.Command("skriveri:doctor").
		AssertExitCode(1).
		AssertOutputContains("missing (no content)").
		AssertOutputContains("APP_BASE_PATH").
		AssertErrorOutputContains("Found 1 problem.")
	got := decode[[]map[string]string](t, client.Command("skriveri:doctor --json").AssertExitCode(1))
	if len(got) != 1 || got[0]["kind"] != "missing" || got[0]["path"] != dir || !strings.Contains(got[0]["message"], "not found at "+dir) || !strings.Contains(got[0]["message"], "SKRIVERI_CONTENT_PATH") {
		t.Fatalf("got %v", got)
	}
	problems := cms.Problems(client.Context())
	if len(problems) != 1 || problems[0].Kind != skriveri.ProblemMissing {
		t.Fatalf("problems = %v", problems)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("the content directory was created: %v", err)
	}
	client.Command("skriveri:collections --json").AssertSuccessful().AssertOutputContains("[]")
}
