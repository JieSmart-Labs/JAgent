package main

import (
	"fmt"
	"sort"
	"strings"

	"github.com/egoist/mygo/ui"
)

// The MCP section of the settings dialog: the server list with its live
// state, and an editor for one server. Fields save as they change; the
// reconnect button applies them to the running clients.

func (a *app) mcpSettings(c *ui.Context) {
	if a.mcpEditor < 0 || a.mcpEditor >= len(a.mcpServers) {
		a.mcpServerList(c)
		return
	}
	a.mcpServerEditor(c, a.mcpEditor)
}

// mcpServerList is the section's home.
func (a *app) mcpServerList(c *ui.Context) {
	t := c.Theme()
	ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
		ui.Text(c, "MCP").FontSize(textSection).FontWeight(600).TextColor(t.Text).Grow(1)
		if configButton(c, "添加服务器", configPrimary, false).Clicked() {
			a.addMCPServer()
		}
	})
	ui.Text(c, "MCP 服务器在你的电脑上运行，拥有与应用相同的权限。只添加你信任的服务器。").
		FontSize(textSmall).TextColor(t.TextMuted).MarginTop(2)
	if len(a.mcpServers) > 0 {
		ui.Text(c, "配置改动后，在服务器页点「重新连接」生效。").
			FontSize(textMeta).TextColor(t.TextMuted)
	}

	statuses := a.mcpStatuses()
	if len(a.mcpServers) == 0 {
		ui.Box(c).FillWidth().Padding(16, 14).Radius(12).MarginTop(14).
			Border(1, t.Border.Alpha(0.5)).Background(t.Surface.Alpha(0.22)).Children(func() {
			ui.Text(c, "还没有 MCP 服务器。点「添加服务器」填写命令或 URL；模型会在下一轮请求里看到它的工具。").
				FontSize(textSmall).TextColor(t.TextMuted)
		})
		return
	}
	ui.Scroll(c).FillWidth().Grow(1).MarginTop(12).Children(func() {
		ui.Column(c).FillWidth().Gap(6).Children(func() {
			for i := range a.mcpServers {
				status := mcpStatusAt(statuses, i, a.mcpServers[i])
				a.mcpServerRow(c, i, status)
			}
		})
	})
}

// mcpStatusAt keeps the row drawing even while the manager has not caught
// up with a just-added server: the config says what it is, the status says
// how far it got.
func mcpStatusAt(statuses []mcpServerStatus, i int, cfg mcpServerConfig) mcpServerStatus {
	if i < len(statuses) {
		return statuses[i]
	}
	return mcpServerStatus{
		Name:      cfg.Name,
		Enabled:   cfg.Enabled,
		Transport: mcpTransportLabel(cfg.Transport),
		State:     mcpIdle,
	}
}

// mcpServerRow is one server in the list.
func (a *app) mcpServerRow(c *ui.Context, i int, status mcpServerStatus) {
	t := c.Theme()
	cfg := a.mcpServers[i]
	name := cfg.Name
	if strings.TrimSpace(name) == "" {
		name = "未命名服务器"
	}
	row := ui.Row(c).FillWidth().Padding(10, 12).Gap(10).Radius(12).AlignItems(ui.Start).
		Cursor(ui.CursorPointer).Border(1, t.Border.Alpha(0.45)).Background(t.Surface.Alpha(0.18))
	if row.Hovered() {
		row.Background(t.SurfaceHover.Alpha(0.45))
	}
	row.Children(func() {
		ui.Box(c).Size(8, 8).Radius(4).Shrink(0).MarginTop(5).Background(mcpStateColor(status, t))
		ui.Column(c).Grow(1).Gap(2).Children(func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, name).FontSize(textSmall).FontWeight(500).TextColor(t.Text).SingleLine().Ellipsis("…")
				ui.Text(c, mcpTransportLabel(cfg.Transport)).FontSize(textMeta).TextColor(t.TextMuted)
				if !cfg.Enabled {
					ui.Text(c, "已停用").FontSize(textMeta).TextColor(t.TextMuted)
				}
			})
			meta := status.State.label()
			if status.Tools > 0 {
				meta += fmt.Sprintf(" · %d 个工具", status.Tools)
			}
			ui.Text(c, meta).FontSize(textMeta).TextColor(t.TextMuted).SingleLine()
			if status.Error != "" && status.Error != "已停用" {
				ui.Text(c, status.Error).FontSize(textMeta).TextColor(t.Danger).SingleLine().Ellipsis("…").Tooltip(status.Error)
			}
		})
		appIcon(c, iconChevronDown, 11, t.TextMuted, row.Hovered()).Rotate(-90)
	})
	if row.Clicked() {
		a.openMCPServer(i)
	}
}

