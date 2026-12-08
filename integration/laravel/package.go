// Package brainlaravel optionally mounts Brain in a local Laravel Go app.
// Prefer the standalone CLI when the application does not need an embedded viewer.
// Embedded integration requires both the braindev build tag and a local/testing
// application environment. It never enables itself in production.
package brainlaravel

// Options identifies the source project and private snapshot location.
type Options struct {
	// Project defaults to Laravel's configured application base path.
	Project string
	// Snapshot defaults to Project/.brain/snapshot.json.
	Snapshot string
	// BuildTags adds application-specific source tags. braindev is always enabled
	// because this package only registers in a development-tagged application.
	BuildTags []string
}

// Package is an explicitly installed Laravel package.
type Package struct{ options Options }

// New creates a package. Register checks development-only requirements before
// scanning or writing anything.
func New(options Options) *Package { return &Package{options: options} }
