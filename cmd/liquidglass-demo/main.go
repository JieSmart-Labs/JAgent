// Command liquidglass-demo 演示把 JAgent 的界面切换为 Apple Liquid Glass（macOS 26/27）
// 视觉语言后的效果。纯 UI 与静态模拟数据，不含任何真实业务逻辑，也不改动主应用状态。
package main

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// 界面玻璃模式（与分段控件绑定，使用 int 常量）。
const (
	modeLiquid = 0 // Apple Liquid Glass（浮岛 + 透镜折射 + 融合胶囊）
	modeFrost  = 1 // JAgent 当前磨砂（整窗挖洞 + 乳白膜 + 细边）
)

// glass.Glass 的材质通透度档位（与分段控件绑定，使用 int 常量）。
const (
	clarityRegular  = 0 // Regular（标准 macOS 26 液态玻璃）
	clarityBalanced = 1 // Clarity 0.55（大面板更清透，边缘折射更明显）
	clarityClear    = 2 // Clear（水晶级通透，最凸显透镜弯曲）
)

// demoConv 是侧栏会话的模拟数据。
type demoConv struct {
	ID      string
	Title   string
	Project string
	Time    string
	Running bool
}

// demoMsg 是对话列表的模拟消息。
type demoMsg struct {
	Role     string // "user" 或 "assistant"
	Text     string
	Mentions []demoMention
	CodeLang string
	CodeBody string
	HasWork  bool
	Rate     string
}

// demoMention 表示用户消息里的引用胶囊。
type demoMention struct {
	Kind  string // "file" | "skill" | "session"
	Label string
}

// demoState 持有纯展示用的 UI 交互状态，不触发任何网络或磁盘 I/O。
type demoState struct {
	win *mygo.Window

	mode       int
	clarity    int
	themeIdx   int // 0=亮色 1=暗色
	landing    bool
	dark       bool
	sidebarTab int // 0=聊天 1=项目
	collapsed  bool
	railOpen   bool
	railTab    int // 0=文件 1=终端 2=子代理
	termOpen   bool
	settings   bool
	settingsIx int

	activeConv string
	search     string
	draft      string

	// 对话中可折叠卡片与浮层状态。
	workOpen    bool
	thinkOpen   bool
	toolOpen    bool
	openMenu    string // "", "plus", "permission", "model", "activity", "project"
	permIdx     int
	modelIdx    int
	thinkLevel  int
	selectedRow string

	convs    []demoConv
	messages []demoMsg
}

