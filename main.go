package main

import (
	"context"
	"os"
	"time"

	"jagent/internal/logx"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/richtext"
)

// 窗口按原设计 720×520 的 1.5 倍打开，侧栏是页面左侧的玻璃导轨。
const (
	windowWidth     = 1080
	windowHeight    = 780
	minWindowWidth  = 840
	minWindowHeight = 630
	// 默认尺寸：侧栏与文件栏的宽度、终端面板的高度。用户拖动它们之间的
	// 玻璃带后由 app 中的字段接管，这些默认值留给双击复位。
	defaultSidebarWidth   = 232
	defaultExplorerWidth  = 272
	defaultTerminalHeight = 250
	// 用户能把三块视图拖到的范围。
	sidebarMinWidth   = 180
	sidebarMaxWidth   = 360
	explorerMinWidth  = 200
	explorerMaxWidth  = 420
	terminalMinHeight = 140
	// terminalFirstMin 是终端打开时对话列至少保留的高度，paneGap 是两列
	// 之间的间隔。
	terminalFirstMin = 220
	paneGap          = 12
	// resizeBand 是视图之间玻璃带的拖动厚度：整条带都能按下去拖动，
	// 两侧各探入一两个像素。
	resizeBand = float32(7)
	// minContentWidth 是聊天栏收窄的下限；再窄时右侧导轨让出空间，
	// 好让输入卡的工具行仍然放得下。
	minContentWidth = 420
	// contentBottomInset 是内容列离窗口底部的距离。终端洞只离窗口边
	// holeEdge，因此终端面板的下沿比洞底高出一段。
	contentBottomInset = float32(20)
	// holeEdge 是玻璃上挖掉的洞离窗口边、以及洞与洞之间的玻璃带宽。
	// 洞的左右边贴着侧栏与文件浏览区的边缘，不额外留间隙。洞的圆角与
	// 窗口外框一致，避免窗角处两条弧度并排显得割裂。
	holeEdge   = float32(5)
	holeRadius = float32(12)
)

