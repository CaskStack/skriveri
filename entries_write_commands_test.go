package skriveri_test

import (
	"testing"

	"go.laravel.com/laraveltest"
)

func TestTheEntryWriteCommands(t *testing.T) {
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := newSite(t, driver...)

		// Create: a draft with a slug derived from the title.
		got := decode[map[string]any](t, s.CommandArgs([]string{"skriveri:entry:create", "blog", "--json",
			"--data", `{"title": "Hello, World!", "views": 3}`}).AssertSuccessful())
		if got["slug"] != "hello-world" || got["status"] != "draft" || got["version"] == "" {
			t.Fatalf("create = %v", got)
		}
		id, _ := got["id"].(string)
		e, err := s.cms.Entry(s.ctx(), id)
		if err != nil || e.Data["title"] != "Hello, World!" {
			t.Fatalf("stored %v, %v", e, err)
		}

		// A bad value is a JSON error naming the field.
		res := s.CommandArgs([]string{"skriveri:entry:create", "blog", "--json", "--slug", "bad", "--data", `{"title": 5}`}).AssertExitCode(1)
		if errObj := decode[map[string]map[string]any](t, res)["error"]; errObj["code"] == nil {
			t.Fatalf("error = %v", errObj)
		}
		s.CommandArgs([]string{"skriveri:entry:create", "blog", "--json", "--data", `{"views": 1}`}).AssertExitCode(2)
		s.CommandArgs([]string{"skriveri:entry:create", "news", "--data", `{"title": "x"}`}).AssertExitCode(1)

		// Update needs a version, merges data, removes null keys.
		s.CommandArgs([]string{"skriveri:entry:update", id, "--data", `{"title": "New"}`}).AssertExitCode(2)
		upd := decode[map[string]any](t, s.CommandArgs([]string{"skriveri:entry:update", "--if-version", got["version"].(string), "blog", "hello-world",
			"--json", "--status", "published", "--data", `{"title": "New"}`, "--data", `{"views": null}`}).AssertSuccessful())
		if upd["status"] != "published" {
			t.Fatalf("update = %v", upd)
		}
		e, _ = s.cms.Entry(s.ctx(), id)
		if _, has := e.Data["views"]; has || e.Data["title"] != "New" {
			t.Fatalf("data = %v", e.Data)
		}
		s.CommandArgs([]string{"skriveri:entry:update", "--if-version", got["version"].(string), id, "--slug", "stale"}).AssertExitCode(1)
		s.CommandArgs([]string{"skriveri:entry:update", "--force", id}).AssertExitCode(2)

		// Delete.
		del := decode[map[string]map[string]any](t, s.CommandArgs([]string{"skriveri:entry:delete", "blog", "hello-world", "--json"}).AssertSuccessful())
		if del["deleted"]["id"] != id || del["deleted"]["title"] != "New" {
			t.Fatalf("delete = %v", del)
		}
		if _, err := s.cms.Entry(s.ctx(), id); err == nil {
			t.Fatal("entry still there")
		}
		s.CommandArgs([]string{"skriveri:entry:delete", id}).AssertExitCode(1)
	})
}

func TestTheEntryCommandsValidationErrorsNameTheirContext(t *testing.T) {
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := newSite(t, driver...)
		res := s.CommandArgs([]string{"skriveri:entry:create", "blog", "--json", "--slug", "bad", "--data", `{"title": 5, "views": "x"}`}).AssertExitCode(1)
		errObj := decode[map[string]map[string]any](t, res)["error"]
		if errObj["code"] != "validation_failed" {
			t.Fatalf("error = %v", errObj)
		}
		details := errObj
		// The same keys as the MCP error: an unknown one is null.
		if details["collection"] != "blog" || details["blueprint"] == nil {
			t.Fatalf("details = %v", details)
		}
		if _, ok := details["entry"]; !ok {
			t.Fatalf("details has no entry key: %v", details)
		}
		list, _ := details["errors"].([]any)
		if len(list) == 0 {
			t.Fatalf("errors = %v", details)
		}
		for _, item := range list {
			fe := item.(map[string]any)
			if fe["field"] == nil || fe["rule"] == nil || fe["message"] == nil {
				t.Errorf("error = %v", fe)
			}
		}
	})
}
