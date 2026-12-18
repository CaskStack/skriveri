package flatfile_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
	"github.com/caskstack/skriveri/storage/flatfile"
)

// TestSubmissionFileLayout checks the file a submission is written as: its
// path, the key order, and that only what is set is written.
func TestSubmissionFileLayout(t *testing.T) {
	dir := t.TempDir()
	r := flatfile.NewSubmissions(dir)
	finalized := time.Date(2026, 12, 11, 9, 30, 0, 0, time.UTC)
	s := &content.Submission{
		ID: "01J00000000000000000000002", Form: "contact", Status: content.SubmissionSpam, Fake: true,
		CreatedAt: time.Date(2026, 12, 11, 9, 30, 0, 0, time.UTC), FinalizedAt: &finalized,
		Data: map[string]any{"name": "Ada", "message": "Hello.", "email": "ada@example.com", "yes": "true"},
	}
	if err := r.Save(t.Context(), s); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "contact", s.ID+".yaml"))
	if err != nil {
		t.Fatal(err)
	}
	want := `id: 01J00000000000000000000002
form: contact
status: spam
fake: true
created_at: 2026-12-11T09:30:00Z
finalized_at: 2026-12-11T09:30:00Z
data:
  email: ada@example.com
  message: Hello.
  name: Ada
  "yes": "true"
`
	if string(raw) != want {
		t.Errorf("file =\n%s\nwant\n%s", raw, want)
	}
	// A real submission to another site, not finalized: no fake, no
	// finalized_at, and a directory for the site.
	o := &content.Submission{ID: "01J00000000000000000000003", Form: "contact", Site: "no", CreatedAt: finalized}
	if err := r.Save(t.Context(), o); err != nil {
		t.Fatal(err)
	}
	raw, err = os.ReadFile(filepath.Join(dir, "contact", "no", o.ID+".yaml"))
	if err != nil {
		t.Fatal(err)
	}
	want = "id: 01J00000000000000000000003\nform: contact\nstatus: submitted\ncreated_at: 2026-12-11T09:30:00Z\ndata: {}\n"
	if string(raw) != want {
		t.Errorf("file =\n%s\nwant\n%s", raw, want)
	}
	// Writing again changes nothing, and leaves no temporary file.
	if err := r.Save(t.Context(), s); err != nil {
		t.Fatal(err)
	}
	again, _ := os.ReadFile(filepath.Join(dir, "contact", s.ID+".yaml"))
	if string(again) == "" || strings.Contains(string(again), "\t") {
		t.Errorf("file after saving again = %q", again)
	}
	entries, _ := os.ReadDir(filepath.Join(dir, "contact"))
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") {
			t.Errorf("a temporary file %s was left behind", e.Name())
		}
	}
}

// TestSubmissionsStayInTheirDirectory checks that no form, site, or ID
// reaches outside the directory.
func TestSubmissionsStayInTheirDirectory(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "submissions")
	r := flatfile.NewSubmissions(dir)
	ctx := t.Context()
	good := &content.Submission{Form: "contact", Data: map[string]any{"a": "b"}}
	if err := r.Save(ctx, good); err != nil {
		t.Fatal(err)
	}
	for _, s := range []*content.Submission{
		{Form: "../outside"},
		{Form: "contact/../../outside"},
		{Form: "contact", Site: "../outside"},
		{Form: "contact", ID: "../../outside"},
		{Form: "contact", ID: "01J00000000000000000000002/../../x"},
		{Form: ".."},
		{Form: "."},
		{Form: `contact\..\x`},
	} {
		if err := r.Save(ctx, s); err == nil {
			t.Errorf("Save(%+v): no error", s)
		}
	}
	for _, q := range []storage.SubmissionQuery{{Form: "../outside"}, {Form: "contact", Site: "../.."}, {Form: ".."}} {
		if _, err := r.List(ctx, q); err == nil {
			t.Errorf("List(%+v): no error", q)
		}
		if _, err := r.DeleteWhere(ctx, q); err == nil {
			t.Errorf("DeleteWhere(%+v): no error", q)
		}
	}
	for _, id := range []string{"../" + good.ID, "../../" + good.ID, good.ID + "/../" + good.ID, ""} {
		if _, err := r.Find(ctx, "contact", id); err == nil {
			t.Errorf("Find(%q): no error", id)
		}
		if err := r.Delete(ctx, "contact", id); err == nil {
			t.Errorf("Delete(%q): no error", id)
		}
	}
	// Nothing but the one submission was written anywhere.
	var files []string
	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			files = append(files, path)
		}
		return nil
	})
	if len(files) != 1 || files[0] != filepath.Join(dir, "contact", good.ID+".yaml") {
		t.Errorf("files written = %v, want only the one submission", files)
	}
}

