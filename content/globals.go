package content

import (
	"fmt"
	"os"
	"sort"
	"time"
)

// Globals are site-wide values edited in one place, such as a site's name,
// its footer text, or its social links. A global set is defined in
// configuration, like a collection: a title and a blueprint. Its values
// are content, stored by the content driver, and validated with the
// blueprint as an entry's data is.

// KindGlobalSet is the Kind of a [ConfigError] about a global set's
// definition, and of a storage NotFoundError for a global set that is not
// defined.
const KindGlobalSet = "global set"

// GlobalSet defines a set of global values: its title and the blueprint
// its values follow.
type GlobalSet struct {
	// Handle identifies the set, such as "site". It is the file name, not
	// a YAML key.
	Handle string `yaml:"-"`
	// Title is the set's human-readable name, such as "Site settings".
	Title string `yaml:"title,omitempty"`
	// Blueprint is the handle of the blueprint the values follow. When
	// empty, the set's own handle is used, as for a collection; see
	// [GlobalSet.BlueprintHandle].
	Blueprint string `yaml:"blueprint,omitempty"`
	// Revisions turns on the history of the set's values: every change is
	// recorded as a revision, which can be compared and restored. Off
	// unless set.
	Revisions bool `yaml:"revisions,omitempty"`
	// RevisionsKeep is how many revisions are kept; older ones are pruned
	// when a new one is recorded. Nil means [DefaultRevisionsKeep], and 0
	// keeps every revision.
	RevisionsKeep *int `yaml:"revisions_keep,omitempty"`
	// Sites lists the handles of the sites the set has values for, from
	// sites.yaml. Empty means the default site only. A site's values fall
	// back, field by field, to the default site's.
	Sites []string `yaml:"sites,omitempty"`
}

// KeepRevisions returns how many revisions of the set's values are kept:
// the RevisionsKeep setting, [DefaultRevisionsKeep] when it is not set, or
// 0 for all of them.
func (g *GlobalSet) KeepRevisions() int {
	return keepRevisions(g.RevisionsKeep)
}

// BlueprintHandle returns the handle of the set's blueprint: the Blueprint
// field, or the set's handle when that is empty.
func (g *GlobalSet) BlueprintHandle() string {
	if g.Blueprint != "" {
		return g.Blueprint
	}

	return g.Handle
}

// Clone returns a copy of g.
func (g *GlobalSet) Clone() *GlobalSet {
	if g == nil {
		return nil
	}
	c := *g
	c.RevisionsKeep = cloneInt(g.RevisionsKeep)
	c.Sites = append([]string(nil), g.Sites...)

	return &c
}

// Check validates the set's definition: its handle and its blueprint's
// handle. It returns a *ConfigError with Kind [KindGlobalSet].
func (g *GlobalSet) Check() error {
	cerr := &ConfigError{Kind: KindGlobalSet, Handle: g.Handle}
	if !ValidHandle(g.Handle) {
		cerr.Problems = append(cerr.Problems, fmt.Sprintf("handle %q is invalid: %s", g.Handle, HandleRule))
	}
	if g.Blueprint != "" && !ValidHandle(g.Blueprint) {
		cerr.Problems = append(cerr.Problems, fmt.Sprintf("blueprint %q is not a valid handle: %s", g.Blueprint, HandleRule))
	}
	if g.RevisionsKeep != nil && *g.RevisionsKeep < 0 {
		cerr.Problems = append(cerr.Problems, fmt.Sprintf("revisions_keep is %d: use how many revisions to keep, such as 50, or 0 to keep them all", *g.RevisionsKeep))
	}
	cerr.Problems = append(cerr.Problems, checkSiteList(g.Sites)...)
	if len(cerr.Problems) > 0 {
		return cerr
	}

	return nil
}

// ParseGlobalSet parses a global set's definition. The handle comes from
// the caller (the file name), not the YAML. Unknown keys are an error. It
// returns a *ConfigError.
func ParseGlobalSet(handle string, data []byte) (*GlobalSet, error) {
	g := &GlobalSet{}
	if err := decodeStrict(data, g); err != nil {
		return nil, &ConfigError{Kind: KindGlobalSet, Handle: handle, Err: err}
	}
	g.Handle = handle
	if err := g.Check(); err != nil {
		return nil, err
	}

	return g, nil
}

// EncodeYAML returns the set's YAML definition, with its keys in a fixed
// order (title, blueprint, revisions, revisions_keep).
func (g *GlobalSet) EncodeYAML() ([]byte, error) {
	if err := g.Check(); err != nil {
		return nil, err
	}
	if g.Title == "" && g.Blueprint == "" && !g.Revisions && g.RevisionsKeep == nil && len(g.Sites) == 0 {
		return []byte("{}\n"), nil
	}

	return encodeYAML(g)
}

// LoadGlobalSet reads a global set's definition from a YAML file, taking
// the handle from the file name. It returns a *ConfigError naming the file.
func LoadGlobalSet(path string) (*GlobalSet, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, &ConfigError{Kind: KindGlobalSet, Handle: handleFromPath(path), File: path, Err: err}
	}
	g, err := ParseGlobalSet(handleFromPath(path), data)

	return g, withFile(err, path)
}

// SaveGlobalSet writes a global set's definition to a YAML file atomically.
func SaveGlobalSet(path string, g *GlobalSet) error {
	data, err := g.EncodeYAML()
	if err != nil {
		return withFile(err, path)
	}
	if err := WriteFileAtomic(path, data); err != nil {
		return &ConfigError{Kind: KindGlobalSet, Handle: g.Handle, File: path, Err: err}
	}

	return nil
}

// GlobalValues are the stored values of one global set in one site.
type GlobalValues struct {
	// Handle is the global set's handle.
	Handle string
	// Site is the handle of the site the values are for, or empty for the
	// default site, as [Entry.Site] is.
	Site string
	// Data holds the values, keyed by field handle, normalised as an
	// entry's data is.
	Data map[string]any
	// UpdatedAt is when the values last changed, or the zero time when
	// the set has no stored values yet.
	UpdatedAt time.Time
}

// Clone returns a deep copy of g.
func (g *GlobalValues) Clone() *GlobalValues {
	if g == nil {
		return nil
	}
	c := *g
	c.Data = CloneData(g.Data)

	return &c
}

// Check validates the values' handle and data keys (not the values: see
// [Blueprint.Validate]). Data keys must be valid field handles and not
// built-in entry attributes, as blueprint fields must. It returns a
// *ValidationError naming the global set.
func (g *GlobalValues) Check() error {
	verr := &ValidationError{Global: g.Handle}
	if !ValidHandle(g.Handle) {
		verr.add("handle", "handle", fmt.Sprintf("global set handle %q is invalid: %s", g.Handle, HandleRule))
	}
	if g.Site != "" && !ValidSiteHandle(g.Site) {
		verr.add(AttrSite, "handle", fmt.Sprintf("site handle %q is invalid: %s", g.Site, SiteHandleRule))
	}
	keys := make([]string, 0, len(g.Data))
	for k := range g.Data {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		switch {
		case IsReserved(k):
			verr.add(k, "reserved", fmt.Sprintf("%q is a built-in attribute and cannot be a global value's key", k))
		case !ValidHandle(k):
			verr.add(k, "handle", fmt.Sprintf("data key %q is not a valid field handle: %s", k, HandleRule))
		}
	}
	if len(verr.Errors) > 0 {
		return verr
	}

	return nil
}
