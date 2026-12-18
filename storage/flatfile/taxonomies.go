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

// errTermsNoEntries is returned by term writes on a store opened
// WithoutEntries.
var errTermsNoEntries = errors.New("skriveri: this flat-file store was opened WithoutEntries and holds configuration only; save and delete terms through the term repository in use, such as the database driver's")

// termRecord is one indexed term file.
type termRecord struct {
	term *content.Term
	path string
	raw  []byte // the file as the index read or wrote it
	// kept are the sets kept as stored the file holds (see keptSet).
	kept keptSets
}

func (s *Store) taxonomiesDir() string { return filepath.Join(s.root, "taxonomies") }

func (s *Store) taxonomyPath(handle string) string {
	return filepath.Join(s.taxonomiesDir(), handle+".yaml")
}

func (s *Store) termPath(taxonomy, slug string) string {
	return filepath.Join(s.taxonomiesDir(), taxonomy, slug+".md")
}

// writableTaxonomyPath is taxonomyPath for a handle a caller supplied.
func (s *Store) writableTaxonomyPath(handle string) (string, error) {
	handle, err := element(handle)
	if err != nil {
		return "", err
	}
	return s.taxonomyPath(handle), nil
}

// writableTermPath is termPath for a taxonomy and slug a caller supplied.
func (s *Store) writableTermPath(taxonomy, slug string) (string, error) {
	taxonomy, err := element(taxonomy)
	if err != nil {
		return "", err
	}
	slug, err = element(slug)
	if err != nil {
		return "", err
	}
	return s.termPath(taxonomy, slug), nil
}

// termBlueprint returns the taxonomy's blueprint, or an empty one when it
// names none or the one it names is not defined.
func (x *index) termBlueprint(t *content.Taxonomy) *content.Blueprint {
	if t.Blueprint != "" {
		if bp, ok := x.blueprints[t.Blueprint]; ok {
			return bp
		}
	}
	return &content.Blueprint{Handle: t.Blueprint}
}

// scanTaxonomies reads the taxonomy definitions and, unless the store was
// opened WithoutEntries, their term files into idx.
func (s *Store) scanTaxonomies(idx *index) error {
	handles, err := yamlFiles(s.taxonomiesDir(), "taxonomy", idx)
	if err != nil {
		return err
	}
	for _, h := range handles {
		path := s.taxonomyPath(h)
		t, err := content.LoadTaxonomy(path)
		if err != nil {
			idx.report(path, err)
			continue
		}
		idx.taxonomies[h] = t
	}
	if s.noEntries {
		return nil
	}
	des, err := readDir(s.taxonomiesDir())
	if err != nil {
		return fmt.Errorf("skriveri: cannot read %s: %w", s.taxonomiesDir(), err)
	}
	for _, de := range des {
		if !de.IsDir() || strings.HasPrefix(de.Name(), ".") {
			continue
		}
		dir := filepath.Join(s.taxonomiesDir(), de.Name())
		t, ok := idx.taxonomies[de.Name()]
		if !ok {
			if hasEntryFiles(dir) {
				idx.report(dir, fmt.Errorf("terms were found but taxonomy %q is not defined: add %s", de.Name(), s.taxonomyPath(de.Name())))
			}
			continue
		}
		if err := s.scanTerms(idx, t, dir); err != nil {
			idx.report(dir, err)
		}
	}
	return nil
}

