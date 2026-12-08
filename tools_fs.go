package main

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// The file tools read and write the workspace. They accept relative paths
// (from the workspace root) and absolute ones; the approval policy decides
// whether a path outside the workspace needs a yes first.

const (
	readFileLimit  = 2000
	readFileMax    = 8 << 20
	grepFileMax    = 2 << 20
	walkMatchLimit = 200
	listDirLimit   = 500
)

// toolSkipDirs are folders that hold no files an agent should search by
// default: generated output, dependencies and version control.
var toolSkipDirs = map[string]bool{
	".git":         true,
	"node_modules": true,
	"vendor":       true,
	"build":        true,
	".mygo":        true,
	".cache":       true,
	"dist":         true,
}

// resolveToolPath turns a tool's path argument into an absolute path and
// reports whether it stays inside the workspace. Symlinks are resolved for
// the decision, so a link in the workspace cannot smuggle access outside it.
func (a *app) resolveToolPath(path string) (string, bool) {
	path = strings.TrimSpace(path)
	if path == "" {
		path = "."
	}
	var abs string
	if filepath.IsAbs(path) {
		abs = filepath.Clean(path)
	} else {
		abs = filepath.Clean(filepath.Join(a.workspaceRoot, path))
	}
	if a.workspaceRoot == "" {
		return abs, false
	}
	root := a.workspaceRoot
	if resolved, err := filepath.EvalSymlinks(root); err == nil {
		root = resolved
	}
	target := abs
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		target = resolved
	} else if parent, err := filepath.EvalSymlinks(filepath.Dir(abs)); err == nil {
		// A new file: its parent is what a symlink would redirect.
		target = filepath.Join(parent, filepath.Base(abs))
	}
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return abs, false
	}
	inside := rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
	return abs, inside
}

// toolDisplayPath names a file the way the conversation reads it: relative
// to the workspace when it is inside, absolute otherwise.
func (a *app) toolDisplayPath(abs string) string {
	if a.workspaceRoot != "" {
		if rel, err := filepath.Rel(a.workspaceRoot, abs); err == nil && rel != ".." &&
			!strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return filepath.ToSlash(rel)
		}
	}
	return abs
}

// readFileTool returns numbered lines. The model gets a stable view of the
// file it may then edit.
func (a *app) readFileTool(call *toolCall) toolResult {
	var args struct {
		Path   string `json:"path"`
		Offset int    `json:"offset"`
		Limit  int    `json:"limit"`
	}
	if err := decodeToolArgs(call.Arguments, &args); err != nil {
		return toolResult{Text: err.Error(), IsError: true}
	}
	abs, _ := a.resolveToolPath(args.Path)
	info, err := os.Stat(abs)
	if err != nil {
		return toolResult{Text: fmt.Sprintf("读取 %s：%v", a.toolDisplayPath(abs), err), IsError: true}
	}
	if info.IsDir() {
		return toolResult{Text: fmt.Sprintf("%s 是目录，请用 list_dir。", a.toolDisplayPath(abs)), IsError: true}
	}
	if info.Size() > readFileMax {
		return toolResult{Text: fmt.Sprintf("%s 太大（%d 字节），请用 grep 或分段读取。", a.toolDisplayPath(abs), info.Size()), IsError: true}
	}
	data, err := os.ReadFile(abs)
	if err != nil {
		return toolResult{Text: fmt.Sprintf("读取 %s：%v", a.toolDisplayPath(abs), err), IsError: true}
	}
	if bytes.IndexByte(data[:min(len(data), 4096)], 0) >= 0 {
		return toolResult{Text: fmt.Sprintf("%s 看起来是二进制文件。", a.toolDisplayPath(abs)), IsError: true}
	}
	lines := strings.Split(string(data), "\n")
	start := args.Offset
	if start < 0 {
		start = 0
	}
	if start > len(lines) {
		start = len(lines)
	}
	limit := args.Limit
	if limit <= 0 {
		limit = readFileLimit
	}
	if limit > readFileLimit*2 {
		limit = readFileLimit * 2
	}
	end := min(start+limit, len(lines))
	var b strings.Builder
	fmt.Fprintf(&b, "%s（%d 行）\n", a.toolDisplayPath(abs), len(lines))
	for i := start; i < end; i++ {
		fmt.Fprintf(&b, "%d: %s\n", i+1, lines[i])
	}
	if end < len(lines) {
		fmt.Fprintf(&b, "…（还剩 %d 行，用 offset=%d 继续）", len(lines)-end, end)
	}
	return toolResult{Text: b.String()}
}

