package webui

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var embedded embed.FS

// FS serves built static assets (Vite outDir → dist).
func FS() (fs.FS, error) {
	return fs.Sub(embedded, "dist")
}
