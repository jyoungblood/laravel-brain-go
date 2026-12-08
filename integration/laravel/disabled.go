//go:build !braindev

package brainlaravel

import (
	"errors"
	laravel "go.laravel.com"
)

// Register rejects integration in ordinary application builds. Put the import
// and Options.Packages entry in a braindev-tagged application file as well, so
// the production executable does not include this package at all.
func (*Package) Register(*laravel.Registrar) error {
	return errors.New("Brain integration requires the braindev build tag; use the standalone CLI or a development-only application file")
}

var _ laravel.Package = (*Package)(nil)