// app 是窗口展示的状态。
type app struct {
	win      *mygo.Window
	doc      *richtext.Document
	composer ui.Handle
	now      time.Time

	// 回复流式输出期间，busy 与 stopping 决定发送按钮的状态；stop 会取消
	// 请求，stopping 一直保持到请求完全收尾。
	busy     bool
	stopping bool

	// 页面展示的会话、它的滚动列表以及它所在的数据库；chatError 让存储
	// 故障保持可见。
	chat      *conversation
	chatList  ui.ListState
	chatStore *chatStore
	chatError string
	md        markdown.Options
	// mdTool 渲染工具调用的代码块：沿用对话的 Markdown 样式，使用卡片
	// 更小的字号，长行换行而不横向滚动。
	mdTool  markdown.Options
	mdReady bool
	mdDark  bool

	// stream 是提供商请求函数，测试会替换它；streamCancel 结束请求，
	// streamMsg 是请求填充的回复。chatEpoch 让被替换回合的流不再干扰
	// 新回合。
	stream       streamFunc
	streamCancel context.CancelFunc
	streamMsg    *chatMessage
	chatEpoch    int

	// editingKey 是草稿将要替换的用户消息；copiedKey 与 copiedAt 用于
	// 短暂显示复制成功的确认。
	editingKey int
	copiedKey  int
	copiedAt   time.Time
	clipboard  func(string)

	// planMode 会给发送按钮染上琥珀色，并显示计划模式徽标。
	planMode bool

	// 工具运行所在的工作区，以及提示词从中读取的内容：发现的技能与
	// AGENTS.md。launchRoot 是应用的启动目录，也是未选择工作区时的
	// 默认值。
	workspaceRoot string
	launchRoot    string
	homeDir       string
	skills        []skill
	instructions  []instructionFile

	// 配置列出的 MCP 服务器，以及连接它们的管理器。
	mcp        *mcpManager
	mcpServers []mcpServerConfig

	// MCP 设置页：当前打开的服务器、格式化/JSON 两个视图、传输方式、
	// 参数草稿、环境变量与 Headers 的键值行、删除确认与 JSON 提示。
	mcpEditor     int
	mcpConfirm    bool
	mcpView       int
	mcpTransport  int
	mcpArgs       []string
	mcpArgInput   string
	mcpEnvRows    []mcpPairRow
	mcpHeaderRows []mcpPairRow
	mcpNextPairID int
	mcpJSONText   string
	mcpJSONNote   string
	mcpJSONBad    bool

	// pendingApprovals 保存等待中的工具卡所用的应答通道，以消息、轮次
	// 与流内索引为键。toolAlways 是本会话的始终允许列表；toolApprover
	// 让测试代替界面作答。
	pendingApprovals map[string]chan approvalChoice
	toolAlways       map[string]bool
	toolApprover     func(*toolCall, toolSpec) bool

	// attachments 是下一条消息携带的文件。
	attachments  []attachment
	nextAttachID int

	permission int
	model      int
	level      int
	// levelValue 是滑杆的值，最终会对齐到某个档位。
	levelValue float64
	// cloudPhase 驱动强度滑杆的画布动画；effort 各字段是参考滑杆的视觉
	// 值及其果冻回弹效果。
	cloudPhase  float64
	effortValue float64
	effortPress float32
	effortBody  float32
	effortLean  float32
	effortBoost float32
	// 档位间补间：起点、终点、开始时间以及是否正在运行。
	effortFrom     float64
	effortTarget   float64
	effortTweenAt  time.Time
	effortTweening bool
	// effortPressed 与 effortDragged 用于区分点击轨道和拖动。
	effortPressed   bool
	effortDragged   bool
	effortPressFrom float64
	lastLevelValue  float64
	lastJellyAt     time.Time
	lastFrame       time.Time

	plusOpen       bool
	permissionOpen bool
	modelOpen      bool
	contextOpen    bool
	settingsOpen   bool

	// appearance 是选中的主题（浅色或深色）；settingsFile 是跨启动保存
	// 偏好的文件。lastAppearance 与 themeFade 让场景在切换外观时交叉淡化。
	appearance     int
	lastAppearance int
	themeFadeFrom  int
	themeFadeAt    time.Time
	settingsFile   string

	// ~/.jagent/config.json 中的提供商配置：已加载的内容、保存位置，以及
	// 设置对话框模型区当前所处的位置（列表、某个提供商、它拉取的模型清单或
	// 其中某个模型）。
	configFile     string
	configError    string
	providers      []providerConfig
	configProvider int
	configModel    int
	configFetched  int
	configCatalog  []catalogModel
	configProtocol string
	configReveal   bool
	configConfirm  bool

	// 模型编辑器的草稿，其中的文本可能还无法解析。
	configContext string
	configOutput  string
	configEfforts string

	// configNotes 按写入任务记录拉取或测试的结果；configRunning 防止同一
	// 任务重复启动。
	configNotes   map[string]providerNote
	configRunning map[string]bool

	// section 是当前选中的侧栏条目；settingsTab 是对话框展示的设置分区。
	section     int
	settingsTab int
	// sidebarW 与 explorerW 是用户拖动玻璃带后侧栏、右侧文件栏的宽度。
	// 它们只记录用户的意图，布局时仍会按窗口宽度收紧。
	sidebarW  float32
	explorerW float32
	// sidebarCollapsed 隐藏侧栏，空出的空间交给页面。
	sidebarCollapsed bool

	// 右侧导轨浏览会话所在目录：哪些文件夹已展开以及各自列出的内容；
	// 监听会在目录变化时让对应缓存作废。rightView 是导轨当前视图：
	// 选择页、文件或终端，零值即展开后先看到的选择页。
	explorerOpen        bool
	rightView           int
	explorerExpanded    map[string]bool
	explorerDirs        map[string]explorerListing
	explorerScroll      ui.ScrollState
	explorerWatchCancel context.CancelFunc

	// 终端在会话所在目录中运行：首次显示时启动，面板关闭后继续运行，
	// 目录变化时重启。底部面板与右侧栏各持有一个独立会话。
	term       terminalSession
	termOpen   bool
	termHeight float32
	railTerm   terminalSession

	// 项目页与侧栏项目树共用的显式项目及其会话。
	projects      []projectGroup
	projectsOpen  map[string]bool
	projectsDirty bool

	// 侧栏分组的展开状态，以及不归属项目的会话列表；项目会话在
	// a.projects 里按项目分组。
	chatsExpanded     bool
	projectsExpanded  bool
	chatConversations []conversationSummary

	// 设置「归档」分区：已归档会话、是否需要重读，以及正在二次确认删除
	// 的会话 ID。
	archivedConversations []conversationSummary
	archivedDirty         bool
	archiveConfirmID      string

	// 重命名会话与删除确认对话框的状态。renameFocus 让输入框在对话框
	// 出现后的下一帧获得焦点。
	renameOpen  bool
	renameID    string
	renameText  string
	renameFocus bool

	confirmOpen bool
	confirmKind int
	confirmID   string
	confirmName string

	completion completion

	files []string

	autoFocused     bool
	composerFocused bool
	// focusComposer 让输入卡在下一帧获得焦点，即发送消息的点击处理完成
	// 之后。
	focusComposer bool
}

