package skriveri

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/mcp"
	"github.com/caskstack/skriveri/storage"
)

// The forms part of mcp.FormService, which the MCP server's list_forms,
// get_form, list_form_field_types, save_form, delete_form,
// list_submissions, get_submission, mark_submission, and delete_submission
// tools call.

// mcpService implements mcp.FormService.
var _ mcp.FormService = mcpService{}

// FormHandles lists the handles of the forms the actor in ctx may view.
func (s mcpService) FormHandles(ctx context.Context) ([]string, error) {
	forms, err := s.Forms(ctx)
	if err != nil {
		return nil, err
	}
	handles := make([]string, len(forms))
	for i, f := range forms {
		handles[i] = f.Handle
	}

	return handles, nil
}

// FormsJSON lists the forms the actor in ctx may view, with their counts.
func (s mcpService) FormsJSON(ctx context.Context) ([]map[string]any, error) {
	forms, err := s.Forms(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]map[string]any, len(forms))
	for i, f := range forms {
		counts, err := s.formCounts(ctx, f.Handle)
		if err != nil {
			return nil, err
		}
		out[i] = map[string]any{
			"handle":      f.Handle,
			"title":       formTitle(f),
			"stores":      f.Stores(),
			"fields":      len(f.InputFields(s.forms.types)),
			"submissions": counts,
			"submit":      s.formSubmitJSON(f.Handle),
		}
	}

	return out, nil
}

// formTitle is a form's title, or one made from its handle.
func formTitle(f *content.Form) string {
	if f.Title != "" {
		return f.Title
	}

	return titleize(f.Handle)
}

// formCounts counts a form's submitted and spam submissions in the site
// ctx works in, and says when the latest submitted one arrived.
func (s mcpService) formCounts(ctx context.Context, handle string) (map[string]any, error) {
	list, submitted, err := s.Submissions(ctx, handle, SubmissionFilter{Limit: 1})
	if err != nil {
		return nil, err
	}
	_, spam, err := s.Submissions(ctx, handle, SubmissionFilter{Status: content.SubmissionSpam, Limit: 1})
	if err != nil {
		return nil, err
	}
	counts := map[string]any{"submitted": submitted, "spam": spam, "latest_at": nil}
	if len(list) > 0 {
		counts["latest_at"] = list[0].CreatedAt.UTC().Format(time.RFC3339)
	}

	return counts, nil
}

// formSubmitJSON says where a form takes submissions on the public site.
func (s mcpService) formSubmitJSON(handle string) map[string]any {
	base := "/" + strings.Trim(strings.TrimSpace(s.cfg.FormsPath), "/")
	if base == "/" {
		base = DefaultFormsPath
	}

	return map[string]any{
		"method":  "POST",
		"path":    base + "/" + handle,
		"enabled": s.cfg.FormsEnabled,
		"body":    "URL-encoded, multipart (for uploads), or JSON, with the fields by handle",
	}
}

// FormJSON returns a form: its definition, the JSON Schema of a
// submission's data, how many submissions it has, and where it takes
// them.
func (s mcpService) FormJSON(ctx context.Context, handle string) (map[string]any, error) {
	f, err := s.Form(ctx, handle)
	if err != nil {
		return nil, err
	}
	def, complete, err := s.CMS.formDefinitionFor(ctx, f)
	if err != nil {
		return nil, err
	}
	schema, err := s.FormSchema(ctx, handle)
	if err != nil {
		return nil, err
	}
	counts, err := s.formCounts(ctx, handle)
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"handle":     f.Handle,
		"title":      formTitle(f),
		"stores":     f.Stores(),
		"definition": def,
		// definition_complete is false when the actor may not configure the
		// form, so the definition leaves out connections and config: an
		// agent must not pass it back to save_form as the whole definition.
		"definition_complete": complete,
		"schema":              schema,
		"submissions":         counts,
		"submit":              s.formSubmitJSON(f.Handle),
		// version is what save_form takes as if_version.
		"version": storage.FormVersion(f),
	}, nil
}

