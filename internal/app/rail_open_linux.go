//go:build !darwin && !windows

package app

// pickRailApplicationScript 只在 macOS 用；其余平台不走这段，留空字符串
// 让共享代码里的分支自然跳过。
const pickRailApplicationScript = ""

// listRailOpeners 在 Linux 上没有统一的「能打开这个文件的应用」查询：
// xdg-mime 只给默认程序，桌面条目里的 MimeType 还得逐个解析。这里只返回
// 空清单，界面只剩「其他方式打开」，交给 xdg-open 交给系统。
func listRailOpeners(path string) ([]RailOpener, error) {
	return nil, nil
}

// listRailOpenerIcons 在 Linux 上没有应用图标可取 —— 清单本身都是空的。
func listRailOpenerIcons(items []RailOpener) map[string][]byte {
	return nil
}
