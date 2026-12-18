package skriveri_test

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri"
	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
	"github.com/caskstack/skriveri/storage/database"
	"github.com/caskstack/skriveri/storage/flatfile"
)

// exportSite is a site with three contact submissions, oldest first:
// Ada's, one whose values start like formulas, and one with a comma, a
// quote, and a line break.
func exportSite(t *testing.T, driver []laraveltest.Option, o formOptions) (*formSite, []*content.Submission) {
	t.Helper()
	s := newFormSite(t, driver, o)
	var subs []*content.Submission
	for i, data := range []map[string]any{
		{"name": "Ada", "email": "ada@example.com", "topic": "support", "message": "Hello."},
		{"name": "=HYPERLINK(\"x\")", "email": "evil@example.com", "topic": "sales", "company": "+1+1", "message": "-2+3"},
		{"name": "Smith, \"Bob\"", "email": "bob@example.com", "message": "line one\nline two"},
	} {
		s.TravelTo(time.Date(2027, 3, 10, 9, i, 0, 0, time.UTC))
		subs = append(subs, s.submit(t, skriveri.FormInput{Data: data}))
	}

	return s, subs
}

func export(t *testing.T, s *formSite, o skriveri.ExportOptions) string {
	t.Helper()
	var b bytes.Buffer
	if err := s.cms.ExportSubmissions(s.ctx(), "contact", o, &b); err != nil {
		t.Fatalf("ExportSubmissions: %v", err)
	}

	return b.String()
}

func readCSV(t *testing.T, text string, comma rune) [][]string {
	t.Helper()
	r := csv.NewReader(strings.NewReader(text))
	r.Comma = comma
	rows, err := r.ReadAll()
	if err != nil {
		t.Fatalf("not CSV: %v\n%s", err, text)
	}

	return rows
}

func TestSubmissionsExportAsCSV(t *testing.T) {
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s, subs := exportSite(t, driver, formOptions{})
		rows := readCSV(t, export(t, s, skriveri.ExportOptions{}), ',')
		if want := []string{"id", "date", "name", "email", "topic", "company", "message"}; !slices.Equal(rows[0], want) {
			t.Fatalf("header = %v, want %v", rows[0], want)
		}
		if len(rows) != 4 {
			t.Fatalf("%d rows", len(rows))
		}
		// Newest first, with values worded for people, and the cells that
		// a spreadsheet would run as formulas guarded.
		if rows[1][0] != subs[2].ID || rows[1][1] != "2027-03-10T09:02:00Z" || rows[1][2] != "Smith, \"Bob\"" || rows[1][6] != "line one\nline two" || rows[1][4] != "" {
			t.Errorf("row 1 = %q", rows[1])
		}
		if rows[2][2] != `'=HYPERLINK("x")` || rows[2][4] != "Sales" || rows[2][5] != "'+1+1" || rows[2][6] != "'-2+3" {
			t.Errorf("row 2 = %q: formulas must be guarded, a select shows its label", rows[2])
		}
		if rows[3][0] != subs[0].ID || rows[3][4] != "Support" {
			t.Errorf("row 3 = %q", rows[3])
		}
	})
}

func TestCSVColumnsAreChosenAndKeepTheFormsOrder(t *testing.T) {
	t.Parallel()
	s, _ := exportSite(t, nil, formOptions{})
	rows := readCSV(t, export(t, s, skriveri.ExportOptions{Columns: []string{"message", "email", "id"}}), ',')
	if want := []string{"id", "email", "message"}; !slices.Equal(rows[0], want) || len(rows[1]) != 3 {
		t.Errorf("rows = %q", rows)
	}
	var b bytes.Buffer
	err := s.cms.ExportSubmissions(s.ctx(), "contact", skriveri.ExportOptions{Columns: []string{"nope"}}, &b)
	if err == nil || !strings.Contains(err.Error(), `no column "nope"`) || !strings.Contains(err.Error(), "id, date, name") {
		t.Errorf("an unknown column: %v", err)
	}
	err = s.cms.ExportSubmissions(s.ctx(), "contact", skriveri.ExportOptions{Format: "xml"}, &b)
	if err == nil || !strings.Contains(err.Error(), `"xml"`) || !strings.Contains(err.Error(), "csv, json") {
		t.Errorf("an unknown format: %v", err)
	}
	if b.Len() != 0 {
		t.Error("a failed export wrote")
	}
}

