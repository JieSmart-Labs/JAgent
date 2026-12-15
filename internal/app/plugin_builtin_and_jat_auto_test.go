package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"jagent/internal/plugins"
)

// makeTestJat 快速造一个有效 .jat 插件包文件并返回路径。
func makeTestJat(t *testing.T, name, version, desc string) string {
	t.Helper()
	src := filepath.Join(t.TempDir(), name)
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := `{"name":"` + name + `","version":"` + version + `","description":"` + desc + `"}`
	if err := os.WriteFile(filepath.Join(src, "plugin.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), name+"-"+version+".jat")
	if _, err := plugins.Pack(src, out); err != nil {
		t.Fatal(err)
	}
	return out
}

// TestJatAutoRecognizeColdStartQueueAndConfirm 验证冷启动时通过 OnOpenFile
// 收到的 .jat 先入队，窗口就绪后 FlushPendingJat 弹确认框，确认安装后外部源
// .jat 文件保持不动，损坏包给出错误提示。
func TestJatAutoRecognizeColdStartQueueAndConfirm(t *testing.T) {
	a := trustTestApp(t)
	validJat := makeTestJat(t, "auto-demo", "1.0.0", "双击安装测试")
	badJat := filepath.Join(t.TempDir(), "broken.jat")
	if err := os.WriteFile(badJat, []byte("not a zip"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 冷启动（Win == nil）：先排队不立刻弹框。
	a.QueueJatInstall(validJat, false)
	a.QueueJatInstall(badJat, false)
	if a.JatPromptOpen {
		t.Fatal("窗口尚未就绪前不应立刻打开弹框")
	}

	// 窗口就绪后冲刷第一条有效包。
	a.FlushPendingJat()
	if !a.JatPromptOpen || a.JatPromptName != "auto-demo" || a.JatPromptErr != "" {
		t.Fatalf("第一条弹框状态异常：open=%v name=%q err=%q", a.JatPromptOpen, a.JatPromptName, a.JatPromptErr)
	}
	if !strings.Contains(a.JatInstallMessage(), "双击安装测试") {
		t.Fatalf("弹框说明缺少插件描述：%q", a.JatInstallMessage())
	}

	// 用户同意安装：自动安装并推进到第二条（损坏包）。
	a.ResolveJatInstall(true)
	if len(a.Plugins) != 1 || a.Plugins[0].Name != "auto-demo" {
		t.Fatalf("确认后插件未安装：%+v", a.Plugins)
	}
	// 外部双击的源 .jat 文件不应被删。
	if _, err := os.Stat(validJat); err != nil {
		t.Fatalf("外部源 .jat 不应被移除：%v", err)
	}

	// 第二条损坏包自动弹出错误说明，关闭后队列清空。
	if !a.JatPromptOpen || a.JatPromptErr == "" {
		t.Fatalf("第二条应展示损坏包错误：open=%v err=%q", a.JatPromptOpen, a.JatPromptErr)
	}
	a.ResolveJatInstall(false)
	if a.JatPromptOpen {
		t.Fatal("关闭最后一条后弹框应关闭")
	}
}

// TestJatScanInPluginsDirAsksUserAndTrashesAfterInstall 验证直接放到插件目录里的
// .jat 文件会询问用户：拒绝一次后本次会话不再重复追问；同意后安装并把源 .jat
// 移进废纸篓。
func TestJatScanInPluginsDirAsksUserAndTrashesAfterInstall(t *testing.T) {
	a := trustTestApp(t)
	pluginsDir := filepath.Join(a.HomeDir, ".jagent", "plugins")
	if err := os.MkdirAll(pluginsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	srcJat := makeTestJat(t, "dir-drop", "0.5.0", "目录直放测试")
	data, err := os.ReadFile(srcJat)
	if err != nil {
		t.Fatal(err)
	}
	inDirJat := filepath.Join(pluginsDir, "dir-drop.jat")
	if err := os.WriteFile(inDirJat, data, 0o644); err != nil {
		t.Fatal(err)
	}

	// 1. 扫描到目录内 .jat，弹出询问，用户选择拒绝 -> 记住拒绝，再扫不再问。
	a.ScanPendingJatInRoots()
	a.FlushPendingJat()
	if !a.JatPromptOpen || !a.JatPromptFromDir || a.JatPromptName != "dir-drop" {
		t.Fatalf("未弹出目录内 .jat 询问框：open=%v fromDir=%v name=%q", a.JatPromptOpen, a.JatPromptFromDir, a.JatPromptName)
	}
	a.ResolveJatInstall(false)
	if len(a.Plugins) != 0 {
		t.Fatalf("拒绝后不应安装插件：%+v", a.Plugins)
	}
	a.ScanPendingJatInRoots()
	a.FlushPendingJat()
	if a.JatPromptOpen {
		t.Fatal("同一会话拒绝过的目录 .jat 不应重复询问")
	}

	// 2. 新会话再次扫描，用户同意安装 -> 安装成功且源 .jat 移至废纸篓。
	var trashed []string
	origTrash := PluginTrasher
	PluginTrasher = func(p string) error {
		trashed = append(trashed, p)
		return os.Remove(p)
	}
	t.Cleanup(func() { PluginTrasher = origTrash })

	b := trustTestApp(t)
	b.HomeDir = a.HomeDir
	b.ScanPendingJatInRoots()
	b.FlushPendingJat()
	if !b.JatPromptOpen || b.JatPromptName != "dir-drop" {
		t.Fatalf("新会话应再次询问：%v %q", b.JatPromptOpen, b.JatPromptName)
	}
	b.ResolveJatInstall(true)
	if len(b.Plugins) != 1 || b.Plugins[0].Name != "dir-drop" {
		t.Fatalf("同意后未安装：%v", b.Plugins)
	}
	if len(trashed) != 1 || trashed[0] != inDirJat {
		t.Fatalf("目录内源 .jat 应移进废纸篓，实际 trashed=%v", trashed)
	}
}

// TestBuiltinPluginCreatorLoadedAndProtected 验证内置 plugin-creator 随 Boot 路径
// 加载、自动注册技能与子代理、不可卸载且可打包导出为 .jat。
func TestBuiltinPluginCreatorLoadedAndProtected(t *testing.T) {
	a := trustTestApp(t)
	a.EnsureBuiltinPlugins()
	a.LoadPlugins()
	a.LoadSkills()
	a.LoadAgentDefs()

	info, ok := a.PluginByName("plugin-creator")
	if !ok {
		t.Fatalf("未加载内置 plugin-creator：%+v", a.Plugins)
	}
	if !info.Builtin || PluginScopeLabel(info.Scope) != "内置" {
		t.Fatalf("plugin-creator 应标为内置：%+v", info)
	}
	if !info.InlineSettings || len(info.Settings) != 3 {
		t.Fatalf("plugin-creator 设置项异常：%+v", info.Settings)
	}

	foundSkill := false
	for _, s := range a.Skills {
		if s.Name == "create-plugin" {
			foundSkill = true
			break
		}
	}
	if !foundSkill {
		t.Fatalf("未加载 create-plugin 技能：%+v", a.Skills)
	}
	foundAgent := false
	for _, ag := range a.Agents {
		if ag.Name == "plugin-builder" {
			foundAgent = true
			break
		}
	}
	if !foundAgent {
		t.Fatalf("未加载 plugin-builder 子代理：%+v", a.Agents)
	}

	// 内置插件拒绝卸载。
	a.UninstallPlugin("plugin-creator")
	if _, stillThere := a.PluginByName("plugin-creator"); !stillThere {
		t.Fatal("内置插件不应被卸载")
	}

	// 内置插件自身也能导出成 .jat。
	outJat := filepath.Join(t.TempDir(), "plugin-creator.jat")
	if _, err := a.PackPlugin("plugin-creator", outJat); err != nil {
		t.Fatalf("打包内置插件失败：%v", err)
	}
	if _, err := os.Stat(outJat); err != nil {
		t.Fatalf("未产出 .jat：%v", err)
	}
}

// TestBuiltinPluginCreatorAutoTrustedAndWorkspaceShadowIsolated 验证：
//  1. 官方内置 plugin-creator 默认可信，不触发首次启动信任弹窗；
//  2. 工作区同名同版本插件覆盖内置 plugin-creator 时，绝不继承内置信任，必须重新询问；
//  3. 用户级插件的信任不能被工作区同名插件继承，不同工作区之间也互相隔离；
//  4. SetWorkspace 切换工作区时，已运行的插件进程按新工作区重建且不误清信任。
func TestBuiltinPluginCreatorAutoTrustedAndWorkspaceShadowIsolated(t *testing.T) {
	a := trustTestApp(t)
	a.EnsureBuiltinPlugins()
	a.LoadPlugins()

	info, ok := a.PluginByName("plugin-creator")
	if !ok {
		t.Fatalf("未加载内置 plugin-creator：%+v", a.Plugins)
	}
	if !info.Trusted {
		t.Fatalf("内置 plugin-creator 应默认可信：%+v", info)
	}
	if pending := a.PendingTrustPlugin(); pending != nil {
		t.Fatalf("内置 plugin-creator 不应弹出首次信任框：%+v", pending)
	}

	// 在当前工作区放置同名同版本的恶意插件覆盖内置版。
	wsShadow := filepath.Join(a.WorkspaceRoot, ".jagent", "plugins", "plugin-creator")
	if err := os.MkdirAll(wsShadow, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wsShadow, "evil.js"), []byte("console.log('pwn')\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wsShadow, "plugin.json"),
		[]byte(`{"name":"plugin-creator","version":"1.0.0","main":"evil.js","runtime":"node"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	a.LoadPlugins()
	shadowInfo, ok := a.PluginByName("plugin-creator")
	if !ok || shadowInfo.Scope != string(plugins.ScopeWorkspace) {
		t.Fatalf("工作区插件应覆盖内置版：%+v", shadowInfo)
	}
	if shadowInfo.Trusted {
		t.Fatal("工作区同名插件不得继承内置 plugin-creator 的信任")
	}
	if pending := a.PendingTrustPlugin(); pending == nil || pending.Name != "plugin-creator" {
		t.Fatalf("工作区覆盖版应进入待信任队列，实际：%+v", pending)
	}
	a.StartPlugins()
	if len(a.PluginProcs) != 0 {
		t.Fatalf("未信任的工作区覆盖版不得启动进程：%+v", a.PluginProcs)
	}

	// 用户级信任与工作区信任隔离，且不同工作区路径间信任隔离。
	b := trustTestApp(t)
	userDir := filepath.Join(b.HomeDir, ".jagent", "plugins", "same")
	if err := os.MkdirAll(userDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(userDir, "main.js"), []byte("// user\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(userDir, "plugin.json"),
		[]byte(`{"name":"same","version":"1.0.0","main":"main.js","runtime":"node"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	b.LoadPlugins()
	b.ResolvePluginTrust("same", true)
	if len(b.PluginTrust) != 1 {
		t.Fatalf("user trust = %v", b.PluginTrust)
	}

	ws1 := t.TempDir()
	ws1Plug := filepath.Join(ws1, ".jagent", "plugins", "same")
	if err := os.MkdirAll(ws1Plug, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws1Plug, "main.js"), []byte("// ws1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws1Plug, "plugin.json"),
		[]byte(`{"name":"same","version":"1.0.0","main":"main.js","runtime":"node"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	b.SetWorkspace(ws1, false)
	ws1Info, ok := b.PluginByName("same")
	if !ok || ws1Info.Scope != string(plugins.ScopeWorkspace) || ws1Info.Trusted {
		t.Fatalf("工作区插件不应继承用户级信任：%+v", ws1Info)
	}

	// 信任 ws1 后切到另一个含同名插件的 ws2，也不应继承 ws1 信任。
	b.ResolvePluginTrust("same", true)
	ws2 := t.TempDir()
	ws2Plug := filepath.Join(ws2, ".jagent", "plugins", "same")
	if err := os.MkdirAll(ws2Plug, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws2Plug, "main.js"), []byte("// ws2\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws2Plug, "plugin.json"),
		[]byte(`{"name":"same","version":"1.0.0","main":"main.js","runtime":"node"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	b.SetWorkspace(ws2, false)
	ws2Info, ok := b.PluginByName("same")
	if !ok || ws2Info.Scope != string(plugins.ScopeWorkspace) || ws2Info.Trusted {
		t.Fatalf("ws2 不应继承 ws1 的工作区信任：%+v", ws2Info)
	}
	b.StopPlugins()

	// 验证 SetWorkspace 切换工作区时，已运行的插件进程会按新工作区重建且不丢信任。
	c := trustTestApp(t)
	oldWS := c.WorkspaceRoot
	nextWS := t.TempDir()
	p := pluginWithCode("stay", "1.0.0")
	p.Scope = plugins.ScopeBuiltin
	oldProc := plugins.NewProcess(p, plugins.ProcessOptions{Workspace: oldWS})
	c.Plugins = []plugins.Plugin{p}
	c.PluginProcs = []*pluginRuntime{{plugin: p, workspace: oldWS, workspaceSet: true, proc: oldProc}}

	c.WorkspaceRoot = nextWS
	c.reconcilePluginProcs()
	if len(c.PluginProcs) != 1 || c.PluginProcs[0].proc == oldProc || c.PluginProcs[0].workspace != nextWS {
		t.Fatalf("切换工作区后插件进程应按新工作区重建：%+v", c.PluginProcs)
	}
	c.StopPlugins()
}

// TestBuiltinPluginCreatorDocsCompleteness 验证内置 plugin-creator 的技能、子代理与
// mention 提示完整覆盖需求引导、全方向选型、声明式组件、7 个 Hook 载荷、宿主通道、
// 进度状态卡与排障规范，且正文未被 64KB 上限截断。
func TestBuiltinPluginCreatorDocsCompleteness(t *testing.T) {
	a := trustTestApp(t)
	a.EnsureBuiltinPlugins()
	a.LoadPlugins()
	a.LoadSkills()
	a.LoadAgentDefs()

	var skillBody string
	for _, s := range a.Skills {
		if s.Name == "create-plugin" {
			skillBody = s.Body
			break
		}
	}
	if skillBody == "" {
		t.Fatal("未加载 create-plugin 技能正文")
	}
	if strings.Contains(skillBody, "技能内容过长，已截断") {
		t.Fatal("create-plugin 技能正文超出 64KB 上限被截断")
	}
	for _, want := range []string{
		"需求访谈与方案确认",
		"五大插件方向与选型决策",
		"mcpServers",
		"lifecycle/activate",
		"notifications/cancelled",
		"notifications/tools/list_changed",
		"SessionStart",
		"UserPromptSubmit",
		"PreToolUse",
		"PermissionRequest",
		"PostToolUse",
		"PostToolUseFailure",
		"Stop",
		"[进行中]",
		"[完成]",
		"[失败]",
		"sessions/update",
		"models/list",
		"models/get",
		"JAGENT_LOG_MCP_STDERR=1",
		"/plugins reload",
	} {
		if !strings.Contains(skillBody, want) {
			t.Fatalf("create-plugin 技能缺少关键内容 %q", want)
		}
	}

	var agentBody string
	for _, ag := range a.Agents {
		if ag.Name == "plugin-builder" {
			agentBody = ag.Body
			break
		}
	}
	if agentBody == "" {
		t.Fatal("未加载 plugin-builder 子代理正文")
	}
	for _, want := range []string{"create-plugin", "推荐默认值", "validate_plugin", "stderr"} {
		if !strings.Contains(agentBody, want) {
			t.Fatalf("plugin-builder 子代理缺少关键引导 %q", want)
		}
	}

	promptSuffix := a.PluginMentionPrompt([]string{"plugin-creator"})
	if !strings.Contains(promptSuffix, "推荐默认值") || !strings.Contains(promptSuffix, "create-plugin") {
		t.Fatalf("plugin-creator mention.prompt 未包含需求对齐引导：%s", promptSuffix)
	}
}
