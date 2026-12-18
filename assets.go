package skriveri

import (
	"bufio"
	"cmp"
	"context"
	"errors"
	"fmt"
	"image"
	_ "image/gif" // image.DecodeConfig reads GIF sizes
	_ "image/jpeg"
	_ "image/png"
	"io"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"
	"time"

	"go.laravel.com/config"
	disks "go.laravel.com/storage"

	"github.com/caskstack/skriveri/content"
)

// Assets are files on a Laravel Go storage disk ([Config.AssetsDisk]), below
// a directory of it ([Config.AssetsPath]) that is the assets root. The
// framework's disk is the abstraction: Skriveri adds no file storage
// interface of its own, so assets live on a local directory or in
// S3-compatible storage alike. These methods are the one API to them: the
// control panel, the console commands, and the MCP tools call them and
// nothing else, so a rule added here holds for all three.
//
// Every method takes a context that must carry the application (a
// request's, command's, job's, or test client's), whose disks it uses.
//
// With an actor in the context (see [WithActor]), listing, looking up, and
// finding the references of assets need "view assets"; storing them
// "upload assets", and "manage asset folders" as well to upload into a
// folder that does not exist yet; deleting them "delete assets"; and
// creating and deleting folders "manage asset folders". Otherwise they
// return a *ForbiddenError. AssetsAvailable and AssetURL, which the public
// site uses, are not restricted.

// defaultAssetMaxSize is the most bytes one uploaded file may have unless
// SKRIVERI_ASSET_MAX_SIZE says otherwise: 16 MiB.
const defaultAssetMaxSize = 16 << 20

// MaxUploadFiles is the most files one upload request to the control panel
// may carry.
const MaxUploadFiles = 10

// maxAssetLookups is the most paths one lookup may ask about.
const maxAssetLookups = 100

// Asset is a file below the assets root.
type Asset struct {
	// Alt and Caption are plain text supplied by an editor.
	Alt, Caption string
	// Path is relative to the assets root, with forward slashes, such as
	// "images/cover.jpg": what an assets field stores.
	Path string
	// Name is the file's name, such as "cover.jpg".
	Name string
	// Dir is the folder the file is in, such as "images", or "" for the
	// assets root.
	Dir string
	// URL is the file's public URL, from the disk.
	URL string
	// Size is the file's size in bytes.
	Size int64
	// MIME is the file's content type, from its extension.
	MIME string
	// Kind is content.KindImage, KindVideo, KindAudio, KindDocument, or
	// KindOther.
	Kind string
	// ModifiedAt is when the file last changed, or the zero time when the
	// disk does not say.
	ModifiedAt time.Time
	// Width and Height are a JPEG, PNG, or GIF image's size in pixels, or
	// 0 when not known.
	Width, Height int
}

// IsImage reports whether the asset is an image.
func (a *Asset) IsImage() bool { return a.Kind == content.KindImage }

// AssetFolder is a folder below the assets root.
type AssetFolder struct {
	// Name is the folder's name, such as "2024".
	Name string
	// Path is relative to the assets root, such as "images/2024".
	Path string
}

// AssetListing is what one folder holds.
type AssetListing struct {
	// Dir is the folder's path, or "" for the assets root.
	Dir string
	// Folders are the folders in it, sorted by name.
	Folders []AssetFolder
	// Assets are the files in it, sorted by name.
	Assets []*Asset
}

// AssetUpload is a file to store with [CMS.StoreAssets].
type AssetUpload struct {
	// Name is the file's name as the user gave it, such as "Cover
	// Photo.JPG". It is made safe before use; see content.SafeAssetName.
	Name string
	// Content is the file's bytes. Content that is an io.ReadSeeker, such
	// as an *os.File, is read in place; any other reader is copied to a
	// temporary file first.
	Content io.Reader
}

// The kinds of document an [AssetReference] can be in.
const (
	// ReferenceEntry is an entry.
	ReferenceEntry = "entry"
	// ReferenceGlobal is a global set's values.
	ReferenceGlobal = "global"
	// ReferenceTerm is a term's data.
	ReferenceTerm = "term"
)

// AssetReference is an entry, a global set's values, or a term whose assets
// field uses an asset.
type AssetReference struct {
	// Kind is [ReferenceEntry], [ReferenceGlobal], or [ReferenceTerm].
	Kind string
	// Collection is the entry's collection's handle, and CollectionTitle
	// its title. For a global set they are the set's handle and title, and
	// for a term its taxonomy's.
	Collection, CollectionTitle string
	// ID, Slug, and Title identify the entry; Title is its title field, or
	// its slug. For a global set, all three are the set's handle and Title
	// is its title; for a term, ID and Slug are its slug and Title its
	// title.
	ID, Slug, Title string
	// Field is the definition path of the assets field that holds the
	// path: its handle at the top level, "blocks.image.photo" inside a
	// replicator. FieldDisplay is its display name from the blueprint, or
	// its handle when it has none, behind those of the compound fields it
	// is in ("Blocks / Photo").
	Field, FieldDisplay string
	// Site is the entry's or global values' site: empty for the default
	// site, and otherwise its handle. A term, which every site shares, has
	// none.
	Site string
}

