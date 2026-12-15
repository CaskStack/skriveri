package database

import (
	"encoding/json"
	"errors"
	"maps"
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"go.laravel.com/db"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage/database/internal/searchindex"
)

// plan is how a query runs.
//
// Every part of a query (the collection, status, each condition, the search,
// and each order) is translated to SQL that selects and orders exactly the
// rows [content.EntryQuery.Match] and Compare would, given what Save
// guarantees about stored rows: id, slug, and status are never empty;
// created_at and updated_at are never null; every stored time is UTC and a
// whole second; and the search column holds the lowercased strings of the
// data column.
//
// Data fields add a condition of their own. A value in the data column is
// decoded generically and then normalised through the collection's
// blueprint, so the kind of value the evaluator sees depends on the field
// type: a date field's "2024-05-01T00:00:00Z" is a time, a text field's the
// same text a string. The SQL handles the stored forms Skriveri writes, its
// canonical forms (see canonical), and the plan records, for each data field
// it uses, the SQL predicate that a row's value is canonical. Before such a
// query runs in SQL, one cheap query checks that no row of the collection
// the query covers has a value that is not; values written through
// SaveEntry always are, but a row written another way, or one written
// before its blueprint changed a field's type, may not be. When one is
// found, that query runs in memory.
//
// A part that cannot be translated exactly makes the whole query run in
// memory: the rows that the collection, status, and the translated
// attribute conditions select are loaded, decoded, and filtered, sorted,
// and paginated by the content package's own evaluator. That happens for a
// data field of an application's own field type, a value of a kind that SQL
// cannot compare as Go does (a time compared with a text field, a number
// beyond ±2^53, a non-integral number in a field, or a list ordered by a
// list field), and the corner cases listed in condition.
type plan struct {
	// base selects every row the query can match: the collection, status,
	// and attribute conditions. It is exact, so it is also what the
	// in-memory path loads.
	base clauses
	// data holds the conditions on data fields and the search.
	data clauses
	// order is the order by clause, when exact.
	order string
	// canonical holds, for each data field the query uses, the SQL that
	// is true when a row's value of it is in a form the SQL handles.
	canonical []string
	// exact is true when the query runs entirely in SQL, provided every
	// row the base selects satisfies canonical.
	exact bool
}

type clauses struct {
	where []string
	args  []any
}

func (c *clauses) add(clause string, args ...any) {
	c.where = append(c.where, clause)
	c.args = append(c.args, args...)
}

func (c clauses) sql() string {
	if len(c.where) == 0 {
		return always
	}
	return "(" + strings.Join(c.where, ") and (") + ")"
}

// Clauses that match every row and none.
const (
	always = "1 = 1"
	never  = "1 = 0"
)

// fieldClass says how the evaluator sees a data field's stored values.
type fieldClass int

const (
	// classGeneric: as decoded, which is the case for a field the
	// blueprint does not define and for the built-in field types whose
	// normalisation keeps the kind and value of what Skriveri stores
	// (text, textarea, toggle, select, integer, slug, entries, assets).
	classGeneric fieldClass = iota
	// classMarkdown: a string is normalised (line endings, trailing
	// newlines); canonical when that changes nothing.
	classMarkdown
	// classDate and classDateTime: a string in a date form is a time;
	// canonical when it is "2006-01-02T15:04:05Z" (at midnight for
	// classDate, since a date field without a time refuses other times
	// and keeps them as strings).
	classDate
	classDateTime
	// classCustom: an application's own field type, whose normalisation
	// SQL cannot know. Queries on such a field run in memory.
	classCustom
	// classCompound: a compound field (group, grid, replicator, or an
	// application's own compound type). Its values are objects and lists
	// of objects, which are not queryable: queries on such a field run in
	// memory, as for classCustom.
	classCompound
	// classTerms: a terms field. Its type slugifies and de-duplicates a
	// list of strings, and makes a single string a list; canonical when
	// the value is not a string, and a list is of distinct valid slugs.
	// Otherwise it is compared as decoded, like classGeneric.
	classTerms
)

// needs are the canonical forms a generic field's values must have for a
// condition or order to run in SQL.
type needs uint8

const (
	// needIntegers: a number is integral, within ±2^53, so SQL compares
	// it with any query number exactly as Go does.
	needIntegers needs = 1 << iota
	// needStringLists: every item of a list is a string.
	needStringLists
	// needNoLists: no value is a list; SQL cannot order lists.
	needNoLists
)