// formDefinitionFor returns a form's definition as [formDefinitionJSON]
// does, for what ctx may see, and whether it is the whole definition. An
// actor who may view a form's submissions but not configure it (the panel's
// settings page needs the configure ability) gets the definition without
// its connections (webhook addresses can carry secrets, and email
// addresses are private) and its config; complete is then false. Every
// route that shows a definition to an actor goes through here.
func (c *CMS) formDefinitionFor(ctx context.Context, f *content.Form) (def map[string]any, complete bool, err error) {
	def, err = formDefinitionJSON(f)
	if err != nil {
		return nil, false, err
	}
	if c.Can(ctx, FormAbility(content.ActionConfigure, f.Handle)) {
		return def, true, nil
	}
	delete(def, "connections")
	delete(def, "config")

	return def, false, nil
}

// formDefinitionJSON returns a form's definition in the shape of its YAML
// file, as JSON: what EncodeYAML writes, read back as plain maps and lists,
// so that saving it again with save_form gives the same file.
func formDefinitionJSON(f *content.Form) (map[string]any, error) {
	data, err := f.EncodeYAML()
	if err != nil {
		return nil, err
	}
	var def map[string]any
	if err := yaml.Unmarshal(data, &def); err != nil {
		return nil, fmt.Errorf("skriveri: form %q cannot be shown as JSON: %w", f.Handle, err)
	}
	if def == nil {
		def = map[string]any{}
	}

	return jsonSafe(def).(map[string]any), nil
}

// jsonSafe turns what the YAML decoder returns into what encoding/json
// writes the way a person expects: maps with text keys, and timestamps as
// RFC 3339 text.
func jsonSafe(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, item := range x {
			out[k] = jsonSafe(item)
		}
		return out
	case map[any]any:
		out := make(map[string]any, len(x))
		for k, item := range x {
			out[fmt.Sprint(k)] = jsonSafe(item)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = jsonSafe(item)
		}
		return out
	case time.Time:
		return x.UTC().Format(time.RFC3339)
	}

	return v
}

// FormFieldTypesJSON lists the form field types: for each its name,
// whether it takes input, what it stores, the schema of its value, and the
// config keys it takes.
func (s mcpService) FormFieldTypesJSON() []map[string]any {
	types := s.forms.types
	names := types.Names()
	out := make([]map[string]any, 0, len(names))
	for _, name := range names {
		t, _ := types.Get(name)
		e := map[string]any{"name": name, "input": t.Input()}
		if t.Input() {
			e["stores"] = describeFormValue(t)
			_, schema := describeFormType(t)
			if schema != nil {
				e["value_schema"] = schema
			}
		} else {
			e["stores"] = "nothing: it is part of the layout, and has no value, no validation, and no column"
		}
		keys, none, ok := probeConfigKeys(t)
		switch {
		case !ok:
			e["config"] = map[string]any{"known": false, "keys": []string{}}
		case none:
			e["config"] = map[string]any{"known": true, "keys": []string{}}
		default:
			e["config"] = map[string]any{"known": true, "keys": keys}
		}
		out = append(out, e)
	}

	return out
}

// describeFormValue says what a field type stores, recovering from a type
// that cannot say.
func describeFormValue(t content.FormFieldType) (desc string) {
	defer func() {
		if recover() != nil {
			desc = ""
		}
	}()

	return t.Describe(content.Field{Handle: "field", Type: t.Name()})
}

// --- save_form ---

// formProblem is a problem with a form's definition, and the path of the
// part of it that the problem is about.
type formProblem struct {
	path, message string
}

