package content

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Limits of the upload type.
const (
	// defaultMaxFiles is the number of files an upload field takes when it
	// has no max_files.
	defaultMaxFiles = 1
	// maxMaxFiles is the largest max_files an upload field may have.
	maxMaxFiles = 20
)

// uploadKeys are the keys of a stored file.
var uploadKeys = []string{"name", "size", "type", "path"}

// formUploadType is one or more uploaded files. The content package never
// touches files: the service layer checks and stores them, and then gives
// Normalize the list of what it kept, each a map of
//
//	name  the file's name as the visitor sent it, without a path
//	size  its size in bytes
//	type  its media type, such as "application/pdf"
//	path  an asset path, only for a file moved to the assets (store: true)
//
// Normalize checks the shape and the field's config, and returns the list
// with size as an int64: []map[string]any, which survives YAML and JSON.
// Files do not arrive as form strings, so Coerce returns nil, and Fake
// returns nil. Config: max_files (default 1, at most 20), max_size (bytes,
// per file), extensions (lowercase, without dots), store (true or false),
// folder (an asset folder for stored files).
type formUploadType struct{}

func (formUploadType) Name() string { return "upload" }

func (formUploadType) Input() bool { return true }

// maxFiles returns the field's max_files.
func (formUploadType) maxFiles(f Field) int64 {
	if v, ok := configInt(f, "max_files"); ok && v > 0 {
		return v
	}

	return defaultMaxFiles
}

func (formUploadType) CheckConfig(f Field) error {
	if err := checkFormConfig(f, true, "max_files", "max_size", "extensions", "store", "folder", "random_names"); err != nil {
		return err
	}
	if v, ok := f.Config["max_files"]; ok && v != nil {
		n, isInt := toInt64(v)
		if !isInt || n < 1 || n > maxMaxFiles {
			return fmt.Errorf(`config "max_files" must be a whole number from 1 to %d; got %s`, maxMaxFiles, got(v))
		}
	}
	if err := checkConfigInt(f, "max_size", true); err != nil {
		return fmt.Errorf(`config "max_size" must be a positive whole number of bytes, such as 5242880 for 5 MB; got %s`, got(f.Config["max_size"]))
	}
	if v, ok := f.Config["extensions"]; ok && v != nil {
		exts, bad := toStringList(v)
		if bad != 0 || len(exts) == 0 {
			return fmt.Errorf(`config "extensions" must be a list of file extensions in lower case without dots, such as ["pdf", "png"]; got %s`, got(v))
		}
		for _, e := range exts {
			if !validUploadExtension(e) {
				return fmt.Errorf(`config "extensions" holds %q: write an extension in lower case without a dot, such as "pdf"`, e)
			}
			if IsActiveContentExtension(e) {
				return fmt.Errorf(`config "extensions" holds %q, which a form never takes from visitors: a file of that type runs in a browser or on a server (active content), and uploads are served from the site's own origin. Leave it out; never allowed are %s`, e, strings.Join(activeContentExtensions, ", "))
			}
		}
	}
	if err := checkConfigBool(f, "store"); err != nil {
		return err
	}
	if err := checkConfigBool(f, "random_names"); err != nil {
		return err
	}
	if v, ok := f.Config["folder"]; ok && v != nil {
		s, isString := v.(string)
		if !isString {
			return fmt.Errorf(`config "folder" must be an asset folder, such as "forms/cv"; got %s`, got(v))
		}
		if err := CheckAssetPath(s, "folder", true); err != nil {
			return fmt.Errorf(`config "folder": %v`, err)
		}
	}

	return nil
}

// validUploadExtension reports whether e is lower case letters and digits.
func validUploadExtension(e string) bool {
	if e == "" || len(e) > 16 {
		return false
	}
	for _, c := range e {
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') {
			return false
		}
	}

	return true
}

func (t formUploadType) Describe(f Field) string {
	n := t.maxFiles(f)
	d := "a list of the uploaded files, each with name, size, type, and optionally path"
	if n == 1 {
		d += ", one file at most"
	} else {
		d += fmt.Sprintf(", at most %d files", n)
	}
	if exts, bad := toStringList(f.Config["extensions"]); bad == 0 && len(exts) > 0 {
		d += ", of type " + strings.Join(exts, ", ")
	}

	return d
}

