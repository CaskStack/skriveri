package docs_test

import (
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"
)

func TestFirstPage(t *testing.T) {
	if os.Getenv("GITHUB_ACTIONS") != "true" && os.Getenv("SKRIVERI_TEST_TUTORIAL") != "1" {
		t.Skip("Set SKRIVERI_TEST_TUTORIAL=1 to build the starter in a temporary directory.")
	}
	cmd := exec.Command("bash", "scripts/check-first-page.sh")
	cmd.Dir = ".."
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("starter tutorial: %v\n%s", err, out)
	}
	// Shown by go test -v, which CI uses for this test, so the log says what ran.
	t.Logf("%s", strings.TrimSpace(string(firstLine(out))))
	guide, err := os.ReadFile("getting-started.md")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`git clone --depth 1 --branch (\S+) `).FindSubmatch(guide)
	if m == nil {
		t.Fatal("getting-started.md has no git clone --branch line")
	}
	tag := string(m[1])
	if err := exec.Command("git", "rev-parse", "-q", "--verify", "refs/tags/"+tag+"^{commit}").Run(); err == nil {
		if !strings.Contains(string(out), "running against the documented tag "+tag) {
			t.Fatalf("tag %s exists, but the tutorial did not run against it:\n%s", tag, out)
		}
		return
	}
	if !strings.Contains(string(out), "not the documented tag") {
		t.Fatalf("tag %s does not exist; the tutorial must say it ran against HEAD:\n%s", tag, out)
	}
	t.Logf("WARNING: tag %s does not exist yet; the tutorial ran against HEAD, not the documented tag", tag)
}

// firstLine returns the script's opening line, which names the ref it ran against.
func firstLine(out []byte) []byte {
	line, _, _ := strings.Cut(string(out), "\n")
	return []byte(line)
}
