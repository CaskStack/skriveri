package skriveri

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path"
	"strings"

	"go.laravel.com/inertia"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"github.com/caskstack/skriveri/content"
)

// The control panel's assets: the Assets page, and the JSON endpoints the
// page and the assets field's picker call with fetch. See "Assets" in
// docs/control-panel-contract.md.

// codeInvalidArgumentsJSON is the code of a request the JSON endpoints
// can't use at all, such as an upload without files.
const codeInvalidArgumentsJSON = codeInvalidArguments

// assetRoutes adds the assets page and endpoints to the panel's routes.
// The JSON endpoints are JSON routes, so even the framework's own
// refusals there, such as a CSRF mismatch or a body over the limit, come
// back as JSON.
func (c *CMS) assetRoutes(panel *routing.Router) {
	panel.Get("/assets", c.assetsIndex).Name("assets.index")

	api := panel.JSON()
	api.Get("/assets/browse", c.assetsBrowse).Name("assets.browse")
	api.Get("/assets/lookup", c.assetsLookup).Name("assets.lookup")
	api.Get("/assets/references", c.assetsReferences).Name("assets.references")
	api.Get("/assets/thumbnail", c.assetsThumbnail).Name("assets.thumbnail")
	api.Post("/assets/metadata", c.assetsMetadata).Name("assets.metadata")
	api.Post("/assets/move", c.assetsMove).Name("assets.move")
	api.Post("/assets", c.assetsStore).Name("assets.store").
		// Each file may have AssetMaxSize bytes; the form around them
		// gets a mebibyte.
		Limits(web.Limits{Uploads: c.cfg.AssetMaxSize*MaxUploadFiles + 1<<20, Files: MaxUploadFiles})
	api.Delete("/assets", c.assetsDestroy).Name("assets.destroy")
	api.Post("/assets/folders", c.assetFoldersStore).Name("assets.folders.store")
	api.Delete("/assets/folders", c.assetFoldersDestroy).Name("assets.folders.destroy")
}

// assetsIndex answers GET /assets?dir= with the Assets/Index page. An
// unknown or invalid dir is a 404. When assets can't be used, the page
// still renders, with available false and the problem.
func (c *CMS) assetsIndex(r *web.Request) *web.Response {
	if err := c.allowAssets(r, "view"); err != nil {
		if ferr := asForbidden(err); ferr != nil {
			return forbidden(r, ferr)
		}
		return web.Fail(err)
	}
	listing, res := c.assetListing(r)
	if res != nil {
		if res.Status == http.StatusNotFound {
			return web.Abort(http.StatusNotFound)
		}
		return res
	}

	return inertia.Render("Assets/Index", inertia.Props(listing))
}

// assetsBrowse answers GET /assets/browse?dir= with the same listing as
// JSON, for the assets field's picker.
func (c *CMS) assetsBrowse(r *web.Request) *web.Response {
	listing, res := c.assetListing(r)
	if res != nil {
		return res
	}

	return web.JSON(listing)
}

// assetListing returns an AssetListing for the dir in the query string,
// or the error response for it: a 404 for an unknown or invalid dir.
func (c *CMS) assetListing(r *web.Request) (map[string]any, *web.Response) {
	dir := r.URL.Query().Get("dir")
	if err := content.CheckAssetPath(dir, "dir", true); err != nil {
		return nil, assetErrorResponse(err, http.StatusNotFound)
	}
	out := map[string]any{
		"dir":         dir,
		"breadcrumbs": breadcrumbs(dir),
		"folders":     []map[string]any{},
		"assets":      []map[string]any{},
		"upload": map[string]any{
			"max_bytes":  c.cfg.AssetMaxSize,
			"max_files":  MaxUploadFiles,
			"extensions": c.cfg.AssetExtensions,
		},
		"available": true,
	}
	listing, err := c.Assets(r, dir)
	var aerr *content.AssetError
	switch {
	case asForbidden(err) != nil:
		return nil, forbiddenJSON(asForbidden(err))
	case errors.As(err, &aerr) && aerr.Code == content.AssetsUnavailable:
		out["available"] = false
		out["problem"] = assetPanelMessage(aerr)
		return out, nil
	case errors.As(err, &aerr):
		return nil, assetFailure(err)
	case err != nil:
		out["available"] = false
		out["problem"] = sentence(fmt.Sprintf("the assets can't be read right now: %v", err))
		return out, nil
	}
	l := assetListingJSON(listing)
	out["folders"], out["assets"] = l["folders"], l["assets"]

	return out, nil
}