func TestTheCSVDelimiterAndHeadersAreSettings(t *testing.T) {
	t.Parallel()
	s, _ := exportSite(t, nil, formOptions{env: map[string]string{"SKRIVERI_FORMS_CSV_DELIMITER": ";", "SKRIVERI_FORMS_CSV_HEADERS": "display"}})
	text := export(t, s, skriveri.ExportOptions{Columns: []string{"id", "name", "email"}})
	rows := readCSV(t, text, ';')
	if want := []string{"ID", "Your name", "Email"}; !slices.Equal(rows[0], want) {
		t.Errorf("header = %q, want %q", rows[0], want)
	}
	if strings.Contains(strings.SplitN(text, "\n", 2)[0], ",") {
		t.Errorf("the header uses commas: %s", text)
	}

	s, _ = exportSite(t, nil, formOptions{env: map[string]string{"SKRIVERI_FORMS_CSV_DELIMITER": "tab"}})
	rows = readCSV(t, export(t, s, skriveri.ExportOptions{Columns: []string{"name", "email"}}), '\t')
	if len(rows[0]) != 2 || rows[1][0] != "Smith, \"Bob\"" {
		t.Errorf("tab separated: %q", rows)
	}
}

func TestSubmissionsExportAsJSONWithStoredValues(t *testing.T) {
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s, subs := exportSite(t, driver, formOptions{})
		var got []map[string]any
		text := export(t, s, skriveri.ExportOptions{Format: "json"})
		if err := json.Unmarshal([]byte(text), &got); err != nil {
			t.Fatalf("not JSON: %v\n%s", err, text)
		}
		if len(got) != 3 || got[0]["id"] != subs[2].ID || got[0]["date"] != "2027-03-10T09:02:00Z" {
			t.Fatalf("got = %v", got)
		}
		// Stored values, not worded ones, and no guard.
		if got[1]["name"] != `=HYPERLINK("x")` || got[1]["topic"] != "sales" || got[0]["topic"] != nil {
			t.Errorf("values = %v", got[1])
		}
		// The keys come in the order of the columns.
		if !strings.HasPrefix(strings.TrimSpace(strings.TrimPrefix(text, "[")), `{"id"`) || strings.Index(text, `"date"`) > strings.Index(text, `"name"`) {
			t.Errorf("key order: %s", text)
		}
		// No submissions is an empty array.
		other := s.saveForm(t, "empty", "fields:\n  - {handle: a, type: text}\n")
		var b bytes.Buffer
		if err := s.cms.ExportSubmissions(s.ctx(), other.Handle, skriveri.ExportOptions{Format: "json"}, &b); err != nil || strings.TrimSpace(b.String()) != "[]" {
			t.Errorf("empty = %q, %v", b.String(), err)
		}
	})
}

func TestExportsSelectByStatusAndSite(t *testing.T) {
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := newFormSite(t, driver, formOptions{exts: []skriveri.Extension{fakeShelves{}}})
		s.saveForm(t, "keeps", "honeypot_behavior: spam\nfields:\n  - {handle: name, type: text}\n")
		inB := fakeShelves{}.InSite(s.ctx(), "b")
		for _, ctx := range []context.Context{s.ctx(), inB} {
			if _, err := s.cms.SubmitForm(ctx, "keeps", named("real")); err != nil {
				t.Fatal(err)
			}
		}
		bot := named("bot")
		bot.Honeypot = "x"
		_, _ = s.cms.SubmitForm(s.ctx(), "keeps", bot)
		count := func(ctx context.Context, o skriveri.ExportOptions) int {
			var b bytes.Buffer
			if err := s.cms.ExportSubmissions(ctx, "keeps", o, &b); err != nil {
				t.Fatal(err)
			}
			return len(readCSV(t, b.String(), ',')) - 1
		}
		if n := count(s.ctx(), skriveri.ExportOptions{}); n != 1 {
			t.Errorf("submitted in the default site: %d", n)
		}
		if n := count(s.ctx(), skriveri.ExportOptions{AllSites: true}); n != 2 {
			t.Errorf("submitted in every site: %d", n)
		}
		if n := count(s.ctx(), skriveri.ExportOptions{Status: "spam"}); n != 1 {
			t.Errorf("spam: %d", n)
		}
		if n := count(inB, skriveri.ExportOptions{}); n != 1 {
			t.Errorf("submitted in b: %d", n)
		}
		if err := s.cms.ExportSubmissions(s.ctx(), "keeps", skriveri.ExportOptions{Status: "weird"}, io.Discard); err == nil {
			t.Error("a bad status was accepted")
		}
	})
}

// xmlExporter is an exporter of an application's own.
type xmlExporter struct{}

func (xmlExporter) Handle() string      { return "lines" }
func (xmlExporter) Title() string       { return "Lines" }
func (xmlExporter) Extension() string   { return "txt" }
func (xmlExporter) ContentType() string { return "text/plain" }
func (xmlExporter) Export(_ context.Context, d skriveri.ExportData, w io.Writer) error {
	io.WriteString(w, d.Form.Handle+"\n")
	for row, err := range d.Rows {
		if err != nil {
			return err
		}
		io.WriteString(w, strings.Join(row.Display, "|")+"\n")
	}

	return nil
}

