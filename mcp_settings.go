package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

// 设置对话框的 MCP 分区：服务器列表与编辑器。列表的开关直接启停服务器；
// 编辑器分「格式化」与「JSON」两个视图，共用同一份配置并实时互通。

// mcpPairRow 是环境变量或 Headers 的一行草稿。ID 只用于跨帧保持输入焦点，
// 不写进配置。
type mcpPairRow struct {
	ID    int
	Key   string
	Value string
}

// mcpPaneTransition 是列表与编辑器之间的转场：旧页先退，新页再进，避免
// 两页的文字叠在一起。退出比进入短，方向相反，读起来像翻下一页。
var mcpPaneTransition = ui.ElementTransition{
	Duration:     220 * time.Millisecond,
	ExitDuration: 140 * time.Millisecond,
	Enter:        &ui.Motion{X: 8, Opacity: 0},
	Exit:         &ui.Motion{X: -8, Opacity: 0},
	AfterExits:   true,
}

const (
	mcpJSONExampleStdio = `{
  "mcpServers": {
    "my-server": {
      "command": "npx",
      "args": ["-y", "<MCP_SERVER_PACKAGE>"],
      "env": {
        "KEY": "value"
      }
    }
  }
}`

	mcpJSONExampleHTTP = `{
  "mcpServers": {
    "remote-server": {
      "type": "http",
      "url": "https://mcp.example.com/mcp",
      "headers": {
        "Authorization": "Bearer <TOKEN>"
      }
    }
  }
}`
)

func (a *app) mcpSettings(c *ui.Context) {
	transition := mcpPaneTransition
	transition.Duration = a.motionDuration(transition.Duration)
	transition.ExitDuration = a.motionDuration(transition.ExitDuration)
	if a.mcpEditor < 0 || a.mcpEditor >= len(a.mcpServers) {
		ui.Box(c).Key("mcp-list").FillWidth().FillHeight().
			Transition(transition).Children(func() {
			a.mcpServerList(c)
		})
		return
	}
	ui.Box(c).Key("mcp-editor").FillWidth().FillHeight().
		Transition(transition).Children(func() {
		a.mcpServerEditor(c, a.mcpEditor)
	})
}

// mcpServerList 是 MCP 分区的主页面：说明、服务器列表和新增入口。
func (a *app) mcpServerList(c *ui.Context) {
	t := c.Theme()
	ui.Text(c, "MCP").FontSize(textSection).FontWeight(600).TextColor(t.Text)
	ui.Text(c, "服务器在本机运行，拥有与应用相同的权限。只添加你信任的服务器。").
		FontSize(textSmall).TextColor(t.TextMuted).MarginTop(2)

	if len(a.mcpServers) == 0 {
		ui.Column(c).FillWidth().Grow(1).AlignItems(ui.Center).Justify(ui.Center).
			Gap(8).Children(func() {
			ui.Box(c).Size(52, 52).Radius(26).Center().
				Background(t.Accent.Alpha(0.12)).Children(func() {
				appIcon(c, iconBlocks, 22, t.Accent, false)
			})
			ui.Text(c, "还没有 MCP 服务器").FontSize(textBody).FontWeight(500).
				TextColor(t.Text).MarginTop(2).Center()
			ui.Text(c, "添加后，模型会在下一轮请求里看到它提供的工具。").
				FontSize(textMeta).TextColor(t.TextMuted).MaxWidth(300).Center()
			if configButton(c, "添加服务器", configPrimary, false).MarginTop(8).Clicked() {
				a.addMCPServer()
			}
		})
		a.mcpConfigFoot(c)
		return
	}

	statuses := a.mcpStatuses()
	ui.Scroll(c).FillWidth().Grow(1).MarginTop(14).Children(func() {
		group := ui.Column(c).FillWidth().Radius(radiusCard).
			Border(1, t.Border.Alpha(0.45)).
			Background(t.Surface.Alpha(0.18)).Clip()
		group.Children(func() {
			for i := range a.mcpServers {
				if i > 0 {
					ui.Box(c).FillWidth().Height(1).Background(t.Border.Alpha(0.35))
				}
				a.mcpServerRow(c, i, mcpStatusAt(statuses, i, a.mcpServers[i]))
			}
			ui.Box(c).FillWidth().Height(1).Background(t.Border.Alpha(0.35))
			a.mcpAddRow(c)
		})
	})
	a.mcpConfigFoot(c)
}

// mcpConfigFoot 是列表底部的配置文件说明。
func (a *app) mcpConfigFoot(c *ui.Context) {
	t := c.Theme()
	path := a.configFile
	if path == "" {
		path = "~/.jagent/config.json"
	}
	ui.Text(c, "配置文件："+path+"（明文保存 Headers 与环境变量）").
		FontSize(textMeta).TextColor(t.TextMuted).MarginTop(10).
		SingleLine().Ellipsis("…").Tooltip(path)
}

