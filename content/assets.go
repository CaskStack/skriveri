package content

import (
	"bytes"
	"fmt"
	"path"
	"slices"
	"strings"
	"unicode"
)

// Assets are files, such as images and PDFs, that entries refer to by path
// in assets fields. This file holds the rules for their paths, names, and
// types, which the service layer applies to every upload, folder, and
// lookup; the files themselves live on a storage disk.

// The codes of an [AssetError].
const (
	// AssetNotFound: no asset or folder has the path.
	AssetNotFound = "asset_not_found"
	// AssetTypeNotAllowed: the file's extension is not one of the allowed
	// extensions, or its content does not match its extension.
	AssetTypeNotAllowed = "asset_type_not_allowed"
	// AssetTooLarge: the file is larger than the most an asset may be.
	AssetTooLarge = "asset_too_large"
	// AssetPathInvalid: a path, directory, or name is not a safe relative
	// path, such as one that is absolute, climbs with "..", or has a
	// segment that starts with a dot.
	AssetPathInvalid = "asset_path_invalid"
	// FolderNotEmpty: a folder to delete still holds files or folders.
	FolderNotEmpty = "folder_not_empty"
	// AssetsUnavailable: the assets disk cannot be used, or has no public
	// URLs, so assets can't be shown on the site.
	AssetsUnavailable = "assets_unavailable"
)

// AssetError is a refused asset operation. Its message names the path or
// file and says what a valid value looks like.
type AssetError struct {
	// Code is one of [AssetNotFound], [AssetTypeNotAllowed],
	// [AssetTooLarge], [AssetPathInvalid], [FolderNotEmpty], or
	// [AssetsUnavailable].
	Code string
	// Field names the input that failed: "path", "dir", "name", or for an
	// upload "file".
	Field string
	// Path is the asset or folder path concerned, or the value of the
	// input that failed. It is empty when there is none.
	Path string
	// Name is the uploaded file's name as it was sent, for an upload.
	Name string
	// Index is the file's position among the files of an upload, or -1.
	Index int
	// Allowed lists the allowed extensions, for AssetTypeNotAllowed.
	Allowed []string
	// Expected describes what the file's content should be, such as "a
	// PNG image", when its content does not match its extension.
	Expected string
	// MaxBytes is the most an asset may be, for AssetTooLarge.
	MaxBytes int64
	// Message says what is wrong and what to do.
	Message string
}

// Error implements error.
func (e *AssetError) Error() string { return "skriveri: " + e.Message }

// AssetUploadError is a refused upload of several files: every file that
// failed, at once. Nothing of the upload was stored.
type AssetUploadError struct {
	// Files are the failing files' errors, in the order the files were
	// sent; each has its Index.
	Files []*AssetError
	// Total is how many files the upload had.
	Total int
}

// Error implements error.
func (e *AssetUploadError) Error() string {
	parts := make([]string, len(e.Files))
	for i, f := range e.Files {
		parts[i] = f.Message
	}

	return fmt.Sprintf("skriveri: %d of %d files can't be uploaded, so nothing was stored: %s", len(e.Files), e.Total, strings.Join(parts, "; "))
}

// Code returns the code of the first failing file.
func (e *AssetUploadError) Code() string {
	if len(e.Files) == 0 {
		return ""
	}

	return e.Files[0].Code
}

