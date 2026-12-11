package database

import (
	"strconv"
	"strings"

	"go.laravel.com/db"
)

// sqlDialect writes the SQL that differs between PostgreSQL, MySQL,
// MariaDB, and SQLite. Every identifier it writes is quoted for the
// dialect; every value is a bound parameter, except fixed literals such as
// JSON type names. JSON keys are field handles, which content.ValidHandle
// limits to lowercase letters, digits, "_", and "-", or, in the search
// column, a handle followed by ":hidden" or ":fp", so they are written
// into JSON paths as they are.
type sqlDialect struct{ db.Dialect }

func (d sqlDialect) postgres() bool { return d.Dialect == db.Postgres }

func (d sqlDialect) mysql() bool { return d.Dialect == db.MySQL || d.Dialect == db.MariaDB }

// q quotes an identifier.
func (d sqlDialect) q(name string) string { return d.Quote(name) }

// columns lists the table's columns in the order rows are scanned.
func (d sqlDialect) columns() string {
	names := []string{"id", "collection", "site", "origin", "slug", "status", "date", "data", "created_at", "updated_at"}
	for i, n := range names {
		names[i] = d.q(n)
	}
	return strings.Join(names, ", ")
}

// bin returns a text expression as one that compares and sorts byte by
// byte, as Go compares strings: PostgreSQL's "C" collation, MySQL's binary
// strings (which, unlike utf8mb4_bin, do not ignore trailing spaces), and
// SQLite's default BINARY collation. Byte order of UTF-8 is code point
// order.
func (d sqlDialect) bin(expr string) string {
	switch {
	case d.postgres():
		return "(" + expr + ` collate "C")`
	case d.mysql():
		return "cast(" + expr + " as binary)"
	}
	return expr
}

// binParam is a bound string to compare with a bin expression.
func (d sqlDialect) binParam() string {
	if d.mysql() {
		return "cast(? as binary)"
	}
	return "?"
}

// binParams is n bound strings, separated by commas, for an in list.
func (d sqlDialect) binParams(n int) string {
	return repeat(d.binParam(), n)
}

// contains is true when the text expression contains a bound string,
// comparing bytes, so an empty string is in every text.
func (d sqlDialect) contains(expr string) string {
	switch {
	case d.postgres():
		return "strpos(" + expr + ", ?) > 0"
	case d.mysql():
		return "instr(cast(" + expr + " as binary), cast(? as binary)) > 0"
	}
	return "instr(" + expr + ", ?) > 0"
}

// numParam is a bound number to compare with a jsonField's num. On
// PostgreSQL JSON numbers are numeric, so the parameter is the number's
// decimal text cast to numeric; elsewhere it is the number itself.
func (d sqlDialect) numParam() string {
	if d.postgres() {
		return "cast(? as numeric)"
	}
	return "?"
}

// intCast casts text of digits to an integer.
func (d sqlDialect) intCast(expr string) string {
	if d.mysql() {
		return "cast(" + expr + " as signed)"
	}
	return "cast(" + expr + " as integer)"
}

func repeat(s string, n int) string {
	parts := make([]string, n)
	for i := range parts {
		parts[i] = s
	}
	return strings.Join(parts, ", ")
}

// jsonKind is a kind of JSON value, as a JSON column stores it.
type jsonKind int

const (
	jsonNull jsonKind = iota // JSON null, or a key that is not there
	jsonString
	jsonNumber
	jsonBool
	jsonArray
	jsonObject
)

// typeNames returns the names the dialect's JSON type function gives a
// kind: json_type on SQLite and MySQL (whose JSON_TYPE MariaDB shares),
// jsonb_typeof on PostgreSQL.
func (d sqlDialect) typeNames(k jsonKind) []string {
	switch {
	case d.postgres():
		return []string{[...]string{"null", "string", "number", "boolean", "array", "object"}[k]}
	case d.mysql():
		switch k {
		case jsonNumber:
			return []string{"INTEGER", "UNSIGNED INTEGER", "DOUBLE", "DECIMAL"}
		case jsonBool:
			return []string{"BOOLEAN"}
		}
		return []string{[...]string{"NULL", "STRING", "", "", "ARRAY", "OBJECT"}[k]}
	}
	switch k {
	case jsonNumber:
		return []string{"integer", "real"}
	case jsonBool:
		return []string{"true", "false"}
	}
	return []string{[...]string{"null", "text", "", "", "array", "object"}[k]}
}

// isType is true when the type expression typ names kind k.
func (d sqlDialect) isType(typ string, k jsonKind) string {
	names := d.typeNames(k)
	if len(names) == 1 {
		return typ + " = '" + names[0] + "'"
	}
	return typ + " in ('" + strings.Join(names, "', '") + "')"
}