// SaveFormJSON checks a form's definition, given as the JSON form of its
// YAML file, and saves it unless dryRun is set. Every problem is returned
// at once, as a validation_failed error whose details list each with the
// path of the part of the definition it is about.
func (s mcpService) SaveFormJSON(ctx context.Context, handle string, def map[string]any, create, dryRun bool) (map[string]any, error) {
	if def == nil {
		def = map[string]any{}
	}
	def, _ = normalizeJSON(def).(map[string]any)
	flat := false
	if _, hasFields := def["fields"]; hasFields {
		_, hasSections := def["sections"]
		flat = !hasSections
	}
	form, problems := formFromJSON(handle, def)
	types := s.forms.types

	if !content.ValidHandle(handle) {
		// Nothing that reads the store is called with a handle that is not
		// one; the definition is still checked, for the problems that go
		// with the handle.
		if form != nil {
			if err := form.Check(types); err != nil {
				problems = append(problems, configProblems(form, flat, err)...)
			}
		}
		if len(problems) == 0 {
			problems = append(problems, formProblem{"handle", fmt.Sprintf("handle %q is invalid: %s", handle, content.HandleRule)})
		}

		return nil, formInvalid(handle, problems)
	}

	if form != nil {
		if err := s.ValidateForm(ctx, form); err != nil {
			var cerr *content.ConfigError
			if !errors.As(err, &cerr) {
				return nil, err
			}
			problems = append(problems, configProblems(form, flat, cerr)...)
		}
	}
	if len(problems) > 0 || form == nil {
		if len(problems) == 0 {
			problems = append(problems, formProblem{"", "the definition could not be read; it must be an object shaped like the YAML file (list_form_field_types returns its JSON Schema as definition_schema)"})
		}

		return nil, formInvalid(handle, problems)
	}

	_, err := s.findForm(ctx, handle)
	exists := err == nil
	switch {
	case err != nil && !errors.Is(err, storage.ErrNotFound):
		return nil, err
	case create && exists:
		return nil, formExists(handle)
	case !create && !exists:
		return nil, &storage.NotFoundError{Kind: content.KindForm, Key: handle}
	}
	if dryRun {
		return map[string]any{"valid": true, "saved": false, "dry_run": true, "form": handle, "create": create}, nil
	}
	if err := s.SaveForm(ctx, form, create); err != nil {
		var cerr *content.ConfigError
		switch {
		case errors.Is(err, ErrExists):
			return nil, formExists(handle)
		case errors.As(err, &cerr):
			return nil, formInvalid(handle, configProblems(form, flat, cerr))
		}

		return nil, err
	}
	saved, err := s.findForm(ctx, handle)
	if err != nil {
		return nil, err
	}
	out, err := formDefinitionJSON(saved)
	if err != nil {
		return nil, err
	}

	return map[string]any{"valid": true, "saved": true, "dry_run": false, "created": create, "form": handle, "definition": out, "version": storage.FormVersion(saved)}, nil
}

// formExists is the error of creating a form whose handle is taken.
func formExists(handle string) *mcp.Error {
	return &mcp.Error{
		Code:    mcp.CodeFormExists,
		Message: fmt.Sprintf("Form %q already exists. To change it, call save_form with create false (get_form shows its definition); to make a new form, choose another handle.", handle),
		Details: map[string]any{"form": handle},
	}
}

// formInvalid is the validation_failed error that lists every problem
// with a definition and the path of the part it is about.
func formInvalid(handle string, problems []formProblem) *mcp.Error {
	list := make([]map[string]any, len(problems))
	lines := make([]string, len(problems))
	for i, p := range problems {
		// field and rule match an entry's validation errors, so one loop
		// reads both; path is the same location, as it always was.
		list[i] = map[string]any{"field": p.path, "rule": "invalid", "path": p.path, "message": p.message}
		where := p.path
		if where == "" {
			where = "(the definition)"
		}
		lines[i] = where + ": " + p.message
	}
	n := len(problems)
	noun := "problems"
	if n == 1 {
		noun = "problem"
	}

	return &mcp.Error{
		Code: mcp.CodeValidationFailed,
		Message: fmt.Sprintf("The definition of form %q is invalid: %d %s. Fix each part named in errors (path says where in the definition; an empty path is the definition as a whole) and call save_form again; nothing was saved. list_form_field_types returns the field types and the JSON Schema of a definition.",
			handle, n, noun),
		Details: map[string]any{"form": handle, "errors": list},
		Lines:   lines,
	}
}

// normalizeJSON turns the json.Number values an argument decoder keeps
// into the integers and floats a YAML encoder writes as numbers.
func normalizeJSON(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, item := range x {
			out[k] = normalizeJSON(item)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = normalizeJSON(item)
		}
		return out
	case json.Number:
		if i, err := x.Int64(); err == nil {
			return i
		}
		if f, err := x.Float64(); err == nil {
			return f
		}
		return x.String()
	}

	return v
}

