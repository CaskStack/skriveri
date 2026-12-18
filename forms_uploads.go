package skriveri

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/oklog/ulid/v2"
	"go.laravel.com/config"
	disks "go.laravel.com/storage"

	"github.com/caskstack/skriveri/content"
)

// Files visitors upload to a form are kept on a private storage disk
// ([Config.FormsUploadsDisk]) until they are a day old, so the form's
// connections can attach them, and the fields that say store: true have
// them copied into the assets.
//
// A file is kept at <uploads path>/<form>/<submission id>/<n>-<safe name>:
// the form's handle and the submission's ULID are checked before they are
// used, n counts the submission's files in the order of the form's upload
// fields, and the name is the visitor's, made safe as an asset's is.
// Nothing else of what a visitor sends is part of a path.

// diskUploads is the uploads storage: the formUploads of a CMS whose files
// are kept on a storage disk.
type diskUploads struct {
	c *CMS
}

// uploadsUnavailable returns an error matching [ErrUploadsUnavailable].
func uploadsUnavailable(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrUploadsUnavailable, fmt.Sprintf(format, args...))
}

// disk returns the uploads disk of the application in ctx. It refuses a
// disk that does not exist, and one with public URLs, which would put
// visitors' files within anyone's reach.
func (u *diskUploads) disk(ctx context.Context) (disk *disks.Disk, err error) {
	c := u.c
	defer func() {
		if recover() != nil {
			disk, err = nil, errNoApplication
		}
	}()
	if err := c.checkUploadsDisk(ctx); err != nil {
		return nil, err
	}

	return disks.From(ctx).Disk(c.cfg.FormsUploadsDisk), nil
}

// checkUploadsDisk returns an error matching [ErrUploadsUnavailable] when
// the uploads disk does not exist or has public URLs.
func (c *CMS) checkUploadsDisk(ctx context.Context) error {
	cfg := config.From(ctx)
	if _, ok := cfg.Filesystems.Disks[c.cfg.FormsUploadsDisk]; !ok {
		names := make([]string, 0, len(cfg.Filesystems.Disks))
		for name := range cfg.Filesystems.Disks {
			names = append(names, name)
		}
		slices.Sort(names)

		return uploadsUnavailable("there is no storage disk named %q for the files visitors upload to forms (SKRIVERI_FORMS_UPLOADS_DISK): set it to one of the application's disks (%s), such as local", c.cfg.FormsUploadsDisk, strings.Join(names, ", "))
	}
	disk := disks.From(ctx).Disk(c.cfg.FormsUploadsDisk)
	if _, err := disk.URL(ctx, path.Join(c.cfg.FormsUploadsPath, "probe")); err == nil {
		return uploadsUnavailable("the uploads disk %q (SKRIVERI_FORMS_UPLOADS_DISK) has public URLs, so what visitors upload would be open to anyone who has a file's address: use a private disk, such as local", c.cfg.FormsUploadsDisk)
	}

	return nil
}

// dir returns where a submission's files are, below the uploads path. It
// refuses a form handle or an ID that is not one, so no other text is ever
// part of a path.
func (u *diskUploads) dir(form, id string) (string, error) {
	if !content.ValidHandle(form) {
		return "", fmt.Errorf("skriveri: %q is not a form handle, so no files are kept under it: %s", form, content.HandleRule)
	}
	if id == "" {
		return path.Join(u.c.cfg.FormsUploadsPath, form), nil
	}
	if !content.ValidID(id) {
		return "", fmt.Errorf("skriveri: %q is not a submission ID, so no files are kept under it: use a 26-character upper-case ULID", id)
	}

	return path.Join(u.c.cfg.FormsUploadsPath, form, id), nil
}

// keptName is the name of the n-th file of a submission on the disk.
func keptName(n int, name string) string {
	safe := content.SafeAssetName(name)
	if safe == "" {
		safe = "file"
		if ext := content.AssetExtension(name); ext != "" {
			safe += "." + ext
		}
	}

	return fmt.Sprintf("%d-%s", n, safe)
}

// limitedCount counts what is read from a reader that is cut one byte past
// a limit, so a file bigger than it said can be told.
type limitedCount struct {
	r io.Reader
	n int64
}

func (l *limitedCount) Read(p []byte) (int, error) {
	n, err := l.r.Read(p)
	l.n += int64(n)

	return n, err
}

