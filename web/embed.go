package web

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var distAssets embed.FS

// DistFS returns the built frontend filesystem rooted at web/dist.
func DistFS() (fs.FS, error) {
	return fs.Sub(distAssets, "dist")
}
