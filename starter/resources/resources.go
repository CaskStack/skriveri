// Package resources embeds the application's views, so the built binary
// carries them and a deploy needs no copy of resources/views.
package resources

import (
	"embed"
	"io/fs"
)

//go:embed views
var views embed.FS

// Views holds resources/views, with paths relative to that directory.
var Views, _ = fs.Sub(views, "views")
