package content

import (
	"fmt"
	"slices"
	"strings"
)

// Permissions are what a role allows: a closed list of strings such as
// "edit blog entries" or "upload assets". Entry permissions name one
// collection, or every collection when they leave it out ("edit entries").
// See [ParsePermission] for the list.

// The permissions that are not about one collection's entries.
const (
	// PermSuper allows everything.
	PermSuper = "super"
	// PermViewProblems allows seeing what is wrong with the content: the
	// dashboard's problems, and the content_problems tool.
	PermViewProblems = "view problems"
	// PermViewAssets allows listing assets and looking them up.
	PermViewAssets = "view assets"
	// PermUploadAssets allows uploading assets. It implies PermViewAssets.
	PermUploadAssets = "upload assets"
	// PermDeleteAssets allows deleting assets. It implies PermViewAssets.
	PermDeleteAssets = "delete assets"
	// PermManageAssetFolders allows creating and deleting asset folders,
	// and uploading into a folder that does not exist yet. It implies
	// PermViewAssets.
	PermManageAssetFolders = "manage asset folders"
)

// EntryAction is what an entry permission allows.
type EntryAction string

// The entry actions.
const (
	// ActionView allows reading a collection and its entries.
	ActionView EntryAction = "view"
	// ActionCreate allows creating draft entries.
	ActionCreate EntryAction = "create"
	// ActionEdit allows changing draft entries.
	ActionEdit EntryAction = "edit"
	// ActionDelete allows deleting entries.
	ActionDelete EntryAction = "delete"
	// ActionPublish allows publishing and unpublishing entries, and
	// changing entries that are published. Creating or changing an entry
	// needs create or edit as well.
	ActionPublish EntryAction = "publish"
)

// EntryActions lists the entry actions in the order they are listed to
// people.
var EntryActions = []EntryAction{ActionView, ActionCreate, ActionEdit, ActionDelete, ActionPublish}

// AssetPermissions lists the asset permissions in the order they are
// listed to people.
var AssetPermissions = []string{PermViewAssets, PermUploadAssets, PermDeleteAssets, PermManageAssetFolders}

// EntryPermission returns the permission that allows an action on the
// entries of a collection: "edit blog entries", or for every collection,
// when collection is "", "edit entries".
func EntryPermission(action EntryAction, collection string) string {
	if collection == "" {
		return string(action) + " entries"
	}

	return string(action) + " " + collection + " entries"
}

// TermAction is what a term permission allows on a taxonomy's terms.
type TermAction string

// The term actions.
const (
	// TermView allows reading a taxonomy and its terms.
	TermView TermAction = "view"
	// TermEdit allows creating and changing terms' data, and renaming
	// and merging terms, which changes the entries that use them.
	TermEdit TermAction = "edit"
	// TermDelete allows deleting terms' data, and removing terms from
	// the entries that use them.
	TermDelete TermAction = "delete"
)

// TermActions lists the term actions in the order they are listed to
// people.
var TermActions = []TermAction{TermView, TermEdit, TermDelete}

// TermPermission returns the permission that allows an action on the terms
// of a taxonomy: "edit tags terms", or for every taxonomy, when taxonomy
// is "", "edit terms".
func TermPermission(action TermAction, taxonomy string) string {
	if taxonomy == "" {
		return string(action) + " terms"
	}

	return string(action) + " " + taxonomy + " terms"
}

// Permission is a parsed permission string.
type Permission struct {
	// Name is the permission as written, with its words separated by
	// single spaces and in lowercase, such as "edit blog entries".
	Name string
	// Action is the entry action of an entry permission, and "" for any
	// other.
	Action EntryAction
	// Collection is the collection an entry permission names, or "" for
	// one about every collection, or any other permission.
	Collection string
	// TermAction is the term action of a term permission, and "" for any
	// other.
	TermAction TermAction
	// Taxonomy is the taxonomy a term permission names, or "" for one
	// about every taxonomy, or any other permission.
	Taxonomy string
	// GlobalAction is the action of a globals permission (view or edit),
	// and "" for any other; see [GlobalPermission].
	GlobalAction EntryAction
	// Global is the global set a globals permission names, or "" for one
	// about every set, or any other permission.
	Global string
	// Site is the site an "access <site> site" permission names, and ""
	// for any other; see [SitePermission].
	Site string
}

// IsEntry reports whether p is about entries.
func (p Permission) IsEntry() bool { return p.Action != "" }

// IsTerm reports whether p is about a taxonomy's terms.
func (p Permission) IsTerm() bool { return p.TermAction != "" }

// PermissionError reports a permission string that is not a permission.
type PermissionError struct {
	// Permission is the string as given.
	Permission string
	// Valid lists the valid permissions, as [ValidPermissions] does for the
	// collections the caller knows of.
	Valid []string
}

// Error implements error.
func (e *PermissionError) Error() string {
	return fmt.Sprintf("skriveri: %q is not a permission: use one of %s", e.Permission, strings.Join(e.Valid, ", "))
}

