package skriveri_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/caskstack/skriveri/content"
)

func TestPageTreeTransfer(t *testing.T) {
	t.Parallel()
	src, config, out := t.TempDir(), t.TempDir(), t.TempDir()
	const path = "trees/fr/pages.yaml"
	source := "items:\n  - entry: " + content.NewID() + "\n    children:\n      - entry: " + content.NewID() + "\n"
	writeFile(t, src, path, source)
	client, _ := newCMS(t, config, nil, onDatabase()...)
	run := func(command string) {
		t.Helper()
		var result struct {
			PageTrees int `json:"page_trees"`
		}
		raw := client.Command(command + " --json").AssertSuccessful().Stdout
		if err := json.Unmarshal([]byte(raw), &result); err != nil || result.PageTrees != 1 {
			t.Errorf("%s = %s, %v, want one tree", command, raw, err)
		}
	}
	run("skriveri:import " + src + " --dry-run")
	if _, err := os.Stat(filepath.Join(config, path)); !os.IsNotExist(err) {
		t.Fatalf("expected no tree after dry run, got %v", err)
	}
	run("skriveri:import " + src)
	run("skriveri:export " + out)
	if got, err := os.ReadFile(filepath.Join(out, path)); err != nil || string(got) != source {
		t.Errorf("exported tree = %q, %v", got, err)
	}
}

func TestPageTreeTransferSharedDirectory(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	const source = "# Keep the original file.\nitems: []\n"
	writeFile(t, dir, "trees/pages.yaml", source)
	client, _ := newCMS(t, dir, nil, onDatabase()...)
	for _, command := range []string{"skriveri:import", "skriveri:export"} {
		client.Command(command + " " + dir).AssertSuccessful()
		if got, err := os.ReadFile(filepath.Join(dir, "trees", "pages.yaml")); err != nil || string(got) != source {
			t.Fatalf("shared tree after %s = %q, %v", command, got, err)
		}
	}
}
