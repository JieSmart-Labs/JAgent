package app

// 这组测试覆盖 # 会话引用：补全列表、草稿里的引用提取、按标题查会话、会话
// 工具的输出与错误路径，以及整块删除引用。全部使用内存会话库，不访问网络。

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
)

// sessionMentionApp 建一个带两条会话的应用：当前会话与一条可引用的会话，
// 后者标题为「侧栏重构」，带两问两答。
func sessionMentionApp(t *testing.T) (*App, *ChatStore) {
	t.Helper()
	a := zzMoreChatApp(t)
	store := zzMoreChatStore(t)
	a.ChatStore = store

	other := NewConversation()
	other.Title = "侧栏重构"
	other.Workspace = a.WorkspaceRoot
	if err := store.CreateConversation(other); err != nil {
		t.Fatal(err)
	}
	user := other.Add(ChatUser, "侧栏胶囊怎么做", ChatDone)
	assistant := other.Add(ChatAssistant, "用一块磨砂胶囊在两条边之间滑", ChatDone)
	if err := store.AppendExchange(other, user, assistant); err != nil {
		t.Fatal(err)
	}

	a.Chat = NewConversation()
	a.Chat.Title = "当前会话"
	a.LoadProjects()
	return a, store
}

func TestScanCompletionSession(t *testing.T) {
	a, _ := sessionMentionApp(t)
	a.Doc = richtext.NewDocument(richtext.NewText("#侧"))
	a.Doc.SetSelection(2, 2)
	a.ScanCompletion()
	if a.Completion.Kind != TriggerSession {
		t.Fatalf("kind = %v, want TriggerSession", a.Completion.Kind)
	}
	items := a.CompletionItems()
	if len(items) != 1 || items[0].Title != "侧栏重构" {
		t.Fatalf("items = %+v", items)
	}
	if items[0].Insert != "#侧栏重构" || items[0].Tag != SessionTag {
		t.Fatalf("item = %+v", items[0])
	}

	// 选中后用带标记的文本替换触发词。
	if !a.ChooseCompletion() {
		t.Fatal("ChooseCompletion returned false")
	}
	if got := a.Doc.Text().PlainText(); got != "#侧栏重构 " {
		t.Fatalf("doc = %q", got)
	}
	var tags []string
	text := a.Doc.Text()
	for _, run := range text.Runs(0, text.Len()) {
		if run.Attributes.Tag != "" {
			tags = append(tags, run.Attributes.Tag)
		}
	}
	if len(tags) != 1 || tags[0] != SessionTag {
		t.Fatalf("tags = %v", tags)
	}
}

func TestReferableSessionsExcludesCurrent(t *testing.T) {
	a, store := sessionMentionApp(t)
	// 把当前会话也写进库，它不该出现在可引用列表里。
	if err := store.CreateConversation(a.Chat); err != nil {
		t.Fatal(err)
	}
	a.LoadProjects()
	for _, ref := range a.ReferableSessions() {
		if ref.ID == a.Chat.ID {
			t.Fatalf("current conversation %s is referable", ref.ID)
		}
	}
	if len(a.ReferableSessions()) != 1 {
		t.Fatalf("referable = %+v", a.ReferableSessions())
	}
}

func TestReferencedSessionsFromTaggedRuns(t *testing.T) {
	a, _ := sessionMentionApp(t)
	attrs := richtext.Attributes{Tag: SessionTag}
	text := richtext.NewText("参考 ").
		Append("#侧栏重构", attrs).
		Append(" 的胶囊", richtext.Attributes{})
	a.Doc = richtext.NewDocument(text)
	refs := a.ReferencedSessions()
	if len(refs) != 1 || refs[0].Title != "侧栏重构" {
		t.Fatalf("refs = %+v", refs)
	}
}

