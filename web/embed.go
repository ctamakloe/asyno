// Package web holds the workspace's static files, embedded into the acyno binary.
// Plain HTML/CSS/JS with no build step: edit and rebuild with the Go toolchain alone.
package web

import "embed"

//go:embed index.html app.js styles.css
var Assets embed.FS