func (s *Store) scanTerms(idx *index, t *content.Taxonomy, dir string) error {
	des, err := readDir(dir)
	if err != nil {
		return err
	}
	bp := idx.termBlueprint(t)
	for _, de := range des {
		name := de.Name()
		if de.IsDir() || strings.HasPrefix(name, ".") || filepath.Ext(name) != ".md" {
			continue
		}
		path := filepath.Join(dir, name)
		slug := strings.TrimSuffix(name, ".md")
		if !content.ValidSlug(slug) {
			idx.report(path, fmt.Errorf("file name %q is not a valid term slug: %s; rename the file", slug, content.SlugRule))
			continue
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			idx.report(path, err)
			continue
		}
		p, err := parseTerm(raw, t.Handle, slug, bp, s.types)
		if err != nil {
			idx.report(path, err)
			continue
		}
		if p.term.CreatedAt.IsZero() || p.term.UpdatedAt.IsZero() {
			// A hand-written term file without timestamps: use the file's
			// modification time, without writing it back.
			stamp := s.now()
			if fi, err := de.Info(); err == nil {
				stamp = fi.ModTime()
			}
			stamp = stamp.UTC().Truncate(time.Second)
			if p.term.CreatedAt.IsZero() {
				p.term.CreatedAt = stamp
			}
			if p.term.UpdatedAt.IsZero() {
				p.term.UpdatedAt = stamp
			}
		}
		if len(p.warnings) > 0 {
			idx.warn(path, p.warnings...)
		}
		idx.putTerm(&termRecord{term: p.term, path: path, raw: raw, kept: p.kept})
	}
	return nil
}

func (x *index) putTerm(r *termRecord) {
	m := x.terms[r.term.Taxonomy]
	if m == nil {
		m = map[string]*termRecord{}
		x.terms[r.term.Taxonomy] = m
	}
	m[r.term.Slug] = r
}