func TestReferencedSessionsFromPlainText(t *testing.T) {
	a, _ := sessionMentionApp(t)
	a.Doc = richtext.NewDocument(richtext.NewText("看看 #侧栏重构 吧"))
	refs := a.ReferencedSessions()
	if len(refs) != 1 || refs[0].Title != "侧栏重构" {
		t.Fatalf("refs = %+v", refs)
	}
	// 不存在的标题不产生引用。
	a.Doc = richtext.NewDocument(richtext.NewText("看看 #没有这条 吧"))
	if refs := a.ReferencedSessions(); len(refs) != 0 {
		t.Fatalf("refs = %+v, want none", refs)
	}
}

func TestSessionToolReadsTranscript(t *testing.T) {
	a, _ := sessionMentionApp(t)
	call := &ToolCall{Name: "session", Arguments: `{"title":"侧栏重构"}`}
	res := a.SessionTool(call)
	if res.IsError {
		t.Fatalf("error: %s", res.Text)
	}
	for _, want := range []string{"侧栏重构", "侧栏胶囊怎么做", "用一块磨砂胶囊在两条边之间滑"} {
		if !strings.Contains(res.Text, want) {
			t.Fatalf("transcript missing %q:\n%s", want, res.Text)
		}
	}
}

func TestSessionToolByID(t *testing.T) {
	a, _ := sessionMentionApp(t)
	refs := a.ReferableSessions()
	if len(refs) != 1 {
		t.Fatalf("refs = %+v", refs)
	}
	call := &ToolCall{Name: "session", Arguments: `{"id":"` + refs[0].ID + `"}`}
	if res := a.SessionTool(call); res.IsError {
		t.Fatalf("error: %s", res.Text)
	}
}

func TestSessionToolErrors(t *testing.T) {
	a, _ := sessionMentionApp(t)
	cases := []struct {
		name string
		args string
		want string
	}{
		{"no args", `{}`, "id 或 title"},
		{"unknown title", `{"title":"不存在"}`, "session_list"},
		{"empty args", `{"id":"  ","title":"  "}`, "id 或 title"},
	}
	for _, tc := range cases {
		res := a.SessionTool(&ToolCall{Name: "session", Arguments: tc.args})
		if !res.IsError || !strings.Contains(res.Text, tc.want) {
			t.Fatalf("%s: res = %+v, want error containing %q", tc.name, res, tc.want)
		}
	}
	// 存储没打开时报错，而不是 panic。
	bare := zzMoreChatApp(t)
	bare.Doc = richtext.NewDocument(richtext.NewText(""))
	if res := bare.SessionTool(&ToolCall{Arguments: `{"id":"x"}`}); !res.IsError {
		t.Fatal("want error without a store")
	}
}

func TestSessionListTool(t *testing.T) {
	a, _ := sessionMentionApp(t)
	res := a.SessionListTool(&ToolCall{})
	if res.IsError || !strings.Contains(res.Text, "侧栏重构") || !strings.Contains(res.Text, "id=") {
		t.Fatalf("res = %+v", res)
	}
	// 没有可引用会话时给出明确回答。
	empty := zzMoreChatApp(t)
	empty.Doc = richtext.NewDocument(richtext.NewText(""))
	if res := empty.SessionListTool(&ToolCall{}); !strings.Contains(res.Text, "没有别的会话") {
		t.Fatalf("res = %+v", res.Text)
	}
}

func TestDeleteChipAtCaret(t *testing.T) {
	a, _ := sessionMentionApp(t)
	a.Doc = richtext.NewDocument(richtext.NewText("看看 @main.go 与 #侧栏重构 吧"))
	// 光标紧跟在 @main.go 之后：退格整块删掉。
	at := len([]rune("看看 @main.go"))
	a.Doc.SetSelection(at, at)
	if !a.OnEditorKey(ui.KeyBackspace, 0) {
		t.Fatal("backspace at chip end not consumed")
	}
	if got := a.Doc.Text().PlainText(); got != "看看  与 #侧栏重构 吧" {
		t.Fatalf("after backspace doc = %q", got)
	}
	// 光标紧贴在 #侧栏重构 之前：Delete 整块删掉。
	start := len([]rune("看看  与 "))
	a.Doc.SetSelection(start, start)
	if !a.OnEditorKey(ui.KeyDelete, 0) {
		t.Fatal("delete at chip start not consumed")
	}
	if got := a.Doc.Text().PlainText(); got != "看看  与  吧" {
		t.Fatalf("after delete doc = %q", got)
	}
}

