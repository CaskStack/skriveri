package skriveri

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
	"github.com/caskstack/skriveri/storage/database"
)

// formProblems lists what is wrong with the forms, for [CMS.Problems]:
// a form that is invalid when the store does not report it, a connection
// whose connector is not registered or refuses its settings, a
// {{token}} or field: reference that names no field, settings extensions
// added that are invalid, connectors that need setting up, a place
// submissions cannot be written to or read from, stored submissions whose
// connections were not all dispatched, and the last connections and
// listeners that failed. Form files the store could not read are
// reported with the store's other files.
func (c *CMS) formProblems(ctx context.Context, s storage.Store) []Problem {
	forms, err := s.Forms().All(ctx)
	if err != nil {
		return []Problem{c.problem(c.cfg.ContentPath, ProblemUnreadable, err.Error())}
	}
	var out []Problem
	invalid := func(f *content.Form, msg string) {
		out = append(out, c.problem(c.formPath(f.Handle), ProblemInvalid, msg))
	}
	_, clashes := c.connectorRegistry()
	for _, msg := range clashes {
		out = append(out, Problem{Path: "forms", Kind: ProblemInvalid, Message: "skriveri: " + msg})
	}
	reported := c.problemReporter() != nil
	for _, f := range forms {
		if !reported {
			if err := f.Check(c.forms.types); err != nil {
				invalid(f, err.Error())
			}
		}
		for _, msg := range c.connectionProblems(f) {
			invalid(f, fmt.Sprintf("skriveri: form %q: %s: fix the connection, or remove it", f.Handle, msg))
		}
		for _, msg := range c.referenceProblems(f) {
			invalid(f, fmt.Sprintf("skriveri: form %q: %s", f.Handle, msg))
		}
		if _, problems := c.checkFormConfig(f); len(problems) > 0 {
			for _, msg := range problems {
				invalid(f, fmt.Sprintf("skriveri: form %q: %s", f.Handle, msg))
			}
		}
		for _, handle := range sortedKeys(f.Connections) {
			conn, ok := c.FormConnector(handle)
			if !ok || len(f.Connections[handle]) == 0 {
				continue
			}
			if st, ok := conn.(ConnectorStatus); ok {
				if ready, hint := st.Configured(); !ready {
					invalid(f, fmt.Sprintf("skriveri: form %q has connections to the connector %q, which is not set up: %s", f.Handle, handle, hint))
				}
			}
		}
	}
	out = append(out, c.submissionProblems(ctx, len(forms) > 0)...)
	out = append(out, c.undispatchedProblems(ctx, forms)...)
	out = append(out, c.uploadsProblems(ctx, forms)...)
	out = append(out, c.recordedFormFailures(ctx)...)

	return out
}

// referenceProblems finds the references in a form's connections that name
// no field: {{handle}} tokens in templates, and field:handle in address
// settings.
func (c *CMS) referenceProblems(f *content.Form) []string {
	fields := map[string]content.FormField{}
	var handles []string
	for _, ff := range f.AllFields() {
		fields[ff.Handle] = ff
		handles = append(handles, ff.Handle)
	}
	var problems []string
	check := func(where, key, ref, how string) {
		ff, ok := fields[ref]
		switch {
		case !ok:
			list := "the form has no fields"
			if len(handles) > 0 {
				list = "use one of " + strings.Join(handles, ", ")
			}
			problems = append(problems, fmt.Sprintf("%s: %s %s %q, which is not a field of the form: %s", where, key, how, ref, list))
		case !formInputType(c.forms.types, ff):
			problems = append(problems, fmt.Sprintf("%s: %s %s %q, a %s field, which takes no value: name a field that does", where, key, how, ref, ff.Type))
		}
	}
	for _, handle := range sortedKeys(f.Connections) {
		for i, connection := range f.Connections[handle] {
			where := connectionWhere(handle, i, connection)
			walkStrings(connection, "", func(key, s string) {
				if key == "id" || key == "if" || strings.HasPrefix(key, "if.") {
					return
				}
				for _, ref := range content.FormTokens(s) {
					check(where, key, ref, "mentions {{"+ref+"}}")
				}
				if ref, ok := strings.CutPrefix(s, "field:"); ok {
					check(where, key, ref, "refers to field")
				}
			})
		}
	}

	return problems
}

// formInputType reports whether a field takes a value.
func formInputType(types *content.FormFieldTypes, ff content.FormField) bool {
	t, ok := types.Get(ff.Type)

	return !ok || t.Input()
}

// walkStrings calls fn for every string in a value, with the path of keys
// that leads to it ("to", "headers.x", "to[1]" written as "to").
func walkStrings(v any, key string, fn func(key, s string)) {
	switch x := v.(type) {
	case string:
		fn(key, x)
	case map[string]any:
		for _, k := range sortedKeys(x) {
			sub := k
			if key != "" {
				sub = key + "." + k
			}
			walkStrings(x[k], sub, fn)
		}
	case []any:
		for _, item := range x {
			walkStrings(item, key, fn)
		}
	case []string:
		for _, item := range x {
			fn(key, item)
		}
	}
}

