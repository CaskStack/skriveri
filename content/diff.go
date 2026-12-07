package content

import (
	"slices"
	"strings"
)

// Comparing two versions of an entry or a global set, field by field, for
// revisions.

// The kinds of [FieldChange].
const (
	// ChangeAdded is a field that has a value only in the newer version.
	ChangeAdded = "added"
	// ChangeRemoved is a field that has a value only in the older version.
	ChangeRemoved = "removed"
	// ChangeChanged is a field whose value differs.
	ChangeChanged = "changed"
)

// The operations of a [DiffLine].
const (
	// LineEqual is a line both versions have.
	LineEqual = "equal"
	// LineDelete is a line only the older version has.
	LineDelete = "delete"
	// LineInsert is a line only the newer version has.
	LineInsert = "insert"
)

// DiffLine is one line of a line-based comparison of two texts.
type DiffLine struct {
	// Op is [LineEqual], [LineDelete], or [LineInsert].
	Op string `json:"op"`
	// Text is the line, without its line break.
	Text string `json:"text"`
}

// FieldChange is how one field differs between two versions.
type FieldChange struct {
	// Field is the field's handle, or an entry attribute: slug, status, or
	// date.
	Field string
	// Change is [ChangeAdded], [ChangeRemoved], or [ChangeChanged].
	Change string
	// Old and New are the values in the older and the newer version, in
	// plain form (see [PlainData]); nil when the version has none.
	Old, New any
	// Lines compares the two values line by line when they are long text
	// (see [DiffData]); it is nil otherwise.
	Lines []DiffLine
	// Added and Removed are, when both values are lists of strings (such
	// as a terms, entries, or assets field's) or absent, the items only in
	// the newer version and only in the older, in their order; both are
	// empty, not nil, when only the order changed. They are nil for other
	// values.
	Added, Removed []string
}

// DiffData compares two versions of a data map, older first, and returns
// a change for each field that differs, as plain values. Fields come in
// the order order gives, then any others sorted by handle. longText says
// which fields hold long text, such as Markdown, whose change is also
// compared line by line; any string value with more than one line is
// compared line by line too.
func DiffData(older, newer map[string]any, order []string, longText func(field string) bool) []FieldChange {
	a, b := PlainData(older), PlainData(newer)
	keys := slices.Clone(order)
	seen := map[string]bool{}
	for _, k := range keys {
		seen[k] = true
	}
	var rest []string
	for _, m := range []map[string]any{a, b} {
		for k := range m {
			if !seen[k] {
				seen[k] = true
				rest = append(rest, k)
			}
		}
	}
	slices.Sort(rest)
	keys = append(keys, rest...)
	var out []FieldChange
	for _, k := range keys {
		old, hadOld := a[k]
		cur, hasNew := b[k]
		if old == nil {
			hadOld = false
		}
		if cur == nil {
			hasNew = false
		}
		long := longText != nil && longText(k)
		if ch, ok := DiffValue(k, old, hadOld, cur, hasNew, long); ok {
			out = append(out, ch)
		}
	}

	return out
}

// DiffValue compares one field's plain values in two versions, older
// first, and returns the change, or false when they are the same. long
// asks for a line-based comparison of strings; strings with more than one
// line get one whatever long says.
func DiffValue(field string, old any, hadOld bool, cur any, hasNew bool, long bool) (FieldChange, bool) {
	ch := FieldChange{Field: field}
	switch {
	case !hadOld && !hasNew:
		return ch, false
	case !hadOld:
		ch.Change, ch.New = ChangeAdded, cur
	case !hasNew:
		ch.Change, ch.Old = ChangeRemoved, old
	case sameValue(old, cur):
		return ch, false
	default:
		ch.Change, ch.Old, ch.New = ChangeChanged, old, cur
	}
	os, oldText := ch.Old.(string)
	ns, newText := ch.New.(string)
	if (oldText || ch.Old == nil) && (newText || ch.New == nil) && (oldText || newText) {
		if long || strings.Contains(os, "\n") || strings.Contains(ns, "\n") {
			ch.Lines = DiffLines(os, ns)
		}
	}
	ol, oldList := stringItems(ch.Old)
	nl, newList := stringItems(ch.New)
	if (oldList || ch.Old == nil) && (newList || ch.New == nil) && (oldList || newList) {
		ch.Added, ch.Removed = []string{}, []string{}
		for _, s := range nl {
			if !slices.Contains(ol, s) {
				ch.Added = append(ch.Added, s)
			}
		}
		for _, s := range ol {
			if !slices.Contains(nl, s) {
				ch.Removed = append(ch.Removed, s)
			}
		}
	}

	return ch, true
}