func TestACustomExporterIsListedAndUsed(t *testing.T) {
	t.Parallel()
	s, subs := exportSite(t, nil, formOptions{configure: func(cfg *skriveri.Config) {
		cfg.FormExporters = []skriveri.FormExporter{xmlExporter{}}
	}})
	var handles []string
	for _, e := range s.cms.FormExporters() {
		handles = append(handles, e.Handle())
	}
	if !slices.Equal(handles, []string{"csv", "json", "lines"}) {
		t.Errorf("exporters = %v", handles)
	}
	text := export(t, s, skriveri.ExportOptions{Format: "lines", Columns: []string{"id", "name"}})
	lines := strings.Split(strings.TrimSpace(text), "\n")
	if lines[0] != "contact" || len(lines) != 4 || lines[1] != subs[2].ID+"|Smith, \"Bob\"" {
		t.Errorf("output = %q", lines)
	}
}

// pagedRepo counts the pages an export reads.
type pagedRepo struct {
	storage.SubmissionRepository
	mu     sync.Mutex
	limits []int
}

func (p *pagedRepo) List(ctx context.Context, q storage.SubmissionQuery) ([]*content.Submission, error) {
	p.mu.Lock()
	p.limits = append(p.limits, q.Limit)
	p.mu.Unlock()

	return p.SubmissionRepository.List(ctx, q)
}

func TestAnExportReadsPageByPage(t *testing.T) {
	for name, tc := range map[string]struct {
		driver []laraveltest.Option
		repo   func(t *testing.T) storage.SubmissionRepository
	}{
		"flatfile": {nil, func(t *testing.T) storage.SubmissionRepository { return flatfile.NewSubmissions(t.TempDir()) }},
		"database": {onDatabase(), func(*testing.T) storage.SubmissionRepository { return database.NewSubmissions() }},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			paged := &pagedRepo{SubmissionRepository: tc.repo(t)}
			s := newFormSite(t, tc.driver, formOptions{configure: func(cfg *skriveri.Config) { cfg.Submissions = paged }})
			skriveri.SetExportPageSize(s.cms, 2)
			var ids []string
			for i := range 5 {
				s.TravelTo(time.Date(2027, 3, 10, 9, i, 0, 0, time.UTC))
				ids = append(ids, s.submit(t, validContact()).ID)
			}
			paged.limits = nil
			rows := readCSV(t, export(t, s, skriveri.ExportOptions{Columns: []string{"id"}}), ',')
			var got []string
			for _, r := range rows[1:] {
				got = append(got, r[0])
			}
			slices.Reverse(ids)
			if !slices.Equal(got, ids) {
				t.Errorf("exported %v, want %v", got, ids)
			}
			if !slices.Equal(paged.limits, []int{2, 2, 2}) {
				t.Errorf("pages read with limits %v, want 2, 2, 2", paged.limits)
			}
		})
	}
}

// deletingRepo deletes a submission after the first page is read, as a
// moderator might while an export runs.
type deletingRepo struct {
	storage.SubmissionRepository
	once   sync.Once
	delete string
}

func (r *deletingRepo) List(ctx context.Context, q storage.SubmissionQuery) ([]*content.Submission, error) {
	list, err := r.SubmissionRepository.List(ctx, q)
	r.once.Do(func() { _ = r.SubmissionRepository.Delete(ctx, q.Form, r.delete) })

	return list, err
}

func TestAnExportSurvivesWritesWhileItRuns(t *testing.T) {
	for name, tc := range map[string]struct {
		driver []laraveltest.Option
		repo   func(t *testing.T) storage.SubmissionRepository
	}{
		"flatfile": {nil, func(t *testing.T) storage.SubmissionRepository { return flatfile.NewSubmissions(t.TempDir()) }},
		"database": {onDatabase(), func(*testing.T) storage.SubmissionRepository { return database.NewSubmissions() }},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			repo := &deletingRepo{SubmissionRepository: tc.repo(t)}
			s := newFormSite(t, tc.driver, formOptions{configure: func(cfg *skriveri.Config) { cfg.Submissions = repo }})
			skriveri.SetExportPageSize(s.cms, 2)
			var ids []string
			for i := range 5 {
				s.TravelTo(time.Date(2027, 3, 10, 9, i, 0, 0, time.UTC))
				ids = append(ids, s.submit(t, validContact()).ID)
			}
			repo.delete = ids[4] // the newest, which the first page holds
			rows := readCSV(t, export(t, s, skriveri.ExportOptions{Columns: []string{"id"}}), ',')
			var got []string
			for _, r := range rows[1:] {
				got = append(got, r[0])
			}
			want := []string{ids[4], ids[3], ids[2], ids[1], ids[0]}
			if !slices.Equal(got, want) {
				t.Errorf("exported %v, want %v: none skipped", got, want)
			}
		})
	}
}

