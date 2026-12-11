package skriveri

import (
	"cmp"
	"context"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"

	"github.com/caskstack/skriveri/content"
)

// These functions turn forms, submissions, and connectors into the JSON
// shapes of the "Forms" section of docs/control-panel-contract.md.

// maxCellLength is the most characters one table cell of the submissions
// page holds; longer values are cut and end with an ellipsis.
const maxCellLength = 200

// formTitle returns a form's title, or its handle made readable.
func formTitle(f *content.Form) string {
	return cmp.Or(f.Title, titleize(f.Handle))
}

// formSummaryJSON returns a FormSummary: what every form page says of its
// form.
func formSummaryJSON(f *content.Form) map[string]any {
	return map[string]any{"handle": f.Handle, "title": formTitle(f), "stores": f.Stores()}
}

// formCanJSON returns what ctx may do with a form: view its submissions,
// edit them (mark as spam, make fake ones), delete them, and configure the
// form (build, connect, settings, delete).
func (c *CMS) formCanJSON(ctx context.Context, handle string) map[string]bool {
	return map[string]bool{
		"view":      c.Can(ctx, SubmissionAbility(content.ActionView, handle)),
		"edit":      c.Can(ctx, SubmissionAbility(content.ActionEdit, handle)),
		"delete":    c.Can(ctx, SubmissionAbility(content.ActionDelete, handle)),
		"configure": c.Can(ctx, FormAbility(content.ActionConfigure, handle)),
	}
}

// formsNav returns the shared prop nav.forms: the forms ctx may view.
func (c *CMS) formsNav(ctx context.Context) []map[string]any {
	nav := []map[string]any{}
	forms, err := c.Forms(ctx)
	if err != nil {
		return nav
	}
	for _, f := range forms {
		nav = append(nav, map[string]any{"handle": f.Handle, "title": formTitle(f)})
	}

	return nav
}

// formsCan returns the shared prop can.forms.
func (c *CMS) formsCan(ctx context.Context) map[string]any {
	items := map[string]any{}
	if forms, err := c.Forms(ctx); err == nil {
		for _, f := range forms {
			items[f.Handle] = c.formCanJSON(ctx, f.Handle)
		}
	}

	return map[string]any{"create": c.Can(ctx, FormAbility(content.ActionCreate, "")), "forms": items}
}

// formSubmissionCounts returns how many submitted and how many spam
// submissions a form has in the site ctx works in (or in every site), and
// when the newest submitted one arrived.
func (c *CMS) formSubmissionCounts(ctx context.Context, form string, allSites bool) (submitted, spam int, latest *time.Time, err error) {
	list, submitted, err := c.Submissions(ctx, form, SubmissionFilter{Limit: 1, AllSites: allSites})
	if err != nil {
		return 0, 0, nil, err
	}
	if len(list) > 0 {
		t := list[0].CreatedAt
		latest = &t
	}
	_, spam, err = c.Submissions(ctx, form, SubmissionFilter{Status: content.SubmissionSpam, Limit: 1, AllSites: allSites})
	if err != nil {
		return 0, 0, nil, err
	}

	return submitted, spam, latest, nil
}

// dashboardForms returns the dashboard's forms card: each form ctx may
// view, with its submitted count and when the newest arrived. It is empty
// when the forms cannot be read, so the dashboard still renders.
func (c *CMS) dashboardForms(ctx context.Context) []map[string]any {
	out := []map[string]any{}
	forms, err := c.Forms(ctx)
	if err != nil {
		return out
	}
	for _, f := range forms {
		n, _, latest, err := c.formSubmissionCounts(ctx, f.Handle, false)
		if err != nil {
			n, latest = 0, nil
		}
		out = append(out, map[string]any{"handle": f.Handle, "title": formTitle(f), "count": n, "latest": timeValue(latest)})
	}

	return out
}

