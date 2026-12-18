package skriveri_test

import (
	"os"
	"regexp"
	"testing"
)

// TestTestsWorkflowRunsOnVersionTags guards the release gate: pushing a
// version tag must run the test workflow.
func TestTestsWorkflowRunsOnVersionTags(t *testing.T) {
	b, err := os.ReadFile(".github/workflows/tests.yml")
	if err != nil {
		t.Fatal(err)
	}
	re := regexp.MustCompile(`(?m)^  push:\n(?:    .*\n)*?    tags: \[.*v\*.*\]`)
	if !re.Match(b) {
		t.Error(`tests.yml must run on pushed version tags: add tags: ['v*'] under on.push`)
	}
}