// nodeDisplay names the field a value is for as a person reads it: its
// display name, or its handle, behind the display names of the compound
// fields it is in ("Blocks / Photo").
func nodeDisplay(n content.ValueNode) string {
	var parts []string
	for _, f := range n.Parents {
		parts = append(parts, cmp.Or(f.Display, f.Handle))
	}
	parts = append(parts, cmp.Or(n.Field.Display, n.Field.Handle))

	return strings.Join(parts, " / ")
}

// errNoApplication is returned by the asset methods when their context
// carries no application, whose disks they would use.
var errNoApplication = errors.New("skriveri: the context carries no application, so there is no disk to read assets from: call with a request's, command's, or job's context")

// assetsUnavailable returns an assets_unavailable error.
func assetsUnavailable(format string, args ...any) *content.AssetError {
	return &content.AssetError{Code: content.AssetsUnavailable, Index: -1, Message: fmt.Sprintf(format, args...)}
}

// assetNotFound returns an asset_not_found error for an asset or folder.
func assetNotFound(field, p, what string) *content.AssetError {
	return &content.AssetError{
		Code:    content.AssetNotFound,
		Field:   field,
		Path:    p,
		Index:   -1,
		Message: fmt.Sprintf("there is no %s %q in the assets: list a folder's contents with skriveri:assets [dir] or the list_assets tool", what, p),
	}
}

// assetsDisk returns the assets disk of the application in ctx, or an
// assets_unavailable error when it has no disk by that name.
func (c *CMS) assetsDisk(ctx context.Context) (disk *disks.Disk, err error) {
	if c.types == nil {
		return nil, errNotRegistered
	}
	defer func() {
		if recover() != nil {
			disk, err = nil, errNoApplication
		}
	}()
	cfg := config.From(ctx)
	if _, ok := cfg.Filesystems.Disks[c.cfg.AssetsDisk]; !ok {
		names := make([]string, 0, len(cfg.Filesystems.Disks))
		for name := range cfg.Filesystems.Disks {
			names = append(names, name)
		}
		slices.Sort(names)
		return nil, assetsUnavailable("there is no storage disk named %q for assets (SKRIVERI_ASSETS_DISK): set SKRIVERI_ASSETS_DISK to one of the application's disks (%s), such as public", c.cfg.AssetsDisk, strings.Join(names, ", "))
	}

	return disks.From(ctx).Disk(c.cfg.AssetsDisk), nil
}

