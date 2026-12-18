package flatfile

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// Global sets: definitions in globals/<handle>.yaml, values in
// globals/<handle>/values.yaml for the default site, and in
// globals/<handle>/<site>.yaml for any other.

// globalValuesFile is the name of a global set's values file in its
// directory.
const globalValuesFile = "values.yaml"

// errNoGlobals is returned by global value writes on a store opened
// WithoutEntries.
var errNoGlobals = errors.New("skriveri: this flat-file store was opened WithoutEntries and holds configuration only; save global values through the repository in use, such as the database driver's")

// globalRecord is one indexed values file.
type globalRecord struct {
	values *content.GlobalValues
	path   string
	raw    []byte // the file as the index read or wrote it
	// kept are the sets kept as stored the file holds (see keptSet).
	kept keptSets
}

func (s *Store) globalsDir() string { return filepath.Join(s.root, "globals") }

func (s *Store) globalSetPath(handle string) string {
	return filepath.Join(s.globalsDir(), handle+".yaml")
}

func (s *Store) globalValuesPath(handle, site string) string {
	if site == "" {
		return filepath.Join(s.globalsDir(), handle, globalValuesFile)
	}
	return filepath.Join(s.globalsDir(), handle, site+".yaml")
}

// GlobalValuesPath returns the path of a global set's values file in the
// default site.
func (s *Store) GlobalValuesPath(handle string) string {
	return s.globalValuesPath(handle, "")
}

// GlobalSiteValuesPath returns the path of a global set's values file in
// a site: empty for the default site.
func (s *Store) GlobalSiteValuesPath(handle, site string) string {
	return s.globalValuesPath(handle, site)
}

// globalKey is the index's key for a global set's values in a site.
func globalKey(handle, site string) string { return handle + "/" + site }

// globalBlueprint returns a global set's blueprint, or an empty blueprint
// with its handle when none is defined.
func (x *index) globalBlueprint(g *content.GlobalSet) *content.Blueprint {
	if bp, ok := x.blueprints[g.BlueprintHandle()]; ok {
		return bp
	}

	return &content.Blueprint{Handle: g.BlueprintHandle()}
}

// scanGlobals reads the global set definitions into idx, and unless the
// store holds configuration only, their values files.
func (s *Store) scanGlobals(idx *index) error {
	handles, err := yamlFiles(s.globalsDir(), "global set", idx)
	if err != nil {
		return err
	}
	for _, h := range handles {
		path := s.globalSetPath(h)
		g, err := content.LoadGlobalSet(path)
		if err != nil {
			idx.report(path, err)
			continue
		}
		idx.globalSets[h] = g
	}
	if s.noEntries {
		return nil
	}
	des, err := readDir(s.globalsDir())
	if err != nil {
		return fmt.Errorf("skriveri: cannot read %s: %w", s.globalsDir(), err)
	}
	for _, de := range des {
		if !de.IsDir() || strings.HasPrefix(de.Name(), ".") {
			continue
		}
		files, err := readDir(filepath.Join(s.globalsDir(), de.Name()))
		if err != nil {
			idx.report(filepath.Join(s.globalsDir(), de.Name()), err)
			continue
		}
		for _, f := range files {
			name := f.Name()
			if f.IsDir() || strings.HasPrefix(name, ".") || filepath.Ext(name) != ".yaml" {
				continue
			}
			path := filepath.Join(s.globalsDir(), de.Name(), name)
			site := strings.TrimSuffix(name, ".yaml")
			if name == globalValuesFile {
				site = ""
			} else if !content.ValidSiteHandle(site) {
				idx.report(path, fmt.Errorf("%q is not a site handle (%s), so the file is not read: name a site's values file after the site, such as no.yaml, or the default site's values.yaml", site, content.SiteHandleRule))
				continue
			}
			s.scanGlobalValues(idx, de.Name(), site, path)
		}
	}

	return nil
}

// scanGlobalValues reads one values file of a global set into idx.
func (s *Store) scanGlobalValues(idx *index, handle, site, path string) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return
	}
	if err != nil {
		idx.report(path, err)
		return
	}
	g, ok := idx.globalSets[handle]
	if !ok {
		idx.report(path, fmt.Errorf("values were found but global set %q is not defined: add %s", handle, s.globalSetPath(handle)))
		return
	}
	values, kept, err := parseGlobals(raw, g.Handle, idx.globalBlueprint(g), s.types)
	if err != nil {
		idx.report(path, err)
		return
	}
	values.Site = site
	if fi, err := os.Stat(path); err == nil {
		values.UpdatedAt = fi.ModTime().UTC().Truncate(time.Second)
	}
	idx.globals[globalKey(g.Handle, site)] = &globalRecord{values: values, path: path, raw: raw, kept: kept}
}

