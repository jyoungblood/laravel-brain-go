package scanner

import (
	"go/ast"
	"path"
	"sort"
	"strconv"
	"strings"
	"text/template/parse"
)

// viewEdge records literal render targets without executing application helpers.
func (r *runner) viewEdge(from string, e ast.Expr, env *scope, inertia bool) {
	r.renderViewEdge(from, e, env, inertia, false)
}

// Mail has independent HTML and plain-text template registries.
func (r *runner) mailViewEdge(from string, e ast.Expr, env *scope, text bool) {
	r.renderViewEdge(from, e, env, false, text)
}
func (r *runner) renderViewEdge(from string, e ast.Expr, env *scope, inertia, text bool) {
	name, ok := r.a.stringValue(r.file, e, env)
	if !ok {
		r.a.diag("dynamic-view", r.file.rel, r.a.line(e), "View name cannot be determined statically")
		return
	}
	id, file := r.viewTemplateNode(name, inertia, text)
	r.a.edge(from, id, "renders", "renders")
	if file == "" {
		r.a.diag("missing-view", r.file.rel, r.a.line(e), "No source template found for "+name)
	} else if !inertia {
		r.viewTemplateDependencies(id, file, map[string]bool{}, text)
	}
}

func (r *runner) viewTemplateNode(name string, inertia, text bool) (string, string) {
	file := r.a.resolveViewFormat(name, inertia, text)
	id := "view::" + name
	language := "html"
	if text {
		id = "view::text::" + name
		language = "text"
	}
	if inertia {
		language = strings.TrimPrefix(path.Ext(file), ".")
	}
	r.a.addNode(id, "view", name, mapData("name", name, "file", file, "sourceLanguage", language, "inertia", inertia, "exists", file != "", "textTemplate", text))
	return id, file
}

type templateRoot struct {
	directory string
	embeds    []string
}

func (root templateRoot) includes(file string) bool {
	if root.embeds == nil {
		return true
	}
	for _, pattern := range root.embeds {
		all := strings.HasPrefix(pattern, "all:")
		pattern = strings.TrimPrefix(pattern, "all:")
		for candidate := file; candidate != "." && candidate != "/"; candidate = path.Dir(candidate) {
			if ok, _ := path.Match(pattern, candidate); ok {
				allowed := true
				if !all && candidate != file {
					for _, part := range strings.Split(strings.TrimPrefix(file, candidate+"/"), "/") {
						if strings.HasPrefix(part, ".") || strings.HasPrefix(part, "_") {
							allowed = false
						}
					}
				}
				if allowed {
					return true
				}
			}
		}
	}
	return false
}
func (a *analyzer) resolveView(name string, inertia bool) string {
	return a.resolveViewFormat(name, inertia, false)
}
func (a *analyzer) resolveViewFormat(name string, inertia, text bool) string {
	if name == "" || strings.Contains(name, "\\") || strings.HasPrefix(name, "/") || strings.Contains(name, "..") {
		return ""
	}
	if inertia {
		var matches []string
		for _, ext := range []string{".tsx", ".jsx", ".vue", ".svelte"} {
			file := "resources/js/pages/" + name + ext
			if _, ok := a.sources[file]; ok {
				matches = append(matches, file)
			}
		}
		if len(matches) == 1 {
			return matches[0]
		}
		if len(matches) > 1 {
			a.diag("ambiguous-view", "", 0, "Multiple page sources match "+name)
		}
		return ""
	}
	roots := []templateRoot{}
	namespace := ""
	if ns, rest, ok := strings.Cut(name, "::"); ok {
		namespace = ns
		name = rest
		roots = a.packageViewDirectories(ns)
	} else {
		roots = a.applicationViewRoots()
	}
	extension := ".html"
	if text {
		extension = ".txt"
	}
	matches := a.templateMatches(name, roots, extension)
	if len(matches) != 1 {
		if len(matches) > 1 {
			a.diag("ambiguous-view", "", 0, "Multiple source templates match "+name)
		}
		return ""
	}
	if namespace != "" {
		overrideRoots := []templateRoot{}
		for _, root := range a.applicationViewRoots() {
			root.directory = path.Join(root.directory, "vendor", namespace)
			overrideRoots = append(overrideRoots, root)
		}
		overrides := a.templateMatches(name, overrideRoots, extension)
		if len(overrides) > 1 {
			a.diag("ambiguous-view", "", 0, "Multiple namespace overrides match "+name)
			return ""
		}
		if len(overrides) == 1 {
			return overrides[0]
		}
	}
	return matches[0]
}
func (a *analyzer) templateMatches(name string, roots []templateRoot, extension string) []string {
	matches := map[string]bool{}
	for file := range a.sources {
		if !strings.HasSuffix(file, extension) {
			continue
		}
		for _, root := range roots {
			rel, ok := strings.CutPrefix(file, root.directory+"/")
			if root.directory == "." {
				rel, ok = file, true
			}
			if !ok || !root.includes(file) {
				continue
			}
			if strings.ReplaceAll(strings.TrimSuffix(rel, extension), "/", ".") == name {
				matches[file] = true
			}
		}
	}
	result := make([]string, 0, len(matches))
	for file := range matches {
		result = append(result, file)
	}
	sort.Strings(result)
	return result
}