// timeValue returns t as RFC 3339 in UTC, or nil.
func timeValue(t *time.Time) any {
	if t == nil || t.IsZero() {
		return nil
	}

	return t.UTC().Format(time.RFC3339)
}

// --- the definition ---

// formDefinitionJSON returns a form's fields in the YAML's JSON shape:
// {submit_label, sections}, with a top-level `fields:` shorthand written as
// one section. The conversion goes through the form's YAML, so what the
// builder reads is what the file says, nothing lost.
func formDefinitionJSON(f *content.Form) (map[string]any, error) {
	data, err := f.EncodeYAML()
	if err != nil {
		return nil, err
	}
	var file map[string]any
	if err := yaml.Unmarshal(data, &file); err != nil {
		return nil, fmt.Errorf("skriveri: reading back the definition of form %q: %w", f.Handle, err)
	}
	sections, _ := file["sections"].([]any)
	if fields, ok := file["fields"]; ok {
		sections = []any{map[string]any{"fields": fields}}
	}
	if sections == nil {
		sections = []any{}
	}

	return map[string]any{"submit_label": f.SubmitLabel, "sections": sections}, nil
}

// --- fields in the panel's shape ---

// settingsFieldsJSON returns fields in the panel's field shape (see
// blueprintJSON), for a connector's settings and the settings extensions
// add to forms. A field type the panel does not know is passed through by
// name, with its config as it is.
func settingsFieldsJSON(fields []content.Field) []map[string]any {
	return blueprintJSON(&content.Blueprint{Handle: "settings", Fields: fields}, nil)["fields"].([]map[string]any)
}

// settingsValuesJSON returns the values of settings fields as the panel
// reads them.
func settingsValuesJSON(values map[string]any, fields []content.Field) map[string]any {
	return dataJSON(content.PlainData(values), &content.Blueprint{Fields: fields})
}

// --- the field type catalogue ---

// The groups of the builder's palette, in order.
var formPaletteGroups = []string{"Layout", "Text", "Choices", "Ratings", "Contact", "Numbers and dates", "Files"}

// otherGroup holds the field types an application added.
const otherGroup = "Other"

// formTypeInfo describes a built-in form field type for people.
type formTypeInfo struct {
	label, description, group string
	// config lists the type's own settings.
	config []map[string]any
	// common lists which of the settings every input type may carry
	// (placeholder, autocomplete) the type offers; width is always offered
	// to input types.
	placeholder, autocomplete bool
	// display and config are the defaults of a new field.
	display       string
	defaultConfig map[string]any
}

// cfgField describes one setting of a field type in the panel's field
// shape. typ is one of the panel's field types or one of the builder's own
// (options, list, number).
func cfgField(handle, typ, display, instructions string, required bool, config map[string]any) map[string]any {
	if config == nil {
		config = map[string]any{}
	}

	return map[string]any{"handle": handle, "type": typ, "display": display, "instructions": instructions, "required": required, "config": config}
}

func selectOpts(pairs ...string) []map[string]string {
	out := make([]map[string]string, 0, len(pairs)/2)
	for i := 0; i+1 < len(pairs); i += 2 {
		out = append(out, map[string]string{"value": pairs[i], "label": pairs[i+1]})
	}

	return out
}

var (
	optionsSetting = cfgField("options", "options", "Options", "What the visitor chooses from, in the order shown. Each has a value (what is stored) and a label (what the visitor sees).", true, nil)
	minItems       = cfgField("min_items", "integer", "Fewest choices", "The fewest options a visitor must pick.", false, map[string]any{"min": 0})
	maxItems       = cfgField("max_items", "integer", "Most choices", "The most options a visitor may pick.", false, map[string]any{"min": 1})
)

var defaultOptions = []map[string]string{{"value": "option-1", "label": "Option 1"}, {"value": "option-2", "label": "Option 2"}}