// TestSubmissionCheck checks what CheckSubmissions reports, and that the
// listing skips what it cannot read.
func TestSubmissionCheck(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "submissions")
	r := flatfile.NewSubmissions(dir)
	ctx := t.Context()
	if problems, err := r.CheckSubmissions(ctx); err != nil || len(problems) != 0 {
		t.Fatalf("CheckSubmissions of a directory that does not exist = %v, %v; want none", problems, err)
	}
	good := &content.Submission{Form: "contact", Data: map[string]any{"a": "b"}}
	if err := r.Save(ctx, good); err != nil {
		t.Fatal(err)
	}
	write := func(rel, text string) string {
		t.Helper()
		path := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	broken := content.NewID()
	brokenPath := write("contact/"+broken+".yaml", "id: [\n")
	wrongForm := content.NewID()
	wrongPath := write("contact/"+wrongForm+".yaml", "id: "+wrongForm+"\nform: other\nstatus: submitted\ncreated_at: 2026-12-11T09:30:00Z\ndata: {}\n")
	stray := write("contact/notes.yaml", "hello: world\n")
	write("contact/.hidden.yaml", "ignored")
	problems, err := r.CheckSubmissions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, p := range problems {
		got[p.Path] = p.Err.Error()
		if p.Unwritable || !strings.HasPrefix(p.Err.Error(), "skriveri:") {
			t.Errorf("problem %+v", p)
		}
	}
	if len(got) != 3 || got[brokenPath] == "" || got[wrongPath] == "" || got[stray] == "" {
		t.Errorf("CheckSubmissions = %v, want the broken, misplaced, and stray files", got)
	}
	if !strings.Contains(got[wrongPath], "belongs in") {
		t.Errorf("the misplaced file's problem does not say where it belongs: %s", got[wrongPath])
	}
	// The listing skips what it cannot read.
	list, err := r.List(ctx, storage.SubmissionQuery{Form: "contact", Status: "submitted"})
	if err != nil || len(list) != 1 || list[0].ID != good.ID {
		t.Errorf("List = %v, %v; want only the good submission", list, err)
	}
	if err := os.Remove(brokenPath); err != nil {
		t.Fatal(err)
	}
	if problems, _ = r.CheckSubmissions(ctx); len(problems) != 2 {
		t.Errorf("after removing one, CheckSubmissions = %v, want 2 problems", problems)
	}
	// A directory that cannot be written to is reported.
	if os.Geteuid() != 0 {
		if err := os.Chmod(dir, 0o500); err != nil {
			t.Fatal(err)
		}
		defer os.Chmod(dir, 0o755)
		problems, _ = r.CheckSubmissions(ctx)
		unwritable := false
		for _, p := range problems {
			unwritable = unwritable || p.Unwritable
		}
		if !unwritable {
			t.Errorf("a read-only directory is not reported as unwritable: %v", problems)
		}
	}
}

