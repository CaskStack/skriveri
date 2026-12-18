//go:build darwin || dragonfly || freebsd || linux || netbsd || openbsd

package flatfile_test

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
	"github.com/caskstack/skriveri/storage/flatfile"
)

// holderEnv makes the test binary hold a working copy's lock in a
// publication that never ends, standing in for a process that crashes.
const holderEnv = "SKRIVERI_TEST_WORKING_COPY_HOLDER"

func TestWorkingCopyLockHolder(t *testing.T) {
	spec := os.Getenv(holderEnv)
	if spec == "" {
		t.Skip("run by TestWorkingCopyLockOfACrashedProcess")
	}
	root, id, _ := strings.Cut(spec, "|")
	s, err := flatfile.Open(root, flatfile.WithoutWatching())
	if err != nil {
		t.Fatal(err)
	}
	repo := s.Entries().(storage.WorkingCopyRepository)
	err = repo.CommitWorkingCopy(context.Background(), id, "first", func(context.Context) error {
		fmt.Println("holding")
		select {}
	})
	t.Fatal(err)
}

func TestWorkingCopyLockOfACrashedProcess(t *testing.T) {
	root := filepath.Join(t.TempDir(), "content")
	s, err := flatfile.Open(root, flatfile.WithoutWatching())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	repo := s.Entries().(storage.WorkingCopyRepository)
	ctx, id := t.Context(), content.NewID()
	w := &content.WorkingCopy{Entry: &content.Entry{ID: id}, Base: "live", Version: "first"}
	if err := repo.SaveWorkingCopy(ctx, w, ""); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command(os.Args[0], "-test.run=^TestWorkingCopyLockHolder$", "-test.v")
	cmd.Env = append(os.Environ(), holderEnv+"="+root+"|"+id)
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
	held := make(chan bool, 1)
	go func() {
		lines := bufio.NewScanner(out)
		for lines.Scan() {
			if lines.Text() == "holding" {
				held <- true
				break
			}
		}
		close(held)
	}()
	select {
	case ok := <-held:
		if !ok {
			t.Fatal("the holder ended before taking the lock")
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the holder did not take the lock")
	}

	w.Version = "second"
	if err := repo.SaveWorkingCopy(ctx, w, "first"); !errors.Is(err, storage.ErrWorkingCopyConflict) {
		t.Fatalf("while the holder runs: %v", err)
	}

	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	cmd.Wait()

	if err := repo.SaveWorkingCopy(ctx, w, "first"); err != nil {
		t.Fatalf("after the holder died: %v", err)
	}
	got, err := repo.FindWorkingCopy(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if got.Version != "second" {
		t.Fatalf("version = %q, want second", got.Version)
	}
	w.Version = "third"
	if err := repo.SaveWorkingCopy(ctx, w, "second"); err != nil {
		t.Fatalf("after recovery, the lock was not released: %v", err)
	}
}