// planner builds a plan.
type planner struct {
	d     sqlDialect
	bp    *content.Blueprint
	types *content.FieldTypes
	// builtins are the built-in field types, to tell them from an
	// application's own.
	builtins *content.FieldTypes
	p        *plan
	used     map[string]needs
	order    []string
	// indexed holds, for each data field the search reads from the
	// search column, the SQL that a row's strings for it were indexed
	// with the field's current definition: for a compound field, with
	// its fingerprint; for any other, while it was not compound.
	indexed []string
}

// newPlan plans q, which must be valid. bp is the collection's blueprint,
// or nil. read lists data fields whose stored values the caller reads in
// SQL besides the query's own, such as the field CountItems counts: they
// must be in canonical form too.
func newPlan(d sqlDialect, q content.EntryQuery, bp *content.Blueprint, types, builtins *content.FieldTypes, read ...string) *plan {
	pl := &planner{d: d, bp: bp, types: types, builtins: builtins, p: &plan{exact: true}, used: map[string]needs{}}
	p := pl.p
	for _, field := range read {
		switch pl.class(field) {
		case classCustom, classCompound:
			p.exact = false
		case classTerms:
			pl.use(field, 0)
		}
	}
	p.base.add(d.q("collection")+" = ?", q.Collection)
	if q.Site != content.AllSites {
		p.base.add(d.q("site")+" = ?", q.Site)
	}
	if q.Status != "" {
		p.base.add(d.q("status")+" = ?", string(q.Status))
	}
	for _, c := range q.Conditions {
		if content.IsAttribute(c.Field) {
			clause, args, ok := attributeCondition(d, c)
			if !ok {
				p.exact = false
				continue
			}
			p.base.add(clause, args...)
			continue
		}
		class := pl.class(c.Field)
		if class == classCustom || class == classCompound {
			p.exact = false
			continue
		}
		f := d.field("data", c.Field)
		var clause string
		var args []any
		var n needs
		var ok bool
		if class == classGeneric || class == classMarkdown || class == classTerms {
			clause, args, n, ok = genericCondition(f, c)
		} else {
			clause, args, ok = timeFieldCondition(f, c)
		}
		if !ok {
			p.exact = false
			continue
		}
		pl.use(c.Field, n)
		p.data.add(clause, args...)
	}
	if text := q.SearchText(); text != "" {
		pl.search(q, text)
	}
	for _, o := range q.Orders {
		pl.orderBy(o)
	}
	if !p.exact {
		return p
	}
	p.order = strings.Join(append(pl.order, d.q("id")+" asc"), ", ")
	for _, field := range slices.Sorted(maps.Keys(pl.used)) {
		if c := pl.canonical(field, pl.used[field]); c != always {
			p.canonical = append(p.canonical, c)
		}
	}
	p.canonical = append(p.canonical, pl.indexed...)
	return p
}

// class returns how the evaluator sees the values of a data field.
func (pl *planner) class(field string) fieldClass {
	if pl.bp == nil {
		return classGeneric
	}
	for _, f := range pl.bp.Fields {
		if f.Handle != field {
			continue
		}
		ft, ok := pl.types.Get(f.Type)
		if !ok {
			return classGeneric // Not normalised: decoded as it is.
		}
		if _, ok := pl.types.Compound(f.Type); ok {
			// A compound value (a group's object, a grid's or a
			// replicator's list of objects) is not queryable: conditions
			// and orders on it run in memory with the evaluator, whatever
			// the type.
			return classCompound
		}
		if builtin, ok := pl.builtins.Get(f.Type); !ok || ft != builtin {
			return classCustom
		}
		switch f.Type {
		case "markdown":
			return classMarkdown
		case content.TermsFieldType:
			return classTerms
		case "date":
			if withTime, _ := f.Config["time"].(bool); withTime {
				return classDateTime
			}
			return classDate
		}
		return classGeneric
	}
	return classGeneric
}

// def returns the blueprint's definition of a top-level field, which
// class has found.
func (pl *planner) def(field string) content.Field {
	for _, f := range pl.bp.Fields {
		if f.Handle == field {
			return f
		}
	}
	return content.Field{}
}

