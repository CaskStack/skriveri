package skriveri

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/caskstack/skriveri/content"
)

// Files visitors upload to a form. The pipeline checks what it can check
// without storing anything (how many, how big, what type, and whether the
// content is what the extension says), and leaves keeping the files to the
// formUploads seam.

// FormFile is a file a visitor sent with a submission.
type FormFile struct {
	// Name is the file's name as the visitor sent it. It is cleaned before
	// it is used: a path is cut off, and control characters are dropped.
	Name string
	// Size is the file's size in bytes.
	Size int64
	// Open opens the file's contents. It may be called more than once.
	Open func() (io.ReadCloser, error)
}

// uploadFieldType is the name of the form field type that takes files.
const uploadFieldType = "upload"

// pendingUpload is the files of one upload field, checked and waiting to
// be kept.
type pendingUpload struct {
	// Field is the upload field.
	Field content.FormField
	// Files are its files, with cleaned names, in the order they came.
	Files []FormFile
}

// formUploads keeps the files visitors upload to forms. The pipeline calls
// it at the steps that need files stored; the default refuses files.
type formUploads interface {
	// keep stores a submission's files temporarily (step 8) and returns
	// what to store in the submission's data, by upload field handle: for
	// each file, its name, size, and type.
	keep(ctx context.Context, form *content.Form, submissionID string, uploads []pendingUpload) (map[string][]map[string]any, error)
	// finalize moves the files of fields that say store: true into the
	// assets (step 10) and returns the fields' values with the assets'
	// paths, by field handle. The other files stay available to the
	// connections. With an error it still returns the values of the fields
	// whose files were moved, so they are not moved twice.
	finalize(ctx context.Context, form *content.Form, s *content.Submission) (map[string][]map[string]any, error)
	// discard deletes a submission's temporary files.
	discard(ctx context.Context, form, submissionID string) error
	// discardForm deletes every temporary file of a form.
	discardForm(ctx context.Context, form string) error
	// expire deletes the form's temporary files older than cutoff, except
	// those of the submissions in keep, and returns how many it deleted.
	expire(ctx context.Context, form string, cutoff time.Time, keep map[string]bool) (int, error)
	// expireOrphans does what expire does for every form that keeps files
	// and is not one of live: the forms that were deleted, or whose files
	// were left by an earlier version. It returns how many files it deleted.
	expireOrphans(ctx context.Context, live []string, cutoff time.Time) (int, error)
}

// uploadsKeepTime is how long temporary files are kept: PruneSubmissions
// deletes older ones.
const uploadsKeepTime = 24 * time.Hour

// ErrUploadsUnavailable is matched by the error that refuses a submission
// with files, as long as files cannot be kept.
var ErrUploadsUnavailable = errors.New("skriveri: uploads are not available")

// unavailableUploads is the default: it refuses files, keeps none, and has
// none to finalize or delete.
type unavailableUploads struct{}

func (unavailableUploads) keep(_ context.Context, form *content.Form, _ string, uploads []pendingUpload) (map[string][]map[string]any, error) {
	handles := make([]string, len(uploads))
	for i, u := range uploads {
		handles[i] = u.Field.Handle
	}

	return nil, fmt.Errorf("%w: form %q received files for %s, but storing uploads is not available yet: remove the upload field from the form until it is", ErrUploadsUnavailable, form.Handle, strings.Join(handles, ", "))
}

func (unavailableUploads) finalize(context.Context, *content.Form, *content.Submission) (map[string][]map[string]any, error) {
	return nil, nil
}

func (unavailableUploads) discard(context.Context, string, string) error { return nil }

func (unavailableUploads) discardForm(context.Context, string) error { return nil }

func (unavailableUploads) expire(context.Context, string, time.Time, map[string]bool) (int, error) {
	return 0, nil
}

func (unavailableUploads) expireOrphans(context.Context, []string, time.Time) (int, error) {
	return 0, nil
}

