package content

import (
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"
)

// Op is a comparison operator in an [EntryQuery] condition.
type Op string

// The query operators. See [EntryQuery] for their semantics.
const (
	Eq       Op = "eq"
	Ne       Op = "ne"
	In       Op = "in"
	Lt       Op = "lt"
	Lte      Op = "lte"
	Gt       Op = "gt"
	Gte      Op = "gte"
	Contains Op = "contains"
)

// Valid reports whether o is a known operator.
func (o Op) Valid() bool {
	switch o {
	case Eq, Ne, In, Lt, Lte, Gt, Gte, Contains:
		return true
	}
	return false
}

// Dir is a sort direction.
type Dir string

const (
	// Asc sorts ascending. An empty Dir means Asc.
	Asc Dir = "asc"
	// Desc sorts descending.
	Desc Dir = "desc"
)

// Condition is one filter in an [EntryQuery]: Field Op Value.
type Condition struct {
	// Field is a built-in attribute (see [IsAttribute]) or a data field.
	Field string
	// Op is the comparison operator.
	Op Op
	// Value is the value to compare against. It must not be nil.
	Value any
}

// Order is one sort key.
type Order struct {
	// Field is a built-in attribute (see [IsAttribute]) or a data field.
	Field string `yaml:"field"`
	// Dir is the sort direction; empty means ascending.
	Dir Dir `yaml:"dir,omitempty"`
}

func validQueryField(f string) bool {
	return IsAttribute(f) || ValidHandle(f)
}

func (o Order) check() error {
	if !validQueryField(o.Field) {
		return fmt.Errorf("cannot sort by %q: use a built-in attribute (id, slug, status, date, created_at, updated_at, origin) or a field handle", o.Field)
	}
	if o.Dir != "" && o.Dir != Asc && o.Dir != Desc {
		return fmt.Errorf("direction %q for %q is invalid: use %q or %q", o.Dir, o.Field, Asc, Desc)
	}
	return nil
}