// ValidPermissions lists every valid permission string for the given
// collection handles: super; each entry action for every collection
// ("view entries") and for each collection ("view blog entries"); each
// term action for every taxonomy ("view terms"); the asset permissions;
// and "view problems". [ValidPermissionsWith] lists those for each
// taxonomy too.
func ValidPermissions(collections []string) []string {
	return ValidPermissionsWith(collections, nil)
}

// ValidPermissionsWith is [ValidPermissions] with the term permissions of
// each of the given taxonomy handles ("edit tags terms") as well.
func ValidPermissionsWith(collections, taxonomies []string) []string {
	out := []string{PermSuper}
	for _, a := range EntryActions {
		out = append(out, EntryPermission(a, ""))
	}
	for _, col := range collections {
		for _, a := range EntryActions {
			out = append(out, EntryPermission(a, col))
		}
	}
	for _, a := range TermActions {
		out = append(out, TermPermission(a, ""))
	}
	for _, tax := range taxonomies {
		for _, a := range TermActions {
			out = append(out, TermPermission(a, tax))
		}
	}
	out = append(out, AssetPermissions...)

	return append(out, PermViewProblems)
}

// permissionTemplate is how ValidPermissions describes the entry
// permissions for any collection, in error messages.
const permissionTemplate = "<view|create|edit|delete|publish> <collection> entries"

// termPermissionTemplate is how ValidPermissions describes the term
// permissions for any taxonomy, in error messages.
const termPermissionTemplate = "<view|edit|delete> <taxonomy> terms"

// ParsePermission parses a permission string. The permissions are:
//
//   - super: everything.
//   - view entries, create entries, edit entries, delete entries, and
//     publish entries: an action on the entries of every collection; and
//     the same with a collection's handle, such as "edit blog entries",
//     for one collection. Every action but view implies view.
//   - view terms, edit terms, and delete terms: an action on the terms of
//     every taxonomy; and the same with a taxonomy's handle, such as
//     "edit tags terms", for one taxonomy. Edit and delete imply view.
//   - view assets, upload assets, delete assets, and manage asset
//     folders. Every one but view implies view.
//   - view problems: what is wrong with the content.
//   - view globals and edit globals: every global set's values; and the
//     same with a set's handle, such as "edit site globals", for one set.
//     edit implies view. See [GlobalPermission].
//   - access sites: work in every site; and "access <site> site", such
//     as "access no site", for one. See [PermissionSet.CanSite].
//
// Case and runs of spaces do not matter. A permission string that is none
// of these is a *PermissionError. ParsePermission does not check that a
// collection exists.
func ParsePermission(s string) (Permission, error) {
	words := strings.Fields(strings.ToLower(s))
	name := strings.Join(words, " ")
	p := Permission{Name: name}
	switch name {
	case PermSuper, PermViewProblems, PermViewAssets, PermUploadAssets, PermDeleteAssets, PermManageAssetFolders:
		return p, nil
	}
	if (len(words) == 2 || len(words) == 3) && words[len(words)-1] == "entries" && slices.Contains(EntryActions, EntryAction(words[0])) {
		p.Action = EntryAction(words[0])
		if len(words) == 3 {
			if !ValidHandle(words[1]) {
				return Permission{}, &PermissionError{Permission: s, Valid: invalidPermissionHint()}
			}
			p.Collection = words[1]
		}
		return p, nil
	}
	if (len(words) == 2 || len(words) == 3) && words[len(words)-1] == "terms" && slices.Contains(TermActions, TermAction(words[0])) {
		p.TermAction = TermAction(words[0])
		if len(words) == 3 {
			if !ValidHandle(words[1]) {
				return Permission{}, &PermissionError{Permission: s, Valid: invalidPermissionHint()}
			}
			p.Taxonomy = words[1]
		}
		return p, nil
	}
	if gp, ok, err := parseGlobalPermission(s, words, name); ok {
		return gp, err
	}
	if sp, ok, err := parseSitePermission(s, words, name); ok {
		return sp, err
	}

	return Permission{}, &PermissionError{Permission: s, Valid: invalidPermissionHint()}
}

// invalidPermissionHint lists the permissions for an error that knows no
// collections.
func invalidPermissionHint() []string {
	out := ValidPermissions(nil)
	out = slices.Insert(out, 1+len(EntryActions)+len(TermActions), termPermissionTemplate)
	out = slices.Insert(out, 1+len(EntryActions), permissionTemplate)

	return append(out, globalPermissionHint()...)
}