// jsonField writes expressions over one top-level key of a JSON column.
type jsonField struct {
	d   sqlDialect
	col string // the quoted column
	key string // a field handle
}

func (d sqlDialect) field(column, key string) jsonField {
	return jsonField{d: d, col: d.q(column), key: key}
}

// path is the key's JSON path, with suffix (such as "[0]") appended.
func (f jsonField) path(suffix string) string {
	return `'$."` + f.key + `"` + suffix + `'`
}

// pgValue is the key's jsonb value on PostgreSQL.
func (f jsonField) pgValue() string { return f.col + " -> '" + f.key + "'" }

// typ is the name of the key's JSON type; a missing key is the null type.
func (f jsonField) typ() string {
	switch {
	case f.d.postgres():
		return "coalesce(jsonb_typeof(" + f.pgValue() + "), 'null')"
	case f.d.mysql():
		return "coalesce(json_type(json_extract(" + f.col + ", " + f.path("") + ")), 'NULL')"
	}
	return "coalesce(json_type(" + f.col + ", " + f.path("") + "), 'null')"
}

// is is true when the key holds a value of kind k (jsonNull: no value).
func (f jsonField) is(k jsonKind) string { return f.d.isType(f.typ(), k) }

// str is the text of a string value.
func (f jsonField) str() string {
	switch {
	case f.d.postgres():
		return "(" + f.col + " ->> '" + f.key + "')"
	case f.d.mysql():
		return "json_unquote(json_extract(" + f.col + ", " + f.path("") + "))"
	}
	return "json_extract(" + f.col + ", " + f.path("") + ")"
}

// binStr is a string value, comparing byte-wise.
func (f jsonField) binStr() string { return f.d.bin(f.str()) }

// boolText is "true" or "false" for a boolean value.
func (f jsonField) boolText() string {
	if !f.d.postgres() && !f.d.mysql() {
		return "json_type(" + f.col + ", " + f.path("") + ")"
	}
	return f.str()
}

// num is a number value, and null for any other kind: numeric on
// PostgreSQL, a double on MySQL and MariaDB, and SQLite's own integer or
// real.
func (f jsonField) num() string {
	switch {
	case f.d.postgres():
		return "(case when " + f.is(jsonNumber) + " then (" + f.col + " ->> '" + f.key + "')::numeric end)"
	case f.d.mysql():
		return "(case when " + f.is(jsonNumber) + " then json_unquote(json_extract(" + f.col + ", " + f.path("") + ")) + 0e0 end)"
	}
	return "(case when " + f.is(jsonNumber) + " then json_extract(" + f.col + ", " + f.path("") + ") end)"
}

// length is the number of items of an array value.
func (f jsonField) length() string {
	switch {
	case f.d.postgres():
		return "(case when " + f.is(jsonArray) + " then jsonb_array_length(" + f.pgValue() + ") end)"
	case f.d.mysql():
		return "json_length(json_extract(" + f.col + ", " + f.path("") + "))"
	}
	return "json_array_length(" + f.col + ", " + f.path("") + ")"
}

// item returns, for item i of an array value, an expression that is true
// when it is a string, and its text comparing byte-wise.
func (f jsonField) item(i int) (isString, bin string) {
	n := strconv.Itoa(i)
	switch {
	case f.d.postgres():
		return "jsonb_typeof(" + f.pgValue() + " -> " + n + ") = 'string'", f.d.bin("(" + f.pgValue() + " ->> " + n + ")")
	case f.d.mysql():
		p := f.path("[" + n + "]")
		return "json_type(json_extract(" + f.col + ", " + p + ")) = 'STRING'", f.d.bin("json_unquote(json_extract(" + f.col + ", " + p + "))")
	}
	p := f.path("[" + n + "]")
	return "json_type(" + f.col + ", " + p + ") = 'text'", "json_extract(" + f.col + ", " + p + ")"
}

// anyItem is true when an array value has a string item whose text,
// comparing byte-wise, satisfies cond. It must be combined with is(jsonArray):
// on SQLite and MySQL it also looks into other kinds of value.
func (f jsonField) anyItem(cond func(text string) string) string {
	switch {
	case f.d.postgres():
		return "exists (select 1 from jsonb_array_elements(" + f.pgArray() + ") as e(v) where jsonb_typeof(e.v) = 'string' and " +
			cond(f.d.bin("(e.v #>> '{}')")) + ")"
	case f.d.mysql():
		typ, text := f.mysqlItem()
		return "exists (select 1 from json_table(" + f.col + ", " + f.path("[*]") + " columns (n for ordinality)) as e where " +
			typ + " = 'STRING' and " + cond(text) + ")"
	}
	return "exists (select 1 from json_each(" + f.col + ", " + f.path("") + `) as e where e."type" = 'text' and ` + cond(`e."value"`) + ")"
}

