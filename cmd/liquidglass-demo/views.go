package main

import (
	"fmt"
	"strings"
	"time"

	"jagent/internal/ui/kit"

	"github.com/egoist/mygo/plugins/glass"
	"github.com/egoist/mygo/ui"
)

const (
	demoSidebarW = float32(244)
	demoRailW    = float32(430)
	demoTermH    = float32(200)
	demoInset    = float32(12)
	demoIslandR  = float32(22)
	demoTopBarH  = float32(34)
)

// demoTopMetrics 统一计算顶栏与浮岛的纵向坐标：
// Liquid Glass 模式下，顶栏与 macOS 红黄绿视窗按钮同行，左右悬浮玻璃岛从顶栏下方
// 起算，彻底避免侧栏圆角切割左上角视窗按钮。
func demoTopMetrics(bar ui.TitleBar) (titleH, topBarY, islandTop float32) {
	titleH = kit.TitleBand(bar)
	topBarY = max(float32(10), (titleH-demoTopBarH)/2+2)
	islandTop = topBarY + demoTopBarH + 10
	return titleH, topBarY, islandTop
}

// demoView 渲染整个演示窗口：底层弥散场景、主内容区（滚过玻璃之后）、
// 悬浮的液态玻璃侧栏/顶栏/输入卡/右侧栏/终端以及所有弹层。
func demoView(s *demoState, c *ui.Context) {
	kit.MotionEnabled = s.win != nil && !c.Preferences().ReduceMotion
	kit.ApplyBrandTheme(c)
	t := c.Theme()
	pal := kit.ScenePalette(t)
	w, h := c.Size()
	bar := c.TitleBar()
	titleH, topBarY, islandTop := demoTopMetrics(bar)

	page := ui.Box(c.Key("demo-page")).Fill()

	sideTarget := float32(1)
	if s.collapsed {
		sideTarget = 0
	}
	sideShown := page.Animate("demo-sidebar", sideTarget, 240*time.Millisecond)
	sideW := demoSidebarW * sideShown

	railTarget := float32(0)
	if s.railOpen {
		railTarget = 1
	}
	railShown := page.Animate("demo-rail", railTarget, 240*time.Millisecond)
	railPanelW := demoRailW
	if room := w - sideW - 520; room < railPanelW {
		railPanelW = max(280, room)
	}
	railW := railPanelW * railShown

	// 计算内容区左右边界：Liquid Glass 模式下左右岛有 12 DIP 悬浮边距。
	contentLeft := float32(0)
	contentRight := float32(0)
	if sideShown > 0 {
		if s.mode == modeLiquid {
			contentLeft = sideW + demoInset + 10
		} else {
			contentLeft = sideW
		}
	}
	if railShown > 0 {
		if s.mode == modeLiquid {
			contentRight = railW + demoInset + 10
		} else {
			contentRight = railW
		}
	}

	page.Children(func() {
		// 1. 弥散渐变与失焦玻璃球背景（复用 JAgent 原生场景）。
		kit.PageScene(c, page, w, h, pal)

		// 2. 对比模式（当前磨砂）：绘制 JAgent 原有的整窗挖洞毛玻璃。
		if s.mode == modeFrost {
			drawFrostHoleLayer(c, t, w, h, titleH, sideW, railW, s.termOpen)
		}

		// 3. 主内容区（先于浮动玻璃绘制，这样滚动消息能够穿过顶栏与输入卡的液态玻璃边缘产生折射）。
		ui.Box(c).Absolute().Left(contentLeft).Right(contentRight).Top(0).Bottom(0).Children(func() {
			if s.landing {
				landingContent(s, c, titleH)
			} else {
				chatContent(s, c, titleH)
			}
		})

		// 4. Liquid Glass 滚动边缘（渐进模糊）：内容滚入顶栏与底部输入卡后自然柔化。
		if s.mode == modeLiquid && !s.landing {
			ui.Box(c).Absolute().Left(contentLeft).Right(contentRight).Top(0).Height(84).PassThrough().
				Material(glass.Blur{
					Radius: 10,
					Mask: &ui.LinearGradient{
						From: ui.RGB(0, 0, 0), To: ui.Transparent, Angle: 180, Start: 0.35, End: 1,
					},
				})
			bottomEdgeH := float32(196)
			if s.termOpen {
				bottomEdgeH += demoTermH + 12
			}
			ui.Box(c).Absolute().Left(contentLeft).Right(contentRight).Bottom(0).Height(bottomEdgeH).PassThrough().
				Material(glass.Blur{
					Radius: 12,
					Mask: &ui.LinearGradient{
						From: ui.Transparent, To: ui.RGB(0, 0, 0), Angle: 180, Start: 0, End: 0.55,
					},
				})
		}

		// 5. 对话页底部的悬浮输入卡（含活动状态融合胶囊）与可选悬浮终端。
		if !s.landing {
			bottomDock(s, c, contentLeft, contentRight)
		}

		// 6. 窗口顶部拖动带。
		ui.Box(c).Absolute().Left(contentLeft).Right(contentRight).Top(0).Height(titleH + 10).DragWindow()

		// 7. 悬浮液态玻璃侧栏（左侧浮岛，位于顶栏与红黄绿视窗按钮下方）。
		if sideShown > 0 {
			floatingSidebar(s, c, titleH, islandTop, sideW, sideShown)
		}

		// 8. 悬浮液态玻璃右侧栏（右侧浮岛，与左侧栏顶部对齐）。
		if railShown > 0 {
			floatingRail(s, c, islandTop, railPanelW, railW, railShown)
		}

		// 9. 顶栏悬浮液态玻璃控制条（独立胶囊与整颗长胶囊，无静态粘连）。
		floatingTopBar(s, c, topBarY, contentLeft, contentRight, bar)

		// 10. 弹层与液态玻璃设置窗。
		demoOverlays(s, c, contentLeft, contentRight)
	})
}

// drawFrostHoleLayer 还原 JAgent 当前的「整窗磨砂 + 挖洞」结构，供 1 键对照。
func drawFrostHoleLayer(c *ui.Context, t *ui.Theme, w, h, titleH, sideW, railW float32, termOpen bool) {
	pad := float32(12)
	left := sideW + pad
	right := w - railW - pad
	if right <= left {
		return
	}
	top := titleH + 4
	bottom := h - 12
	var holes []ui.Rect
	if termOpen {
		chatH := max(180, bottom-top-demoTermH-10)
		holes = append(holes,
			ui.Rect{X: left, Y: top, W: right - left, H: chatH},
			ui.Rect{X: left, Y: top + chatH + 10, W: right - left, H: bottom - (top + chatH + 10)},
		)
	} else {
		holes = append(holes, ui.Rect{X: left, Y: top, W: right - left, H: bottom - top})
	}
	if railW > 40 {
		holes = append(holes, ui.Rect{X: w - railW + 10, Y: top + 34, W: railW - 22, H: bottom - top - 34})
	}
	ui.Box(c).Absolute().Left(0).Top(0).Right(0).Bottom(0).PassThrough().
		Material(kit.HoleGlassMaterial{
			Blur:   18,
			Films:  []ui.Color{kit.FrostFilm(t)},
			Holes:  holes,
			Radius: 16,
		}).Border(1, kit.FrostEdge(t))
	for _, hole := range holes {
		ui.Box(c).Absolute().Left(hole.X).Top(hole.Y).Size(hole.W, hole.H).
			Radius(16).Border(1, kit.FrostEdge(t)).PassThrough()
	}
}

