package mcp

import (
	"context"
	"errors"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/caskstack/skriveri/storage"
)

// The resources' URIs.
const (
	// CollectionsURI is the resource listing the collections, as
	// list_collections returns them.
	CollectionsURI = "skriveri://collections"
	// SchemaURITemplate is the resource template of a collection's JSON
	// Schema, as get_collection returns it.
	SchemaURITemplate = "skriveri://collections/{handle}/schema"
)

// addResources adds the collections list and each collection's schema as
// resources, for clients that read context from resources.
func addResources(server *sdk.Server, svc Service) {
	t := &tools{svc: svc}
	server.AddResource(&sdk.Resource{
		URI:         CollectionsURI,
		Name:        "collections",
		Title:       "Collections",
		Description: "The content collections with their handle, title, dated, route, blueprint, and entry count.",
		MIMEType:    "application/json",
	}, func(ctx context.Context, req *sdk.ReadResourceRequest) (*sdk.ReadResourceResult, error) {
		list, err := t.collectionsJSON(ctx)
		if err != nil {
			return nil, err
		}

		return jsonResource(CollectionsURI, map[string]any{"collections": list}), nil
	})

	server.AddResourceTemplate(&sdk.ResourceTemplate{
		URITemplate: SchemaURITemplate,
		Name:        "collection-schema",
		Title:       "Collection schema",
		Description: "The JSON Schema (draft 2020-12) that an entry's data in the collection must satisfy.",
		MIMEType:    "application/schema+json",
	}, func(ctx context.Context, req *sdk.ReadResourceRequest) (*sdk.ReadResourceResult, error) {
		uri := req.Params.URI
		handle, ok := strings.CutPrefix(uri, "skriveri://collections/")
		if ok {
			handle, ok = strings.CutSuffix(handle, "/schema")
		}
		if !ok || handle == "" || strings.Contains(handle, "/") {
			return nil, sdk.ResourceNotFoundError(uri)
		}
		schema, err := svc.Schema(ctx, handle)
		if errors.Is(err, storage.ErrNotFound) {
			return nil, sdk.ResourceNotFoundError(uri)
		}
		if err != nil {
			return nil, err
		}

		res := jsonResource(uri, schema)
		res.Contents[0].MIMEType = "application/schema+json"

		return res, nil
	})
}

func jsonResource(uri string, v any) *sdk.ReadResourceResult {
	return &sdk.ReadResourceResult{Contents: []*sdk.ResourceContents{{
		URI:      uri,
		MIMEType: "application/json",
		Text:     indentJSON(v),
	}}}
}
