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

// Build returns the search column's value for an entry whose data column
// holds data: a JSON object with, for every top-level string value in
// data, the same key and the value lowercased with [strings.ToLower]. Other
// values are left out, since a search only matches strings.
//
// Lowercasing in Go rather than in SQL makes the search ignore case exactly
// as content.EntryQuery.Match does, for every script, on every database:
// SQLite's lower() folds only ASCII, and PostgreSQL's and MySQL's depend on
// the collation.
func Build(data string) (string, error) {
	var m map[string]any
	dec := json.NewDecoder(strings.NewReader(data))
	dec.UseNumber()
	if err := dec.Decode(&m); err != nil {
		return "", err
	}
	out := make(map[string]string, len(m))
	for k, v := range m {
		if s, ok := v.(string); ok {
			out[k] = strings.ToLower(s)
		}
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(out); err != nil {
		return "", err
	}
	return strings.TrimSuffix(buf.String(), "\n"), nil
}