// floatingSidebar 绘制左侧导航栏：Liquid Glass 模式下从顶栏下方开始，
// 红黄绿视窗按钮与侧栏开关留在上方标题带内，绝不被圆角切割。
func floatingSidebar(s *demoState, c *ui.Context, titleH, islandTop, sideW, shown float32) {
	t := c.Theme()
	outer := ui.Box(c).Absolute().Left(0).Top(0).Bottom(0).Clip().Opacity(shown)
	if s.mode == modeLiquid {
		outer.Left(demoInset).Top(islandTop).Bottom(demoInset).Width(sideW)
	} else {
		outer.Width(sideW)
	}

	outer.Children(func() {
		panel := ui.Column(c.Key("demo-sidebar-panel")).Absolute().Left(0).Top(0).Bottom(0).Width(demoSidebarW).
			Gap(8).DragWindow()
		if s.mode == modeLiquid {
			panel.Padding(14, 12, 12, 12).Radius(demoIslandR)
			applySurface(panel, s, t, 20, ui.Color{})
		} else {
			panel.Padding(titleH+10, 10, 12, 10)
		}

		panel.Children(func() {
			// 动作按钮：「发起聊天」/「新建对话」
			actionLabel, actionIcon := "发起聊天", kit.IconPlus
			if s.sidebarTab == 1 {
				actionLabel, actionIcon = "新建对话", kit.IconSparkles
			}
			act := ui.ButtonBase(c.Key("sb-action")).FillWidth().Height(36).Padding(0, 12).Gap(8).
				Radius(18).AlignItems(ui.Center).Justify(ui.Start).Cursor(ui.CursorPointer)
			if s.mode == modeLiquid {
				act.Material(s.glassSpec(t.Accent.Alpha(0.14), true))
			} else {
				act.Background(kit.HoverFilmTint(act, t, ui.Color{}))
			}
			act.Children(func() {
				kit.AppIcon(c, actionIcon, 14, t.Accent, act.Hovered())
				ui.Text(c, actionLabel).FontSize(kit.TextBody).FontWeight(500).TextColor(t.Text)
			})
			if act.Clicked() {
				s.landing = !s.landing
			}

			// 「聊天 / 项目」分段胶囊（带水滴透镜滑动）。
			demoSegmented(c, "sb-tabs", &s.sidebarTab, s, "聊天", "项目")

			// 搜索框胶囊。
			searchBox := ui.Row(c.Key("sb-search-wrap")).FillWidth().Height(30).Padding(0, 8).Gap(6).
				Radius(15).AlignItems(ui.Center)
			if s.mode == modeLiquid {
				if t.Dark {
					searchBox.Background(ui.RGBA(255, 255, 255, 0.08))
				} else {
					searchBox.Background(ui.RGBA(0, 0, 0, 0.05))
				}
			} else {
				kit.FrostSurface(searchBox, t, 20)
			}
			searchBox.Children(func() {
				ui.SearchField(c, &s.search).Key("sb-search").FillWidth().Height(26).
					Background(ui.Transparent).Border(0, ui.Transparent).Placeholder("搜索会话")
			})

			// 可滚动会话列表 + 滑动液态透镜。
			ui.Scroll(c.Key("sb-scroll")).FillWidth().Grow(1).Children(func() {
				list := ui.Column(c.Key("sb-list")).FillWidth().Gap(3).Padding(2, 0)
				var activeRow ui.Element
				list.Children(func() {
					if s.sidebarTab == 1 {
						// 项目分组视图
						projHeader := ui.Row(c).FillWidth().Height(28).Padding(0, 8).Gap(6).AlignItems(ui.Center)
						projHeader.Children(func() {
							kit.AppIcon(c, kit.IconFolder, 14, t.TextMuted, false)
							ui.Text(c, "JAgent").FontSize(kit.TextSmall).FontWeight(600).TextColor(t.TextMuted)
							ui.Spacer(c)
							ui.Text(c, "4").FontSize(kit.TextMeta).TextColor(t.TextMuted)
						})
					}
					q := strings.ToLower(strings.TrimSpace(s.search))
					for _, conv := range s.convs {
						if s.sidebarTab == 1 && conv.Project == "" {
							continue
						}
						if s.sidebarTab == 0 && conv.Project != "" && len(s.convs) > 6 {
							continue
						}
						if q != "" && !strings.Contains(strings.ToLower(conv.Title), q) {
							continue
						}
						isActive := conv.ID == s.activeConv
						indent := float32(10)
						if s.sidebarTab == 1 {
							indent = 20
						}
						row := ui.ButtonBase(c.Key("conv-"+conv.ID)).FillWidth().Height(32).
							Padding(0, 10, 0, indent).Gap(7).Radius(16).
							AlignItems(ui.Center).Justify(ui.Start).Cursor(ui.CursorPointer)
						if !isActive {
							row.Background(kit.HoverFilmTint(row, t, ui.Color{}))
						}
						conv := conv
						row.Children(func() {
							if conv.Running {
								kit.AppIcon(c, kit.IconLoader, 12, t.Accent, true)
							}
							weight := 500
							if isActive {
								weight = 600
							}
							ui.Text(c, conv.Title).FontSize(kit.TextSmall).FontWeight(weight).
								TextColor(t.Text).Grow(1).SingleLine().Ellipsis("…")
							ui.Text(c, conv.Time).FontSize(kit.TextMeta).TextColor(t.TextMuted).SingleLine()
						})
						if row.Clicked() {
							s.activeConv = conv.ID
							s.landing = false
						}
						if isActive {
							activeRow = row
						}
					}
				})
				paintSlidingLensUnder(c, list, "sb-active-lens", activeRow, s)
			})

			ui.Divider(c).Margin(2, 6)

			// 底部「设置」入口。
			setBtn := ui.ButtonBase(c.Key("sb-settings")).FillWidth().Height(34).Padding(0, 10).Gap(8).
				Radius(17).AlignItems(ui.Center).Justify(ui.Start).Cursor(ui.CursorPointer)
			if s.settings && s.mode == modeLiquid {
				setBtn.Material(s.glassSpec(t.Accent.Alpha(0.18), true))
			} else {
				setBtn.Background(kit.HoverFilmTint(setBtn, t, ui.Color{}))
			}
			setBtn.Children(func() {
				kit.AppIcon(c, kit.IconSettings, 16, t.TextMuted, setBtn.Hovered())
				ui.Text(c, "设置").FontSize(kit.TextBody).FontWeight(500).TextColor(t.Text)
				ui.Spacer(c)
				ui.Text(c, "⌘,").FontSize(kit.TextMeta).TextColor(t.TextMuted)
			})
			if setBtn.Clicked() {
				s.settings = !s.settings
				s.openMenu = ""
			}
		})
	})
}