// mcpStateColor is the dot's color.
func mcpStateColor(status mcpServerStatus, t *ui.Theme) ui.Color {
	if !status.Enabled {
		return t.TextMuted.Alpha(0.5)
	}
	switch status.State {
	case mcpReady:
		return ui.Hex("#2f9e68")
	case mcpFailed:
		return t.Danger
	}
	return ui.Hex("#f59e0b")
}

// mcpServerEditor edits one server.
func (a *app) mcpServerEditor(c *ui.Context, i int) {
	t := c.Theme()
	srv := &a.mcpServers[i]

	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
		if configButton(c, "返回", configNeutral, false).Clicked() {
			a.closeMCPServer()
		}
		name := strings.TrimSpace(srv.Name)
		if name == "" {
			name = "MCP 服务器"
		}
		ui.Text(c, name).FontSize(textSection).FontWeight(600).TextColor(t.Text).Grow(1).SingleLine().Ellipsis("…")
	})

	ui.Row(c).FillWidth().Gap(10).MarginTop(14).Children(func() {
		ui.Column(c).Grow(1).Gap(4).Children(func() {
			configLabel(c, "名称")
			if in := configInput(c, "mcp-name", "名称", "例如 filesystem", &srv.Name); in.Changed() {
				a.saveConfig()
			}
		})
		ui.Column(c).Width(120).Gap(4).Children(func() {
			configLabel(c, "启用")
			if ui.Switch(c.Key("mcp-enabled"), &srv.Enabled).Changed() {
				a.saveConfig()
				a.reloadMCP()
			}
		})
	})

	ui.Column(c).FillWidth().Gap(4).MarginTop(10).Children(func() {
		configLabel(c, "传输")
		if ui.Segmented(c.Key("mcp-transport"), &a.mcpTransport, "stdio", "HTTP").FillWidth().Label("传输").Changed() {
			a.applyMCPDrafts(srv)
			a.saveConfig()
		}
	})

	if a.mcpTransport == 1 {
		a.mcpHTTPFields(c, srv)
	} else {
		a.mcpStdioFields(c, srv)
	}

	statuses := a.mcpStatuses()
	status := mcpStatusAt(statuses, i, *srv)
	noteColor := t.TextMuted
	if status.State == mcpFailed && status.Error != "" && status.Error != "已停用" {
		noteColor = t.Danger
	}
	if status.Error != "" {
		ui.Text(c, status.Error).FontSize(textMeta).TextColor(noteColor).MarginTop(8).Tooltip(status.Error)
	}

	ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).MarginTop(14).Children(func() {
		if configButton(c, "重新连接", configPrimary, false).Clicked() {
			a.applyMCPDrafts(srv)
			a.saveConfig()
			a.reloadMCP()
		}
		ui.Spacer(c)
		label := "删除服务器"
		if a.mcpConfirm {
			label = "确认删除服务器"
		}
		if configButton(c, label, configDanger, false).Clicked() {
			if a.mcpConfirm {
				a.removeMCPServer(i)
			} else {
				a.mcpConfirm = true
			}
		}
	})

	ui.Text(c, "配置文件：~/.jagent/config.json（明文保存 Headers 与环境变量）。").
		FontSize(textMeta).TextColor(t.TextMuted).MarginTop(10)
}

// mcpStdioFields edits a local server's command, arguments and environment.
func (a *app) mcpStdioFields(c *ui.Context, srv *mcpServerConfig) {
	ui.Column(c).FillWidth().Gap(4).MarginTop(10).Children(func() {
		configLabel(c, "命令")
		if in := configInput(c, "mcp-command", "命令", "例如 npx", &srv.Command); in.Changed() {
			a.saveConfig()
		}
	})
	ui.Row(c).FillWidth().Gap(10).MarginTop(10).Children(func() {
		ui.Column(c).Grow(1).Gap(4).Children(func() {
			configLabel(c, "参数（每行一个）")
			if area := ui.TextArea(c.Key("mcp-args"), &a.mcpArgsText).FillWidth().Height(84).Padding(6, 9).Radius(8).
				Background(c.Theme().Surface.Alpha(0.35)).Border(1, c.Theme().Border.Alpha(0.7)).
				Label("参数").Placeholder("-y\n@modelcontextprotocol/server-everything"); area.Changed() {
				a.applyMCPDrafts(srv)
				a.saveConfig()
			}
		})
		ui.Column(c).Grow(1).Gap(4).Children(func() {
			configLabel(c, "环境变量（KEY=VALUE）")
			if area := ui.TextArea(c.Key("mcp-env"), &a.mcpEnvText).FillWidth().Height(84).Padding(6, 9).Radius(8).
				Background(c.Theme().Surface.Alpha(0.35)).Border(1, c.Theme().Border.Alpha(0.7)).
				Label("环境变量").Placeholder("API_KEY=…"); area.Changed() {
				a.applyMCPDrafts(srv)
				a.saveConfig()
			}
		})
	})
}

