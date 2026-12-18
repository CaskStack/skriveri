package flatfile

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// Submissions is the flat-file submission repository. It implements
// [storage.SubmissionRepository] and [storage.SubmissionChecker]; its
// methods are safe for concurrent use, also by several processes sharing
// the directory.
//
// Submissions are runtime data, not content, so they live in a directory of
// their own, outside the content directory. Each submission is one YAML
// file, written atomically:
//
//	<dir>/<form>/<id>.yaml            a submission in the default site
//	<dir>/<form>/<site>/<id>.yaml     a submission in another site
//
// A file holds the submission's id, form, status, fake (only when true),
// created_at, finalized_at (only once set), dispatched (the IDs of the
// connections already dispatched, only when there are some), and data, in
// that order, with the data's keys sorted. The form and the site come from the path, and the
// path is checked against the file when it is read. Nothing is cached that
// a change to a file would not void, so submissions written by another
// process are seen at once.
//
// # Cost
//
// IDs are ULIDs, so a form's file names sort by when the submissions were
// made. A query that filters on nothing the file names say (no Status,
// Fake, Since, Before, or Unfinalized) is answered from the directory listing alone:
// Count reads no file, and List reads only the files of the page it
// returns. A query with any of those filters needs what every file of the
// forms and sites it selects holds, because the IDs' times may differ from
// CreatedAt (an imported submission keeps its own). The repository
// remembers what it filters on (status, fake, created_at, and whether
// finalized_at is set) for each file it has parsed, by the file's
// modification time and size then, so such a query parses only the files
// that are new or changed since it last looked and stats the rest: its cost
// grows with the number of submissions of the form, a stat each, and then
// List parses only the files of the page it returns. The files that cannot
// be read are skipped by List and Count in that case;
// [Submissions.CheckSubmissions] reports them. Only a file whose contents
// are wrong is remembered as such; one the system could not read (denied,
// or too many files open) is read again by the next query. Count without such a filter
// counts every file whose name is an ID, readable or not.
type Submissions struct {
	dir string
	now func() time.Time
	// readFile reads a file; it is os.ReadFile outside tests.
	readFile func(string) ([]byte, error)

	// writeMu serialises the saves and deletes of one value, so a
	// submission that changes site leaves one file behind.
	writeMu sync.Mutex
	// mu guards checked and summaries.
	mu sync.Mutex
	// checked caches CheckSubmissions' verdict on each file by its
	// modification time and size.
	checked map[string]checkedFile
	// summaries holds what queries filter on of each file parsed, by its
	// modification time and size then.
	summaries map[string]summary
}

// summary is what a query filters on of a submission file, or why the
// file cannot be read, as of the file's stamp.
type summary struct {
	stamp     fileStamp
	err       error
	status    string
	fake      bool
	createdAt time.Time
	finalized bool
}

// fileStamp is a file's modification time and size, which change when it
// is written.
type fileStamp struct {
	modTime time.Time
	size    int64
}

var (
	_ storage.SubmissionRepository = (*Submissions)(nil)
	_ storage.SubmissionChecker    = (*Submissions)(nil)
)

// SubmissionsOption configures [Submissions].
type SubmissionsOption func(*Submissions)

// WithSubmissionsClock sets the function that supplies the current time for
// submissions' CreatedAt. It is time.Now unless set.
func WithSubmissionsClock(now func() time.Time) SubmissionsOption {
	return func(r *Submissions) { r.now = now }
}

// NewSubmissions returns a submission repository that keeps its files in
// dir. The directory is created by the first submission saved, so a missing
// directory is an empty repository.
func NewSubmissions(dir string, opts ...SubmissionsOption) *Submissions {
	r := &Submissions{dir: filepath.Clean(dir), now: time.Now, readFile: os.ReadFile, checked: map[string]checkedFile{}, summaries: map[string]summary{}}
	for _, opt := range opts {
		if opt != nil {
			opt(r)
		}
	}

	return r
}