func TestDeleteChipMidTokenIsPlainDelete(t *testing.T) {
	a, _ := sessionMentionApp(t)
	a.Doc = richtext.NewDocument(richtext.NewText("@main.go"))
	// 光标在引用中间时不整块删，交给编辑器逐字删。
	a.Doc.SetSelection(4, 4)
	if a.OnEditorKey(ui.KeyBackspace, 0) {
		t.Fatal("backspace inside a chip must not be consumed")
	}
	// 有选区时也不整块删。
	a.Doc.SetSelection(0, 3)
	if a.OnEditorKey(ui.KeyBackspace, 0) {
		t.Fatal("backspace with a selection must not be consumed")
	}
}

// TestDeleteChipClearsTypingAttributes 固定住「删掉引用后输入的文字还是引用色」
// 这个 bug：补全插入时标记曾覆盖尾随空格，删掉引用后光标贴着它，编辑器把
// 标记继承给新输入的文字。插入只标记引用本身，删除后打字属性必须为空。
func TestDeleteChipClearsTypingAttributes(t *testing.T) {
	// 只要标题与引用表，不建库：会话库的打开与关闭对这条断言没有用。
	a := &App{Doc: richtext.NewDocument(richtext.NewText("")), HomeDir: t.TempDir()}
	a.sessionTitles = []string{"侧栏重构"}
	a.sessionRefs = []SessionRef{{ID: "x", Title: "侧栏重构"}}
	a.Doc = richtext.NewDocument(richtext.NewText("参考 #侧"))
	a.Doc.SetSelection(4, 4)
	a.ScanCompletion()
	if !a.ChooseCompletion() {
		t.Fatal("no completion")
	}
	text := a.Doc.Text()
	for _, run := range text.Runs(0, text.Len()) {
		if run.Text == " " && run.Attributes.Tag != "" {
			t.Fatalf("trailing space carries tag %q", run.Attributes.Tag)
		}
	}
	if tag := a.Doc.TypingAttributes().Tag; tag != "" {
		t.Fatalf("typing tag right after insert = %q", tag)
	}

	// 退格删掉引用及其后的空格，再打字不能带标记。
	plain := []rune(a.Doc.Text().PlainText())
	a.Doc.SetSelection(len(plain)-1, len(plain)-1)
	a.OnEditorKey(ui.KeyBackspace, 0)
	if tag := a.Doc.TypingAttributes().Tag; tag != "" {
		t.Fatalf("typing tag after deleting the chip = %q", tag)
	}
	attrs := a.Doc.TypingAttributes()
	a.Doc.Edit(func(e *richtext.Edit) {
		an, ca := e.Selection()
		e.ReplaceString(ca, ca, "正文", attrs)
		e.Select(an+2, an+2)
	})
	text = a.Doc.Text()
	for _, run := range text.Runs(0, text.Len()) {
		if run.Text == "正文" && run.Attributes.Tag != "" {
			t.Fatalf("typed text carries tag %q", run.Attributes.Tag)
		}
	}
}

func TestSystemPromptCarriesSessions(t *testing.T) {
	a, _ := sessionMentionApp(t)
	a.Doc = richtext.NewDocument(richtext.NewText("参考 #侧栏重构 的胶囊"))
	refs := a.ReferencedSessions()
	if len(refs) != 1 {
		t.Fatalf("refs = %+v", refs)
	}
	system := promptSessions(refs)
	if len(system) != 1 || system[0].Title != "侧栏重构" || system[0].ID == "" {
		t.Fatalf("prompt sessions = %+v", system)
	}
	// 没有引用时为空，系统提示不该多出一段。
	if got := promptSessions(nil); got != nil {
		t.Fatalf("promptSessions(nil) = %+v", got)
	}
}