// formFromJSON reads a form from the JSON form of its YAML file, exactly as
// content.ParseForm reads the file: it encodes def as YAML and parses it,
// so the same keys are known, and unknown keys and values of the wrong
// type are refused the same way. When that fails, it reads the form as
// leniently as it can, so the checks that follow find the problems that
// are left too, and returns the problems of the reading itself.
func formFromJSON(handle string, def map[string]any) (*content.Form, []formProblem) {
	data, err := content.EncodeYAML(def)
	if err != nil {
		return nil, []formProblem{{"", fmt.Sprintf("the definition cannot be written as YAML: %v", err)}}
	}
	form, perr := content.ParseForm(handle, data)
	if perr == nil {
		return form, nil
	}

	// A form that cannot be parsed: read what can be read.
	var problems []formProblem
	lenient := make(map[string]any, len(def))
	for k, v := range def {
		lenient[k] = v
	}
	if fields, ok := lenient["fields"]; ok {
		if _, both := lenient["sections"]; both {
			problems = append(problems, formProblem{"fields", "fields and sections are both written: use `sections` for a form with several sections or with section text, or a top-level `fields` for a form with one plain section, not both"})
		} else {
			lenient["sections"] = []any{map[string]any{"fields": fields}}
		}
		delete(lenient, "fields")
	}
	data, err = content.EncodeYAML(lenient)
	if err != nil {
		return nil, append(problems, formProblem{"", fmt.Sprintf("the definition cannot be written as YAML: %v", err)})
	}
	lines := yamlLinePaths(data)
	_, flatFields := def["fields"]
	_, hasSections := def["sections"]
	flat := flatFields && !hasSections
	var decoded content.Form
	derr := content.DecodeStrict(data, &decoded)
	decoded.Handle = handle
	var terr *yaml.TypeError
	switch {
	case errors.As(derr, &terr):
		for _, msg := range terr.Errors {
			problems = append(problems, decodeProblem(msg, lines, flat))
		}
	case derr != nil:
		problems = append(problems, formProblem{"", derr.Error()})
	}
	if len(problems) == 0 {
		// The reading was fine and the problems are those of the checks,
		// which the caller runs and which include ParseForm's.
		return &decoded, nil
	}

	return &decoded, problems
}

// yamlLinePaths maps the lines of a YAML document to the path of the
// definition's part that starts on each, such as "sections[0].fields[1]".
func yamlLinePaths(data []byte) map[int]string {
	paths := map[int]string{}
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil || len(doc.Content) == 0 {
		return paths
	}
	var walk func(n *yaml.Node, path string)
	walk = func(n *yaml.Node, path string) {
		switch n.Kind {
		case yaml.MappingNode:
			for i := 0; i+1 < len(n.Content); i += 2 {
				key, val := n.Content[i], n.Content[i+1]
				p := key.Value
				if path != "" {
					p = path + "." + key.Value
				}
				paths[key.Line] = p
				walk(val, p)
			}
		case yaml.SequenceNode:
			for i, item := range n.Content {
				p := path + "[" + strconv.Itoa(i) + "]"
				if _, set := paths[item.Line]; !set {
					paths[item.Line] = p
				}
				walk(item, p)
			}
		}
	}
	walk(doc.Content[0], "")

	return paths
}

var (
	yamlLinePattern    = regexp.MustCompile(`^line (\d+): (.*)$`)
	yamlUnknownPattern = regexp.MustCompile(`^field (\S+) not found in type content\.(\w+)$`)
	yamlTypePattern    = regexp.MustCompile("^cannot unmarshal !!(\\w+) `(.*)` into (.+)$")
	yamlTypeKindOnly   = regexp.MustCompile(`^cannot unmarshal !!(\w+) into (.+)$`)
)

// decodeProblem words a YAML decoding error as a problem with a path.
func decodeProblem(msg string, lines map[int]string, flat bool) formProblem {
	path := ""
	if m := yamlLinePattern.FindStringSubmatch(msg); m != nil {
		n, _ := strconv.Atoi(m[1])
		path = lines[n]
		msg = m[2]
	}
	if flat {
		path = strings.Replace(path, "sections[0].fields", "fields", 1)
	}
	if m := yamlUnknownPattern.FindStringSubmatch(msg); m != nil {
		key := strings.Trim(m[1], `"`)
		text := fmt.Sprintf("unknown key %q", key)
		if keys := knownKeys(m[2]); len(keys) > 0 {
			text += ": use one of " + quoteKeys(keys)
		}
		return formProblem{path, text}
	}
	if m := yamlTypePattern.FindStringSubmatch(msg); m != nil {
		return formProblem{path, fmt.Sprintf("must be %s; got %s", goTypeWords(m[3]), gotWords(m[1], m[2]))}
	}
	if m := yamlTypeKindOnly.FindStringSubmatch(msg); m != nil {
		return formProblem{path, fmt.Sprintf("must be %s; got %s", goTypeWords(m[2]), yamlKindWords(m[1]))}
	}

	return formProblem{path, msg}
}