// Dir returns the directory the submissions live in.
func (r *Submissions) Dir() string { return r.dir }

// path returns the file of a submission. The form, site, and ID must have
// been checked, so they are safe path elements.
func (r *Submissions) path(form, site, id string) string {
	if site == "" {
		return filepath.Join(r.dir, form, id+".yaml")
	}
	return filepath.Join(r.dir, form, site, id+".yaml")
}

// ref is a submission file found in a listing.
type ref struct {
	form, site, id string
}

func (r *Submissions) refPath(x ref) string { return r.path(x.form, x.site, x.id) }

// Save stores a submission, as [storage.SubmissionRepository.Save]
// describes. A submission whose ID is stored in another site of its form
// moves to its new site.
func (r *Submissions) Save(ctx context.Context, s *content.Submission) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if s == nil {
		return errors.New("skriveri: cannot save a nil submission")
	}
	if err := s.Check(); err != nil {
		return err
	}
	c := s.Clone()
	if c.ID == "" {
		c.ID = content.NewID()
	}
	if c.CreatedAt.IsZero() {
		c.CreatedAt = r.now()
	}
	c.CreatedAt = c.CreatedAt.UTC().Truncate(time.Second)
	if c.FinalizedAt != nil {
		t := c.FinalizedAt.UTC().Truncate(time.Second)
		c.FinalizedAt = &t
	}
	if c.Status == "" {
		c.Status = content.SubmissionSubmitted
	}
	c.Data = content.PlainData(c.Data)
	data, err := renderSubmission(c)
	if err != nil {
		return fmt.Errorf("skriveri: cannot write submission %s to form %q: %w", c.ID, c.Form, err)
	}
	r.writeMu.Lock()
	defer r.writeMu.Unlock()
	old, found, err := r.locate(c.Form, c.ID)
	if err != nil {
		return err
	}
	path := r.path(c.Form, c.Site, c.ID)
	if err := content.WriteFileAtomic(path, data); err != nil {
		return fmt.Errorf("skriveri: cannot write submission %s to form %q to %s: %w", c.ID, c.Form, path, err)
	}
	if found && old != path {
		if err := os.Remove(old); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("skriveri: submission %s of form %q was written to %s, but its old file %s could not be removed: %w", c.ID, c.Form, path, old, err)
		}
		r.forget(old)
	}
	s.ID, s.CreatedAt, s.Status = c.ID, c.CreatedAt, c.Status
	if c.FinalizedAt != nil {
		t := *c.FinalizedAt
		s.FinalizedAt = &t
	}

	return nil
}

// locate returns the file of the submission with an ID in a form, in
// whichever site it is.
func (r *Submissions) locate(form, id string) (path string, found bool, err error) {
	path = r.path(form, "", id)
	if _, err := os.Stat(path); err == nil {
		return path, true, nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", false, fmt.Errorf("skriveri: cannot look for submission %s of form %q: %w", id, form, err)
	}
	sites, err := r.sites(form)
	if err != nil {
		return "", false, err
	}
	for _, site := range sites {
		path = r.path(form, site, id)
		if _, err := os.Stat(path); err == nil {
			return path, true, nil
		}
	}

	return "", false, nil
}

// Find returns the submission with an ID in a form, in any site.
func (r *Submissions) Find(ctx context.Context, form, id string) (*content.Submission, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	notFound := &storage.NotFoundError{Kind: content.KindSubmission, Key: form + "/" + id}
	if !content.ValidHandle(form) || !content.ValidID(id) {
		return nil, notFound
	}
	path, found, err := r.locate(form, id)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, notFound
	}
	sub, err := readSubmission(r.dir, path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, notFound
	}

	return sub, err
}

// sites returns the sites of a form that have a directory, sorted.
func (r *Submissions) sites(form string) ([]string, error) {
	names, err := dirNames(filepath.Join(r.dir, form))
	if err != nil {
		return nil, err
	}
	var out []string
	for _, n := range names {
		if content.ValidSiteHandle(n) {
			out = append(out, n)
		}
	}

	return out, nil
}