func newApp() *app {
	a := &app{
		doc:              richtext.NewDocument(richtext.NewText("")),
		level:            1,
		levelValue:       1,
		effortValue:      1,
		effortFrom:       1,
		effortTarget:     1,
		effortPress:      1,
		effortBoost:      1,
		appearance:       appearanceDark,
		lastAppearance:   appearanceDark,
		configProvider:   -1,
		configModel:      -1,
		configFetched:    -1,
		configNotes:      map[string]providerNote{},
		configRunning:    map[string]bool{},
		chat:             newConversation(),
		stream:           streamProvider,
		clipboard:        mygo.Clipboard.WriteText,
		pendingApprovals: map[string]chan approvalChoice{},
		toolAlways:       map[string]bool{},
		mcpEditor:        -1,
		explorerExpanded: map[string]bool{},
		explorerDirs:     map[string]explorerListing{},
		projectsOpen:     map[string]bool{},
		chatsExpanded:    true,
		projectsExpanded: true,
		archivedDirty:    true,
		sidebarW:         defaultSidebarWidth,
		explorerW:        defaultExplorerWidth,
		termHeight:       defaultTerminalHeight,
		term:             terminalSession{name: "bottom"},
		railTerm:         terminalSession{name: "rail"},
	}
	if wd, err := os.Getwd(); err == nil {
		a.launchRoot = wd
		a.workspaceRoot = wd
		a.files = loadWorkspaceFiles(wd)
	}
	if home, err := os.UserHomeDir(); err == nil {
		a.homeDir = home
	}
	a.loadSkills()
	a.loadInstructions()
	a.mcp = newMCPManager(a.workspaceRoot, a.mcpChanged)
	return a
}

// startThemeFade 在外观变化时记录场景淡化的起点；桌面要求减少动态时
// 直接切到新场景。
func (a *app) startThemeFade(c *ui.Context) {
	if a.appearance == a.lastAppearance {
		return
	}
	a.themeFadeFrom = a.lastAppearance
	a.lastAppearance = a.appearance
	if a.win == nil || c.Preferences().ReduceMotion {
		a.themeFadeAt = time.Time{}
		return
	}
	a.themeFadeAt = a.now
}

// themeFadeScene 返回淡化期间垫在底下的旧配色、新场景的不透明度和是否
// 仍在淡化。
func (a *app) themeFadeScene(current sceneColors) (sceneColors, float32, bool) {
	if a.themeFadeAt.IsZero() {
		return current, 0, false
	}
	p := float32(a.now.Sub(a.themeFadeAt)) / float32(motionTheme)
	if p >= 1 {
		a.themeFadeAt = time.Time{}
		return current, 0, false
	}
	if p < 0 {
		p = 0
	}
	return scenePaletteFor(a.themeFadeFrom), easeOutCubic(p), true
}

// mcpChanged 在服务器状态或工具列表变化后请求重绘。
func (a *app) mcpChanged() {
	if a.win != nil {
		a.win.Update(func() {})
	}
}