// mcpServerRow 是列表中的一个服务器：状态点、名称与传输、单行状态、行内
// 开关。开关是独立控件，点它不会打开编辑器。
func (a *app) mcpServerRow(c *ui.Context, i int, status mcpServerStatus) {
	t := c.Theme()
	cfg := &a.mcpServers[i]
	name := strings.TrimSpace(cfg.Name)
	if name == "" {
		name = "未命名服务器"
	}
	row := ui.Row(c).FillWidth().Height(60).Padding(0, 14, 0, 14).Gap(11).
		AlignItems(ui.Center)
	row.Background(hoverTint(row, ui.Color{}, t.SurfaceHover.Alpha(0.42)))

	row.Children(func() {
		open := ui.ButtonBase(c.Key(fmt.Sprintf("mcp-open-%d", i))).Grow(1).
			FillHeight().Gap(11).AlignItems(ui.Center).
			Label(name).Cursor(ui.CursorPointer)
		open.Children(func() {
			dot := ui.Box(c).Size(8, 8).Radius(4).Shrink(0).
				Background(mcpStateColor(status, t))
			if status.Enabled && status.State == mcpConnecting && motionEnabled {
				pulse := dot.Loop("mcp-pulse", 1400*time.Millisecond, ui.Bounce(ui.EaseInOut))
				dot.Background(mcpStateColor(status, t).Alpha(0.45 + 0.45*pulse))
			}
			ui.Column(c).Grow(1).Gap(2).Children(func() {
				ui.Row(c).Gap(7).AlignItems(ui.Center).Children(func() {
					color := t.Text
					if !cfg.Enabled {
						color = t.TextMuted
					}
					ui.Text(c, name).FontSize(textSmall).FontWeight(500).TextColor(color).
						SingleLine().Ellipsis("…")
					ui.Text(c, mcpTransportLabel(cfg.Transport)).FontSize(textMeta).
						TextColor(t.TextMuted).Padding(2, 6).Radius(5).
						Background(t.SurfaceHover.Alpha(0.45)).SingleLine()
				})
				meta, color := mcpRowMeta(status, t)
				ui.Text(c, meta).FontSize(textMeta).TextColor(color).SingleLine().
					Ellipsis("…").Tooltip(meta)
			})
			appIcon(c, iconChevronDown, 11, t.TextMuted, row.Hovered()).Rotate(-90)
		})
		if open.Clicked() {
			a.openMCPServer(i)
		}
		if ui.Switch(c.Key(fmt.Sprintf("mcp-enabled-%d", i)), &cfg.Enabled).Changed() {
			a.saveConfig()
			a.reloadMCP()
		}
	})
}

// mcpRowMeta 返回列表行的单行状态与颜色：状态、工具数与错误压在同一行，
// 不再用第二行重复同一个含义。
func mcpRowMeta(status mcpServerStatus, t *ui.Theme) (string, ui.Color) {
	if !status.Enabled {
		return "已停用", t.TextMuted
	}
	switch status.State {
	case mcpReady:
		meta := "已连接"
		if status.Tools > 0 {
			meta += fmt.Sprintf(" · %d 个工具", status.Tools)
		}
		return meta, t.TextMuted
	case mcpConnecting:
		return "正在连接…", t.Warning
	case mcpFailed:
		meta := "连接失败"
		if status.Error != "" && status.Error != "已停用" {
			meta += " · " + status.Error
		}
		return meta, t.Danger
	case mcpUnconfigured:
		return "未配置 · 填写命令或 URL", t.TextMuted
	}
	return "未连接", t.TextMuted
}

// mcpStateColor 返回状态圆点的颜色。
func mcpStateColor(status mcpServerStatus, t *ui.Theme) ui.Color {
	if !status.Enabled {
		return t.TextMuted.Alpha(0.45)
	}
	switch status.State {
	case mcpReady:
		return t.Success
	case mcpFailed:
		return t.Danger
	case mcpConnecting:
		return t.Warning
	case mcpUnconfigured:
		return t.TextMuted.Alpha(0.6)
	}
	return t.TextMuted.Alpha(0.55)
}

// mcpAddRow 是列表末尾的新增入口。
func (a *app) mcpAddRow(c *ui.Context) {
	t := c.Theme()
	b := ui.ButtonBase(c.Key("mcp-add")).FillWidth().Height(44).
		Padding(0, 14).Gap(7).AlignItems(ui.Center).Justify(ui.Start).
		Label("添加服务器").Cursor(ui.CursorPointer)
	b.Background(hoverTint(b, ui.Color{}, t.SurfaceHover.Alpha(0.35)))
	b.Children(func() {
		color := t.TextMuted
		if b.Hovered() {
			color = t.Accent
		}
		appIcon(c, iconPlus, 11, color, b.Hovered())
		ui.Text(c, "添加服务器").FontSize(textSmall).FontWeight(500).TextColor(color)
	})
	if b.Clicked() {
		a.addMCPServer()
	}
}

