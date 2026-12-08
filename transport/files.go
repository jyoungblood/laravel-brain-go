package transport

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	brain "github.com/jyoungblood/laravel-brain-go"
)

// SourcePath resolves a readable code/template file within the selected project.
func SourcePath(project, path string) (string, error) {
	return sourcePath(project, path, nil)
}

// A non-nil selection authorizes only files captured by the scanner. This lets
// package/custom templates use the viewer without granting arbitrary file reads.
func sourcePath(project, path string, selected map[string]string) (string, error) {
	root, err := filepath.EvalSymlinks(project)
	if err != nil {
		return "", err
	}
	root, err = filepath.Abs(root)
	if err != nil {
		return "", err
	}
	if path == "" {
		return "", errors.New("source path required")
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(root, path)
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	relative, err := filepath.Rel(root, real)
	if err != nil || !filepath.IsLocal(relative) {
		return "", errors.New("source path escapes project")
	}
	ext := filepath.Ext(real)
	template := strings.HasPrefix(filepath.ToSlash(relative), "resources/") && sourceTemplateExtension(ext) && ext != ".txt" && ext != ".gohtml"
	if selected != nil {
		if _, ok := selected[filepath.ToSlash(relative)]; !ok {
			return "", errors.New("source is not part of the selected scan")
		}
		template = sourceTemplateExtension(ext)
	}
	if ext != ".go" && !template {
		return "", errors.New("source must be Go code or a resources template")
	}
	st, err := os.Stat(real)
	if err != nil {
		return "", err
	}
	if !st.Mode().IsRegular() {
		return "", errors.New("source is not a regular file")
	}
	return real, nil
}

func ReadSource(project, path string) (string, error) {
	return readSource(project, path, nil)
}
func sourceTemplateExtension(ext string) bool {
	switch ext {
	case ".html", ".gohtml", ".tmpl", ".txt", ".tsx", ".ts", ".jsx", ".js", ".vue", ".svelte":
		return true
	}
	return false
}
func readSelectedSource(project, path string, selected map[string]string) (string, error) {
	if selected == nil {
		selected = map[string]string{}
	}
	rel, err := selectedSnapshotPath(project, path, selected)
	if err != nil {
		return "", err
	}
	// Read the exact source that produced the displayed graph and its offsets.
	// Never reopen an authorized path: a concurrent in-root symlink replacement
	// could otherwise redirect that read to a file outside the selected inputs.
	content, ok := selected[filepath.ToSlash(rel)]
	if !ok {
		return "", errors.New("source is not part of the selected scan")
	}
	if len(content) > 4<<20 {
		return "", errors.New("source exceeds 4 MiB")
	}
	if !utf8.ValidString(content) {
		return "", errors.New("source is not UTF-8")
	}
	return content, nil
}

// Snapshot source survives file deletion or a failed refresh. Authorize the
// captured path directly, without requiring today's file to still exist. Never
// reinterpret a captured name through a replacement symlink.
func selectedSnapshotPath(project, name string, selected map[string]string) (string, error) {
	base, err := filepath.EvalSymlinks(project)
	if err != nil {
		return "", err
	}
	base, err = filepath.Abs(base)
	if err != nil {
		return "", err
	}
	if name == "" {
		return "", errors.New("source path required")
	}
	if !filepath.IsAbs(name) {
		name = filepath.Join(base, name)
	}
	rel, err := filepath.Rel(base, name)
	if err != nil || !filepath.IsLocal(rel) {
		return "", errors.New("source path escapes project")
	}
	rel = filepath.ToSlash(rel)
	if _, ok := selected[rel]; !ok {
		return "", errors.New("source is not part of the selected scan")
	}
	ext := filepath.Ext(rel)
	if ext != ".go" && !sourceTemplateExtension(ext) {
		return "", errors.New("source must be Go code or a selected template")
	}
	cursor := base
	for _, part := range strings.Split(rel, "/") {
		cursor = filepath.Join(cursor, part)
		info, err := os.Lstat(cursor)
		if os.IsNotExist(err) {
			break
		}
		if err != nil {
			return "", err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return "", errors.New("selected source path may not traverse symlinks")
		}
	}
	return rel, nil
}

func readSource(project, path string, selected map[string]string) (string, error) {
	real, err := sourcePath(project, path, selected)
	if err != nil {
		return "", err
	}
	root, err := os.OpenRoot(project)
	if err != nil {
		return "", err
	}
	defer root.Close()
	base, err := filepath.EvalSymlinks(project)
	if err != nil {
		return "", err
	}
	base, err = filepath.Abs(base)
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(base, real)
	if err != nil {
		return "", err
	}
	f, err := root.Open(rel)
	if err != nil {
		return "", err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 4<<20+1))
	if err != nil {
		return "", err
	}
	if len(b) > 4<<20 {
		return "", errors.New("source exceeds 4 MiB")
	}
	if !utf8.Valid(b) {
		return "", errors.New("source is not UTF-8")
	}
	return string(b), nil
}

