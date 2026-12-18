package skriveri

import (
	"bufio"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"iter"
	"slices"
	"strings"
	"time"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// Exporting a form's submissions as a file: CSV and JSON are built in, and
// applications add formats with [Config.FormExporters].

// defaultExportPage is how many submissions an export reads at a time.
const defaultExportPage = 200

// The columns every export has before the fields.
const (
	// ExportColumnID is the column of the submission's ID.
	ExportColumnID = "id"
	// ExportColumnDate is the column of when the submission was received.
	ExportColumnDate = "date"
)

// ExportOptions chooses what an export holds.
type ExportOptions struct {
	// Format is the handle of the exporter: "csv" (the default), "json",
	// or one of [Config.FormExporters].
	Format string
	// Columns lists the columns to export: "id", "date", and field
	// handles. They come out in the order the form has them, whatever the
	// order here is. Empty means all of them.
	Columns []string
	// Status selects the submissions: "submitted" (the default when
	// empty) or "spam".
	Status string
	// AllSites exports the submissions of every site, not only those of
	// the site the context works in.
	AllSites bool
	// IncludeRemoved adds a column for each value the submissions hold
	// under a handle the form no longer has (a field that was removed or
	// renamed), after the form's fields, sorted by handle. It reads the
	// submissions once more to find them, so it is off by default. It adds
	// nothing when Columns chooses columns.
	IncludeRemoved bool
}

// ExportColumn is a column of an export.
type ExportColumn struct {
	// Handle is "id", "date", or the field's handle.
	Handle string
	// Label is the column's name for people: "ID", "Date", or the field's
	// display name.
	Label string
	// Field is the form's field, or nil for "id" and "date".
	Field *content.FormField
}

// ExportRow is one submission in an export, with a value for each of the
// export's columns, in the order of [ExportData.Columns].
type ExportRow struct {
	// Submission is the submission.
	Submission *content.Submission
	// Values are the stored values: the ID as a string, the date as a
	// time.Time in UTC, and each field's value, or nil for none.
	Values []any
	// Display are the values worded for people, as the field types'
	// Display words them; the date is written as RFC 3339 in UTC.
	Display []string
}

// ExportData is what a [FormExporter] writes: the form, the columns, and
// the rows, which are read as the exporter ranges over them, a page of
// submissions at a time, so no export holds every submission in memory.
type ExportData struct {
	// Form is the form's definition.
	Form *content.Form
	// Columns are the columns to write.
	Columns []ExportColumn
	// Rows yields the submissions, newest first, or the error that stopped
	// reading them, after which it yields no more.
	Rows iter.Seq2[ExportRow, error]
	// Options are the options of the export.
	Options ExportOptions
}

// FormExporter writes a form's submissions in a file format.
type FormExporter interface {
	// Handle names the format in [ExportOptions.Format]: "csv", "json".
	Handle() string
	// Title names the format for people, such as "CSV".
	Title() string
	// Extension is the extension of the files it writes, without the dot.
	Extension() string
	// ContentType is the media type of the files it writes.
	ContentType() string
	// Export writes data to w. It reads data.Rows once, and should write
	// as it reads.
	Export(ctx context.Context, data ExportData, w io.Writer) error
}

// FormExporters returns the export formats: csv and json, then those in
// [Config.FormExporters].
func (c *CMS) FormExporters() []FormExporter {
	return slices.Clone(c.forms.exporters)
}

// ExportColumns returns every column an export of the form may have, in
// order: id, date, and each input field.
func (c *CMS) ExportColumns(form *content.Form) []ExportColumn {
	cols := []ExportColumn{
		{Handle: ExportColumnID, Label: "ID"},
		{Handle: ExportColumnDate, Label: "Date"},
	}
	for _, ff := range form.InputFields(c.forms.types) {
		cols = append(cols, ExportColumn{Handle: ff.Handle, Label: cmpOr(ff.Display, ff.Handle), Field: &ff})
	}

	return cols
}

// exportColumns returns the columns chosen, or all of them when none are.
func (c *CMS) exportColumns(form *content.Form, chosen []string) ([]ExportColumn, error) {
	all := c.ExportColumns(form)
	if len(chosen) == 0 {
		return all, nil
	}
	handles := make([]string, len(all))
	for i, col := range all {
		handles[i] = col.Handle
	}
	for _, h := range chosen {
		if !slices.Contains(handles, h) {
			return nil, fmt.Errorf("skriveri: form %q has no column %q to export: use any of %s", form.Handle, h, strings.Join(handles, ", "))
		}
	}
	var out []ExportColumn
	for _, col := range all {
		if slices.Contains(chosen, col.Handle) {
			out = append(out, col)
		}
	}

	return out, nil
}

// exporter returns the exporter with a handle.
func (c *CMS) exporter(handle string) (FormExporter, error) {
	handles := make([]string, len(c.forms.exporters))
	for i, e := range c.forms.exporters {
		if e.Handle() == handle {
			return e, nil
		}
		handles[i] = e.Handle()
	}

	return nil, fmt.Errorf("skriveri: there is no export format %q: use one of %s", handle, strings.Join(handles, ", "))
}

// ExportSubmissions writes a form's submissions to w in a format. The
// submissions are those of the status chosen, in the site ctx works in (or
// every site), newest first, read a page at a time and written as they are
// read. An actor in ctx needs view on the form's submissions.
func (c *CMS) ExportSubmissions(ctx context.Context, form string, o ExportOptions, w io.Writer) error {
	if err := c.allowSubmissions(ctx, content.ActionView, form); err != nil {
		return err
	}
	def, err := c.findForm(ctx, form)
	if err != nil {
		return err
	}
	if o.Format == "" {
		o.Format = ExportCSV
	}
	exp, err := c.exporter(o.Format)
	if err != nil {
		return err
	}
	cols, err := c.exportColumns(def, o.Columns)
	if err != nil {
		return err
	}
	status, err := submissionStatus(o.Status)
	if err != nil {
		return err
	}
	site, err := c.submissionSite(ctx, o.AllSites)
	if err != nil {
		return err
	}
	repo, err := c.SubmissionStore()
	if err != nil {
		return err
	}
	page := cmpInt(c.forms.exportPage, defaultExportPage)
	q := storage.SubmissionQuery{Form: form, Site: site, Status: status, Limit: page}
	if o.IncludeRemoved {
		known := map[string]bool{}
		for _, col := range c.ExportColumns(def) {
			known[col.Handle] = true
		}
		var removed []string
		for sub, err := range submissionPages(ctx, repo, q) {
			if err != nil {
				return err
			}
			for h := range sub.Data {
				if !known[h] {
					known[h] = true
					removed = append(removed, h)
				}
			}
		}
		slices.Sort(removed)
		for _, h := range removed {
			if len(o.Columns) == 0 {
				cols = append(cols, ExportColumn{Handle: h, Label: h})
			}
		}
	}
	rows := func(yield func(ExportRow, error) bool) {
		for sub, err := range submissionPages(ctx, repo, q) {
			if err != nil {
				yield(ExportRow{}, err)
				return
			}
			if !yield(c.exportRow(def, cols, sub), nil) {
				return
			}
		}
	}

	return exp.Export(ctx, ExportData{Form: def, Columns: cols, Rows: rows, Options: o}, w)
}

// submissionPages yields the submissions q selects, newest first, q.Limit at
// a time. It pages by the date of the last submission read, not by offset
// from the newest, so a submission saved or deleted while it runs does not
// repeat or hide another; the offset only steps over those with the same
// date as the last.
func submissionPages(ctx context.Context, repo storage.SubmissionRepository, q storage.SubmissionQuery) iter.Seq2[*content.Submission, error] {
	return func(yield func(*content.Submission, error) bool) {
		var edge time.Time
		same := 0
		for {
			list, err := repo.List(ctx, q)
			if err != nil {
				yield(nil, err)
				return
			}
			for _, sub := range list {
				if !yield(sub, nil) {
					return
				}
				if sub.CreatedAt.Equal(edge) {
					same++
				} else {
					edge, same = sub.CreatedAt, 1
				}
			}
			if len(list) < q.Limit || len(list) == 0 {
				return
			}
			// Before is exclusive, so reach one tick past the edge and
			// skip the submissions at the edge already read.
			q.Before, q.Offset = edge.Add(time.Nanosecond), same
		}
	}
}

// cmpInt returns a, or b when a is not positive.
func cmpInt(a, b int) int {
	if a > 0 {
		return a
	}

	return b
}

// exportRow makes the row of a submission.
func (c *CMS) exportRow(form *content.Form, cols []ExportColumn, sub *content.Submission) ExportRow {
	row := ExportRow{Submission: sub, Values: make([]any, len(cols)), Display: make([]string, len(cols))}
	for i, col := range cols {
		switch col.Handle {
		case ExportColumnID:
			row.Values[i], row.Display[i] = sub.ID, sub.ID
		case ExportColumnDate:
			t := sub.CreatedAt.UTC()
			row.Values[i], row.Display[i] = t, t.Format(time.RFC3339)
		default:
			v, ok := sub.Data[col.Handle]
			if !ok || v == nil {
				continue
			}
			row.Values[i] = v
			if col.Field == nil {
				row.Display[i] = removedDisplay(v)
			} else if ft, ok := c.forms.types.Get(col.Field.Type); ok {
				row.Display[i] = ft.Display(col.Field.Field, v)
			}
		}
	}

	return row
}

// removedDisplay words the value of a field the form no longer has: text as
// it is, anything else as JSON.
func removedDisplay(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprint(v)
	}

	return string(b)
}

