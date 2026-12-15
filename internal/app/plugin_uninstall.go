package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"jagent/internal/config"
	"jagent/internal/logx"
	"jagent/internal/plugins"

	"github.com/egoist/mygo"
)

// 插件卸载：停掉进程、把插件目录移到系统废纸篓、清掉与它相关的记录。
//
// 用废纸篓而不是永久删除：插件目录里可能有用户自己写的代码，误删的代价远大于
// 留一点垃圾。文件可以从废纸篓还原；信任、授权与停用记录不随之恢复，重新
// 启用需要重新授权——这是有意为之，记录对应的是那次安装。

// PluginTrasher 让测试替代真实废纸篓；nil 时用 mygo.Shell.TrashItem。
// 生产路径不设置。
var PluginTrasher func(path string) error

// BeginUninstallPlugin 打开卸载插件的确认框。卸载不可撤销地说「移到废纸篓」，
// 不谎称永久删除。
func (a *App) BeginUninstallPlugin(name string) {
	name = strings.TrimSpace(name)
	if name == "" {
		return
	}
	a.ConfirmKind = ConfirmPlugin
	a.ConfirmID = name
	a.ConfirmName = name
	a.ConfirmIndex = -1
	a.ConfirmOpen = true
}

// PluginUninstallTarget 返回某个插件的目录与作用域，供确认框拼文案；插件不
// 存在时返回空。
func (a *App) PluginUninstallTarget(name string) (dir, scope string, ok bool) {
	for _, p := range a.Plugins {
		if p.Name == name {
			return p.Dir, string(p.Scope), true
		}
	}
	return "", "", false
}

// UninstallPlugin 把一个插件的目录移到废纸篓并清掉它的记录。步骤有顺序：
// 先关进程（Windows 上目录被占用时删不掉），再移目录，只有移成功才清记录——
// 移失败时保留记录，用户还能看到这个插件、再试一次。
//
// 目录必须落在插件根目录的直接子项上：插件目录经软链接进来的情况，删掉的是
// 链接本身，但仍要确认它确实是某个插件根下的条目，避免路径被改坏后误移别处。
func (a *App) UninstallPlugin(name string) {
	name = strings.TrimSpace(name)
	if name == "" {
		return
	}
	var target *plugins.Plugin
	for i := range a.Plugins {
		if a.Plugins[i].Name == name {
			target = &a.Plugins[i]
			break
		}
	}
	if target == nil {
		logx.Warnf("plugin", "uninstall %q: not found", name)
		return
	}
	if target.Scope == plugins.ScopeBuiltin {
		logx.Warnf("plugin", "uninstall %q refused: builtin plugin", name)
		a.addLocalMessage("内置插件「" + name + "」不可卸载，如需关闭请在设置里停用。")
		return
	}
	if err := checkPluginDirInRoots(target.Dir, a.pluginDirs()); err != nil {
		logx.Warnf("plugin", "uninstall %q refused: %s", name, logx.SafeError(err))
		a.addLocalMessage("没有卸载「" + name + "」：" + err.Error())
		return
	}

	// 先停进程，再移目录。
	a.stopPluginProc(name)
	if err := trashPluginDir(target.Dir); err != nil {
		logx.Warnf("plugin", "uninstall %q: trash %s: %s", name, logx.SafePath(target.Dir), logx.SafeError(err))
		a.addLocalMessage("没有卸载「" + name + "」：" + err.Error())
		return
	}

	// 目录已经移走，清掉与之相关的全部记录与设置文件。
	a.clearPluginRecords(name)
	if err := plugins.RemoveSettings(plugins.SettingsFile(a.HomeDir, name)); err != nil {
		logx.Warnf("plugin", "uninstall %q remove settings: %s", name, logx.SafeError(err))
	}
	if a.SettingsPlugin == name {
		a.SettingsPlugin = ""
	}
	delete(a.PluginSettingsExpanded, name)
	a.LoadPlugins()
	a.LoadSkills()
	a.LoadAgentDefs()
	a.ReloadMCP()
	a.reconcilePluginProcs()
	a.savePreferences()
	logx.Noticef("plugin", "uninstalled %s (scope=%s)", name, target.Scope)
}

// checkPluginDirInRoots 确认 dir 是某个插件根目录的直接子项。插件根本身不
// 允许被当成插件目录。
func checkPluginDirInRoots(dir string, roots []string) error {
	clean := filepath.Clean(dir)
	for _, root := range roots {
		if !plugins.SameOrInside(root, clean) {
			continue
		}
		if filepath.Clean(root) == clean {
			continue
		}
		// 必须是直接子项，不能是更深的嵌套目录。
		if filepath.Dir(clean) == filepath.Clean(root) {
			return nil
		}
	}
	return fmt.Errorf("%s 不在任何插件目录下，拒绝移动", dir)
}

// trashPluginDir 把插件目录移到废纸篓；测试可以替换 PluginTrasher。
func trashPluginDir(dir string) error {
	if PluginTrasher != nil {
		return PluginTrasher(dir)
	}
	if _, err := os.Stat(dir); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			// 目录已经不在：没有东西可移，按成功处理，继续清记录。
			return nil
		}
		return err
	}
	return mygo.Shell.TrashItem(dir)
}

// clearPluginRecords 清掉一个插件的信任、拒绝、通道授权与停用记录。它只改
// 内存与偏好文件，不动磁盘上的插件目录。
func (a *App) clearPluginRecords(name string) {
	a.PluginTrust = removeTrustKeysForPlugin(a.PluginTrust, name)
	a.PluginDeclined = removeTrustKeysForPlugin(a.PluginDeclined, name)
	a.PluginDisabled = removeKey(a.PluginDisabled, name)
	a.RevokePluginGrants(name)
}

// removeTrustKeysForPlugin 去掉属于指定插件的全部信任或拒绝键，同时兼容
// <name>@<ver>、builtin:<name>@<ver> 与 workspace:<dir>:<name>@<ver>。
func removeTrustKeysForPlugin(list []string, name string) []string {
	prefix := name + "@"
	out := list[:0]
	for _, item := range list {
		base := item
		if idx := strings.LastIndex(item, ":"); idx >= 0 {
			base = item[idx+1:]
		}
		if strings.HasPrefix(base, prefix) {
			continue
		}
		out = append(out, item)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// PluginUninstallMessage 拼卸载确认框的正文，包含目录绝对路径与作用域提示。
func PluginUninstallMessage(name, dir, scope string) string {
	var b strings.Builder
	b.WriteString("「" + name + "」的插件目录会被移到废纸篓：\n\n" + dir + "\n\n")
	if plugins.Scope(scope) == plugins.ScopeWorkspace {
		b.WriteString("这个插件在你的工作区里，会改动项目文件夹。\n\n")
	}
	b.WriteString("它的信任、通道授权与停用记录会一并清掉。文件可以从废纸篓还原，但记录不会恢复，重新启用需要重新授权。")
	return b.String()
}

// PluginUninstallTitle 是卸载确认框的标题。
func PluginUninstallTitle() string { return "卸载插件？" }

// PluginTrustKeyOfName 供界面在需要时按名字取信任键；与内部实现同一口径。
func PluginTrustKeyOfName(name string) string { return config.PluginTrustKey(name, "") }
