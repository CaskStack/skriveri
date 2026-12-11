// Package searchindex builds the value of the skriveri_entries table's
// search column, which the database driver's free-text search reads. It is
// shared by the driver, which writes the column on every save, and the
// migration that adds the column, which fills it for existing rows.
package searchindex

import (
	"bytes"
	"encoding/json"
	"strings"
)

// Separator joins the strings of a compound field in the search column.
// A search whose text contains it cannot be answered from the column
// (the text could span two strings), so the driver answers it in memory.
const Separator = "\x1f"

// HiddenSuffix and FingerprintSuffix name a compound field's other keys
// in the search column: its field handle followed by the suffix. A colon
// is not allowed in a handle, so they never collide with a field's key.
const (
	// HiddenSuffix: the strings inside replicator sets hidden from the
	// site.
	HiddenSuffix = ":hidden"
	// FingerprintSuffix: the fingerprint of the field's definition the
	// strings were found with.
	FingerprintSuffix = ":fp"
)

// Nested is what the search column holds for one compound field: the
// strings it holds at every depth, as content.SearchTexts finds them in
// the value as the driver reads it, and the fingerprint of the field's
// definition they were found with.
type Nested struct {
	// Shown are the strings the public site shows.
	Shown []string
	// Hidden are the strings inside replicator sets hidden from the site.
	Hidden []string
	// Fingerprint identifies the field's definition (see the driver's
	// fingerprint): a query reads Shown and Hidden only from rows whose
	// fingerprint is the current definition's.
	Fingerprint string
}

// Build returns the search column's value for an entry whose data column
// holds data: a JSON object with, for every top-level string value in
// data, the same key and the value lowercased with [strings.ToLower]. Other
// values are left out, since a search only matches strings.
//
// For each compound field in nested, the field's key holds its Shown
// strings instead, lowercased and joined with [Separator] (left out when
// there are none), the key with [HiddenSuffix] its Hidden strings the same
// way, and the key with [FingerprintSuffix] its Fingerprint. nested is nil
// for an index of top-level strings only, which is what the migration
// that adds the column writes, since it knows no blueprint.
//
// Lowercasing in Go rather than in SQL makes the search ignore case exactly
// as content.EntryQuery.Match does, for every script, on every database:
// SQLite's lower() folds only ASCII, and PostgreSQL's and MySQL's depend on
// the collation. Lowercasing the joined strings lowercases each, since the
// separator is ASCII.
func Build(data string, nested map[string]Nested) (string, error) {
	var m map[string]any
	dec := json.NewDecoder(strings.NewReader(data))
	dec.UseNumber()
	if err := dec.Decode(&m); err != nil {
		return "", err
	}
	out := make(map[string]string, len(m)+3*len(nested))
	for k, v := range m {
		if s, ok := v.(string); ok {
			out[k] = strings.ToLower(s)
		}
	}
	for k, n := range nested {
		delete(out, k)
		if len(n.Shown) > 0 {
			out[k] = strings.ToLower(strings.Join(n.Shown, Separator))
		}
		if len(n.Hidden) > 0 {
			out[k+HiddenSuffix] = strings.ToLower(strings.Join(n.Hidden, Separator))
		}
		out[k+FingerprintSuffix] = n.Fingerprint
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(out); err != nil {
		return "", err
	}
	return strings.TrimSuffix(buf.String(), "\n"), nil
}