func (a *app) view(c *ui.Context) {
	a.now = c.Now()
	motionEnabled = a.win != nil && !c.Preferences().ReduceMotion
	a.startThemeFade(c)
	applyBrandTheme(c)
	a.advanceClouds(a.now)
	a.syncLevel()
	a.scanCompletion()
	if a.focusComposer {
		a.composer.Focus(c)
		a.focusComposer = false
	}
	if a.term.focus && a.termOpen {
		a.term.handle.Focus(c)
		a.term.focus = false
	}
	if a.railTerm.focus && a.explorerOpen && a.rightView == rightViewTerminal {
		a.railTerm.handle.Focus(c)
		a.railTerm.focus = false
	}
	if a.projectsDirty {
		a.loadProjects()
	}

	// 场景是玻璃透视的背景，在边框处被弯折并磨砂。切换外观时旧场景垫在
	// 下面，新场景按进度淡入，玻璃后的壁纸平滑换色。
	pal := scenePalette(c.Theme())
	basePal, sceneFade, fading := a.themeFadeScene(pal)
	w, h := c.Size()
	page := ui.Box(c).Fill()
	target := float32(0)
	if !a.sidebarCollapsed {
		target = 1
	}
	shown := page.Animate("sidebar", target, 250*time.Millisecond)
	sideW := a.sidebarW * shown
	rightTarget := float32(0)
	if a.explorerOpen {
		rightTarget = 1
	}
	rightShown := page.Animate("explorer", rightTarget, 250*time.Millisecond)
	// 导轨要保证输入卡可用：窗口变窄时它会收缩到可用宽度。
	panelW := a.explorerW
	if room := w - sideW - 48 - minContentWidth; room < panelW {
		panelW = max(0, room)
	}
	rightW := panelW * rightShown
	bar := c.TitleBar()
	// 终端显示的高度按可用空间收紧；用户设定的值保留，窗口变大时再恢复。
	contentH := h - contentBottomInset - titleBand(bar)
	termH := min(max(a.termHeight, terminalMinHeight), max(terminalMinHeight, contentH-paneGap-terminalFirstMin))
	dialogHole, termHole, filesHole, termHoleOpen, filesHoleOpen := glassHoles(w, h, sideW, rightW, a.termOpen, termH)
	page.Children(func() {
		if fading {
			pageScene(c, page, w, h, basePal)
			overlay := ui.Box(c).Absolute().Left(0).Top(0).Size(w, h).Opacity(sceneFade)
			pageScene(c, overlay, w, h, pal)
			c.AnimationFrame()
		} else {
			pageScene(c, page, w, h, pal)
		}

		// 一整块磨砂玻璃盖住窗口，中间挖掉对话、终端与文件浏览三个洞；
		// 侧栏、顶栏是玻璃面，洞内露出清晰壁纸。玻璃要排在场景之后、
		// 全部内容之前，才能采样到场景。
		holes := []ui.Rect{dialogHole}
		if termHoleOpen {
			holes = append(holes, termHole)
		}
		if filesHoleOpen {
			holes = append(holes, filesHole)
		}
		ui.Box(c).Absolute().Left(0).Top(0).Right(0).Bottom(0).PassThrough().
			Material(holeGlassMaterial{
				blur:   18,
				films:  []ui.Color{frostFilm(c.Theme())},
				holes:  holes,
				radius: holeRadius,
			}).Border(1, frostEdge(c.Theme()))

		// 洞口四边压一圈 1px 亮线，与窗口外沿同色。
		for _, hole := range holes {
			if hole.W <= 0 || hole.H <= 0 {
				continue
			}
			r := min(holeRadius, min(hole.W, hole.H)/2)
			ui.Box(c).Absolute().Left(hole.X).Top(hole.Y).Size(hole.W, hole.H).
				Radius(r).Border(1, frostEdge(c.Theme())).PassThrough()
		}

		// 字标是空对话的占位；有会话、项目页或技能页时由它们取代。
		showWordmark := a.section == 0 && len(a.chat.Messages) == 0
		if showWordmark {
			ui.Box(c).Absolute().Left(sideW).Top(0).Right(rightW).Bottom(0).Center().Children(func() {
				ui.Text(c, "JAgent").FontSize(textDisplay).Bold().TextColor(pal.wordmark)
			})
		}

		// 侧栏一直延伸到窗口顶部、窗口控件之下。收起时它裁剪并淡出，
		// 让各行保持宽度，而不是在动画过程中重新换行。
		if shown > 0 {
			ui.Box(c).Absolute().Left(0).Top(0).Bottom(0).Width(sideW).Clip().Opacity(shown).Children(func() {
				a.sidebar(c)
			})
		}

		// 标题栏其余部分在侧栏未覆盖的区域拖动窗口。
		ui.Box(c).Absolute().Left(sideW).Top(0).Right(0).Height(titleBand(bar)).DragWindow()

		// 侧栏开关位于窗口控件右侧，侧栏收起时仍然可见。
		a.sidebarToggle(c)

		// 右侧导轨与之对称，从边缘滑入，用于浏览会话所在目录。
		if rightShown > 0 {
			ui.Box(c).Absolute().Right(0).Top(0).Bottom(0).Width(rightW).Clip().Opacity(rightShown).Children(func() {
				rail := ui.Column(c).Absolute().Right(0).Top(0).Bottom(0).Width(panelW).
					Padding(titleBand(bar)+10, 12, 12, 12).Gap(2).DragWindow()
				rail.Children(func() {
					a.rightRail(c, panelW)
				})
			})
		}

		// 会话与输入卡共用一列：列表在卡片上方增长，卡片仍在列表之后
		// 构建，好让它的玻璃采样后面的内容。终端打开时是输入卡下方的
		// 底部面板。
		var card, plus, permission, model, context ui.Element
		ui.Box(c).Absolute().Left(sideW + 24).Right(24 + rightW).Top(titleBand(bar)).Bottom(contentBottomInset).Children(func() {
			content := func() {
				ui.Column(c).FillWidth().FillHeight().Children(func() {
					if a.section == 0 {
						if a.chatError != "" {
							a.chatErrorBanner(c)
						}
						a.chatView(c)
					} else if a.section == 1 {
						a.projectsView(c)
					} else if a.section == 2 {
						a.skillsView(c)
					} else {
						ui.Spacer(c).Grow(1)
					}
					ui.Row(c).FillWidth().Justify(ui.Center).MarginTop(14).Children(func() {
						card, plus, permission, model, context = a.composerView(c)
					})
				})
			}
			if a.termOpen {
				// 对话列保持原位；终端面板从洞口顶边开始，玻璃带才完全落在
				// 两列之间，不会压住终端标题行的按钮。高度由 termH 决定，
				// 拖动玻璃带后下一帧按新值重排。
				firstH := contentH - paneGap - termH
				paneH := termH - (contentBottomInset - holeEdge)
				ui.Column(c).FillWidth().FillHeight().Children(func() {
					ui.Box(c).FillWidth().Height(firstH).Clip().Children(content)
					ui.Spacer(c).Grow(1)
					ui.Box(c).FillWidth().Height(paneH).Clip().Children(func() { a.terminalPanel(c) })
				})
			} else {
				content()
			}
		})
		a.resizeBands(c, w, h, bar, sideW, rightW, termH, shown, rightShown,
			dialogHole, termHole, filesHole, termHoleOpen, filesHoleOpen)
		a.topRightIcons(c, dialogHole, filesHole, filesHoleOpen)
		a.overlays(c, card, plus, permission, model, context)
	})
}

