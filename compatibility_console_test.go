package skriveri_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/caskstack/skriveri"
)

// TestConsoleContract pins the --json output of every skriveri:* command: its
// exit status and the shape of what it prints (each key's path and JSON
// type; an error's code and argument too). Each command runs bare on an
// empty site, so a command that needs arguments pins its invalid_arguments
// error and one that does not pins its empty data. The success and not_found
// shapes are pinned by TestConsoleContractWithContent. Values are left out,
// so the pin holds across fixtures. A command missing from the file fails, so a new command cannot
// ship unpinned. Record with SKRIVERI_TEST_RECORD_WIRE=1 and review the diff.
func TestConsoleContract(t *testing.T) {
	s := newSite(t)
	got := map[string]consolePin{}
	for _, name := range skriveri.CommandNames(s.cms) {
		res := s.Command(name + " --json")
		pinOf(t, name, res.Code, res.Stdout, got)
	}
	compareConsolePins(t, "scripts/compat-wire/console.json", got)
}

// pinOf records the contract of one invocation in got under key: its exit
// status and the shape of its JSON output. It returns the decoded output.
func pinOf(t *testing.T, key string, code int, stdout string, got map[string]consolePin) (any, bool) {
	t.Helper()
	pin := consolePin{Exit: code}
	var out any
	if err := json.Unmarshal([]byte(stdout), &out); err != nil {
		t.Errorf("%s printed no JSON on standard output: %v\n%s", key, err, stdout)

		return nil, false
	}
	shapeOf("", out, &pin.Shape)
	slices.Sort(pin.Shape)
	pin.Shape = slices.Compact(pin.Shape)
	if obj, ok := out.(map[string]any); ok {
		if e, ok := obj["error"].(map[string]any); ok {
			pin.ErrorCode, _ = e["code"].(string)
			pin.ErrorArgument, _ = e["argument"].(string)
		}
	}
	got[key] = pin

	return out, true
}

// compareConsolePins records got in file, or compares it with what the file
// holds.
func compareConsolePins(t *testing.T, file string, got map[string]consolePin) {
	t.Helper()
	raw, err := json.MarshalIndent(got, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if os.Getenv("SKRIVERI_TEST_RECORD_WIRE") == "1" {
		if err := os.WriteFile(file, append(raw, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}

		return
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var want map[string]consolePin
	if err := json.Unmarshal(data, &want); err != nil {
		t.Fatal(err)
	}
	for name := range got {
		if _, ok := want[name]; !ok {
			t.Errorf("%s is not pinned in %s: record it with SKRIVERI_TEST_RECORD_WIRE=1 and review the diff", name, file)
		}
	}
	for name := range want {
		if _, ok := got[name]; !ok {
			t.Errorf("%s is pinned in %s but no longer run", name, file)
		}
	}
	if t.Failed() {
		return
	}
	if !bytes.Equal(raw, bytes.TrimSpace(data)) {
		for name, w := range want {
			if g := got[name]; fmt.Sprint(g) != fmt.Sprint(w) {
				t.Errorf("console contract of %s changed\nwant %+v\ngot  %+v", name, w, g)
			}
		}
	}
}

type consolePin struct {
	Exit          int      `json:"exit"`
	ErrorCode     string   `json:"error_code,omitempty"`
	ErrorArgument string   `json:"error_argument,omitempty"`
	Shape         []string `json:"shape"`
}

// shapeOf appends "path:type" for every value below v, with arrays folded
// into "[]" so the shape does not depend on how many elements there are.
func shapeOf(path string, v any, out *[]string) {
	switch x := v.(type) {
	case map[string]any:
		*out = append(*out, path+":object")
		for k, e := range x {
			shapeOf(strings.TrimPrefix(path+"."+k, "."), e, out)
		}
	case []any:
		*out = append(*out, path+":array")
		for _, e := range x {
			shapeOf(path+"[]", e, out)
		}
	case string:
		*out = append(*out, path+":string")
	case float64:
		*out = append(*out, path+":number")
	case bool:
		*out = append(*out, path+":bool")
	default:
		*out = append(*out, path+":null")
	}
}
