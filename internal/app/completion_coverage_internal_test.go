package app

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui/richtext"
)

// zzMoreCmdApp 构造一个只带编辑器与内存会话的最小应用，供补全逻辑直接调用。
func zzMoreCmdApp(text string) *App {
	a := &App{
		Doc:     richtext.NewDocument(richtext.NewText(text)),
		Chat:    NewConversation(),
		Agents:  nil,
		Files:   nil,
		Skills:  nil,
		Predict: nil,
	}
	return a
}

// TestScanCompletionClearsOnSelection 检查有选区时清掉已打开的列表，
// 以及光标前的词元按首个字符决定列表类型。
func TestScanCompletionClearsOnSelection(t *testing.T) {
	a := zzMoreCmdApp("/hel")
	a.Completion = Completion{Kind: TriggerCommand, Open: true, query: "hel"}
	a.Doc.SetSelection(0, 4)
	a.ScanCompletion()
	if a.Completion.Kind != TriggerNone || a.Completion.Open {
		t.Fatalf("selection kept the list: %+v", a.Completion)
	}

	a = zzMoreCmdApp("@main")
	a.ScanCompletion()
	if a.Completion.Kind != TriggerFile || !a.Completion.Open || a.Completion.query != "main" {
		t.Fatalf("file trigger %+v", a.Completion)
	}
	if a.Completion.start != 0 || a.Completion.end != 5 {
		t.Fatalf("file span %d-%d", a.Completion.start, a.Completion.end)
	}

	// 普通词元不打开任何列表。
	a = zzMoreCmdApp("hello")
	a.Completion = Completion{Kind: TriggerCommand, Open: true}
	a.ScanCompletion()
	if a.Completion.Kind != TriggerNone || a.Completion.Open {
		t.Fatalf("plain word kept the list: %+v", a.Completion)
	}

	// 光标在空格后，排在词首的符号不再算触发。
	a = zzMoreCmdApp("/model ")
	a.ScanCompletion()
	if a.Completion.Kind != TriggerModelArg {
		t.Fatalf("model arg kind %d", a.Completion.Kind)
	}
}

// TestSetCompletionSuppression 检查抑制标记随触发词位置或类型改变而
// 解除，并沿用同一位置时保持关闭。
func TestSetCompletionSuppression(t *testing.T) {
	a := zzMoreCmdApp("")
	a.setCompletion(TriggerCommand, 0, 1, "")
	a.DismissCompletion()
	if !a.Completion.suppressed || a.Completion.suppressAt != 0 {
		t.Fatalf("dismiss did not suppress: %+v", a.Completion)
	}
	a.setCompletion(TriggerCommand, 0, 1, "")
	if !a.Completion.suppressed || a.Completion.Open {
		t.Fatalf("same trigger reopened: %+v", a.Completion)
	}
	// 同一触发起点只改变查询：抑制保持（用户在继续输入同一个词）。
	a.setCompletion(TriggerCommand, 0, 2, "h")
	if !a.Completion.suppressed || a.Completion.Open {
		t.Fatalf("same start kept suppressed: %+v", a.Completion)
	}
	// 触发起点变了才解除抑制并重新打开。
	a.setCompletion(TriggerCommand, 3, 5, "h")
	if a.Completion.suppressed || !a.Completion.Open {
		t.Fatalf("new trigger start stayed suppressed: %+v", a.Completion)
	}
	a.CloseCompletionForMenu()
	if !a.Completion.suppressed || a.Completion.Open {
		t.Fatalf("menu did not hide the list: %+v", a.Completion)
	}
	a.setCompletion(TriggerSkill, 0, 2, "h")
	if a.Completion.suppressed || !a.Completion.Open {
		t.Fatalf("changed kind stayed suppressed: %+v", a.Completion)
	}
}

// TestClampCompletionIndex 检查空的候选把高亮归零，越界的两端各自
// 收回到首行与末行。
func TestClampCompletionIndex(t *testing.T) {
	a := zzMoreCmdApp("")
	a.Completion = Completion{Kind: TriggerCommand, query: "zzzz"}
	a.Completion.Index = 3
	a.clampCompletionIndex()
	if a.Completion.Index != 0 {
		t.Fatalf("empty list index %d", a.Completion.Index)
	}

	a.Completion = Completion{Kind: TriggerCommand}
	a.Completion.Index = -5
	a.clampCompletionIndex()
	if a.Completion.Index != 0 {
		t.Fatalf("negative index %d", a.Completion.Index)
	}

	n := len(a.CompletionItems())
	a.Completion.Index = n + 10
	a.clampCompletionIndex()
	if a.Completion.Index != n-1 {
		t.Fatalf("oversized index %d, want %d", a.Completion.Index, n-1)
	}
}