// mcpStatusAt 让行在管理器尚未跟上刚添加的服务器时仍能绘制：配置说明它
// 是什么，状态说明它进行到哪一步。
func mcpStatusAt(statuses []mcpServerStatus, i int, cfg mcpServerConfig) mcpServerStatus {
	if i < len(statuses) {
		return statuses[i]
	}
	state := mcpIdle
	text := ""
	if cfg.Enabled && !mcpServerConfigured(cfg) {
		state = mcpUnconfigured
		text = "填写命令或 URL"
	}
	return mcpServerStatus{
		Name:      cfg.Name,
		Enabled:   cfg.Enabled,
		Transport: mcpTransportLabel(cfg.Transport),
		State:     state,
		Error:     text,
	}
}

// mcpStatusFor 返回编辑器当前服务器的状态，并把缺字段的服务器标成未配置。
func (a *app) mcpStatusFor(i int) mcpServerStatus {
	srv := a.mcpServers[i]
	status := mcpStatusAt(a.mcpStatuses(), i, srv)
	if status.State == mcpIdle && status.Enabled && !mcpServerConfigured(srv) {
		status.State = mcpUnconfigured
		status.Error = "填写命令或 URL"
	}
	return status
}

// mcpServerEditor 编辑一个服务器；视图区可滚动，操作栏固定在底部。
func (a *app) mcpServerEditor(c *ui.Context, i int) {
	ui.Column(c).FillWidth().FillHeight().Children(func() {
		a.mcpEditorHeader(c, i)
		a.mcpViewSwitch(c, i)
		status := a.mcpStatusFor(i)
		if status.State == mcpFailed && status.Error != "" && status.Error != "已停用" {
			a.mcpErrorStrip(c, status.Error)
		}
		ui.Scroll(c).FillWidth().Grow(1).MarginTop(2).Children(func() {
			if a.mcpView == 1 {
				a.mcpJSONView(c, i)
			} else {
				a.mcpFormattedView(c, i)
			}
		})
		a.mcpEditorFooter(c, i)
	})
}

// mcpEditorHeader 是编辑器顶部：返回、名称、状态徽标和启用开关。
func (a *app) mcpEditorHeader(c *ui.Context, i int) {
	t := c.Theme()
	srv := &a.mcpServers[i]
	name := strings.TrimSpace(srv.Name)
	if name == "" {
		name = "MCP 服务器"
	}
	status := a.mcpStatusFor(i)
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
		back := ui.ButtonBase(c.Key("mcp-back")).Size(26, 26).Radius(13).Center().
			Label("返回").Tooltip("返回").Cursor(ui.CursorPointer)
		back.Background(hoverTint(back, ui.Color{}, t.SurfaceHover.Alpha(0.5)))
		back.Children(func() {
			appIcon(c, iconChevronDown, 13, t.TextMuted, back.Hovered()).Rotate(90)
		})
		if back.Clicked() {
			a.closeMCPServer()
		}
		ui.Text(c, name).FontSize(textHeading).FontWeight(600).TextColor(t.Text).
			Grow(1).SingleLine().Ellipsis("…")
		a.mcpStatusChip(c, status)
		ui.Text(c, "启用").FontSize(textMeta).TextColor(t.TextMuted)
		if ui.Switch(c.Key("mcp-editor-enabled"), &srv.Enabled).Changed() {
			a.saveConfig()
			a.reloadMCP()
		}
	})
}

// mcpStatusChip 是名称旁的状态徽标。
func (a *app) mcpStatusChip(c *ui.Context, status mcpServerStatus) {
	t := c.Theme()
	label, color := "未连接", t.TextMuted
	switch {
	case !status.Enabled:
		label, color = "已停用", t.TextMuted
	case status.State == mcpReady:
		label, color = "已连接", t.Success
	case status.State == mcpConnecting:
		label, color = "连接中…", t.Warning
	case status.State == mcpFailed:
		label, color = "连接失败", t.Danger
	case status.State == mcpUnconfigured:
		label, color = "未配置", t.TextMuted
	}
	ui.Row(c).Height(20).Padding(0, 7).Radius(6).Gap(5).AlignItems(ui.Center).
		Background(color.Alpha(0.12)).Children(func() {
		ui.Box(c).Size(6, 6).Radius(3).Background(color)
		ui.Text(c, label).FontSize(textMeta).FontWeight(500).TextColor(color).SingleLine()
	})
}

// mcpErrorStrip 在连接失败时把错误放在名称下面，而不是藏在提示里。
func (a *app) mcpErrorStrip(c *ui.Context, message string) {
	t := c.Theme()
	ui.Row(c).FillWidth().Padding(7, 10).Radius(8).Gap(7).AlignItems(ui.Center).
		Background(t.Danger.Alpha(0.12)).MarginTop(10).Children(func() {
		appIcon(c, iconCircleAlert, 13, t.Danger, false)
		ui.Text(c, message).FontSize(textMeta).TextColor(t.Danger).LineHeight(1.4)
	})
}

// mcpViewSwitch 是「格式化 / JSON」两层视图的切换。
func (a *app) mcpViewSwitch(c *ui.Context, i int) {
	if a.slidingSegmented(c, "mcp-view", &a.mcpView, "格式化", "JSON").
		Width(168).MarginTop(10).Changed() && a.mcpView == 1 {
		// 进入 JSON 时以配置为准，丢掉上次没解析成功的草稿。
		a.refreshMCPJSON(a.mcpServers[i])
	}
}

