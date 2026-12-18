package skriveri_test

import (
	"os"
	"strings"
	"testing"

	"github.com/caskstack/skriveri"
)

// checkReleaseTag says what is wrong when a pushed Git tag is not the release
// the Version constant names, and returns "" when they agree.
func checkReleaseTag(tag, version string) string {
	if want := "v" + version; tag != want {
		return "tag " + tag + " does not match skriveri.Version " + version + ": the tag must be " + want + "; fix the constant or push the right tag"
	}
	return ""
}

func TestCheckReleaseTag(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, tag, version string
		ok                 bool
	}{
		{"match", "v1.0.0-rc.3", "1.0.0-rc.3", true},
		{"stable match", "v1.2.3", "1.2.3", true},
		{"older tag", "v1.0.0-rc.2", "1.0.0-rc.3", false},
		{"missing v", "1.0.0-rc.3", "1.0.0-rc.3", false},
		{"prefix only", "v1.0.0", "1.0.0-rc.3", false},
		{"empty tag", "", "1.0.0", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			got := checkReleaseTag(c.tag, c.version)
			if c.ok && got != "" {
				t.Fatalf("want no problem, got %q", got)
			}
			if !c.ok && !strings.Contains(got, "v"+c.version) {
				t.Fatalf("want a message naming the expected tag v%s, got %q", c.version, got)
			}
		})
	}
}

// TestReleaseTagMatchesVersion fails a tag run whose tag is not "v" plus
// skriveri.Version. It does nothing outside a tag push.
func TestReleaseTagMatchesVersion(t *testing.T) {
	if os.Getenv("GITHUB_REF_TYPE") != "tag" {
		t.Skip("not a tag run")
	}
	if msg := checkReleaseTag(os.Getenv("GITHUB_REF_NAME"), skriveri.Version); msg != "" {
		t.Fatal(msg)
	}
}