// floatingTopBar 渲染顶部工具栏：
// - 左侧：紧邻系统红黄绿按钮的固定侧栏开关（展开/收起时不跳位）+ 独立项目胶囊；
// - 中间：一颗完整的液态玻璃长胶囊（不产生水滴粘连）；
// - 右侧：一颗紧凑的液态玻璃双按钮胶囊（终端 + 右侧栏）。
func floatingTopBar(s *demoState, c *ui.Context, topY, contentLeft, contentRight float32, bar ui.TitleBar) {
	t := c.Theme()

	// 1. 系统视窗按钮右侧固定侧栏开关（始终待在原位，不随侧栏收起而跳动）。
	toggleX := max(bar.Left+10, 82)
	toggle := ui.ButtonBase(c.Key("tb-sidebar-toggle")).Absolute().
		Left(toggleX).Top(topY).Size(demoTopBarH, demoTopBarH).Radius(demoTopBarH / 2).Center().
		Cursor(ui.CursorPointer).Tooltip("收起/展开侧栏")
	applyPillButton(toggle, s, t, ui.Color{})
	toggleIcon := kit.IconPanelLeftClose
	if s.collapsed {
		toggleIcon = kit.IconPanelLeftOpen
	}
	toggle.Children(func() {
		kit.AppIcon(c, toggleIcon, 15, t.Text, toggle.Hovered())
	})
	if toggle.Clicked() {
		s.collapsed = !s.collapsed
	}

	// 2. 内容区左上角：当前项目与分支独立胶囊。
	projX := max(contentLeft+12, toggleX+demoTopBarH+10)
	proj := ui.ButtonBase(c.Key("tb-project")).Absolute().Left(projX).Top(topY).
		Height(demoTopBarH).Padding(0, 13).Gap(6).Radius(demoTopBarH / 2).
		AlignItems(ui.Center).Cursor(ui.CursorPointer)
	applyPillButton(proj, s, t, menuTint(t, s.openMenu == "project"))
	proj.Children(func() {
		kit.AppIcon(c, kit.IconFolder, 13, t.Accent, proj.Hovered())
		ui.Text(c, "JAgent").FontSize(kit.TextSmall).FontWeight(600).TextColor(t.Text).SingleLine()
		ui.Text(c, "· master").FontSize(kit.TextMeta).TextColor(t.TextMuted).SingleLine()
	})
	if proj.Clicked() {
		toggleMenu(s, "project")
	}

	// 3. 顶部居中：一整颗干净的液态玻璃长胶囊（直边轮廓，无粘连）。
	ui.Row(c).Absolute().Left(contentLeft).Right(contentRight).Top(topY).Justify(ui.Center).PassThrough().Children(func() {
		glassCapsuleContainer(c, s, demoTopBarH, func() {
			const itemH = demoTopBarH - 6
			// 材质对比切换。
			modeLabel := "✦ 液态玻璃"
			if s.mode == modeFrost {
				modeLabel = "◻ 当前磨砂"
			}
			mBtn := ui.ButtonBase(c.Key("tb-mode")).Height(itemH).Padding(0, 11).Radius(itemH / 2).
				AlignItems(ui.Center).Cursor(ui.CursorPointer).Tooltip("一键对照 Apple Liquid Glass 与当前磨砂")
			mBtn.Background(kit.HoverFilmTint(mBtn, t, t.Accent.Alpha(0.14)))
			mBtn.Children(func() {
				ui.Text(c, modeLabel).FontSize(kit.TextSmall).FontWeight(600).TextColor(t.Accent).SingleLine()
			})
			if mBtn.Clicked() {
				if s.mode == modeLiquid {
					s.mode = modeFrost
				} else {
					s.mode = modeLiquid
				}
			}

			// 通透度档位（仅 Liquid Glass 模式显示）。
			if s.mode == modeLiquid {
				clarityNames := []string{"标准", "清透", "水晶"}
				cBtn := ui.ButtonBase(c.Key("tb-clarity")).Height(itemH).Padding(0, 10).Radius(itemH / 2).
					AlignItems(ui.Center).Cursor(ui.CursorPointer).Tooltip("切换 Liquid Glass 通透度（Regular / Clarity / Clear）")
				cBtn.Background(kit.HoverFilmTint(cBtn, t, ui.Color{}))
				cBtn.Children(func() {
					ui.Text(c, "质感："+clarityNames[s.clarity]).FontSize(kit.TextSmall).FontWeight(500).TextColor(t.Text).SingleLine()
				})
				if cBtn.Clicked() {
					s.clarity = (s.clarity + 1) % 3
				}
			}

			// 对话页 / 落地页切换。
			viewLabel := "对话页"
			if s.landing {
				viewLabel = "落地页"
			}
			vBtn := ui.ButtonBase(c.Key("tb-view")).Height(itemH).Padding(0, 10).Radius(itemH / 2).
				AlignItems(ui.Center).Cursor(ui.CursorPointer).Tooltip("切换对话页与空会话落地页")
			vBtn.Background(kit.HoverFilmTint(vBtn, t, ui.Color{}))
			vBtn.Children(func() {
				ui.Text(c, viewLabel).FontSize(kit.TextSmall).FontWeight(500).TextColor(t.Text).SingleLine()
			})
			if vBtn.Clicked() {
				s.landing = !s.landing
			}

			// 亮色 / 暗色切换。
			thBtn := ui.ButtonBase(c.Key("tb-theme")).Size(itemH, itemH).Radius(itemH / 2).Center().
				Cursor(ui.CursorPointer).Tooltip("切换亮色 / 暗色外观")
			thBtn.Background(kit.HoverFilmTint(thBtn, t, ui.Color{}))
			thBtn.Children(func() {
				kit.AppIcon(c, kit.IconSun, 15, t.Text, thBtn.Hovered())
			})
			if thBtn.Clicked() {
				s.toggleTheme()
			}
		})
	})

	// 4. 右上角：一整颗紧凑的液态玻璃胶囊，内含终端与右侧栏开关。
	rightX := float32(14)
	ui.Row(c).Absolute().Right(rightX).Top(topY).AlignItems(ui.Center).Children(func() {
		glassCapsuleContainer(c, s, demoTopBarH, func() {
			const itemH = demoTopBarH - 6
			termBtn := ui.ButtonBase(c.Key("tb-term")).Size(itemH, itemH).Radius(itemH / 2).Center().
				Cursor(ui.CursorPointer).Tooltip("切换悬浮终端")
			termColor := t.TextMuted
			termBase := ui.Color{}
			if s.termOpen {
				termColor = t.Accent
				termBase = t.Accent.Alpha(0.14)
			}
			termBtn.Background(kit.HoverFilmTint(termBtn, t, termBase))
			termBtn.Children(func() {
				kit.AppIcon(c, kit.IconTerminal, 15, termColor, termBtn.Hovered())
			})
			if termBtn.Clicked() {
				s.termOpen = !s.termOpen
			}

			railBtn := ui.ButtonBase(c.Key("tb-rail")).Size(itemH, itemH).Radius(itemH / 2).Center().
				Cursor(ui.CursorPointer).Tooltip("切换悬浮右侧栏")
			railIcon, railColor := kit.IconPanelRightOpen, t.TextMuted
			railBase := ui.Color{}
			if s.railOpen {
				railIcon, railColor = kit.IconPanelRightClose, t.Accent
				railBase = t.Accent.Alpha(0.14)
			}
			railBtn.Background(kit.HoverFilmTint(railBtn, t, railBase))
			railBtn.Children(func() {
				kit.AppIcon(c, railIcon, 15, railColor, railBtn.Hovered())
			})
			if railBtn.Clicked() {
				s.railOpen = !s.railOpen
			}
		})
	})
}