// EntryQuery selects entries from one collection. It is a small, closed
// language every storage driver must implement with exactly the semantics
// of [EntryQuery.Match] and [EntryQuery.Apply].
//
// # Values
//
// A field's value is a built-in attribute (id, slug, status, date,
// created_at, updated_at, origin) or a data field. A data field that is
// absent or nil, an empty ID or origin, and a zero date or timestamp are
// missing.
//
// Values are compared by kind: strings (byte-wise, case-sensitive),
// numbers (any Go integer or float type, or json.Number; integers compare
// exactly), booleans, times (compared as instants; a string query value
// compared with a time is parsed as RFC 3339 or YYYY-MM-DD in UTC), and
// lists. Values of different kinds are never equal and never ordered.
//
// # Operators
//
//   - eq: the value equals Value. A list field equals a list Value with the
//     same items in the same order.
//   - ne: the opposite of eq. A missing field matches ne.
//   - in: Value must be a list; the value equals one of its items. For a list
//     field, any item of the field's list equals one of Value's items.
//   - lt, lte, gt, gte: the value is ordered before or after Value. Only
//     strings, numbers, and times are ordered; booleans and lists never match.
//   - contains: for a string field, Value is a substring (case-sensitive);
//     for a list field, one of its items equals Value.
//
// Except for ne, a missing field never matches. All conditions must match.
//
// # Search
//
// Search is free text. By default a nonblank search matches only if one
// of SearchFields (by default the slug and the "title" data field) holds a
// string that contains it, ignoring case: Search is trimmed with
// [strings.TrimSpace], then both sides are lowercased with
// [strings.ToLower] and compared as substrings. The text is one phrase:
// "go cms" matches "Go CMS tips", not "Go and CMS". Only string values are
// searched; lists, numbers, booleans, and dates never match. Search
// combines with the status and conditions with and.
//
// With FullText, all distinct [SearchWords] of a nonblank query must
// occur as words somewhere in the selected fields. Order does not matter
// and different words can match different values. A nonblank search with
// no words matches nothing. Both modes preserve the query's sort order.
//
// A search field that is a compound field (a group, grid, or replicator,
// or an application's own compound type) is searched inside: it matches
// when one of the values it holds at any depth is a string that contains
// the text, by the same rule (see [SearchTexts]). So a nested text,
// textarea, markdown, slug, single select, or form field is searched, and
// a nested list (terms, entries, assets, a multiple select), number,
// toggle, or date is not, as at the top level. A set's "type" and
// "enabled" are not text, and keys the blueprint does not define are not
// searched. Text inside a replicator set hidden from the site ("enabled":
// false) matches only when SearchHidden is set: the control panel, the
// console, and agents set it, since an editor wrote that text, and the
// public site must not, so that hidden text never makes an entry appear
// there. Looking inside needs the collection's blueprint: [EntryQuery.MatchWith]
// and [EntryQuery.ApplyWith] take it, and the storage drivers use them;
// [EntryQuery.Match] and [EntryQuery.Apply] know no blueprint and search
// top-level strings only.
//
// # Order and pages
//
// Orders apply in sequence. Missing values sort last in either direction;
// values of different kinds sort as booleans, numbers, strings, times, then
// lists. Ties are broken by ID ascending, so results are deterministic
// (IDs are ULIDs, so with no Orders entries come in creation order).
// Offset skips entries after sorting; a Limit of 0 means no limit.
//
// # Sites
//
// A query reads one site's entries: Site, where empty is the default site
// (as [Entry.Site] is), or every site's with [AllSites]. The service layer
// fills an empty Site from the context's site before the query reaches a
// store, so a store only ever sees the default site as empty.
type EntryQuery struct {
	// Collection is the handle of the collection to query. Required.
	Collection string
	// Site is the handle of the site whose entries the query selects:
	// empty for the default site, or [AllSites] for every site.
	Site string
	// Conditions must all match.
	Conditions []Condition
	// Status, when not empty, matches only entries with that status.
	Status Status
	// Search matches nonblank text against SearchFields in the current
	// mode, ignoring case (see Search above).
	Search string
	// FullText matches every search word, in any order, across the
	// selected fields instead of a single substring.
	FullText bool
	// SearchFields are the fields Search looks in: built-in attributes or
	// data fields. Empty means [DefaultSearchFields].
	SearchFields []string
	// SearchHidden makes Search also match text inside replicator sets
	// hidden from the site ("enabled": false). Editors' searches (the
	// control panel, the console, agents) set it; the public site's must
	// not.
	SearchHidden bool
	// Orders are applied in sequence, then ties are broken by ID.
	Orders []Order
	// Limit is the maximum number of entries to return; 0 means no limit.
	Limit int
	// Offset is the number of matching entries to skip.
	Offset int
}

// AllSites is the [EntryQuery.Site] that selects the entries of every site.
const AllSites = "*"

// DefaultSearchFields returns the fields a search looks in when
// [EntryQuery.SearchFields] is empty: the slug and the title.
func DefaultSearchFields() []string { return []string{AttrSlug, "title"} }

// NewQuery returns a query for all entries in a collection.
func NewQuery(collection string) EntryQuery {
	return EntryQuery{Collection: collection}
}

// Where returns a copy of q with an added condition.
func (q EntryQuery) Where(field string, op Op, value any) EntryQuery {
	q.Conditions = append(append([]Condition(nil), q.Conditions...), Condition{Field: field, Op: op, Value: value})
	return q
}

// OrderBy returns a copy of q with an added sort key.
func (q EntryQuery) OrderBy(field string, dir Dir) EntryQuery {
	q.Orders = append(append([]Order(nil), q.Orders...), Order{Field: field, Dir: dir})
	return q
}

// WithSite returns a copy of q that selects the entries of one site: a
// handle, empty for the default site, or [AllSites].
func (q EntryQuery) WithSite(site string) EntryQuery {
	q.Site = site
	return q
}

