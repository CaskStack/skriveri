package database

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"go.laravel.com/db"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage/database/internal/searchindex"
)

// searchIndexVersion changes when what the search column holds for a
// compound field changes, so that rows indexed before are read in memory
// until they are indexed again (see fingerprint).
const searchIndexVersion = "1"

// fingerprint identifies a compound field's definition as far as the
// strings a search finds in its value depend on it: the field's type, and
// the definition path, type, and config of every field and set inside it,
// with searchIndexVersion. The search column keeps it beside the field's
// strings. A query reads the strings in SQL only when every row it covers
// has the current definition's fingerprint; a row saved before the
// definition changed, or before the column held nested strings, makes it
// run in memory, so a search never misses what the evaluator would find.
// Labels and instructions are left out, so changing them changes nothing.
func fingerprint(f content.Field) string {
	h := sha256.New()
	fmt.Fprintf(h, "v%s\x00%s\x00", searchIndexVersion, f.Type)
	_ = content.WalkFields([]content.Field{f}, func(n content.FieldNode) error {
		config, _ := json.Marshal(n.Field.Config)
		fmt.Fprintf(h, "%s\x00%s\x00%s\x00", n.Path, n.Field.Type, config)
		for _, s := range n.Field.Sets {
			fmt.Fprintf(h, "%s\x00set\x00", content.JoinPath(n.Path, s.Handle))
		}
		return nil
	})
	return hex.EncodeToString(h.Sum(nil))[:16]
}

// nestedSearch returns, for each compound field bp defines, what the
// search column holds for it: the strings content.SearchTexts finds in its
// value as an entry with data, the data column's JSON, reads back, so the
// column agrees with the evaluator on that entry. A compound value that
// its type refuses and is read as a string is text, as at the top level.
func (r *Entries) nestedSearch(bp *content.Blueprint, data string) (map[string]searchindex.Nested, error) {
	if bp == nil {
		return nil, nil
	}
	var read map[string]any
	var out map[string]searchindex.Nested
	for _, f := range bp.Fields {
		if _, ok := r.types.Compound(f.Type); !ok {
			continue
		}
		if read == nil {
			var err error
			if read, err = decodeData(data); err != nil {
				return nil, err
			}
			normalise(read, data, bp, r.types)
			out = map[string]searchindex.Nested{}
		}
		n := searchindex.Nested{Fingerprint: fingerprint(f)}
		switch v := read[f.Handle].(type) {
		case nil:
		case string:
			if v != "" {
				n.Shown = []string{v}
			}
		default:
			n.Shown, n.Hidden = content.SearchTexts(r.types, f, v)
		}
		out[f.Handle] = n
	}
	return out, nil
}

// searchIndex returns the search column's value for an entry of
// collection whose data column holds data.
func (r *Entries) searchIndex(ctx context.Context, dec *decoder, collection, data string) (string, error) {
	bp, err := dec.blueprint(ctx, collection)
	if err != nil {
		return "", err
	}
	nested, err := r.nestedSearch(bp, data)
	if err != nil {
		return "", err
	}
	return searchindex.Build(data, nested)
}

// Reindex rebuilds both search columns of every entry in collection, or of
// every entry when collection is empty, from its data and its collection's
// current blueprint, and returns how many rows it changed.
//
// Save keeps the columns up to date, so Reindex is never needed for
// correct results. It makes searches inside compound fields run in SQL
// again for entries saved before the column held their strings (before
// this version of Skriveri) or before their blueprint last changed a
// compound field, or made one stop being compound: until then such a
// search loads the rows of the collection and runs in memory. It reads and
// writes 200 rows at a time in ID order, each row in its own statement,
// so it can run while the site is up; an entry saved meanwhile is indexed
// by its save.
//
// It reads each collection's blueprint once. If one changes what the
// column holds while it runs, the rows it indexed before it noticed carry
// the old definition's fingerprints: searches stay correct (those rows run
// in memory, as before the run), but are not caught up, so Reindex returns
// a *BlueprintChangedError, after finishing the run, saying to run it
// again.
func (r *Entries) Reindex(ctx context.Context, collection string) (int, error) {
	ctx, d, err := r.conn(ctx)
	if err != nil {
		return 0, err
	}
	if collection != "" {
		if _, err := r.collections.Find(ctx, collection); err != nil {
			return 0, err
		}
	}
	type indexed struct {
		ID         string  `db:"id"`
		Collection string  `db:"collection"`
		Data       string  `db:"data"`
		Search     *string `db:"search"`
		Words      *string `db:"search_words"`
		Slug       string  `db:"slug"`
		Origin     *string `db:"origin"`
		Status     string  `db:"status"`
	}
	table, id := d.q(Table), d.q("id")
	sel := "select " + id + ", " + d.q("collection") + ", " + d.q("data") + ", " + d.q("search") + ", " + d.q("search_words") + ", " + d.q("slug") + ", " + d.q("origin") + ", " + d.q("status") + " from " + table + " where " + id + " > ?"
	if collection != "" {
		sel += " and " + d.q("collection") + " = ?"
	}
	sel += " order by " + id + " limit 200"
	dec := r.decoder()
	changed, after := 0, ""
	for {
		if err := ctx.Err(); err != nil {
			return changed, err
		}
		args := []any{after}
		if collection != "" {
			args = append(args, collection)
		}
		rows, err := db.Select[indexed](reading(ctx), sel, args...)
		if err != nil {
			return changed, fmt.Errorf("skriveri: cannot reindex entries: %w", err)
		}
		if len(rows) == 0 {
			return changed, r.blueprintsUnchanged(ctx, dec)
		}
		for _, rw := range rows {
			index, err := r.searchIndex(ctx, dec, rw.Collection, rw.Data)
			if err != nil {
				return changed, fmt.Errorf("skriveri: cannot reindex entry %s in collection %q: %w", rw.ID, rw.Collection, err)
			}
			e := &content.Entry{ID: rw.ID, Collection: rw.Collection, Slug: rw.Slug, Status: content.Status(rw.Status)}
			if rw.Origin != nil {
				e.Origin = *rw.Origin
			}
			words, err := wordDocument(e, index)
			if err != nil {
				return changed, fmt.Errorf("skriveri: cannot index words for entry %s: %w", rw.ID, err)
			}
			if currentSearch(rw.Search, rw.Words, index, words) {
				continue
			}
			updated, err := updateSearch(ctx, d, e, rw.Data, index, words)
			if err != nil {
				return changed, fmt.Errorf("skriveri: cannot reindex entry %s in collection %q: %w", rw.ID, rw.Collection, err)
			}
			if updated {
				changed++
			}
		}
		after = rows[len(rows)-1].ID
		if r.reindexed != nil {
			r.reindexed()
		}
	}
}

