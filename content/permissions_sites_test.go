package content_test

import (
	"reflect"
	"testing"

	"github.com/caskstack/skriveri/content"
)

func TestSitePermissions(t *testing.T) {
	p, err := content.ParsePermission("Access  NO site")
	if err != nil || p.Name != "access no site" || p.Site != "no" || !p.IsSite() || p.IsEntry() {
		t.Errorf("ParsePermission(access no site) = %+v, %v", p, err)
	}
	if p, err := content.ParsePermission("access sites"); err != nil || !p.IsSite() || p.Site != "" {
		t.Errorf("ParsePermission(access sites) = %+v, %v", p, err)
	}
	for _, bad := range []string{"access Bad! site", "access values site", "access no sites"} {
		if _, err := content.ParsePermission(bad); err == nil {
			t.Errorf("ParsePermission(%q) accepted it", bad)
		}
	}

	// No site permission: the default site only.
	none := parse(t, "view entries")
	if !none.CanSite("en", "en") || none.CanSite("no", "en") {
		t.Error("a set without site permissions does not mean the default site only")
	}
	one := parse(t, "access no site")
	if one.CanSite("en", "en") || !one.CanSite("no", "en") {
		t.Error("access no site")
	}
	every := parse(t, "access sites")
	if !every.CanSite("en", "en") || !every.CanSite("sv", "en") {
		t.Error("access sites")
	}
	if !parse(t, "super").CanSite("no", "en") {
		t.Error("super")
	}
	if !every.Allows(mustPermission(t, "access no site")) || one.Allows(mustPermission(t, "access sites")) || !one.Allows(mustPermission(t, "access no site")) {
		t.Error("Allows disagrees with CanSite")
	}

	if got := content.ValidSitePermissions([]string{"en", "no"}); !reflect.DeepEqual(got, []string{"access sites", "access en site", "access no site"}) {
		t.Errorf("ValidSitePermissions = %v", got)
	}
	r := &content.Role{Handle: "r", Permissions: []string{"access no site", "access sv site", "access sites"}}
	if got := r.CheckSites([]string{"en", "no"}); len(got) != 1 {
		t.Errorf("CheckSites = %v, want sv only", got)
	}
}

func mustPermission(t *testing.T, s string) content.Permission {
	t.Helper()
	p, err := content.ParsePermission(s)
	if err != nil {
		t.Fatal(err)
	}

	return p
}