// WithStatus returns a copy of q that matches only entries with status s.
func (q EntryQuery) WithStatus(s Status) EntryQuery {
	q.Status = s
	return q
}

// WithSearch returns a copy of q searching for text in fields, ignoring
// case, in the current mode (see [EntryQuery.WithFullText]). With no
// fields it searches [DefaultSearchFields].
func (q EntryQuery) WithSearch(text string, fields ...string) EntryQuery {
	q.Search = text
	q.SearchFields = append([]string(nil), fields...)
	return q
}

// WithFullText returns a copy of q using whole-word matching when enabled
// and substring matching otherwise. See Search in [EntryQuery].
func (q EntryQuery) WithFullText(enabled bool) EntryQuery {
	q.FullText = enabled
	return q
}

// WithSearchHidden returns a copy of q whose search does, or does not,
// also match text inside replicator sets hidden from the site (see
// [EntryQuery.SearchHidden]).
func (q EntryQuery) WithSearchHidden(include bool) EntryQuery {
	q.SearchHidden = include
	return q
}

// SearchText returns the text q searches for, trimmed and lowercased as it
// is matched, or "" when q does not search.
func (q EntryQuery) SearchText() string {
	return strings.ToLower(strings.TrimSpace(q.Search))
}

// Searched returns the fields q's search looks in: SearchFields, or
// [DefaultSearchFields] when it is empty.
func (q EntryQuery) Searched() []string {
	if len(q.SearchFields) == 0 {
		return DefaultSearchFields()
	}
	return q.SearchFields
}

// WithLimit returns a copy of q that returns at most n entries.
func (q EntryQuery) WithLimit(n int) EntryQuery {
	q.Limit = n
	return q
}

// WithOffset returns a copy of q that skips the first n matching entries.
func (q EntryQuery) WithOffset(n int) EntryQuery {
	q.Offset = n
	return q
}

// Validate checks the query and returns a *QueryError for the first
// problem it finds.
func (q EntryQuery) Validate() error {
	fail := func(format string, args ...any) error {
		return &QueryError{Collection: q.Collection, Message: fmt.Sprintf(format, args...)}
	}
	if !ValidHandle(q.Collection) {
		return fail("collection handle %q is invalid: %s", q.Collection, HandleRule)
	}
	if q.Site != "" && q.Site != AllSites && !ValidHandle(q.Site) {
		return fail("site %q is invalid: use a site's handle, empty for the default site, or %q for every site", q.Site, AllSites)
	}
	if q.Status != "" && !q.Status.Valid() {
		return fail("status %q is invalid: use %q or %q", q.Status, StatusDraft, StatusPublished)
	}
	for i, c := range q.Conditions {
		where := fmt.Sprintf("condition %d (%s %s)", i, c.Field, c.Op)
		if !validQueryField(c.Field) {
			return fail("%s: cannot filter by %q: use a built-in attribute (id, slug, status, date, created_at, updated_at, origin) or a field handle", where, c.Field)
		}
		if !c.Op.Valid() {
			return fail("%s: unknown operator %q: use one of eq, ne, in, lt, lte, gt, gte, contains", where, c.Op)
		}
		if c.Value == nil {
			return fail("%s: value must not be null; to find entries without a value, use ne with any value", where)
		}
		v := toVal(c.Value)
		switch c.Op {
		case In:
			if v.k != kList {
				return fail("%s: value must be a list, such as [\"a\", \"b\"]; got %s", where, got(c.Value))
			}
		case Lt, Lte, Gt, Gte:
			if v.k != kString && v.k != kNumber && v.k != kTime {
				return fail("%s: value must be a string, number, or time; got %s", where, got(c.Value))
			}
		}
	}
	for i, f := range q.SearchFields {
		if !validQueryField(f) {
			return fail("search field %d: cannot search %q: use a built-in attribute (id, slug, status) or a field handle", i, f)
		}
	}
	for i, o := range q.Orders {
		if err := o.check(); err != nil {
			return fail("order %d: %v", i, err)
		}
	}
	if q.Limit < 0 {
		return fail("limit %d must not be negative; use 0 for no limit", q.Limit)
	}
	if q.Offset < 0 {
		return fail("offset %d must not be negative", q.Offset)
	}
	return nil
}