// keep writes a submission's files to the disk, in the order of the
// uploads, and returns their values. A failure deletes what was written.
func (u *diskUploads) keep(ctx context.Context, form *content.Form, id string, uploads []pendingUpload) (map[string][]map[string]any, error) {
	dir, err := u.dir(form.Handle, id)
	if err != nil {
		return nil, err
	}
	disk, err := u.disk(ctx)
	if err != nil {
		return nil, err
	}
	max := u.c.cfg.FormsUploadMaxSize
	out := map[string][]map[string]any{}
	n := 0
	for _, up := range uploads {
		for _, f := range up.Files {
			n++
			size, err := u.write(ctx, disk, path.Join(dir, keptName(n, f.Name)), f, max)
			if err != nil {
				_ = disk.DeleteDirectory(ctx, dir)
				return nil, err
			}
			out[up.Field.Handle] = append(out[up.Field.Handle], map[string]any{"name": f.Name, "size": size, "type": content.AssetMIME(content.AssetExtension(f.Name))})
		}
	}

	return out, nil
}

// write copies one visitor's file to the disk and returns how many bytes it
// was, counted as it was written, not as the caller said.
func (u *diskUploads) write(ctx context.Context, disk *disks.Disk, p string, f FormFile, max int64) (int64, error) {
	if f.Open == nil {
		return 0, fmt.Errorf("skriveri: the file %q uploaded to a form cannot be opened: its FormFile has no Open function", f.Name)
	}
	r, err := f.Open()
	if err != nil {
		return 0, fmt.Errorf("skriveri: cannot open the file %q uploaded to a form: %w", f.Name, err)
	}
	defer r.Close()
	counted := &limitedCount{r: io.LimitReader(r, max+1)}
	if err := disk.WriteStream(ctx, p, counted); err != nil {
		return 0, uploadsUnavailable("the file %q could not be written to the uploads disk %q (SKRIVERI_FORMS_UPLOADS_DISK): %v", f.Name, u.c.cfg.FormsUploadsDisk, err)
	}
	if counted.n > max {
		return 0, fmt.Errorf("skriveri: the file %q is larger than the %s a form takes (SKRIVERI_FORMS_UPLOAD_MAX_SIZE)", f.Name, formatBytes(max))
	}

	return counted.n, nil
}

// uploadRef is one kept file as a submission's data lists it.
type uploadRef struct {
	field content.FormField
	// index is the file's place in its field's list.
	index int
	// n is the file's number among all the submission's files.
	n    int
	item map[string]any
}

// uploadRefs lists a submission's uploaded files, in the order they were kept.
func (c *CMS) uploadRefs(form *content.Form, s *content.Submission) []uploadRef {
	var out []uploadRef
	n := 0
	for _, ff := range form.InputFields(c.forms.types) {
		if ff.Type != uploadFieldType {
			continue
		}
		for i, item := range uploadItems(s.Data[ff.Handle]) {
			n++
			out = append(out, uploadRef{field: ff, index: i, n: n, item: item})
		}
	}

	return out
}

// uploadItems reads an upload field's value as a list of maps.
func uploadItems(v any) []map[string]any {
	switch list := v.(type) {
	case []map[string]any:
		return list
	case []any:
		out := make([]map[string]any, 0, len(list))
		for _, it := range list {
			if m, ok := it.(map[string]any); ok {
				out = append(out, m)
			}
		}

		return out
	}

	return nil
}

func itemName(item map[string]any) string {
	s, _ := item["name"].(string)

	return s
}

// finalize copies the files of the fields that say store: true into the
// assets, below the field's folder (forms/<form> unless it says), and
// returns those fields' values with the assets' paths. The files stay on
// the uploads disk, for the connections, until they are a day old. When a
// field's files cannot be stored, the values of the fields stored before it
// are returned with the error, so their paths are kept and a second
// finalize does not copy them again.
func (u *diskUploads) finalize(ctx context.Context, form *content.Form, s *content.Submission) (map[string][]map[string]any, error) {
	dir, err := u.dir(form.Handle, s.ID)
	if err != nil {
		return nil, err
	}
	refs := u.c.uploadRefs(form, s)
	var disk *disks.Disk
	out := map[string][]map[string]any{}
	for _, ff := range form.InputFields(u.c.forms.types) {
		if ff.Type != uploadFieldType || !uploadStore(ff.Field) {
			continue
		}
		var todo []uploadRef
		for _, r := range refs {
			if r.field.Handle == ff.Handle {
				todo = append(todo, r)
			}
		}
		if len(todo) == 0 {
			continue
		}
		if disk == nil {
			if disk, err = u.disk(ctx); err != nil {
				return out, err
			}
		}
		stored, err := u.storeField(ctx, disk, dir, form, ff, todo)
		if err != nil {
			return out, err
		}
		out[ff.Handle] = stored
	}

	return out, nil
}