// readyDisk returns the assets disk when it can give assets public URLs,
// and otherwise an assets_unavailable error that says what to fix. With
// probe set it also lists the assets root, so a disk that cannot be read
// is reported too.
func (c *CMS) readyDisk(ctx context.Context, probe bool) (*disks.Disk, error) {
	disk, err := c.assetsDisk(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := disk.URL(ctx, c.diskPath("probe.jpg")); err != nil {
		if errors.Is(err, errors.ErrUnsupported) {
			return nil, assetsUnavailable("the assets disk %q (SKRIVERI_ASSETS_DISK) has no public URLs, so uploaded files couldn't be shown on the site: use a disk with public URLs, such as public (a local disk with Mount and Public set) or an S3 disk", c.cfg.AssetsDisk)
		}
		return nil, assetsUnavailable("the assets disk %q (SKRIVERI_ASSETS_DISK) can't give URLs: %v", c.cfg.AssetsDisk, err)
	}
	if probe {
		for _, err := range disk.Directories(ctx, c.diskPath("")) {
			if err != nil {
				return nil, assetsUnavailable("the assets disk %q (SKRIVERI_ASSETS_DISK) can't be read at %q: %v", c.cfg.AssetsDisk, c.diskPath(""), err)
			}
			break
		}
	}

	return disk, nil
}

// AssetsAvailable returns nil when assets can be used: the assets disk
// exists, can be read, and gives public URLs. Otherwise it returns a
// *content.AssetError with the code content.AssetsUnavailable whose
// message says what to fix.
func (c *CMS) AssetsAvailable(ctx context.Context) error {
	_, err := c.readyDisk(ctx, true)

	return err
}

// diskPath returns the path on the disk of a path relative to the assets
// root.
func (c *CMS) diskPath(p string) string {
	return path.Join(c.cfg.AssetsPath, p)
}

// Assets lists a folder below the assets root: its folders and files,
// leaving out those whose names start with a dot. dir is "" for the assets
// root, which lists as empty until something is stored in it; any other
// folder that does not exist is an asset_not_found error.
func (c *CMS) Assets(ctx context.Context, dir string) (*AssetListing, error) {
	if err := c.allowAssets(ctx, "view"); err != nil {
		return nil, err
	}
	if err := content.CheckAssetPath(dir, "dir", true); err != nil {
		return nil, err
	}
	disk, err := c.readyDisk(ctx, false)
	if err != nil {
		return nil, err
	}
	if dir != "" {
		ok, err := disk.DirectoryExists(ctx, c.diskPath(dir))
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, assetNotFound("dir", dir, "folder")
		}
	}
	listing := &AssetListing{Dir: dir, Folders: []AssetFolder{}, Assets: []*Asset{}}
	for p, err := range disk.Directories(ctx, c.diskPath(dir)) {
		if err != nil {
			return nil, err
		}
		if name := path.Base(p); !strings.HasPrefix(name, ".") {
			listing.Folders = append(listing.Folders, AssetFolder{Name: name, Path: path.Join(dir, name)})
		}
	}
	for p, err := range disk.Files(ctx, c.diskPath(dir)) {
		if err != nil {
			return nil, err
		}
		name := path.Base(p)
		if strings.HasPrefix(name, ".") {
			continue
		}
		a, err := c.assetInfo(ctx, disk, path.Join(dir, name))
		if errors.Is(err, fs.ErrNotExist) {
			continue // deleted while listing
		}
		if err != nil {
			return nil, err
		}
		listing.Assets = append(listing.Assets, a)
	}
	slices.SortFunc(listing.Folders, func(a, b AssetFolder) int { return strings.Compare(a.Name, b.Name) })
	slices.SortFunc(listing.Assets, func(a, b *Asset) int { return strings.Compare(a.Name, b.Name) })

	return listing, nil
}

// Asset returns the asset at a path relative to the assets root, or an
// asset_not_found error.
func (c *CMS) Asset(ctx context.Context, p string) (*Asset, error) {
	if err := c.allowAssets(ctx, "view"); err != nil {
		return nil, err
	}
	if err := content.CheckAssetPath(p, "path", false); err != nil {
		return nil, err
	}
	disk, err := c.readyDisk(ctx, false)
	if err != nil {
		return nil, err
	}
	a, err := c.assetInfo(ctx, disk, p)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, assetNotFound("path", p, "asset")
	}

	return a, err
}

// LookupAssets returns the assets at the paths, by path, with nil for a
// path where there is no file or that is not a valid asset path, as an
// entry may name a file that isn't there. It looks up at most 100 paths.
func (c *CMS) LookupAssets(ctx context.Context, paths []string) (map[string]*Asset, error) {
	if err := c.allowAssets(ctx, "view"); err != nil {
		return nil, err
	}
	if len(paths) > maxAssetLookups {
		return nil, fmt.Errorf("skriveri: %d asset paths were asked for at once; ask for at most %d", len(paths), maxAssetLookups)
	}
	disk, err := c.readyDisk(ctx, false)
	if err != nil {
		return nil, err
	}
	out := make(map[string]*Asset, len(paths))
	for _, p := range paths {
		if _, done := out[p]; done {
			continue
		}
		out[p] = nil
		if content.CheckAssetPath(p, "path", false) != nil {
			continue
		}
		a, err := c.assetInfo(ctx, disk, p)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out[p] = a
	}

	return out, nil
}

// assetInfo returns the asset at p, a checked path relative to the assets
// root, or an error matching fs.ErrNotExist.
func (c *CMS) assetInfo(ctx context.Context, disk *disks.Disk, p string) (*Asset, error) {
	full := c.diskPath(p)
	md, err := disk.Stat(ctx, full)
	if err != nil {
		return nil, err
	}
	url, err := disk.URL(ctx, full)
	if err != nil {
		return nil, err
	}
	name := path.Base(p)
	ext := content.AssetExtension(name)
	mime := content.AssetMIME(ext)
	if mime == "application/octet-stream" && md.ContentType != "" {
		mime = md.ContentType
	}
	dir := path.Dir(p)
	if dir == "." {
		dir = ""
	}
	meta, err := c.assetMetadata(ctx, p)
	if err != nil {
		return nil, err
	}
	a := &Asset{Alt: meta.Alt, Caption: meta.Caption,
		Path:       p,
		Name:       name,
		Dir:        dir,
		URL:        url,
		Size:       md.Size,
		MIME:       mime,
		Kind:       content.AssetKind(ext),
		ModifiedAt: md.LastModified.UTC(),
	}
	switch ext {
	case "jpg", "jpeg", "png", "gif":
		a.Width, a.Height = imageSize(ctx, disk, full)
	}

	return a, nil
}