// renderTerm writes a term as Markdown with YAML front matter. Keys come in
// a fixed order: title (when set), created_at, updated_at, then data fields
// in blueprint order, then other data fields sorted by key, compound
// values in canonical form at every depth (see writer), but a set kept as
// stored that kept holds is written from its node. A markdown "content"
// field becomes the file body, as in entries.
func renderTerm(t *content.Term, bp *content.Blueprint, types *content.FieldTypes, kept keptSets) ([]byte, error) {
	w := newWriter(types, kept)
	m := &yaml.Node{Kind: yaml.MappingNode}
	add := func(key string, n *yaml.Node) {
		m.Content = append(m.Content, scalar(key), n)
	}
	if t.Title != "" {
		n := &yaml.Node{}
		if err := n.Encode(t.Title); err != nil {
			return nil, err
		}
		add(content.TermAttrTitle, n)
	}
	add(keyCreatedAt, timestampNode(formatTime(t.CreatedAt)))
	add(keyUpdatedAt, timestampNode(formatTime(t.UpdatedAt)))

	body := ""
	bodyKey := bodyField(bp)
	if s, ok := t.Data[bodyKey].(string); ok && bodyKey != "" {
		body = strings.TrimRight(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	} else {
		bodyKey = ""
	}
	done := map[string]bool{bodyKey: true}
	var keys []string
	for _, f := range bp.Fields {
		if _, ok := t.Data[f.Handle]; ok && !done[f.Handle] {
			keys = append(keys, f.Handle)
			done[f.Handle] = true
		}
	}
	var rest []string
	for k := range t.Data {
		if !done[k] {
			rest = append(rest, k)
		}
	}
	sort.Strings(rest)
	for _, k := range append(keys, rest...) {
		n, err := w.valueNode(bp, k, t.Data[k])
		if err != nil {
			return nil, fmt.Errorf("skriveri: field %q of term %q cannot be written as YAML: %w", k, t.Slug, err)
		}
		add(k, n)
	}

	var buf bytes.Buffer
	buf.WriteString("---\n")
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(m); err != nil {
		return nil, fmt.Errorf("skriveri: term %q cannot be written as YAML: %w", t.Slug, err)
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	buf.WriteString("---\n")
	if body != "" {
		buf.WriteString("\n")
		buf.WriteString(body)
		buf.WriteString("\n")
	}
	return buf.Bytes(), nil
}

// parsedTerm is the result of reading a term file.
type parsedTerm struct {
	term     *content.Term
	warnings []error
	// kept are the sets kept as stored the file holds (see keptSet).
	kept keptSets
}

// parseTerm reads a term file. Fields the blueprint defines are normalised
// by their field type; a value that fails is kept as written and reported
// as a warning.
func parseTerm(raw []byte, taxonomy, slug string, bp *content.Blueprint, types *content.FieldTypes) (*parsedTerm, error) {
	fm, body, hasFM, err := splitFrontMatter(raw)
	if err != nil {
		return nil, err
	}
	p := &parsedTerm{term: &content.Term{Taxonomy: taxonomy, Slug: slug, Data: map[string]any{}}, kept: keptSets{}}
	t := p.term
	seen := map[string]bool{}
	nodes := map[string]*yaml.Node{}
	if hasFM && len(bytes.TrimSpace(fm)) > 0 {
		var doc yaml.Node
		if err := yaml.Unmarshal(fm, &doc); err != nil {
			return nil, fmt.Errorf("front matter is not valid YAML: %w", err)
		}
		if len(doc.Content) > 0 {
			m := doc.Content[0]
			if m.Kind != yaml.MappingNode {
				return nil, errors.New("front matter must be a YAML mapping of keys to values")
			}
			for i := 0; i+1 < len(m.Content); i += 2 {
				kn, vn := m.Content[i], m.Content[i+1]
				key := kn.Value
				if kn.Kind != yaml.ScalarNode {
					return nil, fmt.Errorf("line %d: front matter keys must be plain strings", kn.Line)
				}
				if seen[key] {
					return nil, fmt.Errorf("line %d: key %q appears more than once", kn.Line, key)
				}
				seen[key] = true
				var v any
				if err := vn.Decode(&v); err != nil {
					return nil, fmt.Errorf("line %d: key %q: %w", kn.Line, key, err)
				}
				switch key {
				case content.TermAttrTitle:
					switch x := v.(type) {
					case nil:
					case string:
						t.Title = x
					default:
						return nil, fmt.Errorf("line %d: title must be text; got %v", kn.Line, v)
					}
				case keyCreatedAt, keyUpdatedAt:
					if v == nil || v == "" {
						continue
					}
					ts, err := parseTime(v)
					if err != nil {
						return nil, fmt.Errorf("line %d: %s %v", kn.Line, key, err)
					}
					if key == keyCreatedAt {
						t.CreatedAt = ts
					} else {
						t.UpdatedAt = ts
					}
				case content.TermAttrSlug, content.TermAttrTaxonomy:
					return nil, fmt.Errorf("line %d: %q comes from the file's name and directory and cannot be a front matter key; remove it", kn.Line, key)
				default:
					nodes[key] = vn
					t.Data[key] = genericValue(v)
				}
			}
		}
	}
	body = strings.TrimPrefix(body, "\n")
	body = strings.TrimRight(body, "\n")
	if strings.TrimSpace(body) != "" {
		bk := bodyField(bp)
		switch {
		case bk == "":
			p.warnings = append(p.warnings, fmt.Errorf("the file has a body, but blueprint %q defines %q as a non-markdown field; the body is ignored", bp.Handle, bodyFieldHandle))
		case seen[bk]:
			p.warnings = append(p.warnings, fmt.Errorf("the file has both a body and a %q key in its front matter; the body is ignored", bk))
		default:
			t.Data[bk] = body
		}
	}
	if err := t.Check(); err != nil {
		return nil, err
	}
	for _, f := range bp.Fields {
		v, ok := t.Data[f.Handle]
		if !ok || v == nil {
			continue
		}
		nv, ok, err := normalizeField(types, f, v, nodes[f.Handle], p.kept)
		if err != nil {
			p.warnings = append(p.warnings, err)
		}
		if ok {
			t.Data[f.Handle] = nv
		}
	}
	return p, nil
}

// taxonomyRepo implements storage.TaxonomyRepository.
type taxonomyRepo struct{ s *Store }

func (r taxonomyRepo) All(ctx context.Context) ([]*content.Taxonomy, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	r.s.mu.RLock()
	defer r.s.mu.RUnlock()
	out := make([]*content.Taxonomy, 0, len(r.s.idx.taxonomies))
	for _, t := range r.s.idx.taxonomies {
		out = append(out, t.Clone())
	}
	slices.SortFunc(out, func(a, b *content.Taxonomy) int { return cmp.Compare(a.Handle, b.Handle) })
	return out, nil
}

func (r taxonomyRepo) Find(ctx context.Context, handle string) (*content.Taxonomy, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	r.s.mu.RLock()
	defer r.s.mu.RUnlock()
	t, ok := r.s.idx.taxonomies[handle]
	if !ok {
		return nil, &storage.NotFoundError{Kind: "taxonomy", Key: handle}
	}
	return t.Clone(), nil
}

func (r taxonomyRepo) Save(ctx context.Context, t *content.Taxonomy) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if t == nil {
		return errors.New("skriveri: cannot save a nil taxonomy")
	}
	s := r.s
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	path, err := s.writableTaxonomyPath(t.Handle)
	if err != nil {
		return err
	}
	before := s.configSnapshot(path)
	if err := content.SaveTaxonomy(path, t); err != nil {
		return err
	}
	return s.reloadAfterWrite(ctx, path, before)
}

func (r taxonomyRepo) Delete(ctx context.Context, handle string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s := r.s
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if _, ok := s.idx.taxonomies[handle]; !ok {
		return &storage.NotFoundError{Kind: "taxonomy", Key: handle}
	}
	if n := len(s.idx.terms[handle]); n > 0 {
		return fmt.Errorf("skriveri: taxonomy %q still has %d stored terms; delete them first: %w", handle, n, storage.ErrTaxonomyNotEmpty)
	}
	path, err := s.writableTaxonomyPath(handle)
	if err != nil {
		return err
	}
	before := s.configSnapshot(path)
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("skriveri: cannot delete taxonomy %q: %w", handle, err)
	}
	return s.reloadAfterWrite(ctx, path, before)
}