type ruleTarget struct{ Name, Path, Label string }

var ruleTargets = []ruleTarget{{"claude", "CLAUDE.md", "Claude"}, {"cursor", ".cursor/rules/laravel-brain.mdc", "Cursor"}, {"windsurf", ".windsurf/rules/laravel-brain.md", "Windsurf"}, {"copilot", ".github/copilot-instructions.md", "GitHub Copilot"}, {"junie", ".junie/guidelines.md", "Junie"}, {"aider", "CONVENTIONS.md", "Aider"}, {"agents", "AGENTS.md", "Agents"}, {"codex", "CODEX.md", "Codex"}}

// GenerateRules preflights every destination before writing and refuses overwrites unless requested.
func GenerateRules(scan *brain.Scan, project string, names []string, force, dryRun bool) (int, map[string]any, error) {
	selected := []ruleTarget{}
	if len(names) == 0 {
		selected = append(selected, ruleTargets...)
	} else {
		seen := map[string]bool{}
		for _, name := range names {
			found := false
			for _, target := range ruleTargets {
				if name == target.Name {
					found = true
					if !seen[name] {
						selected = append(selected, target)
						seen[name] = true
					}
					break
				}
			}
			if !found {
				return 400, nil, fmt.Errorf("unknown rules target %q", name)
			}
		}
	}
	root, err := os.OpenRoot(project)
	if err != nil {
		return 400, nil, err
	}
	defer root.Close()
	existing := []map[string]any{}
	contents := map[string]string{}
	for _, target := range selected {
		cursor := ""
		for _, part := range strings.Split(target.Path, "/") {
			cursor = filepath.Join(cursor, part)
			st, err := root.Lstat(cursor)
			if err == nil && st.Mode()&os.ModeSymlink != 0 {
				return 400, nil, errors.New("rules paths may not traverse symlinks")
			}
			if err != nil && !os.IsNotExist(err) {
				return 400, nil, err
			}
		}
		if info, err := root.Stat(target.Path); err == nil {
			if !info.Mode().IsRegular() {
				return 400, nil, fmt.Errorf("rules destination %s is not a regular file", target.Path)
			}
			existing = append(existing, map[string]any{"target": target.Name, "path": target.Path, "label": target.Label})
		} else if !os.IsNotExist(err) {
			return 400, nil, err
		}
		content, err := brain.Rules(scan, target.Name)
		if err != nil {
			return 400, nil, err
		}
		contents[target.Name] = content
	}
	if len(existing) > 0 && !force && !dryRun {
		return 409, map[string]any{"existing": existing, "message": "Files already exist. Set force=true to overwrite."}, nil
	}
	results := []map[string]any{}
	for _, target := range selected {
		if !dryRun {
			if err := root.MkdirAll(filepath.Dir(target.Path), 0755); err != nil {
				return 400, nil, err
			}
			flags := os.O_WRONLY | os.O_CREATE | os.O_EXCL
			if force {
				flags = os.O_WRONLY | os.O_CREATE | os.O_TRUNC
			}
			f, err := root.OpenFile(target.Path, flags, 0644)
			if err != nil {
				return 400, nil, err
			}
			_, err = io.WriteString(f, contents[target.Name])
			closeErr := f.Close()
			if err != nil {
				return 400, nil, err
			}
			if closeErr != nil {
				return 400, nil, closeErr
			}
		}
		results = append(results, map[string]any{"target": target.Name, "path": target.Path, "label": target.Label, "success": true, "dryRun": dryRun})
	}
	return 200, map[string]any{"results": results}, nil
}

type boundedBuffer struct {
	buffer    bytes.Buffer
	limit     int
	truncated bool
}