// dirNames returns the names of a directory's subdirectories, sorted; none
// when it does not exist.
func dirNames(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("skriveri: cannot list the submissions in %s: %w", dir, err)
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			out = append(out, e.Name())
		}
	}
	slices.Sort(out)

	return out, nil
}

// fileIDs returns the IDs of the submission files directly in a directory,
// sorted ascending; none when it does not exist.
func fileIDs(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("skriveri: cannot list the submissions in %s: %w", dir, err)
	}
	var ids []string
	for _, e := range entries {
		id, ok := strings.CutSuffix(e.Name(), ".yaml")
		if ok && !e.IsDir() && content.ValidID(id) {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)

	return ids, nil
}

// refs lists the submission files a query's Form and Site select, newest
// (highest ID) first, without reading them.
func (r *Submissions) refs(q storage.SubmissionQuery) ([]ref, error) {
	forms := []string{q.Form}
	if q.Form == "" {
		var err error
		if forms, err = r.formNames(); err != nil {
			return nil, err
		}
	}
	var out []ref
	for _, form := range forms {
		sites := []string{q.Site}
		if q.Site == content.AllSites {
			others, err := r.sites(form)
			if err != nil {
				return nil, err
			}
			sites = append([]string{""}, others...)
		}
		for _, site := range sites {
			dir := filepath.Join(r.dir, form)
			if site != "" {
				dir = filepath.Join(dir, site)
			}
			ids, err := fileIDs(dir)
			if err != nil {
				return nil, err
			}
			for _, id := range ids {
				out = append(out, ref{form: form, site: site, id: id})
			}
		}
	}
	slices.SortFunc(out, func(a, b ref) int { return strings.Compare(b.id, a.id) })

	return out, nil
}

// formNames returns the directories that can be forms' submissions.
func (r *Submissions) formNames() ([]string, error) {
	names, err := dirNames(r.dir)
	if err != nil {
		return nil, err
	}
	out := names[:0]
	for _, n := range names {
		if content.ValidHandle(n) {
			out = append(out, n)
		}
	}

	return out, nil
}

// readsFiles reports whether a query needs the contents of each file.
func readsFiles(q storage.SubmissionQuery) bool {
	return q.Status != "" || q.Fake != nil || !q.Since.IsZero() || !q.Before.IsZero() || q.Unfinalized
}

// matching returns the files of the submissions a query selects, newest
// first, without its Limit and Offset. A query that filters on the files'
// contents reads their summaries; one that does not reads no file.
func (r *Submissions) matching(q storage.SubmissionQuery) ([]ref, error) {
	if err := q.Check(); err != nil {
		return nil, err
	}
	refs, err := r.refs(q)
	if err == nil && q.BeforeID != "" {
		refs = slices.DeleteFunc(refs, func(x ref) bool { return x.id >= q.BeforeID })
	}
	if err != nil || !readsFiles(q) {
		return refs, err
	}
	out := refs[:0]
	for _, x := range refs {
		sum, ok := r.summary(r.refPath(x))
		if !ok || sum.err != nil {
			continue
		}
		if q.Matches(sum.submission(x)) {
			out = append(out, x)
		}
	}

	return out, nil
}