// storeField copies one upload field's files into the assets, never
// overwriting, and returns the field's value with their paths. A file that
// already has a path is left as it is.
func (u *diskUploads) storeField(ctx context.Context, disk *disks.Disk, dir string, form *content.Form, ff content.FormField, refs []uploadRef) ([]map[string]any, error) {
	folder := cmp.Or(configString(ff.Config["folder"]), "forms/"+form.Handle)
	var uploads []AssetUpload
	var which []int
	var open []io.Closer
	defer func() {
		for _, c := range open {
			c.Close()
		}
	}()
	for i, r := range refs {
		if p, _ := r.item["path"].(string); p != "" {
			continue
		}
		f, err := disk.ReadStream(ctx, path.Join(dir, keptName(r.n, itemName(r.item))))
		if err != nil {
			return nil, fmt.Errorf("skriveri: the file %q of field %q was not found on the uploads disk, which keeps files for %s: %w", itemName(r.item), ff.Handle, uploadsKeepTime, err)
		}
		open = append(open, f)
		name := content.SafeAssetName(itemName(r.item))
		if name == "" {
			name = "file." + content.AssetExtension(itemName(r.item))
		}
		if uploadRandomNames(ff.Field) {
			var b [8]byte
			if _, err := rand.Read(b[:]); err != nil {
				return nil, fmt.Errorf("skriveri: naming the file %q of field %q: %w", itemName(r.item), ff.Handle, err)
			}
			name = hex.EncodeToString(b[:]) + "-" + name
		}
		uploads = append(uploads, AssetUpload{Name: name, Content: f})
		which = append(which, i)
	}
	value := make([]map[string]any, len(refs))
	for i, r := range refs {
		value[i] = make(map[string]any, len(r.item)+1)
		for k, v := range r.item {
			value[i][k] = v
		}
	}
	if len(uploads) == 0 {
		return value, nil
	}
	stored, err := u.c.storeAssets(ctx, folder, uploads, false)
	if err != nil {
		return nil, fmt.Errorf("skriveri: storing the files of field %q in the assets folder %q: %w", ff.Handle, folder, err)
	}
	for i, a := range stored {
		value[which[i]]["path"] = a.Path
	}

	return value, nil
}

// configString reads a config value that is a string.
func configString(v any) string {
	s, _ := v.(string)

	return s
}

// files returns the files kept for a submission that are still on the
// disk, for a delivery.
func (u *diskUploads) files(ctx context.Context, form *content.Form, s *content.Submission) ([]SubmissionFile, error) {
	refs := u.c.uploadRefs(form, s)
	if len(refs) == 0 {
		return nil, nil
	}
	dir, err := u.dir(form.Handle, s.ID)
	if err != nil {
		return nil, err
	}
	disk, err := u.disk(ctx)
	if err != nil {
		return nil, err
	}
	var out []SubmissionFile
	for _, r := range refs {
		p := path.Join(dir, keptName(r.n, itemName(r.item)))
		ok, err := disk.Exists(ctx, p)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		size := int64(0)
		switch v := r.item["size"].(type) {
		case int64:
			size = v
		case int:
			size = int64(v)
		case float64:
			size = int64(v)
		}
		typ, _ := r.item["type"].(string)
		out = append(out, SubmissionFile{
			Field: r.field.Handle,
			Name:  itemName(r.item),
			Size:  size,
			Type:  typ,
			Open: func() (io.ReadCloser, error) {
				f, err := disk.ReadStream(ctx, p)
				if err != nil {
					return nil, err
				}

				return f, nil
			},
		})
	}

	return out, nil
}