// PermissionSet is what a set of permissions allows, with implications
// applied: an entry action other than view allows view of the same
// collections, and an asset permission other than view allows view
// assets. The zero value allows nothing.
type PermissionSet struct {
	super bool
	// entries maps an action to the collections it is allowed on, with ""
	// for every collection.
	entries map[EntryAction]map[string]bool
	// terms maps a term action to the taxonomies it is allowed on, with
	// "" for every taxonomy.
	terms    map[TermAction]map[string]bool
	assets   map[string]bool
	problems bool
	// globals maps a globals action to the sets it is allowed on, with ""
	// for every set.
	globals map[EntryAction]map[string]bool
	// sites holds the sites allowed, with "" for every site.
	sites map[string]bool
}

// NewPermissionSet returns what the permissions allow together.
func NewPermissionSet(perms ...Permission) *PermissionSet {
	s := &PermissionSet{entries: map[EntryAction]map[string]bool{}, terms: map[TermAction]map[string]bool{}, assets: map[string]bool{}, globals: map[EntryAction]map[string]bool{}}
	for _, p := range perms {
		s.add(p)
	}

	return s
}

func (s *PermissionSet) add(p Permission) {
	switch {
	case p.Name == PermSuper:
		s.super = true
	case p.Name == PermViewProblems:
		s.problems = true
	case p.IsEntry():
		for _, a := range []EntryAction{p.Action, ActionView} {
			if s.entries[a] == nil {
				s.entries[a] = map[string]bool{}
			}
			s.entries[a][p.Collection] = true
		}
	case p.IsTerm():
		for _, a := range []TermAction{p.TermAction, TermView} {
			if s.terms[a] == nil {
				s.terms[a] = map[string]bool{}
			}
			s.terms[a][p.Taxonomy] = true
		}
	case slices.Contains(AssetPermissions, p.Name):
		s.assets[p.Name] = true
		s.assets[PermViewAssets] = true
	case p.IsGlobals():
		s.addGlobals(p)
	case p.IsSite():
		s.addSite(p)
	}
}

// Super reports whether the set allows everything.
func (s *PermissionSet) Super() bool { return s != nil && s.super }

// CanEntries reports whether the set allows an action on a collection's
// entries.
func (s *PermissionSet) CanEntries(action EntryAction, collection string) bool {
	if s == nil {
		return false
	}
	if s.super {
		return true
	}
	cols := s.entries[action]

	return cols[""] || cols[collection]
}

// CanTerms reports whether the set allows an action on a taxonomy's
// terms.
func (s *PermissionSet) CanTerms(action TermAction, taxonomy string) bool {
	if s == nil {
		return false
	}
	if s.super {
		return true
	}
	taxes := s.terms[action]

	return taxes[""] || taxes[taxonomy]
}

// CanAssets reports whether the set allows an asset permission, such as
// [PermUploadAssets].
func (s *PermissionSet) CanAssets(permission string) bool {
	return s != nil && (s.super || s.assets[permission])
}

// CanViewProblems reports whether the set allows [PermViewProblems].
func (s *PermissionSet) CanViewProblems() bool {
	return s != nil && (s.super || s.problems)
}

// Allows reports whether the set allows a parsed permission: everything
// it allows, for an entry permission without a collection on every
// collection.
func (s *PermissionSet) Allows(p Permission) bool {
	switch {
	case s == nil:
		return false
	case s.super:
		return true
	case p.Name == PermSuper:
		return false
	case p.Name == PermViewProblems:
		return s.problems
	case p.IsEntry() && p.Collection == "":
		return s.entries[p.Action][""]
	case p.IsEntry():
		return s.CanEntries(p.Action, p.Collection)
	case p.IsTerm() && p.Taxonomy == "":
		return s.terms[p.TermAction][""]
	case p.IsTerm():
		return s.CanTerms(p.TermAction, p.Taxonomy)
	case p.IsGlobals():
		return s.allowsGlobals(p)
	case p.IsSite():
		return s.sites[""] || (p.Site != "" && s.sites[p.Site])
	}

	return s.assets[p.Name]
}

// CodeForbidden is the code of a [ForbiddenError], in the MCP tools' and
// the control panel's JSON errors.
const CodeForbidden = "forbidden"

// ForbiddenError reports a call the actor it was made for may not make:
// the permission it needs, and what it tried to do.
type ForbiddenError struct {
	// Permission is the narrowest permission that would allow the call,
	// such as "edit blog entries" or "upload assets".
	Permission string
	// Collection is the collection the call was about, or "".
	Collection string
	// Taxonomy is the taxonomy the call was about, or "".
	Taxonomy string
	// Site is the site the call was about, for a missing site permission,
	// or "".
	Site string
	// Action is what the call tried to do, such as "edit", "publish",
	// "view", "upload", or "create collections".
	Action string
}

// Code returns [CodeForbidden].
func (e *ForbiddenError) Code() string { return CodeForbidden }

// Message says which permission is missing, without the "skriveri:"
// prefix: `you need the "edit blog entries" permission`.
func (e *ForbiddenError) Message() string {
	return fmt.Sprintf("you need the %q permission", e.Permission)
}

// Error implements error.
func (e *ForbiddenError) Error() string {
	return "skriveri: forbidden: " + e.Message()
}
