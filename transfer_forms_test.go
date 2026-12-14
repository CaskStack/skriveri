package skriveri_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// Form definitions share the configuration directory with collections.
// Switching storage drivers must leave hand-written YAML intact.
func TestTransferPreservesSharedFormFiles(t *testing.T) {
	t.Parallel()
	for _, command := range []string{"skriveri:import", "skriveri:export"} {
		t.Run(command, func(t *testing.T) {
			dir := t.TempDir()
			const source = "# Keep this comment.\ntitle: 'Contact'\nfields:\n  - {handle: name, type: text}\n"
			writeFile(t, dir, "forms/contact.yaml", source)
			client, _ := newCMS(t, dir, nil, onDatabase()...)
			client.Command(command + " " + dir).AssertSuccessful()
			got, err := os.ReadFile(filepath.Join(dir, "forms", "contact.yaml"))
			if err != nil || string(got) != source {
				t.Errorf("shared form after %s = %q, %v", command, got, err)
			}
		})
	}
}

func TestFormDefinitionRoundTripThroughImportAndExport(t *testing.T) {
	t.Parallel()
	src, config, out := t.TempDir(), t.TempDir(), t.TempDir()
	const source = "title: Contact\nfields:\n  - handle: name\n    type: text\n"
	writeFile(t, src, "forms/contact.yaml", source)
	client, _ := newCMS(t, config, nil, onDatabase()...)
	run := func(command string) {
		t.Helper()
		var result struct{ Forms int }
		raw := client.Command(command + " --json").AssertSuccessful().Stdout
		if err := json.Unmarshal([]byte(raw), &result); err != nil || result.Forms != 1 {
			t.Errorf("%s = %s, %v, want one form", command, raw, err)
		}
	}
	run("skriveri:import " + src + " --dry-run")
	if _, err := os.Stat(filepath.Join(config, "forms", "contact.yaml")); !os.IsNotExist(err) {
		t.Fatalf("expected no form after dry run, got %v", err)
	}
	run("skriveri:import " + src)
	run("skriveri:export " + out)
	got, err := os.ReadFile(filepath.Join(out, "forms", "contact.yaml"))
	if err != nil || string(got) != source {
		t.Errorf("exported form = %q, %v", got, err)
	}
}
