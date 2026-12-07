package flatfile

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/caskstack/skriveri/content"
)

// Front matter keys for built-in attributes, in file order.
const (
	keyID        = "id"
	keyOrigin    = "origin"
	keyStatus    = "status"
	keyDate      = "date"
	keyCreatedAt = "created_at"
	keyUpdatedAt = "updated_at"
)

// bodyFieldHandle is the data field stored as the file body.
const bodyFieldHandle = "content"

// bodyField returns the handle of the field stored as the file body, or ""
// when the blueprint declares "content" as a field of another type.
func bodyField(bp *content.Blueprint) string {
	if f, ok := bp.Field(bodyFieldHandle); ok && f.Type != "markdown" {
		return ""
	}
	return bodyFieldHandle
}

// formatTime writes a timestamp in UTC as RFC 3339.
func formatTime(t time.Time) string {
	return t.UTC().Format(time.RFC3339)
}

// formatDate writes a date as YYYY-MM-DD when it is midnight UTC, and as
// RFC 3339 otherwise.
func formatDate(t time.Time) string {
	t = t.UTC()
	h, m, s := t.Clock()
	if h == 0 && m == 0 && s == 0 && t.Nanosecond() == 0 {
		return t.Format("2006-01-02")
	}
	return t.Format(time.RFC3339)
}

func scalar(value string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Value: value}
}

func timestampNode(value string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!timestamp", Value: value}
}

func valueNode(v any) (*yaml.Node, error) {
	if t, ok := v.(time.Time); ok {
		return timestampNode(formatDate(t)), nil
	}
	n := &yaml.Node{}
	if err := n.Encode(v); err != nil {
		return nil, err
	}
	return n, nil
}

