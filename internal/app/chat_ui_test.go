package app_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"jagent/internal/app"

	"github.com/egoist/mygo/ui"
)

// TestChatWorkSegments 验证正文夹在工作过程中间时被抽到容器外，并且它前后
// 各成一段折叠摘要：一个回合里可以出现多条摘要行。
func TestChatWorkSegments(t *testing.T) {
	a, tt := newTester(t)
	a.Chat.Add(chatUser, "重做一下", chatDone)
	m := a.Chat.Add(chatAssistant, "", chatDone)
	m.Parts = []ChatPart{
		{Kind: partTool, Round: 0, Tool: &ToolCall{
			ID: "c1", Name: "bash", Arguments: `{"command":"ls","description":"列出目录"}`,
			Result: "(exit 0)", Status: toolDone, StreamIndex: 0,
		}},
		{Kind: partText, Round: 0, Text: "我先把这次重做拆成四路调研。"},
		{Kind: partTool, Round: 0, Tool: &ToolCall{
			ID: "c2", Name: "read_file", Arguments: `{"path":"a.go"}`,
			Result: "package a", Status: toolDone, StreamIndex: 1,
		}},
		{Kind: partText, Round: 0, Text: "调研完开始重写。"},
	}
	m.Aggregate()
	tt.Frame()

	// 两段工作过程各自一条摘要行；两段正文都在容器外。
	if !tt.HasText("已执行 1 个命令") {
		t.Fatalf("first segment summary missing: %q", tt.Texts())
	}
	if !tt.HasText("已查阅 1 项") {
		t.Fatalf("second segment summary missing: %q", tt.Texts())
	}
	if !tt.HasText("我先把这次重做拆成四路调研。") {
		t.Fatalf("middle text missing: %q", tt.Texts())
	}
	if !tt.HasText("调研完开始重写。") {
		t.Fatalf("final text missing: %q", tt.Texts())
	}
	// 折叠态不该显示工具细节。
	if tt.HasText("列出目录") {
		t.Fatalf("collapsed segment shows tool detail: %q", tt.Texts())
	}
}

// TestActivityPill 验证三颗状态胶囊按会话累计：命令结束后不消失，计数跨回合
// 相加，点开后列出各项，并且单条命令的停止走 StopToolCall。
func TestActivityPill(t *testing.T) {
	a, tt := newTester(t)
	tt.Frame()
	if _, ok := tt.Access("活跃工作"); ok {
		t.Fatalf("pill shows with no activity: %q", tt.Texts())
	}
	if _, ok := tt.Access("文件变更"); ok {
		t.Fatalf("files pill shows with no activity: %q", tt.Texts())
	}

	a.Chat.Add(chatUser, "跑个测试", chatDone)
	m := a.Chat.Add(chatAssistant, "", chatStreaming)
	m.Parts = []ChatPart{
		{Kind: partTool, Round: 0, Tool: &ToolCall{
			ID: "c1", Name: "bash", Arguments: `{"command":"go test ./...","description":"跑全部测试"}`,
			Status: toolRunning, StreamIndex: 0,
		}},
		{Kind: partTool, Round: 0, Tool: &ToolCall{
			ID: "c2", Name: "write_file", Arguments: `{"path":"notes.md"}`,
			Status: toolDone, StreamIndex: 1,
			DiffOld: "一\n", DiffNew: "一\n二\n",
		}},
	}
	m.Aggregate()
	a.StreamMsg = m
	tt.Frame()

	if _, ok := tt.Access("活跃工作"); !ok {
		t.Fatalf("live pill missing: %+v", tt.AccessAll())
	}
	if _, ok := tt.Access("文件变更"); !ok {
		t.Fatalf("files pill missing: %+v", tt.AccessAll())
	}
	act := a.CurrentActivity()
	if act.Commands != 1 || act.RunningCommands != 1 || act.Files != 1 {
		t.Fatalf("activity counts wrong: %+v", act)
	}
	if act.FilesAdded != 1 || act.FilesRemoved != 0 {
		t.Fatalf("file diff totals wrong: +%d -%d", act.FilesAdded, act.FilesRemoved)
	}

	click(t, tt, "活跃工作")
	tt.Frame()
	if !tt.HasText("跑全部测试") {
		t.Fatalf("live panel items missing: %q", tt.Texts())
	}
	if !tt.HasText("停止") {
		t.Fatalf("running item has no stop: %q", tt.Texts())
	}
	// 文件属于另一颗胶囊的面板：活跃颗只列命令与子代理。
	if tt.HasText("notes.md") {
		t.Fatalf("live panel leaked a file row: %q", tt.Texts())
	}

	// 停止走到 ToolCancels 里登记的那条取消函数。
	stopped := false
	a.ToolCancels[app.ToolApprovalKey(m.Key, 0, 0)] = func() { stopped = true }
	click(t, tt, "停止")
	tt.Frame()
	if !stopped {
		t.Fatal("stop did not cancel the running command")
	}

	// 命令结束后胶囊常驻，计数不变。
	m.Parts[0].Tool.Status = toolDone
	m.Status = chatDone
	a.StreamMsg = nil
	tt.Frame()
	if _, ok := tt.Access("活跃工作"); !ok {
		t.Fatalf("pill disappeared after the command finished: %+v", tt.AccessAll())
	}
	act = a.CurrentActivity()
	if act.Commands != 1 || act.RunningCommands != 0 || act.Files != 1 {
		t.Fatalf("activity counts after finish: %+v", act)
	}

	// 再来一个回合，累计到两条命令。
	a.Chat.Add(chatUser, "再跑一次", chatDone)
	m2 := a.Chat.Add(chatAssistant, "", chatDone)
	m2.Parts = []ChatPart{{Kind: partTool, Round: 0, Tool: &ToolCall{
		ID: "c3", Name: "bash", Arguments: `{"command":"go vet ./..."}`,
		Status: toolDone, StreamIndex: 0,
	}}}
	m2.Aggregate()
	tt.Frame()
	act = a.CurrentActivity()
	if act.Commands != 2 || act.Files != 1 {
		t.Fatalf("activity did not accumulate across turns: %+v", act)
	}
}

