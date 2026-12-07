package content

import (
	"fmt"
	"slices"
	"strings"
)

// GlobalActions lists the actions a globals permission allows, in the
// order they are listed to people: view a global set's values, and edit
// them. Edit implies view.
var GlobalActions = []EntryAction{ActionView, ActionEdit}

// GlobalPermission returns the permission that allows an action on a
// global set's values: "edit site globals", or for every set, when set is
// "", "edit globals". action is [ActionView] or [ActionEdit].
func GlobalPermission(action EntryAction, set string) string {
	if set == "" {
		return string(action) + " globals"
	}

	return string(action) + " " + set + " globals"
}

// IsGlobals reports whether p is about global sets.
func (p Permission) IsGlobals() bool { return p.GlobalAction != "" }

// ValidGlobalPermissions lists the valid globals permissions for the given
// global set handles: each action for every set ("view globals", "edit
// globals"), then for each set ("view site globals").
func ValidGlobalPermissions(sets []string) []string {
	var out []string
	for _, a := range GlobalActions {
		out = append(out, GlobalPermission(a, ""))
	}
	for _, set := range sets {
		for _, a := range GlobalActions {
			out = append(out, GlobalPermission(a, set))
		}
	}

	return out
}

// globalPermissionTemplate is how error messages describe the globals
// permissions for any set.
const globalPermissionTemplate = "<view|edit> <global set> globals"

// globalPermissionHint lists the globals permissions for an error that
// knows no global sets.
func globalPermissionHint() []string {
	return append(ValidGlobalPermissions(nil), globalPermissionTemplate)
}

// parseGlobalPermission parses a globals permission from its words. ok is
// false when the words are not one; err is set when they look like one but
// name an invalid set handle.
func parseGlobalPermission(s string, words []string, name string) (p Permission, ok bool, err error) {
	if (len(words) != 2 && len(words) != 3) || words[len(words)-1] != "globals" || !slices.Contains(GlobalActions, EntryAction(words[0])) {
		return Permission{}, false, nil
	}
	p = Permission{Name: name, GlobalAction: EntryAction(words[0])}
	if len(words) == 3 {
		if !ValidHandle(words[1]) {
			return Permission{}, true, &PermissionError{Permission: s, Valid: invalidPermissionHint()}
		}
		p.Global = words[1]
	}

	return p, true, nil
}

// addGlobals adds a globals permission, and view for an edit.
func (s *PermissionSet) addGlobals(p Permission) {
	for _, a := range []EntryAction{p.GlobalAction, ActionView} {
		if s.globals[a] == nil {
			s.globals[a] = map[string]bool{}
		}
		s.globals[a][p.Global] = true
	}
}

// CanGlobals reports whether the set allows an action ([ActionView] or
// [ActionEdit]) on a global set's values.
func (s *PermissionSet) CanGlobals(action EntryAction, set string) bool {
	if s == nil {
		return false
	}
	if s.super {
		return true
	}
	sets := s.globals[action]

	return sets[""] || sets[set]
}

// allowsGlobals is [PermissionSet.Allows] for a globals permission: for one
// without a set, the action on every set.
func (s *PermissionSet) allowsGlobals(p Permission) bool {
	if p.Global == "" {
		return s.globals[p.GlobalAction][""]
	}

	return s.CanGlobals(p.GlobalAction, p.Global)
}

// CheckGlobals returns what is wrong with the role's globals permissions,
// given the handles of the global sets that exist: one message per
// permission naming a set that does not exist, listing the valid globals
// permissions. [Role.Check] reports strings that are not permissions at
// all.
func (r *Role) CheckGlobals(sets []string) []string {
	var out []string
	valid := strings.Join(ValidGlobalPermissions(sets), ", ")
	for _, s := range r.Permissions {
		p, err := ParsePermission(s)
		if err == nil && p.IsGlobals() && p.Global != "" && !slices.Contains(sets, p.Global) {
			out = append(out, fmt.Sprintf("skriveri: role %q has the permission %q, but there is no global set %q: use one of %s", r.Handle, s, p.Global, valid))
		}
	}

	return out
}