// builtinTree reports whether f and every field inside it are of built-in
// types or of no registered type, whose stored values the search column
// was built from as the evaluator reads them. A field of an application's
// own type may normalise differently once its code changes, which the
// column's fingerprint cannot see, so a search over it runs in memory, as
// one over a top-level field of such a type does.
func (pl *planner) builtinTree(f content.Field) bool {
	err := content.WalkFields([]content.Field{f}, func(n content.FieldNode) error {
		ft, ok := pl.types.Get(n.Field.Type)
		if !ok {
			return nil
		}
		if builtin, ok := pl.builtins.Get(n.Field.Type); !ok || !sameType(ft, builtin) {
			return errCustomType
		}
		return nil
	})
	return err == nil
}

// sameType reports whether a registered field type is the built-in one. A
// built-in compound type holds the registry it is in, so it is the same
// when it is of the same Go type, name, and shape.
func sameType(ft, builtin content.FieldType) bool {
	if ft == builtin {
		return true
	}
	ct, ok := ft.(content.CompoundType)
	bt, isCompound := builtin.(content.CompoundType)
	return ok && isCompound && reflect.TypeOf(ct) == reflect.TypeOf(bt) && ct.Name() == bt.Name() && ct.Shape() == bt.Shape()
}

// errCustomType stops builtinTree's walk.
var errCustomType = errors.New("skriveri: a field of an application's own type")

// use records that the query uses a data field, with what its values need.
func (pl *planner) use(field string, n needs) {
	pl.used[field] |= n
}

// canonical returns the SQL that a row's value of a field is in a form the
// plan's SQL handles. It is never null.
func (pl *planner) canonical(field string, n needs) string {
	d := pl.d
	f := d.field("data", field)
	var parts []string
	switch class := pl.class(field); class {
	case classDate, classDateTime:
		valid := d.canonicalTime(f.str())
		if class == classDate {
			valid = "(" + valid + " and substr(" + f.str() + ", 12, 8) = '00:00:00')"
		}
		parts = append(parts, f.is(jsonNull)+" or ("+f.is(jsonString)+" and "+valid+")")
	case classMarkdown, classGeneric, classTerms:
		if class == classMarkdown {
			parts = append(parts, "not "+f.is(jsonString)+" or "+d.canonicalMarkdown(f.str()))
		}
		if class == classTerms {
			parts = append(parts, "not "+f.is(jsonString), "not "+f.is(jsonArray)+" or ("+f.allStrings()+" and "+f.allSlugs()+" and "+f.distinctItems()+")")
		}
		if n&needIntegers != 0 {
			num := f.num()
			parts = append(parts, "not "+f.is(jsonNumber)+" or ("+num+" between -9007199254740992 and 9007199254740992 and "+num+" = round("+num+"))")
		}
		switch {
		case n&needNoLists != 0:
			parts = append(parts, "not "+f.is(jsonArray))
		case n&needStringLists != 0:
			parts = append(parts, "not "+f.is(jsonArray)+" or "+f.allStrings())
		}
	}
	if len(parts) == 0 {
		return always
	}
	for i, part := range parts {
		parts[i] = "coalesce(" + part + ", " + never + ")"
	}
	return strings.Join(parts, " and ")
}