// TestCompletionItemsFiltering 检查各列表的查询过滤、空类别与限制。
func TestCompletionItemsFiltering(t *testing.T) {
	a := zzMoreCmdApp("")

	a.Completion = Completion{Kind: TriggerCommand, query: "plan"}
	items := a.CompletionItems()
	if len(items) != 1 || items[0].Title != "/plan" || items[0].Insert != "/plan" {
		t.Fatalf("command filter %+v", items)
	}

	a.Skills = []Skill{{Name: "mygo", Description: "框架"}, {Name: "other", Description: "别的"}}
	a.Completion = Completion{Kind: TriggerSkill, query: "myg"}
	items = a.CompletionItems()
	if len(items) != 1 || items[0].Insert != "$mygo" || items[0].Tag != "Skill" || items[0].Category != "技能" {
		t.Fatalf("skill filter %+v", items)
	}

	a.Completion = Completion{Kind: TriggerThinkingArg, query: "zzz"}
	if items := a.CompletionItems(); len(items) != 0 {
		t.Fatalf("thinking filter %+v", items)
	}

	// 没有配置提供商时，Models() 返回内置示例模型，候选里就是这三条。
	a.Completion = Completion{Kind: TriggerModelArg}
	if items := a.CompletionItems(); len(items) != len(ModelList) {
		t.Fatalf("demo models = %+v", items)
	}
	// 配置了提供商后按配置列出，示例模型不再出现。
	a.Providers = []ProviderConfig{{
		Name: "P", ID: "p",
		Models: []ModelConfig{{Name: "Real", ID: "r"}},
	}}
	a.Completion = Completion{Kind: TriggerModelArg}
	if items := a.CompletionItems(); len(items) != 1 || items[0].Title != "Real" {
		t.Fatalf("configured models = %+v", items)
	}
	a.Providers = nil

	a.Completion = Completion{Kind: TriggerAgentArg, query: "ex"}
	if items := a.CompletionItems(); len(items) != 0 {
		t.Fatalf("agent filter without defs %+v", items)
	}
	a.Agents = []Agent{
		{Name: "explore", Description: "只读调研", Type: "explore", Builtin: true},
		{Name: "general", Description: "通用", Type: "general", Builtin: true},
	}
	items = a.CompletionItems()
	if len(items) != 1 || items[0].Title != "explore" || items[0].Insert != "/agent explore" || items[0].Category != "子代理" {
		t.Fatalf("agent arg filter %+v", items)
	}
	a.Completion = Completion{Kind: TriggerAgentArg, query: "zzz"}
	if items := a.CompletionItems(); len(items) != 0 {
		t.Fatalf("agent miss filter %+v", items)
	}

	// 未知类型没有候选。
	a.Completion = Completion{Kind: TriggerNone}
	if items := a.CompletionItems(); items != nil {
		t.Fatalf("none kind items %+v", items)
	}
}

// TestCompletionFileTrigger 检查 @ 列表在没有路径分隔符时先列子代理，
// 有分隔符时只列文件，并限制 50 条。
func TestCompletionFileTrigger(t *testing.T) {
	a := zzMoreCmdApp("")
	a.Agents = []Agent{{Name: "explore", Description: "只读", Type: "explore", Builtin: true}}
	a.Files = []string{"main.go", "internal/app/x.go"}

	a.Completion = Completion{Kind: TriggerFile}
	items := a.CompletionItems()
	if len(items) != 3 {
		t.Fatalf("mixed list %+v", items)
	}
	if items[0].Title != "explore" || items[0].Insert != "@explore" || items[0].Tag != "Agent" {
		t.Fatalf("agent not first: %+v", items[0])
	}
	if items[1].Title != "internal/app/x.go" || items[1].Tag != "file" || items[1].Insert != "@internal/app/x.go" {
		t.Fatalf("file order %+v", items)
	}

	a.Completion = Completion{Kind: TriggerFile, query: "internal/"}
	items = a.CompletionItems()
	if len(items) != 1 || items[0].Title != "internal/app/x.go" {
		t.Fatalf("slash query %+v", items)
	}

	// 51 个文件只返回前 50 个。
	files := make([]string, 0, 51)
	for i := 0; i < 51; i++ {
		files = append(files, "f"+string(rune('a'+i%26))+string(rune('a'+i/26))+".go")
	}
	a.Files = files
	a.Completion = Completion{Kind: TriggerFile}
	if items := a.CompletionItems(); len(items) != completionLimit {
		t.Fatalf("capped list %d", len(items))
	}
}