// BlueprintChangedError is returned by [Entries.Reindex] when a
// collection's blueprint changed what the search column holds while it
// ran: the rows it indexed are correct to search, some of them in memory,
// and running it again catches them up.
type BlueprintChangedError struct {
	// Collection is the collection whose blueprint changed.
	Collection string
}

// Error says what changed and what to do.
func (e *BlueprintChangedError) Error() string {
	return fmt.Sprintf("skriveri: the blueprint of collection %q changed a compound field while its entries were reindexed, so some were indexed with the old definition: searches still find what they should, but run in memory until you reindex again", e.Collection)
}

// blueprintsUnchanged returns a *BlueprintChangedError when a blueprint
// dec read has since changed what the search column holds.
func (r *Entries) blueprintsUnchanged(ctx context.Context, dec *decoder) error {
	fresh := r.decoder()
	for _, collection := range slices.Sorted(maps.Keys(dec.blueprints)) {
		now, err := fresh.blueprint(ctx, collection)
		if err != nil {
			return err
		}
		if r.searchShape(now) != r.searchShape(dec.blueprints[collection]) {
			return &BlueprintChangedError{Collection: collection}
		}
	}
	return nil
}

// searchShape is what, in bp, the search column's value depends on beyond
// the data: which fields are compound, and their fingerprints.
func (r *Entries) searchShape(bp *content.Blueprint) string {
	if bp == nil {
		return ""
	}
	var b strings.Builder
	for _, f := range bp.Fields {
		if _, ok := r.types.Compound(f.Type); ok {
			b.WriteString(f.Handle + "\x00" + fingerprint(f) + "\x00")
		}
	}
	return b.String()
}

// sameJSON reports whether two JSON texts hold the same value: the
// database may give back a JSON column with other spacing or key order
// than it was written with.
func sameJSON(a, b string) bool {
	if a == b {
		return true
	}
	var x, y any
	if json.Unmarshal([]byte(a), &x) != nil || json.Unmarshal([]byte(b), &y) != nil {
		return false
	}
	ja, _ := json.Marshal(x)
	jb, _ := json.Marshal(y)
	return string(ja) == string(jb)
}

// searchSeparated reports whether text holds the separator the search
// column joins a compound field's strings with.
func searchSeparated(text string) bool {
	return strings.Contains(text, searchindex.Separator)
}

// sameData is true when the data column holds the same JSON as a bound
// string read from it, so a write guarded by it does nothing when the
// entry was saved since it was read.
func (d sqlDialect) sameData() string {
	data := d.q("data")
	switch {
	case d.postgres():
		return data + " = cast(? as jsonb)"
	case d.Dialect == db.MySQL:
		return data + " = cast(? as json)"
	case d.Dialect == db.MariaDB:
		return "cast(" + data + " as binary) = cast(? as binary)"
	}
	return data + " = ?"
}

// currentSearch checks both projections, including a deliberate NULL for
// an oversized document that must continue to use the Go evaluator.
func currentSearch(old, oldWords *string, search string, words any) bool {
	return old != nil && sameJSON(*old, search) &&
		((oldWords == nil && words == nil) || (oldWords != nil && *oldWords == words))
}

// updateSearch checks every input to the two projections. A concurrent
// change to just a slug or status must not restore an older word index.
func updateSearch(ctx context.Context, d sqlDialect, e *content.Entry, data, search string, words any) (bool, error) {
	res, err := db.Exec(ctx, "update "+d.q(Table)+" set "+d.q("search")+" = ?, "+d.q("search_words")+" = ? where "+d.q("id")+" = ? and "+d.sameData()+
		" and "+d.q("collection")+" = ? and "+d.q("slug")+" = ? and "+d.q("status")+" = ? and coalesce("+d.q("origin")+", '') = ?",
		search, words, e.ID, data, e.Collection, e.Slug, string(e.Status), e.Origin)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// refreshSearch brings the projections up to date on an unchanged save,
// without touching the entry's timestamps.
func (r *Entries) refreshSearch(ctx context.Context, d sqlDialect, e *content.Entry, data, search string, words any) error {
	type stored struct {
		Search *string `db:"search"`
		Words  *string `db:"search_words"`
	}
	rows, err := db.Select[stored](reading(ctx), "select "+d.q("search")+", "+d.q("search_words")+" from "+d.q(Table)+" where "+d.q("id")+" = ?", e.ID)
	if err != nil || len(rows) == 0 || currentSearch(rows[0].Search, rows[0].Words, search, words) {
		return err
	}
	_, err = updateSearch(ctx, d, e, data, search, words)
	return err
}
