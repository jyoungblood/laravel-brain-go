package resources

import (
	"embed"
	"io/fs"
)

//go:embed views
var embedded embed.FS

var Views fs.FS = views()

func views() fs.FS {
	result, err := fs.Sub(embedded, "views")
	if err != nil {
		panic(err)
	}
	return result
}