// mcpFormattedView 是结构化字段视图。
func (a *app) mcpFormattedView(c *ui.Context, i int) {
	t := c.Theme()
	srv := &a.mcpServers[i]

	ui.Text(c, "连接").FontSize(textMeta).TextColor(t.TextMuted).MarginTop(12)
	card := ui.Column(c).FillWidth().Padding(13, 14).Gap(11).Radius(radiusCard).
		Border(1, t.Border.Alpha(0.45)).Background(t.Surface.Alpha(0.18))
	card.Children(func() {
		ui.Row(c).FillWidth().Gap(12).AlignItems(ui.End).Children(func() {
			ui.Column(c).Grow(1).Gap(4).Children(func() {
				configLabel(c, "名称")
				if in := configInput(c, "mcp-name", "名称", "例如 filesystem", &srv.Name); in.Changed() {
					a.saveConfig()
					a.refreshMCPJSON(*srv)
				}
			})
			ui.Column(c).Width(156).Gap(4).Children(func() {
				configLabel(c, "传输")
				if a.slidingSegmented(c, "mcp-transport", &a.mcpTransport, "stdio", "HTTP").
					Width(156).Changed() {
					a.applyMCPDrafts(srv)
					a.saveConfig()
					a.refreshMCPJSON(*srv)
				}
			})
		})

		if a.mcpTransport == 1 {
			a.mcpHTTPFields(c, srv)
		} else {
			a.mcpStdioFields(c, srv)
		}
	})

	if a.mcpTransport == 0 {
		ui.Text(c, "参数按数组逐项传递；相对路径以工作区为目录。").
			FontSize(textMeta).TextColor(t.TextMuted).MarginTop(8)
	}
}

// mcpStdioFields 是本地服务器的命令、参数与环境变量。
func (a *app) mcpStdioFields(c *ui.Context, srv *mcpServerConfig) {
	ui.Column(c).FillWidth().Gap(4).Children(func() {
		configLabel(c, "命令")
		if in := configInput(c, "mcp-command", "命令", "绝对路径优先，例如 /opt/homebrew/bin/npx", &srv.Command); in.Changed() {
			a.saveConfig()
			a.refreshMCPJSON(*srv)
		}
	})
	ui.Column(c).FillWidth().Gap(4).Children(func() {
		configLabel(c, "参数")
		a.mcpArgsRow(c, srv)
	})
	a.mcpPairsField(c, &a.mcpEnvRows, "环境变量", "KEY", "VALUE", "添加变量", func() {
		a.applyMCPDrafts(srv)
		a.saveConfig()
		a.refreshMCPJSON(*srv)
	})
}

// mcpHTTPFields 是远程服务器的 URL 与 Headers。
func (a *app) mcpHTTPFields(c *ui.Context, srv *mcpServerConfig) {
	ui.Column(c).FillWidth().Gap(4).Children(func() {
		configLabel(c, "URL")
		if in := configInput(c, "mcp-url", "URL", "https://example.com/mcp", &srv.URL); in.Changed() {
			a.saveConfig()
			a.refreshMCPJSON(*srv)
		}
	})
	a.mcpPairsField(c, &a.mcpHeaderRows, "Headers", "Name", "Value", "添加 Header", func() {
		a.applyMCPDrafts(srv)
		a.saveConfig()
		a.refreshMCPJSON(*srv)
	})
}

// mcpArgsRow 是一行参数：每个参数一颗可删除的标签，末尾输入框回车或点
// 加号添加。参数保持为数组项，带空格的一个参数不会被拆开。
func (a *app) mcpArgsRow(c *ui.Context, srv *mcpServerConfig) {
	t := c.Theme()
	row := ui.Row(c).FillWidth().Wrap().Gap(5).AlignItems(ui.Center)
	row.Children(func() {
		for idx := range a.mcpArgs {
			idx := idx
			arg := a.mcpArgs[idx]
			chip := ui.Row(c).Height(22).Padding(0, 3, 0, 7).Radius(5).Gap(3).
				AlignItems(ui.Center).Background(t.SurfaceHover.Alpha(0.55)).
				Border(1, t.Border.Alpha(0.5))
			chip.Children(func() {
				ui.Text(c, arg).Font("SF Mono, Menlo, monospace").
					FontSize(textMeta).TextColor(t.Text).SingleLine().MaxWidth(240).
					Ellipsis("…").Tooltip(arg)
				del := ui.ButtonBase(c.Key(fmt.Sprintf("mcp-arg-del-%d", idx))).
					Size(15, 15).Radius(3).Center().Label("删除参数").
					Tooltip("删除参数").Cursor(ui.CursorPointer)
				del.Background(hoverTint(del, ui.Color{}, t.Danger.Alpha(0.14)))
				del.Children(func() {
					color := t.TextMuted
					if del.Hovered() {
						color = t.Danger
					}
					appIcon(c, iconX, 8, color, del.Hovered())
				})
				if del.Clicked() {
					a.mcpArgs = append(a.mcpArgs[:idx], a.mcpArgs[idx+1:]...)
					a.applyMCPDrafts(srv)
					a.saveConfig()
					a.refreshMCPJSON(*srv)
				}
			})
		}
		in := mcpSmallInput(c, "mcp-arg-input", "新参数", "添加参数后回车", &a.mcpArgInput).
			Width(150)
		if in.Submitted() {
			a.addMCPArg(srv)
		}
		add := ui.ButtonBase(c.Key("mcp-arg-add")).Size(24, 24).Radius(12).Center().
			Label("添加参数").Tooltip("添加参数").Cursor(ui.CursorPointer)
		add.Background(hoverTint(add, ui.Color{}, t.SurfaceHover.Alpha(0.5)))
		add.Children(func() {
			color := t.TextMuted
			if add.Hovered() {
				color = t.Accent
			}
			appIcon(c, iconPlus, 11, color, add.Hovered())
		})
		if add.Clicked() {
			a.addMCPArg(srv)
		}
	})
}

