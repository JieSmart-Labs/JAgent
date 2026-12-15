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