// uploadFile reads one file of the list.
func uploadFile(f Field, i int, item any) (map[string]any, *FieldError) {
	bad := func(rule, format string, args ...any) (map[string]any, *FieldError) {
		return nil, Invalid(rule, "file %d: "+format, append([]any{i}, args...)...).With("item", i)
	}
	m, ok := item.(map[string]any)
	if !ok {
		if ms, isStrings := item.(map[string]string); isStrings {
			m = make(map[string]any, len(ms))
			for k, v := range ms {
				m[k] = v
			}
		} else {
			return bad("type", "must be an object with name, size, type, and optionally path; got %s", got(item))
		}
	}
	for k := range m {
		if !inList(uploadKeys, k) {
			return bad("type", "has an unknown key %q: use name, size, type, and path", k)
		}
	}
	out := make(map[string]any, 4)
	name, ok := m["name"].(string)
	if !ok || name == "" {
		return bad("type", "needs a name, the file's name as text; got %s", got(m["name"]))
	}
	if utf8.RuneCountInString(name) > 255 || strings.ContainsAny(name, `/\`) || strings.ContainsFunc(name, unicode.IsControl) || !utf8.ValidString(name) {
		return bad("type", "name %s must be at most 255 characters, without a path or control characters", got(name))
	}
	out["name"] = name
	size, ok := toInt64(m["size"])
	if _, isBool := m["size"].(bool); !ok || size < 0 || isBool {
		return bad("type", "needs a size, a whole number of bytes; got %s", got(m["size"]))
	}
	out["size"] = size
	if max, ok := configInt(f, "max_size"); ok && size > max {
		return bad("file_size", "%q is %d bytes; the most allowed is %d", name, size, max)
	}
	mime, ok := m["type"].(string)
	if !ok || mime == "" || utf8.RuneCountInString(mime) > 255 || strings.ContainsFunc(mime, unicode.IsControl) {
		return bad("type", "needs a type, the file's media type such as \"application/pdf\"; got %s", got(m["type"]))
	}
	out["type"] = mime
	if v, has := m["path"]; has && v != nil {
		p, ok := v.(string)
		if !ok {
			return bad("type", "path must be an asset path; got %s", got(v))
		}
		if err := CheckAssetPath(p, "path", false); err != nil {
			return bad("type", "%v", err)
		}
		out["path"] = p
	}
	if ext := strings.ToLower(AssetExtension(name)); IsActiveContentExtension(ext) {
		return nil, Invalid("file_type", "file %d: %q is active content (%s), which a form never takes from visitors: upload a file of another type%s", i, name, ext, allowedUploadTypes(f)).With("item", i).With("extension", ext)
	}
	if exts, bad := toStringList(f.Config["extensions"]); bad == 0 && len(exts) > 0 {
		ext := strings.ToLower(AssetExtension(name))
		if !inList(exts, ext) {
			return nil, Invalid("file_type", "file %d: %q must be one of the types %s", i, name, quoteList(exts)).With("item", i).With("extensions", exts)
		}
	}

	return out, nil
}

// allowedUploadTypes words the field's own extensions for an error, or
// nothing when it has none.
func allowedUploadTypes(f Field) string {
	if exts, bad := toStringList(f.Config["extensions"]); bad == 0 && len(exts) > 0 {
		return ", one of " + quoteList(exts)
	}

	return ""
}

func (t formUploadType) Normalize(f Field, v any) (any, error) {
	if m, ok := v.(map[string]any); ok {
		// One file given without its list.
		v = []any{m}
	}
	items, ok := listItems(v)
	if !ok {
		return nil, Invalid("type", "must be %s; got %s", t.Describe(f), got(v))
	}
	if max := t.maxFiles(f); int64(len(items)) > max {
		return nil, Invalid("max_files", "must have at most %d files; got %d", max, len(items)).With("max", max)
	}
	out := make([]map[string]any, 0, len(items))
	for i, it := range items {
		file, fe := uploadFile(f, i, it)
		if fe != nil {
			return nil, fe
		}
		out = append(out, file)
	}

	return out, nil
}

func (t formUploadType) Schema(f Field) map[string]any {
	props := map[string]any{
		"name": map[string]any{"type": "string", "maxLength": 255},
		"size": map[string]any{"type": "integer", "minimum": 0},
		"type": map[string]any{"type": "string"},
		"path": map[string]any{"type": "string"},
	}

	return map[string]any{
		"type":     "array",
		"maxItems": t.maxFiles(f),
		"items": map[string]any{
			"type":                 "object",
			"properties":           props,
			"required":             []string{"name", "size", "type"},
			"additionalProperties": false,
		},
	}
}

// Coerce returns nil: files do not arrive as form strings, and the service
// layer builds the value from the files it stored.
func (formUploadType) Coerce(f Field, raw []string) any { return nil }

// Display lists the files' names, joined with ", ".
func (formUploadType) Display(f Field, v any) string {
	items, ok := listItems(v)
	if !ok {
		return displayFormValue(v)
	}
	names := make([]string, 0, len(items))
	for _, it := range items {
		if m, ok := it.(map[string]any); ok {
			if s, ok := m["name"].(string); ok {
				names = append(names, s)
			}
		}
	}

	return strings.Join(names, ", ")
}

// Fake returns nil: a fake submission has no files.
func (formUploadType) Fake(f Field, r *rand.Rand) any { return nil }