// gotWords describes a value the decoder refused.
func gotWords(tag, value string) string {
	return fmt.Sprintf("%s %s", yamlKindWords(tag), strconv.Quote(value))
}

// yamlKindWords words a YAML tag.
func yamlKindWords(tag string) string {
	switch tag {
	case "str":
		return "text"
	case "int", "float":
		return "a number"
	case "bool":
		return "true or false"
	case "seq":
		return "a list"
	case "map":
		return "an object"
	case "null":
		return "null"
	case "timestamp":
		return "a date"
	}

	return tag
}

// goTypeWords words the Go type a value could not be decoded into.
func goTypeWords(t string) string {
	switch {
	case t == "bool" || t == "*bool":
		return "true or false"
	case strings.HasPrefix(t, "int") || strings.HasPrefix(t, "uint") || strings.HasPrefix(t, "float"):
		return "a number"
	case t == "string" || t == "*string":
		return "text"
	case strings.HasPrefix(t, "[]"):
		return "a list"
	case strings.HasPrefix(t, "map[") || strings.HasPrefix(t, "content.") || strings.HasPrefix(t, "*content."):
		if t == "*time.Time" {
			return "a date and time, such as 2027-01-31T23:59:00Z"
		}
		return "an object"
	case strings.Contains(t, "time.Time"):
		return "a date and time, such as 2027-01-31T23:59:00Z"
	}

	return t
}

// knownKeys lists the keys a part of a form definition takes, by the name
// of the Go type the decoder reports.
func knownKeys(typeName string) []string {
	var t reflect.Type
	switch typeName {
	case "Form":
		keys := yamlKeys(reflect.TypeOf(content.Form{}))
		keys = append(keys, "fields")
		sort.Strings(keys)
		return keys
	case "FormAccess":
		t = reflect.TypeOf(content.FormAccess{})
	case "FormSection":
		t = reflect.TypeOf(content.FormSection{})
	case "FormField":
		t = reflect.TypeOf(content.FormField{})
	case "Conditions":
		t = reflect.TypeOf(content.Conditions{})
	case "ConditionRule":
		t = reflect.TypeOf(content.ConditionRule{})
	default:
		return nil
	}

	return yamlKeys(t)
}

// yamlKeys lists the YAML keys of a struct's fields, inline ones included.
func yamlKeys(t reflect.Type) []string {
	var keys []string
	for i := range t.NumField() {
		f := t.Field(i)
		tag := f.Tag.Get("yaml")
		name, opts, _ := strings.Cut(tag, ",")
		switch {
		case strings.Contains(opts, "inline"):
			keys = append(keys, yamlKeys(f.Type)...)
		case name == "-" || !f.IsExported():
		case name != "":
			keys = append(keys, name)
		}
	}

	return keys
}

// configProblems turns the problems of a *content.ConfigError (or an error
// that holds one) into problems with the paths of the parts they are
// about.
func configProblems(form *content.Form, flat bool, err error) []formProblem {
	var cerr *content.ConfigError
	if !errors.As(err, &cerr) {
		return []formProblem{{"", err.Error()}}
	}
	paths := fieldPaths(form, flat)
	var out []formProblem
	for _, msg := range cerr.Problems {
		out = append(out, formProblem{problemPath(form, paths, msg), msg})
	}
	if cerr.Err != nil && len(cerr.Problems) == 0 {
		out = append(out, formProblem{"", cerr.Err.Error()})
	}

	return out
}

// fieldPath is where a field is in a definition.
type fieldPath struct {
	handle string
	index  int
	path   string
}