// TestSubmissionsReadFilesOnlyWhenTheQueryNeedsThem checks the cost the
// doc comment states: a listing without a filter on a file's contents reads
// only the page's files.
func TestSubmissionsReadFilesOnlyWhenTheQueryNeedsThem(t *testing.T) {
	dir := t.TempDir()
	r := flatfile.NewSubmissions(dir)
	ctx := t.Context()
	var ids []string
	for i := range 5 {
		s := &content.Submission{Form: "contact", Data: map[string]any{"i": int64(i)}}
		if err := r.Save(ctx, s); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, s.ID)
	}
	// Corrupt every file but the newest two: a page of two still lists, and
	// Count still counts all five, so neither read the others.
	for _, id := range ids[:3] {
		if err := os.WriteFile(filepath.Join(dir, "contact", id+".yaml"), []byte("not: [valid"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	list, err := r.List(ctx, storage.SubmissionQuery{Form: "contact", Limit: 2})
	if err != nil || len(list) != 2 {
		t.Fatalf("List = %v, %v; want the newest two", list, err)
	}
	if n, err := r.Count(ctx, storage.SubmissionQuery{Form: "contact"}); err != nil || n != 5 {
		t.Fatalf("Count = %d, %v; want 5 without reading any file", n, err)
	}
	// A filter on the contents reads every file, and skips the unreadable.
	if n, err := r.Count(ctx, storage.SubmissionQuery{Form: "contact", Status: "submitted"}); err != nil || n != 2 {
		t.Fatalf("Count(status) = %d, %v; want 2", n, err)
	}
}

// garble overwrites a submission file with unparsable bytes of the same
// size and gives it back its modification time, so only a read of its
// contents can tell it changed.
func garble(t *testing.T, path string) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	junk := "[" + strings.Repeat("x", int(info.Size())-1)
	if err := os.WriteFile(path, []byte(junk), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
}

// TestSubmissionFiltersParseEachFileOncePerChange checks that a query that
// filters on a file's contents parses each file once until it changes: a
// second Count costs a stat per file, and a filtered List then reads only
// the files of its page.
func TestSubmissionFiltersParseEachFileOncePerChange(t *testing.T) {
	dir := t.TempDir()
	r := flatfile.NewSubmissions(dir)
	ctx := t.Context()
	var ids []string
	for i := range 5 {
		s := &content.Submission{Form: "contact", Data: map[string]any{"i": int64(i)}}
		if err := r.Save(ctx, s); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, s.ID)
	}
	q := storage.SubmissionQuery{Form: "contact", Status: content.SubmissionSubmitted}
	if n, err := r.Count(ctx, q); err != nil || n != 5 {
		t.Fatalf("Count = %d, %v; want 5", n, err)
	}
	// The three oldest change in a way only a parse would see.
	for _, id := range ids[:3] {
		garble(t, filepath.Join(dir, "contact", id+".yaml"))
	}
	if n, err := r.Count(ctx, q); err != nil || n != 5 {
		t.Fatalf("Count again = %d, %v; want 5 from what the first Count read", n, err)
	}
	q.Limit = 2
	list, err := r.List(ctx, q)
	if err != nil || len(list) != 2 || list[0].ID != ids[4] || list[1].ID != ids[3] {
		t.Fatalf("List = %v, %v; want the newest two, reading only them", list, err)
	}
	// A file that changes is read again.
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(filepath.Join(dir, "contact", ids[0]+".yaml"), later, later); err != nil {
		t.Fatal(err)
	}
	q.Limit = 0
	if n, err := r.Count(ctx, q); err != nil || n != 4 {
		t.Fatalf("Count after a change = %d, %v; want 4, skipping the unreadable file", n, err)
	}
}

// TestSubmissionLimitCountsAnUnreadableFile checks that an unreadable file
// takes a place under a form's limit, rather than refusing every
// submission to the form.
func TestSubmissionLimitCountsAnUnreadableFile(t *testing.T) {
	dir := t.TempDir()
	r := flatfile.NewSubmissions(dir)
	ctx := t.Context()
	for range 2 {
		if err := r.Save(ctx, &content.Submission{Form: "contact", Data: map[string]any{}}); err != nil {
			t.Fatal(err)
		}
	}
	list, err := r.List(ctx, storage.SubmissionQuery{Form: "contact", Limit: 1})
	if err != nil || len(list) != 1 {
		t.Fatalf("List = %v, %v", list, err)
	}
	if err := os.WriteFile(filepath.Join(dir, "contact", list[0].ID+".yaml"), []byte("not: [valid"), 0o644); err != nil {
		t.Fatal(err)
	}
	saved, err := r.SaveWithinLimit(ctx, &content.Submission{Form: "contact", Data: map[string]any{}}, time.Time{}, 3)
	if err != nil || !saved {
		t.Fatalf("SaveWithinLimit(3) = %v, %v; want saved, with the unreadable file taking one place", saved, err)
	}
	saved, err = r.SaveWithinLimit(ctx, &content.Submission{Form: "contact", Data: map[string]any{}}, time.Time{}, 3)
	if err != nil || saved {
		t.Fatalf("SaveWithinLimit(3) when full = %v, %v; want false, nil", saved, err)
	}
}

// TestSubmissionReadErrorsAreNotRemembered checks that a file the system
// could not read is read again by the next query, though its modification
// time and size have not changed, while a file whose contents are wrong is
// remembered as such.
func TestSubmissionReadErrorsAreNotRemembered(t *testing.T) {
	dir := t.TempDir()
	var failing atomic.Bool
	r := flatfile.NewSubmissions(dir, flatfile.WithSubmissionsReadFile(func(path string) ([]byte, error) {
		if failing.Load() {
			return nil, &fs.PathError{Op: "open", Path: path, Err: syscall.EMFILE}
		}
		return os.ReadFile(path)
	}))
	ctx := t.Context()
	for range 2 {
		if err := r.Save(ctx, &content.Submission{Form: "contact", Data: map[string]any{}}); err != nil {
			t.Fatal(err)
		}
	}
	q := storage.SubmissionQuery{Form: "contact", Status: content.SubmissionSubmitted}
	failing.Store(true)
	if n, err := r.Count(ctx, q); err != nil || n != 0 {
		t.Fatalf("Count while reads fail = %d, %v; want 0", n, err)
	}
	if problems, err := r.CheckSubmissions(ctx); err != nil || len(problems) != 2 {
		t.Fatalf("CheckSubmissions while reads fail = %v, %v; want both files", problems, err)
	}
	failing.Store(false)
	if n, err := r.Count(ctx, q); err != nil || n != 2 {
		t.Fatalf("Count once readable = %d, %v; want 2", n, err)
	}
	if list, err := r.List(ctx, q); err != nil || len(list) != 2 {
		t.Fatalf("List once readable = %v, %v; want both", list, err)
	}
	if problems, err := r.CheckSubmissions(ctx); err != nil || len(problems) != 0 {
		t.Fatalf("CheckSubmissions once readable = %v, %v; want none", problems, err)
	}
	saved, err := r.SaveWithinLimit(ctx, &content.Submission{Form: "contact", Data: map[string]any{}}, time.Now().Add(time.Hour), 1)
	if err != nil || !saved {
		t.Fatalf("SaveWithinLimit since later = %v, %v; want saved, the readable files being older", saved, err)
	}
}
