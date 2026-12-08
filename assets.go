package brain

import (
	"embed"
	"io/fs"
)

//go:embed resources/assets
var assets embed.FS

// ViewerAssets returns the bundled, locally served upstream viewer.
func ViewerAssets() fs.FS {
	sub, err := fs.Sub(assets, "resources/assets")
	if err != nil {
		panic(err)
	}
	return sub
}
