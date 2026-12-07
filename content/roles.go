package content

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Role is a named set of permissions, defined in the content directory's
// roles.yaml. The application's users hold roles by handle.
type Role struct {
	// Handle identifies the role, such as "editor". It is the role's key
	// in roles.yaml.
	Handle string `yaml:"-"`
	// Title is the role's name for people, such as "Editor".
	Title string `yaml:"title,omitempty"`
	// Permissions are the role's permission strings; see
	// [ParsePermission].
	Permissions []string `yaml:"permissions"`
}

// RoleTitle returns the role's title, or its handle when it has none.
func (r *Role) RoleTitle() string {
	return cmp.Or(r.Title, r.Handle)
}

// PermissionSet returns what the role allows: its valid permissions.
// Invalid permission strings allow nothing; [Role.Check] reports them.
func (r *Role) PermissionSet() *PermissionSet {
	var perms []Permission
	for _, s := range r.Permissions {
		if p, err := ParsePermission(s); err == nil {
			perms = append(perms, p)
		}
	}

	return NewPermissionSet(perms...)
}

// Check returns what is wrong with the role's permissions, one message per
// problem: a string that is not a permission, and with collections given
// (the handles that exist), an entry permission naming a collection that
// does not exist. Each message lists the valid permissions.
func (r *Role) Check(collections []string) []string {
	return r.CheckWith(collections, nil)
}

// CheckWith is [Role.Check] that, with taxonomies given (the handles that
// exist), also reports a term permission naming a taxonomy that does not
// exist.
func (r *Role) CheckWith(collections, taxonomies []string) []string {
	var out []string
	valid := strings.Join(ValidPermissionsWith(collections, taxonomies), ", ")
	for _, s := range r.Permissions {
		p, err := ParsePermission(s)
		switch {
		case err != nil:
			out = append(out, fmt.Sprintf("skriveri: role %q has the permission %q, which is not a permission: use one of %s", r.Handle, s, valid))
		case collections != nil && p.Collection != "" && !slices.Contains(collections, p.Collection):
			out = append(out, fmt.Sprintf("skriveri: role %q has the permission %q, but there is no collection %q: use one of %s", r.Handle, s, p.Collection, valid))
		case taxonomies != nil && p.Taxonomy != "" && !slices.Contains(taxonomies, p.Taxonomy):
			out = append(out, fmt.Sprintf("skriveri: role %q has the permission %q, but there is no taxonomy %q: use one of %s", r.Handle, s, p.Taxonomy, valid))
		}
	}

	return out
}

// ParseRoles parses a roles.yaml file: a map from each role's handle to
// its title and permissions,
//
//	editor:
//	  title: Editor
//	  permissions:
//	    - view entries
//	    - edit blog entries
//
// and returns the roles sorted by handle. Unknown keys and invalid handles
// are a *ConfigError with Kind "roles"; permission strings are not checked
// here (see [Role.Check]). An empty file has no roles.
func ParseRoles(data []byte) ([]*Role, error) {
	var raw map[string]*Role
	if err := decodeStrict(data, &raw); err != nil {
		return nil, &ConfigError{Kind: "roles", Handle: "roles", Err: err}
	}
	cerr := &ConfigError{Kind: "roles", Handle: "roles"}
	roles := make([]*Role, 0, len(raw))
	for handle, r := range raw {
		if !ValidHandle(handle) {
			cerr.Problems = append(cerr.Problems, fmt.Sprintf("role handle %q is invalid: %s", handle, HandleRule))
			continue
		}
		if r == nil {
			r = &Role{}
		}
		r.Handle = handle
		roles = append(roles, r)
	}
	if len(cerr.Problems) > 0 {
		slices.Sort(cerr.Problems)
		return nil, cerr
	}
	slices.SortFunc(roles, func(a, b *Role) int { return strings.Compare(a.Handle, b.Handle) })

	return roles, nil
}

// EncodeRoles returns the roles.yaml of roles, with roles sorted by
// handle and each role's keys in a fixed order (title, permissions), so
// parsing and re-encoding a file reproduces it. Permissions keep their
// order.
func EncodeRoles(roles []*Role) ([]byte, error) {
	sorted := slices.Clone(roles)
	slices.SortFunc(sorted, func(a, b *Role) int { return strings.Compare(a.Handle, b.Handle) })
	doc := &yaml.Node{Kind: yaml.MappingNode}
	for i, r := range sorted {
		if !ValidHandle(r.Handle) {
			return nil, &ConfigError{Kind: "roles", Handle: r.Handle, Problems: []string{fmt.Sprintf("role handle %q is invalid: %s", r.Handle, HandleRule)}}
		}
		if i > 0 && sorted[i-1].Handle == r.Handle {
			return nil, &ConfigError{Kind: "roles", Handle: r.Handle, Problems: []string{fmt.Sprintf("role %q is listed twice", r.Handle)}}
		}
		perms := r.Permissions
		if perms == nil {
			perms = []string{}
		}
		var body yaml.Node
		if err := body.Encode(&Role{Title: r.Title, Permissions: perms}); err != nil {
			return nil, err
		}
		doc.Content = append(doc.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: r.Handle}, &body)
	}
	if len(sorted) == 0 {
		return []byte("{}\n"), nil
	}

	return encodeYAML(doc)
}
