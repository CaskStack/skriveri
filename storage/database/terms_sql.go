package database

// The SQL behind terms fields: the canonical form of their values, and
// counting the items of list values.

// slugPattern is content.ValidSlug's pattern, without its length limit,
// with the letters spelled out so no collation can widen the range.
const slugPattern = `'^[abcdefghijklmnopqrstuvwxyz0123456789]+(-[abcdefghijklmnopqrstuvwxyz0123456789]+)*$'`

// validSlug is true when the text expression s is a valid slug, as
// content.ValidSlug decides.
func (d sqlDialect) validSlug(s string) string {
	switch {
	case d.postgres():
		return "(" + s + " ~ " + slugPattern + " and length(" + s + ") <= 200)"
	case d.mysql():
		return "(" + s + " collate utf8mb4_bin regexp " + slugPattern + " and char_length(" + s + ") <= 200)"
	}
	// SQLite has no regular expressions: a slug is non-empty, made of
	// a-z, 0-9, and "-", and has no hyphen at either end or two together.
	return "(" + s + " <> '' and " + s + " not glob '*[^a-z0-9-]*' and substr(" + s + ", 1, 1) <> '-' and substr(" + s + ", -1) <> '-' and instr(" + s + ", '--') = 0 and length(" + s + ") <= 200)"
}

// allSlugs is true when every item of an array value is a valid slug. It
// must be combined with is(jsonArray) and allStrings.
func (f jsonField) allSlugs() string {
	switch {
	case f.d.postgres():
		return "not exists (select 1 from jsonb_array_elements(" + f.pgArray() + ") as e(v) where not " + f.d.validSlug("(e.v #>> '{}')") + ")"
	case f.d.mysql():
		item := "json_unquote(json_extract(" + f.col + `, concat('$."` + f.key + `"[', e.n - 1, ']')))`
		return "not exists (select 1 from json_table(" + f.col + ", " + f.path("[*]") + " columns (n for ordinality)) as e where not coalesce(" + f.d.validSlug(item) + ", " + never + "))"
	}
	return "not exists (select 1 from json_each(" + f.col + ", " + f.path("") + `) as e where not coalesce(` + f.d.validSlug(`e."value"`) + ", " + never + "))"
}

// distinctItems is true when no two items of an array value are equal. It
// must be combined with is(jsonArray) and allStrings.
func (f jsonField) distinctItems() string {
	switch {
	case f.d.postgres():
		return "(select count(distinct e.v) from jsonb_array_elements(" + f.pgArray() + ") as e(v)) = jsonb_array_length(" + f.pgArray() + ")"
	case f.d.mysql():
		_, text := f.mysqlItem()
		return "(select count(distinct " + text + ") from json_table(" + f.col + ", " + f.path("[*]") + " columns (n for ordinality)) as e) = json_length(json_extract(" + f.col + ", " + f.path("") + "))"
	}
	return `(select count(distinct e."value") from json_each(` + f.col + ", " + f.path("") + ") as e) = json_array_length(" + f.col + ", " + f.path("") + ")"
}

// countItems returns a query over the entries where selects that groups
// the string items of field's array values: one row per distinct string,
// with its text as item and the number of entries holding it as n.
// Strings are told apart byte-wise.
//
// On PostgreSQL and SQLite the entries are a derived table, so where's
// unqualified columns cannot clash with those of the JSON functions'
// rows (SQLite's json_each has an id column). MySQL refuses JSON_TABLE
// over a derived table's column, so there it joins the table itself; its
// JSON_TABLE rows have only the column n.
func (d sqlDialect) countItems(where, field string) string {
	if d.mysql() {
		f := jsonField{d: d, col: "t." + d.q("data"), key: field}
		typ, text := f.mysqlItem()
		return "select " + text + " as item, count(distinct t." + d.q("id") + ") as n from " + d.q(Table) + " as t" +
			", json_table(t." + d.q("data") + ", " + f.path("[*]") + " columns (n for ordinality)) as e" +
			" where " + where + " and " + f.is(jsonArray) + " and " + typ + " = 'STRING' group by " + text
	}
	inner := "select " + d.q("id") + " as tid, " + d.q("data") + " as tdata from " + d.q(Table) + " where " + where
	f := jsonField{d: d, col: "t.tdata", key: field}
	from := " from (" + inner + ") as t"
	switch {
	case d.postgres():
		return "select (e.v #>> '{}') as item, count(distinct t.tid) as n" + from +
			" cross join lateral jsonb_array_elements(" + f.pgArray() + ") as e(v)" +
			" where jsonb_typeof(e.v) = 'string' group by e.v"
	}
	return `select e."value" as item, count(distinct t.tid) as n` + from +
		", json_each(t.tdata, " + f.path("") + ") as e" +
		" where " + f.is(jsonArray) + ` and e."type" = 'text' group by e."value"`
}