// termRepo implements storage.TermRepository.
type termRepo struct{ s *Store }

func (r termRepo) Find(ctx context.Context, taxonomy, slug string) (*content.Term, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	r.s.mu.RLock()
	defer r.s.mu.RUnlock()
	if rec, ok := r.s.idx.terms[taxonomy][slug]; ok {
		return rec.term.Clone(), nil
	}
	return nil, &storage.NotFoundError{Kind: "term", Key: taxonomy + "/" + slug}
}

func (r termRepo) All(ctx context.Context, taxonomy string) ([]*content.Term, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	r.s.mu.RLock()
	defer r.s.mu.RUnlock()
	if _, ok := r.s.idx.taxonomies[taxonomy]; !ok {
		return nil, &storage.NotFoundError{Kind: "taxonomy", Key: taxonomy}
	}
	m := r.s.idx.terms[taxonomy]
	out := make([]*content.Term, 0, len(m))
	for _, rec := range m {
		out = append(out, rec.term.Clone())
	}
	slices.SortFunc(out, func(a, b *content.Term) int { return cmp.Compare(a.Slug, b.Slug) })
	return out, nil
}

// SupportsVersionedWrites reports atomic version checks within one store.
func (termRepo) SupportsVersionedWrites() bool { return true }

// checkTermVersion checks a protected write against the term's file as
// it is now. A file another process changed or removed since the index
// read it is a conflict, reported with an empty current version until the
// store reads the file again. The caller holds the store's write lock
// through the mutation.
func (s *Store) checkTermVersion(ctx context.Context, rec *termRecord) error {
	if _, guarded := storage.ExpectedVersion(ctx); !guarded {
		return nil
	}
	var current *content.Term
	if rec != nil {
		same, err := fileUnchanged(rec.path, rec.raw)
		if err != nil {
			return err
		}
		if same {
			current = rec.term
		}
	}
	return storage.CheckVersion(ctx, storage.TermVersion(current))
}