// TestRevealFileFromChat 验证点对话里的文件路径会展开右栏、停在那个文件上，
// 写入类调用显示差异，读取类调用显示正文，树展开到目标目录。
func TestRevealFileFromChat(t *testing.T) {
	a, tt := newTester(t)
	dir := filepath.Join(a.WorkspaceRoot, "internal", "deep")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "note.md")
	writeTestFile(t, dir, "note.md", "# 新标题\n\n正文。\n")

	a.Chat.Add(chatUser, "改一下", chatDone)
	m := a.Chat.Add(chatAssistant, "", chatDone)
	m.Parts = []ChatPart{{Kind: partTool, Round: 0, Tool: &ToolCall{
		ID: "c1", Name: "edit_file", Arguments: `{"path":"internal/deep/note.md"}`,
		Result: "已编辑", Status: toolDone, StreamIndex: 0,
		DiffOld: "# 旧标题\n", DiffNew: "# 新标题\n\n正文。\n",
	}}}
	m.Aggregate()
	tt.Frame()

	// 折叠态只有摘要行；展开这一段才能看到可点的路径。
	click(t, tt, "已修改 1 个文件")
	tt.Frame()
	click(t, tt, "internal/deep/note.md")
	tt.Frame()

	if !a.ExplorerOpen {
		t.Fatal("right rail did not open")
	}
	tab := a.ActiveRailTab()
	if tab == nil || tab.Kind != app.RailTabFiles || tab.File == nil {
		t.Fatalf("file tab not active: %+v", tab)
	}
	if tab.File.Mode != app.RailFileDiff || tab.File.Diff == nil {
		t.Fatalf("write should open as a diff: %+v", tab.File)
	}
	// 树要展开到 internal/deep，否则选中行根本不在可见范围里。
	if !a.ExplorerExpanded[filepath.Join(a.WorkspaceRoot, "internal")] ||
		!a.ExplorerExpanded[dir] {
		t.Fatalf("tree not expanded to the file: %+v", a.ExplorerExpanded)
	}

	// 右栏展开后对话列被挤窄，摘要行可能滚出视口；这一步直接调入口验证
	// 「没有差异就打开正文」，不依赖点击命中。
	a.OpenRailFileAt("internal/deep/note.md", "", "")
	tt.Frame()
	if got := a.ActiveRailTab().File; got.Mode == app.RailFileDiff || got.Diff != nil {
		t.Fatalf("read should open the file itself, not a diff: %+v", got)
	}
	if !strings.Contains(a.ActiveRailTab().File.Text, "新标题") {
		t.Fatalf("file content not loaded: %q", a.ActiveRailTab().File.Text)
	}
	_ = path
}

// TestRevealFileOutsideWorkspace 验证工作区外的路径只开内容，不碰文件树。
func TestRevealFileOutsideWorkspace(t *testing.T) {
	a, tt := newTester(t)
	outside := t.TempDir()
	writeTestFile(t, outside, "far.txt", "远处的内容\n")

	tt.Frame()
	a.OpenRailFileAt(filepath.Join(outside, "far.txt"), "", "")
	tt.Frame()
	tab := a.ActiveRailTab()
	if tab == nil || tab.File == nil {
		t.Fatalf("outside file not opened: %+v", tab)
	}
	if tab.File.Err != "" {
		t.Fatalf("outside file error: %q", tab.File.Err)
	}
	if !strings.Contains(tab.File.Text, "远处的内容") {
		t.Fatalf("outside file text: %q", tab.File.Text)
	}
	// 树只展开工作区内的路径；外面这条不该出现在 ExplorerExpanded 里。
	for p := range a.ExplorerExpanded {
		if strings.HasPrefix(p, outside) {
			t.Fatalf("outside path entered the tree: %q", p)
		}
	}
	_ = ui.Context{}
}

