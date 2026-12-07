package content_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/caskstack/skriveri/content"
)

func parse(t *testing.T, perms ...string) *content.PermissionSet {
	t.Helper()
	var ps []content.Permission
	for _, s := range perms {
		p, err := content.ParsePermission(s)
		if err != nil {
			t.Fatalf("ParsePermission(%q): %v", s, err)
		}
		ps = append(ps, p)
	}

	return content.NewPermissionSet(ps...)
}

func TestParsePermission(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]content.Permission{
		"super":                      {Name: "super"},
		"  View   Problems ":         {Name: "view problems"},
		"view entries":               {Name: "view entries", Action: content.ActionView},
		"edit blog entries":          {Name: "edit blog entries", Action: content.ActionEdit, Collection: "blog"},
		"PUBLISH blog_posts entries": {Name: "publish blog_posts entries", Action: content.ActionPublish, Collection: "blog_posts"},
		"manage asset folders":       {Name: "manage asset folders"},
		"upload assets":              {Name: "upload assets"},
	} {
		got, err := content.ParsePermission(in)
		if err != nil || got != want {
			t.Errorf("ParsePermission(%q) = %+v, %v; want %+v", in, got, err, want)
		}
	}
	for _, in := range []string{"", "admin", "edit", "edit blog", "write blog entries", "edit Blog! entries", "edit blog news entries", "view asset", "entries"} {
		_, err := content.ParsePermission(in)
		var perr *content.PermissionError
		if !errors.As(err, &perr) {
			t.Errorf("ParsePermission(%q) = %v, want a *PermissionError", in, err)
			continue
		}
		if !strings.Contains(err.Error(), "<view|create|edit|delete|publish> <collection> entries") || !strings.Contains(err.Error(), "upload assets") {
			t.Errorf("ParsePermission(%q): the error doesn't list the permissions: %v", in, err)
		}
	}
}

func TestValidPermissions(t *testing.T) {
	t.Parallel()
	got := content.ValidPermissions([]string{"blog"})
	want := []string{
		"super", "view entries", "create entries", "edit entries", "delete entries", "publish entries",
		"view blog entries", "create blog entries", "edit blog entries", "delete blog entries", "publish blog entries",
		"view terms", "edit terms", "delete terms",
		"view assets", "upload assets", "delete assets", "manage asset folders", "view problems",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q", got)
	}
	for _, s := range got {
		if _, err := content.ParsePermission(s); err != nil {
			t.Errorf("%q doesn't parse: %v", s, err)
		}
	}
}

func TestAPermissionSetAppliesWildcardsAndImplications(t *testing.T) {
	t.Parallel()
	s := parse(t, "view entries", "edit blog entries", "publish news entries", "upload assets")

	for _, tc := range []struct {
		action     content.EntryAction
		collection string
		want       bool
	}{
		{content.ActionView, "blog", true},
		{content.ActionView, "pages", true}, // the wildcard
		{content.ActionEdit, "blog", true},
		{content.ActionEdit, "pages", false},
		{content.ActionCreate, "blog", false},
		{content.ActionPublish, "news", true},
		{content.ActionPublish, "blog", false},
		{content.ActionDelete, "blog", false},
	} {
		if got := s.CanEntries(tc.action, tc.collection); got != tc.want {
			t.Errorf("CanEntries(%s, %s) = %v, want %v", tc.action, tc.collection, got, tc.want)
		}
	}
	if !s.CanAssets(content.PermViewAssets) || !s.CanAssets(content.PermUploadAssets) || s.CanAssets(content.PermDeleteAssets) || s.CanAssets(content.PermManageAssetFolders) {
		t.Error("upload assets should allow view and upload assets only")
	}
	if s.CanViewProblems() || s.Super() {
		t.Error("the set allows problems or everything")
	}

	// Edit implies view for its collection only.
	narrow := parse(t, "delete pages entries")
	if !narrow.CanEntries(content.ActionView, "pages") || narrow.CanEntries(content.ActionView, "blog") {
		t.Error("delete pages entries should imply view pages entries only")
	}
	// A wildcard isn't implied by a collection's permission.
	p, _ := content.ParsePermission("view entries")
	if narrow.Allows(p) {
		t.Error("delete pages entries allows view entries")
	}

	super := parse(t, "super")
	if !super.Super() || !super.CanEntries(content.ActionPublish, "anything") || !super.CanAssets(content.PermManageAssetFolders) || !super.CanViewProblems() {
		t.Error("super doesn't allow everything")
	}
	var none *content.PermissionSet
	if none.CanEntries(content.ActionView, "blog") || content.NewPermissionSet().CanAssets(content.PermViewAssets) {
		t.Error("an empty set allows something")
	}
}