// imageSize returns the size of the image at p on disk, reading only its
// header, or zeros when it can't be read.
func imageSize(ctx context.Context, disk *disks.Disk, p string) (int, int) {
	f, err := disk.ReadStream(ctx, p)
	if err != nil {
		return 0, 0
	}
	defer f.Close()
	cfg, _, err := image.DecodeConfig(bufio.NewReader(io.LimitReader(f, 1<<20)))
	if err != nil {
		return 0, 0
	}

	return cfg.Width, cfg.Height
}

// StoreAsset stores one file in a folder below the assets root, as
// [CMS.StoreAssets] does, and returns it. A refused file is a
// *content.AssetError.
func (c *CMS) StoreAsset(ctx context.Context, dir, name string, r io.Reader) (*Asset, error) {
	stored, err := c.StoreAssets(ctx, dir, []AssetUpload{{Name: name, Content: r}})
	var upErr *content.AssetUploadError
	if errors.As(err, &upErr) && len(upErr.Files) == 1 {
		return nil, upErr.Files[0]
	}
	if err != nil {
		return nil, err
	}

	return stored[0], nil
}

// StoreAssets stores files in a folder below the assets root, creating the
// folder when it does not exist, and returns them as stored, in order.
//
// Each file's name is made safe (content.SafeAssetName); a name nothing is
// left of becomes "file" with its extension. A name that is taken gets
// "-2", "-3", and so on before its extension: nothing is ever overwritten.
// Each file's extension must be one of [Config.AssetExtensions], an image,
// PDF, audio, or video file must look like what its extension says, and no
// file may be larger than [Config.AssetMaxSize].
//
// Nothing is stored unless every file passes: the files that fail are
// returned at once as a *content.AssetUploadError, each with its index.
// An invalid dir is a *content.AssetError.
func (c *CMS) StoreAssets(ctx context.Context, dir string, uploads []AssetUpload) ([]*Asset, error) {
	if len(uploads) > 0 {
		if err := c.allowAssets(ctx, "upload"); err != nil {
			return nil, err
		}
	}

	return c.storeAssets(ctx, dir, uploads, true)
}

// storeAssets is [CMS.StoreAssets] after its first authorization check.
// With authorize false it also leaves out the check for creating the
// folder, for the files visitors upload to a form, which the form's
// configuration chose the folder of.
func (c *CMS) storeAssets(ctx context.Context, dir string, uploads []AssetUpload, authorize bool) ([]*Asset, error) {
	if len(uploads) == 0 {
		return nil, errors.New("skriveri: there are no files to upload")
	}
	if err := content.CheckAssetPath(dir, "dir", true); err != nil {
		return nil, err
	}
	disk, err := c.readyDisk(ctx, false)
	if err != nil {
		return nil, err
	}
	if authorize && dir != "" && !c.Can(ctx, Ability{Action: "manage", Kind: AbilityAssetFolders}) {
		// Uploading into a folder that is not there creates it.
		ok, err := disk.DirectoryExists(ctx, c.diskPath(dir))
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, c.allowAssetFolders(ctx)
		}
	}

	files := make([]*preparedUpload, len(uploads))
	defer func() {
		for _, f := range files {
			if f != nil {
				f.close()
			}
		}
	}()
	refused := &content.AssetUploadError{Total: len(uploads)}
	for i, u := range uploads {
		f, ferr := c.prepareUpload(u)
		if f != nil {
			files[i] = f
		}
		if ferr != nil {
			var aerr *content.AssetError
			if !errors.As(ferr, &aerr) {
				return nil, ferr
			}
			aerr.Index = i
			refused.Files = append(refused.Files, aerr)
		}
	}
	if len(refused.Files) > 0 {
		return nil, refused
	}

	// Names are chosen and written under a lock, so two uploads in this
	// process never pick the same name. The disk has no "create unless it
	// exists", so another process can still race; see the known limits.
	c.assetMu.Lock()
	defer c.assetMu.Unlock()
	taken := map[string]bool{}
	var written []string
	undo := func() {
		for _, p := range written {
			_ = disk.Delete(ctx, c.diskPath(p))
		}
	}
	for _, f := range files {
		p, err := c.freeName(ctx, disk, dir, f.name, taken, content.AssetNameWithSuffix)
		if err != nil {
			undo()
			return nil, err
		}
		// An externally removed file may have left metadata behind.
		if err := c.deleteAssetMetadata(ctx, p); err != nil {
			undo()
			return nil, err
		}
		if err := disk.WriteStream(ctx, c.diskPath(p), f.content); err != nil {
			undo()
			return nil, fmt.Errorf("skriveri: storing asset %q on disk %q: %w", p, c.cfg.AssetsDisk, err)
		}
		written = append(written, p)
	}
	c.ClearStaticCache()
	out := make([]*Asset, len(written))
	for i, p := range written {
		a, err := c.assetInfo(ctx, disk, p)
		if err != nil {
			return nil, err
		}
		out[i] = a
	}

	return out, nil
}

