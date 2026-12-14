package app

// 这组测试直接调用 rail、附件与文件树里未导出的辅助函数，覆盖缓存命中、
// 边界输入与读盘失败的提示。它们不打开任何外部应用，也不访问网络：工作区
// 与 home 都指向 t.TempDir()。

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/egoist/mygo"
)

// zzMoreRailApp 构造一个隔离的 App：HOME 与工作区都是临时目录。
func zzMoreRailApp(t *testing.T) *App {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	a := NewApp()
	a.SuggestNext = false
	a.HomeDir = home
	a.WorkspaceRoot = t.TempDir()
	a.LaunchRoot = a.WorkspaceRoot
	a.Files = nil
	a.Chat = NewConversation()
	return a
}

// zzMoreRailPNG 生成一张 1×1 的真实 PNG，供图片解码分支使用。
func zzMoreRailPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 1, 1))
	img.Set(0, 0, color.RGBA{R: 255, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// TestRailExplorerWatchIgnored 验证只有目录会被忽略，且按最后一段
// 判断：.git、node_modules、PathLogs 之间的同名子目录同样跳过。
func TestRailExplorerWatchIgnored(t *testing.T) {
	cases := []struct {
		rel   string
		isDir bool
		want  bool
	}{
		{".git", true, true},
		{"node_modules", true, true},
		{"PathLogs", true, true},
		{"internal/node_modules", true, true},
		{"src", true, false},
		{".git", false, false},
		{"node_modules", false, false},
	}
	for _, c := range cases {
		if got := explorerWatchIgnored(c.rel, c.isDir); got != c.want {
			t.Errorf("explorerWatchIgnored(%q, %v) = %v, want %v", c.rel, c.isDir, got, c.want)
		}
	}
}

// TestRailStopExplorerWatch 验证重复停止只调用一次取消函数，并把句柄
// 清空；没有句柄时停止不做事。
func TestRailStopExplorerWatch(t *testing.T) {
	a := zzMoreRailApp(t)
	a.stopExplorerWatch() // 没有句柄时直接返回

	calls := 0
	a.ExplorerWatchCancel = func() { calls++ }
	a.stopExplorerWatch()
	a.stopExplorerWatch()
	if calls != 1 {
		t.Fatalf("cancel called %d times, want 1", calls)
	}
	if a.ExplorerWatchCancel != nil {
		t.Fatal("cancel handle was not cleared")
	}
}

// TestRailStartExplorerWatchGuards 验证没有窗口或没有工作区时不启动
// 监听。
func TestRailStartExplorerWatchGuards(t *testing.T) {
	a := zzMoreRailApp(t)
	a.Win = nil
	a.StartExplorerWatch()
	if a.ExplorerWatchCancel != nil {
		t.Fatal("watch started without a window")
	}

	a.Win = &mygo.Window{}
	a.WorkspaceRoot = ""
	a.StartExplorerWatch()
	if a.ExplorerWatchCancel != nil {
		t.Fatal("watch started without a workspace")
	}
}

// TestRailStartExplorerWatchBadRoot 验证工作区不存在时监听 goroutine
// 自己失败返回，不记故障，句柄留着等下一次切换工作区。
func TestRailStartExplorerWatchBadRoot(t *testing.T) {
	a := zzMoreRailApp(t)
	a.Win = &mygo.Window{}
	a.WorkspaceRoot = filepath.Join(t.TempDir(), "missing")
	a.StartExplorerWatch()
	if a.ExplorerWatchCancel == nil {
		t.Fatal("watch handle missing after start")
	}
	a.stopExplorerWatch()
	if a.ExplorerWatchCancel != nil {
		t.Fatal("handle kept after stop")
	}
	if a.Fault != "" {
		t.Fatalf("watch failure recorded a fault: %q", a.Fault)
	}
}

// TestRailGutterDigitsFor 验证行号槽位数按行数的十进制位数给，至少
// 一位。
func TestRailGutterDigitsFor(t *testing.T) {
	cases := []struct{ lines, want int }{
		{0, 1}, {1, 1}, {9, 1}, {10, 2}, {99, 2}, {100, 3}, {999, 3}, {100000, 6},
	}
	for _, c := range cases {
		if got := gutterDigitsFor(c.lines); got != c.want {
			t.Errorf("gutterDigitsFor(%d) = %d, want %d", c.lines, got, c.want)
		}
	}
}

// TestRailByteSize 验证字节数的短表述覆盖 B、KB、MB、GB 与超出 GB
// 的兜底。
func TestRailByteSize(t *testing.T) {
	cases := []struct {
		n    int64
		want string
	}{
		{0, "0 B"},
		{1023, "1023 B"},
		{1024, "1.0 KB"},
		{1 << 20, "1.0 MB"},
		{1 << 30, "1.0 GB"},
		{1 << 40, "1024.0 GB"},
	}
	for _, c := range cases {
		if got := byteSize(c.n); got != c.want {
			t.Errorf("byteSize(%d) = %q, want %q", c.n, got, c.want)
		}
	}
}

// TestRailDecodeRailImage 验证位图解码成功、矢量按 SVG 解码，坏数据
// 返回 nil。
func TestRailDecodeRailImage(t *testing.T) {
	if got := decodeRailImage(zzMoreRailPNG(t)); got == nil {
		t.Fatal("valid PNG did not decode")
	}
	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="10" height="10"></svg>`)
	if got := decodeRailImage(svg); got == nil {
		t.Fatal("valid SVG did not decode")
	}
	if got := decodeRailImage([]byte("not an image")); got != nil {
		t.Fatalf("garbage decoded to %T", got)
	}
}

// TestRailReadRailFileBranches 验证读盘的每条失败路径都留下可读原因，
// 成功路径建好编辑器与预览。
func TestRailReadRailFileBranches(t *testing.T) {
	root := t.TempDir()

	if f := readRailFile(root, "missing.txt"); f.Err == "" || !strings.Contains(f.Err, "no such file") {
		t.Fatalf("missing file err = %q", f.Err)
	}

	if err := os.Mkdir(filepath.Join(root, "dir"), 0o755); err != nil {
		t.Fatal(err)
	}
	if f := readRailFile(root, "dir"); !strings.Contains(f.Err, "文件夹") {
		t.Fatalf("directory err = %q", f.Err)
	}

	big := filepath.Join(root, "big.txt")
	fh, err := os.Create(big)
	if err != nil {
		t.Fatal(err)
	}
	if err := fh.Truncate(railFileMax + 1); err != nil {
		t.Fatal(err)
	}
	fh.Close()
	if f := readRailFile(root, "big.txt"); !strings.Contains(f.Err, "太大") {
		t.Fatalf("oversized err = %q", f.Err)
	}

	if err := os.WriteFile(filepath.Join(root, "bad.png"), []byte("not a png"), 0o644); err != nil {
		t.Fatal(err)
	}
	if f := readRailFile(root, "bad.png"); !strings.Contains(f.Err, "无法解码") {
		t.Fatalf("bad image err = %q", f.Err)
	}

	if err := os.WriteFile(filepath.Join(root, "dot.png"), zzMoreRailPNG(t), 0o644); err != nil {
		t.Fatal(err)
	}
	if f := readRailFile(root, "dot.png"); f.Image == nil || f.Err != "" {
		t.Fatalf("valid image: err=%q image=%v", f.Err, f.Image)
	}

	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="4" height="4"></svg>`)
	if err := os.WriteFile(filepath.Join(root, "pic.svg"), svg, 0o644); err != nil {
		t.Fatal(err)
	}
	if f := readRailFile(root, "pic.svg"); f.Image == nil {
		t.Fatalf("svg image did not decode: %q", f.Err)
	}

	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("note.md", "# 标题\n\n正文\n")
	f := readRailFile(root, "note.md")
	if f.Err != "" || f.Editor == nil || f.Preview == nil || f.Mode != RailFilePreview {
		t.Fatalf("markdown state = %+v", f)
	}
	if !f.Editor.SoftWrap || !f.Editor.NoFolding || !f.Editor.ReadOnly {
		t.Fatalf("markdown editor flags = %+v", f.Editor)
	}

	write("many.go", strings.Repeat("a\n", 120))
	if f := readRailFile(root, "many.go"); f.Editor == nil || f.Editor.GutterDigits != 3 {
		t.Fatalf("gutter digits = %+v", f.Editor)
	}
}

// TestRailReadRailFileUnreadable 验证读盘权限失败时把错误留在 Err 里。
// root 用户不受文件权限限制，跳过；Windows 没有 os.Geteuid 与 POSIX 文件权限。
func TestRailReadRailFileUnreadable(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows 没有 POSIX 文件权限")
	}
	if os.Geteuid() == 0 {
		t.Skip("root reads any file")
	}
	root := t.TempDir()
	path := filepath.Join(root, "secret.txt")
	if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(path, 0o600) })
	if f := readRailFile(root, "secret.txt"); f.Err == "" {
		t.Fatal("unreadable file opened without an error")
	}
}