func (a *analyzer) viewDirectories() []string {
	patterns := a.opts.ViewDirectories
	if patterns == nil {
		return []string{"resources/views"}
	}
	found := map[string]bool{}
	for file := range a.sources {
		for dir := path.Dir(file); ; dir = path.Dir(dir) {
			for _, pattern := range patterns {
				if ok, _ := path.Match(pattern, dir); ok {
					found[dir] = true
				}
			}
			if dir == "." || dir == "/" {
				break
			}
		}
	}
	dirs := make([]string, 0, len(found))
	for dir := range found {
		dirs = append(dirs, dir)
	}
	sort.Strings(dirs)
	return dirs
}

func (r *runner) viewTemplateDependencies(from, file string, seen map[string]bool, text bool) {
	if seen[file] {
		return
	}
	seen[file] = true
	trees := map[string]*parse.Tree{}
	tree := parse.New(file)
	tree.Mode = parse.SkipFuncCheck
	if _, err := tree.Parse(r.a.sources[file], "{{", "}}", trees); err != nil {
		r.a.diag("invalid-view", file, 0, err.Error())
		return
	}
	visited := map[string]bool{}
	var walk func(parse.Node)
	var dependency func(string)
	dependency = func(name string) {
		if local, ok := trees[name]; ok {
			if !visited[name] {
				visited[name] = true
				walk(local.Root)
			}
			return
		}
		target := r.a.resolveViewFormat(name, false, text)
		if target == "" {
			r.a.diag("missing-view", file, 0, "No source template found for "+name)
			return
		}
		id, _ := r.viewTemplateNode(name, false, text)
		r.a.edge(from, id, "includes", "view-include")
		r.viewTemplateDependencies(id, target, seen, text)
	}
	walk = func(n parse.Node) {
		if n == nil {
			return
		}
		switch n := n.(type) {
		case *parse.ListNode:
			if n != nil {
				for _, child := range n.Nodes {
					walk(child)
				}
			}
		case *parse.TemplateNode:
			dependency(n.Name)
			walk(n.Pipe)
		case *parse.ActionNode:
			walk(n.Pipe)
		case *parse.IfNode:
			walk(n.Pipe)
			walk(n.List)
			walk(n.ElseList)
		case *parse.RangeNode:
			walk(n.Pipe)
			walk(n.List)
			walk(n.ElseList)
		case *parse.WithNode:
			walk(n.Pipe)
			walk(n.List)
			walk(n.ElseList)
		case *parse.PipeNode:
			if n != nil {
				for _, cmd := range n.Cmds {
					walk(cmd)
				}
			}
		case *parse.CommandNode:
			if len(n.Args) > 1 {
				if fn, ok := n.Args[0].(*parse.IdentifierNode); ok && fn.Ident == "render" {
					if name, ok := n.Args[1].(*parse.StringNode); ok {
						dependency(name.Text)
					} else {
						r.a.diag("dynamic-view", file, 0, "Template render target cannot be determined statically")
					}
				}
			}
			for _, arg := range n.Args {
				walk(arg)
			}
		}
	}
	// Definitions may override a layout block even without a call in this file.
	names := make([]string, 0, len(trees))
	for name := range trees {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if !visited[name] {
			visited[name] = true
			walk(trees[name].Root)
		}
	}
}

// Embed directives accept whitespace-separated patterns, optionally Go-quoted.
func embedPatterns(text string) []string {
	var patterns []string
	for text = strings.TrimSpace(text); text != ""; text = strings.TrimSpace(text) {
		if text[0] == '"' || text[0] == '`' {
			prefix, err := strconv.QuotedPrefix(text)
			if err != nil {
				return nil
			}
			value, err := strconv.Unquote(prefix)
			if err != nil {
				return nil
			}
			patterns = append(patterns, value)
			text = text[len(prefix):]
		} else {
			end := strings.IndexAny(text, " \t")
			if end < 0 {
				patterns = append(patterns, text)
				break
			}
			patterns = append(patterns, text[:end])
			text = text[end:]
		}
	}
	return patterns
}