// allStrings is true when every item of an array value is a string. It
// must be combined with is(jsonArray).
func (f jsonField) allStrings() string {
	switch {
	case f.d.postgres():
		return "not exists (select 1 from jsonb_array_elements(" + f.pgArray() + ") as e(v) where jsonb_typeof(e.v) <> 'string')"
	case f.d.mysql():
		typ, _ := f.mysqlItem()
		return "not exists (select 1 from json_table(" + f.col + ", " + f.path("[*]") + " columns (n for ordinality)) as e where coalesce(" + typ + ", '') <> 'STRING')"
	}
	return "not exists (select 1 from json_each(" + f.col + ", " + f.path("") + `) as e where e."type" <> 'text')`
}

// pgArray is the key's value when it is an array, and an empty array
// otherwise, since jsonb_array_elements fails on anything else.
func (f jsonField) pgArray() string {
	return "case when " + f.is(jsonArray) + " then " + f.pgValue() + " else '[]'::jsonb end"
}

// mysqlItem returns the JSON type and byte-wise text of the item that a
// json_table row e (with ordinality column n) stands for. JSON_TABLE's own
// columns cannot tell the string "1" from the number 1 on MariaDB, so the
// item is read again by its index.
func (f jsonField) mysqlItem() (typ, bin string) {
	item := "json_extract(" + f.col + `, concat('$."` + f.key + `"[', e.n - 1, ']'))`
	return "json_type(" + item + ")", "cast(json_unquote(" + item + ") as binary)"
}

// canonicalTime is true when the text expression s is a time exactly as the
// driver writes one, "2006-01-02T15:04:05Z", and a valid one: such text
// sorts in time order.
func (d sqlDialect) canonicalTime(s string) string {
	if !d.postgres() && !d.mysql() {
		// SQLite's strftime normalises an impossible date such as
		// 2023-02-29 to another day, so it only gives back valid ones.
		return "(length(" + s + ") = 20 and " + s + " glob '[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]T[0-9][0-9]:[0-9][0-9]:[0-9][0-9]Z' and strftime('%Y-%m-%dT%H:%M:%SZ', " + s + ") = " + s + ")"
	}
	const pattern = `'^[0-9]{4}-(0[1-9]|1[0-2])-(0[1-9]|[12][0-9]|3[01])T([01][0-9]|2[0-3]):[0-5][0-9]:[0-5][0-9]Z$'`
	match := s + " ~ " + pattern
	if d.mysql() {
		match = s + " collate utf8mb4_bin regexp " + pattern
	}
	year := d.intCast("substr(" + s + ", 1, 4)")
	leap := "((" + year + " % 4 = 0 and " + year + " % 100 <> 0) or " + year + " % 400 = 0)"
	days := "case substr(" + s + ", 6, 2) when '02' then case when " + leap + " then 29 else 28 end " +
		"when '04' then 30 when '06' then 30 when '09' then 30 when '11' then 30 else 31 end"
	// The case keeps the casts away from text that is not a time:
	// PostgreSQL would fail on it, and and does not short-circuit.
	return "(case when " + match + " then " + d.intCast("substr("+s+", 9, 2)") + " <= " + days + " else 1 = 0 end)"
}

// canonicalMarkdown is true when the text expression s is Markdown as the
// markdown field type normalises it: no "\r\n", and no "\n" at the end.
func (d sqlDialect) canonicalMarkdown(s string) string {
	switch {
	case d.postgres():
		return "(strpos(" + s + ", chr(13) || chr(10)) = 0 and right(" + s + ", 1) <> chr(10))"
	case d.mysql():
		return "(instr(cast(" + s + " as binary), x'0d0a') = 0 and right(cast(" + s + " as binary), 1) <> x'0a')"
	}
	return "(instr(" + s + ", char(13) || char(10)) = 0 and substr(" + s + ", -1) <> char(10))"
}

// limit returns the limit and offset clause for a page, with its
// arguments. MySQL and SQLite need a limit to have an offset.
func (d sqlDialect) limit(limit, offset int) (string, []any) {
	var sql string
	var args []any
	switch {
	case limit > 0:
		sql = " limit ?"
		args = append(args, limit)
	case offset > 0 && d.mysql():
		sql = " limit 18446744073709551615"
	case offset > 0 && d.Dialect == db.SQLite:
		sql = " limit -1"
	}
	if offset > 0 {
		sql += " offset ?"
		args = append(args, offset)
	}
	return sql, args
}
