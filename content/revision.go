package content

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"time"
)

// Revisions are the history of an entry or a global set: an immutable
// snapshot taken on every change that a collection or global set with
// revisions turned on records, with who made it, when, and why.

// KindRevision is the Kind of a storage NotFoundError for a revision that
// does not exist.
const KindRevision = "revision"

// The kinds of subject a revision records.
const (
	// SubjectEntry is an entry of a collection.
	SubjectEntry = "entry"
	// SubjectGlobal is a global set's values.
	SubjectGlobal = "global"
)

// DefaultRevisionsKeep is how many revisions of each entry or global set
// are kept when a collection or global set does not say: older ones are
// pruned when a new one is recorded.
const DefaultRevisionsKeep = 50

// keepRevisions returns a revisions_keep setting's value.
func keepRevisions(keep *int) int {
	if keep == nil {
		return DefaultRevisionsKeep
	}

	return max(*keep, 0)
}

func cloneInt(p *int) *int {
	if p == nil {
		return nil
	}
	v := *p

	return &v
}

// RevisionAction says what a change did.
type RevisionAction string

// The actions a revision records.
const (
	// RevisionCreated is the first save of an entry, or of a global set's
	// values.
	RevisionCreated RevisionAction = "created"
	// RevisionUpdated is a change that kept the entry's status.
	RevisionUpdated RevisionAction = "updated"
	// RevisionPublished is a change that made a draft published.
	RevisionPublished RevisionAction = "published"
	// RevisionUnpublished is a change that made a published entry a draft.
	RevisionUnpublished RevisionAction = "unpublished"
	// RevisionRestored is a change that restored an earlier revision.
	RevisionRestored RevisionAction = "restored"
	// RevisionDeleted is an entry's deletion. Its snapshot is the entry as
	// it was last stored, so the entry can be restored.
	RevisionDeleted RevisionAction = "deleted"
)

// RevisionActions lists the actions, in the order above.
var RevisionActions = []RevisionAction{RevisionCreated, RevisionUpdated, RevisionPublished, RevisionUnpublished, RevisionRestored, RevisionDeleted}

// Valid reports whether a is one of the known actions.
func (a RevisionAction) Valid() bool {
	for _, known := range RevisionActions {
		if a == known {
			return true
		}
	}

	return false
}

// RevisionSubject is what a revision is a snapshot of: an entry of a
// collection, or a global set.
type RevisionSubject struct {
	// Kind is [SubjectEntry] or [SubjectGlobal].
	Kind string
	// Handle is the entry's collection, or the global set's handle.
	Handle string
	// Entry is the entry's ID; empty for a global set.
	Entry string
	// Site is the site of a global set's values: empty for the default
	// site, as [GlobalValues.Site] is. Each site's values have a history
	// of their own. It is always empty for an entry, whose ID is its own
	// in every site: the entry's site is in its snapshot
	// ([Revision.Site]).
	Site string
}

// EntrySubject returns the subject of an entry's revisions.
func EntrySubject(collection, id string) RevisionSubject {
	return RevisionSubject{Kind: SubjectEntry, Handle: collection, Entry: id}
}

// GlobalSubject returns the subject of a global set's revisions in the
// default site.
func GlobalSubject(handle string) RevisionSubject {
	return RevisionSubject{Kind: SubjectGlobal, Handle: handle}
}

// GlobalSiteSubject returns the subject of the revisions of a global set's
// values in a site: empty for the default site.
func GlobalSiteSubject(handle, site string) RevisionSubject {
	return RevisionSubject{Kind: SubjectGlobal, Handle: handle, Site: site}
}

// String names the subject, as "entry blog/01HZ...", "global site", or in
// a site other than the default "global site (site no)".
func (s RevisionSubject) String() string {
	if s.Kind == SubjectEntry {
		return fmt.Sprintf("entry %s/%s", s.Handle, s.Entry)
	}
	if s.Site != "" {
		return fmt.Sprintf("%s %s (site %s)", s.Kind, s.Handle, s.Site)
	}

	return s.Kind + " " + s.Handle
}