func (a *app) addMCPArg(srv *mcpServerConfig) {
	value := strings.TrimSpace(a.mcpArgInput)
	if value == "" {
		return
	}
	value = strings.Trim(value, `"'`)
	a.mcpArgs = append(a.mcpArgs, value)
	a.mcpArgInput = ""
	a.applyMCPDrafts(srv)
	a.saveConfig()
	a.refreshMCPJSON(*srv)
}

// mcpPairsField 是一组键值行，环境变量与 Headers 共用。
func (a *app) mcpPairsField(c *ui.Context, rows *[]mcpPairRow, label, keyHint, valueHint, addLabel string, changed func()) {
	t := c.Theme()
	ui.Column(c).FillWidth().Gap(4).Children(func() {
		configLabel(c, label)
		ui.Column(c).FillWidth().Gap(6).Children(func() {
			for idx := range *rows {
				idx := idx
				list := *rows
				row := list[idx]
				ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
					keyIn := mcpSmallInput(c, fmt.Sprintf("mcp-pair-key-%d", row.ID), keyHint, keyHint, &list[idx].Key).
						Width(160)
					valIn := mcpSmallInput(c, fmt.Sprintf("mcp-pair-val-%d", row.ID), valueHint, valueHint, &list[idx].Value).
						Grow(1)
					if keyIn.Changed() || valIn.Changed() {
						changed()
					}
					del := ui.ButtonBase(c.Key(fmt.Sprintf("mcp-pair-del-%d", row.ID))).
						Size(22, 22).Radius(6).Center().Label("移除").
						Tooltip("移除").Cursor(ui.CursorPointer)
					del.Background(hoverTint(del, ui.Color{}, t.Danger.Alpha(0.12)))
					del.Children(func() {
						color := t.TextMuted
						if del.Hovered() {
							color = t.Danger
						}
						appIcon(c, iconX, 9, color, del.Hovered())
					})
					if del.Clicked() {
						if len(*rows) > 1 {
							*rows = append((*rows)[:idx], (*rows)[idx+1:]...)
						} else {
							(*rows)[idx].Key, (*rows)[idx].Value = "", ""
						}
						changed()
					}
				})
			}
			add := ui.ButtonBase(c.Key("mcp-pair-add")).Height(22).Padding(0, 5).
				Radius(6).Gap(4).AlignItems(ui.Center).Justify(ui.Start).
				Label(addLabel).Cursor(ui.CursorPointer)
			add.Background(hoverTint(add, ui.Color{}, t.SurfaceHover.Alpha(0.35)))
			add.Children(func() {
				color := t.TextMuted
				if add.Hovered() {
					color = t.Accent
				}
				appIcon(c, iconPlus, 9, color, add.Hovered())
				ui.Text(c, addLabel).FontSize(textMeta).TextColor(color).SingleLine()
			})
			if add.Clicked() {
				*rows = append(*rows, mcpPairRow{ID: a.newMCPPairID()})
			}
		})
	})
}

// mcpJSONView 是整份服务器配置的 JSON 视图。修改合法即回写格式化视图；
// 非法时只提示错误，保留上一次合法配置。
func (a *app) mcpJSONView(c *ui.Context, i int) {
	t := c.Theme()
	srv := &a.mcpServers[i]
	ui.Text(c, "JSON").FontSize(textMeta).TextColor(t.TextMuted).MarginTop(12)
	area := ui.TextArea(c.Key("mcp-json"), &a.mcpJSONText).FillWidth().Height(140).
		Padding(7, 9).Radius(8).Font("SF Mono, Menlo, monospace").
		Background(t.Surface.Alpha(0.35)).Border(1, t.Border.Alpha(0.7)).
		Label("MCP JSON").Placeholder("在此编辑服务器的 JSON")
	if a.mcpJSONBad {
		area.Border(1, t.Danger.Alpha(0.8))
	}
	if area.Changed() {
		a.applyMCPJSONText(srv)
	}
	if a.mcpJSONNote != "" {
		color := t.TextMuted
		if a.mcpJSONBad {
			color = t.Danger
		}
		ui.Text(c, a.mcpJSONNote).FontSize(textMeta).TextColor(color).
			MarginTop(6).LineHeight(1.45)
	}
	ui.Text(c, "示例").FontSize(textMeta).TextColor(t.TextMuted).MarginTop(12)
	example := mcpJSONExampleStdio
	if a.mcpTransport == 1 {
		example = mcpJSONExampleHTTP
	}
	ui.Text(c, example).Font("SF Mono, Menlo, monospace").FontSize(textMeta).
		TextColor(t.TextMuted).LineHeight(1.4).MarginTop(4)
}