// chatContent 渲染全高滚动对话区：上下预留充足留白，使消息滚动时完整穿过顶部和底部液态玻璃。
func chatContent(s *demoState, c *ui.Context, titleH float32) {
	bottomPad := float32(204)
	if s.termOpen {
		bottomPad += demoTermH + 16
	}
	topPad := titleH + 46

	ui.Scroll(c.Key("chat-scroll")).Fill().
		Padding(topPad, 28, bottomPad, 28).
		ScrollbarInsets(topPad, 0, bottomPad).
		Children(func() {
			ui.Column(c).FillWidth().MaxWidth(768).Margin(0, ui.Auto).Gap(18).Children(func() {
				for i, msg := range s.messages {
					if msg.Role == "user" {
						userBubble(s, c, i, msg)
					} else {
						assistantBlock(s, c, i, msg)
					}
				}
			})
		})
}

// userBubble 绘制用户消息气泡：Liquid Glass 下用玫瑰轻染玻璃，带引用胶囊。
func userBubble(s *demoState, c *ui.Context, idx int, msg demoMsg) {
	t := c.Theme()
	ui.Column(c).FillWidth().AlignItems(ui.End).Gap(4).Children(func() {
		bubble := ui.Column(c.Key(fmt.Sprintf("umsg-%d", idx))).MaxWidth(560).
			Padding(11, 15).Gap(7).Radius(18)
		tint := t.Accent.Alpha(0.18)
		if t.Dark {
			tint = t.Accent.Alpha(0.24)
		}
		if s.mode == modeLiquid {
			bubble.Material(glass.Glass{Style: glass.Regular, Tint: tint, Clarity: 0.35})
		} else {
			bubble.Background(t.Surface.Mix(t.Accent, 0.20).Alpha(0.88)).Border(1, t.Accent.Alpha(0.32))
		}
		bubble.Children(func() {
			if len(msg.Mentions) > 0 {
				ui.Row(c).Gap(5).Wrap().Children(func() {
					for _, m := range msg.Mentions {
						mentionChip(c, t, m)
					}
				})
			}
			ui.Text(c, msg.Text).FontSize(kit.TextBody).TextColor(t.Text).LineHeight(1.55)
		})
		ui.Row(c).Gap(8).Padding(0, 4).Children(func() {
			kit.ChatAction(c, "复制", true)
			kit.ChatAction(c, "编辑", true)
		})
	})
}

func mentionChip(c *ui.Context, t *ui.Theme, m demoMention) {
	col := t.Accent
	switch m.Kind {
	case "file":
		if t.Dark {
			col = ui.Hex("#5eead4")
		} else {
			col = ui.Hex("#0d9488")
		}
	case "skill":
		if t.Dark {
			col = ui.Hex("#7dd3fc")
		} else {
			col = ui.Hex("#0284c7")
		}
	}
	alpha := float32(0.13)
	if t.Dark {
		alpha = 0.20
	}
	ui.Row(c).Padding(2, 7).Radius(7).Background(col.Alpha(alpha)).AlignItems(ui.Center).Children(func() {
		ui.Text(c, m.Label).FontSize(kit.TextMeta).FontWeight(500).TextColor(col).SingleLine()
	})
}