// search shares the same field selection, definition fingerprints and
// canonical-value checks between substring and full-text searches.
func (pl *planner) search(q content.EntryQuery, text string) {
	d, p := pl.d, pl.p
	fields := q.Searched()
	if !validText(text) || (q.FullText && len(fields) > 64) {
		p.exact = false
		return
	}
	var keys []string
	for _, field := range fields {
		switch field {
		case content.AttrID, content.AttrSlug, content.AttrStatus, content.AttrOrigin:
			keys = append(keys, field)
			continue
		case content.AttrDate, content.AttrCreatedAt, content.AttrUpdatedAt:
			continue // Times, never strings.
		}
		switch pl.class(field) {
		case classCustom:
			p.exact = false
			return
		case classCompound:
			def := pl.def(field)
			if !pl.builtinTree(def) || (!q.FullText && searchSeparated(text)) {
				p.exact = false
				return
			}
			// The strings at every depth, as content.SearchTexts finds
			// them, are in the search column under the field's key, and
			// those inside hidden sets under another, provided the row
			// was indexed with the field's current definition.
			key := d.field("search", field+searchindex.FingerprintSuffix).str()
			pl.indexed = append(pl.indexed, "coalesce("+key+" = '"+fingerprint(def)+"', "+never+")")
			keys = append(keys, field)
			if q.SearchHidden {
				keys = append(keys, field+searchindex.HiddenSuffix)
			}
			continue
		case classDate, classDateTime:
			pl.use(field, 0) // Canonical values are times, never strings.
			continue
		}
		pl.use(field, 0)
		// The search column holds the field's string under its key,
		// unless the row was indexed while the field was compound (or
		// before it left the blueprint as a compound field): then the
		// key holds nested strings the evaluator never finds in this
		// field, beside a fingerprint. Such a row makes the query run
		// in memory until it is saved or reindexed, which drops them.
		pl.indexed = append(pl.indexed, d.field("search", field+searchindex.FingerprintSuffix).is(jsonNull))
		keys = append(keys, field)
	}
	if len(keys) == 0 {
		p.data.add(never)
		return
	}
	if q.FullText {
		pl.fullText(keys, text)
		return
	}
	// Attributes are ASCII, so SQL's lower folds them as Go does.
	// Data strings were lowercased in Go when the entry was saved.
	terms, args := make([]string, len(keys)), make([]any, len(keys))
	for i, key := range keys {
		if content.IsAttribute(key) {
			terms[i] = d.contains("lower(" + d.q(key) + ")")
		} else {
			terms[i] = d.contains(d.field("search", key).str())
		}
		args[i] = text
	}
	p.data.add(strings.Join(terms, " or "), args...)
}

// fullText requires every word, each in any of the selected fields. Only
// fixed operators and wordToken's alphanumeric identifiers enter the bound
// expression, so punctuation in user input never acts as search syntax.
func (pl *planner) fullText(keys []string, text string) {
	words := content.SearchWords(text)
	if len(words) == 0 {
		pl.p.data.add(never)
		return
	}
	// Bound the size and nesting depth of the database expression. The
	// evaluator still checks all words and fields for larger searches.
	if len(words) > 64 || len(words)*len(keys) > 512 {
		pl.p.exact = false
		return
	}
	d := pl.d
	column := d.q("search_words")
	// Older and oversized rows carry NULL until they can be indexed.
	pl.indexed = append(pl.indexed, column+" is not null")
	var predicate, and, or, prefix string
	switch {
	case d.postgres():
		predicate = "to_tsvector('simple', " + column + ") @@ to_tsquery('simple', ?)"
		and, or = " & ", " | "
	case d.mysql():
		predicate = "match(" + column + ") against (? in boolean mode)"
		and, or, prefix = " ", " ", "+"
	default:
		fts := d.q("skriveri_entries_fts")
		predicate = d.q("id") + " in (select " + d.q("entry_id") + " from " + fts + " where " + column + " match ?)"
		and, or = " AND ", " OR "
	}
	groups := make([]string, len(words))
	tokens := make([]string, len(keys))
	for i, word := range words {
		for j, key := range keys {
			tokens[j] = wordToken(key, word)
		}
		if len(tokens) == 1 {
			groups[i] = prefix + tokens[0]
		} else {
			groups[i] = prefix + "(" + strings.Join(tokens, or) + ")"
		}
	}
	pl.p.data.add(predicate, strings.Join(groups, and))
}

// orderBy adds an order. Values sort as [content.EntryQuery.Compare] sorts
// them: missing last in either direction, then by kind (booleans, numbers,
// strings, times, lists, others), then by value.
func (pl *planner) orderBy(o content.Order) {
	d := pl.d
	dir := " asc"
	if o.Dir == content.Desc {
		dir = " desc"
	}
	if content.IsAttribute(o.Field) {
		col := d.q(o.Field)
		if o.Field == content.AttrDate || o.Field == content.AttrOrigin {
			pl.order = append(pl.order, "("+col+" is null) asc")
		}
		pl.order = append(pl.order, col+dir)
		return
	}
	f := d.field("data", o.Field)
	missing := "(" + f.is(jsonNull) + ") asc"
	switch pl.class(o.Field) {
	case classCustom, classCompound:
		pl.p.exact = false
	case classDate, classDateTime:
		// Every canonical value is a time, written so that its text
		// sorts in time order.
		pl.use(o.Field, 0)
		pl.order = append(pl.order, missing, f.binStr()+dir)
	default:
		pl.use(o.Field, needIntegers|needNoLists)
		rank := "case when " + f.is(jsonBool) + " then 1 when " + f.is(jsonNumber) + " then 2 when " + f.is(jsonString) + " then 3 else 6 end"
		pl.order = append(pl.order, missing, rank+dir,
			"case when "+f.is(jsonBool)+" then "+f.boolText()+" end"+dir, // "false" < "true"
			f.num()+dir,
			"case when "+f.is(jsonString)+" then "+f.binStr()+" end"+dir)
	}
}