// formTypeTable describes the built-in form field types.
var formTypeTable = map[string]formTypeInfo{
	"heading": {label: "Heading", description: "A title for a part of the form.", group: "Layout",
		config:  []map[string]any{cfgField("text", "text", "Text", "The heading's words, on one line.", false, map[string]any{"max_length": 200})},
		display: "Heading", defaultConfig: map[string]any{"text": "Heading"}},
	"paragraph": {label: "Paragraph", description: "A block of explanatory text.", group: "Layout",
		config:  []map[string]any{cfgField("text", "textarea", "Text", "The words to show.", false, nil)},
		display: "Paragraph", defaultConfig: map[string]any{"text": "Some words for the visitor."}},
	"banner": {label: "Banner", description: "A highlighted notice: information, success, or a warning.", group: "Layout",
		config: []map[string]any{
			cfgField("text", "textarea", "Text", "The notice's words.", false, nil),
			cfgField("tone", "select", "Tone", "How the notice looks.", false, map[string]any{"options": selectOpts("info", "Information", "success", "Success", "warning", "Warning")}),
		},
		display: "Banner", defaultConfig: map[string]any{"text": "A notice for the visitor.", "tone": "info"}},
	"spacer": {label: "Spacer", description: "Empty space between fields.", group: "Layout", display: "Spacer"},
	"group":  {label: "Group", description: "Fields shown together under a legend.", group: "Layout", display: "Group"},

	"text": {label: "Short answer", description: "A single line of text.", group: "Text", placeholder: true, autocomplete: true,
		config:  []map[string]any{cfgField("max_length", "integer", "Longest answer", "The most characters allowed. Without it, 10,000.", false, map[string]any{"min": 1})},
		display: "Short answer"},
	"textarea": {label: "Long answer", description: "Several lines of text.", group: "Text", placeholder: true, autocomplete: true,
		config: []map[string]any{
			cfgField("max_length", "integer", "Longest answer", "The most characters allowed. Without it, 10,000.", false, map[string]any{"min": 1}),
			cfgField("rows", "integer", "Rows", "How many lines tall the box is.", false, map[string]any{"min": 1}),
		},
		display: "Long answer"},

	"name":  {label: "Name", description: "A person's name.", group: "Contact", placeholder: true, autocomplete: true, display: "Name"},
	"email": {label: "Email", description: "An email address.", group: "Contact", placeholder: true, autocomplete: true, display: "Email"},
	"url":   {label: "Website", description: "A web address starting with http or https.", group: "Contact", placeholder: true, autocomplete: true, display: "Website"},
	"phone": {label: "Phone", description: "A phone number.", group: "Contact", placeholder: true, autocomplete: true, display: "Phone"},

	"number": {label: "Number", description: "A whole number, or a decimal one.", group: "Numbers and dates", placeholder: true, autocomplete: true,
		config: []map[string]any{
			cfgField("min", "number", "Smallest", "The lowest value allowed.", false, nil),
			cfgField("max", "number", "Largest", "The highest value allowed.", false, nil),
			cfgField("decimals", "integer", "Decimal places", "0 for whole numbers.", false, map[string]any{"min": 0, "max": 10}),
		},
		display: "Number"},
	"currency": {label: "Currency", description: "An amount of money.", group: "Numbers and dates", placeholder: true,
		config: []map[string]any{
			cfgField("currency", "text", "Currency", "An ISO 4217 code in capitals, such as USD or EUR. Default USD.", false, map[string]any{"max_length": 3}),
			cfgField("min", "number", "Smallest", "The lowest amount allowed. Default 0.", false, nil),
			cfgField("max", "number", "Largest", "The highest amount allowed.", false, nil),
		},
		display: "Amount"},
	"date": {label: "Date", description: "A calendar date.", group: "Numbers and dates",
		config: []map[string]any{
			cfgField("min", "text", "Earliest", "A date written YYYY-MM-DD, or the word today.", false, nil),
			cfgField("max", "text", "Latest", "A date written YYYY-MM-DD, or the word today.", false, nil),
		},
		display: "Date"},
	"time": {label: "Time", description: "A time of day.", group: "Numbers and dates", display: "Time"},

	"select": {label: "Dropdown", description: "Pick one option from a list.", group: "Choices", placeholder: true,
		config: []map[string]any{optionsSetting}, display: "Choose one", defaultConfig: map[string]any{"options": defaultOptions}},
	"radio": {label: "Multiple choice", description: "Pick one option; all are shown.", group: "Choices",
		config: []map[string]any{optionsSetting}, display: "Choose one", defaultConfig: map[string]any{"options": defaultOptions}},
	"checkboxes": {label: "Checkboxes", description: "Pick any number of options.", group: "Choices",
		config: []map[string]any{optionsSetting, minItems, maxItems}, display: "Choose any", defaultConfig: map[string]any{"options": defaultOptions}},
	"image_choice": {label: "Image choice", description: "Pick from options shown as pictures.", group: "Choices",
		config: []map[string]any{
			cfgField("options", "options", "Options", "What the visitor chooses from. Each has a value, a label, and an image from the assets.", true, map[string]any{"image": true}),
			cfgField("multiple", "toggle", "Allow several", "Let the visitor pick more than one.", false, nil),
		},
		display: "Choose a picture", defaultConfig: map[string]any{"options": defaultOptions}},
	"yes_no": {label: "Yes or no", description: "Two answers: yes or no.", group: "Choices", display: "Yes or no?"},
	"toggle": {label: "Toggle", description: "An on or off switch.", group: "Choices", display: "Toggle"},
	"dictionary": {label: "Dictionary", description: "Pick from a built-in list: countries, currencies, or time zones.", group: "Choices", placeholder: true,
		config:  []map[string]any{cfgField("dictionary", "select", "List", "Which list to pick from.", true, map[string]any{"options": []map[string]string{}})},
		display: "Country", defaultConfig: map[string]any{"dictionary": "countries"}},

	"scale": {label: "Opinion scale", description: "A row of numbers from low to high.", group: "Ratings",
		config: []map[string]any{
			cfgField("min", "integer", "Lowest", "The first number. Default 1.", false, nil),
			cfgField("max", "integer", "Highest", "The last number. Default 5.", false, nil),
			cfgField("min_label", "text", "Label for the lowest", "Words by the first number, such as Not likely.", false, nil),
			cfgField("max_label", "text", "Label for the highest", "Words by the last number, such as Very likely.", false, nil),
		},
		display: "How likely are you to recommend us?"},
	"rating": {label: "Star rating", description: "A rating from one star up.", group: "Ratings",
		config:  []map[string]any{cfgField("max", "integer", "Stars", "How many stars. Default 5.", false, map[string]any{"min": 2})},
		display: "Rating"},
	"ranking": {label: "Ranking", description: "Put the options in order of preference.", group: "Ratings",
		config: []map[string]any{optionsSetting}, display: "Rank these", defaultConfig: map[string]any{"options": defaultOptions}},

	"upload": {label: "File upload", description: "One or more files from the visitor's device.", group: "Files",
		config: []map[string]any{
			cfgField("max_files", "integer", "Most files", "How many files. Default 1, at most 20.", false, map[string]any{"min": 1, "max": 20}),
			cfgField("max_size", "integer", "Largest file", "The most bytes one file may have. Without it, the form's limit.", false, map[string]any{"min": 1}),
			cfgField("extensions", "list", "File types", "Allowed extensions in lower case, without dots, such as pdf or png. Without it, every type the site accepts.", false, nil),
			cfgField("store", "toggle", "Keep in assets", "Move accepted files into the assets, so they stay after the temporary copy is deleted.", false, nil),
			cfgField("folder", "text", "Assets folder", "Where kept files go. Default forms/<handle>.", false, nil),
		},
		display: "Attachment"},
}