// breadcrumbs returns the crumbs from the assets root to dir.
func breadcrumbs(dir string) []map[string]string {
	crumbs := []map[string]string{{"name": "Assets", "dir": ""}}
	if dir == "" {
		return crumbs
	}
	var walked []string
	for _, seg := range strings.Split(dir, "/") {
		walked = append(walked, seg)
		crumbs = append(crumbs, map[string]string{"name": seg, "dir": path.Join(walked...)})
	}

	return crumbs
}

// assetsLookup answers GET /assets/lookup?path=a&path=b with the assets at
// the paths, null for those that aren't there.
func (c *CMS) assetsLookup(r *web.Request) *web.Response {
	q := r.URL.Query()
	paths := append(q["path"], q["path[]"]...)
	if len(paths) > maxAssetLookups {
		return assetJSONError(http.StatusUnprocessableEntity, codeInvalidArgumentsJSON,
			fmt.Sprintf("Ask for at most %d assets at once.", maxAssetLookups), map[string][]string{"path": {fmt.Sprintf("Ask for at most %d paths.", maxAssetLookups)}})
	}
	found, err := c.LookupAssets(r, paths)
	if err != nil {
		return assetFailure(err)
	}
	out := make(map[string]any, len(found))
	for p, a := range found {
		if a == nil {
			out[p] = nil
		} else {
			out[p] = assetJSON(a)
		}
	}

	return web.JSON(map[string]any{"assets": out})
}

// assetsReferences answers GET /assets/references?path= with the entries
// that use an asset.
func (c *CMS) assetsReferences(r *web.Request) *web.Response {
	refs, err := c.AssetReferences(r, r.URL.Query().Get("path"))
	if err != nil {
		return assetFailure(err)
	}
	out := make([]map[string]any, len(refs))
	for i, ref := range refs {
		out[i] = assetReferenceJSON(ref, c.cfg.ControlPanelPath)
	}

	return web.JSON(map[string]any{"references": out})
}

// assetsThumbnail resolves the current image on demand. The URL of the
// variant can be cached, but a replacement may change the URL at any time.
func (c *CMS) assetsThumbnail(r *web.Request) *web.Response {
	url, err := c.AssetThumbnail(r, r.URL.Query().Get("path"))
	if err != nil {
		return assetFailure(err)
	}

	return web.JSON(map[string]string{"url": url}).WithHeader("Cache-Control", "private, no-store")
}

// assetsMetadata replaces both fields. An omitted value must not silently
// clear an editor's existing description.
func (c *CMS) assetsMetadata(r *web.Request) *web.Response {
	var body struct {
		Path    string  `json:"path"`
		Alt     *string `json:"alt"`
		Caption *string `json:"caption"`
	}
	// BindInto normalizes empty strings to nil. Here an explicit empty
	// string clears a value, while an absent or null field is invalid.
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if dec.Decode(&body) != nil || dec.Decode(new(any)) != io.EOF || body.Alt == nil || body.Caption == nil || body.Path == "" {
		return assetJSONError(http.StatusBadRequest, codeInvalidArgumentsJSON, "Send the asset path, alt text and caption. Use an empty string to clear a field.", nil)
	}
	a, err := c.SetAssetMetadata(r, body.Path, *body.Alt, *body.Caption)
	if err != nil {
		return assetFailure(err)
	}

	return web.JSON(map[string]any{"asset": assetJSON(a)})
}

// assetsMove renames a file or moves it into a different folder.
func (c *CMS) assetsMove(r *web.Request) *web.Response {
	var body struct {
		From string `json:"from"`
		To   string `json:"to"`
	}
	if err := r.BindInto(&body); err != nil || body.From == "" || body.To == "" {
		return assetJSONError(http.StatusBadRequest, codeInvalidArgumentsJSON, "Send the current path and the new path, including the file name.", nil)
	}
	a, err := c.MoveAsset(r, body.From, body.To)
	if err != nil {
		return assetFailure(err)
	}

	return web.JSON(map[string]any{"asset": assetJSON(a)})
}