// glassHoles 返回整块玻璃上挖掉的洞：对话、终端（打开时）与文件浏览
// （右导轨展开时）。洞的左边贴着侧栏边缘，右边与窗口或文件浏览区之间
// 留玻璃带，上下各留 holeEdge；洞与洞之间同样是 holeEdge 宽的玻璃带。
// termHeight 已经由调用方按可用空间收紧。
func glassHoles(w, h, sideW, rightW float32, termOpen bool, termHeight float32) (dialog, term, files ui.Rect, withTerm, withFiles bool) {
	left := max(sideW, holeEdge)
	right := w - holeEdge
	if rightW > holeEdge {
		withFiles = true
		files = ui.Rect{X: w - rightW, Y: holeEdge, W: rightW - holeEdge, H: h - 2*holeEdge}
		right = w - rightW - holeEdge
	}
	bottom := h - holeEdge
	if termOpen && termHeight > 0 {
		term = ui.Rect{X: left, Y: h - holeEdge - termHeight, W: right - left, H: termHeight}
		bottom = term.Y - holeEdge
		withTerm = true
	}
	dialog = ui.Rect{X: left, Y: holeEdge, W: right - left, H: bottom - holeEdge}
	return
}

// resizeBands 把视图之间的玻璃带做成尺寸拖动区：整条带都能按下去拖动，
// 悬停或拖动时在内容列范围内浮出强调色高光线与柔光，光标变成调整大小。
// 不画线或手柄，拖动直接改写侧栏、右侧文件栏与终端面板的尺寸，下一帧的
// 布局按新尺寸重排。
func (a *app) resizeBands(c *ui.Context, w, h float32, bar ui.TitleBar, sideW, rightW, termH, shown, rightShown float32, dialog, term, files ui.Rect, termOpen, filesOpen bool) {
	half := resizeBand / 2
	// 高光线只画在内容列范围内，不横穿侧栏、标题栏与文件栏，免得把整窗
	// 玻璃切成两半。拖动区本身仍是整条玻璃带。
	left := sideW + 24
	right := w - 24 - rightW
	top := titleBand(bar)
	bottom := h - contentBottomInset
	if shown > 0.999 {
		r := ui.Rect{X: sideW - half, Y: 0, W: resizeBand, H: h}
		span := ui.Rect{Y: top, H: bottom - top}
		dx, _, held, double := dragBand(c, r, span, ui.CursorResizeEW)
		if double {
			a.sidebarW = defaultSidebarWidth
		} else if held && dx != 0 {
			maxSide := min(float32(sidebarMaxWidth), w-48-minContentWidth)
			a.sidebarW = min(max(sideW+dx, sidebarMinWidth), max(sidebarMinWidth, maxSide))
		}
	}
	if rightShown > 0.999 && filesOpen {
		// 玻璃带在对话洞与文件浏览洞之间，左右各留 holeEdge。
		r := ui.Rect{X: files.X - holeEdge/2 - half, Y: holeEdge, W: resizeBand, H: h - 2*holeEdge}
		span := ui.Rect{Y: top, H: bottom - top}
		dx, _, held, double := dragBand(c, r, span, ui.CursorResizeEW)
		if double {
			a.explorerW = defaultExplorerWidth
		} else if held && dx != 0 {
			maxW := min(float32(explorerMaxWidth), max(0, w-sideW-48-minContentWidth))
			minW := min(float32(explorerMinWidth), maxW)
			a.explorerW = min(max(rightW-dx, minW), maxW)
		}
	}
	if termOpen {
		// 横向玻璃带位于对话洞与终端洞之间，整条都能拖动。
		r := ui.Rect{X: dialog.X, Y: term.Y - holeEdge/2 - half, W: dialog.W, H: resizeBand}
		span := ui.Rect{X: left, W: right - left}
		_, dy, held, double := dragBand(c, r, span, ui.CursorResizeNS)
		maxH := max(float32(terminalMinHeight), h-contentBottomInset-titleBand(bar)-paneGap-terminalFirstMin)
		if double {
			a.termHeight = defaultTerminalHeight
		} else if held && dy != 0 {
			a.termHeight = min(max(termH-dy, float32(terminalMinHeight)), maxH)
		}
	}
}