func TestForbiddenErrorSaysWhatIsMissing(t *testing.T) {
	t.Parallel()
	err := &content.ForbiddenError{Permission: "edit blog entries", Collection: "blog", Action: "edit"}
	if err.Error() != `skriveri: forbidden: you need the "edit blog entries" permission` || err.Code() != "forbidden" {
		t.Fatalf("got %q, %q", err.Error(), err.Code())
	}
}

const rolesYAML = `writer:
  title: Writer
  permissions:
    - view entries
    - edit blog entries
admin:
  permissions: [super]
`

func TestParseAndEncodeRoles(t *testing.T) {
	t.Parallel()
	roles, err := content.ParseRoles([]byte(rolesYAML))
	if err != nil {
		t.Fatal(err)
	}
	if len(roles) != 2 || roles[0].Handle != "admin" || roles[0].RoleTitle() != "admin" || roles[1].Title != "Writer" ||
		!reflect.DeepEqual(roles[1].Permissions, []string{"view entries", "edit blog entries"}) {
		t.Fatalf("got %+v %+v", roles[0], roles[1])
	}
	out, err := content.EncodeRoles(roles)
	if err != nil {
		t.Fatal(err)
	}
	want := "admin:\n  permissions:\n    - super\nwriter:\n  title: Writer\n  permissions:\n    - view entries\n    - edit blog entries\n"
	if string(out) != want {
		t.Fatalf("encoded:\n%s\nwant:\n%s", out, want)
	}
	again, err := content.ParseRoles(out)
	if err != nil || !reflect.DeepEqual(again, roles) {
		t.Fatalf("round trip: %v, %v", again, err)
	}
	if empty, err := content.ParseRoles(nil); err != nil || len(empty) != 0 {
		t.Fatalf("an empty file: %v, %v", empty, err)
	}

	var cerr *content.ConfigError
	if _, err := content.ParseRoles([]byte("editor:\n  titel: Editor\n")); !errors.As(err, &cerr) || cerr.Kind != "roles" {
		t.Errorf("an unknown key: %v", err)
	}
	if _, err := content.ParseRoles([]byte("Editor:\n  title: Editor\n")); !errors.As(err, &cerr) || !strings.Contains(err.Error(), `role handle "Editor" is invalid`) {
		t.Errorf("an invalid handle: %v", err)
	}
}

func TestARoleReportsBadPermissions(t *testing.T) {
	t.Parallel()
	r := &content.Role{Handle: "editor", Permissions: []string{"view entries", "edit blgo entries", "write everything", "upload assets"}}

	got := r.Check([]string{"blog", "pages"})
	if len(got) != 2 {
		t.Fatalf("got %q", got)
	}
	if !strings.Contains(got[0], `"edit blgo entries", but there is no collection "blgo"`) || !strings.Contains(got[0], "edit blog entries") {
		t.Errorf("unknown collection: %s", got[0])
	}
	if !strings.Contains(got[1], `"write everything", which is not a permission`) || !strings.Contains(got[1], "view problems") {
		t.Errorf("unknown permission: %s", got[1])
	}
	// Without the collections, only the strings are checked.
	if got := r.Check(nil); len(got) != 1 {
		t.Errorf("got %q", got)
	}
	// Invalid permissions allow nothing; valid ones still apply.
	set := r.PermissionSet()
	if !set.CanEntries(content.ActionView, "blog") || set.CanEntries(content.ActionEdit, "blog") || !set.CanAssets(content.PermUploadAssets) {
		t.Error("the role's valid permissions don't apply")
	}
}