// assetsStore answers POST /assets, a multipart form with dir and files[],
// by storing every file, or none.
func (c *CMS) assetsStore(r *web.Request) *web.Response {
	var form struct {
		Dir   string        `json:"dir"`
		Files []*web.Upload `json:"files"`
	}
	if err := r.BindInto(&form); err != nil {
		return web.Fail(err)
	}
	var files []*web.Upload
	for _, f := range form.Files {
		if f != nil {
			files = append(files, f)
		}
	}
	if len(files) == 0 {
		return assetJSONError(http.StatusUnprocessableEntity, codeInvalidArgumentsJSON, "Choose one or more files to upload.",
			map[string][]string{"files": {"Choose one or more files to upload."}})
	}
	uploads := make([]AssetUpload, len(files))
	for i, f := range files {
		file, err := f.Open()
		if err != nil {
			return web.Fail(err)
		}
		defer file.Close()
		uploads[i] = AssetUpload{Name: f.Name, Content: file}
	}
	stored, err := c.StoreAssets(r, form.Dir, uploads)
	if err != nil {
		return assetFailure(err)
	}

	return web.JSON(map[string]any{"assets": assetsJSON(stored)}).WithStatus(http.StatusCreated)
}

// assetsDestroy answers DELETE /assets?path=.
func (c *CMS) assetsDestroy(r *web.Request) *web.Response {
	p := r.URL.Query().Get("path")
	if err := c.DeleteAsset(r, p); err != nil {
		return assetFailure(err)
	}

	return web.JSON(map[string]any{"deleted": p})
}

// assetFoldersStore answers POST /assets/folders, a JSON body {dir, name}.
func (c *CMS) assetFoldersStore(r *web.Request) *web.Response {
	var body struct {
		Dir  string `json:"dir"`
		Name string `json:"name"`
	}
	if err := r.BindInto(&body); err != nil {
		return assetJSONError(http.StatusBadRequest, codeInvalidArgumentsJSON, `Send a JSON body such as {"dir": "images", "name": "2024"}.`, nil)
	}
	folder, err := c.CreateAssetFolder(r, body.Dir, body.Name)
	if err != nil {
		return assetFailure(err)
	}

	return web.JSON(map[string]any{"folder": assetFolderJSON(*folder)}).WithStatus(http.StatusCreated)
}

// assetFoldersDestroy answers DELETE /assets/folders?path=.
func (c *CMS) assetFoldersDestroy(r *web.Request) *web.Response {
	p := r.URL.Query().Get("path")
	if err := c.DeleteAssetFolder(r, p); err != nil {
		return assetFailure(err)
	}

	return web.JSON(map[string]any{"deleted": p})
}

// assetStatus is the HTTP status of an asset error's code.
func assetStatus(code string) int {
	switch code {
	case content.AssetNotFound:
		return http.StatusNotFound
	case content.FolderNotEmpty:
		return http.StatusConflict
	case content.AssetTooLarge:
		return http.StatusRequestEntityTooLarge
	case content.AssetsUnavailable:
		return http.StatusServiceUnavailable
	}

	return http.StatusUnprocessableEntity
}

// assetFailure answers an error from the asset service as JSON:
// {message, code, errors?}, with the code's status. Errors that aren't
// the service's refusals fail as usual.
func assetFailure(err error) *web.Response {
	return assetErrorResponse(err, 0)
}

// assetErrorResponse is assetFailure with the status forced to status,
// unless it is 0.
func assetErrorResponse(err error, status int) *web.Response {
	var upErr *content.AssetUploadError
	var aerr *content.AssetError
	switch {
	case asForbidden(err) != nil:
		return forbiddenJSON(asForbidden(err))
	case errors.As(err, &upErr):
		code := upErr.Code()
		st := http.StatusUnprocessableEntity
		fields := map[string][]string{}
		for _, f := range upErr.Files {
			if f.Code == content.AssetTooLarge {
				st = http.StatusRequestEntityTooLarge
			}
			fields[fmt.Sprintf("files.%d", f.Index)] = []string{assetPanelMessage(f)}
		}
		msg := fmt.Sprintf("%d of %d files can't be uploaded, so nothing was uploaded.", len(upErr.Files), upErr.Total)
		if upErr.Total == 1 {
			msg = assetPanelMessage(upErr.Files[0])
		}
		return assetJSONError(st, code, msg, fields)
	case errors.As(err, &aerr):
		st := assetStatus(aerr.Code)
		if status != 0 {
			st = status
		}
		msg := assetPanelMessage(aerr)
		if aerr.Field == "to" {
			msg = sentence(aerr.Message)
		}
		var fields map[string][]string
		if st == http.StatusUnprocessableEntity && aerr.Field != "" {
			fields = map[string][]string{aerr.Field: {msg}}
		}
		return assetJSONError(st, aerr.Code, msg, fields)
	}

	return web.Fail(err)
}

// assetJSONError returns {message, code, errors?} with a status.
func assetJSONError(status int, code, message string, fields map[string][]string) *web.Response {
	body := map[string]any{"message": message, "code": code}
	if len(fields) > 0 {
		body["errors"] = fields
	}

	return web.JSON(body).WithStatus(status)
}