var holds = map[string]string{"string": "text", "date": `dates (a string such as "2026-01-31", or a time)`, "number": "numbers", "bool": "true or false", "strings": "a list of text values"}

// CheckBlueprint checks q's conditions against the blueprint that defines
// the collection's fields, and returns a *QueryError for the first
// condition that can never match: one on a field the collection does not
// have, or whose value is not of the kind the field holds (a number for a
// text field, say). Validate does not know the blueprint, so it cannot
// tell a typo in a field handle from a field with no value. Fields of a
// type the check does not know, such as an application's, accept any value.
func (q EntryQuery) CheckBlueprint(bp *Blueprint) error {
	for i, c := range q.Conditions {
		where := fmt.Sprintf("condition %d (%s %s)", i, c.Field, c.Op)
		fail := func(format string, args ...any) error {
			return &QueryError{Collection: q.Collection, Message: where + ": " + fmt.Sprintf(format, args...)}
		}
		var want string // what the field's values are
		if IsAttribute(c.Field) {
			switch c.Field {
			case AttrDate, AttrCreatedAt, AttrUpdatedAt:
				want = "date"
			default:
				want = "string"
			}
		} else {
			f, ok := bp.Field(c.Field)
			if !ok {
				return fail("the collection has no field %q: use a built-in attribute (id, slug, status, date, created_at, updated_at, origin) or one of its fields (%s)", c.Field, bp.fieldHandles())
			}
			switch f.Type {
			case "select":
				want = "string"
				if configBool(f, "multiple") {
					want = "strings"
				}
			case "text", "textarea", "email", "markdown", "slug":
				want = "string"
			case "date":
				want = "date"
			case "integer":
				want = "number"
			case "toggle":
				want = "bool"
			}
		}
		if want == "" || c.Value == nil || c.Op == Contains {
			continue
		}
		if want == "strings" {
			// A multiple select holds a list of strings: eq and ne compare
			// it with a list of strings, in with items that are strings.
			// The ordering operators never match a list.
			switch c.Op {
			case Eq, Ne:
				if toVal(c.Value).k != kList {
					return fail("field %q holds %s; got %s", c.Field, holds[want], got(c.Value))
				}
			case In:
			default:
				continue
			}
			want = "string"
			if c.Op == Eq || c.Op == Ne {
				rv := reflect.ValueOf(c.Value)
				for i := 0; i < rv.Len(); i++ {
					if v := toVal(rv.Index(i).Interface()); v.k != kString {
						return fail("field %q holds %s; item %d is %s", c.Field, holds["strings"], i, got(rv.Index(i).Interface()))
					}
				}
				continue
			}
		}
		raws := []any{c.Value}
		if c.Op == In {
			raws = nil
			if rv := reflect.ValueOf(c.Value); rv.Kind() == reflect.Slice || rv.Kind() == reflect.Array {
				for i := 0; i < rv.Len(); i++ {
					raws = append(raws, rv.Index(i).Interface())
				}
			}
		}
		for _, raw := range raws {
			v := toVal(raw)
			ok := false
			switch want {
			case "string":
				ok = v.k == kString
			case "date":
				ok = v.k == kString || v.k == kTime
			case "number":
				ok = v.k == kNumber
			case "bool":
				ok = v.k == kBool
			}
			if !ok {
				return fail("field %q holds %s; got %s", c.Field, holds[want], got(raw))
			}
		}
	}
	return nil
}

