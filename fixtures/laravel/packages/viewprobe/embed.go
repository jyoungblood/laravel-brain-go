package viewprobe

import "embed"

type templateFilesystem = embed.FS

//go:embed all:views
var templates templateFilesystem
