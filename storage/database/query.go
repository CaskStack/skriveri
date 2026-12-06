package database

import (
	"encoding/json"
	"reflect"
	"strings"
	"time"

	"go.laravel.com/db"

	"github.com/caskstack/skriveri/content"
)

// plan is how a query runs: a SQL where clause that selects a superset of
// the matching rows, and whether SQL alone answers the query exactly, so
// that ordering, limit, offset, and counting can run in SQL too.
//
// A condition goes into SQL only when its SQL form selects exactly the rows
// [content.EntryQuery.Match] selects for it, given what Save guarantees
// about stored rows: id, slug, and status are never empty; created_at and
// updated_at are never null; and every stored time is UTC and a whole
// second. Any other condition (one on a data field, or a corner case of an
// attribute's, such as comparing a slug with a time) stays out of SQL, the
// rows are loaded, and the query is answered in memory by
// [content.EntryQuery.Match], Sort, and Paginate.
type plan struct {
	where []string
	args  []any
	// exact is true when the where clause matches exactly the query's
	// conditions and every order is on a built-in attribute.
	exact bool
}

func (p *plan) add(clause string, args ...any) {
	p.where = append(p.where, clause)
	p.args = append(p.args, args...)
}

// Clauses that match every row and none.
const (
	always = "1 = 1"
	never  = "1 = 0"
)

// newPlan plans q, which must be valid.
func newPlan(dialect db.Dialect, q content.EntryQuery) *plan {
	p := &plan{exact: true}
	p.add(`"collection" = ?`, q.Collection)
	if q.Status != "" {
		p.add(`"status" = ?`, string(q.Status))
	}
	for _, c := range q.Conditions {
		clause, args, ok := condition(dialect, c)
		if !ok {
			p.exact = false
			continue
		}
		p.add(clause, args...)
	}
	for _, o := range q.Orders {
		if !content.IsAttribute(o.Field) {
			p.exact = false
		}
	}
	return p
}

// orderBy returns the order by clause for q's orders, which must all be
// built-in attributes. Missing dates sort last in either direction, and
// ties are broken by ID, as [content.EntryQuery.Compare] orders them.
// Strings compare byte-wise: SQLite's default collation does, and the
// migration gives PostgreSQL's text columns the "C" collation.
func orderBy(q content.EntryQuery) string {
	var parts []string
	for _, o := range q.Orders {
		dir := "asc"
		if o.Dir == content.Desc {
			dir = "desc"
		}
		col := quote(o.Field)
		if o.Field == content.AttrDate {
			parts = append(parts, "("+col+" is null) asc")
		}
		parts = append(parts, col+" "+dir)
	}
	parts = append(parts, `"id" asc`)
	return strings.Join(parts, ", ")
}

func quote(column string) string { return `"` + column + `"` }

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

// condition translates one condition on a built-in attribute to SQL. ok is
// false when it cannot be translated exactly.
func condition(dialect db.Dialect, c content.Condition) (clause string, args []any, ok bool) {
	switch c.Field {
	case content.AttrID, content.AttrSlug, content.AttrStatus:
		return stringCondition(dialect, quote(c.Field), c)
	case content.AttrDate:
		return timeCondition(quote(c.Field), true, c)
	case content.AttrCreatedAt, content.AttrUpdatedAt:
		return timeCondition(quote(c.Field), false, c)
	}
	return "", nil, false
}

// stringCondition translates a condition on a string column that is never
// empty. A string compared with a time is parsed as a time, so a time value
// is left to memory; any other kind never equals or orders with a string.
func stringCondition(dialect db.Dialect, col string, c content.Condition) (string, []any, bool) {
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
		op := " = ?"
		if c.Op == content.Ne {
			op = " <> ?"
		}
		return col + op, []any{stringValue(c.Value)}, true
	case content.In:
		var vals []string
		for _, item := range items(c.Value) {
			switch kindOf(item) {
			case kindString:
				vals = append(vals, stringValue(item))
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
		return col + " " + sqlOp(c.Op) + " ?", []any{stringValue(c.Value)}, true
	case content.Contains:
		s := stringValue(c.Value)
		if k != kindString {
			return never, nil, true
		}
		if s == "" {
			return always, nil, true
		}
		if dialect == db.Postgres {
			return "strpos(" + col + ", ?) > 0", []any{s}, true
		}
		return "instr(" + col + ", ?) > 0", []any{s}, true
	}
	return "", nil, false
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