// Match reports whether e is in the query's collection and site, has its
// status (if set), satisfies every condition, and contains the search text
// (if any). It knows no blueprint, so its search looks at top-level
// strings only; [EntryQuery.MatchWith] also looks inside compound fields.
func (q EntryQuery) Match(e *Entry) bool {
	return q.MatchWith(e, nil, nil)
}

// MatchWith is [EntryQuery.Match] for an entry of a collection whose
// blueprint is bp, with types the field type registry: a search field that
// bp defines as a compound field is also searched inside, at every depth
// (see Search in [EntryQuery]). With a nil bp it is Match.
func (q EntryQuery) MatchWith(e *Entry, types *FieldTypes, bp *Blueprint) bool {
	if e == nil || e.Collection != q.Collection {
		return false
	}
	if q.Site != AllSites && e.Site != q.Site {
		return false
	}
	if q.Status != "" {
		s := e.Status
		if s == "" {
			s = StatusPublished
		}
		if s != q.Status {
			return false
		}
	}
	for _, c := range q.Conditions {
		if !matchCondition(e, c) {
			return false
		}
	}
	if text := q.SearchText(); text != "" {
		return q.matchSearch(e, types, bp, text)
	}
	return true
}

// SearchWords returns distinct lowercase words in first-seen order.
// Unicode letters, numbers and marks form words. All other characters
// separate words. Both the evaluator and the database index use this rule.
func SearchWords(text string) []string {
	var words []string
	seen := make(map[string]struct{})
	for word := range strings.FieldsFuncSeq(strings.ToLower(text), wordBoundary) {
		if _, ok := seen[word]; !ok {
			seen[word] = struct{}{}
			words = append(words, word)
		}
	}
	return words
}

func wordBoundary(r rune) bool {
	return !unicode.IsLetter(r) && !unicode.IsNumber(r) && !unicode.IsMark(r)
}

// matchSearch visits the same values for both modes. In whole-word mode
// each value can satisfy part of the query, even across field boundaries.
func (q EntryQuery) matchSearch(e *Entry, types *FieldTypes, bp *Blueprint, text string) bool {
	has := func(s string) bool { return strings.Contains(strings.ToLower(s), text) }
	if q.FullText {
		missing := make(map[string]struct{})
		for w := range strings.FieldsFuncSeq(text, wordBoundary) {
			missing[w] = struct{}{}
		}
		if len(missing) == 0 {
			return false
		}
		has = func(s string) bool {
			for w := range strings.FieldsFuncSeq(strings.ToLower(s), wordBoundary) {
				delete(missing, w)
				if len(missing) == 0 {
					return true
				}
			}
			return false
		}
	}
	for _, f := range q.Searched() {
		v, _ := e.Value(f)
		if s, ok := v.(string); ok {
			if has(s) {
				return true
			}
			continue
		}
		if v == nil || bp == nil || IsAttribute(f) {
			continue
		}
		def, ok := fieldIn(bp.Fields, f)
		if !ok {
			continue
		}
		if _, compound := shapeOf(types, def, v); !compound {
			continue
		}
		shown, hidden := SearchTexts(types, def, v)
		if slices.ContainsFunc(shown, has) || (q.SearchHidden && slices.ContainsFunc(hidden, has)) {
			return true
		}
	}
	return false
}

// SearchTexts returns the strings a search finds inside the value of the
// compound field f, at every depth, in the order [WalkValues] visits them:
// shown holds those the public site shows, hidden those inside a
// replicator set hidden from the site ("enabled": false), directly or
// deeper. A value is text when it is a string, whatever its field's type,
// as at the top level; lists, numbers, booleans, and times are not. A
// set's "type" and "enabled", and keys the fields do not define, are not
// values of a field, so never text. Empty strings are left out.
//
// The query evaluator and the database driver's search index both use it,
// so they agree on what a search inside a compound value finds.
func SearchTexts(types *FieldTypes, f Field, value any) (shown, hidden []string) {
	if value == nil {
		return nil, nil
	}
	WalkValues(types, []Field{f}, map[string]any{f.Handle: value}, func(n ValueNode) (any, bool) {
		s, ok := n.Value.(string)
		if !ok || s == "" || len(n.Parents) == 0 {
			return nil, false
		}
		if n.Disabled {
			hidden = append(hidden, s)
		} else {
			shown = append(shown, s)
		}
		return nil, false
	})
	return shown, hidden
}

