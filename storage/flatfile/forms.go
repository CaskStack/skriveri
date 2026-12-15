package flatfile

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// Form definitions: forms/<handle>.yaml. They are configuration, so a
// store opened WithoutEntries reads and writes them as it does global set
// definitions.

// WithFormFieldTypes sets the form field type registry a form is checked
// with when its file is read or saved. Without one, a form's field types
// are not checked, because a form is parsed without a registry (see
// [content.ParseForm]); with one, a form file that fails
// [content.Form.Check] is reported by [Store.Problems] as
// [ProblemInvalid] and stays in use, as a blueprint with an unknown field
// type does, and saving such a form returns a *content.ConfigError.
func WithFormFieldTypes(types *content.FormFieldTypes) Option {
	return func(s *Store) { s.formTypes = types }
}

func (s *Store) formsDir() string { return filepath.Join(s.root, "forms") }

func (s *Store) formPath(handle string) string {
	return filepath.Join(s.formsDir(), handle+".yaml")
}

// scanForms reads the form definitions into idx.
func (s *Store) scanForms(idx *index) error {
	handles, err := yamlFiles(s.formsDir(), "form", idx)
	if err != nil {
		return err
	}
	for _, h := range handles {
		path := s.formPath(h)
		f, err := content.LoadForm(path)
		if err != nil {
			idx.report(path, err)
			continue
		}
		if s.formTypes != nil {
			if err := f.Check(s.formTypes); err != nil {
				// Keep the form so the site keeps working, but report it.
				idx.warn(path, err)
			}
		}
		idx.forms[h] = f
	}

	return nil
}

// formRepo implements storage.FormRepository.
type formRepo struct{ s *Store }

func (r formRepo) All(ctx context.Context) ([]*content.Form, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	r.s.mu.RLock()
	defer r.s.mu.RUnlock()
	out := make([]*content.Form, 0, len(r.s.idx.forms))
	for _, f := range r.s.idx.forms {
		out = append(out, f.Clone())
	}
	slices.SortFunc(out, func(a, b *content.Form) int { return cmp.Compare(a.Handle, b.Handle) })

	return out, nil
}

func (r formRepo) Find(ctx context.Context, handle string) (*content.Form, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	r.s.mu.RLock()
	defer r.s.mu.RUnlock()
	f, ok := r.s.idx.forms[handle]
	if !ok {
		return nil, &storage.NotFoundError{Kind: content.KindForm, Key: handle}
	}

	return f.Clone(), nil
}

func (r formRepo) Save(ctx context.Context, f *content.Form) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if f == nil {
		return errors.New("skriveri: cannot save a nil form")
	}
	s := r.s
	if err := f.Check(s.formTypes); err != nil {
		return err
	}
	data, err := f.EncodeYAML()
	if err != nil {
		return err
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	handle, err := element(f.Handle)
	if err != nil {
		return err
	}
	path := s.formPath(handle)
	before := s.configSnapshot(path)
	if err := content.WriteFileAtomic(path, data); err != nil {
		return &content.ConfigError{Kind: content.KindForm, Handle: f.Handle, File: path, Err: err}
	}

	return s.reloadAfterWrite(ctx, path, before)
}

func (r formRepo) Delete(ctx context.Context, handle string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s := r.s
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if _, ok := s.idx.forms[handle]; !ok {
		return &storage.NotFoundError{Kind: content.KindForm, Key: handle}
	}
	handle, err := element(handle)
	if err != nil {
		return err
	}
	path := s.formPath(handle)
	before := s.configSnapshot(path)
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("skriveri: cannot delete form %q: %w", handle, err)
	}

	return s.reloadAfterWrite(ctx, path, before)
}
