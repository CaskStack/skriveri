package flatfile

import (
	"bytes"
	"encoding/json"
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

// valueNode returns the node for the value of a top-level data key.
func (w writer) valueNode(bp *content.Blueprint, key string, v any) (*yaml.Node, error) {
	if f, ok := bp.Field(key); ok {
		return w.value(&f, key, v)
	}
	if t, ok := v.(time.Time); ok {
		return timestampNode(formatDate(t)), nil
	}
	return w.value(nil, key, v)
}

// writer turns data values into YAML nodes, putting compound values in
// canonical form: the keys of a group, a grid's row, and a replicator's
// set in the order the blueprint defines them (a set's "type" and
// "enabled" first), keys the blueprint does not define after them,
// sorted; and every value of a field the blueprint defines, at any depth,
// written as the same value at the top would be (a date as YYYY-MM-DD or
// RFC 3339 in UTC, a string that would read back as another kind
// quoted). A set of a type its field no longer has is written as it was
// read instead (see keptSet).
type writer struct {
	types *content.FieldTypes
	// kept are the sets kept as stored that the file being replaced
	// holds; used marks those written already.
	kept keptSets
	used map[*yaml.Node]bool
}

// newWriter returns a writer that writes a set kept as stored from its
// node in kept when it can.
func newWriter(types *content.FieldTypes, kept keptSets) writer {
	return writer{types: types, kept: kept, used: map[*yaml.Node]bool{}}
}

// value returns the node for v, the value of field f at definition path
// def; f is nil for a key no blueprint defines, whose value is written as
// YAML encodes it.
func (w writer) value(f *content.Field, def string, v any) (*yaml.Node, error) {
	if n, ok := v.(json.Number); ok {
		// A number as the database driver decodes one, written as a
		// number, not as the string YAML would make of it.
		if i, err := n.Int64(); err == nil {
			return encodeNode(i)
		}
		if x, err := n.Float64(); err == nil && !math.IsInf(x, 0) {
			return encodeNode(x)
		}
	}
	if f == nil {
		return encodeNode(v)
	}
	if t, ok := v.(time.Time); ok {
		return timestampNode(formatDate(t)), nil
	}
	ct, ok := w.types.Compound(f.Type)
	if !ok {
		return encodeNode(v)
	}
	switch shape := ct.Shape(); shape {
	case content.ShapeGroup:
		if obj, ok := v.(map[string]any); ok {
			return w.object(f.Fields, def, false, obj)
		}
	case content.ShapeGrid, content.ShapeReplicator:
		items, ok := listItems(v)
		if !ok {
			break
		}
		seq := &yaml.Node{Kind: yaml.SequenceNode}
		if len(items) == 0 {
			seq.Style = yaml.FlowStyle
		}
		for _, item := range items {
			obj, ok := item.(map[string]any)
			var n *yaml.Node
			var err error
			switch {
			case !ok:
				n, err = encodeNode(item)
			case shape == content.ShapeGrid:
				n, err = w.object(f.Fields, def, false, obj)
			default:
				var set *content.FieldSet
				handle, isString := obj[content.SetTypeKey].(string)
				for i := range f.Sets {
					if isString && f.Sets[i].Handle == handle {
						set = &f.Sets[i]
						break
					}
				}
				switch {
				case set != nil:
					n, err = w.object(set.Fields, content.JoinPath(def, set.Handle), true, obj)
				case isString && handle != "":
					n, err = w.keptNode(def, obj)
				default:
					n, err = w.object(nil, def, true, obj)
				}
			}
			if err != nil {
				return nil, err
			}
			seq.Content = append(seq.Content, n)
		}
		return seq, nil
	}
	// A value that does not have its field's shape, kept as it was read.
	return encodeNode(v)
}

// object returns the mapping node for an object holding values of fields,
// whose definition paths are below def: a set's reserved keys first when
// set is true, then the fields' keys in their order, then other keys
// sorted.
func (w writer) object(fields []content.Field, def string, set bool, obj map[string]any) (*yaml.Node, error) {
	m := &yaml.Node{Kind: yaml.MappingNode}
	done := make(map[string]bool, len(obj))
	add := func(key string, f *content.Field) error {
		v, ok := obj[key]
		if !ok || done[key] {
			return nil
		}
		done[key] = true
		k, err := encodeNode(key)
		if err != nil {
			return err
		}
		n, err := w.value(f, content.JoinPath(def, key), v)
		if err != nil {
			return fmt.Errorf("key %q: %w", key, err)
		}
		m.Content = append(m.Content, k, n)
		return nil
	}
	if set {
		for _, k := range []string{content.SetTypeKey, content.SetEnabledKey} {
			if err := add(k, nil); err != nil {
				return nil, err
			}
		}
	}
	for i := range fields {
		if err := add(fields[i].Handle, &fields[i]); err != nil {
			return nil, err
		}
	}
	if len(done) < len(obj) {
		for _, k := range content.SortedKeys(obj) {
			if err := add(k, nil); err != nil {
				return nil, err
			}
		}
	}
	if len(m.Content) == 0 {
		m.Style = yaml.FlowStyle
	}
	return m, nil
}

// listItems returns the items of a list value: []any, or []map[string]any
// as a Go caller may give a grid or replicator value.
func listItems(v any) ([]any, bool) {
	switch x := v.(type) {
	case []any:
		return x, true
	case []map[string]any:
		out := make([]any, len(x))
		for i, m := range x {
			out[i] = m
		}
		return out, true
	case []string:
		if len(x) == 0 {
			return nil, true // An empty list, as YAML and JSON decode one.
		}
	}
	return nil, false
}

func encodeNode(v any) (*yaml.Node, error) {
	n := &yaml.Node{}
	if err := n.Encode(v); err != nil {
		return nil, err
	}
	return n, nil
}

// render writes an entry as Markdown with YAML front matter. Keys come in a
// fixed order: id, origin (if set), status, date (if set), created_at,
// updated_at, then data
// fields in blueprint order, then other data fields sorted by key. Compound
// values are written in canonical form at every depth (see writer), but a
// set kept as stored that kept holds is written from its node. The body
// field's string value, if any, becomes the file body.
func render(e *content.Entry, bp *content.Blueprint, types *content.FieldTypes, kept keptSets) ([]byte, error) {
	w := newWriter(types, kept)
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
		n, err := w.valueNode(bp, k, e.Data[k])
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
	// kept are the sets kept as stored the file holds (see keptSet).
	kept keptSets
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
	case map[any]any:
		// A nested mapping with a key that is not a string, such as 1 or
		// true: keys become their text, as the writer quotes them.
		out := make(map[string]any, len(x))
		for k, item := range x {
			out[fmt.Sprint(k)] = genericValue(item)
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
	p := &parsed{entry: &content.Entry{Collection: collection, Site: site, Slug: slug, Status: content.StatusPublished, Data: map[string]any{}}, kept: keptSets{}}
	e := p.entry
	seen := map[string]bool{}
	nodes := map[string]*yaml.Node{}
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
				nodes[key] = vn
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
		nv, ok, err := normalizeField(types, f, v, nodes[f.Handle], p.kept)
		if err != nil {
			p.warnings = append(p.warnings, err)
		}
		if ok {
			e.Data[f.Handle] = nv
		}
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

// normalizeField puts a stored value of field f in canonical form with the
// field's type from types, at every depth for a compound field. ok is
// false when the type is not registered, so the value stays as decoded. A
// value the type refuses stays as decoded too, and in a compound value
// only the values that fail do (see content.FieldTypes.NormalizeStored):
// nv holds the value to keep, and err says why, naming the path of each
// value that failed, such as field "blocks.2.caption". A set of a type the
// field no longer has is read as it is written in vn, the node v was
// decoded from (see keptSet), and recorded in kept.
func normalizeField(types *content.FieldTypes, f content.Field, v any, vn *yaml.Node, kept keptSets) (nv any, ok bool, err error) {
	if _, known := types.Get(f.Type); !known {
		return nil, false, nil
	}
	if _, compound := types.Compound(f.Type); compound {
		v = keepAsWritten(types, f, v, vn, kept)
	}
	nv, err = types.NormalizeStored(f, v)
	if err == nil {
		return nv, true, nil
	}
	var ve *content.ValidationError
	if errors.As(err, &ve) && len(ve.Errors) > 0 {
		msgs := make([]string, len(ve.Errors))
		for i, fe := range ve.Errors {
			msgs[i] = fmt.Sprintf("field %q: %s (rule %s)", content.JoinPath(f.Handle, fe.Field), fe.Message, fe.Rule)
		}
		return nv, true, errors.New(strings.Join(msgs, "; "))
	}
	return nv, true, fmt.Errorf("field %q: %v", f.Handle, err)
}
