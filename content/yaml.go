package content

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/caskstack/skriveri/internal/durable"
)

// DecodeStrict decodes YAML into v, rejecting unknown keys, as Skriveri
// reads its configuration files. An empty document is not an error.
func DecodeStrict(data []byte, v any) error {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(v); err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	return nil
}

// EncodeYAML encodes v with two-space indentation, as Skriveri writes its
// configuration files.
func EncodeYAML(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// ParseCollection parses a collection definition. The handle comes from
// the caller (the file name), not the YAML. Unknown keys are an error. It
// returns a *ConfigError.
func ParseCollection(handle string, data []byte) (*Collection, error) {
	c := &Collection{}
	if err := DecodeStrict(data, c); err != nil {
		return nil, &ConfigError{Kind: "collection", Handle: handle, Err: err}
	}
	c.Handle = handle
	if err := c.Check(); err != nil {
		return nil, err
	}
	return c, nil
}

// EncodeYAML returns the collection's YAML definition. Keys appear in a
// fixed order, so parsing and re-encoding a file reproduces it.
func (c *Collection) EncodeYAML() ([]byte, error) {
	if err := c.Check(); err != nil {
		return nil, err
	}
	return EncodeYAML(c)
}

// ParseBlueprint parses a blueprint definition. The handle comes from the
// caller (the file name), not the YAML. Unknown keys are an error. It checks
// the blueprint's structure but not its field types; call
// [Blueprint.Check] with a registry for that. It returns a *ConfigError.
func ParseBlueprint(handle string, data []byte) (*Blueprint, error) {
	b := &Blueprint{}
	if err := DecodeStrict(data, b); err != nil {
		return nil, &ConfigError{Kind: "blueprint", Handle: handle, Err: err}
	}
	b.Handle = handle
	if err := b.Check(nil); err != nil {
		return nil, err
	}
	return b, nil
}

// EncodeYAML returns the blueprint's YAML definition. Keys appear in a
// fixed order (config keys sorted), so parsing and re-encoding a file
// reproduces it.
func (b *Blueprint) EncodeYAML() ([]byte, error) {
	if err := b.Check(nil); err != nil {
		return nil, err
	}
	return EncodeYAML(b)
}

// handleFromPath returns a file's name without its extension.
func handleFromPath(path string) string {
	base := filepath.Base(path)
	return strings.TrimSuffix(base, filepath.Ext(base))
}

func withFile(err error, path string) error {
	var cerr *ConfigError
	if errors.As(err, &cerr) {
		cerr.File = path
	}
	return err
}

// LoadCollection reads a collection definition from a YAML file, taking the
// handle from the file name. It returns a *ConfigError naming the file.
func LoadCollection(path string) (*Collection, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, &ConfigError{Kind: "collection", Handle: handleFromPath(path), File: path, Err: err}
	}
	c, err := ParseCollection(handleFromPath(path), data)
	return c, withFile(err, path)
}

// SaveCollection writes a collection definition to a YAML file atomically.
func SaveCollection(path string, c *Collection) error {
	data, err := c.EncodeYAML()
	if err != nil {
		return withFile(err, path)
	}
	if err := WriteFileAtomic(path, data); err != nil {
		return &ConfigError{Kind: "collection", Handle: c.Handle, File: path, Err: err}
	}
	return nil
}

// LoadBlueprint reads a blueprint definition from a YAML file, taking the
// handle from the file name. It returns a *ConfigError naming the file.
func LoadBlueprint(path string) (*Blueprint, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, &ConfigError{Kind: "blueprint", Handle: handleFromPath(path), File: path, Err: err}
	}
	b, err := ParseBlueprint(handleFromPath(path), data)
	return b, withFile(err, path)
}

// SaveBlueprint writes a blueprint definition to a YAML file atomically.
func SaveBlueprint(path string, b *Blueprint) error {
	data, err := b.EncodeYAML()
	if err != nil {
		return withFile(err, path)
	}
	if err := WriteFileAtomic(path, data); err != nil {
		return &ConfigError{Kind: "blueprint", Handle: b.Handle, File: path, Err: err}
	}
	return nil
}

// WriteFileAtomic writes data to path by writing a temporary file in the
// same directory and renaming it into place, so readers never see a
// partial file. It syncs the file before the rename and the directory
// after it, so the new file survives a crash. It creates the directory if
// needed. The temporary file's
// name starts with ".skriveri-" so directory watchers can ignore it.
func WriteFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".skriveri-*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	ok := false
	defer func() {
		if !ok {
			tmp.Close()
			os.Remove(name)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(name, 0o644); err != nil {
		return err
	}
	if err := os.Rename(name, path); err != nil {
		return err
	}
	ok = true
	return durable.SyncDir(dir)
}

// fieldYAML is a field as a blueprint file writes it: Field's own keys,
// then its child fields and sets. Field keeps them out of its own YAML so
// that a form field, which inlines Field, keeps its own "fields".
type fieldYAML struct {
	Field  `yaml:",inline"`
	Fields []fieldYAML `yaml:"fields,omitempty"`
	Sets   []setYAML   `yaml:"sets,omitempty"`
}

// setYAML is a replicator set as a blueprint file writes it.
type setYAML struct {
	Handle       string      `yaml:"handle"`
	Display      string      `yaml:"display,omitempty"`
	Instructions string      `yaml:"instructions,omitempty"`
	Fields       []fieldYAML `yaml:"fields,omitempty"`
}

// blueprintYAML is a blueprint as its file writes it.
type blueprintYAML struct {
	Title   string      `yaml:"title,omitempty"`
	Imports []string    `yaml:"imports,omitempty"`
	Fields  []fieldYAML `yaml:"fields,omitempty"`
}

func toFieldsYAML(fields []Field) []fieldYAML {
	if len(fields) == 0 {
		return nil
	}
	out := make([]fieldYAML, len(fields))
	for i, f := range fields {
		y := fieldYAML{Field: f, Fields: toFieldsYAML(f.Fields)}
		y.Field.Fields, y.Field.Sets = nil, nil
		for _, s := range f.Sets {
			y.Sets = append(y.Sets, setYAML{Handle: s.Handle, Display: s.Display, Instructions: s.Instructions, Fields: toFieldsYAML(s.Fields)})
		}
		out[i] = y
	}

	return out
}

func fromFieldsYAML(fields []fieldYAML) []Field {
	if len(fields) == 0 {
		return nil
	}
	out := make([]Field, len(fields))
	for i, y := range fields {
		f := y.Field
		f.Fields = fromFieldsYAML(y.Fields)
		f.Sets = nil
		for _, s := range y.Sets {
			f.Sets = append(f.Sets, FieldSet{Handle: s.Handle, Display: s.Display, Instructions: s.Instructions, Fields: fromFieldsYAML(s.Fields)})
		}
		out[i] = f
	}

	return out
}

// MarshalYAML writes the blueprint's title and fields, with each field's
// child fields under "fields" and a replicator's sets under "sets", at
// every depth, in a fixed key order.
func (b Blueprint) MarshalYAML() (any, error) {
	return blueprintYAML{Title: b.Title, Imports: b.Imports, Fields: toFieldsYAML(b.Fields)}, nil
}

// UnmarshalYAML reads a blueprint written by MarshalYAML. Under
// [DecodeStrict], unknown keys are refused at every depth.
func (b *Blueprint) UnmarshalYAML(unmarshal func(any) error) error {
	var y blueprintYAML
	if err := unmarshal(&y); err != nil {
		return err
	}
	b.Title = y.Title
	b.Imports = y.Imports
	b.Fields = fromFieldsYAML(y.Fields)

	return nil
}