// ValidAssetPath reports whether p is a clean relative path, as an assets
// field's items must be: not empty, forward slashes, no leading "/", and no
// "." or ".." segments, such as "images/cover.jpg".
func ValidAssetPath(p string) bool {
	return p != "" && !strings.HasPrefix(p, "/") && !strings.Contains(p, `\`) &&
		path.Clean(p) == p && p != "." && p != ".." && !strings.HasPrefix(p, "../")
}

// CheckAssetPath checks a path the service layer is asked to read, write,
// or delete: a [ValidAssetPath] whose segments don't start with a dot and
// that has no control characters, so hidden files such as ".env" and the
// paths of other directories are out of reach. A directory may be "", the
// assets root, when dir is set. field names the input for the error, such
// as "path" or "dir".
func CheckAssetPath(p, field string, dir bool) error {
	if p == "" && dir {
		return nil
	}
	invalid := func(why string) error {
		example := `"images/cover.jpg"`
		if dir {
			example = `"images" or "images/2024", or "" for the assets root`
		}
		return &AssetError{
			Code:    AssetPathInvalid,
			Field:   field,
			Path:    p,
			Index:   -1,
			Message: fmt.Sprintf("the %s %q is not a valid asset path: %s; use a path relative to the assets root with forward slashes, such as %s", field, p, why, example),
		}
	}
	switch {
	case p == "":
		return invalid("it is empty")
	case strings.ContainsFunc(p, unicode.IsControl):
		return invalid("it has control characters")
	case strings.Contains(p, `\`):
		return invalid("it has a backslash")
	case strings.HasPrefix(p, "/"):
		return invalid(`it starts with "/"`)
	}
	for _, seg := range strings.Split(p, "/") {
		switch {
		case seg == "":
			return invalid("it has an empty segment")
		case seg == "." || seg == "..":
			return invalid(`it has a "." or ".." segment`)
		case strings.HasPrefix(seg, "."):
			return invalid(fmt.Sprintf("its segment %q starts with a dot", seg))
		}
	}
	if !ValidAssetPath(p) {
		return invalid("it is not a clean path")
	}

	return nil
}

// CheckAssetName checks a file or folder name a person or agent gave, before
// [SafeAssetName] makes it safe: a name is one segment, so one with a path
// separator ("/" or "\\"), one that is "." or "..", or one that starts
// with a dot is an asset_path_invalid error on field, rather than being
// quietly folded into another name. field names the input, such as "name"
// or "file".
func CheckAssetName(name, field string) error {
	why := ""
	switch trimmed := strings.TrimSpace(name); {
	case strings.ContainsAny(name, `/\`):
		why = "it has a path separator"
	case trimmed == "." || trimmed == "..":
		why = `it is "." or ".."`
	case strings.HasPrefix(trimmed, "."):
		why = "it starts with a dot"
	case strings.ContainsFunc(name, unicode.IsControl):
		why = "it has control characters"
	default:
		return nil
	}

	return &AssetError{
		Code:    AssetPathInvalid,
		Field:   field,
		Path:    name,
		Name:    name,
		Index:   -1,
		Message: fmt.Sprintf("the name %q is not a valid file or folder name: %s; give a single name without slashes or a leading dot, such as \"cover.jpg\" or \"images\"", name, why),
	}
}

// maxAssetNameLength is the longest name SafeAssetName returns, in bytes.
const maxAssetNameLength = 120

// SafeAssetName makes a file or folder name safe to store and to put in a
// URL, keeping it recognisable: lowercase ASCII letters, digits, hyphens,
// underscores, and dots; spaces become hyphens, accented letters lose their
// accents, anything else is dropped, runs of hyphens become one, and leading
// dots, hyphens, and underscores go, so "Café Menu.PDF" becomes
// "cafe-menu.pdf". The extension is lowercased with the rest. It returns
// "" when nothing is left of the name before the extension, such as for
// "日本.png" or ".env".
func SafeAssetName(name string) string {
	stem, ext := splitExt(strings.ToLower(strings.TrimSpace(name)))
	stem = strings.Trim(safeChars(stem, true), ".-_")
	ext = safeChars(strings.TrimPrefix(ext, "."), false)
	if ext != "" {
		ext = "." + ext
	}
	if len(stem)+len(ext) > maxAssetNameLength {
		stem = strings.TrimRight(stem[:max(maxAssetNameLength-len(ext), 1)], ".-_")
	}
	if stem == "" {
		return ""
	}

	return stem + ext
}

// safeChars returns s with only lowercase ASCII letters and digits, and in
// a stem hyphens, underscores, and dots too: spaces become hyphens, runs
// of hyphens one, and accented letters lose their accents.
func safeChars(s string, stem bool) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case !stem:
		case r == '.', r == '_', r == '-':
			b.WriteRune(r)
		case unicode.IsSpace(r):
			b.WriteByte('-')
		default:
			b.WriteString(foldLetter(r))
		}
	}
	out := b.String()
	for strings.Contains(out, "--") {
		out = strings.ReplaceAll(out, "--", "-")
	}

	return out
}

// splitExt splits a name into its stem and its extension, with the dot:
// "cover.jpg" is "cover" and ".jpg". A name without a dot, or whose only dot
// is its first character, has no extension.
func splitExt(name string) (string, string) {
	i := strings.LastIndexByte(name, '.')
	if i <= 0 {
		return name, ""
	}

	return name[:i], name[i:]
}

// AssetExtension returns a name's extension, lowercased and without the
// dot, or "".
func AssetExtension(name string) string {
	_, ext := splitExt(name)

	return strings.ToLower(strings.TrimPrefix(ext, "."))
}

// AssetNameWithSuffix returns name with "-n" before its extension, as a
// taken name is changed: "cover.jpg" and 2 give "cover-2.jpg".
func AssetNameWithSuffix(name string, n int) string {
	stem, ext := splitExt(name)

	return fmt.Sprintf("%s-%d%s", stem, n, ext)
}

// foldLetter returns an accented Latin letter without its accent, "ss" for
// ß and the like, or "" for anything else.
func foldLetter(r rune) string {
	for plain, accented := range foldTable {
		if strings.ContainsRune(accented, r) {
			return plain
		}
	}

	return ""
}

// foldTable maps plain letters to their accented lowercase forms.
var foldTable = map[string]string{
	"a": "àáâãäåāăą", "ae": "æ", "c": "çćĉċč", "d": "ďđð", "e": "èéêëēĕėęě",
	"g": "ĝğġģ", "h": "ĥħ", "i": "ìíîïĩīĭįı", "j": "ĵ", "k": "ķ", "l": "ĺļľŀł",
	"n": "ñńņňŉ", "o": "òóôõöøōŏő", "oe": "œ", "r": "ŕŗř", "s": "śŝşš",
	"ss": "ß", "t": "ţťŧ", "th": "þ", "u": "ùúûüũūŭůűų", "w": "ŵ", "y": "ýÿŷ",
	"z": "źżž",
}

// DefaultAssetExtensions are the extensions of the files that may be
// uploaded unless the application chooses others. There is no svg, html,
// js, or other active content: uploads are served from the site's own
// origin, where a script in an SVG or HTML file would run with the site's
// cookies.
var DefaultAssetExtensions = []string{
	"jpg", "jpeg", "png", "gif", "webp", "avif",
	"pdf",
	"txt", "csv", "md",
	"mp3", "wav", "ogg", "m4a",
	"mp4", "webm", "mov",
	"zip",
	"doc", "docx", "xls", "xlsx", "ppt", "pptx",
}

// activeContentExtensions are the extensions of files a browser or a server
// runs or interprets: markup and script a page would execute with the
// site's cookies, and server-side scripts. A file a visitor uploads to a form
// is never one of them, whatever [Config.AssetExtensions] allows.
var activeContentExtensions = []string{
	"svg", "svgz", "html", "htm", "xhtml", "xht", "shtml", "xml", "xsl", "xslt",
	"js", "mjs", "cjs", "css", "htc", "hta", "swf",
	"php", "php3", "php4", "php5", "phtml", "phar", "jsp", "jspx", "asp", "aspx", "cgi",
}

// ActiveContentExtensions returns the extensions (lowercase, without the
// dot) that a form's upload field never takes from visitors: svg, html, xml,
// js, css, php, and the like.
func ActiveContentExtensions() []string { return slices.Clone(activeContentExtensions) }

// IsActiveContentExtension reports whether ext, in any letter case and with
// or without a leading dot, is one of [ActiveContentExtensions].
func IsActiveContentExtension(ext string) bool {
	return slices.Contains(activeContentExtensions, strings.ToLower(strings.TrimPrefix(ext, ".")))
}

// The kinds of asset, which [AssetKind] returns.
const (
	KindImage    = "image"
	KindVideo    = "video"
	KindAudio    = "audio"
	KindDocument = "document"
	KindOther    = "other"
)

// assetType is what Skriveri knows of an extension.
type assetType struct {
	mime string
	kind string
	// what describes the file for an error, such as "a PNG image".
	what string
	// sniff reports whether a file's first bytes match the type; nil for
	// types whose content is not checked.
	sniff func(head []byte) bool
}

var assetTypes = map[string]assetType{
	"jpg":  {"image/jpeg", KindImage, "a JPEG image", prefix("\xff\xd8\xff")},
	"jpeg": {"image/jpeg", KindImage, "a JPEG image", prefix("\xff\xd8\xff")},
	"png":  {"image/png", KindImage, "a PNG image", prefix("\x89PNG\r\n\x1a\n")},
	"gif":  {"image/gif", KindImage, "a GIF image", anyPrefix("GIF87a", "GIF89a")},
	"webp": {"image/webp", KindImage, "a WebP image", riff("WEBP")},
	"avif": {"image/avif", KindImage, "an AVIF image", isoBrand("avif", "avis", "mif1", "msf1")},
	"svg":  {"image/svg+xml", KindImage, "an SVG image", nil},
	"pdf":  {"application/pdf", KindDocument, "a PDF document", prefix("%PDF-")},
	"txt":  {"text/plain", KindDocument, "a text file", nil},
	"csv":  {"text/csv", KindDocument, "a CSV file", nil},
	"md":   {"text/markdown", KindDocument, "a Markdown file", nil},
	"mp3":  {"audio/mpeg", KindAudio, "an MP3 file", mp3},
	"wav":  {"audio/wav", KindAudio, "a WAV file", riff("WAVE")},
	"ogg":  {"audio/ogg", KindAudio, "an Ogg file", prefix("OggS")},
	"m4a":  {"audio/mp4", KindAudio, "an M4A file", isoMedia},
	"mp4":  {"video/mp4", KindVideo, "an MP4 video", isoMedia},
	"webm": {"video/webm", KindVideo, "a WebM video", prefix("\x1a\x45\xdf\xa3")},
	"mov":  {"video/quicktime", KindVideo, "a QuickTime video", quickTime},
	"zip":  {"application/zip", KindOther, "a ZIP archive", nil},
	"doc":  {"application/msword", KindDocument, "a Word document", nil},
	"docx": {"application/vnd.openxmlformats-officedocument.wordprocessingml.document", KindDocument, "a Word document", nil},
	"xls":  {"application/vnd.ms-excel", KindDocument, "an Excel spreadsheet", nil},
	"xlsx": {"application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", KindDocument, "an Excel spreadsheet", nil},
	"ppt":  {"application/vnd.ms-powerpoint", KindDocument, "a PowerPoint presentation", nil},
	"pptx": {"application/vnd.openxmlformats-officedocument.presentationml.presentation", KindDocument, "a PowerPoint presentation", nil},
}

// AssetMIME returns the content type of a file with the extension (without
// the dot, lowercase), or "application/octet-stream" for an extension
// Skriveri doesn't know.
func AssetMIME(ext string) string {
	if t, ok := assetTypes[ext]; ok {
		return t.mime
	}

	return "application/octet-stream"
}

// AssetKind returns the kind of a file with the extension: [KindImage],
// [KindVideo], [KindAudio], [KindDocument], or [KindOther].
func AssetKind(ext string) string {
	if t, ok := assetTypes[ext]; ok {
		return t.kind
	}

	return KindOther
}

// AssetSniffLength is how many of a file's first bytes [AssetContentMatches]
// needs.
const AssetSniffLength = 512

// AssetContentMatches reports whether a file with the extension starts with
// head, its first [AssetSniffLength] bytes (or all of a shorter file), as a
// file of that type does. Images, PDFs, audio, and video are checked, so an
// HTML file named "photo.png" doesn't match; other types always match. When
// it doesn't match, it also returns what the file should be, such as "a
// PNG image".
func AssetContentMatches(ext string, head []byte) (bool, string) {
	t, ok := assetTypes[ext]
	if !ok || t.sniff == nil {
		return true, ""
	}

	return t.sniff(head), t.what
}

func prefix(p string) func([]byte) bool {
	return func(head []byte) bool { return bytes.HasPrefix(head, []byte(p)) }
}

func anyPrefix(ps ...string) func([]byte) bool {
	return func(head []byte) bool {
		for _, p := range ps {
			if bytes.HasPrefix(head, []byte(p)) {
				return true
			}
		}
		return false
	}
}

// riff matches a RIFF file of the form, such as WEBP or WAVE.
func riff(form string) func([]byte) bool {
	return func(head []byte) bool {
		return len(head) >= 12 && string(head[:4]) == "RIFF" && string(head[8:12]) == form
	}
}

// isoMedia matches an ISO base media file (MP4, M4A, and the like): an
// ftyp box first.
func isoMedia(head []byte) bool {
	return len(head) >= 12 && string(head[4:8]) == "ftyp"
}

// isoBrand matches an ISO base media file whose ftyp box names one of the
// brands, as its major brand or a compatible one.
func isoBrand(brands ...string) func([]byte) bool {
	return func(head []byte) bool {
		if !isoMedia(head) {
			return false
		}
		size := int(head[0])<<24 | int(head[1])<<16 | int(head[2])<<8 | int(head[3])
		end := min(max(size, 16), len(head))
		for i := 8; i+4 <= end; i += 4 {
			if i == 12 {
				continue // the minor version
			}
			for _, b := range brands {
				if string(head[i:i+4]) == b {
					return true
				}
			}
		}
		return false
	}
}

// quickTime matches a QuickTime movie: an ftyp box, or one of the atoms an
// older movie starts with.
func quickTime(head []byte) bool {
	if isoMedia(head) {
		return true
	}
	if len(head) < 8 {
		return false
	}
	switch string(head[4:8]) {
	case "moov", "mdat", "wide", "free", "skip", "pnot":
		return true
	}

	return false
}

// mp3 matches an MP3 file: an ID3 tag, or an MPEG audio frame.
func mp3(head []byte) bool {
	if bytes.HasPrefix(head, []byte("ID3")) {
		return true
	}

	return len(head) >= 2 && head[0] == 0xff && head[1]&0xe0 == 0xe0
}