// csvExporter writes CSV: a header row, then a row for each submission with
// each value worded for people.
type csvExporter struct {
	delimiter rune
	// display writes the fields' labels in the header, not their handles.
	display bool
}

func (csvExporter) Handle() string      { return ExportCSV }
func (csvExporter) Title() string       { return "CSV" }
func (csvExporter) Extension() string   { return "csv" }
func (csvExporter) ContentType() string { return "text/csv; charset=utf-8" }

// csvCell guards a cell against formula injection: a spreadsheet runs a
// cell that starts with =, +, -, or @ (or a tab or carriage return that
// hides them) as a formula, so such a cell gets a leading apostrophe, which
// spreadsheets read as "text".
func csvCell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}

	return s
}

func (e csvExporter) Export(ctx context.Context, d ExportData, w io.Writer) error {
	cw := csv.NewWriter(w)
	cw.Comma = e.delimiter
	header := make([]string, len(d.Columns))
	for i, col := range d.Columns {
		header[i] = col.Handle
		if e.display {
			header[i] = col.Label
		}
		header[i] = csvCell(header[i])
	}
	if err := cw.Write(header); err != nil {
		return err
	}
	n := 0
	for row, err := range d.Rows {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		cells := make([]string, len(row.Display))
		for i, v := range row.Display {
			cells[i] = csvCell(v)
		}
		if err := cw.Write(cells); err != nil {
			return err
		}
		if n++; n%100 == 0 {
			cw.Flush()
			if err := cw.Error(); err != nil {
				return err
			}
		}
	}
	cw.Flush()

	return cw.Error()
}