// preparedUpload is a checked file, ready to write.
type preparedUpload struct {
	name    string
	content io.Reader
	// temp is the temporary file the content was copied to, if any.
	temp *os.File
}

func (p *preparedUpload) close() {
	if p.temp != nil {
		p.temp.Close()
		os.Remove(p.temp.Name())
	}
}

// prepareUpload checks a file's name, type, size, and content, and returns
// it with its safe name and content positioned at its start. A refused file
// is a *content.AssetError; the preparedUpload is returned with it when it
// holds a temporary file to remove.
func (c *CMS) prepareUpload(u AssetUpload) (*preparedUpload, error) {
	refuse := func(code, format string, args ...any) *content.AssetError {
		return &content.AssetError{Code: code, Field: "file", Name: u.Name, Path: u.Name, Index: -1, Message: fmt.Sprintf(format, args...)}
	}
	if err := content.CheckAssetName(u.Name, "file"); err != nil {
		return nil, err
	}
	ext := content.AssetExtension(u.Name)
	if !slices.Contains(c.cfg.AssetExtensions, ext) {
		e := refuse(content.AssetTypeNotAllowed, "the file %q is not a type that may be uploaded: its extension must be one of %s", u.Name, strings.Join(c.cfg.AssetExtensions, ", "))
		e.Allowed = slices.Clone(c.cfg.AssetExtensions)
		return nil, e
	}
	name := content.SafeAssetName(u.Name)
	if name == "" {
		name = "file." + ext
	}
	if u.Content == nil {
		return nil, fmt.Errorf("skriveri: the upload %q has no content", u.Name)
	}

	p := &preparedUpload{name: name}
	// rs is the content to check and write, and start where it begins.
	var rs io.ReadSeeker
	var start, size int64
	if seeker, ok := u.Content.(io.ReadSeeker); ok {
		var err error
		if start, err = seeker.Seek(0, io.SeekCurrent); err != nil {
			return nil, err
		}
		end, err := seeker.Seek(0, io.SeekEnd)
		if err != nil {
			return nil, err
		}
		rs, size = seeker, end-start
	} else {
		tmp, err := os.CreateTemp("", "skriveri-upload-*")
		if err != nil {
			return nil, err
		}
		p.temp, rs = tmp, tmp
		if size, err = io.Copy(tmp, io.LimitReader(u.Content, c.cfg.AssetMaxSize+1)); err != nil {
			return p, err
		}
	}
	if size > c.cfg.AssetMaxSize {
		e := refuse(content.AssetTooLarge, "the file %q is larger than the %s an asset may be (SKRIVERI_ASSET_MAX_SIZE): make it smaller, such as by exporting the image at a lower resolution", u.Name, formatBytes(c.cfg.AssetMaxSize))
		e.MaxBytes = c.cfg.AssetMaxSize
		return p, e
	}
	// Read the head, then go back to the start for the write.
	if _, err := rs.Seek(start, io.SeekStart); err != nil {
		return p, err
	}
	head := make([]byte, content.AssetSniffLength)
	n, err := io.ReadFull(rs, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return p, err
	}
	if _, err := rs.Seek(start, io.SeekStart); err != nil {
		return p, err
	}
	p.content = rs
	if ok, what := content.AssetContentMatches(ext, head[:n]); !ok {
		e := refuse(content.AssetTypeNotAllowed, "the file %q is named .%s but doesn't look like %s: upload the original file, or give it the extension of what it is", u.Name, ext, what)
		e.Expected = what
		return p, e
	}

	return p, nil
}

// freeName returns the path in dir of the first of name, then name with
// suffix 2, 3, and so on, that no file or folder on the disk has and that
// taken doesn't hold, and adds it to taken.
func (c *CMS) freeName(ctx context.Context, disk *disks.Disk, dir, name string, taken map[string]bool, suffix func(string, int) string) (string, error) {
	for n := 1; ; n++ {
		candidate := name
		if n > 1 {
			candidate = suffix(name, n)
		}
		p := path.Join(dir, candidate)
		if taken[p] {
			continue
		}
		file, err := disk.Exists(ctx, c.diskPath(p))
		if err != nil {
			return "", err
		}
		folder, err := disk.DirectoryExists(ctx, c.diskPath(p))
		if err != nil {
			return "", err
		}
		if !file && !folder {
			taken[p] = true
			return p, nil
		}
	}
}