// --- values ---

// kind is the kind of a query value, as [content.EntryQuery] compares
// values: see its documentation.
type kind int

const (
	kindOther kind = iota
	kindString
	kindNumber
	kindBool
	kindTime
	kindList
)

// kindOf classifies a query value exactly as the content package does.
// Named string types, such as content.Status, are not strings there.
func kindOf(v any) kind {
	switch x := v.(type) {
	case string:
		return kindString
	case bool:
		return kindBool
	case time.Time:
		return kindTime
	case json.Number:
		if _, err := x.Int64(); err == nil {
			return kindNumber
		}
		if _, err := x.Float64(); err == nil {
			return kindNumber
		}
		return kindString
	}
	switch reflect.ValueOf(v).Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Float32, reflect.Float64:
		return kindNumber
	case reflect.Slice, reflect.Array:
		return kindList
	}
	return kindOther
}

// items returns the items of a list value.
func items(v any) []any {
	rv := reflect.ValueOf(v)
	out := make([]any, rv.Len())
	for i := range out {
		out[i] = rv.Index(i).Interface()
	}
	return out
}

// stringValue returns a string-kind value's string: a string, or a
// json.Number that is not a number.
func stringValue(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case json.Number:
		return x.String()
	}
	return ""
}

// validText reports whether a string can be bound as text on every
// database: valid UTF-8 without NUL characters, which PostgreSQL refuses.
func validText(s string) bool {
	return utf8.ValidString(s) && !strings.ContainsRune(s, 0)
}

// maxExact is 2^53: every integer up to it in size is a float64, so within
// it Go's comparisons of integers with floats are exact, as SQL's are.
const maxExact = 1 << 53

// numberArg returns a number-kind query value as a bound parameter for the
// dialect, or false when SQL cannot compare it as Go does: a number beyond
// ±2^53, infinity, or NaN.
func numberArg(d sqlDialect, v any) (any, bool) {
	var i int64
	var f float64
	isInt := false
	switch x := v.(type) {
	case json.Number:
		if n, err := x.Int64(); err == nil {
			i, isInt = n, true
		} else if n, err := x.Float64(); err == nil {
			f = n
		} else {
			return nil, false
		}
	default:
		rv := reflect.ValueOf(v)
		switch rv.Kind() {
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
			i, isInt = rv.Int(), true
		case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
			if rv.Uint() > maxExact {
				return nil, false
			}
			i, isInt = int64(rv.Uint()), true
		case reflect.Float32, reflect.Float64:
			f = rv.Float()
		default:
			return nil, false
		}
	}
	if isInt {
		if i > maxExact || i < -maxExact {
			return nil, false
		}
		if d.postgres() {
			return strconv.FormatInt(i, 10), true
		}
		return i, true
	}
	if math.IsNaN(f) || math.IsInf(f, 0) || f > maxExact || f < -maxExact {
		return nil, false
	}
	if d.postgres() {
		// The shortest decimal that is f. Stored numbers are integers
		// within ±2^53 (see needIntegers), and no such integer lies
		// between f and its shortest decimal, so numeric comparisons
		// give the same answers as Go's float64 ones.
		return strconv.FormatFloat(f, 'f', -1, 64), true
	}
	return f, true
}

// --- data field conditions ---

