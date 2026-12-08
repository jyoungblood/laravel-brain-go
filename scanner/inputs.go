package scanner

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path"
	"sort"
	"strings"
)

// InputFingerprint hashes the same selected source universe as Scan, including
// embedded templates, module configuration, dependency metadata and reports.
// Syntax is parsed to discover embed declarations, but no semantic analysis or
// application execution occurs. New/deleted files affect the sorted input list.
func InputFingerprint(ctx context.Context, root string, opts Options) (string, error) {
	a, err := openAnalyzer(ctx, root, opts)
	if err != nil {
		return "", err
	}
	defer a.fs.Close()
	if err = a.read(); err != nil {
		return "", err
	}
	a.normalizeImports()
	// readEmbeddedViewSources is also used by Scan after its initial source walk.
	if err = a.readEmbeddedViewSources(); err != nil {
		return "", err
	}
	for _, name := range []string{"package.json", "go.sum"} {
		info, err := a.fs.Lstat(name)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return "", err
		}
		if !info.Mode().IsRegular() {
			continue
		}
		data, err := readBounded(a.fs, name, a.opts.MaxFileBytes)
		if err != nil {
			return "", err
		}
		a.sources[name] = string(data)
	}
	for _, name := range opts.SecurityReports {
		data, label, err := a.readReport(name)
		if err != nil {
			return "", err
		}
		a.sources[label] = string(data)
	}
	hash := sha256.New()
	config, err := json.Marshal(opts)
	if err != nil {
		return "", err
	}
	fmt.Fprintf(hash, "brain-go-inputs-v2\x00%s\x00", config)
	names := make([]string, 0, len(a.sources))
	for name := range a.sources {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if err = ctx.Err(); err != nil {
			return "", err
		}
		fmt.Fprintf(hash, "%s\x00%d\x00%s\x00", name, len(a.sources[name]), a.sources[name])
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

// View overrides use a directory called vendor, but Go dependency sources in
// vendor remain outside the selected source universe.
func (a *analyzer) viewVendorDirectory(directory string) bool {
	patterns := a.opts.ViewDirectories
	if patterns == nil {
		patterns = []string{"resources/views"}
	}
	parent := path.Dir(directory)
	for _, pattern := range patterns {
		if matched, _ := path.Match(pattern, parent); matched {
			return true
		}
	}
	return false
}

// Explicit view roots may live in hidden directories; this is not permission to
// discover hidden Go packages or tool/version-control metadata.
func (a *analyzer) selectedViewDirectory(directory string) bool {
	parts := strings.Split(directory, "/")
	for _, part := range parts {
		switch part {
		case ".git", ".brain", ".tools", ".codex", ".agents":
			return false
		}
	}
	for _, pattern := range a.opts.ViewDirectories {
		wanted := strings.Split(strings.TrimPrefix(path.Clean(pattern), "./"), "/")
		count := min(len(parts), len(wanted))
		matches := true
		for i := 0; i < count; i++ {
			ok, err := path.Match(wanted[i], parts[i])
			if err != nil || !ok {
				matches = false
				break
			}
		}
		if matches {
			return true
		}
	}
	return false
}
func hiddenSourceDirectory(file string) bool {
	for _, part := range strings.Split(path.Dir(file), "/") {
		if part != "." && strings.HasPrefix(part, ".") {
			return true
		}
	}
	return false
}

// Plain text is potentially private application data. Read it only when a
// selected view root (or the separate embed collector) makes it a template.
func (a *analyzer) selectedViewFile(file string) bool {
	patterns := a.opts.ViewDirectories
	if patterns == nil {
		patterns = []string{"resources/views"}
	}
	for dir := path.Dir(file); ; dir = path.Dir(dir) {
		for _, pattern := range patterns {
			if matched, _ := path.Match(pattern, dir); matched {
				return true
			}
		}
		if dir == "." || dir == "/" {
			return false
		}
	}
}