// stringItems returns a plain list value's items when every one is a
// string.
func stringItems(v any) ([]string, bool) {
	switch list := v.(type) {
	case []string:
		return list, true
	case []any:
		out := make([]string, 0, len(list))
		for _, item := range list {
			s, ok := item.(string)
			if !ok {
				return nil, false
			}
			out = append(out, s)
		}
		return out, true
	}

	return nil, false
}

// maxDiffCells bounds the work of the line comparison: past it, the lines
// between the common start and end are shown as all removed, then all
// added.
const maxDiffCells = 4_000_000

// DiffLines compares two texts line by line and returns the lines of both
// in order, each marked as in both, only in the older (delete), or only in
// the newer (insert). It finds a longest common subsequence of lines, so
// the changes are as few as can be; within a run of changes, deletions
// come before insertions. An empty text has no lines.
func DiffLines(older, newer string) []DiffLine {
	a, b := splitLines(older), splitLines(newer)
	var out []DiffLine
	// The common start and end need no table.
	start := 0
	for start < len(a) && start < len(b) && a[start] == b[start] {
		out = append(out, DiffLine{Op: LineEqual, Text: a[start]})
		start++
	}
	endA, endB := len(a), len(b)
	for endA > start && endB > start && a[endA-1] == b[endB-1] {
		endA--
		endB--
	}
	out = append(out, diffMiddle(a[start:endA], b[start:endB])...)
	for i := endA; i < len(a); i++ {
		out = append(out, DiffLine{Op: LineEqual, Text: a[i]})
	}

	return out
}

// diffMiddle compares the lines between the common start and end with a
// longest common subsequence table.
func diffMiddle(a, b []string) []DiffLine {
	n, m := len(a), len(b)
	var out []DiffLine
	if n == 0 || m == 0 || n*m > maxDiffCells {
		for _, line := range a {
			out = append(out, DiffLine{Op: LineDelete, Text: line})
		}
		for _, line := range b {
			out = append(out, DiffLine{Op: LineInsert, Text: line})
		}
		return out
	}
	// lcs[i][j] is the length of the longest common subsequence of a[i:]
	// and b[j:].
	lcs := make([][]int32, n+1)
	for i := range lcs {
		lcs[i] = make([]int32, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if a[i] == b[j] {
				lcs[i][j] = lcs[i+1][j+1] + 1
			} else {
				lcs[i][j] = max(lcs[i+1][j], lcs[i][j+1])
			}
		}
	}
	var deleted, inserted []DiffLine
	flush := func() {
		out = append(out, deleted...)
		out = append(out, inserted...)
		deleted, inserted = deleted[:0], inserted[:0]
	}
	i, j := 0, 0
	for i < n && j < m {
		switch {
		case a[i] == b[j]:
			flush()
			out = append(out, DiffLine{Op: LineEqual, Text: a[i]})
			i++
			j++
		case lcs[i+1][j] >= lcs[i][j+1]:
			deleted = append(deleted, DiffLine{Op: LineDelete, Text: a[i]})
			i++
		default:
			inserted = append(inserted, DiffLine{Op: LineInsert, Text: b[j]})
			j++
		}
	}
	for ; i < n; i++ {
		deleted = append(deleted, DiffLine{Op: LineDelete, Text: a[i]})
	}
	for ; j < m; j++ {
		inserted = append(inserted, DiffLine{Op: LineInsert, Text: b[j]})
	}
	flush()

	return out
}

// splitLines splits text into lines, without their line breaks. A final
// line break ends the last line rather than starting an empty one.
func splitLines(s string) []string {
	if s == "" {
		return nil
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")

	return strings.Split(strings.TrimSuffix(s, "\n"), "\n")
}