// dragBand 在 r 处铺一条尺寸拖动带：悬停或拖动时沿 span 的范围浮出一条
// 两端淡出的强调色高光线与柔光，指针变成调整大小的光标；按住移动时把本帧
// 的增量交给调用方。span 只取沿带方向的那一维，长度与拖动区本身无关。
func dragBand(c *ui.Context, r, span ui.Rect, cursor ui.Cursor) (dx, dy float32, held, double bool) {
	if r.W <= 0 || r.H <= 0 {
		return
	}
	el := ui.Box(c).Absolute().Left(r.X).Top(r.Y).Width(r.W).Height(r.H).Cursor(cursor)
	dx, dy, held = el.Dragged()
	double = el.DoubleClicked()
	if held || el.Hovered() {
		accent := c.Theme().Accent
		el.Children(func() {
			// 高光是一段两端淡出的暖光，不是横贯整窗的硬线：先铺一层
			// 模糊的柔光，再压一条很细的芯，光沿带的方向渐隐到玻璃里。
			angle := float32(180)
			if r.W >= r.H {
				angle = 90
			}
			soft := []ui.GradientStop{
				{Color: accent.Alpha(0), At: 0},
				{Color: accent.Alpha(0.30), At: 0.12},
				{Color: accent.Alpha(0.30), At: 0.88},
				{Color: accent.Alpha(0), At: 1},
			}
			core := []ui.GradientStop{
				{Color: accent.Alpha(0), At: 0},
				{Color: accent.Alpha(0.65), At: 0.12},
				{Color: accent.Alpha(0.65), At: 0.88},
				{Color: accent.Alpha(0), At: 1},
			}
			if r.W >= r.H {
				ui.Box(c).Absolute().Left(span.X - r.X).Top((r.H - 5) / 2).Width(span.W).Height(5).
					LinearGradient(ui.LinearGradient{Angle: angle, Stops: soft}).Blur(2).PassThrough()
				ui.Box(c).Absolute().Left(span.X - r.X).Top((r.H - 1) / 2).Width(span.W).Height(1).
					LinearGradient(ui.LinearGradient{Angle: angle, Stops: core}).PassThrough()
			} else {
				ui.Box(c).Absolute().Left((r.W - 5) / 2).Top(span.Y - r.Y).Width(5).Height(span.H).
					LinearGradient(ui.LinearGradient{Angle: angle, Stops: soft}).Blur(2).PassThrough()
				ui.Box(c).Absolute().Left((r.W - 1) / 2).Top(span.Y - r.Y).Width(1).Height(span.H).
					LinearGradient(ui.LinearGradient{Angle: angle, Stops: core}).PassThrough()
			}
		})
	}
	return
}