// assistantBlock 渲染助手回复：可折叠工作过程、工具卡、子代理行、正文、代码块与速率底栏。
func assistantBlock(s *demoState, c *ui.Context, idx int, msg demoMsg) {
	t := c.Theme()
	ui.Column(c).FillWidth().Gap(10).Children(func() {
		if msg.HasWork {
			// 折叠工作过程段头。
			hdr := ui.ButtonBase(c.Key("work-hdr")).Height(26).Padding(0, 8).Gap(6).Radius(13).
				AlignSelf(ui.Start).AlignItems(ui.Center).Cursor(ui.CursorPointer)
			hdr.Background(kit.HoverFilmTint(hdr, t, ui.Color{}))
			hdr.Children(func() {
				kit.AppIcon(c, kit.IconSparkles, 13, t.Accent, hdr.Hovered())
				ui.Text(c, "已读取 2 个文件，已委派 1 个子代理").FontSize(kit.TextSmall).FontWeight(500).TextColor(t.TextMuted)
				kit.AppIcon(c, kit.IconChevronDown, 11, t.TextMuted, hdr.Hovered())
			})
			if hdr.Clicked() {
				s.workOpen = !s.workOpen
			}

			if s.workOpen {
				// 思考预览行。
				th := ui.ButtonBase(c.Key("think-hdr")).FillWidth().Padding(6, 10).Gap(8).Radius(12).
					AlignItems(ui.Center).Justify(ui.Start).Cursor(ui.CursorPointer)
				th.Background(kit.HoverFilmTint(th, t, ui.Color{}))
				th.Children(func() {
					kit.AppIcon(c, kit.IconBrain, 13, t.TextMuted, th.Hovered())
					ui.Text(c, "思考").FontSize(kit.TextSmall).FontWeight(600).TextColor(t.TextMuted)
					ui.Text(c, "分析 HoleGlassMaterial 与 Apple Liquid Glass 浮岛架构的空间层次差异…").
						FontSize(kit.TextSmall).TextColor(t.TextMuted).Grow(1).SingleLine().Ellipsis("…")
				})
				if th.Clicked() {
					s.thinkOpen = !s.thinkOpen
				}
				if s.thinkOpen {
					ui.Box(c).FillWidth().Padding(8, 12).Radius(10).
						Background(t.Surface.Alpha(0.28)).Children(func() {
						ui.Text(c, "JAgent 当前通过 HoleGlassMaterial 在整窗磨砂上挖洞，侧栏与顶栏都是零圆角平面。换成 macOS 26 Liquid Glass 后，核心视觉特征是浮岛轮廓、曲率边缘折射（lens rim）与 glass.Group 胶囊融合。").
							FontSize(kit.TextSmall).TextColor(t.TextMuted).LineHeight(1.55)
					})
				}

				// 工具调用玻璃卡。
				toolCard := ui.Column(c.Key("tool-card")).FillWidth().Padding(10, 12).Gap(8).Radius(16)
				if s.mode == modeLiquid {
					toolCard.Material(s.glassSpec(ui.Color{}, false))
				} else {
					toolCard.Background(t.Surface.Alpha(0.55)).Border(1, t.Border.Alpha(0.6))
				}
				toolCard.Children(func() {
					row := ui.ButtonBase(c.Key("tool-toggle")).FillWidth().Height(22).Gap(7).
						AlignItems(ui.Center).Justify(ui.Start).Cursor(ui.CursorPointer)
					row.Children(func() {
						kit.AppIcon(c, kit.IconFileText, 13, t.TextMuted, row.Hovered())
						ui.Text(c, "读取").FontSize(kit.TextSmall).FontWeight(600).TextColor(t.Text)
						ui.Text(c, "internal/ui/kit/frost.go").FontSize(kit.TextSmall).TextColor(t.Accent).Grow(1).SingleLine()
						kit.AppIcon(c, kit.IconCircleCheck, 13, t.Success, false)
						kit.AppIcon(c, kit.IconChevronDown, 11, t.TextMuted, row.Hovered())
					})
					if row.Clicked() {
						s.toolOpen = !s.toolOpen
					}
					if s.toolOpen {
						ui.Box(c).FillWidth().Padding(8, 10).Radius(10).
							Background(t.Background.Alpha(0.45)).Children(func() {
							ui.Text(c, "已定位 FrostMaterial (blur=18..30) 与 HoleGlassMaterial，可无损对照 MyGo plugins/glass.Glass。").
								FontSize(kit.TextMeta).TextColor(t.TextMuted).LineHeight(1.45)
						})
					}
				})

				// 子代理行（点开右侧悬浮导轨查看）。
				sub := ui.ButtonBase(c.Key("subagent-row")).FillWidth().Height(32).Padding(0, 10).Gap(7).
					Radius(14).AlignItems(ui.Center).Justify(ui.Start).Cursor(ui.CursorPointer)
				sub.Background(kit.HoverFilmTint(sub, t, ui.Color{}))
				sub.Children(func() {
					kit.AppIcon(c, kit.IconSparkles, 14, t.Accent, sub.Hovered())
					ui.Text(c, "UI Researcher").FontSize(kit.TextSmall).FontWeight(600).TextColor(t.Accent)
					ui.Text(c, "梳理 MyGo plugins/glass 着色器与融合胶囊参数").
						FontSize(kit.TextSmall).TextColor(t.Text).Grow(1).SingleLine().Ellipsis("…")
					kit.AppIcon(c, kit.IconCircleCheck, 13, t.Success, false)
				})
				if sub.Clicked() {
					s.railOpen = true
					s.railTab = 2
				}
			}
		}

		// 正文。
		ui.Text(c, msg.Text).FontSize(kit.TextBody).TextColor(t.Text).LineHeight(1.62)

		// 代码块卡片。
		if msg.CodeBody != "" {
			codeCard := ui.Column(c.Key(fmt.Sprintf("code-%d", idx))).FillWidth().Radius(16).Padding(10, 14).Gap(8)
			if s.mode == modeLiquid {
				codeCard.Material(glass.Glass{Style: glass.Regular, Clarity: 0.4})
			} else {
				codeCard.Background(t.Surface.Alpha(0.65)).Border(1, t.Border.Alpha(0.6))
			}
			codeCard.Children(func() {
				ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
					ui.Text(c, msg.CodeLang).FontSize(kit.TextMeta).FontWeight(600).TextColor(t.TextMuted)
					ui.Spacer(c)
					kit.ChatAction(c, "Copy", true)
				})
				ui.Text(c, msg.CodeBody).FontSize(kit.TextSmall).Font("SF Mono, Menlo, monospace").
					TextColor(t.Text).LineHeight(1.5)
			})
		}

		if msg.Rate != "" {
			ui.Text(c, msg.Rate).FontSize(kit.TextMeta).TextColor(t.TextMuted)
		}
	})
}

// landingContent 渲染空会话落地页：居中时段问候、融合项目胶囊与液态玻璃输入卡。
func landingContent(s *demoState, c *ui.Context, titleH float32) {
	t := c.Theme()
	ui.Column(c).Fill().Padding(titleH+24, 28, 36, 28).Children(func() {
		ui.Spacer(c).Grow(1)
		ui.Column(c).FillWidth().MaxWidth(768).Margin(0, ui.Auto).Gap(16).Children(func() {
			ui.Text(c, "午安，今天想做点什么？").FontSize(kit.TextDisplay).FontWeight(600).
				TextColor(t.Text).LineHeight(1.25).FillWidth().TextAlign(ui.Center)

			// 项目胶囊与分支徽标（彼此独立，干净留白，不粘连）。
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				p := ui.ButtonBase(c.Key("land-proj")).Height(28).Padding(0, 11).Gap(5).Radius(14).
					AlignItems(ui.Center).Cursor(ui.CursorPointer)
				applyPillButton(p, s, t, menuTint(t, s.openMenu == "project"))
				p.Children(func() {
					kit.AppIcon(c, kit.IconFolder, 13, t.Accent, p.Hovered())
					ui.Text(c, "JAgent").FontSize(kit.TextSmall).FontWeight(500).TextColor(t.Text).SingleLine()
					kit.AppIcon(c, kit.IconChevronDown, 10, t.TextMuted, p.Hovered())
				})
				if p.Clicked() {
					toggleMenu(s, "project")
				}

				br := ui.Row(c).Height(28).Padding(0, 10).Radius(14).Center().
					Background(t.SurfaceHover.Alpha(0.28))
				br.Children(func() {
					ui.Text(c, "master").FontSize(kit.TextMeta).TextColor(t.TextMuted).SingleLine()
				})
			})

			composerCard(s, c)
		})
		ui.Spacer(c).Grow(1)
	})
}

// bottomDock 固定在对话区底部：上方是融合活动胶囊，中间是悬浮液态玻璃输入卡，下方可选悬浮终端。
func bottomDock(s *demoState, c *ui.Context, contentLeft, contentRight float32) {
	ui.Column(c).Absolute().Left(contentLeft + 24).Right(contentRight + 24).Bottom(14).
		Gap(10).AlignItems(ui.Center).PassThrough().Children(func() {
		activityPills(s, c)
		composerCard(s, c)
		if s.termOpen {
			floatingTerminal(s, c)
		}
	})
}