// mcpEditorFooter 是编辑器底部的固定操作栏。
func (a *app) mcpEditorFooter(c *ui.Context, i int) {
	t := c.Theme()
	if i < 0 || i >= len(a.mcpServers) {
		return
	}
	srv := &a.mcpServers[i]
	ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).MarginTop(10).Children(func() {
		label := "删除服务器"
		if a.mcpConfirm {
			label = "确认删除"
		}
		del := ui.ButtonBase(c.Key("mcp-delete")).Height(26).Padding(0, 9).
			Radius(13).Label(label).Cursor(ui.CursorPointer)
		if a.mcpConfirm {
			del.Background(t.Danger)
		} else {
			del.Background(hoverTint(del, ui.Color{}, t.Danger.Alpha(0.10)))
		}
		del.Children(func() {
			color := t.Danger
			if a.mcpConfirm {
				color = t.AccentText
			}
			ui.Text(c, label).FontSize(textSmall).FontWeight(500).TextColor(color).SingleLine()
		})
		if del.Clicked() {
			if a.mcpConfirm {
				a.removeMCPServer(i)
			} else {
				a.mcpConfirm = true
			}
		}
		ui.Spacer(c)
		if configButton(c, "重新连接", configPrimary, false).Clicked() {
			a.applyMCPDrafts(srv)
			a.saveConfig()
			a.reloadMCP()
		}
	})
}

// mcpSmallInput 是键值行与参数输入使用的紧凑输入框。
func mcpSmallInput(c *ui.Context, key, label, placeholder string, value *string) ui.Element {
	t := c.Theme()
	in := ui.TextInputBase(c.Key(key), value).
		Height(28).Padding(3, 8).Radius(7).
		Background(t.Surface.Alpha(0.35)).Border(1, t.Border.Alpha(0.7)).
		Placeholder(placeholder).Label(label)
	if in.Focused() {
		in.Border(1, t.Accent.Alpha(0.8))
	}
	return in
}

// openMCPServer 用服务器值填充编辑器草稿。
func (a *app) openMCPServer(i int) {
	if i < 0 || i >= len(a.mcpServers) {
		return
	}
	a.mcpEditor = i
	a.mcpConfirm = false
	a.mcpView = 0
	a.fillMCPDrafts(a.mcpServers[i], true)
}

// fillMCPDrafts 从服务器值重建传输选择、参数与键值行。withJSON 为真时
// 同时生成 JSON 文本，用于打开编辑器；解析 JSON 回写时保留用户正在编辑
// 的文本。
func (a *app) fillMCPDrafts(srv mcpServerConfig, withJSON bool) {
	a.mcpTransport = 0
	if strings.EqualFold(srv.Transport, "http") {
		a.mcpTransport = 1
	}
	a.mcpArgs = append([]string(nil), srv.Args...)
	a.mcpArgInput = ""
	a.mcpEnvRows = a.mcpPairRows(srv.Env)
	a.mcpHeaderRows = a.mcpPairRows(srv.Headers)
	if withJSON {
		a.refreshMCPJSON(srv)
	}
}

func (a *app) closeMCPServer() {
	a.mcpEditor = -1
	a.mcpConfirm = false
	a.mcpView = 0
	a.mcpJSONNote = ""
	a.mcpJSONBad = false
	a.mcpArgs = nil
	a.mcpArgInput = ""
	a.mcpEnvRows = nil
	a.mcpHeaderRows = nil
}

// addMCPServer 追加一个本地服务器并打开它。
func (a *app) addMCPServer() {
	a.mcpServers = append(a.mcpServers, mcpServerConfig{
		Name:      "新服务器",
		Enabled:   true,
		Transport: "stdio",
	})
	a.saveConfig()
	a.openMCPServer(len(a.mcpServers) - 1)
}

// removeMCPServer 删除一个服务器并重新连接其余的。
func (a *app) removeMCPServer(i int) {
	if i < 0 || i >= len(a.mcpServers) {
		return
	}
	a.mcpServers = append(a.mcpServers[:i], a.mcpServers[i+1:]...)
	a.closeMCPServer()
	a.saveConfig()
	a.reloadMCP()
}

// applyMCPDrafts 把编辑器中的传输方式、参数与键值行写回服务器。
func (a *app) applyMCPDrafts(srv *mcpServerConfig) {
	if a.mcpTransport == 1 {
		srv.Transport = "http"
	} else {
		srv.Transport = "stdio"
	}
	srv.Args = append([]string(nil), a.mcpArgs...)
	srv.Env = mcpMapFromRows(a.mcpEnvRows)
	srv.Headers = mcpMapFromRows(a.mcpHeaderRows)
}