// Check validates the subject: a known kind, a valid handle, and for an
// entry a valid ID (and none for a global set).
func (s RevisionSubject) Check() error {
	switch s.Kind {
	case SubjectEntry:
		if !ValidID(s.Entry) {
			return fmt.Errorf("skriveri: revision subject: entry ID %q is invalid: use a 26-character upper-case ULID", s.Entry)
		}
		if s.Site != "" {
			return fmt.Errorf("skriveri: revision subject: an entry's revisions have no site in their subject, but %q was given; the site is in the snapshot", s.Site)
		}
	case SubjectGlobal:
		if s.Entry != "" {
			return fmt.Errorf("skriveri: revision subject: a global set's revisions have no entry ID, but %q was given", s.Entry)
		}
	default:
		return fmt.Errorf("skriveri: revision subject: kind %q is invalid: use %q or %q", s.Kind, SubjectEntry, SubjectGlobal)
	}
	if !ValidHandle(s.Handle) {
		return fmt.Errorf("skriveri: revision subject: handle %q is invalid: %s", s.Handle, HandleRule)
	}
	if s.Site != "" && !ValidSiteHandle(s.Site) {
		return fmt.Errorf("skriveri: revision subject: site %q is invalid: %s", s.Site, SiteHandleRule)
	}

	return nil
}

// Revision is an immutable snapshot of an entry or a global set's values,
// taken when it changed.
type Revision struct {
	// ID is the revision's ULID. Revisions sort by ID in the order they
	// were recorded.
	ID string
	// Subject is the entry or global set the revision is of.
	Subject RevisionSubject
	// Action says what the change did.
	Action RevisionAction
	// CreatedAt is when the revision was recorded, in UTC, to the second.
	CreatedAt time.Time
	// ActorID and ActorName say who made the change: the control panel's
	// user, "MCP" for the MCP server, "console" for a console command, or
	// nobody (both empty) for application code that names no one.
	ActorID   string
	ActorName string
	// Message is what the person or agent said about the change; it may
	// be empty.
	Message string

	// Site and Origin are an entry's site (empty for the default site)
	// and origin, as stored; they are empty for a global set, whose site
	// is in its subject.
	Site   string
	Origin string
	// Slug, Status, Date, and EntryCreatedAt are an entry's attributes as
	// stored; they are empty for a global set.
	Slug           string
	Status         Status
	Date           time.Time
	EntryCreatedAt time.Time
	// Data is the entry's data, or the global set's values, in plain form
	// (see [PlainData]).
	Data map[string]any
}

// Clone returns a deep copy of r.
func (r *Revision) Clone() *Revision {
	if r == nil {
		return nil
	}
	c := *r
	c.Data = CloneData(r.Data)

	return &c
}

// Check validates the revision's ID (when set), subject, action, and data
// keys, for storing it.
func (r *Revision) Check() error {
	if r.ID != "" && !ValidID(r.ID) {
		return fmt.Errorf("skriveri: revision ID %q is invalid: use a 26-character upper-case ULID, or leave it empty to have one assigned", r.ID)
	}
	if err := r.Subject.Check(); err != nil {
		return err
	}
	if !r.Action.Valid() {
		return fmt.Errorf("skriveri: revision of %s: action %q is invalid", r.Subject, r.Action)
	}
	if r.Site != "" && !ValidSiteHandle(r.Site) {
		return fmt.Errorf("skriveri: revision of %s: site %q is invalid: %s", r.Subject, r.Site, SiteHandleRule)
	}
	if r.Origin != "" && !ValidID(r.Origin) {
		return fmt.Errorf("skriveri: revision of %s: origin %q is not an entry ID", r.Subject, r.Origin)
	}
	if r.Subject.Kind == SubjectEntry && r.Status != "" && !r.Status.Valid() {
		return fmt.Errorf("skriveri: revision of %s: status %q is invalid", r.Subject, r.Status)
	}
	for k := range r.Data {
		if !ValidHandle(k) {
			return fmt.Errorf("skriveri: revision of %s: data key %q is not a valid field handle: %s", r.Subject, k, HandleRule)
		}
	}

	return nil
}

// RevisionOf returns the snapshot of an entry as stored, for a revision.
func RevisionOf(e *Entry, action RevisionAction) *Revision {
	status := e.Status
	if status == "" {
		status = StatusPublished
	}

	return &Revision{
		Subject:        EntrySubject(e.Collection, e.ID),
		Action:         action,
		Site:           e.Site,
		Origin:         e.Origin,
		Slug:           e.Slug,
		Status:         status,
		Date:           e.Date.UTC().Truncate(time.Second),
		EntryCreatedAt: e.CreatedAt.UTC().Truncate(time.Second),
		Data:           PlainData(e.Data),
	}
}