// activityPills 渲染输入卡上方的三颗独立液态玻璃状态胶囊（待办、文件变更、活跃工作）。
func activityPills(s *demoState, c *ui.Context) {
	t := c.Theme()
	independentGlassRow(c, s, 8, func(pill func(ui.Element, float32, ui.Color) ui.Element) {
		p1 := pill(ui.ButtonBase(c.Key("act-todo")).Height(28).Padding(0, 11).Gap(6).
			AlignItems(ui.Center).Cursor(ui.CursorPointer), 14, ui.Color{})
		p1.Children(func() {
			kit.AppIcon(c, kit.IconListCheck, 13, t.Accent, p1.Hovered())
			ui.Text(c, "处理中 2/4").FontSize(kit.TextMeta).FontWeight(500).TextColor(t.Text).SingleLine()
		})
		if p1.Clicked() {
			toggleMenu(s, "activity")
		}

		p2 := pill(ui.ButtonBase(c.Key("act-files")).Height(28).Padding(0, 11).Gap(6).
			AlignItems(ui.Center).Cursor(ui.CursorPointer), 14, ui.Color{})
		p2.Children(func() {
			kit.AppIcon(c, kit.IconFileText, 13, t.TextMuted, p2.Hovered())
			ui.Text(c, "3 个文件变更").FontSize(kit.TextMeta).FontWeight(500).TextColor(t.Text).SingleLine()
			ui.Text(c, "+148").FontSize(kit.TextMeta).FontWeight(600).TextColor(t.Success).SingleLine()
			ui.Text(c, "−32").FontSize(kit.TextMeta).FontWeight(600).TextColor(t.Danger).SingleLine()
		})
		if p2.Clicked() {
			s.railOpen = true
			s.railTab = 0
		}

		p3 := pill(ui.ButtonBase(c.Key("act-live")).Height(28).Padding(0, 11).Gap(6).
			AlignItems(ui.Center).Cursor(ui.CursorPointer), 14, ui.Color{})
		p3.Children(func() {
			kit.AppIcon(c, kit.IconSparkles, 13, t.Accent, p3.Hovered())
			ui.Text(c, "2 个活跃工作").FontSize(kit.TextMeta).FontWeight(500).TextColor(t.Text).SingleLine()
		})
		if p3.Clicked() {
			toggleMenu(s, "activity")
		}
	})
}

// composerCard 渲染液态玻璃输入卡：大圆角雕塑感表面 + 可交互按压膨大的液态玻璃按钮。
func composerCard(s *demoState, c *ui.Context) {
	t := c.Theme()
	rad := float32(28)
	if s.mode == modeFrost {
		rad = 24
	}
	card := ui.Column(c.Key("demo-composer")).WidthPercent(100).MaxWidth(768).
		Padding(14, 16, 11, 16).Gap(8).Radius(rad)
	applySurface(card, s, t, 30, ui.Color{})

	card.Children(func() {
		// 多行输入框（纯展示，支持输入体验）。
		input := ui.TextArea(c.Key("demo-input"), &s.draft).FillWidth().Height(54).
			Padding(4, 2).Placeholder("输入消息体验液态玻璃输入卡，按发送追加模拟消息…")
		input.Background(ui.Transparent).Border(0, ui.Transparent)

		// 底部工具条。
		perms := []string{"请求批准", "替我审批", "完全访问"}
		models := []string{"Claude 4 · 深度", "Gemini 3 Pro · 中度", "GPT-5 · 简单"}
		ui.Row(c).FillWidth().Height(32).Gap(8).AlignItems(ui.Center).Children(func() {
			// 左侧：加号圆钮 + 权限胶囊。
			plus := ui.ButtonBase(c.Key("cmp-plus")).Size(30, 30).Radius(15).Center().
				Cursor(ui.CursorPointer).Tooltip("添加附件、技能或语音通话")
			applyPillButton(plus, s, t, menuTint(t, s.openMenu == "plus"))
			plus.Children(func() {
				kit.AppIcon(c, kit.IconPlus, 14, t.Text, plus.Hovered())
			})
			if plus.Clicked() {
				toggleMenu(s, "plus")
			}

			perm := ui.ButtonBase(c.Key("cmp-perm")).Height(28).Padding(0, 10).Gap(5).Radius(14).
				AlignItems(ui.Center).Cursor(ui.CursorPointer)
			permTint := menuTint(t, s.openMenu == "permission")
			if s.permIdx == 2 {
				permTint = t.Warning.Alpha(0.20)
			}
			applyPillButton(perm, s, t, permTint)
			perm.Children(func() {
				kit.AppIcon(c, kit.PermissionIcon(s.permIdx), 13, t.TextMuted, perm.Hovered())
				ui.Text(c, perms[s.permIdx]).FontSize(kit.TextMeta).FontWeight(500).TextColor(t.Text).SingleLine()
				kit.AppIcon(c, kit.IconChevronDown, 10, t.TextMuted, perm.Hovered())
			})
			if perm.Clicked() {
				toggleMenu(s, "permission")
			}

			ui.Spacer(c)

			// 右侧：上下文小圆点 + 模型胶囊 + 极光语音圆钮 + 玫瑰染色液态发送钮。
			ctxBtn := ui.ButtonBase(c.Key("cmp-ctx")).Height(28).Padding(0, 9).Gap(5).Radius(14).
				AlignItems(ui.Center).Cursor(ui.CursorPointer).Tooltip("上下文用量")
			applyPillButton(ctxBtn, s, t, ui.Color{})
			ctxBtn.Children(func() {
				kit.AppIcon(c, kit.IconCircleDotDashed, 13, t.TextMuted, ctxBtn.Hovered())
				ui.Text(c, "28%").FontSize(kit.TextMeta).TextColor(t.TextMuted).SingleLine()
			})

			mod := ui.ButtonBase(c.Key("cmp-model")).Height(28).Padding(0, 10).Gap(5).Radius(14).
				AlignItems(ui.Center).Cursor(ui.CursorPointer)
			applyPillButton(mod, s, t, menuTint(t, s.openMenu == "model"))
			mod.Children(func() {
				kit.AppIcon(c, kit.IconLightbulb, 13, t.Accent, mod.Hovered())
				ui.Text(c, models[s.modelIdx]).FontSize(kit.TextMeta).FontWeight(500).TextColor(t.Text).SingleLine()
				kit.AppIcon(c, kit.IconChevronDown, 10, t.TextMuted, mod.Hovered())
			})
			if mod.Clicked() {
				toggleMenu(s, "model")
			}

			// 极光语音按钮（保留 JAgent 的柔粉→冰青标识色）。
			mic := ui.ButtonBase(c.Key("cmp-mic")).Size(30, 30).Radius(15).Center().
				Cursor(ui.CursorPointer).Tooltip("语音输入（演示）")
			mic.LinearGradient(ui.LinearGradient{
				Angle: 135,
				Stops: []ui.GradientStop{
					{Color: ui.Hex("#f472b6"), At: 0},
					{Color: ui.Hex("#38bdf8"), At: 1},
				},
			}).Border(1, ui.RGBA(255, 255, 255, 0.65))
			mic.Children(func() {
				kit.AppIcon(c, kit.IconMic, 14, ui.RGB(255, 255, 255), mic.Hovered())
			})

			// 发送按钮：Liquid Glass 下用高饱和玫瑰 Tint + Interactive 按压膨大。
			send := ui.ButtonBase(c.Key("cmp-send")).Size(30, 30).Radius(15).Center().
				Cursor(ui.CursorPointer).Tooltip("发送模拟消息")
			if s.mode == modeLiquid {
				send.Material(glass.Glass{Tint: t.Accent, Interactive: true})
			} else {
				send.Background(t.Accent)
			}
			send.Children(func() {
				kit.AppIcon(c, kit.IconSend, 14, ui.RGB(255, 255, 255), send.Hovered())
			})
			if send.Clicked() {
				s.sendMock()
			}
		})
	})
}