// CreateAssetFolder creates a folder in dir, a folder below the assets root
// ("" for the root), and returns it. The name is made safe as a file's
// name is (content.SafeAssetName), and a name that is taken gets "-2",
// "-3", and so on, so the folder's name may differ from name. A name
// nothing is left of is an asset_path_invalid error on "name".
func (c *CMS) CreateAssetFolder(ctx context.Context, dir, name string) (*AssetFolder, error) {
	if err := c.allowAssetFolders(ctx); err != nil {
		return nil, err
	}
	if err := content.CheckAssetPath(dir, "dir", true); err != nil {
		return nil, err
	}
	if err := content.CheckAssetName(name, "name"); err != nil {
		return nil, err
	}
	safe := content.SafeAssetName(name)
	if safe == "" {
		return nil, &content.AssetError{
			Code:    content.AssetPathInvalid,
			Field:   "name",
			Path:    name,
			Index:   -1,
			Message: fmt.Sprintf("the folder name %q has no letters or digits to keep: use a name such as \"images\" or \"2024-summer\"", name),
		}
	}
	disk, err := c.readyDisk(ctx, false)
	if err != nil {
		return nil, err
	}
	c.assetMu.Lock()
	defer c.assetMu.Unlock()
	p, err := c.freeName(ctx, disk, dir, safe, map[string]bool{}, func(name string, n int) string { return fmt.Sprintf("%s-%d", name, n) })
	if err != nil {
		return nil, err
	}
	if err := disk.MakeDirectory(ctx, c.diskPath(p)); err != nil {
		return nil, fmt.Errorf("skriveri: creating asset folder %q on disk %q: %w", p, c.cfg.AssetsDisk, err)
	}

	c.ClearStaticCache()
	return &AssetFolder{Name: path.Base(p), Path: p}, nil
}

// DeleteAsset deletes the asset at a path relative to the assets root, or
// returns an asset_not_found error. Entries that use it keep the path; see
// [CMS.AssetReferences].
func (c *CMS) DeleteAsset(ctx context.Context, p string) error {
	if err := c.allowAssets(ctx, "delete"); err != nil {
		return err
	}
	if err := content.CheckAssetPath(p, "path", false); err != nil {
		return err
	}
	disk, err := c.readyDisk(ctx, false)
	if err != nil {
		return err
	}
	c.assetMu.Lock()
	defer c.assetMu.Unlock()
	ok, err := disk.Exists(ctx, c.diskPath(p))
	if err != nil {
		return err
	}
	if !ok {
		return assetNotFound("path", p, "asset")
	}

	if err := disk.Delete(ctx, c.diskPath(p)); err != nil {
		return err
	}
	defer c.ClearStaticCache()
	return c.deleteAssetMetadata(ctx, p)
}

// DeleteAssetFolder deletes an empty folder below the assets root. A
// folder that holds files or folders is a folder_not_empty error; files
// whose names start with a dot, such as .gitkeep, which are never listed,
// don't count and go with it. The assets root itself can't be deleted.
func (c *CMS) DeleteAssetFolder(ctx context.Context, p string) error {
	if err := c.allowAssetFolders(ctx); err != nil {
		return err
	}
	if err := content.CheckAssetPath(p, "path", false); err != nil {
		return err
	}
	disk, err := c.readyDisk(ctx, false)
	if err != nil {
		return err
	}
	c.assetMu.Lock()
	defer c.assetMu.Unlock()
	full := c.diskPath(p)
	ok, err := disk.DirectoryExists(ctx, full)
	if err != nil {
		return err
	}
	if !ok {
		return assetNotFound("path", p, "folder")
	}
	files, folders := 0, 0
	for q, err := range disk.Files(ctx, full) {
		if err != nil {
			return err
		}
		if !strings.HasPrefix(path.Base(q), ".") {
			files++
		}
	}
	for q, err := range disk.Directories(ctx, full) {
		if err != nil {
			return err
		}
		if !strings.HasPrefix(path.Base(q), ".") {
			folders++
		}
	}
	if files+folders > 0 {
		return &content.AssetError{
			Code:    content.FolderNotEmpty,
			Field:   "path",
			Path:    p,
			Index:   -1,
			Message: fmt.Sprintf("the folder %q is not empty: it holds %s and %s; delete them first", p, plural(files, "file", "files"), plural(folders, "folder", "folders")),
		}
	}

	if err := disk.DeleteDirectory(ctx, full); err != nil {
		return err
	}
	c.ClearStaticCache()
	return nil
}

// DeleteAssetReporting deletes the asset and returns the documents that
// still name it. It looks them up first, so an error always means nothing
// was deleted. The command and the delete_asset tool both call it.
func (c *CMS) DeleteAssetReporting(ctx context.Context, p string) ([]AssetReference, error) {
	refs, err := c.AssetReferences(ctx, p)
	if err != nil {
		return nil, err
	}
	if err := c.DeleteAsset(ctx, p); err != nil {
		return nil, err
	}

	return refs, nil
}

