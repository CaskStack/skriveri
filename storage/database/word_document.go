package database

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage/database/internal/searchindex"
)

// wordToken gives native parsers a single ASCII term per field and word.
// It keeps punctuation, stop words and minimum token lengths from making
// the supported engines disagree. The name includes :hidden for hidden text.
func wordToken(field, word string) string {
	sum := sha256.Sum256([]byte(field + "\x00" + word))
	return "w" + hex.EncodeToString(sum[:16])
}

// Bound the document well below PostgreSQL's tsvector limit. An oversized
// document is left NULL so the query evaluates all its text in Go.
const maxWordDocument = 250 << 10

func wordDocument(e *content.Entry, search string) (any, error) {
	var fields map[string]string
	if err := json.Unmarshal([]byte(search), &fields); err != nil {
		return nil, err
	}
	if fields == nil {
		fields = make(map[string]string)
	}
	fields[content.AttrID] = e.ID
	fields[content.AttrSlug] = e.Slug
	fields[content.AttrStatus] = string(e.Status)
	fields[content.AttrOrigin] = e.Origin
	var tokens []string
	for name, value := range fields {
		if strings.HasSuffix(name, searchindex.FingerprintSuffix) {
			continue
		}
		for _, word := range content.SearchWords(value) {
			if (len(tokens)+1)*34 > maxWordDocument {
				return nil, nil
			}
			tokens = append(tokens, wordToken(name, word))
		}
	}
	slices.Sort(tokens)
	return strings.Join(tokens, " "), nil
}