func TestAnExportCanIncludeRemovedFields(t *testing.T) {
	s, _ := exportSite(t, nil, formOptions{})
	s.TravelTo(time.Date(2027, 3, 11, 9, 0, 0, 0, time.UTC))
	eve := s.submit(t, skriveri.FormInput{Data: map[string]any{"name": "Eve", "email": "eve@example.com", "message": "Hi."}})
	repo, err := s.cms.SubmissionStore()
	if err != nil {
		t.Fatal(err)
	}
	eve.Data["old_field"] = "kept" // a field the form has since dropped
	if err := repo.Save(s.ctx(), eve); err != nil {
		t.Fatal(err)
	}
	plain := readCSV(t, export(t, s, skriveri.ExportOptions{}), ',')
	if slices.Contains(plain[0], "old_field") {
		t.Errorf("header %v has the removed field without IncludeRemoved", plain[0])
	}
	rows := readCSV(t, export(t, s, skriveri.ExportOptions{IncludeRemoved: true}), ',')
	last := len(rows[0]) - 1
	if rows[0][last] != "old_field" || rows[1][last] != "kept" {
		t.Errorf("header %v, newest row %v: want old_field last, holding kept", rows[0], rows[1])
	}
}

// A submission's ID and its date may disagree (an imported one keeps its
// own date), so the export must page on the ID the repositories order by.
func TestAnExportEndsWhenDatesDisagreeWithIDs(t *testing.T) {
	for name, tc := range map[string]struct {
		driver []laraveltest.Option
		repo   func(t *testing.T) storage.SubmissionRepository
	}{
		"flatfile": {nil, func(t *testing.T) storage.SubmissionRepository { return flatfile.NewSubmissions(t.TempDir()) }},
		"database": {onDatabase(), func(*testing.T) storage.SubmissionRepository { return database.NewSubmissions() }},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newFormSite(t, tc.driver, formOptions{configure: func(cfg *skriveri.Config) { cfg.Submissions = tc.repo(t) }})
			skriveri.SetExportPageSize(s.cms, 2)
			repo, err := s.cms.SubmissionStore()
			if err != nil {
				t.Fatal(err)
			}
			base := time.Date(2027, 3, 10, 10, 0, 0, 0, time.UTC)
			// By ID, newest first: 5, 4, 3, 2, 1, with these minutes.
			minutes := map[int]int{5: 50, 4: 40, 3: 30, 2: 40, 1: 10}
			var want []string
			for n := 5; n >= 1; n-- {
				id := fmt.Sprintf("01K%023d", n)
				want = append(want, id)
				sub := &content.Submission{ID: id, Form: "contact", Status: content.SubmissionSubmitted, CreatedAt: base.Add(time.Duration(minutes[n]) * time.Minute), Data: map[string]any{"name": "N"}}
				if err := repo.Save(s.ctx(), sub); err != nil {
					t.Fatal(err)
				}
			}
			rows := readCSV(t, export(t, s, skriveri.ExportOptions{Columns: []string{"id"}}), ',')
			var got []string
			for _, r := range rows[1:] {
				got = append(got, r[0])
			}
			if !slices.Equal(got, want) {
				t.Errorf("exported %v, want %v", got, want)
			}
		})
	}
}

// Rows that share a second are not skipped when one already read is deleted.
func TestAnExportSurvivesDeletionWithinOneSecond(t *testing.T) {
	t.Parallel()
	repo := &deletingRepo{SubmissionRepository: flatfile.NewSubmissions(t.TempDir())}
	s := newFormSite(t, nil, formOptions{configure: func(cfg *skriveri.Config) { cfg.Submissions = repo }})
	skriveri.SetExportPageSize(s.cms, 2)
	s.TravelTo(time.Date(2027, 3, 10, 9, 0, 0, 0, time.UTC))
	var ids []string
	for range 5 {
		ids = append(ids, s.submit(t, validContact()).ID)
	}
	slices.Sort(ids)
	repo.delete = ids[4]
	rows := readCSV(t, export(t, s, skriveri.ExportOptions{Columns: []string{"id"}}), ',')
	var got []string
	for _, r := range rows[1:] {
		got = append(got, r[0])
	}
	want := []string{ids[4], ids[3], ids[2], ids[1], ids[0]}
	if !slices.Equal(got, want) {
		t.Errorf("exported %v, want %v: none skipped", got, want)
	}
}
