package root

import (
	"fmt"
	"time"

	"jagent/internal/app"
	"jagent/internal/logx"
	uicall "jagent/internal/ui/call"
	uichat "jagent/internal/ui/chat"
	uicomposer "jagent/internal/ui/composer"
	"jagent/internal/ui/kit"
	uirail "jagent/internal/ui/rail"
	uisettings "jagent/internal/ui/settings"
	uisidebar "jagent/internal/ui/sidebar"
	uisubagent "jagent/internal/ui/subagent"
	uiterminal "jagent/internal/ui/terminal"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// safeView 是窗口内容回调的兜底：正常时画整棵视图，视图一旦 panic 就记一次
// 堆栈并改为常驻兜底页。用 ViewFault 当标记而不是每帧重试，否则崩溃的视图
// 会每帧再崩一次，窗口再也画不出东西。
func safeView(a *app.App, c *ui.Context) {
	if a.ViewFault != "" {
		faultPage(a, c)
		return
	}
	defer func() {
		if r := recover(); r != nil {
			logx.Panicf("ui", "视图绘制", r)
			a.ViewFault = fmt.Sprintf("%v", r)
			faultPage(a, c)
		}
	}()
	View(a, c)
}

// faultPage 是视图崩溃后常驻的兜底页：说明发生了什么、日志在哪里，并提示
// 重启。它只用 kit 的基础控件，不依赖任何可能一起崩掉的状态。
func faultPage(a *app.App, c *ui.Context) {
	t := c.Theme()
	kit.ApplyBrandTheme(c)
	ui.Box(c).Fill().Background(t.Background).Children(func() {
		ui.Column(c).Width(520).Margin(0, ui.Auto).Gap(14).AlignItems(ui.Stretch).Children(func() {
			ui.Text(c, "界面出错了").FontSize(kit.TextHeading).FontWeight(600).TextColor(t.Text)
			kit.Callout(c, kit.ToneDanger, kit.IconCircleAlert, a.ViewFault)
			ui.Text(c, "完整堆栈已写入 PathLogs/jagent.log。重启应用即可继续使用；"+
				"如果反复出现，请把这段日志发出来。").
				FontSize(kit.TextSmall).TextColor(t.TextMuted).LineHeight(1.5)
		})
	})
}

// startThemeFade 在外观变化时记录场景淡化的起点；桌面要求减少动态时
// 直接切到新场景。
func startThemeFade(a *app.App, c *ui.Context) {
	if a.Appearance == a.LastAppearance {
		return
	}
	a.ThemeFadeFrom = a.LastAppearance
	a.LastAppearance = a.Appearance
	if a.Win == nil || c.Preferences().ReduceMotion {
		a.ThemeFadeAt = time.Time{}
		return
	}
	a.ThemeFadeAt = a.Now
}

// View 是根视图：每帧重建整窗布局、玻璃洞与全部弹层。
func View(a *app.App, c *ui.Context) {
	a.Now = c.Now()
	// 界面缩放：视图按 1/z 布局、按 z 倍绘制，c.Size() 仍是内容 DIP，所以
	// 下面所有布局数值都不随档位变化。同值调用在框架里直接返回，不会重建。
	c.SetZoom(a.UIScale)
	// 走 setter 而不是直接赋值：kit 的后备存储换成 atomic 时只改那一处。
	kit.SetMotionOn(a.Win != nil && !c.Preferences().ReduceMotion)
	startThemeFade(a, c)
	kit.ApplyBrandTheme(c)
	a.AdvanceClouds(a.Now)
	a.SyncLevel()
	a.ScanCompletion()
	if a.FocusComposer {
		a.Composer.Focus(c)
		a.FocusComposer = false
	}
	if a.Term.Focus && a.TermOpen {
		a.Term.Handle.Focus(c)
		a.Term.Focus = false
	}
	if sess := a.TakeRailFocus(); sess != nil {
		sess.Handle.Focus(c)
	}
	if a.ProjectsDirty {
		a.LoadProjects()
	}

	// 场景是玻璃透视的背景，在边框处被弯折并磨砂。切换外观时旧场景垫在
	// 下面，新场景按进度淡入，玻璃后的壁纸平滑换色。
	pal := kit.ScenePalette(c.Theme())
	basePal, sceneFade, fading := themeFadeScene(a, pal)
	w, h := c.Size()
	page := ui.Box(c).Fill()
	target := float32(0)
	if !a.SidebarCollapsed {
		target = 1
	}
	shown := page.Animate("sidebar", target, 250*time.Millisecond)
	sideW := a.SidebarW * shown
	rightTarget := float32(0)
	if a.ExplorerOpen {
		rightTarget = 1
	}
	rightShown := page.Animate("explorer", rightTarget, 250*time.Millisecond)
	// 导轨要保证输入卡可用：窗口变窄时它会收缩到可用宽度。
	panelW := a.ExplorerW
	if room := w - sideW - 48 - app.MinContentWidth; room < panelW {
		panelW = max(0, room)
	}
	rightW := panelW * rightShown
	bar := c.TitleBar()
	// 终端显示的高度按可用空间收紧；用户设定的值保留，窗口变大时再恢复。
	contentH := h - app.ContentBottomInset - kit.TitleBand(bar)
	termH := min(max(a.TermHeight, app.TerminalMinHeight), max(app.TerminalMinHeight, contentH-app.PaneGap-app.TerminalFirstMin))
	dialogHole, termHole, filesHole, termHoleOpen, filesHoleOpen := glassHoles(w, h, sideW, rightW, a.TermOpen, termH)
	page.Children(func() {
		if fading {
			kit.PageScene(c, page, w, h, basePal)
			overlay := ui.Box(c).Absolute().Left(0).Top(0).Size(w, h).Opacity(sceneFade)
			kit.PageScene(c, overlay, w, h, pal)
			c.AnimationFrame()
		} else {
			kit.PageScene(c, page, w, h, pal)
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
			Material(kit.HoleGlassMaterial{
				Blur:   18,
				Films:  []ui.Color{kit.FrostFilm(c.Theme())},
				Holes:  holes,
				Radius: app.HoleRadius,
			}).Border(1, kit.FrostEdge(c.Theme()))

		// 洞口四边压一圈 1px 亮线，与窗口外沿同色。
		for _, hole := range holes {
			if hole.W <= 0 || hole.H <= 0 {
				continue
			}
			r := min(app.HoleRadius, min(hole.W, hole.H)/2)
			ui.Box(c).Absolute().Left(hole.X).Top(hole.Y).Size(hole.W, hole.H).
				Radius(r).Border(1, kit.FrostEdge(c.Theme())).PassThrough()
		}

		// 空会话的落地页（问候大标题、项目胶囊、居中的输入卡）由
		// composer.Landing 画在内容列里，这里不再单独画字标。

		// 侧栏一直延伸到窗口顶部、窗口控件之下。收起时它裁剪并淡出，
		// 让各行保持宽度，而不是在动画过程中重新换行。
		if shown > 0 {
			ui.Box(c).Absolute().Left(0).Top(0).Bottom(0).Width(sideW).Clip().Opacity(shown).Children(func() {
				uisidebar.Sidebar(a, c)
			})
		}

		// 标题栏其余部分在侧栏未覆盖的区域拖动窗口。
		ui.Box(c).Absolute().Left(sideW).Top(0).Right(0).Height(kit.TitleBand(bar)).DragWindow()

		// 侧栏开关位于窗口控件右侧，侧栏收起时仍然可见。
		uisidebar.SidebarToggle(a, c)

		// 右侧导轨与之对称，从边缘滑入，用于浏览会话所在目录。顶部内边距与
		// 右上角的开关按钮同高，标签栏和它齐平。
		if rightShown > 0 {
			ui.Box(c).Absolute().Right(0).Top(0).Bottom(0).Width(rightW).Clip().Opacity(rightShown).Children(func() {
				rail := ui.Column(c).Absolute().Right(0).Top(0).Bottom(0).Width(panelW).
					Padding(app.RailTopInset, 12, 12, 12).Gap(2).DragWindow()
				rail.Children(func() {
					uirail.View(a, c, panelW)
				})
			})
		}

		// 会话与输入卡共用一列：列表在卡片上方增长，卡片仍在列表之后
		// 构建，好让它的玻璃采样后面的内容。终端打开时是输入卡下方的
		// 底部面板。空会话没有列表，改画落地页：问候大标题、项目胶囊与
		// 竖直居中的输入卡。
		var card, plus, permission, model, context, todoPill, filesPill, livePill, projectChip ui.Element
		ui.Box(c).Absolute().Left(sideW + 24).Right(24 + rightW).Top(kit.TitleBand(bar)).Bottom(app.ContentBottomInset).Children(func() {
			landing := a.SubagentView == "" && len(a.Chat.Messages) == 0
			content := func() {
				ui.Column(c).FillWidth().FillHeight().Children(func() {
					if a.SubagentView != "" {
						uisubagent.View(a, c)
					} else {
						if a.ChatError != "" {
							uichat.ChatErrorBanner(a, c)
						}
						if a.Fault != "" {
							uichat.FaultBanner(a, c)
						}
						if !landing {
							uichat.View(a, c)
						}
					}
					// 子代理页是只读的，没有输入卡：用户不能直接给子代理发消息，
					// 干预由主模型通过 agent 工具转达。
					if landing {
						card, plus, permission, model, context, projectChip = uicomposer.Landing(a, c)
						return
					}
					if a.SubagentView != "" {
						return
					}
					ui.Column(c).FillWidth().Justify(ui.Center).MarginTop(14).Children(func() {
						// 三颗状态胶囊贴着输入卡上方居中：待办进度、文件变更、
						// 活跃工作，没有内容的那颗不占位。它们必须在居中行的
						// Children 里创建：外层列会把直接子元素拉满宽度，先建
						// 胶囊再塞进行里会让它铺满整列。窄窗口下由 Wrap 折成两行。
						if !a.CurrentActivity().Empty() {
							ui.Row(c).FillWidth().Justify(ui.Center).Wrap().Gap(6).MarginBottom(6).Children(func() {
								if pill, ok := uicomposer.TodoPill(a, c); ok {
									todoPill = pill
								}
								if pill, ok := uicomposer.FilesPill(a, c); ok {
									filesPill = pill
								}
								if pill, ok := uicomposer.LivePill(a, c); ok {
									livePill = pill
								}
							})
						}
						ui.Row(c).FillWidth().Justify(ui.Center).Children(func() {
							card, plus, permission, model, context = uicomposer.View(a, c)
						})
					})
				})
			}
			if a.TermOpen {
				// 对话列保持原位；终端面板从洞口顶边开始，玻璃带才完全落在
				// 两列之间，不会压住终端标题行的按钮。高度由 termH 决定，
				// 拖动玻璃带后下一帧按新值重排。
				firstH := contentH - app.PaneGap - termH
				paneH := termH - (app.ContentBottomInset - app.HoleEdge)
				ui.Column(c).FillWidth().FillHeight().Children(func() {
					ui.Box(c).FillWidth().Height(firstH).Clip().Children(content)
					ui.Spacer(c).Grow(1)
					ui.Box(c).FillWidth().Height(paneH).Clip().Children(func() { uiterminal.View(a, c) })
				})
			} else {
				content()
			}
		})
		resizeBands(a, c, w, h, bar, sideW, rightW, termH, shown, rightShown,
			dialogHole, termHole, filesHole, termHoleOpen, filesHoleOpen)
		topRightIcons(a, c, dialogHole, filesHole, filesHoleOpen)
		// 通话浮层排在内容列之后、弹层之前：它要浮在消息与输入卡之上，
		// 但设置这类真正的模态仍盖住它。
		uicall.View(a, c)
		overlays(a, c, card, plus, permission, model, context, todoPill, filesPill, livePill, projectChip)
	})
}

// glassHoles 返回整块玻璃上挖掉的洞：对话、终端（打开时）与文件浏览
// （右导轨展开时）。洞的左边贴着侧栏边缘，右边与窗口或文件浏览区之间
// 留玻璃带，上下各留 holeEdge；洞与洞之间同样是 holeEdge 宽的玻璃带。
// termHeight 已经由调用方按可用空间收紧。
func glassHoles(w, h, sideW, rightW float32, termOpen bool, termHeight float32) (dialog, term, files ui.Rect, withTerm, withFiles bool) {
	left := max(sideW, app.HoleEdge)
	right := w - app.HoleEdge
	if rightW > app.HoleEdge {
		withFiles = true
		files = ui.Rect{X: w - rightW, Y: app.HoleEdge, W: rightW - app.HoleEdge, H: h - 2*app.HoleEdge}
		right = w - rightW - app.HoleEdge
	}
	bottom := h - app.HoleEdge
	if termOpen && termHeight > 0 {
		term = ui.Rect{X: left, Y: h - app.HoleEdge - termHeight, W: right - left, H: termHeight}
		bottom = term.Y - app.HoleEdge
		withTerm = true
	}
	dialog = ui.Rect{X: left, Y: app.HoleEdge, W: right - left, H: bottom - app.HoleEdge}
	return
}

// resizeBands 把视图之间的玻璃带做成尺寸拖动区：整条带都能按下去拖动，
// 悬停或拖动时在内容列范围内浮出强调色高光线与柔光，光标变成调整大小。
// 不画线或手柄，拖动直接改写侧栏、右侧文件栏与终端面板的尺寸，下一帧的
// 布局按新尺寸重排。
func resizeBands(a *app.App, c *ui.Context, w, h float32, bar ui.TitleBar, sideW, rightW, termH, shown, rightShown float32, dialog, term, files ui.Rect, termOpen, filesOpen bool) {
	half := app.ResizeBand / 2
	// 高光线只画在内容列范围内，不横穿侧栏、标题栏与文件栏，免得把整窗
	// 玻璃切成两半。拖动区本身仍是整条玻璃带。
	left := sideW + 24
	right := w - 24 - rightW
	top := kit.TitleBand(bar)
	bottom := h - app.ContentBottomInset
	if shown > 0.999 {
		r := ui.Rect{X: sideW - half, Y: 0, W: app.ResizeBand, H: h}
		span := ui.Rect{Y: top, H: bottom - top}
		dx, _, held, double := dragBand(c, r, span, ui.CursorResizeEW)
		if double {
			a.SidebarW = app.DefaultSidebarWidth
		} else if held && dx != 0 {
			maxSide := min(float32(app.SidebarMaxWidth), w-48-app.MinContentWidth)
			a.SidebarW = min(max(sideW+dx, app.SidebarMinWidth), max(app.SidebarMinWidth, maxSide))
		}
	}
	if rightShown > 0.999 && filesOpen {
		// 玻璃带在对话洞与文件浏览洞之间，左右各留 holeEdge。
		r := ui.Rect{X: files.X - app.HoleEdge/2 - half, Y: app.HoleEdge, W: app.ResizeBand, H: h - 2*app.HoleEdge}
		span := ui.Rect{Y: top, H: bottom - top}
		dx, _, held, double := dragBand(c, r, span, ui.CursorResizeEW)
		if double {
			a.ExplorerW = app.DefaultExplorerWidth
		} else if held && dx != 0 {
			maxW := min(float32(app.ExplorerMaxWidth), max(0, w-sideW-48-app.MinContentWidth))
			minW := min(float32(app.ExplorerMinWidth), maxW)
			a.ExplorerW = min(max(rightW-dx, minW), maxW)
		}
	}
	if termOpen {
		// 横向玻璃带位于对话洞与终端洞之间，整条都能拖动。
		r := ui.Rect{X: dialog.X, Y: term.Y - app.HoleEdge/2 - half, W: dialog.W, H: app.ResizeBand}
		span := ui.Rect{X: left, W: right - left}
		_, dy, held, double := dragBand(c, r, span, ui.CursorResizeNS)
		maxH := max(float32(app.TerminalMinHeight), h-app.ContentBottomInset-kit.TitleBand(bar)-app.PaneGap-app.TerminalFirstMin)
		if double {
			a.TermHeight = app.DefaultTerminalHeight
		} else if held && dy != 0 {
			a.TermHeight = min(max(termH-dy, float32(app.TerminalMinHeight)), maxH)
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

// Run 启动应用：初始化日志、装载状态并打开窗口。
func Run() {
	logx.Setup()
	// 启动期（加载配置、建窗）的 panic 一定留痕再退出：这是最后一次能记录
	// 的机会，进程很快就会消失。
	defer func() {
		if r := recover(); r != nil {
			logx.Panicf("app", "启动", r)
			panic(r)
		}
	}()
	logx.Noticef("app", "starting %s", mygo.App.Name())
	// 单实例锁：Windows/Linux 上双击 .jat 或再次启动应用时，把命令行参数转交
	// 给已在运行的实例，避免重复拉起两个主窗口。
	if !mygo.App.RequestSingleInstanceLock() {
		return
	}
	a := app.NewApp()
	a.Boot()
	mygo.App.SetOpenFileExtensions("jat")
	queueOpenJat := func(path string) {
		if !app.IsPluginPackageFile(path) {
			return
		}
		if a.Win == nil {
			a.QueueJatInstall(path, false)
			return
		}
		a.Win.Update(func() {
			defer a.Guard("plugin", "打开 .jat 插件包")()
			a.Win.Restore()
			a.Win.Focus()
			a.QueueJatInstall(path, false)
		})
	}
	mygo.App.OnOpenFile(queueOpenJat)
	mygo.App.OnSecondInstance(func(args []string, _ string) {
		if a.Win != nil {
			a.Win.Update(func() {
				a.Win.Restore()
				a.Win.Focus()
				for _, arg := range args {
					if app.IsPluginPackageFile(arg) {
						a.QueueJatInstall(arg, false)
					}
				}
			})
		}
	})
	mygo.App.OnQuit(func() {
		logx.Noticef("app", "quitting")
		a.Shutdown()
	})
	mygo.App.WhenReady(func() {
		// 缩放要读屏幕工作区，而 mygo.Screen 只在应用就绪后可用，所以在这里
		// 解析并缓存：之后改档位读缓存，不再问系统（见 app/scale.go）。
		work := app.PrimaryWorkArea()
		a.ScreenWork = work
		a.UIScale = app.ResolveUIScale(a.UIScaleChoice, float32(work.Width))
		width, height, minW, minH := app.WindowSize(a.UIScale, work)
		w := mygo.NewWindow(mygo.WindowOptions{
			Title:     "JAgent",
			Width:     width,
			Height:    height,
			MinWidth:  minW,
			MinHeight: minH,
			// 窗口控件位于应用内、侧栏之上。
			TitleBarStyle: mygo.TitleBarHidden,
			// 在用户上次离开的位置打开。窗口尺寸改成按屏幕与缩放推导后，
			// 状态键随之换代：旧状态里的尺寸是固定 1360 下的窗口 DIP，用它
			// 恢复会让放大后的界面挤在窗口里。
			StateKey: "main-v3",
			// 窗口展示 MyGo 绘制的界面，而不是网页。视图每帧都要重建；这里
			// 兜住整棵视图的 panic，崩溃后改画兜底页，避免每帧重崩。
			Content: ui.View(func(c *ui.Context) { safeView(a, c) }),
		})
		a.Win = w
		// 恢复回来的是窗口 DIP，可能小于缩放后的下限：内容区只剩 1/z 时
		// 侧栏与输入卡会互相挤掉，所以抬到下限，并让接下来的拖动也守住它。
		w.SetMinimumSize(minW, minH)
		if cw, ch := w.ContentSize(); cw < minW || ch < minH {
			w.SetContentSize(max(cw, minW), max(ch, minH))
		}
		logx.Noticef("app", "window ready %dx%d scale=%s", width, height, app.UIScaleLabel(a.UIScale))
		a.StartExplorerWatch()
		// MCP 服务器在后台连接；没有它们输入卡也能工作。
		a.StartMCP()
		// 消息通道（Telegram/微信）在后台起轮询，不阻塞窗口。
		a.StartIM()
		// 插件进程已由 Boot 起过，这里只补一次：SetWorkspace 可能换过插件，
		// StartPlugins 幂等。信任弹框要等窗口存在才问，放在这里；同时扫描
		// 插件目录里直接放进来的 .jat 并冲刷冷启动期间收到的 .jat 打开请求。
		a.StartPlugins()
		a.RequestPluginTrust()
		a.ScanPendingJatInRoots()
		a.FlushPendingJat()
		// 拖到窗口上的 .jat 文件直接安装为插件，其他文件加入下一条消息附件。
		w.OnFileDrop(func(e *mygo.FileDropEvent) {
			w.Update(func() { a.HandleDroppedFiles(e.Paths) })
		})
	})
	if err := mygo.App.Run(); err != nil {
		logx.Fatalf("app", "run: %v", err)
	}
}

// overlays 在输入框之后构建弹出层，使它们绘制在其上方。
func overlays(a *app.App, c *ui.Context, card, plus, permission, model, context, todoPill, filesPill, livePill, projectChip ui.Element) {
	uicomposer.ProjectMenu(a, c, projectChip)
	uicomposer.PermissionMenu(a, c, permission)
	uicomposer.ModelMenu(a, c, model)
	uicomposer.PlusMenu(a, c, plus)
	uicomposer.ContextCard(a, c, context)
	uicomposer.CompletionPanel(a, c, card)
	uicomposer.ActivityPanels(a, c, todoPill, filesPill, livePill)
	uisettings.View(a, c)
	uisidebar.RenameDialog(a, c)
	confirmDialog(a, c)
	jatInstallDialog(a, c)
	trustPluginDialog(a, c)
	grantDialog(a, c)
	savePromptDialog(a, c)
}

// topRightIcons 把终端开关放在对话洞的右上角；右侧栏展开时，右侧栏开关
// 放在文件浏览洞的右上角，收起时两个图标一起放在对话洞的右上角。
//
// 右侧定位必须让开窗口控件占的宽度：macOS 的交通灯在左边，Linux/Windows
// 的窗口按钮在右边并铺满整条标题带，把按钮顶到窗前会点不到。bar.Right 是
// 控件从右边缘向内占的宽度，右侧内衬都加在它之后。
func topRightIcons(a *app.App, c *ui.Context, dialog, files ui.Rect, filesOpen bool) {
	t := c.Theme()
	const size = float32(26)
	const inset = float32(8)
	w, _ := c.Size()
	// 窗口控件在右边缘占的宽度；没有控件（全屏、视图测试）时为零。
	controlsRight := c.TitleBar().Right

	// 右侧栏收起时，两个图标都在对话洞右上角，从左到右是终端、侧边展开；
	// 展开时开关移到文件浏览洞的右上角，终端占据对话洞的最右。
	explorerRight := w - (dialog.X + dialog.W) + inset + controlsRight
	explorerTop := dialog.Y + inset
	termRight := explorerRight
	termTop := dialog.Y + inset
	if filesOpen {
		explorerRight = w - (files.X + files.W) + inset + controlsRight
		explorerTop = files.Y + inset
	} else {
		termRight += size + 4
	}

	// 插件注册的右上角图标入口排在终端按钮左侧，按声明顺序从左到右排列。
	pluginEntries := a.PluginEntries(app.PluginEntryTopRight)
	pluginRight := termRight + size + 4
	for i := len(pluginEntries) - 1; i >= 0; i-- {
		entry := pluginEntries[i]
		active := a.SettingsOpen && a.SettingsPlugin == entry.Name
		btn := ui.ButtonBase(c).Key("topright-plugin-"+entry.Name).Absolute().
			Right(pluginRight).Top(termTop).Size(size, size).Radius(kit.RadiusChip).Center().
			Label(entry.Title).Cursor(ui.CursorPointer).Tooltip(entry.Title)
		iconToggleState(btn, t, active)
		btn.Children(func() {
			color := t.TextMuted
			if active {
				color = t.Accent
			}
			kit.AppIcon(c, kit.PluginIcon(entry.Icon), 16, color, btn.Hovered())
		})
		if btn.Clicked() {
			if active {
				a.RequestCloseSettings()
			} else {
				a.OpenPluginSettings(entry.Name)
			}
		}
		pluginRight += size + 4
	}

	term := ui.ButtonBase(c).Key("terminal-toggle").Absolute().
		Right(termRight).Top(termTop).Size(size, size).Radius(kit.RadiusChip).Center().
		Label("终端").Cursor(ui.CursorPointer).Tooltip("终端")
	iconToggleState(term, t, a.TermOpen)
	term.Children(func() {
		color := t.TextMuted
		if a.TermOpen {
			color = t.Accent
		}
		kit.AppIcon(c, kit.IconTerminal, 16, color, term.Hovered())
	})
	if term.Clicked() {
		a.TermOpen = !a.TermOpen
		if a.TermOpen {
			a.Term.Focus = true
		} else {
			a.FocusComposer = true
		}
	}

	// 右侧栏开关：收起时在对话洞最右。
	explorer := ui.ButtonBase(c).Key("explorer-toggle").Absolute().
		Right(explorerRight).Top(explorerTop).Size(size, size).Radius(kit.RadiusChip).Center().
		Label(a.ExplorerLabel()).Cursor(ui.CursorPointer).Tooltip(a.ExplorerLabel())
	iconToggleState(explorer, t, a.ExplorerOpen)
	explorer.Children(func() {
		icon, color := kit.IconPanelRightOpen, t.TextMuted
		if a.ExplorerOpen {
			icon, color = kit.IconPanelRightClose, t.Accent
		}
		kit.AppIcon(c, icon, 16, color, explorer.Hovered())
	})
	if explorer.Clicked() {
		if a.ExplorerOpen {
			a.ExplorerOpen = false
		} else {
			// 展开时若已有标签就接着上次的，否则新建一张选择页。
			a.OpenRail()
		}
	}
}

// themeFadeScene 返回淡化期间垫在底下的旧配色、新场景的不透明度和是否
// 仍在淡化。
func themeFadeScene(a *app.App, current kit.SceneColors) (kit.SceneColors, float32, bool) {
	if a.ThemeFadeAt.IsZero() {
		return current, 0, false
	}
	p := float32(a.Now.Sub(a.ThemeFadeAt)) / float32(kit.MotionTheme)
	if p >= 1 {
		a.ThemeFadeAt = time.Time{}
		return current, 0, false
	}
	if p < 0 {
		p = 0
	}
	return kit.ScenePaletteFor(a.ThemeFadeFrom), kit.EaseOutCubic(p), true
}

// iconToggleState 给标题栏按钮着色，让已展开的面板一眼可辨。
func iconToggleState(b ui.Element, t *ui.Theme, open bool) {
	if open {
		b.Background(t.Accent.Alpha(0.12))
	} else {
		b.Background(kit.HoverTint(b, ui.Color{}, t.SurfaceHover.Alpha(0.6)))
	}
}