// TestRailRevealRailCrumb 验证面包屑展开到点中的那一层，空根与空段
// 直接返回。
func TestRailRevealRailCrumb(t *testing.T) {
	a := zzMoreRailApp(t)
	a.WorkspaceRoot = ""
	a.RevealRailCrumb([]string{"root", "a"})
	if len(a.ExplorerExpanded) != 0 {
		t.Fatalf("empty root expanded %v", a.ExplorerExpanded)
	}

	a = zzMoreRailApp(t)
	root := a.WorkspaceRoot
	a.ExplorerExpanded = nil
	a.RevealRailCrumb(nil)
	if a.ExplorerExpanded != nil {
		t.Fatal("empty parts touched the expanded map")
	}

	a.RevealRailCrumb([]string{filepath.Base(root), "a", "b"})
	for _, want := range []string{
		filepath.Join(root, "a"),
		filepath.Join(root, "a", "b"),
	} {
		if !a.ExplorerExpanded[want] {
			t.Fatalf("%s not expanded: %v", want, a.ExplorerExpanded)
		}
	}
}

// TestRailExpandTreeTo 验证空根、工作区外与顶层文件都不展开，内部
// 目录逐层展开。
func TestRailExpandTreeTo(t *testing.T) {
	a := zzMoreRailApp(t)
	a.WorkspaceRoot = ""
	a.expandTreeTo("/tmp/x/y.go")
	if len(a.ExplorerExpanded) != 0 {
		t.Fatalf("empty root expanded %v", a.ExplorerExpanded)
	}

	a = zzMoreRailApp(t)
	root := a.WorkspaceRoot
	a.expandTreeTo(filepath.Join(filepath.Dir(root), "outside", "y.go"))
	if len(a.ExplorerExpanded) != 0 {
		t.Fatalf("outside path expanded %v", a.ExplorerExpanded)
	}

	a.ExplorerExpanded = nil
	a.expandTreeTo(filepath.Join(root, "top.go"))
	if a.ExplorerExpanded == nil {
		t.Fatal("top-level file should leave an empty map, not nil")
	}
	if len(a.ExplorerExpanded) != 0 {
		t.Fatalf("top-level file expanded %v", a.ExplorerExpanded)
	}

	a.expandTreeTo(filepath.Join(root, "a", "b", "deep.go"))
	for _, want := range []string{filepath.Join(root, "a"), filepath.Join(root, "a", "b")} {
		if !a.ExplorerExpanded[want] {
			t.Fatalf("%s not expanded: %v", want, a.ExplorerExpanded)
		}
	}
}