// genericCondition translates a condition on a data field whose values the
// evaluator sees as decoded (classGeneric, and classMarkdown, whose
// canonical strings are their normalised form). ok is false when it cannot
// be translated exactly; n says what the field's values must be for the
// SQL to be exact.
func genericCondition(f jsonField, c content.Condition) (clause string, args []any, n needs, ok bool) {
	switch c.Op {
	case content.Eq:
		return genericEq(f, c.Value)
	case content.Ne:
		clause, args, n, ok = genericEq(f, c.Value)
		if clause == never {
			return always, nil, n, ok
		}
		return "not coalesce(" + clause + ", " + never + ")", args, n, ok
	case content.In:
		return genericIn(f, items(c.Value))
	case content.Lt, content.Lte, content.Gt, content.Gte:
		switch kindOf(c.Value) {
		case kindString:
			s := stringValue(c.Value)
			if !validText(s) {
				return "", nil, 0, false
			}
			return "(" + f.is(jsonString) + " and " + f.binStr() + " " + sqlOp(c.Op) + " " + f.d.binParam() + ")", []any{s}, 0, true
		case kindNumber:
			arg, ok := numberArg(f.d, c.Value)
			if !ok {
				return "", nil, 0, false
			}
			return "(" + f.num() + " " + sqlOp(c.Op) + " " + f.d.numParam() + ")", []any{arg}, needIntegers, true
		}
		// A time: the evaluator parses a stored string to compare it.
		return "", nil, 0, false
	case content.Contains:
		switch kindOf(c.Value) {
		case kindString:
			s := stringValue(c.Value)
			if !validText(s) {
				return "", nil, 0, false
			}
			item := f.anyItem(func(text string) string { return text + " = " + f.d.binParam() })
			return "(" + f.is(jsonString) + " and " + f.d.contains(f.str()) + ") or (" + f.is(jsonArray) + " and " + item + ")", []any{s, s}, 0, true
		case kindNumber, kindBool, kindList:
			// Only a list item could equal it, and list items are
			// strings.
			return never, nil, needStringLists, true
		}
		// A time, which a string item is parsed to compare with, or
		// another kind, which an item that is an object could equal.
		return "", nil, 0, false
	}
	return "", nil, 0, false
}

// genericEq translates eq on a generic data field.
func genericEq(f jsonField, v any) (string, []any, needs, bool) {
	d := f.d
	switch kindOf(v) {
	case kindString:
		s := stringValue(v)
		if !validText(s) {
			return "", nil, 0, false
		}
		return "(" + f.is(jsonString) + " and " + f.binStr() + " = " + d.binParam() + ")", []any{s}, 0, true
	case kindNumber:
		arg, ok := numberArg(d, v)
		if !ok {
			return "", nil, 0, false
		}
		return "(" + f.num() + " = " + d.numParam() + ")", []any{arg}, needIntegers, true
	case kindBool:
		return "(" + f.is(jsonBool) + " and " + f.boolText() + " = '" + strconv.FormatBool(v.(bool)) + "')", nil, 0, true
	case kindList:
		list := items(v)
		parts := []string{f.is(jsonArray), f.length() + " = " + strconv.Itoa(len(list))}
		var args []any
		for i, item := range list {
			switch kindOf(item) {
			case kindString:
				s := stringValue(item)
				if !validText(s) {
					return "", nil, 0, false
				}
				isString, text := f.item(i)
				parts = append(parts, isString, text+" = "+d.binParam())
				args = append(args, s)
			case kindTime, kindOther:
				return "", nil, 0, false
			default:
				// A number, boolean, or list item equals no string.
				return never, nil, needStringLists, true
			}
		}
		return "(" + strings.Join(parts, " and ") + ")", args, 0, true
	}
	// A time, which a stored string is parsed to compare with, or another
	// kind, which an object could equal.
	return "", nil, 0, false
}

// genericIn translates in on a generic data field: the value, or for a
// list any of its items, equals one of the items.
func genericIn(f jsonField, list []any) (string, []any, needs, bool) {
	d := f.d
	var strs, nums []any
	bools := map[bool]bool{}
	var n needs
	for _, item := range list {
		switch kindOf(item) {
		case kindString:
			s := stringValue(item)
			if !validText(s) {
				return "", nil, 0, false
			}
			strs = append(strs, s)
		case kindNumber:
			arg, ok := numberArg(d, item)
			if !ok {
				return "", nil, 0, false
			}
			nums = append(nums, arg)
			n |= needIntegers | needStringLists
		case kindBool:
			bools[item.(bool)] = true
			n |= needStringLists
		case kindList:
			// Equals no scalar, and no string item of a list.
			n |= needStringLists
		default:
			return "", nil, 0, false
		}
	}
	var parts []string
	var args []any
	if len(strs) > 0 {
		in := " in (" + d.binParams(len(strs)) + ")"
		parts = append(parts,
			"("+f.is(jsonString)+" and "+f.binStr()+in+")",
			"("+f.is(jsonArray)+" and "+f.anyItem(func(text string) string { return text + in })+")")
		args = append(args, strs...)
		args = append(args, strs...)
	}
	if len(nums) > 0 {
		parts = append(parts, "("+f.num()+" in ("+repeat(d.numParam(), len(nums))+"))")
		args = append(args, nums...)
	}
	if len(bools) > 0 {
		var names []string
		for _, b := range []bool{false, true} {
			if bools[b] {
				names = append(names, "'"+strconv.FormatBool(b)+"'")
			}
		}
		parts = append(parts, "("+f.is(jsonBool)+" and "+f.boolText()+" in ("+strings.Join(names, ", ")+"))")
	}
	if len(parts) == 0 {
		return never, nil, n, true
	}
	return strings.Join(parts, " or "), args, n, true
}