// render writes an entry as Markdown with YAML front matter. Keys come in a
// fixed order: id, origin (if set), status, date (if set), created_at,
// updated_at, then data
// fields in blueprint order, then other data fields sorted by key. The body
// field's string value, if any, becomes the file body.
func render(e *content.Entry, bp *content.Blueprint) ([]byte, error) {
	m := &yaml.Node{Kind: yaml.MappingNode}
	add := func(key string, n *yaml.Node) {
		m.Content = append(m.Content, scalar(key), n)
	}
	status := e.Status
	if status == "" {
		status = content.StatusPublished
	}
	add(keyID, scalar(e.ID))
	if e.Origin != "" {
		add(keyOrigin, scalar(e.Origin))
	}
	add(keyStatus, scalar(string(status)))
	if !e.Date.IsZero() {
		add(keyDate, timestampNode(formatDate(e.Date)))
	}
	add(keyCreatedAt, timestampNode(formatTime(e.CreatedAt)))
	add(keyUpdatedAt, timestampNode(formatTime(e.UpdatedAt)))

	body := ""
	bodyKey := bodyField(bp)
	if s, ok := e.Data[bodyKey].(string); ok && bodyKey != "" {
		body = strings.TrimRight(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	} else {
		bodyKey = ""
	}
	done := map[string]bool{bodyKey: true}
	var keys []string
	for _, f := range bp.Fields {
		if _, ok := e.Data[f.Handle]; ok && !done[f.Handle] {
			keys = append(keys, f.Handle)
			done[f.Handle] = true
		}
	}
	var rest []string
	for k := range e.Data {
		if !done[k] {
			rest = append(rest, k)
		}
	}
	sort.Strings(rest)
	for _, k := range append(keys, rest...) {
		n, err := valueNode(e.Data[k])
		if err != nil {
			return nil, fmt.Errorf("skriveri: field %q of entry %q cannot be written as YAML: %w", k, e.Slug, err)
		}
		add(k, n)
	}

	var buf bytes.Buffer
	buf.WriteString("---\n")
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(m); err != nil {
		return nil, fmt.Errorf("skriveri: entry %q cannot be written as YAML: %w", e.Slug, err)
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	buf.WriteString("---\n")
	if body != "" {
		buf.WriteString("\n")
		buf.WriteString(body)
		buf.WriteString("\n")
	}
	return buf.Bytes(), nil
}

// parsed is the result of reading an entry file.
type parsed struct {
	entry *content.Entry
	// missing lists the built-in keys among id, created_at, and updated_at
	// that the file lacks.
	missing []string
	// emptyKeys is true when one of those keys is present with no value.
	emptyKeys bool
	// warnings are problems that did not stop the file from loading.
	warnings []error
	// bodyIgnored is true when the file has a body that is not read into
	// the entry, so writing the entry would lose it.
	bodyIgnored bool
}

// splitFrontMatter separates the front matter from the body. A file that
// does not start with a "---" line has no front matter.
func splitFrontMatter(raw []byte) (fm []byte, body string, hasFM bool, err error) {
	text := strings.ReplaceAll(string(raw), "\r\n", "\n")
	text = strings.TrimPrefix(text, "\ufeff")
	if !strings.HasPrefix(text, "---\n") && text != "---" {
		return nil, text, false, nil
	}
	rest := strings.TrimPrefix(text, "---")
	rest = strings.TrimPrefix(rest, "\n")
	offset := 0
	for {
		line := rest[offset:]
		end := strings.IndexByte(line, '\n')
		if end >= 0 {
			line = line[:end]
		}
		if strings.TrimRight(line, " \t") == "---" {
			fm = []byte(rest[:offset])
			if end < 0 {
				return fm, "", true, nil
			}
			return fm, rest[offset+end+1:], true, nil
		}
		if end < 0 {
			return nil, "", true, errors.New(`front matter is not closed: add a line containing only "---" after it`)
		}
		offset += end + 1
	}
}

func parseTime(v any) (time.Time, error) {
	switch x := v.(type) {
	case time.Time:
		return x.UTC().Truncate(time.Second), nil
	case string:
		for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05", "2006-01-02 15:04:05", "2006-01-02"} {
			if t, err := time.Parse(layout, x); err == nil {
				return t.UTC().Truncate(time.Second), nil
			}
		}
	}
	return time.Time{}, fmt.Errorf(`must be a date such as "2024-05-01" or "2024-05-01T14:30:00Z"; got %v`, v)
}

// genericValue converts decoded YAML to the normalised Go types where the
// meaning is unambiguous: integers become int64, lists of strings []string.
func genericValue(v any) any {
	switch x := v.(type) {
	case int:
		return int64(x)
	case uint64:
		if x <= math.MaxInt64 {
			return int64(x)
		}
		return x
	case []any:
		strs := make([]string, 0, len(x))
		out := make([]any, len(x))
		allStrings := true
		for i, item := range x {
			out[i] = genericValue(item)
			if s, ok := item.(string); ok {
				strs = append(strs, s)
			} else {
				allStrings = false
			}
		}
		if allStrings {
			return strs
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, item := range x {
			out[k] = genericValue(item)
		}
		return out
	}
	return v
}

// parse reads an entry file. Fields the blueprint defines are normalised by
// their field type; a value that fails is kept as written and reported as a
// warning. Errors that make the file unusable are returned as err.
func parse(raw []byte, collection, site, slug string, bp *content.Blueprint, types *content.FieldTypes) (*parsed, error) {
	fm, body, hasFM, err := splitFrontMatter(raw)
	if err != nil {
		return nil, err
	}
	p := &parsed{entry: &content.Entry{Collection: collection, Site: site, Slug: slug, Status: content.StatusPublished, Data: map[string]any{}}}
	e := p.entry
	seen := map[string]bool{}
	if hasFM && len(bytes.TrimSpace(fm)) > 0 {
		var doc yaml.Node
		if err := yaml.Unmarshal(fm, &doc); err != nil {
			return nil, fmt.Errorf("front matter is not valid YAML: %w", err)
		}
		// A document holding only comments has no content node.
		if len(doc.Content) > 0 {
			m := doc.Content[0]
			if m.Kind != yaml.MappingNode {
				return nil, errors.New("front matter must be a YAML mapping of keys to values")
			}
			for i := 0; i+1 < len(m.Content); i += 2 {
				kn, vn := m.Content[i], m.Content[i+1]
				key := kn.Value
				if kn.Kind != yaml.ScalarNode {
					return nil, fmt.Errorf("line %d: front matter keys must be plain strings", kn.Line)
				}
				if seen[key] {
					return nil, fmt.Errorf("line %d: key %q appears more than once", kn.Line, key)
				}
				seen[key] = true
				var v any
				if err := vn.Decode(&v); err != nil {
					return nil, fmt.Errorf("line %d: key %q: %w", kn.Line, key, err)
				}
				if err := p.set(key, v, kn.Line); err != nil {
					return nil, err
				}
			}
		}
	}
	for _, k := range []string{keyID, keyCreatedAt, keyUpdatedAt} {
		if _, ok := e.Value(k); !ok {
			p.missing = append(p.missing, k)
			if seen[k] {
				p.emptyKeys = true
			}
		}
	}
	body = strings.TrimPrefix(body, "\n")
	body = strings.TrimRight(body, "\n")
	if strings.TrimSpace(body) != "" {
		bk := bodyField(bp)
		switch {
		case bk == "":
			p.bodyIgnored = true
			p.warnings = append(p.warnings, fmt.Errorf("the file has a body, but blueprint %q defines %q as a non-markdown field; the body is ignored", bp.Handle, bodyFieldHandle))
		case seen[bk]:
			p.bodyIgnored = true
			p.warnings = append(p.warnings, fmt.Errorf("the file has both a body and a %q key in its front matter; the body is ignored", bk))
		default:
			e.Data[bk] = body
		}
	}
	for _, f := range bp.Fields {
		v, ok := e.Data[f.Handle]
		if !ok || v == nil {
			continue
		}
		ft, ok := types.Get(f.Type)
		if !ok {
			continue
		}
		nv, err := ft.Normalize(f, v)
		if err != nil {
			p.warnings = append(p.warnings, fmt.Errorf("field %q: %v", f.Handle, err))
			continue
		}
		e.Data[f.Handle] = nv
	}
	return p, nil
}

// set assigns one front matter key.
func (p *parsed) set(key string, v any, line int) error {
	e := p.entry
	switch key {
	case keyID:
		if v == nil {
			return nil
		}
		s, ok := v.(string)
		if !ok || (s != "" && !content.ValidID(s)) {
			return fmt.Errorf("line %d: id %v is not a valid ID: use a 26-character upper-case ULID, or remove the line to have one assigned", line, v)
		}
		e.ID = s
	case keyOrigin:
		if v == nil || v == "" {
			return nil
		}
		s, ok := v.(string)
		if !ok || !content.ValidID(s) {
			return fmt.Errorf("line %d: origin %v is not an entry ID: use the 26-character ID of the entry this one translates, or remove the line for an original", line, v)
		}
		e.Origin = s
	case keyStatus:
		if v == nil {
			return nil
		}
		s, _ := v.(string)
		if s == "" {
			return nil
		}
		if !content.Status(s).Valid() {
			return fmt.Errorf("line %d: status %v is invalid: use %q or %q", line, v, content.StatusDraft, content.StatusPublished)
		}
		e.Status = content.Status(s)
	case keyDate, keyCreatedAt, keyUpdatedAt:
		if v == nil || v == "" {
			return nil
		}
		t, err := parseTime(v)
		if err != nil {
			return fmt.Errorf("line %d: %s %v", line, key, err)
		}
		switch key {
		case keyDate:
			e.Date = t
		case keyCreatedAt:
			e.CreatedAt = t
		default:
			e.UpdatedAt = t
		}
	default:
		e.Data[key] = genericValue(v)
	}
	return nil
}

// insertKeys adds "key: value" lines at the top of a file's front matter,
// adding front matter if the file has none. It leaves the rest of the file
// untouched, so hand-written files keep their formatting and comments.
func insertKeys(raw []byte, lines []string) []byte {
	add := strings.Join(lines, "\n") + "\n"
	text := string(raw)
	text = strings.TrimPrefix(text, "\ufeff")
	nl := "\n"
	if strings.HasPrefix(text, "---\r\n") {
		nl = "\r\n"
		add = strings.ReplaceAll(add, "\n", "\r\n")
	}
	if strings.HasPrefix(text, "---"+nl) {
		return []byte("---" + nl + add + text[len("---"+nl):])
	}
	return []byte("---\n" + add + "---\n\n" + text)
}
