// Package web holds embedded static assets and templ components.
package web

import (
	"embed"
	"io/fs"
)

//go:embed static
var static embed.FS

// Static is the static asset tree, rooted at web/static.
var Static, _ = fs.Sub(static, "static")