// undispatchedGrace is how old a submission that is not finalized must be
// before [CMS.Problems] reports it: SubmitForm finalizes one within the
// request that made it, so one younger may still be being dispatched.
const undispatchedGrace = 15 * time.Minute

// maxUndispatchedProblems is how many submissions that are not finalized
// [CMS.Problems] names for each form; the rest are counted.
const maxUndispatchedProblems = 20

// undispatchedProblems lists the stored, real, non-spam submissions to forms
// that store, older than [undispatchedGrace], whose connections were not all
// dispatched (they are not finalized), each with the command that dispatches
// the rest. It reads them from the submission store, so it reports them in
// any process, whatever the cache that records failures holds: a
// submission kept without dispatching because the cache did not answer is
// one. The store selects them (an Unfinalized query), so the cost does not
// grow with the finalized submissions in the database; the flat-file store
// reads only the files it has not already read as finalized.
func (c *CMS) undispatchedProblems(ctx context.Context, forms []*content.Form) []Problem {
	if len(forms) == 0 {
		return nil
	}
	repo, err := c.SubmissionStore()
	if err != nil {
		// submissionProblems reports it.
		return nil
	}
	real := false
	before := clockNow(ctx).Add(-undispatchedGrace)
	var out []Problem
	for _, f := range forms {
		if !f.Stores() {
			continue
		}
		q := storage.SubmissionQuery{Form: f.Handle, Site: content.AllSites, Status: content.SubmissionSubmitted, Fake: &real, Before: before, Unfinalized: true, Limit: maxUndispatchedProblems + 1}
		list, err := repo.List(ctx, q)
		if err != nil {
			// submissionProblems reports a store that cannot be read.
			continue
		}
		path := c.formPath(f.Handle)
		for i, sub := range list {
			if i == maxUndispatchedProblems {
				n, err := repo.Count(ctx, q)
				if err != nil {
					n = len(list)
				}
				out = append(out, c.problem(path, ProblemInvalid, fmt.Sprintf("skriveri: %d more submissions to form %q were not dispatched to all of their connections: run skriveri:submission:redeliver %s <id> for each (skriveri:submissions %s lists them; those without a finalized time are the ones)", n-maxUndispatchedProblems, f.Handle, f.Handle, f.Handle)))
				break
			}
			out = append(out, c.problem(path, ProblemInvalid, fmt.Sprintf("skriveri: submission %s to form %q, received %s, was kept without being dispatched to all of its connections: run skriveri:submission:redeliver %s %s to dispatch the rest and finalize it", sub.ID, f.Handle, sub.CreatedAt.UTC().Format(time.RFC3339), f.Handle, sub.ID)))
		}
	}

	return out
}

// submissionProblems lists what is wrong with where submissions are kept:
// a place they cannot be written to while there are forms, and
// submissions that cannot be read.
func (c *CMS) submissionProblems(ctx context.Context, hasForms bool) []Problem {
	if !hasForms && c.cfg.Submissions == nil {
		// Nothing takes submissions; report old ones only where they are
		// files that are still there.
		if c.usesDatabase() {
			return nil
		}
		if _, err := os.Stat(c.cfg.SubmissionsPath); err != nil {
			return nil
		}
	}
	repo, err := c.SubmissionStore()
	if err != nil {
		return []Problem{{Path: c.submissionsPath(), Kind: ProblemUnreadable, Message: err.Error()}}
	}
	checker, ok := repo.(storage.SubmissionChecker)
	if !ok {
		return nil
	}
	found, err := checker.CheckSubmissions(ctx)
	if err != nil {
		msg := fmt.Sprintf("skriveri: cannot read the form submissions: %v", err)
		if c.usesDatabase() {
			msg += "; run migrate to create the " + database.SubmissionsTable + " table"
		}

		return []Problem{{Path: c.submissionsPath(), Kind: ProblemUnreadable, Message: msg}}
	}
	var out []Problem
	for _, p := range found {
		switch {
		case p.Unwritable && hasForms:
			out = append(out, c.problem(p.Path, ProblemUnreadable, fmt.Sprintf("skriveri: form submissions can't be written to %s: %v; forms can't keep what visitors send: make the directory writable, or set SKRIVERI_SUBMISSIONS_PATH to one that is", c.relPath(p.Path), p.Err)))
		case !p.Unwritable:
			out = append(out, c.problem(p.Path, ProblemUnreadable, fmt.Sprintf("%v; the submission is left out of the lists: fix the file, or delete it", strings.TrimSuffix(p.Err.Error(), "."))))
		}
	}
	slices.SortStableFunc(out, func(a, b Problem) int { return strings.Compare(a.Path, b.Path) })

	return out
}