// mcpHTTPFields edits a remote server's URL and headers.
func (a *app) mcpHTTPFields(c *ui.Context, srv *mcpServerConfig) {
	ui.Column(c).FillWidth().Gap(4).MarginTop(10).Children(func() {
		configLabel(c, "URL")
		if in := configInput(c, "mcp-url", "URL", "https://example.com/mcp", &srv.URL); in.Changed() {
			a.saveConfig()
		}
	})
	ui.Column(c).FillWidth().Gap(4).MarginTop(10).Children(func() {
		configLabel(c, "Headers（每行 Name: Value）")
		if area := ui.TextArea(c.Key("mcp-headers"), &a.mcpHeadersText).FillWidth().Height(84).Padding(6, 9).Radius(8).
			Background(c.Theme().Surface.Alpha(0.35)).Border(1, c.Theme().Border.Alpha(0.7)).
			Label("Headers").Placeholder("Authorization: Bearer …"); area.Changed() {
			a.applyMCPDrafts(srv)
			a.saveConfig()
		}
	})
}

// openMCPServer seeds the editor's drafts from a server.
func (a *app) openMCPServer(i int) {
	if i < 0 || i >= len(a.mcpServers) {
		return
	}
	srv := a.mcpServers[i]
	a.mcpEditor = i
	a.mcpConfirm = false
	a.mcpTransport = 0
	if strings.EqualFold(srv.Transport, "http") {
		a.mcpTransport = 1
	}
	a.mcpArgsText = strings.Join(srv.Args, "\n")
	a.mcpEnvText = formatMCPPairs(srv.Env, "=")
	a.mcpHeadersText = formatMCPPairs(srv.Headers, ": ")
}

func (a *app) closeMCPServer() {
	a.mcpEditor = -1
	a.mcpConfirm = false
}

// addMCPServer appends a local server and opens it.
func (a *app) addMCPServer() {
	a.mcpServers = append(a.mcpServers, mcpServerConfig{
		Name:      "新服务器",
		Enabled:   true,
		Transport: "stdio",
	})
	a.saveConfig()
	a.openMCPServer(len(a.mcpServers) - 1)
}

// removeMCPServer deletes one and reconnects the rest.
func (a *app) removeMCPServer(i int) {
	if i < 0 || i >= len(a.mcpServers) {
		return
	}
	a.mcpServers = append(a.mcpServers[:i], a.mcpServers[i+1:]...)
	a.mcpEditor = -1
	a.mcpConfirm = false
	a.saveConfig()
	a.reloadMCP()
}

// applyMCPDrafts writes the editor's transport and multiline fields back to
// the server.
func (a *app) applyMCPDrafts(srv *mcpServerConfig) {
	if a.mcpTransport == 1 {
		srv.Transport = "http"
	} else {
		srv.Transport = "stdio"
	}
	srv.Args = splitMCPLines(a.mcpArgsText)
	srv.Env = parseMCPPairs(a.mcpEnvText, "=")
	srv.Headers = parseMCPPairs(a.mcpHeadersText, ":")
}

// splitMCPLines reads one value per line.
func splitMCPLines(text string) []string {
	lines := strings.Split(text, "\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		if line = strings.TrimSpace(line); line != "" {
			out = append(out, line)
		}
	}
	return out
}

// parseMCPPairs reads KEY=VALUE or Name: Value lines, keeping the first
// separator and skipping lines without one.
func parseMCPPairs(text, separator string) map[string]string {
	out := map[string]string{}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, separator)
		if !ok {
			continue
		}
		key, value = strings.TrimSpace(key), strings.TrimSpace(value)
		if key == "" {
			continue
		}
		out[key] = value
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// formatMCPPairs writes a map back as sorted lines for the editor.
func formatMCPPairs(values map[string]string, separator string) string {
	if len(values) == 0 {
		return ""
	}
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	lines := make([]string, 0, len(keys))
	for _, key := range keys {
		lines = append(lines, key+separator+values[key])
	}
	return strings.Join(lines, "\n")
}