// fieldPaths lists the paths of a form's fields, in the order the checks
// walk them.
func fieldPaths(form *content.Form, flat bool) []fieldPath {
	var out []fieldPath
	var walk func(fields []content.FormField, prefix string)
	walk = func(fields []content.FormField, prefix string) {
		for i, ff := range fields {
			p := fmt.Sprintf("%s[%d]", prefix, i)
			out = append(out, fieldPath{handle: ff.Handle, index: i, path: p})
			if len(ff.Fields) > 0 {
				walk(ff.Fields, p+".fields")
			}
		}
	}
	for i, sec := range form.Sections {
		prefix := fmt.Sprintf("sections[%d].fields", i)
		if flat && i == 0 && len(form.Sections) == 1 {
			prefix = "fields"
		}
		walk(sec.Fields, prefix)
	}

	return out
}

var (
	problemFieldRe      = regexp.MustCompile(`^field (?:"((?:[^"\\]|\\.)*)"|(\d+)): (.*)$`)
	problemSectionRe    = regexp.MustCompile(`^section (\d+): (.*)$`)
	problemConnectionRe = regexp.MustCompile(`^connection ([^\s\[]+)\[(\d+)\](?: \(id [^)]*\))?: (.*)$`)
	problemTopKeyRe     = regexp.MustCompile(`^(handle|honeypot_behavior|honeypot|retention_days|redirect|success|submit_label|title|store)\b`)
	problemAccessRe     = regexp.MustCompile(`^access: (\w+)`)
	problemConfigRe     = regexp.MustCompile(`^config: (\w[\w-]*)`)
	problemHandleRe     = regexp.MustCompile(`^(handle |the handle |"[^"]*" is reserved)`)
	problemNoValueRe    = regexp.MustCompile(`^an? \S+ field takes no value`)
)

// problemPath says which part of the definition a problem message is
// about, from how the checks word it: the path of a field, section,
// connection, or setting, such as "sections[0].fields[2].config" or
// "connections.email[0].to", or "" for the definition as a whole.
func problemPath(form *content.Form, fields []fieldPath, msg string) string {
	if m := problemFieldRe.FindStringSubmatch(msg); m != nil {
		var found *fieldPath
		switch {
		case m[2] != "":
			n, _ := strconv.Atoi(m[2])
			for i := range fields {
				if fields[i].handle == "" && fields[i].index == n-1 {
					found = &fields[i]
					break
				}
			}
		default:
			handle, _ := strconv.Unquote(`"` + m[1] + `"`)
			dup := strings.Contains(m[3], "more than once")
			for i := range fields {
				if fields[i].handle == handle {
					found = &fields[i]
					if !dup {
						break
					}
				}
			}
		}
		if found == nil {
			return ""
		}
		rest := m[3]
		switch {
		case problemHandleRe.MatchString(rest):
			return found.path + ".handle"
		case strings.HasPrefix(rest, "type") || strings.HasPrefix(rest, "unknown type"):
			return found.path + ".type"
		case problemNoValueRe.MatchString(rest):
			return found.path + ".required"
		case strings.HasPrefix(rest, "only a group has fields"):
			return found.path + ".fields"
		case strings.HasPrefix(rest, "if:"):
			return found.path + ".if"
		}

		return found.path + ".config"
	}
	if m := problemSectionRe.FindStringSubmatch(msg); m != nil {
		n, _ := strconv.Atoi(m[1])
		p := fmt.Sprintf("sections[%d]", n-1)
		if len(form.Sections) == 1 && fieldsAreFlat(fields) {
			p = "fields"
		}
		if strings.HasPrefix(m[2], "if:") {
			p += ".if"
		}
		return p
	}
	if m := problemConnectionRe.FindStringSubmatch(msg); m != nil {
		i, _ := strconv.Atoi(m[2])
		p := fmt.Sprintf("connections.%s[%d]", m[1], i)
		rest := m[3]
		if strings.HasPrefix(rest, "if:") {
			return p + ".if"
		}
		key, _, _ := strings.Cut(rest, " ")
		if slices.Contains([]string{"id", "enabled"}, key) {
			return p + "." + key
		}
		if conns := form.Connections[m[1]]; i < len(conns) {
			if _, ok := conns[i][key]; ok {
				return p + "." + key
			}
		}
		return p
	}
	if strings.HasPrefix(msg, "connections:") {
		return "connections"
	}
	if m := problemAccessRe.FindStringSubmatch(msg); m != nil {
		return "access." + m[1]
	}
	if m := problemConfigRe.FindStringSubmatch(msg); m != nil {
		return "config." + m[1]
	}
	if strings.HasPrefix(msg, "config") || strings.HasPrefix(msg, "the settings extensions add") {
		return "config"
	}
	if m := problemTopKeyRe.FindStringSubmatch(msg); m != nil {
		return m[1]
	}

	return ""
}