// Compare orders two entries by the query's Orders, then by ID. It returns
// a negative number when a sorts first, a positive one when b does.
func (q EntryQuery) Compare(a, b *Entry) int {
	for _, o := range q.Orders {
		av, aok := a.Value(o.Field)
		bv, bok := b.Value(o.Field)
		switch {
		case !aok && !bok:
			continue
		case !aok:
			return 1
		case !bok:
			return -1
		}
		c := sortCompare(toVal(av), toVal(bv))
		if o.Dir == Desc {
			c = -c
		}
		if c != 0 {
			return c
		}
	}
	return strings.Compare(a.ID, b.ID)
}

// Sort sorts entries in place by [EntryQuery.Compare].
func (q EntryQuery) Sort(entries []*Entry) {
	sort.SliceStable(entries, func(i, j int) bool { return q.Compare(entries[i], entries[j]) < 0 })
}

// Paginate returns the page of entries selected by Offset and Limit.
func (q EntryQuery) Paginate(entries []*Entry) []*Entry {
	if q.Offset > 0 {
		if q.Offset >= len(entries) {
			return entries[:0]
		}
		entries = entries[q.Offset:]
	}
	if q.Limit > 0 && q.Limit < len(entries) {
		entries = entries[:q.Limit]
	}
	return entries
}

// Apply filters, sorts, and paginates entries, returning a new slice. It
// does not modify or copy the entries themselves. It filters with
// [EntryQuery.Match], so its search looks at top-level strings only; see
// [EntryQuery.ApplyWith].
func (q EntryQuery) Apply(entries []*Entry) []*Entry {
	return q.ApplyWith(entries, nil, nil)
}

// ApplyWith is [EntryQuery.Apply] for entries of a collection whose
// blueprint is bp, filtering with [EntryQuery.MatchWith]. It is the
// reference evaluator the storage drivers are tested against.
func (q EntryQuery) ApplyWith(entries []*Entry, types *FieldTypes, bp *Blueprint) []*Entry {
	out := make([]*Entry, 0, len(entries))
	for _, e := range entries {
		if q.MatchWith(e, types, bp) {
			out = append(out, e)
		}
	}
	q.Sort(out)
	return q.Paginate(out)
}

// --- value comparison ---

type kind int

const (
	kMissing kind = iota
	kBool
	kNumber
	kString
	kTime
	kList
	kOther
)

type val struct {
	k     kind
	b     bool
	isInt bool
	i     int64
	f     float64
	s     string
	t     time.Time
	list  []val
	raw   any
}

func toVal(v any) val {
	switch x := v.(type) {
	case nil:
		return val{k: kMissing}
	case string:
		return val{k: kString, s: x}
	case bool:
		return val{k: kBool, b: x}
	case time.Time:
		return val{k: kTime, t: x}
	case json.Number:
		if i, err := x.Int64(); err == nil {
			return val{k: kNumber, isInt: true, i: i, f: float64(i)}
		}
		if f, err := x.Float64(); err == nil {
			return val{k: kNumber, f: f}
		}
		return val{k: kString, s: x.String()}
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return val{k: kNumber, isInt: true, i: rv.Int(), f: float64(rv.Int())}
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		u := rv.Uint()
		if u <= math.MaxInt64 {
			return val{k: kNumber, isInt: true, i: int64(u), f: float64(u)}
		}
		return val{k: kNumber, f: float64(u)}
	case reflect.Float32, reflect.Float64:
		return val{k: kNumber, f: rv.Float()}
	case reflect.Slice, reflect.Array:
		l := make([]val, rv.Len())
		for i := range l {
			l[i] = toVal(rv.Index(i).Interface())
		}
		return val{k: kList, list: l}
	}
	return val{k: kOther, raw: v}
}

