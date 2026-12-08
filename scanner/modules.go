package scanner

import (
	"path"
	"path/filepath"
	"strconv"
	"strings"
)

// localModuleRoots follows explicit, in-project Go replace directives. Remote
// dependencies and paths outside the selected project remain opaque, and no
// module/download/build command runs during analysis.
func (a *analyzer) localModuleRoots() map[string]string {
	roots := map[string]string{}
	block := false
	for _, line := range strings.Split(a.sources["go.mod"], "\n") {
		tokens := modTokens(line)
		if len(tokens) == 0 {
			continue
		}
		if tokens[0] == "replace" {
			tokens = tokens[1:]
			if len(tokens) > 0 && tokens[0] == "(" {
				block = true
				tokens = tokens[1:]
			}
		} else if !block {
			continue
		}
		if len(tokens) > 0 && tokens[len(tokens)-1] == ")" {
			block = false
			tokens = tokens[:len(tokens)-1]
		}
		arrow := -1
		for i, t := range tokens {
			if t == "=>" {
				arrow = i
				break
			}
		}
		if arrow < 1 || arrow+1 >= len(tokens) {
			continue
		}
		target := tokens[arrow+1]
		if !strings.HasPrefix(target, ".") && !filepath.IsAbs(target) {
			continue
		}
		full := target
		if !filepath.IsAbs(full) {
			full = filepath.Join(a.root, full)
		}
		real, err := filepath.EvalSymlinks(full)
		if err != nil {
			a.diag("local-module", "go.mod", 0, "Cannot read replaced local module "+tokens[0])
			continue
		}
		rel, err := filepath.Rel(a.root, real)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			a.diag("external-local-module", "go.mod", 0, "Replaced module "+tokens[0]+" lies outside the selected project and is not read")
			continue
		}
		rel = filepath.ToSlash(rel)
		raw, err := readBounded(a.fs, path.Join(rel, "go.mod"), a.opts.MaxFileBytes)
		if err != nil {
			a.diag("local-module", "go.mod", 0, "Replaced directory has no readable go.mod: "+rel)
			continue
		}
		module := moduleName(string(raw))
		if module == "" {
			continue
		}
		roots[rel] = tokens[0]
		a.sources[path.Join(rel, "go.mod")] = string(raw)
	}
	return roots
}
func modTokens(line string) []string {
	tokens := []string{}
	for i := 0; i < len(line); {
		for i < len(line) && (line[i] == ' ' || line[i] == '\t' || line[i] == '\r') {
			i++
		}
		if i >= len(line) || strings.HasPrefix(line[i:], "//") {
			break
		}
		start := i
		if line[i] == '"' || line[i] == '`' {
			quote := line[i]
			i++
			for i < len(line) {
				if line[i] == '\\' && quote == '"' {
					i += 2
					continue
				}
				if line[i] == quote {
					i++
					break
				}
				i++
			}
			if i > len(line) {
				i = len(line)
			}
			value, err := strconv.Unquote(line[start:i])
			if err != nil {
				return nil
			}
			tokens = append(tokens, value)
		} else {
			for i < len(line) && line[i] != ' ' && line[i] != '\t' && line[i] != '\r' {
				i++
			}
			tokens = append(tokens, line[start:i])
		}
	}
	return tokens
}
func (a *analyzer) packagePath(rel string) string {
	dir := path.Dir(rel)
	root, module := ".", a.module
	for candidate, name := range a.localModules {
		if dir == candidate || strings.HasPrefix(dir, candidate+"/") {
			if root == "." || len(candidate) > len(root) {
				root, module = candidate, name
			}
		}
	}
	if root != "." {
		dir = strings.TrimPrefix(strings.TrimPrefix(dir, root), "/")
	}
	if dir != "." && dir != "" {
		module += "/" + dir
	}
	return module
}

func (a *analyzer) selectedSource(rel string) bool {
	if a.opts.SourceDirectories == nil {
		return true
	}
	for _, pattern := range a.opts.SourceDirectories {
		if filepath.IsAbs(pattern) {
			relative, err := filepath.Rel(a.root, pattern)
			if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
				continue
			}
			pattern = relative
		}
		pattern = strings.TrimSuffix(filepath.ToSlash(filepath.Clean(pattern)), "/")
		if pattern == "." {
			return true
		}
		for dir := path.Dir(rel); dir != "." && dir != "/"; dir = path.Dir(dir) {
			if dir == pattern {
				return true
			}
			if matched, _ := path.Match(pattern, dir); matched {
				return true
			}
		}
	}
	return false
}