// writeFileTool replaces a file's contents through a temporary file, so a
// failure never leaves half a write behind.
func (a *app) writeFileTool(call *toolCall) toolResult {
	var args struct {
		Path    string `json:"path"`
		Content string `json:"content"`
	}
	if err := decodeToolArgs(call.Arguments, &args); err != nil {
		return toolResult{Text: err.Error(), IsError: true}
	}
	if strings.TrimSpace(args.Path) == "" {
		return toolResult{Text: "缺少 path 参数。", IsError: true}
	}
	abs, _ := a.resolveToolPath(args.Path)
	if info, err := os.Stat(abs); err == nil && info.IsDir() {
		return toolResult{Text: fmt.Sprintf("%s 是目录。", a.toolDisplayPath(abs)), IsError: true}
	}
	if err := writeFileAtomic(abs, []byte(args.Content)); err != nil {
		return toolResult{Text: fmt.Sprintf("写入 %s：%v", a.toolDisplayPath(abs), err), IsError: true}
	}
	return toolResult{Text: fmt.Sprintf("已写入 %s（%d 字节）。", a.toolDisplayPath(abs), len(args.Content))}
}

// editFileTool replaces an exact string, requiring a unique match unless
// replace_all is set.
func (a *app) editFileTool(call *toolCall) toolResult {
	var args struct {
		Path       string `json:"path"`
		OldString  string `json:"old_string"`
		NewString  string `json:"new_string"`
		ReplaceAll bool   `json:"replace_all"`
	}
	if err := decodeToolArgs(call.Arguments, &args); err != nil {
		return toolResult{Text: err.Error(), IsError: true}
	}
	if args.OldString == "" {
		return toolResult{Text: "old_string 不能为空。", IsError: true}
	}
	abs, _ := a.resolveToolPath(args.Path)
	data, err := os.ReadFile(abs)
	if err != nil {
		return toolResult{Text: fmt.Sprintf("读取 %s：%v", a.toolDisplayPath(abs), err), IsError: true}
	}
	text := string(data)
	count := strings.Count(text, args.OldString)
	switch {
	case count == 0:
		return toolResult{Text: fmt.Sprintf("%s 里没有找到 old_string。", a.toolDisplayPath(abs)), IsError: true}
	case count > 1 && !args.ReplaceAll:
		return toolResult{Text: fmt.Sprintf("old_string 在 %s 里出现了 %d 次；请写得更独特，或设 replace_all=true。", a.toolDisplayPath(abs), count), IsError: true}
	}
	updated := strings.Replace(text, args.OldString, args.NewString, -1)
	if !args.ReplaceAll {
		updated = strings.Replace(text, args.OldString, args.NewString, 1)
	}
	if err := writeFileAtomic(abs, []byte(updated)); err != nil {
		return toolResult{Text: fmt.Sprintf("写入 %s：%v", a.toolDisplayPath(abs), err), IsError: true}
	}
	return toolResult{Text: fmt.Sprintf("已编辑 %s，替换 %d 处。", a.toolDisplayPath(abs), count)}
}

