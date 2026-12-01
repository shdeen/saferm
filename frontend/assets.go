// Package frontend embeds the built desktop interface.
package frontend

import "embed"

// Assets exposes the embedded dist directory and its contents.
//
//go:embed all:dist
var Assets embed.FS