func newDemoState() *demoState {
	return &demoState{
		mode:        modeLiquid,
		clarity:     clarityBalanced,
		themeIdx:    1,
		dark:        true,
		activeConv:  "conv-1",
		workOpen:    true,
		toolOpen:    true,
		permIdx:     0,
		modelIdx:    0,
		thinkLevel:  2,
		selectedRow: "internal/ui/kit/frost.go",
		convs: []demoConv{
			{ID: "conv-1", Title: "把页面重构为 Apple 液态玻璃", Project: "JAgent", Time: "刚刚", Running: true},
			{ID: "conv-2", Title: "优化侧栏滑动胶囊的弹簧曲线", Project: "JAgent", Time: "18 分钟前"},
			{ID: "conv-3", Title: "检查原生语音识别模块权限流", Project: "JAgent", Time: "2 小时前"},
			{ID: "conv-4", Title: "梳理 MCP stdio 重连策略", Project: "JAgent", Time: "昨天"},
			{ID: "conv-5", Title: "整理周报与下一阶段里程碑", Project: "", Time: "昨天"},
			{ID: "conv-6", Title: "对比 macOS 26 控件视觉规范", Project: "", Time: "12-12"},
		},
		messages: []demoMsg{
			{
				Role: "user",
				Mentions: []demoMention{
					{Kind: "file", Label: "@frost.go"},
					{Kind: "file", Label: "@root.go"},
					{Kind: "skill", Label: "$mygo"},
				},
				Text: "帮我看看把 JAgent 当前的「整窗挖洞磨砂」换成苹果那种 Liquid Glass 液态玻璃后，整体空间层次和控件质感会有什么变化？",
			},
			{
				Role:    "assistant",
				HasWork: true,
				Text: "换成 Apple Liquid Glass（macOS 26 规范）后，变化不只是把模糊滤镜换掉，而是整个页面的空间逻辑从「整块毛玻璃挖洞」变成「内容满铺、控件以液态玻璃浮岛漂浮其上」：\n\n" +
					"1. 侧栏与右侧栏不再贴死窗口边缘，而是退成悬浮圆角玻璃岛（大圆角 22 DIP），窗口壁纸与滚过边缘的内容都会在曲率边缘产生折射弯曲。\n" +
					"2. 顶栏开关、视图切换与输入卡上方的状态胶囊用 glass.Group 融合在一起：相邻胶囊像水银一样自然衔接，呈现一条连贯的高光刃边。\n" +
					"3. 对话区向上下延伸到顶栏与输入卡背后，配合渐进式滚动边缘（ScrollEdge / Progressive Blur），你现在上下滚动这条长对话，就能看到文字、气泡与代码块滑进输入卡玻璃边缘时的实时透镜折射。",
				CodeLang: "go",
				CodeBody: "// MyGo 原生内置 macOS 26 Liquid Glass 着色器：\n" +
					"ui.Column(c).Radius(26).Material(glass.Glass{\n" +
					"    Style:   glass.Regular,\n" +
					"    Clarity: 0.55,\n" +
					"})\n\n" +
					"// 相邻胶囊自动液态融合（类似 NSGlassEffectContainerView）：\n" +
					"g := glass.NewGroup(c)\n" +
					"g.Radius = 18\n" +
					"g.Merge = 22",
				Rate: "74 tok/s · 386 tok",
			},
			{
				Role: "user",
				Mentions: []demoMention{
					{Kind: "session", Label: "#视觉基线讨论"},
				},
				Text: "那深色和浅色模式下，玫瑰主题色和弥散背景透出来会不会太花，或者影响文字可读性？",
			},
			{
				Role: "assistant",
				Text: "Liquid Glass 本身有内置的明度重映射（Lightness Mapping）：\n\n" +
					"• 浅色模式下会把底层黑阶抬亮到 35%–54%，白阶守在 100%，同时保留弥散粉/青/紫的色相，正文墨色依然稳重清晰。\n" +
					"• 深色模式下会把底层白阶压低到 51%–60%，让高光刃边像黑曜石玻璃一样发光，不再需要厚重的黑影描边。\n" +
					"• 你可以在顶部浮动胶囊条里直接切换「液态玻璃 / 当前磨砂」、「标准 / 清透 / 水晶」以及「亮色 / 暗色」，也可以点右上角展开右侧栏与终端，感受多层玻璃叠在一起的效果。",
				Rate: "81 tok/s · 264 tok",
			},
			{
				Role: "user",
				Text: "好的，我来多滚几屏、点点侧栏胶囊和底部弹层试试手感。",
			},
			{
				Role: "assistant",
				Text: "你可以重点体验这几个苹果液态玻璃独有的细节：\n\n" +
					"• 侧栏切换「聊天 / 项目」或点击不同会话时，选中的水滴透镜胶囊会用双弹簧拉长并折射背后的背景色。\n" +
					"• 按住底部工具条的圆形玻璃按钮或发送按钮（Interactive: true），玻璃本尊会像 AppKit 控件一样轻微向外膨大回弹。\n" +
					"• 上下滚动当前对话区，观察正文与气泡穿过顶部导航胶囊与底部输入卡圆角边缘时的光学弯折。",
				Rate: "69 tok/s · 218 tok",
			},
		},
	}
}

func (s *demoState) sendMock() {
	text := strings.TrimSpace(s.draft)
	if text == "" {
		return
	}
	s.messages = append(s.messages,
		demoMsg{Role: "user", Text: text},
		demoMsg{
			Role: "assistant",
			Text: fmt.Sprintf("（演示模式 · 无业务逻辑）已收到「%s」。你可以继续上下滚动查看内容穿过输入卡和顶栏液态玻璃边缘时的光学折射效果。", text),
			Rate: "88 tok/s · 64 tok",
		},
	)
	s.draft = ""
	s.landing = false
}

func (s *demoState) setDark(dark bool) {
	s.dark = dark
	if dark {
		s.themeIdx = 1
	} else {
		s.themeIdx = 0
	}
	if s.win == nil {
		return
	}
	if s.dark {
		mygo.Theme.SetSource(mygo.ThemeDark)
	} else {
		mygo.Theme.SetSource(mygo.ThemeLight)
	}
}

func (s *demoState) toggleTheme() {
	s.setDark(!s.dark)
}

func main() {
	st := newDemoState()
	mygo.Theme.SetSource(mygo.ThemeDark)
	mygo.App.WhenReady(func() {
		w := mygo.NewWindow(mygo.WindowOptions{
			Title:         "JAgent · Apple Liquid Glass Demo",
			Width:         1360,
			Height:        820,
			MinWidth:      1000,
			MinHeight:     630,
			TitleBarStyle: mygo.TitleBarHidden,
			Content: ui.View(func(c *ui.Context) {
				demoView(st, c)
			}),
		})
		st.win = w
	})
	if err := mygo.App.Run(); err != nil {
		panic(err)
	}
}
