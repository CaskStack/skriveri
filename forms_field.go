package skriveri

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"go.laravel.com/web"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// The form field type: an entry or global set names the form its page
// shows. A form that was deleted since leaves the name dangling, which
// [CMS.Problems] reports and the public site draws as nothing (see
// [SiteEntry.Form]).

// formFields returns the form fields of a blueprint.
func formFields(bp *content.Blueprint) []content.Field {
	var out []content.Field
	for _, f := range bp.Fields {
		if f.Type == content.FormReferenceFieldType {
			out = append(out, f)
		}
	}

	return out
}

// formFieldOptions returns what a form field shows, for the edit page's
// options.forms[fieldHandle]: {choices: [{handle, title}], selected:
// {handle, title, access, configure} | null}. choices are the forms the
// user may view, limited to config.forms when the field has it, in the
// order of their titles. access of the selected form is "ok", "forbidden"
// when it exists but the user may not view it (the field then keeps the
// handle and offers no link), or "missing" when there is no such form (the
// field marks it, and saving keeps it until the user chooses another).
func (c *CMS) formFieldOptions(r *web.Request, f content.Field, selected string) (map[string]any, error) {
	all, err := c.Forms(r)
	if err != nil {
		return nil, err
	}
	allowed := content.FieldForms(f)
	choices := []map[string]any{}
	for _, form := range all {
		if len(allowed) > 0 && !slices.Contains(allowed, form.Handle) {
			continue
		}
		choices = append(choices, map[string]any{"handle": form.Handle, "title": formTitle(form)})
	}
	slices.SortStableFunc(choices, func(a, b map[string]any) int {
		return strings.Compare(strings.ToLower(a["title"].(string)), strings.ToLower(b["title"].(string)))
	})
	out := map[string]any{"choices": choices, "selected": nil}
	if selected == "" {
		return out, nil
	}
	sel := map[string]any{"handle": selected, "title": titleize(selected), "access": accessOK, "configure": false}
	form, err := c.findForm(r, selected)
	switch {
	case errors.Is(err, storage.ErrNotFound):
		sel["access"] = accessMissing
	case err != nil:
		return nil, err
	case !slices.ContainsFunc(all, func(x *content.Form) bool { return x.Handle == selected }):
		sel["access"] = accessForbidden
	default:
		sel["title"] = formTitle(form)
		sel["configure"] = c.Can(r, FormAbility(content.ActionConfigure, selected))
	}
	out["selected"] = sel

	return out, nil
}

// formFieldsOptions returns options.forms for a blueprint's form fields
// holding data.
func (c *CMS) formFieldsOptions(r *web.Request, bp *content.Blueprint, data map[string]any) (map[string]any, error) {
	out := map[string]any{}
	for _, f := range formFields(bp) {
		handle, _ := data[f.Handle].(string)
		opts, err := c.formFieldOptions(r, f, handle)
		if err != nil {
			return nil, err
		}
		out[f.Handle] = opts
	}

	return out, nil
}

// formReferenceProblems lists the entries and global sets whose form field
// names a form that does not exist, for [CMS.Problems]. Each is
// [ProblemInvalid] and says which entry or set, which field, and how to
// mend it.
func (c *CMS) formReferenceProblems(ctx context.Context, s storage.Store, cols []*content.Collection) []Problem {
	forms, err := s.Forms().All(ctx)
	if err != nil {
		return nil // Reported with the forms.
	}
	known := map[string]bool{}
	for _, f := range forms {
		known[f.Handle] = true
	}
	var out []Problem
	isForm := func(f content.Field) bool { return f.Type == content.FormReferenceFieldType }
	// dangling reports every form field of data, at any depth, that names
	// a form that does not exist. Entries are walked one by one: a scan
	// reads a page at a time, and a blueprint with no form field is not
	// read at all.
	dangling := func(path, what string, fields []content.Field, data map[string]any) {
		for _, n := range content.FindValues(c.types, fields, data, isForm) {
			if handle, _ := n.Value.(string); handle != "" && !known[handle] {
				out = append(out, c.problem(path, ProblemInvalid,
					fmt.Sprintf("skriveri: field %q of %s names the form %q, which does not exist: choose another form%s, or create the form (skriveri:make:form %s)", n.Path, what, handle, formList(forms), handle)))
			}
		}
	}
	for _, col := range cols {
		bp, err := blueprintOf(ctx, s, col)
		if err != nil {
			continue
		}
		if !hasFieldType(bp.Fields, content.FormReferenceFieldType) {
			continue
		}
		_ = scanEntries(ctx, content.NewQuery(col.Handle).WithSite(content.AllSites), s.Entries().Query, func(e *content.Entry) error {
			dangling(c.EntryPath(e), fmt.Sprintf("entry %q of collection %q", e.Slug, col.Handle), bp.Fields, e.Data)
			return nil
		})
	}
	sets, err := s.GlobalSets().All(ctx)
	if err != nil {
		return out
	}
	values, err := s.Globals().All(ctx)
	if err != nil {
		return out
	}
	for _, set := range sets {
		bp, err := s.Blueprints().Find(ctx, set.BlueprintHandle())
		if err != nil {
			continue
		}
		for _, v := range values {
			if v.Handle == set.Handle {
				dangling(c.GlobalValuesPath(set.Handle, v.Site), fmt.Sprintf("global set %q", set.Handle), bp.Fields, v.Data)
			}
		}
	}

	return out
}

// hasFieldType reports whether fields has a field of the type at any depth.
func hasFieldType(fields []content.Field, typeName string) bool {
	found := false
	_ = content.WalkFields(fields, func(n content.FieldNode) error {
		if n.Field.Type == typeName {
			found = true
		}
		return nil
	})

	return found
}

// formList returns ": the forms are a, b" for a message, or "" without forms.
func formList(forms []*content.Form) string {
	if len(forms) == 0 {
		return ""
	}
	handles := make([]string, len(forms))
	for i, f := range forms {
		handles[i] = f.Handle
	}
	slices.Sort(handles)

	return " (the forms are " + strings.Join(handles, ", ") + ")"
}

// --- the public site ---

// fieldForm returns the form a form field's value names, for a view: nil
// (so {{with}} draws nothing) when the value is empty, forms are turned
// off, or the form no longer exists. A form that no longer exists is
// logged, and reported by [CMS.Problems]; the page it was on keeps working.
func (c *CMS) fieldForm(ctx context.Context, value any) (*SiteForm, error) {
	handle, _ := value.(string)
	if handle == "" || !c.cfg.FormsEnabled {
		return nil, nil
	}
	f, err := c.siteForm(ctx, handle)
	if errors.Is(err, storage.ErrNotFound) {
		slog.WarnContext(ctx, err.Error())

		return nil, nil
	}

	return f, err
}

// Form returns the form a form field names, ready for
// {{template "skriveri::form" .}}, or nil when the field is empty, forms
// are turned off, or the form no longer exists, so {{with}} skips it:
//
//	{{with .Entry.Form "form"}}{{template "skriveri::form" .}}{{end}}
func (e *SiteEntry) Form(handle string) (*SiteForm, error) {
	return e.p.cms.fieldForm(e.p.ctx, e.entry.Data[handle])
}

// Form returns the form a form field names, as [SiteEntry.Form] does.
func (g *SiteGlobal) Form(handle string) (*SiteForm, error) {
	return g.cms.fieldForm(g.ctx, g.Data[handle])
}