// refreshMCPJSON 用配置生成 JSON 视图的文本。
func (a *app) refreshMCPJSON(srv mcpServerConfig) {
	a.mcpJSONText = mcpJSONText(srv)
	a.mcpJSONNote = ""
	a.mcpJSONBad = false
}

// applyMCPJSONText 解析 JSON 视图并回写配置；失败时只记录错误。
func (a *app) applyMCPJSONText(srv *mcpServerConfig) {
	servers, err := parseMCPJSON(a.mcpJSONText)
	if err != nil {
		a.mcpJSONNote, a.mcpJSONBad = err.Error(), true
		return
	}
	if len(servers) != 1 {
		a.mcpJSONNote, a.mcpJSONBad = "JSON 视图一次只编辑一个服务器", true
		return
	}
	parsed := servers[0]
	cfg := mcpServerConfig{}
	parsed.apply(&cfg)
	if !parsed.NameSet {
		cfg.Name = srv.Name
	}
	if !parsed.EnabledSet {
		cfg.Enabled = srv.Enabled
	}
	*srv = cfg
	a.fillMCPDrafts(*srv, false)
	a.saveConfig()
	a.mcpJSONNote = ""
	a.mcpJSONBad = false
}

// mcpPairRows 把配置里的映射摊成有序行；没有值时给一行空行，输入框才能
// 出现。
func (a *app) mcpPairRows(values map[string]string) []mcpPairRow {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	rows := make([]mcpPairRow, 0, max(1, len(keys)))
	for _, key := range keys {
		rows = append(rows, mcpPairRow{
			ID:    a.newMCPPairID(),
			Key:   key,
			Value: values[key],
		})
	}
	if len(rows) == 0 {
		rows = append(rows, mcpPairRow{ID: a.newMCPPairID()})
	}
	return rows
}

func (a *app) newMCPPairID() int {
	a.mcpNextPairID++
	return a.mcpNextPairID
}