// AssetReferences returns the entries, global sets' values, and terms whose
// assets fields hold the path, whether or not the file exists: the entries
// first, sorted by collection and title, then global sets by handle and
// site, then terms by taxonomy and slug. There is one reference for each
// assets field of a document, at any depth: Field is the field's definition
// path ("blocks.image.photo" for a field of a replicator's image set), and
// Kind says what sort of document it is. Entries of a collection whose
// assets fields are all at the top level are found by query; where a
// blueprint nests an assets field, that collection's entries are scanned, a
// page at a time (see references.go for the cost). Global sets' values and
// terms are few and always walked. An actor sees the global sets it may
// view and the taxonomies' terms it may view, and the sites it may work in.
func (c *CMS) AssetReferences(ctx context.Context, p string) ([]AssetReference, error) {
	if err := c.allowAssets(ctx, "view"); err != nil {
		return nil, err
	}
	if err := content.CheckAssetPath(p, "path", false); err != nil {
		return nil, err
	}
	cols, err := c.Collections(ctx)
	if err != nil {
		return nil, err
	}
	// Assets are shared by every site: look in each the actor may see.
	refSites := content.AllSites
	if _, err := c.scopeSite(ctx, content.AllSites); err != nil {
		refSites = ""
	}
	out := []AssetReference{}
	for _, col := range cols {
		bp, err := c.Blueprint(ctx, col.Handle)
		if err != nil {
			return nil, err
		}
		var refs []AssetReference
		spec := refSpec{match: func(f content.Field) bool { return f.Type == "assets" }, op: content.Contains, value: p}
		entries, err := c.entriesReferencing(ctx, c.Entries, col.Handle, refSites, bp, spec)
		if err != nil {
			return nil, err
		}
		for _, e := range entries {
			// One reference per assets field of the entry that holds the
			// path, at any depth: a replicator's sets of one kind are one
			// field.
			seen := map[string]bool{}
			for _, n := range spec.nodes(c.types, bp.Fields, e.Data) {
				if seen[n.DefinitionPath] {
					continue
				}
				seen[n.DefinitionPath] = true
				refs = append(refs, AssetReference{
					Kind:            ReferenceEntry,
					Collection:      col.Handle,
					CollectionTitle: collectionTitle(col),
					ID:              e.ID,
					Slug:            e.Slug,
					Title:           entryTitle(e),
					Field:           n.DefinitionPath,
					FieldDisplay:    nodeDisplay(n),
					Site:            e.Site,
				})
			}
		}
		slices.SortStableFunc(refs, func(a, b AssetReference) int {
			return cmp.Or(strings.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title)), strings.Compare(a.ID, b.ID), strings.Compare(a.Field, b.Field))
		})
		out = append(out, refs...)
	}
	others, err := c.otherAssetReferences(ctx, p, refSites)
	if err != nil {
		return nil, err
	}

	return append(out, others...), nil
}

// otherAssetReferences returns the references to the asset at p in global
// sets' values and in terms, for [CMS.AssetReferences]. refSites is
// [content.AllSites] when the actor may look in every site, and otherwise
// "", so only the values of the site ctx works in count.
func (c *CMS) otherAssetReferences(ctx context.Context, p, refSites string) ([]AssetReference, error) {
	s, err := c.Store()
	if err != nil {
		return nil, err
	}
	isAssets := func(f content.Field) bool { return f.Type == "assets" }
	held, err := c.holders(ctx, s, isAssets)
	if err != nil {
		return nil, err
	}
	site := ""
	if refSites != content.AllSites {
		if site, err = c.scopeSite(ctx, ""); err != nil {
			return nil, nil
		}
	}
	spec := refSpec{match: isAssets, op: content.Contains, value: p}
	var out []AssetReference
	for _, h := range held {
		switch h.kind {
		case holderGlobal:
			if refSites != content.AllSites && h.site != site {
				continue
			}
			if ok, err := c.allowed(ctx, GlobalAbility(content.ActionView, h.owner)); err != nil {
				return nil, err
			} else if !ok {
				continue
			}
		case holderTerm:
			if ok, err := c.allowed(ctx, TermAbility(content.TermView, h.owner)); err != nil {
				return nil, err
			} else if !ok {
				continue
			}
		}
		seen := map[string]bool{}
		for _, n := range spec.nodes(c.types, h.bp.Fields, h.data) {
			if seen[n.DefinitionPath] {
				continue
			}
			seen[n.DefinitionPath] = true
			kind := ReferenceGlobal
			if h.kind == holderTerm {
				kind = ReferenceTerm
			}
			out = append(out, AssetReference{
				Kind: kind, Collection: h.owner, CollectionTitle: h.ownerTitle,
				ID: h.key, Slug: h.key, Title: h.title,
				Field: n.DefinitionPath, FieldDisplay: nodeDisplay(n), Site: h.site,
			})
		}
	}

	return out, nil
}