// formTypeCatalogue describes every registered form field type for the
// builder's palette and settings panel: built-in types from the table,
// the application's own by name.
func (c *CMS) formTypeCatalogue() []map[string]any {
	names := c.forms.types.Names()
	order := map[string]int{}
	for i, g := range formPaletteGroups {
		order[g] = i
	}
	groupOf := func(name string) string {
		if info, ok := formTypeTable[name]; ok {
			return info.group
		}

		return otherGroup
	}
	slices.SortStableFunc(names, func(a, b string) int {
		ga, gb := groupOf(a), groupOf(b)
		ia, oka := order[ga]
		ib, okb := order[gb]
		if !oka {
			ia = len(order)
		}
		if !okb {
			ib = len(order)
		}
		if ia != ib {
			return ia - ib
		}

		return paletteIndex(a) - paletteIndex(b)
	})
	out := make([]map[string]any, 0, len(names))
	for _, name := range names {
		ft, _ := c.forms.types.Get(name)
		info, known := formTypeTable[name]
		entry := map[string]any{
			"name":        name,
			"label":       cmp.Or(info.label, titleize(name)),
			"description": info.description,
			"group":       groupOf(name),
			"input":       ft.Input(),
		}
		cfg := []map[string]any{}
		for _, f := range info.config {
			cfg = append(cfg, c.typeSettingJSON(f))
		}
		if ft.Input() && known {
			if info.placeholder {
				cfg = append(cfg, cfgField("placeholder", "text", "Placeholder", "Grey text shown while the field is empty.", false, map[string]any{"max_length": 200}))
			}
			if info.autocomplete {
				cfg = append(cfg, cfgField("autocomplete", "text", "Autocomplete", "What the browser may fill in, such as email or given-name (the HTML autocomplete value).", false, map[string]any{"max_length": 200}))
			}
		}
		if ft.Input() {
			cfg = append(cfg, cfgField("width", "select", "Width", "How much of the row the field takes.", false, map[string]any{"options": selectOpts("full", "Full width", "half", "Half width")}))
		}
		entry["config_fields"] = cfg
		defaults := map[string]any{"display": cmp.Or(info.display, cmp.Or(info.label, titleize(name)))}
		defaults["config"] = content.CloneData(info.defaultConfig)
		if info.defaultConfig == nil {
			defaults["config"] = map[string]any{}
		}
		entry["defaults"] = defaults
		out = append(out, entry)
	}

	return out
}