func (r termRepo) Save(ctx context.Context, t *content.Term) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if t == nil {
		return errors.New("skriveri: cannot save a nil term")
	}
	s := r.s
	if s.noEntries {
		return errTermsNoEntries
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	term := t.Clone()
	if err := term.Check(); err != nil {
		return err
	}
	idx := s.idx
	tax, ok := idx.taxonomies[term.Taxonomy]
	if !ok {
		return &storage.NotFoundError{Kind: "taxonomy", Key: term.Taxonomy}
	}
	bp := idx.termBlueprint(tax)
	path, err := s.writableTermPath(term.Taxonomy, term.Slug)
	if err != nil {
		return err
	}
	now := s.now().UTC().Truncate(time.Second)
	existing := idx.terms[term.Taxonomy][term.Slug]
	if err := s.checkTermVersion(ctx, existing); err != nil {
		return err
	}
	if existing == nil {
		// A file the index skipped, because it could not be read, still
		// holds the slug: writing would replace it.
		taken, err := fileExists(path)
		if err != nil {
			return fmt.Errorf("skriveri: cannot check for a file at %s: %w", path, err)
		}
		if taken {
			return fmt.Errorf("skriveri: term %q in taxonomy %q cannot be saved: %s holds that slug but could not be read (skriveri:doctor says why); fix or remove that file, or choose another slug", term.Slug, term.Taxonomy, path)
		}
	}
	if existing != nil {
		term.CreatedAt = existing.term.CreatedAt
		term.UpdatedAt = existing.term.UpdatedAt
		same, err := renderTerm(term, bp, s.types, existing.kept)
		if err != nil {
			return err
		}
		was, err := renderTerm(existing.term, bp, s.types, existing.kept)
		if err != nil {
			return err
		}
		if bytes.Equal(same, was) {
			t.CreatedAt, t.UpdatedAt = term.CreatedAt, term.UpdatedAt
			return nil
		}
		term.UpdatedAt = now
	} else {
		if term.CreatedAt.IsZero() {
			term.CreatedAt = now
		} else {
			term.CreatedAt = term.CreatedAt.UTC().Truncate(time.Second)
		}
		term.UpdatedAt = now
	}
	var kept keptSets
	if existing != nil {
		kept = existing.kept
	}
	raw, err := renderTerm(term, bp, s.types, kept)
	if err != nil {
		return err
	}
	p, err := parseTerm(raw, term.Taxonomy, term.Slug, bp, s.types)
	if err != nil {
		return fmt.Errorf("skriveri: term %q in taxonomy %q could not be read back after rendering: %w", term.Slug, term.Taxonomy, err)
	}
	if err := content.WriteFileAtomic(path, raw); err != nil {
		return fmt.Errorf("skriveri: cannot write term %q in taxonomy %q: %w", term.Slug, term.Taxonomy, err)
	}
	s.mu.Lock()
	idx.putTerm(&termRecord{term: p.term, path: path, raw: raw, kept: p.kept})
	delete(idx.problems, path)
	idx.warn(path, p.warnings...)
	s.mu.Unlock()
	t.CreatedAt, t.UpdatedAt = term.CreatedAt, term.UpdatedAt
	s.noteOwn(path)
	s.changed()
	s.written(ctx, path)
	return nil
}

func (r termRepo) Delete(ctx context.Context, taxonomy, slug string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s := r.s
	if s.noEntries {
		return errTermsNoEntries
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	rec, ok := s.idx.terms[taxonomy][slug]
	if err := s.checkTermVersion(ctx, rec); err != nil {
		return err
	}
	if !ok {
		return &storage.NotFoundError{Kind: "term", Key: taxonomy + "/" + slug}
	}
	if err := os.Remove(rec.path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("skriveri: cannot delete term %q of taxonomy %q: %w", slug, taxonomy, err)
	}
	s.mu.Lock()
	delete(s.idx.terms[taxonomy], slug)
	delete(s.idx.problems, rec.path)
	s.mu.Unlock()
	s.noteOwn(rec.path)
	s.changed()
	s.written(ctx, rec.path)
	return nil
}