// floatingTerminal 渲染输入卡下方的悬浮液态玻璃终端卡。
func floatingTerminal(s *demoState, c *ui.Context) {
	t := c.Theme()
	term := ui.Column(c.Key("demo-terminal")).WidthPercent(100).MaxWidth(768).Height(demoTermH).
		Padding(10, 14).Gap(8).Radius(20)
	applySurface(term, s, t, 24, ui.Color{})
	term.Children(func() {
		ui.Row(c).FillWidth().Height(24).Gap(6).AlignItems(ui.Center).Children(func() {
			kit.AppIcon(c, kit.IconTerminal, 14, t.Accent, false)
			ui.Text(c, "终端").FontSize(kit.TextSmall).FontWeight(600).TextColor(t.Text)
			ui.Text(c, "~/CodeProjects/JAgent").FontSize(kit.TextMeta).TextColor(t.TextMuted).Grow(1).SingleLine()
			cl := ui.ButtonBase(c.Key("term-close")).Size(22, 22).Radius(11).Center().Cursor(ui.CursorPointer)
			cl.Background(kit.HoverFilmTint(cl, t, ui.Color{}))
			cl.Children(func() { kit.AppIcon(c, kit.IconX, 12, t.TextMuted, cl.Hovered()) })
			if cl.Clicked() {
				s.termOpen = false
			}
		})
		ui.Divider(c)
		ui.Text(c, "$ go run ./cmd/liquidglass-demo\n"+
			"  [mygo/glass] shader: macOS 26 Liquid Glass (refraction=1.5, rim=hairline)\n"+
			"  [demo] mode=liquid  clarity=0.55  surface=floating-islands\n"+
			"$ _").
			FontSize(kit.TextSmall).Font("SF Mono, Menlo, monospace").TextColor(t.Text).LineHeight(1.55)
	})
}

// floatingRail 渲染右侧悬浮液态玻璃导轨：顶部与左侧栏对齐，避免与右上角按钮重叠。
func floatingRail(s *demoState, c *ui.Context, islandTop, panelW, railW, shown float32) {
	t := c.Theme()
	outer := ui.Box(c).Absolute().Right(0).Top(0).Bottom(0).Clip().Opacity(shown)
	if s.mode == modeLiquid {
		outer.Right(demoInset).Top(islandTop).Bottom(demoInset).Width(railW)
	} else {
		outer.Width(railW)
	}
	outer.Children(func() {
		panel := ui.Column(c.Key("demo-rail-panel")).Absolute().Right(0).Top(0).Bottom(0).Width(panelW).
			Padding(14, 14, 14, 14).Gap(10)
		if s.mode == modeLiquid {
			panel.Radius(demoIslandR)
			applySurface(panel, s, t, 20, ui.Color{})
		} else {
			panel.Padding(56, 14, 14, 14)
		}
		panel.Children(func() {
			// 标签栏（分段胶囊，滑动水滴透镜，无粘连）。
			demoSegmented(c, "rail-tabs", &s.railTab, s, "frost.go", "终端", "子代理")

			ui.Divider(c)

			switch s.railTab {
			case 0:
				railFilesContent(s, c, t)
			case 1:
				ui.Text(c, "$ git status -sb\n## master\n?? cmd/liquidglass-demo/\n\n$ go tool mygo vet .\nOK (0 issues)").
					FontSize(kit.TextSmall).Font("SF Mono, Menlo, monospace").TextColor(t.Text).LineHeight(1.6)
			case 2:
				ui.Column(c).FillWidth().Gap(10).Children(func() {
					ui.Text(c, "UI Researcher · 只读过程").FontSize(kit.TextSmall).FontWeight(600).TextColor(t.Accent)
					ui.Text(c, "• 扫描 internal/ui/kit/frost.go：发现仅调用了 glass.Blur，未启用 glass.Glass。\n"+
						"• 读取 MyGo plugins/glass：原生支持 macOS 26 透镜折射、Clarity、Interactive 膨大与 glass.Group 融合。\n"+
						"• 建议：移除整窗挖洞层，将侧栏、右栏、输入卡、顶栏胶囊升级为悬浮液态玻璃岛。").
						FontSize(kit.TextSmall).TextColor(t.Text).LineHeight(1.6)
				})
			}
		})
	})
}

func railFilesContent(s *demoState, c *ui.Context, t *ui.Theme) {
	files := []string{
		"internal/ui/kit/frost.go",
		"internal/ui/kit/panepill.go",
		"internal/ui/kit/scene.go",
		"internal/ui/root/root.go",
		"internal/ui/composer/composer.go",
	}
	ui.Column(c).FillWidth().Grow(1).Gap(8).Children(func() {
		for _, f := range files {
			f := f
			active := s.selectedRow == f
			row := ui.ButtonBase(c.Key("rf-"+f)).FillWidth().Height(26).Padding(0, 8).Gap(6).
				Radius(10).AlignItems(ui.Center).Justify(ui.Start).Cursor(ui.CursorPointer)
			if active {
				row.Background(t.Accent.Alpha(0.15))
			} else {
				row.Background(kit.HoverFilmTint(row, t, ui.Color{}))
			}
			row.Children(func() {
				kit.AppIcon(c, kit.IconFileText, 12, t.TextMuted, row.Hovered())
				ui.Text(c, f).FontSize(kit.TextMeta).TextColor(t.Text).SingleLine().Ellipsis("…")
			})
			if row.Clicked() {
				s.selectedRow = f
			}
		}
		ui.Divider(c)
		ui.Text(c, "// 预览："+s.selectedRow+"\n"+
			"package kit\n\n"+
			"// 切换为 Apple Liquid Glass：\n"+
			"func LiquidSurface(el ui.Element) ui.Element {\n"+
			"    return el.Material(glass.Glass{\n"+
			"        Style:   glass.Regular,\n"+
			"        Clarity: 0.55,\n"+
			"    })\n"+
			"}").FontSize(kit.TextMeta).Font("SF Mono, Menlo, monospace").TextColor(t.TextMuted).LineHeight(1.55)
	})
}