// paletteIndex returns where a built-in type comes in its group.
func paletteIndex(name string) int {
	i := slices.Index(paletteOrder, name)
	if i < 0 {
		return len(paletteOrder)
	}

	return i
}

// paletteOrder is the order of types within a group of the palette.
var paletteOrder = []string{
	"heading", "paragraph", "banner", "spacer", "group",
	"text", "textarea",
	"select", "radio", "checkboxes", "image_choice", "yes_no", "toggle", "dictionary",
	"scale", "rating", "ranking",
	"name", "email", "url", "phone",
	"number", "currency", "date", "time",
	"upload",
}

// typeSettingJSON returns a copy of a setting of a field type, filling in
// the dictionaries' names.
func (c *CMS) typeSettingJSON(f map[string]any) map[string]any {
	out := make(map[string]any, len(f))
	for k, v := range f {
		out[k] = v
	}
	if out["handle"] == "dictionary" && out["type"] == "select" {
		var opts []map[string]string
		for _, n := range content.DictionaryNames() {
			opts = append(opts, map[string]string{"value": n, "label": titleize(n)})
		}
		out["config"] = map[string]any{"options": opts}
	}

	return out
}

// conditionOperatorsJSON describes the operators of a condition's rule.
func conditionOperatorsJSON() []map[string]any {
	labels := map[string]string{
		"equals": "is", "not": "is not", "contains": "contains", "not_contains": "does not contain",
		"empty": "is empty", "not_empty": "is not empty", "greater_than": "is greater than", "less_than": "is less than", "one_of": "is one of",
	}
	var out []map[string]any
	for _, op := range content.ConditionOperators() {
		out = append(out, map[string]any{
			"value":       op,
			"label":       labels[op],
			"takes_value": op != "empty" && op != "not_empty",
			"takes_list":  op == "one_of",
		})
	}

	return out
}