// listDirTool lists one directory.
func (a *app) listDirTool(call *toolCall) toolResult {
	var args struct {
		Path string `json:"path"`
	}
	if err := decodeToolArgs(call.Arguments, &args); err != nil {
		return toolResult{Text: err.Error(), IsError: true}
	}
	abs, _ := a.resolveToolPath(args.Path)
	entries, err := os.ReadDir(abs)
	if err != nil {
		return toolResult{Text: fmt.Sprintf("列出 %s：%v", a.toolDisplayPath(abs), err), IsError: true}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n", a.toolDisplayPath(abs))
	for i, entry := range entries {
		if i >= listDirLimit {
			fmt.Fprintf(&b, "…（还有 %d 项）", len(entries)-listDirLimit)
			break
		}
		name := entry.Name()
		if entry.IsDir() {
			name += "/"
		}
		b.WriteString(name)
		b.WriteByte('\n')
	}
	if len(entries) == 0 {
		b.WriteString("（空目录）")
	}
	return toolResult{Text: b.String()}
}

// globTool walks the workspace matching a glob. A pattern without a slash
// matches at any depth, as shell file finders usually do.
func (a *app) globTool(call *toolCall) toolResult {
	var args struct {
		Pattern string `json:"pattern"`
		Path    string `json:"path"`
	}
	if err := decodeToolArgs(call.Arguments, &args); err != nil {
		return toolResult{Text: err.Error(), IsError: true}
	}
	if strings.TrimSpace(args.Pattern) == "" {
		return toolResult{Text: "缺少 pattern 参数。", IsError: true}
	}
	pattern := filepath.ToSlash(strings.TrimSpace(args.Pattern))
	if !strings.Contains(pattern, "/") {
		pattern = "**/" + pattern
	}
	re, err := globRegexp(pattern)
	if err != nil {
		return toolResult{Text: fmt.Sprintf("glob 模式无效：%v", err), IsError: true}
	}
	root, _ := a.resolveToolPath(args.Path)
	var matches []string
	err = a.walkToolFiles(root, func(path, rel string, entry fs.DirEntry) error {
		if entry.IsDir() {
			return nil
		}
		if re.MatchString(rel) {
			matches = append(matches, filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil {
		return toolResult{Text: fmt.Sprintf("查找失败：%v", err), IsError: true}
	}
	sort.Strings(matches)
	var b strings.Builder
	fmt.Fprintf(&b, "%s：%d 个匹配\n", pattern, len(matches))
	for i, match := range matches {
		if i >= walkMatchLimit {
			fmt.Fprintf(&b, "…（还有 %d 个）", len(matches)-walkMatchLimit)
			break
		}
		b.WriteString(match)
		b.WriteByte('\n')
	}
	if len(matches) == 0 {
		b.WriteString("没有匹配的文件。")
	}
	return toolResult{Text: b.String()}
}

// grepTool searches file contents. It is deliberately plain Go: no external
// binary to install, and the skip list keeps it fast in a project.
func (a *app) grepTool(call *toolCall) toolResult {
	var args struct {
		Pattern    string `json:"pattern"`
		Path       string `json:"path"`
		Glob       string `json:"glob"`
		IgnoreCase bool   `json:"ignore_case"`
	}
	if err := decodeToolArgs(call.Arguments, &args); err != nil {
		return toolResult{Text: err.Error(), IsError: true}
	}
	if args.Pattern == "" {
		return toolResult{Text: "缺少 pattern 参数。", IsError: true}
	}
	expr := args.Pattern
	if args.IgnoreCase {
		expr = "(?i)" + expr
	}
	re, err := regexp.Compile(expr)
	if err != nil {
		return toolResult{Text: fmt.Sprintf("正则表达式无效：%v", err), IsError: true}
	}
	var globRe *regexp.Regexp
	if strings.TrimSpace(args.Glob) != "" {
		pattern := filepath.ToSlash(strings.TrimSpace(args.Glob))
		if !strings.Contains(pattern, "/") {
			pattern = "**/" + pattern
		}
		globRe, err = globRegexp(pattern)
		if err != nil {
			return toolResult{Text: fmt.Sprintf("glob 模式无效：%v", err), IsError: true}
		}
	}
	root, _ := a.resolveToolPath(args.Path)
	found := 0
	files := 0
	var b strings.Builder
	err = a.walkToolFiles(root, func(path, rel string, entry fs.DirEntry) error {
		if entry.IsDir() {
			return nil
		}
		if globRe != nil && !globRe.MatchString(rel) {
			return nil
		}
		if info, err := entry.Info(); err == nil && info.Size() > grepFileMax {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		if bytes.IndexByte(data[:min(len(data), 4096)], 0) >= 0 {
			return nil
		}
		files++
		lines := strings.Split(string(data), "\n")
		for i, line := range lines {
			if !re.MatchString(line) {
				continue
			}
			found++
			if found > walkMatchLimit {
				return fs.SkipAll
			}
			fmt.Fprintf(&b, "%s:%d: %s\n", filepath.ToSlash(rel), i+1, truncateRunes(line, 300))
		}
		return nil
	})
	if err != nil {
		return toolResult{Text: fmt.Sprintf("搜索失败：%v", err), IsError: true}
	}
	var out strings.Builder
	fmt.Fprintf(&out, "在 %d 个文件中找到 %d 处匹配\n", files, found)
	if found == 0 {
		out.WriteString("没有找到匹配。")
	} else {
		out.WriteString(b.String())
		if found > walkMatchLimit {
			out.WriteString("…（匹配过多，已截断）")
		}
	}
	return toolResult{Text: out.String()}
}

// walkToolFiles walks root, skipping generated and dependency folders. rel
// is slash-separated and relative to root.
func (a *app) walkToolFiles(root string, fn func(path, rel string, entry fs.DirEntry) error) error {
	info, err := os.Stat(root)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		// A single file is the root: search just it.
		return fn(root, a.toolDisplayPath(root), fs.FileInfoToDirEntry(info))
	}
	return filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if entry.IsDir() && path != root {
			name := entry.Name()
			if toolSkipDirs[name] || (strings.HasPrefix(name, ".") && name != ".agents" && name != ".agent") {
				return filepath.SkipDir
			}
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return nil
		}
		return fn(path, filepath.ToSlash(rel), entry)
	})
}

// globRegexp turns a slash-separated glob into an anchored regular
// expression. ** crosses directories, * and ? stay within one.
func globRegexp(pattern string) (*regexp.Regexp, error) {
	var b strings.Builder
	b.WriteString("^")
	for i := 0; i < len(pattern); i++ {
		c := pattern[i]
		switch c {
		case '*':
			if i+1 < len(pattern) && pattern[i+1] == '*' {
				i++
				if i+1 < len(pattern) && pattern[i+1] == '/' {
					i++
					b.WriteString("(?:.*/)?")
				} else {
					b.WriteString(".*")
				}
			} else {
				b.WriteString("[^/]*")
			}
		case '?':
			b.WriteString("[^/]")
		case '.', '+', '(', ')', '|', '^', '$', '[', ']', '{', '}', '\\':
			b.WriteByte('\\')
			b.WriteByte(c)
		default:
			b.WriteByte(c)
		}
	}
	b.WriteString("$")
	return regexp.Compile(b.String())
}

// writeFileAtomic writes through a temporary file in the same directory,
// keeping an existing file's mode.
func writeFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	mode := fs.FileMode(0o644)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	tmp, err := os.CreateTemp(dir, ".jagent-write-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(name, mode); err != nil {
		return err
	}
	return os.Rename(name, path)
}

// truncateRunes cuts a string to n runes, for one-line previews.
func truncateRunes(s string, n int) string {
	runes := []rune(s)
	if len(runes) <= n {
		return s
	}
	return string(runes[:n]) + "…"
}
