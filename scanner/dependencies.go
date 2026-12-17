package scanner

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

func (a *analyzer) goRequirements(yield func(name, version string, indirect bool)) {
	inRequire := false
	for _, line := range strings.Split(a.sources["go.mod"], "\n") {
		text, comment, _ := strings.Cut(line, "//")
		text = strings.TrimSpace(text)
		if strings.HasPrefix(text, "require ") {
			text = strings.TrimSpace(strings.TrimPrefix(text, "require "))
			if strings.HasPrefix(text, "(") {
				inRequire = true
				text = strings.TrimSpace(strings.TrimPrefix(text, "("))
			}
		} else if !inRequire {
			continue
		}
		end := strings.HasSuffix(text, ")")
		if end {
			text = strings.TrimSpace(strings.TrimSuffix(text, ")"))
			inRequire = false
		}
		parts := strings.Fields(text)
		if len(parts) >= 2 {
			name := parts[0]
			version := parts[1]
			if strings.HasPrefix(name, "\"") {
				name, _ = strconv.Unquote(name)
			}
			if strings.HasPrefix(version, "\"") {
				version, _ = strconv.Unquote(version)
			}
			yield(name, version, strings.TrimSpace(comment) == "indirect")
		}
	}
}

func (a *analyzer) projectDependencies() []any {
	result := []any{}
	a.goRequirements(func(name, version string, indirect bool) {
		result = append(result, mapData("name", name, "version", version, "ecosystem", "go", "dev", false, "indirect", indirect))
	})
	full := filepath.Join(a.root, "package.json")
	if info, err := os.Lstat(full); err == nil && info.Mode().IsRegular() {
		if info.Size() > a.opts.MaxFileBytes {
			a.diag("package-metadata", "package.json", 0, "package.json exceeds source size limit")
		} else if raw, err := readBounded(a.fs, "package.json", a.opts.MaxFileBytes); err == nil {
			var pkg struct {
				Dependencies    map[string]string `json:"dependencies"`
				DevDependencies map[string]string `json:"devDependencies"`
			}
			if err := json.Unmarshal(raw, &pkg); err != nil {
				a.diag("package-metadata", "package.json", 0, "Cannot parse package.json dependency metadata")
			} else {
				a.sources["package.json"] = string(raw)
				for _, set := range []struct {
					deps map[string]string
					dev  bool
				}{{pkg.Dependencies, false}, {pkg.DevDependencies, true}} {
					for name, version := range set.deps {
						result = append(result, mapData("name", name, "version", version, "ecosystem", "npm", "dev", set.dev))
					}
				}
			}
		}
	}
	sort.Slice(result, func(i, j int) bool {
		l, r := result[i].(map[string]any), result[j].(map[string]any)
		return l["ecosystem"].(string)+l["name"].(string) < r["ecosystem"].(string)+r["name"].(string)
	})
	return result
}