// renderGlobals writes a global set's values as a YAML mapping: fields in
// blueprint order, then other keys sorted, compound values in canonical
// form at every depth (see writer), but a set kept as stored that kept
// holds is written from its node. Empty values are "{}".
func renderGlobals(g *content.GlobalValues, bp *content.Blueprint, types *content.FieldTypes, kept keptSets) ([]byte, error) {
	if len(g.Data) == 0 {
		return []byte("{}\n"), nil
	}
	w := newWriter(types, kept)
	m := &yaml.Node{Kind: yaml.MappingNode}
	done := map[string]bool{}
	var keys []string
	for _, f := range bp.Fields {
		if _, ok := g.Data[f.Handle]; ok && !done[f.Handle] {
			keys = append(keys, f.Handle)
			done[f.Handle] = true
		}
	}
	var rest []string
	for k := range g.Data {
		if !done[k] {
			rest = append(rest, k)
		}
	}
	sort.Strings(rest)
	for _, k := range append(keys, rest...) {
		n, err := w.valueNode(bp, k, g.Data[k])
		if err != nil {
			return nil, fmt.Errorf("skriveri: field %q of global set %q cannot be written as YAML: %w", k, g.Handle, err)
		}
		m.Content = append(m.Content, scalar(k), n)
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(m); err != nil {
		return nil, fmt.Errorf("skriveri: global set %q cannot be written as YAML: %w", g.Handle, err)
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}

	return buf.Bytes(), nil
}

// parseGlobals reads a values file. Fields the blueprint defines are
// normalised by their field types; a value that fails is kept as written,
// for the service layer to report. It returns the sets kept as stored the
// file holds too (see keptSet).
func parseGlobals(raw []byte, handle string, bp *content.Blueprint, types *content.FieldTypes) (*content.GlobalValues, keptSets, error) {
	g := &content.GlobalValues{Handle: handle, Data: map[string]any{}}
	kept := keptSets{}
	text := strings.TrimPrefix(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\ufeff")
	if strings.TrimSpace(text) == "" {
		return g, kept, nil
	}
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(text), &doc); err != nil {
		return nil, nil, fmt.Errorf("the values are not valid YAML: %w", err)
	}
	if len(doc.Content) == 0 {
		return g, kept, nil
	}
	m := doc.Content[0]
	if m.Kind != yaml.MappingNode {
		return nil, nil, errors.New("the values must be a YAML mapping of field handles to values, such as \"site_name: My site\"")
	}
	seen := map[string]bool{}
	nodes := map[string]*yaml.Node{}
	for i := 0; i+1 < len(m.Content); i += 2 {
		kn, vn := m.Content[i], m.Content[i+1]
		if kn.Kind != yaml.ScalarNode {
			return nil, nil, fmt.Errorf("line %d: keys must be plain strings", kn.Line)
		}
		key := kn.Value
		if seen[key] {
			return nil, nil, fmt.Errorf("line %d: key %q appears more than once", kn.Line, key)
		}
		seen[key] = true
		nodes[key] = vn
		var v any
		if err := vn.Decode(&v); err != nil {
			return nil, nil, fmt.Errorf("line %d: key %q: %w", kn.Line, key, err)
		}
		if v == nil {
			continue
		}
		g.Data[key] = genericValue(v)
	}
	for _, f := range bp.Fields {
		v, ok := g.Data[f.Handle]
		if !ok {
			continue
		}
		if nv, ok, _ := normalizeField(types, f, v, nodes[f.Handle], kept); ok {
			g.Data[f.Handle] = nv
		}
	}

	return g, kept, nil
}

// globalSetRepo implements storage.GlobalSetRepository.
type globalSetRepo struct{ s *Store }

func (r globalSetRepo) All(ctx context.Context) ([]*content.GlobalSet, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	r.s.mu.RLock()
	defer r.s.mu.RUnlock()
	out := make([]*content.GlobalSet, 0, len(r.s.idx.globalSets))
	for _, g := range r.s.idx.globalSets {
		out = append(out, g.Clone())
	}
	slices.SortFunc(out, func(a, b *content.GlobalSet) int { return cmp.Compare(a.Handle, b.Handle) })

	return out, nil
}

func (r globalSetRepo) Find(ctx context.Context, handle string) (*content.GlobalSet, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	r.s.mu.RLock()
	defer r.s.mu.RUnlock()
	g, ok := r.s.idx.globalSets[handle]
	if !ok {
		return nil, &storage.NotFoundError{Kind: content.KindGlobalSet, Key: handle}
	}

	return g.Clone(), nil
}

func (r globalSetRepo) Save(ctx context.Context, g *content.GlobalSet) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if g == nil {
		return errors.New("skriveri: cannot save a nil global set")
	}
	if err := g.Check(); err != nil {
		return err
	}
	s := r.s
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	handle, err := element(g.Handle)
	if err != nil {
		return err
	}
	path := s.globalSetPath(handle)
	before := s.configSnapshot(path)
	if err := content.SaveGlobalSet(path, g); err != nil {
		return err
	}

	return s.reloadAfterWrite(ctx, path, before)
}