// TestRailReadRailLines 验证越界夹取、空文件与倒置范围的报错。
func TestRailReadRailLines(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "f.txt")
	if err := os.WriteFile(path, []byte("one\ntwo\nthree\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	lines, err := readRailLines(path, -2, 99)
	if err != nil || len(lines) != 4 {
		t.Fatalf("clamped lines = %q err=%v", lines, err)
	}
	if _, err := readRailLines(path, 3, 1); err == nil {
		t.Fatal("reversed range did not fail")
	}
	if _, err := readRailLines(filepath.Join(dir, "nope.txt"), 1, 2); err == nil {
		t.Fatal("missing file did not fail")
	}
}

// TestRailAttachmentKind 验证卡片种类按扩展名判断（大小写不敏感），
// 图片缩略图对坏数据返回 nil、对真实 PNG 返回位图。
func TestRailAttachmentKind(t *testing.T) {
	cases := []struct {
		path string
		want AttachmentKind
	}{
		{"a.PNG", AttachImage},
		{"a.go", AttachText},
		{"a.MD", AttachText},
		{"a.bin", attachFile},
	}
	for _, c := range cases {
		if got := kindForAttachment(c.path); got != c.want {
			t.Errorf("kindForAttachment(%q) = %v, want %v", c.path, got, c.want)
		}
	}
	if got := decodeAttachmentThumb([]byte("nope")); got != nil {
		t.Fatalf("bad thumb decoded to %T", got)
	}
	if got := decodeAttachmentThumb(zzMoreRailPNG(t)); got == nil {
		t.Fatal("valid thumb did not decode")
	}
}

// TestRailAppendAttachedSnippets 验证片段按文件名与行号围成代码块拼进
// 正文，没有片段时原样返回。
func TestRailAppendAttachedSnippets(t *testing.T) {
	text := "看一下"
	atts := []Attachment{
		{Name: "a.go", LineFrom: 3, LineTo: 4, Snippet: "x := 1\ny := 2\n"},
		{Name: "b.md", LineFrom: 1, LineTo: 1, Snippet: "# t"},
		{Name: "plain.txt", Kind: AttachText},
	}
	got := appendAttachedSnippets(text, atts)
	for _, want := range []string{
		"看一下",
		"`a.go` 第 3–4 行：",
		"```go\nx := 1\ny := 2\n```",
		"```md\n# t\n```",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("snippet text missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "plain.txt") {
		t.Fatalf("attachment without snippet leaked into the text:\n%s", got)
	}
	if got := appendAttachedSnippets("原文", nil); got != "原文" {
		t.Fatalf("no snippets changed the text to %q", got)
	}

	// 全是片段时不再补「附件：」那行。
	if got := attachmentMessage(atts); got != "（附件：plain.txt）" {
		t.Fatalf("attachmentMessage = %q", got)
	}
	if got := attachmentMessage([]Attachment{{Name: "a.go", Snippet: "x"}}); got != "" {
		t.Fatalf("all-snippet message = %q", got)
	}
}

// TestRailRailOpenersCacheHit 验证同一扩展名直接命中缓存，不再发起
// 系统查询（缓存里那份 Loading 也原样返回）。
func TestRailRailOpenersCacheHit(t *testing.T) {
	a := zzMoreRailApp(t)
	want := &RailOpeners{Items: []RailOpener{{Name: "ZZ", Path: "/zz.app", Default: true}}}
	a.RailOpenCache[".go"] = want

	if got := a.RailOpenersFor("/tmp/x.GO"); got != want {
		t.Fatalf("cache hit returned %+v, want the cached entry", got)
	}
	loading := &RailOpeners{Loading: true}
	a.RailOpenCache[""] = loading
	if got := a.RailOpenersFor("/tmp/noext"); got != loading {
		t.Fatalf("empty extension cache hit returned %+v", got)
	}
}

// TestRailRailOpenerIcon 验证空数据给零值，坏图解码失败后写进缓存并
// 记下原因，下一次不再重试。
func TestRailRailOpenerIcon(t *testing.T) {
	a := zzMoreRailApp(t)
	if got := a.RailOpenerIcon("/zz.app", nil); got.Picture != nil || got.Menu != nil || got.Err != nil {
		t.Fatalf("empty data = %+v, want zero", got)
	}
	bad := []byte("not a png")
	got := a.RailOpenerIcon("/bad.app", bad)
	if got.Err == nil {
		t.Fatal("bad icon decoded without an error")
	}
	if _, cached := a.RailIconCache["/bad.app"]; !cached {
		t.Fatal("failed decode was not cached")
	}
	again := a.RailOpenerIcon("/bad.app", bad)
	if again.Err == nil || again.Picture != nil {
		t.Fatalf("cached failure = %+v", again)
	}
	if a.Fault != "" {
		t.Fatalf("icon decode recorded a fault: %q", a.Fault)
	}
}

// TestRailReloadRailFiles 验证重读只碰命中的文件：内容没变保留原
// 编辑器，内容变了换新编辑器并保留预览/源码选择，路径不对的标签跳过。
func TestRailReloadRailFiles(t *testing.T) {
	a := zzMoreRailApp(t)
	root := a.WorkspaceRoot
	dir := filepath.Join(root, "pkg")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "note.md")
	if err := os.WriteFile(path, []byte("# 旧\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	unchanged := readRailFile(root, path)
	changed := readRailFile(root, path)
	changed.Mode = RailFileSource
	a.RailTabs = []RailTab{
		{Kind: RailTabFiles, File: unchanged},
		{Kind: RailTabFiles, File: changed},
		{Kind: RailTabFiles, File: nil},
		{Kind: RailTabFiles, File: &RailFile{}},
	}

	// 没有目录命中时全部跳过。
	a.ReloadRailFiles(filepath.Join(root, "elsewhere"))
	if a.RailTabs[0].File != unchanged || a.RailTabs[1].File != changed {
		t.Fatal("unrelated change replaced files")
	}

	// 内容没变：保留同一份编辑器状态。
	a.ReloadRailFiles(dir)
	if a.RailTabs[0].File != unchanged || a.RailTabs[1].File != changed {
		t.Fatal("unchanged files were rebuilt")
	}

	// 内容变了：换新状态并保留用户选的源码模式。
	if err := os.WriteFile(path, []byte("# 新\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.ReloadRailFiles(path)
	fresh := a.RailTabs[0].File
	if fresh == unchanged || !strings.Contains(fresh.Text, "新") {
		t.Fatalf("file not reloaded: %+v", fresh)
	}
	if a.RailTabs[1].File == changed {
		t.Fatal("second tab kept stale content")
	}
	if a.RailTabs[1].File.Mode != RailFileSource {
		t.Fatalf("mode = %d, want source", a.RailTabs[1].File.Mode)
	}
	if a.RailTabs[2].File != nil || a.RailTabs[3].File.Path != "" {
		t.Fatal("empty tabs changed")
	}

	// 全部重读也一样：删除文件后原因换成新的。
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	a.ReloadRailFiles("")
	if a.RailTabs[0].File.Err == "" {
		t.Fatalf("deleted file kept stale state: %+v", a.RailTabs[0].File)
	}
}

// TestRailApplyExplorerHintsNonHint 验证非 hint 事件被跳过，命中目录
// 时已打开文件被重读。
func TestRailApplyExplorerHintsNonHint(t *testing.T) {
	a := zzMoreRailApp(t)
	root := a.WorkspaceRoot
	path := filepath.Join(root, "note.txt")
	if err := os.WriteFile(path, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.RailTabs = []RailTab{{Kind: RailTabFiles, File: readRailFile(root, path)}}
	before := a.RailTabs[0].File

	a.ApplyExplorerHints(root, []mygo.FileEvent{{Op: mygo.FileWrite, Path: "note.txt"}})
	if a.RailTabs[0].File != before {
		t.Fatal("write event should not invalidate anything")
	}

	if err := os.WriteFile(path, []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.ApplyExplorerHints(root, []mygo.FileEvent{{Op: mygo.FileHint, Path: "."}})
	if got := a.RailTabs[0].File.Text; got != "new" {
		t.Fatalf("root hint reloaded to %q", got)
	}
}

// TestRailLoadExplorerDir 验证目录读取失败留下原因，超过上限时截断并
// 记下多余条目数，缓存命中后不再读盘。
func TestRailLoadExplorerDir(t *testing.T) {
	a := zzMoreRailApp(t)
	if got := a.LoadExplorerDir(filepath.Join(t.TempDir(), "missing")); got.Err == "" {
		t.Fatal("missing directory reported no error")
	}

	dir := t.TempDir()
	for i := 0; i < explorerDirLimit+3; i++ {
		name := fmt.Sprintf("f%04d.txt", i)
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got := a.LoadExplorerDir(dir)
	if got.Err != "" || len(got.Entries) != explorerDirLimit || got.More != 3 {
		t.Fatalf("truncated listing: entries=%d more=%d err=%q", len(got.Entries), got.More, got.Err)
	}

	// 缓存命中：删除目录后仍返回上一次的结果。
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if cached := a.LoadExplorerDir(dir); cached.Err != "" || len(cached.Entries) != explorerDirLimit {
		t.Fatalf("cache miss after remove: %+v", cached)
	}
}