// summary returns what queries filter on of a submission file, parsing it
// only when it is new or has changed since it was last parsed. It reports
// false when the file is gone.
func (r *Submissions) summary(path string) (summary, bool) {
	info, err := os.Stat(path)
	if err != nil {
		r.forget(path)
		return summary{}, false
	}
	stamp := fileStamp{modTime: info.ModTime(), size: info.Size()}
	r.mu.Lock()
	known, ok := r.summaries[path]
	r.mu.Unlock()
	if ok && known.stamp.size == stamp.size && known.stamp.modTime.Equal(stamp.modTime) {
		return known, true
	}
	raw, err := r.readFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		r.forget(path)
		return summary{}, false
	}
	if err != nil {
		// A file the system cannot read now, such as one denied or read
		// when too many files are open, is not remembered: it is read
		// again next time, since fixing it need not change its stamp.
		r.forget(path)
		return summary{stamp: stamp, err: err}, true
	}
	sub, err := decodeSubmission(r.dir, path, raw)
	// The stamp is from before the read, so a file written since is read
	// again next time. A file whose contents are wrong is remembered as
	// such until it changes.
	sum := summary{stamp: stamp, err: err}
	if err == nil {
		sum.status, sum.fake, sum.createdAt, sum.finalized = sub.Status, sub.Fake, sub.CreatedAt, sub.FinalizedAt != nil
	}
	r.mu.Lock()
	r.summaries[path] = sum
	r.mu.Unlock()

	return sum, true
}

// submission returns a submission with what the summary holds, for
// [storage.SubmissionQuery.Matches]; its data is not read.
func (s summary) submission(x ref) *content.Submission {
	sub := &content.Submission{ID: x.id, Form: x.form, Site: x.site, Status: s.status, Fake: s.fake, CreatedAt: s.createdAt}
	if s.finalized {
		sub.FinalizedAt = &s.createdAt
	}

	return sub
}

// forget drops what was remembered of a file.
func (r *Submissions) forget(path string) {
	r.mu.Lock()
	delete(r.summaries, path)
	r.mu.Unlock()
}

// List returns the submissions a query selects, newest first.
func (r *Submissions) List(ctx context.Context, q storage.SubmissionQuery) ([]*content.Submission, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	refs, err := r.matching(q)
	if err != nil {
		return nil, err
	}
	start := min(max(q.Offset, 0), len(refs))
	end := len(refs)
	if q.Limit > 0 {
		end = min(start+q.Limit, end)
	}
	out := make([]*content.Submission, 0, end-start)
	for _, x := range refs[start:end] {
		sub, err := readSubmission(r.dir, r.refPath(x))
		// A file another process changed since its summary was read is
		// checked again.
		if err != nil || !q.Matches(sub) {
			continue
		}
		out = append(out, sub)
	}

	return out, nil
}

// Count returns how many submissions a query selects.
func (r *Submissions) Count(ctx context.Context, q storage.SubmissionQuery) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	refs, err := r.matching(q)
	if err != nil {
		return 0, err
	}

	return len(refs), nil
}

// Delete removes a submission.
func (r *Submissions) Delete(ctx context.Context, form, id string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	notFound := &storage.NotFoundError{Kind: content.KindSubmission, Key: form + "/" + id}
	if !content.ValidHandle(form) || !content.ValidID(id) {
		return notFound
	}
	r.writeMu.Lock()
	defer r.writeMu.Unlock()
	path, found, err := r.locate(form, id)
	if err != nil {
		return err
	}
	if !found {
		return notFound
	}
	if err := os.Remove(path); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return notFound
		}
		return fmt.Errorf("skriveri: cannot delete submission %s of form %q: %w", id, form, err)
	}
	r.forget(path)

	return nil
}

// DeleteWhere deletes the submissions a query selects.
func (r *Submissions) DeleteWhere(ctx context.Context, q storage.SubmissionQuery) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if q.Form == "" {
		return 0, errors.New("skriveri: cannot delete submissions without a form: name the form whose submissions to delete")
	}
	q.Limit, q.Offset = 0, 0
	refs, err := r.matching(q)
	if err != nil {
		return 0, err
	}
	r.writeMu.Lock()
	defer r.writeMu.Unlock()
	n := 0
	for _, x := range refs {
		path := r.refPath(x)
		switch err := os.Remove(path); {
		case err == nil:
			r.forget(path)
			n++
		case errors.Is(err, fs.ErrNotExist):
			// Another process deleted it first.
		default:
			return n, fmt.Errorf("skriveri: cannot delete submission %s of form %q: %w", x.id, x.form, err)
		}
	}

	return n, nil
}