// formFieldsJSON lists a form's input fields for the logic builder and the
// connector settings that mention fields: handle, label, type, whether it
// is an email field, and the options of a choice field.
func (c *CMS) formFieldsJSON(f *content.Form) []map[string]any {
	out := []map[string]any{}
	for _, ff := range f.InputFields(c.forms.types) {
		item := map[string]any{
			"handle": ff.Handle,
			"label":  cmp.Or(ff.Display, titleize(ff.Handle)),
			"type":   ff.Type,
			"email":  ff.Type == "email",
		}
		if opts := formChoiceOptions(ff.Config["options"]); len(opts) > 0 {
			item["options"] = opts
		}
		out = append(out, item)
	}

	return out
}

// formChoiceOptions reads a field's options as {value, label} objects, as
// a form accepts them: a list of values or of objects, or a map of value to
// label (sorted by value).
func formChoiceOptions(raw any) []map[string]string {
	if m, ok := raw.(map[string]any); ok {
		keys := make([]string, 0, len(m))
		for k := range m {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		out := make([]map[string]string, 0, len(keys))
		for _, k := range keys {
			label, _ := m[k].(string)
			out = append(out, map[string]string{"value": k, "label": cmp.Or(label, k)})
		}

		return out
	}
	opts := selectOptions(raw)
	if len(opts) == 0 {
		// A list of whole numbers or booleans: selectOptions reads text.
		if items, ok := raw.([]any); ok {
			for _, item := range items {
				if s := fmt.Sprint(item); s != "" {
					opts = append(opts, map[string]string{"value": s, "label": s})
				}
			}
		}
	}

	return opts
}

// --- submissions ---

// oneLine makes a value one line of at most maxCellLength characters.
func oneLine(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) > maxCellLength {
		s = strings.TrimSpace(string([]rune(s)[:maxCellLength])) + "…"
	}

	return s
}

// submissionColumns returns the columns the submissions table shows after
// "received": the form's first three input fields.
func (c *CMS) submissionColumns(f *content.Form) []content.FormField {
	fields := f.InputFields(c.forms.types)
	if len(fields) > 3 {
		fields = fields[:3]
	}

	return fields
}

// displayValue words a stored value for people with its field's type.
func (c *CMS) displayValue(ff content.FormField, v any) string {
	if v == nil {
		return ""
	}
	if ft, ok := c.forms.types.Get(ff.Type); ok {
		return ft.Display(ff.Field, v)
	}

	return plainText(v)
}

// plainText words a value of a field the form no longer has.
func plainText(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case []any:
		parts := make([]string, len(x))
		for i, item := range x {
			parts[i] = plainText(item)
		}

		return strings.Join(parts, ", ")
	case []string:
		return strings.Join(x, ", ")
	case map[string]any:
		if name, ok := x["name"].(string); ok {
			return name
		}
	}

	return fmt.Sprint(v)
}

// submissionRowJSON returns a SubmissionRow: a submission with its
// columns' display values.
func (c *CMS) submissionRowJSON(f *content.Form, cols []content.FormField, s *content.Submission) map[string]any {
	values := map[string]string{}
	for _, ff := range cols {
		values[ff.Handle] = oneLine(c.displayValue(ff, s.Data[ff.Handle]))
	}

	return map[string]any{
		"id":         s.ID,
		"created_at": s.CreatedAt.UTC().Format(time.RFC3339),
		"status":     s.Status,
		"fake":       s.Fake,
		"site":       s.Site,
		"values":     values,
	}
}

