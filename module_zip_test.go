package skriveri_test

import (
	"archive/zip"
	"bytes"
	"io"
	"io/fs"
	"os/exec"
	"strings"
	"testing"

	"golang.org/x/mod/module"
	modzip "golang.org/x/mod/zip"

	"github.com/caskstack/skriveri"
)

func TestModuleZipAcceptsEveryCommittedPath(t *testing.T) {
	t.Parallel()
	release := module.Version{Path: "github.com/caskstack/skriveri", Version: "v" + skriveri.Version}
	if err := modzip.Create(io.Discard, release, committedFiles(t)); err != nil {
		t.Fatalf("go get could not download this commit as %s: %v", release, err)
	}
}

func committedFiles(t *testing.T) []modzip.File {
	t.Helper()
	var archive, stderr bytes.Buffer
	cmd := exec.Command("git", "-c", "core.autocrlf=input", "-c", "core.eol=lf", "archive", "--format=zip", "HEAD")
	cmd.Stdout, cmd.Stderr = &archive, &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("git archive HEAD: %v: %s", err, stderr.String())
	}
	reader, err := zip.NewReader(bytes.NewReader(archive.Bytes()), int64(archive.Len()))
	if err != nil {
		t.Fatalf("read git archive: %v", err)
	}
	var files []modzip.File
	for _, entry := range reader.File {
		if !strings.HasSuffix(entry.Name, "/") {
			files = append(files, archivedFile{entry})
		}
	}
	return files
}

type archivedFile struct{ entry *zip.File }

func (f archivedFile) Path() string                 { return f.entry.Name }
func (f archivedFile) Lstat() (fs.FileInfo, error)  { return f.entry.FileInfo(), nil }
func (f archivedFile) Open() (io.ReadCloser, error) { return f.entry.Open() }
