package tools

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"jagent/internal/chat"
	"jagent/internal/textutil"
	"jagent/internal/tool"
)

// 文件工具读写工作区。路径可以是相对于工作区根目录的路径，也可以是绝对
// 路径；工作区外的访问是否需要先征得同意由审批策略决定。

const (
	readFileLimit  = 2000
	readFileMax    = 8 << 20
	grepFileMax    = 2 << 20
	walkMatchLimit = 200
	listDirLimit   = 500
	// diffTextMax 是写入前后文本各自允许生成差异的上限；更大的文件只
	// 返回结果文本，避免把整份文件带进消息存储。
	diffTextMax = 128 << 10
)

// toolSkipDirs 是默认不应搜索的目录：生成产物、依赖与版本控制。
var toolSkipDirs = map[string]bool{
	".git":         true,
	"node_modules": true,
	"vendor":       true,
	"build":        true,
	".mygo":        true,
	".cache":       true,
	"dist":         true,
}

// ResolvePath 把工具传入的路径变成绝对路径，并报告它是否留在工作区内；
// root 为空时报告 false。判断时会解析软链接，因此工作区里的链接无法把访问
// 引到工作区外。
func ResolvePath(root, path string) (string, bool) {
	path = strings.TrimSpace(path)
	if path == "" {
		path = "."
	}
	var abs string
	if filepath.IsAbs(path) {
		abs = filepath.Clean(path)
	} else {
		abs = filepath.Clean(filepath.Join(root, path))
	}
	if root == "" {
		return abs, false
	}
	if resolved, err := filepath.EvalSymlinks(root); err == nil {
		root = resolved
	}
	target := abs
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		target = resolved
	} else if parent, err := filepath.EvalSymlinks(filepath.Dir(abs)); err == nil {
		// 新文件：软链接会重定向它的父目录，按父目录判断。
		target = filepath.Join(parent, filepath.Base(abs))
	}
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return abs, false
	}
	inside := rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
	return abs, inside
}

// DisplayPath 按对话里的读法命名文件：在工作区内时显示相对路径，否则显示
// 绝对路径。
func DisplayPath(root, abs string) string {
	if root != "" {
		if rel, err := filepath.Rel(root, abs); err == nil && rel != ".." &&
			!strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return filepath.ToSlash(rel)
		}
	}
	return abs
}