// fieldsAreFlat reports whether the field paths are those of a top-level
// fields list.
func fieldsAreFlat(fields []fieldPath) bool {
	return len(fields) > 0 && strings.HasPrefix(fields[0].path, "fields[")
}

// --- delete_form ---

// DeleteFormJSON deletes a form, and its submissions when withSubmissions
// is set.
func (s mcpService) DeleteFormJSON(ctx context.Context, handle string, withSubmissions bool) (map[string]any, error) {
	if err := s.DeleteForm(ctx, handle, withSubmissions); err != nil {
		return nil, err
	}

	return map[string]any{"deleted": handle, "with_submissions": withSubmissions}, nil
}

// --- submissions ---

// SubmissionsJSON lists a page of a form's submissions, newest first.
// status is "submitted" or "spam", and "" means submitted. Each carries its
// values under data.
func (s mcpService) SubmissionsJSON(ctx context.Context, form, status string, limit, offset int) (map[string]any, error) {
	list, total, err := s.Submissions(ctx, form, SubmissionFilter{Status: status, Limit: limit, Offset: offset})
	if err != nil {
		return nil, err
	}
	out := make([]map[string]any, len(list))
	for i, sub := range list {
		out[i] = mcpSubmissionJSON(sub)
	}
	if status == "" {
		status = content.SubmissionSubmitted
	}

	return map[string]any{"form": form, "status": status, "submissions": out, "total": total, "limit": limit, "offset": offset}, nil
}

// SubmissionJSON returns one submission, with its values under data.
func (s mcpService) SubmissionJSON(ctx context.Context, form, id string) (map[string]any, error) {
	sub, err := s.Submission(ctx, form, id)
	if err != nil {
		return nil, err
	}

	return mcpSubmissionJSON(sub), nil
}

// MarkSubmissionJSON marks a submission as spam, or as not spam, and
// returns it without its values.
func (s mcpService) MarkSubmissionJSON(ctx context.Context, form, id string, spam bool) (map[string]any, error) {
	sub, err := s.MarkSubmission(ctx, form, id, spam)
	if err != nil {
		return nil, err
	}
	out := mcpSubmissionJSON(sub)
	delete(out, "data")

	return out, nil
}

// RedeliverSubmissionJSON dispatches a stored submission's connections
// again and returns it without its values.
func (s mcpService) RedeliverSubmissionJSON(ctx context.Context, form, id string) (map[string]any, error) {
	sub, err := s.RedeliverSubmission(ctx, form, id)
	if err != nil {
		return nil, err
	}
	out := mcpSubmissionJSON(sub)
	delete(out, "data")

	return out, nil
}

// DeleteSubmissionJSON deletes a submission.
func (s mcpService) DeleteSubmissionJSON(ctx context.Context, form, id string) error {
	return s.DeleteSubmission(ctx, form, id)
}

// mcpSubmissionJSON presents a submission: id, form, status, spam, fake,
// created_at, finalized_at, site (when it is not the default site's), and
// data, its values by field handle.
func mcpSubmissionJSON(sub *content.Submission) map[string]any {
	status := sub.Status
	if status == "" {
		status = content.SubmissionSubmitted
	}
	out := map[string]any{
		"id":           sub.ID,
		"form":         sub.Form,
		"status":       status,
		"spam":         sub.Spam(),
		"fake":         sub.Fake,
		"created_at":   sub.CreatedAt.UTC().Format(time.RFC3339),
		"finalized_at": nil,
		"data":         submissionData(sub),
	}
	if sub.FinalizedAt != nil {
		out["finalized_at"] = sub.FinalizedAt.UTC().Format(time.RFC3339)
	}
	if sub.Site != "" {
		out["site"] = sub.Site
	}

	return out
}

// submissionData returns a submission's values, never nil.
func submissionData(sub *content.Submission) map[string]any {
	if sub.Data == nil {
		return map[string]any{}
	}

	return content.CloneData(sub.Data)
}