// demoOverlays 渲染点击加号/权限/模型/活动胶囊与设置时出现的液态玻璃浮层。
func demoOverlays(s *demoState, c *ui.Context, contentLeft, contentRight float32) {
	t := c.Theme()

	// 点击任意空白背景可关闭小浮层。
	if s.openMenu != "" {
		scrim := ui.Box(c.Key("menu-scrim")).Absolute().Left(0).Top(0).Right(0).Bottom(0)
		if scrim.Clicked() {
			s.openMenu = ""
		}

		pop := ui.Column(c.Key("demo-popover")).Absolute().Width(272).Padding(10).Gap(4).Radius(20)
		switch s.openMenu {
		case "project":
			pop.Left(contentLeft + 18).Top(56)
		case "plus":
			pop.Left(contentLeft + 44).Bottom(140)
		case "permission":
			pop.Left(contentLeft + 88).Bottom(140)
		case "model":
			pop.Right(contentRight + 72).Bottom(140)
		case "activity":
			pop.Left(contentLeft + 180).Bottom(178).Width(320)
		}
		applyDialog(pop, s, t)
		pop.Children(func() {
			switch s.openMenu {
			case "plus":
				menuItem(c, t, kit.IconPaperclip, "添加文件", "选择图片或代码作为附件", func() { s.openMenu = "" })
				menuItem(c, t, kit.IconSparkles, "插入技能", "引用 $mygo 等工作区技能", func() { s.openMenu = "" })
				menuItem(c, t, kit.IconBlocks, "MCP 服务器", "打开 MCP 配置", func() { s.openMenu = ""; s.settings = true })
				ui.Divider(c).Margin(4, 2)
				menuItem(c, t, kit.IconPhone, "语音通话", "进入实时液态玻璃通话浮层", func() { s.openMenu = "" })
			case "permission":
				opts := []struct{ title, desc string }{
					{"请求批准", "执行写文件与命令前先询问"},
					{"替我审批", "低风险操作自动放行"},
					{"完全访问", "全权执行所有工具调用"},
				}
				for i, o := range opts {
					i, o := i, o
					menuItem(c, t, kit.PermissionIcon(i), o.title, o.desc, func() {
						s.permIdx = i
						s.openMenu = ""
					})
				}
			case "model":
				models := []string{"Claude 4 · 深度", "Gemini 3 Pro · 中度", "GPT-5 · 简单"}
				for i, name := range models {
					i, name := i, name
					menuItem(c, t, kit.IconLightbulb, name, "演示模型选项", func() {
						s.modelIdx = i
						s.openMenu = ""
					})
				}
			case "project":
				menuItem(c, t, kit.IconFolder, "JAgent", "~/CodeProjects/JAgent", func() { s.openMenu = "" })
				menuItem(c, t, kit.IconMessageSquareDot, "不选择项目", "进入独立聊天沙箱", func() { s.openMenu = "" })
			case "activity":
				ui.Text(c, "本会话活跃任务").FontSize(kit.TextSmall).FontWeight(600).TextColor(t.Text).Padding(2, 6)
				menuItem(c, t, kit.IconCircleCheck, "检查 MyGo glass 着色器", "已完成", func() {})
				menuItem(c, t, kit.IconCircleDotDashed, "构建 Apple Liquid Glass 演示", "进行中", func() {})
				menuItem(c, t, kit.IconClockFading, "对比浅色/暗色可读性", "待处理", func() {})
			}
		})
	}

	// 液态玻璃设置弹窗（背板不压暗，严格遵守 JAgent 设计契约）。
	if s.settings {
		scrim := ui.Box(c.Key("settings-scrim")).Absolute().Left(0).Top(0).Right(0).Bottom(0)
		if scrim.Clicked() {
			s.settings = false
		}
		ui.Box(c).Absolute().Left(0).Top(0).Right(0).Bottom(0).Center().PassThrough().Children(func() {
			dlg := ui.Row(c.Key("demo-settings")).Size(720, 480).Radius(26).Clip()
			applyDialog(dlg, s, t)
			dlg.Children(func() {
				// 左列导航。
				sections := []string{"液态玻璃参数", "外观", "工作区", "模型", "语音", "MCP"}
				ui.Column(c).Width(190).FillHeight().Padding(16, 12).Gap(4).
					Background(t.Surface.Alpha(0.16)).Children(func() {
					ui.Row(c).FillWidth().AlignItems(ui.Center).MarginBottom(8).Children(func() {
						ui.Text(c, "设置").FontSize(kit.TextHeading).FontWeight(600).TextColor(t.Text).MarginLeft(6)
						ui.Spacer(c)
						cl := ui.ButtonBase(c.Key("set-close")).Size(26, 26).Radius(13).Center().Cursor(ui.CursorPointer)
						cl.Background(kit.HoverFilmTint(cl, t, ui.Color{}))
						cl.Children(func() { kit.AppIcon(c, kit.IconX, 13, t.TextMuted, cl.Hovered()) })
						if cl.Clicked() {
							s.settings = false
						}
					})
					for i, sec := range sections {
						i, sec := i, sec
						row := ui.ButtonBase(c.Key(fmt.Sprintf("set-nav-%d", i))).FillWidth().Height(32).
							Padding(0, 10).Radius(16).AlignItems(ui.Center).Justify(ui.Start).Cursor(ui.CursorPointer)
						if s.settingsIx == i {
							if s.mode == modeLiquid {
								row.Material(s.glassSpec(t.Accent.Alpha(0.20), true))
							} else {
								row.Background(t.Accent.Alpha(0.16))
							}
						} else {
							row.Background(kit.HoverFilmTint(row, t, ui.Color{}))
						}
						row.Children(func() {
							ui.Text(c, sec).FontSize(kit.TextSmall).FontWeight(500).TextColor(t.Text)
						})
						if row.Clicked() {
							s.settingsIx = i
						}
					}
				})

				// 右列内容。
				ui.Column(c).Grow(1).FillHeight().Padding(24).Gap(16).Children(func() {
					ui.Text(c, "Apple Liquid Glass 参数实验").FontSize(kit.TextSection).FontWeight(600).TextColor(t.Text)
					ui.Text(c, "这扇弹窗本身也由 MyGo 原生 Liquid Glass 着色器绘制。你可以切换不同材质方案，观察边缘曲率折射与高光刃边：").
						FontSize(kit.TextSmall).TextColor(t.TextMuted).LineHeight(1.55)

					demoSegmented(c, "set-mode-seg", &s.mode, s, "Apple Liquid Glass", "JAgent 当前磨砂")
					demoSegmented(c, "set-clarity-seg", &s.clarity, s, "标准 Regular", "清透 Clarity 0.55", "水晶 Clear")
					thTrack := demoSegmented(c, "set-theme-seg", &s.themeIdx, s, "亮色外观", "暗色外观")
					if thTrack.Changed() {
						s.setDark(s.themeIdx == 1)
					}
				})
			})
		})
	}
}

func menuItem(c *ui.Context, t *ui.Theme, icon kit.Icon, title, desc string, onClick func()) {
	row := ui.ButtonBase(c.Key("mi-"+title)).FillWidth().Padding(7, 10).Gap(9).Radius(12).
		AlignItems(ui.Center).Justify(ui.Start).Cursor(ui.CursorPointer)
	row.Background(kit.HoverFilmTint(row, t, ui.Color{}))
	row.Children(func() {
		kit.AppIcon(c, icon, 14, t.Accent, row.Hovered())
		ui.Column(c).Grow(1).Gap(1).Children(func() {
			ui.Text(c, title).FontSize(kit.TextSmall).FontWeight(500).TextColor(t.Text).SingleLine()
			if desc != "" {
				ui.Text(c, desc).FontSize(kit.TextMeta).TextColor(t.TextMuted).SingleLine().Ellipsis("…")
			}
		})
	})
	if row.Clicked() {
		onClick()
	}
}

func toggleMenu(s *demoState, name string) {
	if s.openMenu == name {
		s.openMenu = ""
	} else {
		s.openMenu = name
	}
}

func menuTint(t *ui.Theme, open bool) ui.Color {
	if !open {
		return ui.Color{}
	}
	return t.Accent.Alpha(0.18)
}
