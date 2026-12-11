package content

import (
	"fmt"
	"sort"
	"time"
)

// Status is an entry's publication status.
type Status string

const (
	// StatusDraft marks an entry that is not visible on the public site.
	StatusDraft Status = "draft"
	// StatusPublished marks an entry that is visible on the public site.
	StatusPublished Status = "published"
)

// Valid reports whether s is one of the known statuses.
func (s Status) Valid() bool {
	return s == StatusDraft || s == StatusPublished
}

// Built-in entry attributes. They can be used in queries and orderings
// alongside data fields, and they cannot be used as field handles.
const (
	AttrID        = "id"
	AttrSlug      = "slug"
	AttrStatus    = "status"
	AttrDate      = "date"
	AttrCreatedAt = "created_at"
	AttrUpdatedAt = "updated_at"
	// AttrOrigin is the ID of the entry a localisation translates; see
	// [Entry.Origin].
	AttrOrigin = "origin"
)

// IsAttribute reports whether name is a built-in entry attribute that
// queries can filter and order by: id, slug, status, date, created_at,
// updated_at, or origin.
func IsAttribute(name string) bool {
	switch name {
	case AttrID, AttrSlug, AttrStatus, AttrDate, AttrCreatedAt, AttrUpdatedAt, AttrOrigin:
		return true
	}
	return false
}

// IsReserved reports whether name is reserved and cannot be a field handle:
// the built-in attributes and "collection".
func IsReserved(name string) bool {
	return IsAttribute(name) || name == "collection"
}

// Entry is one piece of content in a collection.
type Entry struct {
	// ID is the entry's ULID. It is empty until the entry is first saved.
	ID string
	// Collection is the handle of the collection the entry belongs to.
	Collection string
	// Site is the site the entry belongs to: empty for the default site,
	// the only one unless an extension partitions content by site, and
	// otherwise the site's handle. Storage keeps the default site as
	// empty, so the default site's handle can change without moving any
	// entry. See [EntryQuery.Site].
	Site string
	// Origin is the ID of the entry this one translates, or empty for an
	// entry that is no translation: an original. Every localisation of a
	// piece of content has the original's ID here, and the original has
	// none. Uniqueness of a slug is per collection and site.
	Origin string
	// Slug identifies the entry within its collection and in URLs.
	Slug string
	// Status is draft or published. Storage treats an empty status as
	// published.
	Status Status
	// Date is the entry's publication date. It may be zero.
	Date time.Time
	// Data holds the entry's field values, keyed by field handle.
	Data map[string]any
	// CreatedAt is when the entry was first saved.
	CreatedAt time.Time
	// UpdatedAt is when the entry last changed.
	UpdatedAt time.Time
}

// Clone returns a deep copy of e, including its data maps and lists.
func (e *Entry) Clone() *Entry {
	if e == nil {
		return nil
	}
	c := *e
	c.Data = CloneData(e.Data)
	return &c
}

// Value returns the value of a built-in attribute or data field, and
// whether it is present. A zero date or timestamp, an empty ID, and a nil
// data value all count as missing.
func (e *Entry) Value(field string) (any, bool) {
	switch field {
	case AttrID:
		return e.ID, e.ID != ""
	case AttrSlug:
		return e.Slug, e.Slug != ""
	case AttrStatus:
		if e.Status == "" {
			return string(StatusPublished), true
		}
		return string(e.Status), true
	case AttrDate:
		return e.Date, !e.Date.IsZero()
	case AttrCreatedAt:
		return e.CreatedAt, !e.CreatedAt.IsZero()
	case AttrUpdatedAt:
		return e.UpdatedAt, !e.UpdatedAt.IsZero()
	case AttrOrigin:
		return e.Origin, e.Origin != ""
	}
	v, ok := e.Data[field]
	if !ok || v == nil {
		return nil, false
	}
	return v, true
}

// Check validates the entry's own attributes (not its field values; see
// [Blueprint.Validate]): the collection handle, the site handle and origin
// when set, the slug, the status, the ID when one is set, and the data
// keys. It returns a *ValidationError.
func (e *Entry) Check() error {
	verr := &ValidationError{Collection: e.Collection, Entry: e.Slug}
	if e.ID != "" {
		verr.Entry = e.ID
	}
	if !ValidHandle(e.Collection) {
		verr.add(AttrCollection, "handle", fmt.Sprintf("collection handle %q is invalid: %s", e.Collection, HandleRule))
	}
	if e.Site != "" && !ValidSiteHandle(e.Site) {
		verr.add(AttrSite, "handle", fmt.Sprintf("site handle %q is invalid: %s", e.Site, SiteHandleRule))
	}
	if e.Origin != "" && !ValidID(e.Origin) {
		verr.add(AttrOrigin, "id", fmt.Sprintf("origin %q is invalid: use the 26-character ID of the entry this one translates, or leave it empty for an original", e.Origin))
	} else if e.Origin != "" && e.Origin == e.ID {
		verr.add(AttrOrigin, "origin", fmt.Sprintf("entry %s cannot be a translation of itself: leave origin empty for an original", e.ID))
	}
	if !ValidSlug(e.Slug) {
		verr.add(AttrSlug, "slug", fmt.Sprintf("slug %q is invalid: %s", e.Slug, SlugRule))
	}
	if e.Status != "" && !e.Status.Valid() {
		verr.add(AttrStatus, "status", fmt.Sprintf("status %q is invalid: use %q or %q", e.Status, StatusDraft, StatusPublished))
	}
	if e.ID != "" && !ValidID(e.ID) {
		verr.add(AttrID, "id", fmt.Sprintf("id %q is invalid: use a 26-character upper-case ULID such as %q, or leave it empty to have one assigned", e.ID, "01HZY3N7Q8V9W0X1Y2Z3A4B5C6"))
	}
	keys := make([]string, 0, len(e.Data))
	for k := range e.Data {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		switch {
		case IsReserved(k):
			verr.add(k, "reserved", fmt.Sprintf("%q is a built-in attribute and cannot be a data field; set it on the entry itself", k))
		case !ValidHandle(k):
			verr.add(k, "handle", fmt.Sprintf("data key %q is not a valid field handle: %s", k, HandleRule))
		}
	}
	if len(verr.Errors) > 0 {
		return verr
	}
	return nil
}

// AttrCollection names the entry's collection in validation errors.
const AttrCollection = "collection"

// AttrSite names the entry's site in validation errors. It is not a query
// attribute: queries choose a site with [EntryQuery.Site].
const AttrSite = "site"

// CloneData returns a deep copy of a data map: nested maps and slices
// (map[string]any, []any, []map[string]any, []string, []int64) are copied
// at every depth, so a compound value shares nothing with the original;
// other values are copied by assignment.
func CloneData(data map[string]any) map[string]any {
	if data == nil {
		return nil
	}
	out := make(map[string]any, len(data))
	for k, v := range data {
		out[k] = cloneValue(v)
	}
	return out
}

func cloneValue(v any) any {
	switch x := v.(type) {
	case map[string]any:
		return CloneData(x)
	case []any:
		if x == nil {
			return x
		}
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = cloneValue(item)
		}
		return out
	case []string:
		if x == nil {
			return x
		}
		return append([]string{}, x...)
	case []int64:
		if x == nil {
			return x
		}
		return append([]int64{}, x...)
	case []map[string]any:
		if x == nil {
			return x
		}
		out := make([]map[string]any, len(x))
		for i, item := range x {
			out[i] = CloneData(item)
		}
		return out
	}
	return v
}