func main() {
	logx.Setup()
	logx.Noticef("app", "starting %s", mygo.App.Name())
	a := newApp()
	a.loadConfig()
	a.loadSettings()
	a.loadChat()
	mygo.App.OnQuit(func() {
		logx.Noticef("app", "quitting")
		a.stopExplorerWatch()
		a.closeChat()
		a.term.close()
		a.railTerm.close()
		if a.mcp != nil {
			a.mcp.Close()
		}
	})
	mygo.App.WhenReady(func() {
		w := mygo.NewWindow(mygo.WindowOptions{
			Title:     "JAgent",
			Width:     windowWidth,
			Height:    windowHeight,
			MinWidth:  minWindowWidth,
			MinHeight: minWindowHeight,
			// 窗口控件位于应用内、侧栏之上。
			TitleBarStyle: mygo.TitleBarHidden,
			// 在用户上次离开的位置打开。由于窗口变大，状态键已更换，
			// 旧的 720×520 状态不会把它缩小。
			StateKey: "main-v2",
			// 窗口展示 MyGo 绘制的界面，而不是网页。
			Content: ui.View(a.view),
		})
		a.win = w
		logx.Noticef("app", "window ready %dx%d", windowWidth, windowHeight)
		a.startExplorerWatch()
		// MCP 服务器在后台连接；没有它们输入卡也能工作。
		if a.mcp != nil {
			a.mcp.Start(a.mcpServers)
		}
		// 拖到窗口上的文件会加入下一条消息，与参考输入卡的行为一致。
		w.OnFileDrop(func(e *mygo.FileDropEvent) {
			w.Update(func() { a.addAttachmentPaths(e.Paths) })
		})
	})
	if err := mygo.App.Run(); err != nil {
		logx.Fatalf("app", "run: %v", err)
	}
}
