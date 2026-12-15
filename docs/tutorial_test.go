package docs_test

import (
	"os"
	"os/exec"
	"testing"
)

func TestFirstPage(t *testing.T) {
	if os.Getenv("GITHUB_ACTIONS") != "true" && os.Getenv("SKRIVERI_TEST_TUTORIAL") != "1" {
		t.Skip("Set SKRIVERI_TEST_TUTORIAL=1 to build the committed starter in a temporary directory.")
	}
	cmd := exec.Command("bash", "scripts/check-first-page.sh")
	cmd.Dir = ".."
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("starter tutorial: %v\n%s", err, out)
	}
}