func (b *boundedBuffer) Write(p []byte) (int, error) {
	n := len(p)
	left := b.limit - b.buffer.Len()
	if left < len(p) {
		b.truncated = true
		p = p[:max(0, left)]
	}
	_, _ = b.buffer.Write(p)
	return n, nil
}
func git(ctx context.Context, project string, limit int, args ...string) (string, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"--no-pager", "-C", project}, args...)...)
	// Git must inspect the selected project even when Brain was launched from
	// a parent process with an explicit repository/worktree environment.
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		switch key {
		case "GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_PREFIX", "GIT_LITERAL_PATHSPECS", "GIT_GLOB_PATHSPECS", "GIT_NOGLOB_PATHSPECS", "GIT_ICASE_PATHSPECS":
			continue
		}
		cmd.Env = append(cmd.Env, entry)
	}
	cmd.Env = append(cmd.Env, "GIT_OPTIONAL_LOCKS=0", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_TERMINAL_PROMPT=0")
	output := &boundedBuffer{limit: limit}
	cmd.Stdout = output
	cmd.Stderr = io.Discard
	err := cmd.Run()
	data := output.buffer.Bytes()
	for len(data) > 0 && !utf8.Valid(data) {
		data = data[:len(data)-1]
	}
	return string(data), output.truncated, err
}
func commitURL(remote, hash string) any {
	if !strings.Contains(remote, "://") {
		parts := strings.SplitN(remote, ":", 2)
		if len(parts) != 2 {
			return nil
		}
		host := parts[0]
		if i := strings.LastIndex(host, "@"); i >= 0 {
			host = host[i+1:]
		}
		remote = "https://" + host + "/" + parts[1]
	}
	u, err := url.Parse(remote)
	if err != nil || u.Hostname() == "" || !(u.Scheme == "http" || u.Scheme == "https" || u.Scheme == "ssh") {
		return nil
	}
	path := strings.TrimSuffix(strings.TrimRight(u.Path, "/"), ".git")
	if path == "" {
		return nil
	}
	kind := "commit"
	if strings.Contains(u.Hostname(), "gitlab") {
		kind = "-/commit"
	} else if strings.Contains(u.Hostname(), "bitbucket") {
		kind = "commits"
	}
	return "https://" + u.Hostname() + path + "/" + kind + "/" + hash
}

// FileHistory reports bounded, read-only Git facts for a validated source path.
// A source file with no Git history returns nil without preventing source analysis.
func FileHistory(ctx context.Context, project, path string) (map[string]any, error) {
	return fileHistory(ctx, project, path, nil)
}
func selectedFileHistory(ctx context.Context, project, path string, selected map[string]string) (map[string]any, error) {
	if selected == nil {
		selected = map[string]string{}
	}
	return fileHistory(ctx, project, path, selected)
}
func fileHistory(ctx context.Context, project, path string, selected map[string]string) (map[string]any, error) {
	var rel string
	var err error
	if selected != nil {
		// Git retains deleted files. Authorize the captured path exactly as the
		// source endpoint does, without requiring the working-tree file to exist.
		rel, err = selectedSnapshotPath(project, path, selected)
	} else {
		var real, base string
		real, err = sourcePath(project, path, nil)
		if err == nil {
			base, err = filepath.EvalSymlinks(project)
		}
		if err == nil {
			base, err = filepath.Abs(base)
		}
		if err == nil {
			rel, err = filepath.Rel(base, real)
		}
	}
	if err != nil {
		return nil, err
	}
	rel = filepath.ToSlash(rel)
	log, _, err := git(ctx, project, 200000, "log", "-1", "--format=%H%n%h%n%an%n%ae%n%aI%n%s", "--", ":(literal)"+rel)
	if err != nil {
		return nil, nil
	}
	fields := strings.Split(strings.TrimSuffix(log, "\n"), "\n")
	if len(fields) < 6 {
		return nil, nil
	}
	hash := fields[0]
	diff, truncated, _ := git(ctx, project, 200000, "show", "--format=", "--no-ext-diff", "--no-textconv", hash, "--", ":(literal)"+rel)
	if truncated {
		diff += "\n[diff truncated at 200000 bytes]\n"
	}
	prefix, _, _ := git(ctx, project, 200000, "rev-parse", "--show-prefix")
	// rev-parse adds one record terminator; leading whitespace belongs to the path.
	blob := strings.TrimSuffix(prefix, "\n") + rel
	old, oldTruncated, oldErr := git(ctx, project, 200000, "show", hash+"^:"+blob)
	newContent, newTruncated, newErr := git(ctx, project, 200000, "show", hash+":"+blob)
	remote, _, _ := git(ctx, project, 200000, "remote", "get-url", "origin")
	result := map[string]any{"hash": hash, "shortHash": fields[1], "authorName": fields[2], "authorEmail": fields[3], "date": fields[4], "subject": fields[5], "diff": diff, "truncated": truncated, "newContent": nil, "oldContent": nil, "newContentTruncated": newTruncated, "oldContentTruncated": oldTruncated, "remoteCommitUrl": commitURL(strings.TrimSpace(remote), hash)}
	if oldErr == nil {
		result["oldContent"] = old
	}
	if newErr == nil {
		result["newContent"] = newContent
	}
	return result, nil
}