// timeFieldCondition translates a condition on a date field, whose
// canonical values are times written as "2006-01-02T15:04:05Z", in UTC and
// whole seconds, which sort in time order as text.
func timeFieldCondition(f jsonField, c content.Condition) (string, []any, bool) {
	d := f.d
	equals := func(v any) (string, bool) {
		t, ok := timeValue(v)
		if !ok || !t.Equal(t.Truncate(time.Second)) {
			return "", false
		}
		return canonicalText(t)
	}
	switch c.Op {
	case content.Eq, content.Ne:
		s, ok := equals(c.Value)
		clause := never
		var args []any
		if ok {
			clause = "(" + f.is(jsonString) + " and " + f.binStr() + " = " + d.binParam() + ")"
			args = []any{s}
		}
		if c.Op == content.Ne {
			if clause == never {
				return always, nil, true
			}
			clause = "not coalesce(" + clause + ", " + never + ")"
		}
		return clause, args, true
	case content.In:
		var args []any
		for _, item := range items(c.Value) {
			if s, ok := equals(item); ok {
				args = append(args, s)
			}
		}
		if len(args) == 0 {
			return never, nil, true
		}
		return "(" + f.is(jsonString) + " and " + f.binStr() + " in (" + d.binParams(len(args)) + "))", args, true
	case content.Lt, content.Lte, content.Gt, content.Gte:
		t, ok := timeValue(c.Value)
		if !ok {
			return never, nil, true // Not a time: not ordered with one.
		}
		floor := t.UTC().Truncate(time.Second)
		ceil := floor
		if !floor.Equal(t) {
			ceil = floor.Add(time.Second)
		}
		bound := floor
		if c.Op == content.Lt || c.Op == content.Gte {
			bound = ceil
		}
		s, ok := canonicalText(bound)
		if !ok {
			return "", nil, false
		}
		return "(" + f.is(jsonString) + " and " + f.binStr() + " " + sqlOp(c.Op) + " " + d.binParam() + ")", []any{s}, true
	case content.Contains:
		return never, nil, true
	}
	return "", nil, false
}

// canonicalText returns a whole-second time as the driver writes it, or
// false for a year that does not have four digits.
func canonicalText(t time.Time) (string, bool) {
	t = t.UTC()
	if t.Year() < 0 || t.Year() > 9999 {
		return "", false
	}
	return t.Format("2006-01-02T15:04:05Z"), true
}

// --- attribute conditions ---

// attributeCondition translates one condition on a built-in attribute to
// SQL. ok is false when it cannot be translated exactly.
func attributeCondition(d sqlDialect, c content.Condition) (clause string, args []any, ok bool) {
	switch c.Field {
	case content.AttrID, content.AttrSlug, content.AttrStatus:
		return stringCondition(d, d.q(c.Field), c)
	case content.AttrOrigin:
		// Null when missing, so only ne matches a missing origin; any
		// other condition on null is unknown, and selects nothing.
		clause, args, ok := stringCondition(d, d.q(c.Field), c)
		if !ok {
			return "", nil, false
		}
		col := d.q(c.Field)
		if c.Op == content.Ne {
			return "(" + col + " is null or " + clause + ")", args, true
		}
		return "(" + col + " is not null and " + clause + ")", args, true
	case content.AttrDate:
		return timeCondition(d.q(c.Field), true, c)
	case content.AttrCreatedAt, content.AttrUpdatedAt:
		return timeCondition(d.q(c.Field), false, c)
	}
	return "", nil, false
}