// Forms returns the forms that have submission files, sorted.
func (r *Submissions) Forms(ctx context.Context) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	names, err := r.formNames()
	if err != nil {
		return nil, err
	}
	out := []string{}
	for _, form := range names {
		refs, err := r.refs(storage.SubmissionQuery{Form: form, Site: content.AllSites})
		if err != nil {
			return nil, err
		}
		if len(refs) > 0 {
			out = append(out, form)
		}
	}

	return out, nil
}

// CheckSubmissions reports submission files that cannot be read, files
// that are not where a submission belongs, and a directory submissions
// cannot be written to. Each file is parsed once per modification.
func (r *Submissions) CheckSubmissions(ctx context.Context) ([]storage.SubmissionProblem, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var out []storage.SubmissionProblem
	if err := writable(r.dir); err != nil {
		out = append(out, storage.SubmissionProblem{Path: r.dir, Err: err, Unwritable: true})
	}
	seen := map[string]bool{}
	err := filepath.WalkDir(r.dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if path == r.dir && (errors.Is(err, fs.ErrNotExist) || len(out) > 0) {
				// No submissions yet, or a directory that is already
				// reported as one that can't be written.
				return filepath.SkipDir
			}
			out = append(out, storage.SubmissionProblem{Path: path, Err: err})
			return nil
		}
		if d.IsDir() {
			if path != r.dir && strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(d.Name(), ".yaml") || strings.HasPrefix(d.Name(), ".") {
			return nil
		}
		seen[path] = true
		info, err := d.Info()
		if err != nil {
			return nil
		}
		r.mu.Lock()
		cached, ok := r.checked[path]
		r.mu.Unlock()
		if !ok || !cached.modTime.Equal(info.ModTime()) || cached.size != info.Size() {
			raw, rerr := r.readFile(path)
			cached = checkedFile{modTime: info.ModTime(), size: info.Size(), err: rerr}
			if rerr == nil {
				_, cached.err = decodeSubmission(r.dir, path, raw)
			}
			r.mu.Lock()
			if rerr != nil {
				// A file the system cannot read now is checked again next
				// time; only a verdict on its contents is kept.
				delete(r.checked, path)
			} else {
				r.checked[path] = cached
			}
			r.mu.Unlock()
		}
		if cached.err != nil {
			out = append(out, storage.SubmissionProblem{Path: path, Err: cached.err})
		}
		return nil
	})
	r.mu.Lock()
	for path := range r.checked {
		if !seen[path] {
			delete(r.checked, path)
		}
	}
	r.mu.Unlock()

	return out, err
}

// submissionFile is a submission file's keys, in file order, as they are
// read.
type submissionFile struct {
	ID          string         `yaml:"id"`
	Form        string         `yaml:"form"`
	Status      string         `yaml:"status"`
	Fake        bool           `yaml:"fake"`
	CreatedAt   string         `yaml:"created_at"`
	FinalizedAt string         `yaml:"finalized_at"`
	Dispatched  []string       `yaml:"dispatched"`
	Data        map[string]any `yaml:"data"`
}

// renderSubmission writes a submission as YAML, keys in a fixed order: id,
// form, status, fake (when true), created_at, finalized_at (when set),
// dispatched (when not empty), and data, its keys sorted.
func renderSubmission(sub *content.Submission) ([]byte, error) {
	m := &yaml.Node{Kind: yaml.MappingNode}
	add := func(key string, n *yaml.Node) { m.Content = append(m.Content, scalar(key), n) }
	str := func(key, value string) {
		n := &yaml.Node{}
		_ = n.Encode(value)
		add(key, n)
	}
	str("id", sub.ID)
	str("form", sub.Form)
	add("status", scalar(sub.Status))
	if sub.Fake {
		add("fake", scalar("true"))
	}
	add("created_at", timestampNode(formatTime(sub.CreatedAt)))
	if sub.FinalizedAt != nil {
		add("finalized_at", timestampNode(formatTime(*sub.FinalizedAt)))
	}
	if len(sub.Dispatched) > 0 {
		list := &yaml.Node{Kind: yaml.SequenceNode}
		for _, id := range sub.Dispatched {
			n := &yaml.Node{}
			_ = n.Encode(id)
			list.Content = append(list.Content, n)
		}
		add("dispatched", list)
	}
	data := &yaml.Node{Kind: yaml.MappingNode}
	for _, k := range content.SortedKeys(sub.Data) {
		n := &yaml.Node{}
		if err := n.Encode(sub.Data[k]); err != nil {
			return nil, fmt.Errorf("data field %q: %w", k, err)
		}
		// A key such as "null" or "yes" must be quoted to stay a string.
		key := &yaml.Node{}
		_ = key.Encode(k)
		data.Content = append(data.Content, key, n)
	}
	if len(data.Content) == 0 {
		data.Style = yaml.FlowStyle
	}
	add("data", data)
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(m); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}

	return buf.Bytes(), nil
}