// jsonExporter writes a JSON array with an object for each submission, with
// a key for each column in the order of the columns and the stored value
// (null when there is none).
type jsonExporter struct{}

func (jsonExporter) Handle() string      { return ExportJSON }
func (jsonExporter) Title() string       { return "JSON" }
func (jsonExporter) Extension() string   { return "json" }
func (jsonExporter) ContentType() string { return "application/json" }

func (jsonExporter) Export(ctx context.Context, d ExportData, w io.Writer) error {
	bw := bufio.NewWriter(w)
	keys := make([][]byte, len(d.Columns))
	for i, col := range d.Columns {
		keys[i], _ = json.Marshal(col.Handle)
	}
	if _, err := bw.WriteString("["); err != nil {
		return err
	}
	first := true
	for row, err := range d.Rows {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if first {
			bw.WriteString("\n")
		} else {
			bw.WriteString(",\n")
		}
		first = false
		bw.WriteString("  {")
		for i := range d.Columns {
			v, err := json.Marshal(row.Values[i])
			if err != nil {
				return fmt.Errorf("skriveri: cannot write the value of %q in submission %s as JSON: %w", d.Columns[i].Handle, row.Submission.ID, err)
			}
			if i > 0 {
				bw.WriteString(", ")
			}
			bw.Write(keys[i])
			bw.WriteString(": ")
			bw.Write(v)
		}
		bw.WriteString("}")
	}
	if !first {
		bw.WriteString("\n")
	}
	if _, err := bw.WriteString("]\n"); err != nil {
		return err
	}

	return bw.Flush()
}