// ReadFile 返回带行号的文本，让模型拿到一份之后可以照它编辑的稳定视图。
func ReadFile(root string, call *chat.ToolCall) tool.Result {
	var args struct {
		Path   string `json:"path"`
		Offset int    `json:"offset"`
		Limit  int    `json:"limit"`
	}
	if err := tool.DecodeArgs(call.Arguments, &args); err != nil {
		return tool.Result{Text: err.Error(), IsError: true}
	}
	abs, _ := ResolvePath(root, args.Path)
	info, err := os.Stat(abs)
	if err != nil {
		return tool.Result{Text: fmt.Sprintf("读取 %s：%v", DisplayPath(root, abs), err), IsError: true}
	}
	if info.IsDir() {
		return tool.Result{Text: fmt.Sprintf("%s 是目录，请用 list_dir。", DisplayPath(root, abs)), IsError: true}
	}
	if info.Size() > readFileMax {
		return tool.Result{Text: fmt.Sprintf("%s 太大（%d 字节），请用 grep 或分段读取。", DisplayPath(root, abs), info.Size()), IsError: true}
	}
	data, err := os.ReadFile(abs)
	if err != nil {
		return tool.Result{Text: fmt.Sprintf("读取 %s：%v", DisplayPath(root, abs), err), IsError: true}
	}
	if bytes.IndexByte(data[:min(len(data), 4096)], 0) >= 0 {
		return tool.Result{Text: fmt.Sprintf("%s 看起来是二进制文件。", DisplayPath(root, abs)), IsError: true}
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
	fmt.Fprintf(&b, "%s（%d 行）\n", DisplayPath(root, abs), len(lines))
	for i := start; i < end; i++ {
		fmt.Fprintf(&b, "%d: %s\n", i+1, lines[i])
	}
	if end < len(lines) {
		fmt.Fprintf(&b, "…（还剩 %d 行，用 offset=%d 继续）", len(lines)-end, end)
	}
	return tool.Result{Text: b.String()}
}

// WriteFile 通过临时文件替换文件内容，失败时不会留下写了一半的文件。
func WriteFile(root string, call *chat.ToolCall) tool.Result {
	var args struct {
		Path    string `json:"path"`
		Content string `json:"content"`
	}
	if err := tool.DecodeArgs(call.Arguments, &args); err != nil {
		return tool.Result{Text: err.Error(), IsError: true}
	}
	if strings.TrimSpace(args.Path) == "" {
		return tool.Result{Text: "缺少 path 参数。", IsError: true}
	}
	abs, _ := ResolvePath(root, args.Path)
	if info, err := os.Stat(abs); err == nil && info.IsDir() {
		return tool.Result{Text: fmt.Sprintf("%s 是目录。", DisplayPath(root, abs)), IsError: true}
	}
	// 写入前读旧内容，供界面展示差异；读不到（新建或权限不足）不影响写入。
	var old []byte
	if data, err := os.ReadFile(abs); err == nil {
		old = data
	}
	if err := WriteFileAtomic(abs, []byte(args.Content)); err != nil {
		return tool.Result{Text: fmt.Sprintf("写入 %s：%v", DisplayPath(root, abs), err), IsError: true}
	}
	res := tool.Result{Text: fmt.Sprintf("已写入 %s（%d 字节）。", DisplayPath(root, abs), len(args.Content))}
	if len(old) <= diffTextMax && len(args.Content) <= diffTextMax {
		res.DiffOld, res.DiffNew = string(old), args.Content
	}
	return res
}

// EditFile 替换一段精确文本；除非设置 replace_all，否则要求匹配唯一。
func EditFile(root string, call *chat.ToolCall) tool.Result {
	var args struct {
		Path       string `json:"path"`
		OldString  string `json:"old_string"`
		NewString  string `json:"new_string"`
		ReplaceAll bool   `json:"replace_all"`
	}
	if err := tool.DecodeArgs(call.Arguments, &args); err != nil {
		return tool.Result{Text: err.Error(), IsError: true}
	}
	if args.OldString == "" {
		return tool.Result{Text: "old_string 不能为空。", IsError: true}
	}
	abs, _ := ResolvePath(root, args.Path)
	data, err := os.ReadFile(abs)
	if err != nil {
		return tool.Result{Text: fmt.Sprintf("读取 %s：%v", DisplayPath(root, abs), err), IsError: true}
	}
	text := string(data)
	count := strings.Count(text, args.OldString)
	switch {
	case count == 0:
		return tool.Result{Text: fmt.Sprintf("%s 里没有找到 old_string。", DisplayPath(root, abs)), IsError: true}
	case count > 1 && !args.ReplaceAll:
		return tool.Result{Text: fmt.Sprintf("old_string 在 %s 里出现了 %d 次；请写得更独特，或设 replace_all=true。", DisplayPath(root, abs), count), IsError: true}
	}
	updated := strings.Replace(text, args.OldString, args.NewString, -1)
	if !args.ReplaceAll {
		updated = strings.Replace(text, args.OldString, args.NewString, 1)
	}
	if err := WriteFileAtomic(abs, []byte(updated)); err != nil {
		return tool.Result{Text: fmt.Sprintf("写入 %s：%v", DisplayPath(root, abs), err), IsError: true}
	}
	res := tool.Result{Text: fmt.Sprintf("已编辑 %s，替换 %d 处。", DisplayPath(root, abs), count)}
	if len(text) <= diffTextMax && len(updated) <= diffTextMax {
		res.DiffOld, res.DiffNew = text, updated
	}
	return res
}

// ListDir 列出一个目录。
func ListDir(root string, call *chat.ToolCall) tool.Result {
	var args struct {
		Path string `json:"path"`
	}
	if err := tool.DecodeArgs(call.Arguments, &args); err != nil {
		return tool.Result{Text: err.Error(), IsError: true}
	}
	abs, _ := ResolvePath(root, args.Path)
	entries, err := os.ReadDir(abs)
	if err != nil {
		return tool.Result{Text: fmt.Sprintf("列出 %s：%v", DisplayPath(root, abs), err), IsError: true}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n", DisplayPath(root, abs))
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
	return tool.Result{Text: b.String()}
}

// Glob 在工作区里按 glob 模式遍历匹配。不含斜杠的模式在任意深度匹配，与
// shell 找文件的习惯一致。
func Glob(root string, call *chat.ToolCall) tool.Result {
	var args struct {
		Pattern string `json:"pattern"`
		Path    string `json:"path"`
	}
	if err := tool.DecodeArgs(call.Arguments, &args); err != nil {
		return tool.Result{Text: err.Error(), IsError: true}
	}
	if strings.TrimSpace(args.Pattern) == "" {
		return tool.Result{Text: "缺少 pattern 参数。", IsError: true}
	}
	pattern := filepath.ToSlash(strings.TrimSpace(args.Pattern))
	if !strings.Contains(pattern, "/") {
		pattern = "**/" + pattern
	}
	re, err := GlobRegexp(pattern)
	if err != nil {
		return tool.Result{Text: fmt.Sprintf("glob 模式无效：%v", err), IsError: true}
	}
	root, _ = ResolvePath(root, args.Path)
	var matches []string
	err = WalkFiles(root, func(path, rel string, entry fs.DirEntry) error {
		if entry.IsDir() {
			return nil
		}
		if re.MatchString(rel) {
			matches = append(matches, filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil {
		return tool.Result{Text: fmt.Sprintf("查找失败：%v", err), IsError: true}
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
	return tool.Result{Text: b.String()}
}

// Grep 搜索文件内容。它刻意用纯 Go 实现：不需要安装外部程序，跳过列表让
// 它在项目里保持快速。
func Grep(root string, call *chat.ToolCall) tool.Result {
	var args struct {
		Pattern    string `json:"pattern"`
		Path       string `json:"path"`
		Glob       string `json:"glob"`
		IgnoreCase bool   `json:"ignore_case"`
	}
	if err := tool.DecodeArgs(call.Arguments, &args); err != nil {
		return tool.Result{Text: err.Error(), IsError: true}
	}
	if args.Pattern == "" {
		return tool.Result{Text: "缺少 pattern 参数。", IsError: true}
	}
	expr := args.Pattern
	if args.IgnoreCase {
		expr = "(?i)" + expr
	}
	re, err := regexp.Compile(expr)
	if err != nil {
		return tool.Result{Text: fmt.Sprintf("正则表达式无效：%v", err), IsError: true}
	}
	var globRe *regexp.Regexp
	if strings.TrimSpace(args.Glob) != "" {
		pattern := filepath.ToSlash(strings.TrimSpace(args.Glob))
		if !strings.Contains(pattern, "/") {
			pattern = "**/" + pattern
		}
		globRe, err = GlobRegexp(pattern)
		if err != nil {
			return tool.Result{Text: fmt.Sprintf("glob 模式无效：%v", err), IsError: true}
		}
	}
	root, _ = ResolvePath(root, args.Path)
	found := 0
	files := 0
	var b strings.Builder
	err = WalkFiles(root, func(path, rel string, entry fs.DirEntry) error {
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
			fmt.Fprintf(&b, "%s:%d: %s\n", filepath.ToSlash(rel), i+1, textutil.TruncateRunes(line, 300))
		}
		return nil
	})
	if err != nil {
		return tool.Result{Text: fmt.Sprintf("搜索失败：%v", err), IsError: true}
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
	return tool.Result{Text: out.String()}
}

// WalkFiles 遍历 root，跳过生成产物与依赖目录。回调收到的 rel 以斜杠分隔，
// 相对于 root。
func WalkFiles(root string, fn func(path, rel string, entry fs.DirEntry) error) error {
	info, err := os.Stat(root)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		// 根是一个文件：只搜索它。
		return fn(root, DisplayPath(root, root), fs.FileInfoToDirEntry(info))
	}
	return filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if entry.IsDir() && path != root {
			name := entry.Name()
			if toolSkipDirs[name] || (strings.HasPrefix(name, ".") && name != ".agents" && name != ".agent" && name != ".jagent" && name != ".github") {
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

// GlobRegexp 把斜杠分隔的 glob 转成锚定的正则表达式。** 跨目录，* 与 ? 不
// 跨目录。
func GlobRegexp(pattern string) (*regexp.Regexp, error) {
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

// WriteFileAtomic 通过同目录下的临时文件写入，保留已有文件的权限。
func WriteFileAtomic(path string, data []byte) error {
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