// assetProblems returns the problem with the assets disk, if any, for
// [CMS.Problems]: a disk that does not exist, can't be read, or has no
// public URLs. It returns none when ctx carries no application.
func (c *CMS) assetProblems(ctx context.Context) []Problem {
	err := c.AssetsAvailable(ctx)
	var aerr *content.AssetError
	if err == nil || !errors.As(err, &aerr) {
		return nil
	}

	return []Problem{{
		Path:    fmt.Sprintf("storage disk %s, directory %s", c.cfg.AssetsDisk, cmp.Or(c.cfg.AssetsPath, "/")),
		Kind:    ProblemUnreadable,
		Message: aerr.Error(),
	}}
}

// checkAssets checks the asset settings, and puts them in their canonical
// form: a trimmed disk name, an assets path without leading or trailing
// slashes, and lowercase extensions without dots or duplicates.
func checkAssets(cfg *Config) error {
	cfg.AssetsDisk = strings.TrimSpace(cfg.AssetsDisk)
	if cfg.AssetsDisk == "" {
		return errors.New("skriveri: SKRIVERI_ASSETS_DISK is empty: set it to the storage disk that holds assets, such as public")
	}
	cfg.AssetsPath = strings.Trim(strings.TrimSpace(cfg.AssetsPath), "/")
	if err := content.CheckAssetPath(cfg.AssetsPath, "SKRIVERI_ASSETS_PATH", true); err != nil {
		return err
	}
	if cfg.AssetMaxSize <= 0 {
		return fmt.Errorf("skriveri: SKRIVERI_ASSET_MAX_SIZE is %d: set it to the most bytes an uploaded file may have, such as %d for 16 MiB", cfg.AssetMaxSize, defaultAssetMaxSize)
	}
	exts := make([]string, 0, len(cfg.AssetExtensions))
	for _, ext := range cfg.AssetExtensions {
		ext = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(ext), "."))
		if ext == "" || strings.ContainsFunc(ext, func(r rune) bool { return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9') }) {
			return fmt.Errorf("skriveri: Config.AssetExtensions has %q, which is not a file extension: use lowercase letters and digits without the dot, such as \"jpg\"", ext)
		}
		if !slices.Contains(exts, ext) {
			exts = append(exts, ext)
		}
	}
	if len(exts) == 0 {
		return errors.New("skriveri: Config.AssetExtensions is empty, so no file could be uploaded: list the extensions to allow, such as content.DefaultAssetExtensions")
	}
	cfg.AssetExtensions = exts

	return nil
}

// formatBytes writes a size for people: "16 MiB", "512 KiB", "300 bytes".
func formatBytes(n int64) string {
	switch {
	case n >= 1<<20 && n%(1<<20) == 0:
		return fmt.Sprintf("%d MiB", n>>20)
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MiB", float64(n)/(1<<20))
	case n >= 1<<10 && n%(1<<10) == 0:
		return fmt.Sprintf("%d KiB", n>>10)
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KiB", float64(n)/(1<<10))
	}

	return fmt.Sprintf("%d bytes", n)
}

// plural writes a count with its noun.
func plural(n int, one, many string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, one)
	}

	return fmt.Sprintf("%d %s", n, many)
}

// AssetURL returns the public URL of the asset at a path relative to the
// assets root, such as "images/cover.jpg", without reading the file. An
// invalid path is an asset_path_invalid error, and a disk without public
// URLs an assets_unavailable error.
func (c *CMS) AssetURL(ctx context.Context, p string) (string, error) {
	if err := content.CheckAssetPath(p, "path", false); err != nil {
		return "", err
	}
	disk, err := c.readyDisk(ctx, false)
	if err != nil {
		return "", err
	}

	return disk.URL(ctx, c.diskPath(p))
}

// siteAsset returns the public site's view of the asset at a checked path.
func (c *CMS) siteAsset(ctx context.Context, p string) (SiteAsset, error) {
	url, err := c.AssetURL(ctx, p)
	if err != nil {
		return SiteAsset{}, err
	}
	ext := content.AssetExtension(p)
	kind := content.AssetKind(ext)

	meta, err := c.assetMetadata(ctx, p)
	if err != nil {
		return SiteAsset{}, err
	}
	return SiteAsset{Alt: meta.Alt, Caption: meta.Caption, Path: p, Name: path.Base(p), URL: url, MIME: content.AssetMIME(ext), Kind: kind, IsImage: kind == content.KindImage}, nil
}