// globalRepo implements storage.GlobalRepository.
type globalRepo struct{ s *Store }

func (r globalRepo) Find(ctx context.Context, handle string) (*content.GlobalValues, error) {
	return r.FindInSite(ctx, handle, "")
}

func (r globalRepo) FindInSite(ctx context.Context, handle, site string) (*content.GlobalValues, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	r.s.mu.RLock()
	defer r.s.mu.RUnlock()
	if _, ok := r.s.idx.globalSets[handle]; !ok {
		return nil, &storage.NotFoundError{Kind: content.KindGlobalSet, Key: handle}
	}
	if rec, ok := r.s.idx.globals[globalKey(handle, site)]; ok {
		return rec.values.Clone(), nil
	}

	return &content.GlobalValues{Handle: handle, Site: site, Data: map[string]any{}}, nil
}

func (r globalRepo) All(ctx context.Context) ([]*content.GlobalValues, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	r.s.mu.RLock()
	defer r.s.mu.RUnlock()
	out := make([]*content.GlobalValues, 0, len(r.s.idx.globals))
	for _, rec := range r.s.idx.globals {
		out = append(out, rec.values.Clone())
	}
	slices.SortFunc(out, func(a, b *content.GlobalValues) int {
		return cmp.Or(cmp.Compare(a.Handle, b.Handle), cmp.Compare(a.Site, b.Site))
	})

	return out, nil
}

func (r globalRepo) Save(ctx context.Context, g *content.GlobalValues) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if g == nil {
		return errors.New("skriveri: cannot save nil global values")
	}
	s := r.s
	if s.noEntries {
		return errNoGlobals
	}
	values := g.Clone()
	if values.Data == nil {
		values.Data = map[string]any{}
	}
	if err := values.Check(); err != nil {
		return err
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	idx := s.idx // Only writers replace or change idx, and we hold writeMu.
	set, ok := idx.globalSets[values.Handle]
	if !ok {
		return &storage.NotFoundError{Kind: content.KindGlobalSet, Key: values.Handle}
	}
	bp := idx.globalBlueprint(set)
	existing := idx.globals[globalKey(values.Handle, values.Site)]
	var kept keptSets
	if existing != nil {
		kept = existing.kept
	}
	raw, err := renderGlobals(values, bp, s.types, kept)
	if err != nil {
		return err
	}
	// Compare what each would write rather than the file itself, so a
	// save that changes nothing leaves a hand-written file as it is.
	was := &content.GlobalValues{Handle: values.Handle, Site: values.Site}
	if existing != nil {
		was = existing.values
	}
	if _, guarded := storage.ExpectedVersion(ctx); guarded {
		// Check the file as it is now: one another process changed or
		// removed since the index read it is a conflict, reported with an
		// empty current version until the store reads it again.
		current := was
		if existing != nil {
			same, err := fileUnchanged(existing.path, existing.raw)
			if err != nil {
				return err
			}
			if !same {
				current = nil
			}
		}
		if err := storage.CheckVersion(ctx, storage.GlobalVersion(current)); err != nil {
			return err
		}
	}
	before, err := renderGlobals(was, bp, s.types, kept)
	if err != nil {
		return err
	}
	if bytes.Equal(raw, before) {
		g.UpdatedAt = was.UpdatedAt
		return nil
	}
	handle, err := element(values.Handle)
	if err != nil {
		return err
	}
	if values.Site != "" {
		if _, err := element(values.Site); err != nil {
			return err
		}
	}
	path := s.globalValuesPath(handle, values.Site)
	// Parse what will be written, so the index holds exactly what a reload
	// would read.
	stored, storedKept, err := parseGlobals(raw, values.Handle, bp, s.types)
	if err != nil {
		return fmt.Errorf("skriveri: the values of global set %q could not be read back after rendering: %w", values.Handle, err)
	}
	if err := content.WriteFileAtomic(path, raw); err != nil {
		return fmt.Errorf("skriveri: cannot write the values of global set %q: %w", values.Handle, err)
	}
	now := s.now().UTC().Truncate(time.Second)
	// The file's modification time is the values' UpdatedAt.
	if err := os.Chtimes(path, now, now); err != nil {
		return fmt.Errorf("skriveri: the values of global set %q were written, but their time could not be set: %w", values.Handle, err)
	}
	stored.UpdatedAt = now
	stored.Site = values.Site
	s.mu.Lock()
	idx.globals[globalKey(values.Handle, values.Site)] = &globalRecord{values: stored, path: path, raw: raw, kept: storedKept}
	delete(idx.problems, path)
	s.mu.Unlock()
	g.UpdatedAt = now
	s.noteOwn(path)
	s.changed()
	s.written(ctx, path)

	return nil
}

// SupportsVersionedWrites reports atomic version checks within one store.
func (globalRepo) SupportsVersionedWrites() bool { return true }