// submissionJSON returns a SubmissionDetail: the submission with its
// fields grouped by the form's sections, then what the form no longer has.
func (c *CMS) submissionJSON(ctx context.Context, f *content.Form, s *content.Submission) map[string]any {
	visible := map[string]bool{}
	for _, ff := range f.Visible(c.forms.types, s.Data) {
		visible[ff.Handle] = true
	}
	known := map[string]bool{}
	for _, ff := range f.InputFields(c.forms.types) {
		known[ff.Handle] = true
	}
	var sections []map[string]any
	for _, sec := range f.Sections {
		fields := []map[string]any{}
		var walk func(list []content.FormField)
		walk = func(list []content.FormField) {
			for _, ff := range list {
				if known[ff.Handle] && visible[ff.Handle] {
					fields = append(fields, c.submissionFieldJSON(ctx, ff, s))
				}
				walk(ff.Fields)
			}
		}
		walk(sec.Fields)
		if len(fields) == 0 {
			continue
		}
		sections = append(sections, map[string]any{"display": sec.Display, "instructions": sec.Instructions, "fields": fields})
	}
	if sections == nil {
		sections = []map[string]any{}
	}
	extra := []map[string]any{}
	for _, h := range sortedKeys(s.Data) {
		if known[h] {
			continue
		}
		extra = append(extra, map[string]any{"handle": h, "value": s.Data[h], "display": plainText(s.Data[h])})
	}

	return map[string]any{
		"id":           s.ID,
		"status":       s.Status,
		"fake":         s.Fake,
		"site":         s.Site,
		"created_at":   s.CreatedAt.UTC().Format(time.RFC3339),
		"finalized_at": timeValue(s.FinalizedAt),
		"sections":     sections,
		"unknown":      extra,
	}
}

// submissionFieldJSON returns a SubmissionField: a field with its stored
// value and its wording, and for an upload its files.
func (c *CMS) submissionFieldJSON(ctx context.Context, ff content.FormField, s *content.Submission) map[string]any {
	v := s.Data[ff.Handle]
	out := map[string]any{
		"handle":  ff.Handle,
		"label":   cmp.Or(ff.Display, titleize(ff.Handle)),
		"type":    ff.Type,
		"value":   v,
		"display": c.displayValue(ff, v),
	}
	if ff.Type == "upload" {
		files := []map[string]any{}
		if list, ok := v.([]any); ok {
			for _, item := range list {
				m, ok := item.(map[string]any)
				if !ok {
					continue
				}
				file := map[string]any{"name": m["name"], "size": m["size"], "type": m["type"], "path": nil, "url": nil, "kept": false}
				if p, _ := m["path"].(string); p != "" {
					file["path"] = p
					file["kept"] = true
					if u, err := c.AssetURL(ctx, p); err == nil {
						file["url"] = u
					}
				}
				files = append(files, file)
			}
		}
		out["files"] = files
	}

	return out
}

// exportFormatsJSON lists the export formats.
func (c *CMS) exportFormatsJSON() []map[string]any {
	out := []map[string]any{}
	for _, e := range c.FormExporters() {
		out = append(out, map[string]any{"handle": e.Handle(), "title": e.Title(), "extension": e.Extension()})
	}

	return out
}

// exportColumnsJSON lists the columns an export of a form may have.
func (c *CMS) exportColumnsJSON(f *content.Form) []map[string]any {
	out := []map[string]any{}
	for _, col := range c.ExportColumns(f) {
		out = append(out, map[string]any{"handle": col.Handle, "label": col.Label})
	}

	return out
}

// formEmbed returns the template line that puts a form on a page.
func formEmbed(handle string) string {
	return fmt.Sprintf(`{{template "skriveri::form" (skriveriForm %q)}}`, handle)
}

// formURL returns a form's page in the control panel.
func (c *CMS) formURL(handle string, parts ...string) string {
	u := c.cfg.ControlPanelPath + "/forms/" + url.PathEscape(handle)
	for _, p := range parts {
		u += "/" + p
	}

	return u
}