// discard deletes a submission's files.
func (u *diskUploads) discard(ctx context.Context, form, id string) error {
	dir, err := u.dir(form, id)
	if err != nil {
		return err
	}
	if id == "" {
		return errors.New("skriveri: discarding a submission's files needs its ID")
	}
	disk, err := u.disk(ctx)
	if err != nil {
		return err
	}

	return disk.DeleteDirectory(ctx, dir)
}

// discardForm deletes every file kept for a form.
func (u *diskUploads) discardForm(ctx context.Context, form string) error {
	dir, err := u.dir(form, "")
	if err != nil {
		return err
	}
	disk, err := u.disk(ctx)
	if err != nil {
		return err
	}

	return disk.DeleteDirectory(ctx, dir)
}

// expire deletes the files of the form's submissions made before cutoff, as
// their IDs say, except those of the submissions in keep, and returns how
// many files it deleted.
func (u *diskUploads) expire(ctx context.Context, form string, cutoff time.Time, keep map[string]bool) (int, error) {
	dir, err := u.dir(form, "")
	if err != nil {
		return 0, err
	}
	disk, err := u.disk(ctx)
	if err != nil {
		return 0, err
	}
	exists, err := disk.DirectoryExists(ctx, dir)
	if err != nil || !exists {
		return 0, err
	}
	var old []string
	for d, err := range disk.Directories(ctx, dir) {
		if err != nil {
			return 0, err
		}
		id := path.Base(d)
		if !content.ValidID(id) || keep[id] {
			continue
		}
		parsed, err := ulid.ParseStrict(id)
		if err != nil {
			continue
		}
		if ulid.Time(parsed.Time()).Before(cutoff) {
			old = append(old, id)
		}
	}
	deleted := 0
	for _, id := range old {
		p := path.Join(dir, id)
		for _, err := range disk.AllFiles(ctx, p) {
			if err == nil {
				deleted++
			}
		}
		if err := disk.DeleteDirectory(ctx, p); err != nil {
			return deleted, err
		}
	}

	return deleted, nil
}

// expireOrphans deletes the files of the submissions made before cutoff, as
// their IDs say, of every form that has a directory on the disk and is not
// in live, and then the form's directory when nothing is left in it. The
// handle of a directory that is not one is left alone.
func (u *diskUploads) expireOrphans(ctx context.Context, live []string, cutoff time.Time) (int, error) {
	base := u.c.cfg.FormsUploadsPath
	disk, err := u.disk(ctx)
	if err != nil {
		return 0, err
	}
	exists, err := disk.DirectoryExists(ctx, base)
	if err != nil || !exists {
		return 0, err
	}
	var orphans []string
	for d, err := range disk.Directories(ctx, base) {
		if err != nil {
			return 0, err
		}
		handle := path.Base(d)
		if content.ValidHandle(handle) && !slices.Contains(live, handle) {
			orphans = append(orphans, handle)
		}
	}
	deleted := 0
	for _, handle := range orphans {
		n, err := u.expire(ctx, handle, cutoff, nil)
		deleted += n
		if err != nil {
			return deleted, err
		}
		left := false
		for _, err := range disk.Directories(ctx, path.Join(base, handle)) {
			if err != nil {
				return deleted, err
			}
			left = true
			break
		}
		if !left {
			if err := disk.DeleteDirectory(ctx, path.Join(base, handle)); err != nil {
				return deleted, err
			}
		}
	}

	return deleted, nil
}

// uploadsProblems reports, for [CMS.Problems], an uploads disk that cannot
// be used while forms take files: one that does not exist, or has public
// URLs. It reports nothing when no form has an upload field, or ctx carries
// no application.
func (c *CMS) uploadsProblems(ctx context.Context, forms []*content.Form) (out []Problem) {
	any := false
	for _, f := range forms {
		if len(c.formUploadFields(f)) > 0 {
			any = true
			break
		}
	}
	if !any {
		return nil
	}
	defer func() {
		if recover() != nil {
			out = nil
		}
	}()
	err := c.checkUploadsDisk(ctx)
	if err == nil {
		return nil
	}

	return []Problem{{
		Path:    fmt.Sprintf("storage disk %s, directory %s", c.cfg.FormsUploadsDisk, c.cfg.FormsUploadsPath),
		Kind:    ProblemInvalid,
		Message: err.Error(),
	}}
}
