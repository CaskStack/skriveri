package flatfile_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
	"github.com/caskstack/skriveri/storage/flatfile"
	"github.com/caskstack/skriveri/storage/storagetest"
)

// TestFormContract runs the form definition suite on its own, with the
// field type registry given and a configuration-only store.
func TestFormContract(t *testing.T) {
	for name, opts := range map[string][]flatfile.Option{
		"registry":     {flatfile.WithoutWatching(), flatfile.WithFormFieldTypes(content.NewFormFieldTypes())},
		"without":      {flatfile.WithoutWatching(), flatfile.WithoutEntries()},
		"watching":     {flatfile.WithDebounce(5 * time.Millisecond)},
		"config watch": {flatfile.WithDebounce(5 * time.Millisecond), flatfile.WithoutEntries()},
	} {
		t.Run(name, func(t *testing.T) {
			storagetest.RunForms(t, func(t *testing.T) (storage.Store, context.Context) {
				s, err := flatfile.Open(t.TempDir(), opts...)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { s.Close() })
				return s, t.Context()
			})
		})
	}
}

func TestSubmissionContract(t *testing.T) {
	storagetest.RunSubmissions(t, func(t *testing.T) (storage.SubmissionRepository, context.Context) {
		return flatfile.NewSubmissions(filepath.Join(t.TempDir(), "storage", "submissions")), t.Context()
	})
}

// TestSubmissionContractShared runs the suite with every call on a new
// repository over the same directory, as separate processes see it.
func TestSubmissionContractShared(t *testing.T) {
	storagetest.RunSubmissions(t, func(t *testing.T) (storage.SubmissionRepository, context.Context) {
		return sharedSubmissions{dir: t.TempDir()}, t.Context()
	})
}

type sharedSubmissions struct{ dir string }

func (s sharedSubmissions) r() *flatfile.Submissions { return flatfile.NewSubmissions(s.dir) }

func (s sharedSubmissions) Save(ctx context.Context, sub *content.Submission) error {
	return s.r().Save(ctx, sub)
}

func (s sharedSubmissions) Find(ctx context.Context, form, id string) (*content.Submission, error) {
	return s.r().Find(ctx, form, id)
}

func (s sharedSubmissions) List(ctx context.Context, q storage.SubmissionQuery) ([]*content.Submission, error) {
	return s.r().List(ctx, q)
}

func (s sharedSubmissions) Count(ctx context.Context, q storage.SubmissionQuery) (int, error) {
	return s.r().Count(ctx, q)
}

func (s sharedSubmissions) Delete(ctx context.Context, form, id string) error {
	return s.r().Delete(ctx, form, id)
}

func (s sharedSubmissions) DeleteWhere(ctx context.Context, q storage.SubmissionQuery) (int, error) {
	return s.r().DeleteWhere(ctx, q)
}

func (s sharedSubmissions) Forms(ctx context.Context) ([]string, error) { return s.r().Forms(ctx) }

func TestFormDefinitionsAreFiles(t *testing.T) {
	dir := t.TempDir()
	s, err := flatfile.Open(dir, flatfile.WithoutWatching(), flatfile.WithoutEntries())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	f, err := content.ParseForm("contact", []byte("title: Contact\nfields:\n  - handle: name\n    type: text\n"))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Forms().Save(t.Context(), f); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "forms", "contact.yaml"))
	if err != nil || string(raw) != "title: Contact\nfields:\n  - handle: name\n    type: text\n" {
		t.Fatalf("forms/contact.yaml = %q, %v", raw, err)
	}
}

// TestFormFiles checks what is read from files written by hand or by
// another process: a file that does not parse is a problem and not in the
// store, a form that fails the registry's check is a problem and stays in
// use, and a change on disk is seen.
func TestFormFiles(t *testing.T) {
	dir := t.TempDir()
	write := func(name, text string) {
		t.Helper()
		path := filepath.Join(dir, "forms", name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("good.yaml", "title: Good\nfields:\n  - handle: name\n    type: text\n")
	write("broken.yaml", "title: [unterminated\n")
	write("Not A Handle.yaml", "title: x\n")
	write("unknown-type.yaml", "fields:\n  - handle: x\n    type: hologram\n")
	write("notes.txt", "ignored")

	for name, tc := range map[string]struct {
		opts         []flatfile.Option
		want         []string
		wantProblems []string
	}{
		"no registry": {nil, []string{"good", "unknown-type"}, []string{"Not A Handle.yaml", "broken.yaml"}},
		"registry":    {[]flatfile.Option{flatfile.WithFormFieldTypes(content.NewFormFieldTypes())}, []string{"good", "unknown-type"}, []string{"Not A Handle.yaml", "broken.yaml", "unknown-type.yaml"}},
	} {
		t.Run(name, func(t *testing.T) {
			opts := append([]flatfile.Option{flatfile.WithoutWatching(), flatfile.WithoutEntries()}, tc.opts...)
			s, err := flatfile.Open(dir, opts...)
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			all, err := s.Forms().All(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, f := range all {
				got = append(got, f.Handle)
			}
			if strings.Join(got, ",") != strings.Join(tc.want, ",") {
				t.Errorf("All = %v, want %v", got, tc.want)
			}
			var problems []string
			for _, p := range s.Problems() {
				problems = append(problems, filepath.Base(p.Path))
				if !strings.HasPrefix(p.Err.Error(), "skriveri:") {
					t.Errorf("problem %s: %v lacks the skriveri: prefix", p.Path, p.Err)
				}
			}
			if strings.Join(problems, ",") != strings.Join(tc.wantProblems, ",") {
				t.Errorf("Problems = %v, want %v", problems, tc.wantProblems)
			}
			// With a registry, saving a form with an unknown type is refused.
			bad, _ := content.ParseForm("hologram", []byte("fields:\n  - handle: x\n    type: hologram\n"))
			err = s.Forms().Save(t.Context(), bad)
			if (len(tc.opts) > 0) != (err != nil) {
				t.Errorf("Save of a form with an unknown field type: %v", err)
			}
			if err == nil {
				_ = s.Forms().Delete(t.Context(), "hologram")
			}
		})
	}
}

// TestFormsSeenWhenChangedOnDisk checks the watcher reloads form files.
func TestFormsSeenWhenChangedOnDisk(t *testing.T) {
	dir := t.TempDir()
	s, err := flatfile.Open(dir, flatfile.WithoutEntries(), flatfile.WithDebounce(5*time.Millisecond))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	path := filepath.Join(dir, "forms", "late.yaml")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("title: Late\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		if f, err := s.Forms().Find(t.Context(), "late"); err == nil && f.Title == "Late" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("a form file written to disk was not seen")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := s.Forms().Find(t.Context(), "late"); err != nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("a form file removed from disk was still there")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func (s sharedSubmissions) SaveWithinLimit(ctx context.Context, sub *content.Submission, since time.Time, limit int) (bool, error) {
	return s.r().SaveWithinLimit(ctx, sub, since, limit)
}
