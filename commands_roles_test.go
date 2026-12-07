package skriveri_test

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestTheRolesCommand(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	s.Command("skriveri:roles").AssertSuccessful().AssertErrorOutputContains("There are no roles yet")
	if got := decode[[]map[string]any](t, s.Command("skriveri:roles --json").AssertSuccessful()); len(got) != 0 {
		t.Fatalf("got %v", got)
	}

	writeFile(t, s.dir, "roles.yaml", testRoles)
	s.Command("skriveri:roles").AssertSuccessful().
		AssertOutputContains("editor").
		AssertOutputContains("view entries, create blog entries")
	got := decode[[]map[string]any](t, s.Command("skriveri:roles --json").AssertSuccessful())
	if len(got) != 5 || got[0]["handle"] != "admin" || got[0]["title"] != "Admin" || got[3]["handle"] != "publisher" ||
		!reflect.DeepEqual(got[0]["permissions"], []any{"super"}) || got[4]["title"] != "reader" {
		t.Fatalf("got %v", got)
	}

	// A broken file is an error that says where.
	writeFile(t, s.dir, "roles.yaml", "editor: [\n")
	s.Command("skriveri:roles --json").AssertExitCode(1).AssertOutputContains("roles.yaml")
}

func TestThePermissionsCommand(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	got := decode[[]map[string]string](t, s.Command("skriveri:permissions --json").AssertSuccessful())
	var names []string
	for _, p := range got {
		names = append(names, p["permission"])
		if p["description"] == "" {
			t.Errorf("%s has no description", p["permission"])
		}
	}
	for _, want := range []string{"super", "view entries", "edit blog entries", "publish pages entries", "manage asset folders", "view problems"} {
		if !strings.Contains(strings.Join(names, "|")+"|", want+"|") {
			t.Errorf("missing %q in %q", want, names)
		}
	}
	// super, 5 entry actions for all and for each of 2 collections, 3 term
	// actions for all taxonomies, 4 asset permissions, view problems, and
	// view and edit globals.
	if len(got) != 1+5+5*2+3+4+1+2 {
		t.Errorf("%d permissions", len(got))
	}
	s.Command("skriveri:permissions").AssertSuccessful().AssertOutputContains("edit blog entries").AssertOutputContains("implies view")
}

func TestTheMakeRoleCommand(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	path := filepath.Join(s.dir, "roles.yaml")

	s.Command(`skriveri:make:role editor --permission="view entries" --permission="edit blog entries, create blog entries"`).
		AssertSuccessful().AssertErrorOutputContains(`Created role "editor"`)
	s.Command(`skriveri:make:role admin --title=Administrators --permission=super`).AssertSuccessful()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	want := "admin:\n  title: Administrators\n  permissions:\n    - super\neditor:\n  title: Editor\n  permissions:\n    - view entries\n    - edit blog entries\n    - create blog entries\n"
	if string(data) != want {
		t.Fatalf("roles.yaml:\n%s\nwant:\n%s", data, want)
	}

	// Updating keeps what isn't given.
	got := decode[map[string]any](t, s.Command(`skriveri:make:role editor --title=Writer --json`).AssertSuccessful())
	if got["title"] != "Writer" || len(got["permissions"].([]any)) != 3 {
		t.Fatalf("got %v", got)
	}
	got = decode[map[string]any](t, s.Command(`skriveri:make:role editor --permission="View  Blog Entries" --json`).AssertSuccessful())
	if got["title"] != "Writer" || !reflect.DeepEqual(got["permissions"], []any{"view blog entries"}) {
		t.Fatalf("got %v", got)
	}

	// Mistakes say what to use, and change nothing.
	before, _ := os.ReadFile(path)
	s.Command(`skriveri:make:role editor --permission="write everything"`).AssertExitCode(2).AssertErrorOutputContains("manage asset folders")
	res := decode[map[string]map[string]any](t, s.Command(`skriveri:make:role editor --permission="edit blgo entries" --json`).AssertExitCode(1))
	if res["error"]["code"] != "invalid_config" || !strings.Contains(res["error"]["message"].(string), `no collection "blgo"`) {
		t.Fatalf("got %v", res)
	}
	s.Command(`skriveri:make:role Editor`).AssertExitCode(2)
	s.Command(`skriveri:make:role`).AssertExitCode(2)
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Fatalf("roles.yaml changed:\n%s", after)
	}
}