// mcpMapFromRows 把键值行收回映射，空键忽略。
func mcpMapFromRows(rows []mcpPairRow) map[string]string {
	out := map[string]string{}
	for _, row := range rows {
		key := strings.TrimSpace(row.Key)
		if key != "" {
			out[key] = row.Value
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// mcpJSONText 按官方 mcpServers 结构生成 JSON：stdio 用 command/args/env，
// HTTP 用 type/url/headers；短参数数组保持一行。
func mcpJSONText(srv mcpServerConfig) string {
	name := strings.TrimSpace(srv.Name)
	if name == "" {
		name = "mcp-server"
	}
	var fields []string
	if strings.EqualFold(strings.TrimSpace(srv.Transport), "http") {
		fields = append(fields, `      "type": "http"`)
		fields = append(fields, `      "url": `+mcpJSONQuote(srv.URL))
		if len(srv.Headers) > 0 {
			fields = append(fields, `      "headers": `+mcpJSONMap(srv.Headers, "      "))
		}
	} else {
		fields = append(fields, `      "command": `+mcpJSONQuote(srv.Command))
		if len(srv.Args) > 0 {
			fields = append(fields, `      "args": `+mcpJSONArray(srv.Args, "      "))
		}
		if len(srv.Env) > 0 {
			fields = append(fields, `      "env": `+mcpJSONMap(srv.Env, "      "))
		}
	}
	return "{\n  \"mcpServers\": {\n    " + mcpJSONQuote(name) + ": {\n" +
		strings.Join(fields, ",\n") + "\n    }\n  }\n}"
}

func mcpJSONQuote(value string) string {
	b, err := json.Marshal(value)
	if err != nil {
		return `""`
	}
	return string(b)
}

func mcpJSONArray(values []string, indent string) string {
	parts := make([]string, len(values))
	for i, value := range values {
		parts[i] = mcpJSONQuote(value)
	}
	inline := "[" + strings.Join(parts, ", ") + "]"
	if len(inline) <= 72 {
		return inline
	}
	return "[\n" + indent + "  " + strings.Join(parts, ",\n"+indent+"  ") + "\n" + indent + "]"
}

func mcpJSONMap(values map[string]string, indent string) string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	lines := make([]string, len(keys))
	for i, key := range keys {
		lines[i] = indent + "  " + mcpJSONQuote(key) + ": " + mcpJSONQuote(values[key])
	}
	return "{\n" + strings.Join(lines, ",\n") + "\n" + indent + "}"
}

// mcpJSONServer 是识别出的一个服务器。
type mcpJSONServer struct {
	Name       string
	Transport  string
	Command    string
	Args       []string
	Env        map[string]string
	URL        string
	Headers    map[string]string
	Enabled    bool
	NameSet    bool
	EnabledSet bool
}

// apply 把识别结果写进配置。
func (s mcpJSONServer) apply(dst *mcpServerConfig) {
	dst.Name = s.Name
	dst.Transport = s.Transport
	dst.Command = s.Command
	dst.Args = append([]string(nil), s.Args...)
	dst.Env = cloneMCPMap(s.Env)
	dst.URL = s.URL
	dst.Headers = cloneMCPMap(s.Headers)
	dst.Enabled = s.Enabled
}

// parseMCPJSON 识别常见 MCP 配置：单个服务器对象、{"mcpServers": {...}}
// 包装，或 {"<name>": {...}} 映射。HTTP 的 type/transport 别名归一到
// stdio / http，缺省时按 command / url 推断。
func parseMCPJSON(text string) ([]mcpJSONServer, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, errors.New("请粘贴 MCP 服务器 JSON")
	}
	var raw any
	if err := json.Unmarshal([]byte(text), &raw); err != nil {
		return nil, fmt.Errorf("JSON 格式错误：%w", err)
	}
	obj, ok := raw.(map[string]any)
	if !ok {
		return nil, errors.New("需要一个 JSON 对象")
	}
	if servers, ok := obj["mcpServers"].(map[string]any); ok {
		return serversFromJSONMap(servers)
	}
	if looksLikeMCPServer(obj) {
		srv, err := serverFromJSONObject("", obj)
		if err != nil {
			return nil, err
		}
		return []mcpJSONServer{srv}, nil
	}
	return serversFromJSONMap(obj)
}

// looksLikeMCPServer 判断对象本身是不是一个服务器，而不是名称到服务器的
// 映射。
func looksLikeMCPServer(obj map[string]any) bool {
	for _, key := range []string{"command", "url", "serverUrl", "type", "transport", "args", "env", "headers"} {
		if _, ok := obj[key]; ok {
			return true
		}
	}
	return false
}

func serversFromJSONMap(m map[string]any) ([]mcpJSONServer, error) {
	out := make([]mcpJSONServer, 0, len(m))
	for name, value := range m {
		obj, ok := value.(map[string]any)
		if !ok {
			continue
		}
		srv, err := serverFromJSONObject(name, obj)
		if err != nil {
			return nil, fmt.Errorf("%s：%w", name, err)
		}
		out = append(out, srv)
	}
	if len(out) == 0 {
		return nil, errors.New("没有找到可识别的 MCP 服务器")
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func serverFromJSONObject(fallbackName string, obj map[string]any) (mcpJSONServer, error) {
	srv := mcpJSONServer{Name: fallbackName, Enabled: true, NameSet: fallbackName != ""}
	if name, ok := obj["name"].(string); ok {
		if trimmed := strings.TrimSpace(name); trimmed != "" {
			srv.Name = trimmed
		}
		srv.NameSet = true
	}
	if command, ok := obj["command"].(string); ok {
		srv.Command = strings.TrimSpace(command)
	}
	if args, ok := obj["args"]; ok {
		srv.Args = jsonStringList(args)
	}
	if env, ok := obj["env"]; ok {
		srv.Env = jsonStringMap(env)
	}
	for _, key := range []string{"url", "serverUrl"} {
		if u, ok := obj[key].(string); ok && strings.TrimSpace(u) != "" {
			srv.URL = strings.TrimSpace(u)
		}
	}
	if headers, ok := obj["headers"]; ok {
		srv.Headers = jsonStringMap(headers)
	}
	var transport string
	for _, key := range []string{"type", "transport"} {
		if v, ok := obj[key].(string); ok {
			transport = v
			break
		}
	}
	srv.Transport = normalizeMCPTransport(transport, srv.Command, srv.URL)
	if disabled, ok := obj["disabled"].(bool); ok {
		srv.Enabled = !disabled
		srv.EnabledSet = true
	}
	if enabled, ok := obj["enabled"].(bool); ok {
		srv.Enabled = enabled
		srv.EnabledSet = true
	}
	if srv.Name == "" {
		srv.Name = "MCP 服务器"
	}
	switch srv.Transport {
	case "stdio":
		if srv.Command == "" {
			return srv, errors.New("stdio 服务器缺少 command")
		}
	case "http":
		if srv.URL == "" {
			return srv, errors.New("HTTP 服务器缺少 url")
		}
	default:
		return srv, errors.New("缺少 command 或 url")
	}
	return srv, nil
}

func normalizeMCPTransport(raw, command, url string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "http", "streamable-http", "streamablehttp", "sse", "remote":
		return "http"
	case "stdio", "local", "process":
		return "stdio"
	}
	if command != "" {
		return "stdio"
	}
	if url != "" {
		return "http"
	}
	return ""
}

func jsonStringList(value any) []string {
	arr, ok := value.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(arr))
	for _, item := range arr {
		switch v := item.(type) {
		case string:
			out = append(out, v)
		case float64:
			out = append(out, fmt.Sprint(v))
		}
	}
	return out
}

func jsonStringMap(value any) map[string]string {
	m, ok := value.(map[string]any)
	if !ok {
		return nil
	}
	out := make(map[string]string, len(m))
	for key, item := range m {
		if item == nil {
			continue
		}
		out[key] = fmt.Sprint(item)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func cloneMCPMap(values map[string]string) map[string]string {
	if len(values) == 0 {
		return nil
	}
	out := make(map[string]string, len(values))
	for key, value := range values {
		out[key] = value
	}
	return out
}
