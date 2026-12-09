//go:build windows

package app

// pickRailApplicationScript 只在 macOS 用；Windows 走 OpenAs_RunDLL，这里
// 留空字符串让共享代码里的分支自然跳过。
const pickRailApplicationScript = ""

// listRailOpeners 在 Windows 上只用系统关联的默认程序：枚举注册表里的
// ProgID 需要读注册表并逐个试开，收益不高。这里返回空清单，菜单只剩
// 「其他方式打开」。
func listRailOpeners(path string) ([]RailOpener, error) {
	return nil, nil
}

// listRailOpenerIcons 在 Windows 上清单是空的，没有图标可取。
func listRailOpenerIcons(items []RailOpener) map[string][]byte {
	return nil
}