// readSubmission reads a submission file under root, taking its form and
// site from its path and checking that the file belongs there.
func readSubmission(root, path string) (*content.Submission, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	return decodeSubmission(root, path, raw)
}

// decodeSubmission reads a submission from the contents of its file at
// path under root, checking that the file is where the submission belongs.
func decodeSubmission(root, path string, raw []byte) (*content.Submission, error) {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return nil, fmt.Errorf("skriveri: submission file %s is not under %s", path, root)
	}
	parts := strings.Split(filepath.ToSlash(rel), "/")
	if len(parts) != 2 && len(parts) != 3 {
		return nil, fmt.Errorf("skriveri: submission file %s is not where submissions belong: use %s/<form>/<id>.yaml or %s/<form>/<site>/<id>.yaml", path, root, root)
	}
	form, name := parts[0], parts[len(parts)-1]
	site := ""
	if len(parts) == 3 {
		site = parts[1]
	}
	if !content.ValidHandle(form) || (site != "" && !content.ValidSiteHandle(site)) {
		return nil, fmt.Errorf("skriveri: submission file %s is in a directory that is not a form or site handle (%s)", path, content.HandleRule)
	}
	sub, err := parseSubmission(raw)
	if err != nil {
		return nil, fmt.Errorf("skriveri: submission file %s cannot be read: %w", path, err)
	}
	if name != sub.ID+".yaml" || sub.Form != form {
		return nil, fmt.Errorf("skriveri: submission file %s holds submission %s of form %q, which belongs in %s", path, sub.ID, sub.Form, filepath.Join(root, sub.Form, sub.ID+".yaml"))
	}
	sub.Site = site

	return sub, nil
}

// parseSubmission reads a submission from YAML. Its Site is left empty.
func parseSubmission(raw []byte) (*content.Submission, error) {
	var f submissionFile
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	if err := dec.Decode(&f); err != nil {
		return nil, err
	}
	sub := &content.Submission{ID: f.ID, Form: f.Form, Status: f.Status, Fake: f.Fake}
	if sub.Status == "" {
		sub.Status = content.SubmissionSubmitted
	}
	if !content.ValidID(sub.ID) {
		return nil, fmt.Errorf("id %q is not a submission ID", f.ID)
	}
	var err error
	if sub.CreatedAt, err = parseOptionalTime("created_at", f.CreatedAt); err != nil {
		return nil, err
	}
	if sub.CreatedAt.IsZero() {
		return nil, errors.New("created_at is missing")
	}
	fin, err := parseOptionalTime("finalized_at", f.FinalizedAt)
	if err != nil {
		return nil, err
	}
	if !fin.IsZero() {
		sub.FinalizedAt = &fin
	}
	sub.Dispatched = f.Dispatched
	sub.Data = make(map[string]any, len(f.Data))
	for k, v := range f.Data {
		sub.Data[k] = content.PlainValue(v)
	}
	if err := sub.Check(); err != nil {
		return nil, errors.New(strings.TrimPrefix(err.Error(), "skriveri: "))
	}

	return sub, nil
}