// coerce converts a string to a time when the other side is a time.
func coerce(a, b val) (val, val) {
	if a.k == kTime && b.k == kString {
		b = parseTimeVal(b)
	} else if b.k == kTime && a.k == kString {
		a = parseTimeVal(a)
	}
	return a, b
}

func parseTimeVal(v val) val {
	for _, layout := range [...]string{time.RFC3339Nano, "2006-01-02T15:04:05", "2006-01-02"} {
		if t, err := time.Parse(layout, v.s); err == nil {
			return val{k: kTime, t: t}
		}
	}
	return v
}

// order compares two values of an ordered kind (string, number, time).
func order(a, b val) (int, bool) {
	a, b = coerce(a, b)
	if a.k != b.k {
		return 0, false
	}
	switch a.k {
	case kString:
		return strings.Compare(a.s, b.s), true
	case kNumber:
		if a.isInt && b.isInt {
			return cmpOrdered(a.i, b.i), true
		}
		return cmpOrdered(a.f, b.f), true
	case kTime:
		return a.t.Compare(b.t), true
	}
	return 0, false
}

func cmpOrdered[T int64 | float64](a, b T) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

func equal(a, b val) bool {
	a, b = coerce(a, b)
	if a.k != b.k {
		return false
	}
	switch a.k {
	case kBool:
		return a.b == b.b
	case kString, kNumber, kTime:
		c, _ := order(a, b)
		return c == 0
	case kList:
		if len(a.list) != len(b.list) {
			return false
		}
		for i := range a.list {
			if !equal(a.list[i], b.list[i]) {
				return false
			}
		}
		return true
	case kOther:
		return reflect.DeepEqual(a.raw, b.raw)
	}
	return false
}

// sortCompare gives a total order for sorting: by kind first, then value.
// Unlike comparisons with a query's value, it never parses a string as a
// time: a field can hold times and strings that look like times (a date
// field whose stored text its type refused), and parsing some of them
// would make the order depend on the order the entries came in.
func sortCompare(a, b val) int {
	if a.k != b.k {
		return cmpOrdered(int64(a.k), int64(b.k))
	}
	switch a.k {
	case kBool:
		switch {
		case a.b == b.b:
			return 0
		case !a.b:
			return -1
		}
		return 1
	case kString, kNumber, kTime:
		c, _ := order(a, b)
		return c
	case kList:
		for i := 0; i < len(a.list) && i < len(b.list); i++ {
			if c := sortCompare(a.list[i], b.list[i]); c != 0 {
				return c
			}
		}
		return cmpOrdered(int64(len(a.list)), int64(len(b.list)))
	}
	return 0
}

func matchCondition(e *Entry, c Condition) bool {
	raw, ok := e.Value(c.Field)
	if !ok {
		return c.Op == Ne
	}
	a, b := toVal(raw), toVal(c.Value)
	switch c.Op {
	case Eq:
		return equal(a, b)
	case Ne:
		return !equal(a, b)
	case In:
		if b.k != kList {
			return false
		}
		items := []val{a}
		if a.k == kList {
			items = a.list
		}
		for _, x := range items {
			for _, y := range b.list {
				if equal(x, y) {
					return true
				}
			}
		}
		return false
	case Lt, Lte, Gt, Gte:
		cmp, ok := order(a, b)
		if !ok {
			return false
		}
		switch c.Op {
		case Lt:
			return cmp < 0
		case Lte:
			return cmp <= 0
		case Gt:
			return cmp > 0
		}
		return cmp >= 0
	case Contains:
		switch a.k {
		case kString:
			return b.k == kString && strings.Contains(a.s, b.s)
		case kList:
			for _, x := range a.list {
				if equal(x, b) {
					return true
				}
			}
		}
		return false
	}
	return false
}
