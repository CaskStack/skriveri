package skriveri

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"go.laravel.com/inertia"
	"go.laravel.com/web"
)

// structureIndex sends source definitions, keeping imports separate from
// the local fields the editor can reorder.
func (c *CMS) structureIndex(r *web.Request) *web.Response {
	catalog, err := c.Structure(r)
	if err != nil {
		return c.PanelFailure(r, err)
	}
	return c.render(r, &PanelPage{Component: "Structure/Index", Props: inertia.Props{
		"structure": catalog,
	}})
}

// structureSave returns the whole updated catalog, including the version
// the next save must use. A conflict leaves the editor's draft in place.
func (c *CMS) structureSave(r *web.Request) *web.Response {
	if err := c.Authorize(r, StructureAbility()); err != nil {
		return structureFailure(err)
	}
	if !r.IsJSON() {
		return structureProblem(http.StatusUnsupportedMediaType, "invalid_content_type", "Send the definition as application/json.")
	}
	var change *StructureChange
	dec := json.NewDecoder(r.Body)
	dec.UseNumber()
	dec.DisallowUnknownFields()
	if dec.Decode(&change) != nil || change == nil || dec.Decode(new(any)) != io.EOF {
		return structureProblem(http.StatusBadRequest, "invalid_json", "Send one JSON object with a version, a definition and an optional create flag.")
	}
	catalog, err := c.SaveStructure(r, *change)
	if err != nil {
		return structureFailure(err)
	}

	return web.JSON(catalog)
}

func structureFailure(err error) *web.Response {
	if ferr := asForbidden(err); ferr != nil {
		return forbiddenJSON(ferr)
	}
	var problem *StructureError
	if errors.As(err, &problem) {
		status := http.StatusUnprocessableEntity
		if problem.Code == "structure_conflict" {
			status = http.StatusConflict
		}
		return structureProblem(status, problem.Code, problem.Message)
	}
	return web.Fail(err)
}

func structureProblem(status int, code, message string) *web.Response {
	return web.JSON(map[string]string{"message": message, "code": code}).WithStatus(status)
}
