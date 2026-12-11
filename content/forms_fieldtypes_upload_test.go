package content_test

import (
	"reflect"
	"strings"
	"testing"
)

func file(name string, size int64, typ string) map[string]any {
	return map[string]any{"name": name, "size": size, "type": typ}
}

func TestFormUploadType(t *testing.T) {
	ft := formType(t, "upload")
	f := fieldOf("upload", nil)
	if ft.Name() != "upload" || !ft.Input() {
		t.Errorf("Name/Input")
	}
	cv := file("cv.pdf", 1200, "application/pdf")
	stored := map[string]any{"name": "cv.pdf", "size": int64(1200), "type": "application/pdf", "path": "forms/cv/cv.pdf"}
	runNormalize(t, ft, f, []normCase{
		{in: []map[string]any{cv}, want: []map[string]any{{"name": "cv.pdf", "size": int64(1200), "type": "application/pdf"}}},
		{in: []any{cv}, want: []map[string]any{{"name": "cv.pdf", "size": int64(1200), "type": "application/pdf"}}},
		{in: []any{stored}, want: []map[string]any{stored}},
		{in: []any{map[string]any{"name": "a.txt", "size": float64(3), "type": "text/plain", "path": nil}}, want: []map[string]any{{"name": "a.txt", "size": int64(3), "type": "text/plain"}}},
		{in: []any{map[string]string{"name": "a.txt", "size": "3", "type": "text/plain"}}, rule: "type"},
		{in: cv, want: []map[string]any{{"name": "cv.pdf", "size": int64(1200), "type": "application/pdf"}}}, // one file without its list
		{in: []any{}, want: []map[string]any{}},
		{in: []any{cv, cv}, rule: "max_files"},
		{in: []any{"cv.pdf"}, rule: "type"},
		{in: []any{file("", 1, "a/b")}, rule: "type"},
		{in: []any{file("../etc/passwd", 1, "a/b")}, rule: "type"},
		{in: []any{file(`a\b.pdf`, 1, "a/b")}, rule: "type"},
		{in: []any{file("a\x00.pdf", 1, "a/b")}, rule: "type"},
		{in: []any{file(strings.Repeat("a", 256), 1, "a/b")}, rule: "type"},
		{in: []any{file("a.pdf", -1, "a/b")}, rule: "type"},
		{in: []any{map[string]any{"name": "a.pdf", "size": "big", "type": "a/b"}}, rule: "type"},
		{in: []any{map[string]any{"name": "a.pdf", "size": true, "type": "a/b"}}, rule: "type"},
		{in: []any{map[string]any{"name": "a.pdf", "type": "a/b"}}, rule: "type"},
		{in: []any{map[string]any{"name": "a.pdf", "size": 1}}, rule: "type"},
		{in: []any{map[string]any{"name": "a.pdf", "size": 1, "type": ""}}, rule: "type"},
		{in: []any{map[string]any{"name": "a.pdf", "size": 1, "type": "a/b", "tmp": "/tmp/x"}}, rule: "type"},
		{in: []any{map[string]any{"name": "a.pdf", "size": 1, "type": "a/b", "path": "/etc/passwd"}}, rule: "type"},
		{in: []any{map[string]any{"name": "a.pdf", "size": 1, "type": "a/b", "path": "x/../y"}}, rule: "type"},
		{in: []any{map[string]any{"name": "a.pdf", "size": 1, "type": "a/b", "path": 5}}, rule: "type"},
		{in: "cv.pdf", rule: "type"},
		{in: nil, rule: "type"},
		{in: 5, rule: "type"},
	})
	_, err := ft.Normalize(f, []any{cv, cv})
	if fe := fieldError(t, err); fe.Params["max"] != int64(1) {
		t.Errorf("params: %v", fe.Params)
	}

	// max_files, max_size, extensions.
	rules := fieldOf("upload", map[string]any{"max_files": 3, "max_size": 2000, "extensions": []any{"pdf", "png"}})
	runNormalize(t, ft, rules, []normCase{
		{in: []any{cv, file("b.PNG", 2000, "image/png")}, want: []map[string]any{
			{"name": "cv.pdf", "size": int64(1200), "type": "application/pdf"},
			{"name": "b.PNG", "size": int64(2000), "type": "image/png"},
		}},
		{in: []any{cv, cv, cv, cv}, rule: "max_files"},
		{in: []any{file("big.pdf", 2001, "application/pdf")}, rule: "file_size"},
		{in: []any{file("run.exe", 10, "application/x-msdownload")}, rule: "file_type"},
		{in: []any{file("noext", 10, "application/pdf")}, rule: "file_type"},
		{in: []any{cv, file("run.exe", 10, "x/y")}, rule: "file_type"},
	})

	// Active content is never taken from a visitor, whatever the field says.
	anything := fieldOf("upload", map[string]any{"max_files": 3})
	for _, name := range []string{"logo.svg", "LOGO.SVG", "a.svgz", "a.html", "a.htm", "a.xhtml", "a.xml", "a.js", "a.mjs", "a.css", "a.php", "tar.gz.php"} {
		_, err := ft.Normalize(anything, []any{file(name, 10, "image/svg+xml")})
		if fe := fieldError(t, err); fe.Rule != "file_type" || !strings.Contains(fe.Message, "active content") {
			t.Errorf("%s: %v", name, err)
		}
	}
	_, err = ft.Normalize(fieldOf("upload", map[string]any{"extensions": []any{"pdf", "png"}}), []any{file("a.svg", 10, "image/svg+xml")})
	if fe := fieldError(t, err); fe.Rule != "file_type" || !strings.Contains(fe.Message, `"pdf", "png"`) {
		t.Errorf("svg with extensions: %v", err)
	}
	_, err = ft.Normalize(rules, []any{cv, file("run.exe", 10, "x/y")})
	if fe := fieldError(t, err); fe.Params["item"] != 1 || !strings.Contains(fe.Message, `"pdf", "png"`) {
		t.Errorf("file_type: %v %v", fe.Message, fe.Params)
	}

	if got := ft.Describe(f); got != "a list of the uploaded files, each with name, size, type, and optionally path, one file at most" {
		t.Errorf("Describe: %s", got)
	}
	if got := ft.Describe(rules); !strings.Contains(got, "at most 3 files") || !strings.Contains(got, "of type pdf, png") {
		t.Errorf("Describe: %s", got)
	}
	if ft.Coerce(f, []string{"cv.pdf"}) != nil || ft.Coerce(f, nil) != nil {
		t.Errorf("Coerce returns something")
	}
	if ft.Fake(f, rng(1)) != nil {
		t.Errorf("Fake returns something")
	}
	if checkFake(t, ft, f) {
		t.Errorf("Fake returned a value")
	}
	out, _ := ft.Normalize(rules, []any{cv, file("b.png", 5, "image/png")})
	if got := ft.Display(rules, out); got != "cv.pdf, b.png" {
		t.Errorf("Display: %q", got)
	}
	if got := ft.Display(rules, []any{map[string]any{"name": "x.pdf"}}); got != "x.pdf" {
		t.Errorf("Display of an untyped list: %q", got)
	}
	if ft.Display(f, nil) != "" {
		t.Errorf("Display(nil)")
	}
	s := ft.Schema(rules)
	items, _ := s["items"].(map[string]any)
	if s["type"] != "array" || s["maxItems"] != int64(3) || items["type"] != "object" || items["additionalProperties"] != false ||
		!reflect.DeepEqual(items["required"], []string{"name", "size", "type"}) {
		t.Errorf("Schema: %v", s)
	}

	checkConfigCases(t, ft, map[string]configCase{
		"none":           {nil, ""},
		"all":            {map[string]any{"max_files": 20, "max_size": 5242880, "extensions": []any{"pdf", "jpg"}, "store": true, "folder": "forms/cv"}, ""},
		"root folder":    {map[string]any{"store": true, "folder": ""}, ""},
		"zero files":     {map[string]any{"max_files": 0}, `"max_files" must be a whole number from 1 to 20`},
		"21 files":       {map[string]any{"max_files": 21}, `"max_files" must be a whole number from 1 to 20`},
		"text files":     {map[string]any{"max_files": "two"}, `"max_files" must be a whole number from 1 to 20`},
		"zero size":      {map[string]any{"max_size": 0}, `"max_size" must be a positive whole number of bytes`},
		"text size":      {map[string]any{"max_size": "5MB"}, `"max_size" must be a positive whole number of bytes`},
		"dotted ext":     {map[string]any{"extensions": []any{".pdf"}}, `write an extension in lower case without a dot`},
		"svg listed":     {map[string]any{"extensions": []any{"pdf", "svg"}}, `holds "svg", which a form never takes from visitors`},
		"html listed":    {map[string]any{"extensions": []any{"html"}}, `active content`},
		"upper ext":      {map[string]any{"extensions": []any{"PDF"}}, `write an extension in lower case without a dot`},
		"empty ext list": {map[string]any{"extensions": []any{}}, "must be a list of file extensions"},
		"text ext":       {map[string]any{"extensions": "pdf"}, "must be a list of file extensions"},
		"number ext":     {map[string]any{"extensions": []any{5}}, "must be a list of file extensions"},
		"bad store":      {map[string]any{"store": "yes"}, `"store" must be true or false`},
		"absolute":       {map[string]any{"folder": "/forms"}, `config "folder"`},
		"dotdot":         {map[string]any{"folder": "forms/../x"}, `config "folder"`},
		"hidden":         {map[string]any{"folder": ".git"}, "starts with a dot"},
		"number folder":  {map[string]any{"folder": 5}, `"folder" must be an asset folder`},
		"unknown":        {map[string]any{"accept": "image/*"}, "not used by"},
	})
}
