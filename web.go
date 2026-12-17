package main

import (
	"embed"
	"io/fs"
)

// Keep the Node gesture tests out of the embedded production assets.
//
//go:embed web/index.html web/style.css web/app.mjs web/trackpad.mjs
var embeddedWeb embed.FS

func webAssets() fs.FS {
	web, err := fs.Sub(embeddedWeb, "web")
	if err != nil {
		panic(err)
	}
	return web
}