// cleanUploadName returns a visitor's file name as it is kept: the last
// element of any path, without control characters, and at most 255
// characters, keeping the extension.
func cleanUploadName(name string) string {
	if i := strings.LastIndexAny(name, `/\`); i >= 0 {
		name = name[i+1:]
	}
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == utf8.RuneError {
			return -1
		}
		return r
	}, name)
	name = strings.TrimSpace(name)
	name = strings.TrimLeft(name, ".")
	if name == "" {
		return "file"
	}
	if utf8.RuneCountInString(name) > 255 {
		ext := ""
		if i := strings.LastIndex(name, "."); i > 0 && utf8.RuneCountInString(name[i:]) <= 16 {
			ext = name[i:]
		}
		runes := []rune(name)
		name = string(runes[:255-utf8.RuneCountInString(ext)]) + ext
	}

	return name
}

// formUploadFields returns the form's fields that take files.
func (c *CMS) formUploadFields(form *content.Form) map[string]content.FormField {
	out := map[string]content.FormField{}
	for _, ff := range form.InputFields(c.forms.types) {
		if ff.Type == uploadFieldType {
			out[ff.Handle] = ff
		}
	}

	return out
}

// uploadStore reports whether files of an upload field are moved into the
// assets: the field says store: true.
func uploadStore(f content.Field) bool {
	v, _ := f.Config["store"].(bool)

	return v
}

// uploadRandomNames reports whether the files an upload field moves into the
// assets get a random prefix: the field says random_names: true.
func uploadRandomNames(f content.Field) bool {
	v, _ := f.Config["random_names"].(bool)

	return v
}

// checkUploads checks the files of a submission without storing anything,
// for the fields that apply: how many (max_files), how big (file_size: the
// field's max_size and SKRIVERI_FORMS_UPLOAD_MAX_SIZE), and of what type
// (file_type: the field's extensions, Config.AssetExtensions, and content
// that is what the extension says). It returns the files to keep, by
// field, in form order, and the problems found, and puts a placeholder for
// each file in data, which Form.Validate checks the field's own rules
// with; the placeholders are replaced by what the uploads seam stores.
func (c *CMS) checkUploads(ctx context.Context, form *content.Form, in FormInput, data map[string]any) ([]pendingUpload, []content.FieldError, error) {
	fields := c.formUploadFields(form)
	var problems []content.FieldError
	for _, h := range sortedKeys(in.Files) {
		if _, ok := fields[h]; !ok && len(in.Files[h]) > 0 {
			names := sortedKeys(fields)
			list := "(the form has no upload field)"
			if len(names) > 0 {
				list = strings.Join(names, ", ")
			}
			problems = append(problems, content.FieldError{Field: h, Rule: "unknown", Message: fmt.Sprintf("is not an upload field of form %q; send files only for one of: %s", form.Handle, list)})
		}
	}
	// A visitor cannot post the value of an upload field, such as a path:
	// the files are kept by the service, and the value is made from them.
	for h := range fields {
		if v, ok := data[h]; ok {
			if !content.IsEmpty(v) {
				problems = append(problems, content.FieldError{Field: h, Rule: "type", Message: "is an upload field: send the file itself, not a value in the form's data"})
			}
			delete(data, h)
		}
	}
	visible := map[string]bool{}
	for _, ff := range form.Visible(c.forms.types, data) {
		visible[ff.Handle] = true
	}
	var pending []pendingUpload
	for _, ff := range form.InputFields(c.forms.types) {
		field, ok := fields[ff.Handle]
		if !ok || !visible[ff.Handle] {
			continue
		}
		files := in.Files[ff.Handle]
		if len(files) == 0 {
			continue
		}
		clean := make([]FormFile, len(files))
		placeholders := make([]any, len(files))
		for i, f := range files {
			f.Name = cleanUploadName(f.Name)
			clean[i] = f
			ext := content.AssetExtension(f.Name)
			placeholders[i] = map[string]any{"name": f.Name, "size": f.Size, "type": content.AssetMIME(ext)}
			fes, err := c.checkUpload(ctx, field, i, f, ext)
			if err != nil {
				return nil, nil, err
			}
			problems = append(problems, fes...)
		}
		data[ff.Handle] = placeholders
		pending = append(pending, pendingUpload{Field: field, Files: clean})
	}

	return pending, problems, nil
}

// formUploadExtensions returns the extensions a visitor may upload to a
// form: [Config.AssetExtensions] without the active content types
// ([content.ActiveContentExtensions], such as svg and html), which a
// visitor's file never is, whatever the application allows its editors.
func (c *CMS) formUploadExtensions() []string {
	return slices.DeleteFunc(slices.Clone(c.cfg.AssetExtensions), content.IsActiveContentExtension)
}

// checkUpload checks one file against the global limits: its size, its
// extension, and its content. The field's own limits are checked by its
// type, from the placeholder values.
func (c *CMS) checkUpload(ctx context.Context, field content.FormField, i int, f FormFile, ext string) ([]content.FieldError, error) {
	var out []content.FieldError
	if f.Size > c.cfg.FormsUploadMaxSize {
		out = append(out, content.FieldError{Field: field.Handle, Rule: "file_size", Params: map[string]any{"item": i, "max": c.cfg.FormsUploadMaxSize},
			Message: fmt.Sprintf("file %d: %q is %s; the most a form takes is %s (SKRIVERI_FORMS_UPLOAD_MAX_SIZE)", i, f.Name, formatBytes(f.Size), formatBytes(c.cfg.FormsUploadMaxSize))})
	}
	if allowed := c.formUploadExtensions(); !slices.Contains(allowed, ext) {
		out = append(out, content.FieldError{Field: field.Handle, Rule: "file_type", Params: map[string]any{"item": i, "extensions": allowed},
			Message: fmt.Sprintf("file %d: %q is not a type that may be uploaded: its extension must be one of %s", i, f.Name, strings.Join(allowed, ", "))})

		return out, nil
	}
	if f.Open == nil {
		return nil, fmt.Errorf("skriveri: the file %q uploaded to field %q of a form cannot be opened: its FormFile has no Open function", f.Name, field.Handle)
	}
	r, err := f.Open()
	if err != nil {
		return nil, fmt.Errorf("skriveri: cannot open the file %q uploaded to field %q: %w", f.Name, field.Handle, err)
	}
	defer r.Close()
	head, err := io.ReadAll(io.LimitReader(r, content.AssetSniffLength))
	if err != nil {
		return nil, fmt.Errorf("skriveri: cannot read the file %q uploaded to field %q: %w", f.Name, field.Handle, err)
	}
	if ok, what := content.AssetContentMatches(ext, head); !ok {
		out = append(out, content.FieldError{Field: field.Handle, Rule: "file_type", Params: map[string]any{"item": i},
			Message: fmt.Sprintf("file %d: %q is not %s, as its extension says: upload a file of the type its extension names", i, f.Name, what)})
	}

	return out, nil
}