// TestActivityPillCenteredAboveComposer 验证胶囊居中于输入卡、紧贴在它上方，
// 而不是贴在窗口或左缘。
func TestActivityPillCenteredAboveComposer(t *testing.T) {
	a, tt := newTester(t)
	a.Chat.Add(chatUser, "跑测试", chatDone)
	m := a.Chat.Add(chatAssistant, "", chatStreaming)
	m.Parts = []ChatPart{{Kind: partTool, Round: 0, Tool: &ToolCall{
		ID: "c1", Name: "bash", Arguments: `{"command":"go test ./...","description":"跑全部测试"}`,
		Status: toolRunning, StreamIndex: 0,
	}}}
	m.Aggregate()
	a.StreamMsg = m
	tt.Frame()

	pill, ok := tt.Access("活跃工作")
	if !ok {
		t.Fatalf("pill not found: %+v", tt.AccessAll())
	}
	card, ok := tt.Access("消息输入")
	if !ok {
		t.Fatalf("composer not found: %+v", tt.AccessAll())
	}
	// 水平：胶囊中心与输入卡中心重合（允许 2 DIP 的取整误差）。
	pillMid := pill.Bounds.X + pill.Bounds.W/2
	cardMid := card.Bounds.X + card.Bounds.W/2
	if d := pillMid - cardMid; d > 2 || d < -2 {
		t.Fatalf("pill is not centered over the composer: pill mid %.1f, card mid %.1f", pillMid, cardMid)
	}
	// 宽度：胶囊按内容收缩，不能铺满对话列。
	if pill.Bounds.W > card.Bounds.W/2 {
		t.Fatalf("pill fills the column: pill %.1f, card %.1f", pill.Bounds.W, card.Bounds.W)
	}
	// 垂直：胶囊在输入卡上方，且间隙很小（贴住）。
	if pill.Bounds.Y+pill.Bounds.H > card.Bounds.Y {
		t.Fatalf("pill overlaps the composer: pill bottom %.1f, card top %.1f",
			pill.Bounds.Y+pill.Bounds.H, card.Bounds.Y)
	}
	// 垂直：胶囊在输入卡上方。「消息输入」可访问的是卡片里的编辑器，卡片
	// 自身还有 14 的上内边距，所以到编辑器的间隙 = 14 + 6 的行距 + 1 的取整。
	if gap := card.Bounds.Y - (pill.Bounds.Y + pill.Bounds.H); gap > 22 {
		t.Fatalf("pill is %.1f DIP above the composer, want it snug", gap)
	}
}

// TestActivityPanelDismiss 验证三颗胶囊共用面板状态：点开一颗后点面板外面
// 会关掉，再点另一颗会换过去。
func TestActivityPanelDismiss(t *testing.T) {
	a, tt := newTester(t)
	a.Chat.Add(chatUser, "跑", chatDone)
	m := a.Chat.Add(chatAssistant, "", chatDone)
	m.Parts = []ChatPart{
		{Kind: partTool, Round: 0, Tool: &ToolCall{
			ID: "c1", Name: "bash", Arguments: `{"command":"go test ./..."}`, Status: toolDone, StreamIndex: 0,
		}},
		{Kind: partTool, Round: 0, Tool: &ToolCall{
			ID: "c2", Name: "write_file", Arguments: `{"path":"notes.md"}`,
			Status: toolDone, StreamIndex: 1, DiffOld: "", DiffNew: "新文件\n",
		}},
	}
	tt.Frame()

	click(t, tt, "活跃工作")
	tt.Frame()
	if a.ActivityOpen != app.ActivityPaneLive {
		t.Fatalf("live panel did not open: %v", a.ActivityOpen)
	}
	// 点另一颗：面板换成文件，而不是两颗同时开着。
	click(t, tt, "文件变更")
	tt.Frame()
	if a.ActivityOpen != app.ActivityPaneFiles {
		t.Fatalf("switching pills left %v", a.ActivityOpen)
	}
	if err := tt.Click("消息输入"); err != nil {
		t.Fatalf("click: %v", err)
	}
	tt.Frame()
	if a.ActivityOpen != app.ActivityPaneNone {
		t.Fatalf("panel stayed open after an outside click: %v", a.ActivityOpen)
	}
}

// TestChatStreamRateLine 验证消息底部的生成速率行：流式中显示 tok/s 与
// 「生成中」，结束后显示这一轮的输出 token 数。
func TestChatStreamRateLine(t *testing.T) {
	a, tt := newTester(t)
	a.Chat.Add(chatUser, "写一段", chatDone)
	m := a.Chat.Add(chatAssistant, "", chatStreaming)
	m.AddStreamText("你好世界")
	m.StreamStartedAt = a.Now.Add(-2 * 1e9)
	tt.Frame()
	if !tt.HasText("生成中") {
		t.Fatalf("流式中应有速率行：%q", tt.Texts())
	}

	m.Status = chatDone
	m.MarkStreamEnd()
	m.Usage.OutputTokens = 40
	tt.Frame()
	if tt.HasText("生成中") {
		t.Fatalf("结束后不应再显示生成中：%q", tt.Texts())
	}
	if !tt.HasText("40 tok") {
		t.Fatalf("结束后应显示输出 token 数：%q", tt.Texts())
	}
}
