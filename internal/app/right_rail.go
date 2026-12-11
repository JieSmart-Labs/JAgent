package app

import (
	"path/filepath"
	"strconv"

	"jagent/internal/logx"

	"github.com/egoist/mygo/ui"
)

// 右侧栏标签的种类：选择页（新建标签时的空页）、文件（左树右内容）、
// 终端与子代理过程。每个标签是一个独立实例，同种标签可以并存，各自保留
// 内容与滚动。
const (
	RailTabChooser = iota
	RailTabFiles
	RailTabTerminal
	RailTabSubagent
)

// RailTab 是右栏的一个标签。终端标签自带一套 shell 会话，关掉这个标签只
// 结束它自己的 shell；文件标签记住正在看的文件。
type RailTab struct {
	// Key 是视图里稳定的控件键，切换标签不会让内容重建。
	Key  int
	Kind int
	Term TerminalSession
	File *RailFile
	// Sub 是子代理标签对应的子代理会话 ID；同一个子代理只开一个标签。
	Sub string
	// Tree 是这个标签左侧目录树的滚动位置，Scroll 是内容区的；切换标签
	// 后再回来仍停在原处。
	Tree   ui.ScrollState
	Scroll ui.ScrollState
	// subagentLabel 是子代理标签的标题缓存。标题来自子代理会话，读取要
	// 走存储，标签栏每帧都重算一遍既慢又会随标题变化跳动。
	subagentLabel string
}

// Label 返回标签标题：文件标签给文件名，其余给种类名称。
func (t *RailTab) Label() string {
	switch t.Kind {
	case RailTabFiles:
		if t.File != nil && t.File.Path != "" {
			return filepath.Base(t.File.Path)
		}
		return "文件"
	case RailTabTerminal:
		return "终端"
	case RailTabSubagent:
		if label := t.subagentLabel; label != "" {
			return label
		}
		return "子代理"
	default:
		return "新标签页"
	}
}

// RailTabSnapshot 拷贝一份当前标签供视图构建使用。标签栏在构建过程中会被
// 点击（关闭、切换），直接在 a.RailTabs 上遍历会让循环边界与本帧剩余的下标
// 失效；用快照遍历，结构变更由视图挂到构建结束后再执行。
func (a *App) RailTabSnapshot() []RailTab {
	return append([]RailTab(nil), a.RailTabs...)
}

// ActiveRailTab 返回当前选中的标签；没有标签时返回 nil。
func (a *App) ActiveRailTab() *RailTab {
	if a.RailActive < 0 || a.RailActive >= len(a.RailTabs) {
		return nil
	}
	return &a.RailTabs[a.RailActive]
}

// OpenRailTab 追加一个标签并选中它。当前标签还是选择页时它在原地变成具体
// 视图，不留下空的标签页：从选择页点「文件」时，这张标签就成为文件标签。
func (a *App) OpenRailTab(kind int) {
	a.ExplorerOpen = true
	// 终端名要在改种类之前定：改成终端之后它自己也会被算作已有终端。
	name := ""
	if kind == RailTabTerminal {
		name = a.nextRailTermName()
	}
	if cur := a.ActiveRailTab(); cur != nil && cur.Kind == RailTabChooser && kind != RailTabChooser {
		cur.Kind = kind
		a.initRailTab(cur, name)
		logx.Noticef("rail", "tab key=%d becomes kind=%d", cur.Key, kind)
		return
	}
	a.RailNextKey++
	tab := RailTab{Key: a.RailNextKey, Kind: kind}
	a.initRailTab(&tab, name)
	a.RailTabs = append(a.RailTabs, tab)
	a.RailActive = len(a.RailTabs) - 1
	logx.Noticef("rail", "open tab kind=%d key=%d tabs=%d", kind, tab.Key, len(a.RailTabs))
}

// initRailTab 补上标签创建时必须确定的字段：终端标签取前面算好的会话名，
// 并在下一帧把焦点交给它。
func (a *App) initRailTab(tab *RailTab, termName string) {
	if tab.Kind != RailTabTerminal {
		return
	}
	tab.Term.name = termName
	tab.Term.Focus = true
}

// OpenRail 从顶栏开关展开右栏：没有标签时新建一张选择页，否则接着上次的
// 标签继续，不重复堆叠空的选择页。
func (a *App) OpenRail() {
	a.ExplorerOpen = true
	if len(a.RailTabs) == 0 {
		a.OpenRailTab(RailTabChooser)
	}
}

// CloseRailTab 关掉第 i 个标签；关终端标签会结束它自己的 shell。关掉最后
// 一个标签时整个右栏收起。
func (a *App) CloseRailTab(i int) {
	if i < 0 || i >= len(a.RailTabs) {
		return
	}
	tab := a.RailTabs[i]
	if tab.Kind == RailTabTerminal {
		tab.Term.Close()
	}
	a.RailTabs = append(a.RailTabs[:i], a.RailTabs[i+1:]...)
	if len(a.RailTabs) == 0 {
		a.RailActive = 0
		a.ExplorerOpen = false
		logx.Noticef("rail", "closed last tab, collapsing")
		return
	}
	if a.RailActive > i {
		a.RailActive--
	} else if a.RailActive >= len(a.RailTabs) {
		a.RailActive = len(a.RailTabs) - 1
	}
	logx.Verbosef("rail", "close tab key=%d active=%d tabs=%d", tab.Key, a.RailActive, len(a.RailTabs))
}

// ActivateRailTab 选中第 i 个标签；切到终端标签时把焦点排到下一帧。
func (a *App) ActivateRailTab(i int) {
	if i < 0 || i >= len(a.RailTabs) || i == a.RailActive {
		return
	}
	a.RailActive = i
	if a.RailTabs[i].Kind == RailTabTerminal {
		a.RailTabs[i].Term.Focus = true
	}
	logx.Verbosef("rail", "activate tab index=%d kind=%d", i, a.RailTabs[i].Kind)
}

// TakeRailFocus 取出正在等焦点的终端标签会话：活动标签是终端且它请求过
// 焦点时返回，并清掉请求。视图在构建终端内容之后调用它。
func (a *App) TakeRailFocus() *TerminalSession {
	if !a.ExplorerOpen {
		return nil
	}
	tab := a.ActiveRailTab()
	if tab == nil || tab.Kind != RailTabTerminal || !tab.Term.Focus {
		return nil
	}
	tab.Term.Focus = false
	return &tab.Term
}

// nextRailTermName 给新终端标签一个日志用的名字：第一个是 rail，之后
// rail-2、rail-3，好从日志分辨是哪个标签的 shell。
func (a *App) nextRailTermName() string {
	n := 1
	for _, t := range a.RailTabs {
		if t.Kind == RailTabTerminal {
			n++
		}
	}
	if n == 1 {
		return "rail"
	}
	return "rail-" + strconv.Itoa(n)
}

// ResetRailTabs 在切换工作区时清掉文件标签的内容并重启所有终端标签的
// shell；标签本身保留，用户排好的布局不丢。
func (a *App) ResetRailTabs() {
	for i := range a.RailTabs {
		tab := &a.RailTabs[i]
		switch tab.Kind {
		case RailTabTerminal:
			tab.Term.reset()
		case RailTabFiles:
			tab.File = nil
		}
		tab.Scroll = ui.ScrollState{}
	}
}

// CloseRailTerminals 关闭所有终端标签的 shell，应用退出时调用。
func (a *App) CloseRailTerminals() {
	for i := range a.RailTabs {
		if a.RailTabs[i].Kind == RailTabTerminal {
			a.RailTabs[i].Term.Close()
		}
	}
}