// SameSnapshot reports whether two revisions hold the same snapshot: the
// same attributes and data, whatever their IDs, actions, and authors.
func SameSnapshot(a, b *Revision) bool {
	if a == nil || b == nil {
		return a == b
	}

	return a.Site == b.Site && a.Origin == b.Origin && a.Slug == b.Slug && a.Status == b.Status && a.Date.Equal(b.Date) && SameData(a.Data, b.Data)
}

// SameData reports whether two data maps hold the same values once both
// are in plain form.
func SameData(a, b map[string]any) bool {
	pa, pb := PlainData(a), PlainData(b)
	if len(pa) != len(pb) {
		return false
	}
	for k, v := range pa {
		w, ok := pb[k]
		if !ok || !sameValue(v, w) {
			return false
		}
	}

	return true
}

func sameValue(a, b any) bool {
	switch x := a.(type) {
	case map[string]any:
		// Both are plain already: compare without converting again.
		y, ok := b.(map[string]any)
		if !ok || len(x) != len(y) {
			return false
		}
		for k, v := range x {
			w, ok := y[k]
			if !ok || !sameValue(v, w) {
				return false
			}
		}
		return true
	case []string:
		y, ok := b.([]string)
		if !ok || len(x) != len(y) {
			return false
		}
		for i := range x {
			if x[i] != y[i] {
				return false
			}
		}
		return true
	case []any:
		y, ok := b.([]any)
		if !ok || len(x) != len(y) {
			return false
		}
		for i := range x {
			if !sameValue(x[i], y[i]) {
				return false
			}
		}
		return true
	}

	return a == b
}

// PlainData returns a copy of data in plain form: the form a revision
// stores, which survives a round trip through JSON and YAML unchanged, so
// both storage drivers return the same values. Times become RFC 3339
// strings in UTC, to the second; integers become int64; floats without a
// fraction that fit become int64, other floats float64; a json.Number
// (as a set kept as stored holds one, see [KeptNumber]) becomes the int64
// or float64 it holds, as a number of another type does; lists of strings
// become []string and other lists []any, with plain items; maps become
// map[string]any; strings, booleans, and nil stay. Anything else becomes
// its fmt.Sprint text.
func PlainData(data map[string]any) map[string]any {
	if data == nil {
		return nil
	}
	out := make(map[string]any, len(data))
	for k, v := range data {
		out[k] = PlainValue(v)
	}

	return out
}

// PlainValue returns v in plain form; see [PlainData].
func PlainValue(v any) any {
	switch x := v.(type) {
	case nil, string, bool, int64:
		return x
	case time.Time:
		return x.UTC().Truncate(time.Second).Format(time.RFC3339)
	case int:
		return int64(x)
	case int8:
		return int64(x)
	case int16:
		return int64(x)
	case int32:
		return int64(x)
	case uint8:
		return int64(x)
	case uint16:
		return int64(x)
	case uint32:
		return int64(x)
	case uint:
		if uint64(x) <= math.MaxInt64 {
			return int64(x)
		}
		return float64(x)
	case uint64:
		if x <= math.MaxInt64 {
			return int64(x)
		}
		return float64(x)
	case float32:
		return plainFloat(float64(x))
	case float64:
		return plainFloat(x)
	case json.Number:
		if i, err := x.Int64(); err == nil {
			return i
		}
		if f, err := x.Float64(); err == nil && !math.IsInf(f, 0) {
			return plainFloat(f)
		}
		return x.String()
	case []string:
		return append([]string{}, x...)
	case []int64:
		out := make([]any, len(x))
		for i, n := range x {
			out[i] = n
		}
		return out
	case []any:
		strs := make([]string, 0, len(x))
		out := make([]any, len(x))
		allStrings := true
		for i, item := range x {
			out[i] = PlainValue(item)
			if s, ok := out[i].(string); ok {
				strs = append(strs, s)
			} else {
				allStrings = false
			}
		}
		if allStrings {
			return strs
		}
		return out
	case map[string]any:
		return PlainData(x)
	case []map[string]any:
		// A list of objects, such as an upload field's files.
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = PlainData(item)
		}
		return out
	case fmt.Stringer:
		return x.String()
	}

	return fmt.Sprint(v)
}

// plainFloat returns a float as int64 when it has no fraction and fits
// exactly, as JSON would read it back.
func plainFloat(f float64) any {
	if f == math.Trunc(f) && math.Abs(f) < 1<<53 {
		return int64(f)
	}

	return f
}

// SortedKeys returns a map's keys, sorted.
func SortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	return keys
}
