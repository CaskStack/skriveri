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

// TestTestsWorkflowRunsRootPackageOnEachServer guards the root package's
// forEachDriver tests: the go job must run them on PostgreSQL, MySQL and
// MariaDB, not only on in-memory SQLite.
func TestTestsWorkflowRunsRootPackageOnEachServer(t *testing.T) {
	b, err := os.ReadFile(".github/workflows/tests.yml")
	if err != nil {
		t.Fatal(err)
	}
	for _, server := range []string{"POSTGRES", "MYSQL", "MARIADB"} {
		re := regexp.MustCompile(`SKRIVERI_TEST_DATABASE_URL="\$SKRIVERI_TEST_` + server + `_URL" go test [^\n]*-race[^\n]* \.\n`)
		if !re.Match(b) {
			t.Errorf(`tests.yml must run the root package on %s: add SKRIVERI_TEST_DATABASE_URL="$SKRIVERI_TEST_%s_URL" go test -race . to the go job`, server, server)
		}
	}
}
