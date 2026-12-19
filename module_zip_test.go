package skriveri_test

import (
	"io"
	"testing"

	"golang.org/x/mod/module"
	"golang.org/x/mod/zip"

	"github.com/caskstack/skriveri"
)

func TestModuleZipAcceptsEveryCommittedPath(t *testing.T) {
	t.Parallel()
	release := module.Version{Path: "github.com/caskstack/skriveri", Version: "v" + skriveri.Version}
	if err := zip.CreateFromVCS(io.Discard, release, ".", "HEAD", ""); err != nil {
		t.Fatalf("go get could not download this commit as %s: %v", release, err)
	}
}