// TestFileItemsRanking 检查文件名开头优先、其次路径开头，其余按长度
// 与字典序排列。
func TestFileItemsRanking(t *testing.T) {
	a := zzMoreCmdApp("")

	a.Files = []string{"guide/docs.md", "docs2.md", "a/docs.md"}
	items := a.fileItems("docs")
	if len(items) != 3 {
		t.Fatalf("matches %+v", items)
	}
	// 文件名以 docs 开头的两条（rank 0）排在路径开头的那条（rank 1）之前。
	if items[0].Title != "docs2.md" || items[1].Title != "a/docs.md" || items[2].Title != "guide/docs.md" {
		t.Fatalf("rank order %+v", items)
	}

	// 「cc/a.go」路径以 c 开头（rank 1）排在只在中段命中的「c/bb.go」（rank 2）之前。
	a.Files = []string{"cc/a.go", "c/bb.go"}
	items = a.fileItems("c")
	if len(items) != 2 || items[0].Title != "cc/a.go" || items[1].Title != "c/bb.go" {
		t.Fatalf("rank order %+v", items)
	}
	// 同一档位内短路径在前。
	a.Files = []string{"cc/aa.go", "c/b.go"}
	items = a.fileItems("c")
	if len(items) != 2 || items[0].Title != "c/b.go" || items[1].Title != "cc/aa.go" {
		t.Fatalf("length order %+v", items)
	}

	// 命中但既不是文件名开头也不是路径开头，落在最后一档。
	a.Files = []string{"guide/docs.md"}
	items = a.fileItems("ocs")
	if len(items) != 1 || items[0].Title != "guide/docs.md" {
		t.Fatalf("contains match %+v", items)
	}

	// 空查询按路径字典序。
	a.Files = []string{"b.go", "a.go"}
	items = a.fileItems("")
	if len(items) != 2 || items[0].Title != "a.go" || items[1].Title != "b.go" {
		t.Fatalf("empty query order %+v", items)
	}
}

// TestMoveCompletion 检查上下移动回绕，空列表不动。
func TestMoveCompletion(t *testing.T) {
	a := zzMoreCmdApp("")
	a.Completion = Completion{Kind: TriggerCommand}
	a.Completion.Open = false
	n := len(a.CompletionItems())
	a.moveCompletion(-1)
	if a.Completion.Index != n-1 || !a.Completion.Open {
		t.Fatalf("up from first = %d open=%v", a.Completion.Index, a.Completion.Open)
	}
	a.moveCompletion(1)
	if a.Completion.Index != 0 {
		t.Fatalf("down wrapped to %d", a.Completion.Index)
	}

	a.Completion = Completion{Kind: TriggerCommand, query: "zzzz"}
	a.Completion.Index = 4
	a.moveCompletion(1)
	if a.Completion.Index != 4 {
		t.Fatalf("empty list moved to %d", a.Completion.Index)
	}
}

// TestChooseCompletionFallbacks 检查没有候选时关闭列表并报告未消费，
// 高亮越界时退回首项。
func TestChooseCompletionFallbacks(t *testing.T) {
	a := zzMoreCmdApp("/zz")
	a.Completion = Completion{Kind: TriggerCommand, query: "zzz"}
	if a.ChooseCompletion() {
		t.Fatal("empty list consumed Enter")
	}
	if a.Completion.Open || !a.Completion.suppressed {
		t.Fatalf("empty list state %+v", a.Completion)
	}

	a = zzMoreCmdApp("/cl")
	// 走真实扫描得到触发词区间，而不是手工构造没有 start/end 的 Completion。
	a.ScanCompletion()
	if !a.Completion.Open || a.Completion.Kind != TriggerCommand {
		t.Fatalf("scan state %+v", a.Completion)
	}
	a.Completion.Index = 99
	if !a.ChooseCompletion() {
		t.Fatal("completion refused")
	}
	if got := a.Doc.Text().PlainText(); got != "/clear " {
		t.Fatalf("draft %q", got)
	}
}

// TestThinkingDetail 检查四类档位说明，未知档位回落到最高强度。
func TestThinkingDetail(t *testing.T) {
	cases := map[string]string{
		"简单": "简单思考，响应更快",
		"低":  "简单思考，响应更快",
		"中度": "适中思考，平衡速度与质量",
		"中":  "适中思考，平衡速度与质量",
		"深度": "深入思考，适合复杂任务",
		"高":  "深入思考，适合复杂任务",
		"极高": "最高的推理强度",
	}
	for level, want := range cases {
		if got := ThinkingDetail(level); got != want {
			t.Errorf("ThinkingDetail(%q) = %q, want %q", level, got, want)
		}
	}
	if got := ThinkingDetail("未知"); got != "最高的推理强度" {
		t.Fatalf("unknown level detail %q", got)
	}
}

// TestCompletionTriggerIsSpaceSeparated 检查触发词的起点停在空白之后。
func TestCompletionTriggerIsSpaceSeparated(t *testing.T) {
	a := zzMoreCmdApp("看看 @ma")
	a.ScanCompletion()
	if a.Completion.Kind != TriggerFile || a.Completion.start != 3 || a.Completion.query != "ma" {
		t.Fatalf("completion %+v", a.Completion)
	}
	if strings.TrimSpace(a.Completion.query) != "ma" {
		t.Fatalf("query %q", a.Completion.query)
	}
}