// stringCondition translates a condition on a string column that is never
// empty. The columns compare byte-wise: SQLite's default collation does,
// and the migration gives the columns the "C" collation on PostgreSQL and a
// binary one without padding on MySQL and MariaDB. A string compared with
// a time is parsed as a time, so a time value is left to memory; any other
// kind never equals or orders with a string.
func stringCondition(d sqlDialect, col string, c content.Condition) (string, []any, bool) {
	k := kindOf(c.Value)
	if k == kindTime {
		return "", nil, false
	}
	switch c.Op {
	case content.Eq, content.Ne:
		if k != kindString {
			if c.Op == content.Eq {
				return never, nil, true
			}
			return always, nil, true
		}
		s := stringValue(c.Value)
		if !validText(s) {
			return "", nil, false
		}
		op := " = ?"
		if c.Op == content.Ne {
			op = " <> ?"
		}
		return col + op, []any{s}, true
	case content.In:
		var vals []string
		for _, item := range items(c.Value) {
			switch kindOf(item) {
			case kindString:
				s := stringValue(item)
				if !validText(s) {
					return "", nil, false
				}
				vals = append(vals, s)
			case kindTime:
				return "", nil, false
			}
		}
		if len(vals) == 0 {
			return never, nil, true
		}
		return col + " in (?)", []any{db.In(vals)}, true
	case content.Lt, content.Lte, content.Gt, content.Gte:
		if k != kindString {
			return never, nil, true
		}
		s := stringValue(c.Value)
		if !validText(s) {
			return "", nil, false
		}
		return col + " " + sqlOp(c.Op) + " ?", []any{s}, true
	case content.Contains:
		if k != kindString {
			return never, nil, true
		}
		s := stringValue(c.Value)
		if s == "" {
			return always, nil, true
		}
		if !validText(s) {
			return "", nil, false
		}
		return d.contains(col), []any{s}, true
	}
	return "", nil, false
}

func sqlOp(op content.Op) string {
	switch op {
	case content.Lt:
		return "<"
	case content.Lte:
		return "<="
	case content.Gt:
		return ">"
	}
	return ">="
}

// timeValue returns the instant a query value stands for when compared
// with a time: a time.Time, or a string in one of the layouts the content
// package parses.
func timeValue(v any) (time.Time, bool) {
	switch x := v.(type) {
	case time.Time:
		return x, true
	case string:
		for _, layout := range [...]string{time.RFC3339Nano, "2006-01-02T15:04:05", "2006-01-02"} {
			if t, err := time.Parse(layout, x); err == nil {
				return t, true
			}
		}
	}
	return time.Time{}, false
}

// timeCondition translates a condition on a time column, which is null
// when the attribute is missing if nullable. Stored times are whole
// seconds, so a bound with a fraction of a second is rounded to the whole
// second that gives the same answer, and never equals a stored time.
func timeCondition(col string, nullable bool, c content.Condition) (string, []any, bool) {
	missingOr := func(clause string) string {
		if nullable {
			return "(" + col + " is null or " + clause + ")"
		}
		return clause
	}
	t, isTime := timeValue(c.Value)
	floor := t.UTC().Truncate(time.Second)
	whole := isTime && floor.Equal(t)
	ceil := floor
	if !whole {
		ceil = floor.Add(time.Second)
	}
	switch c.Op {
	case content.Eq:
		if !whole {
			return never, nil, true
		}
		return col + " = ?", []any{floor}, true
	case content.Ne:
		if !whole {
			return always, nil, true
		}
		return missingOr(col + " <> ?"), []any{floor}, true
	case content.In:
		var vals []time.Time
		for _, item := range items(c.Value) {
			if it, ok := timeValue(item); ok && it.Equal(it.Truncate(time.Second)) {
				vals = append(vals, it.UTC())
			}
		}
		if len(vals) == 0 {
			return never, nil, true
		}
		return col + " in (?)", []any{db.In(vals)}, true
	case content.Lt, content.Lte, content.Gt, content.Gte:
		if !isTime {
			return never, nil, true
		}
		switch c.Op {
		case content.Lt:
			return col + " < ?", []any{ceil}, true
		case content.Lte:
			return col + " <= ?", []any{floor}, true
		case content.Gt:
			return col + " > ?", []any{floor}, true
		}
		return col + " >= ?", []any{ceil}, true
	case content.Contains:
		return never, nil, true
	}
	return "", nil, false
}
