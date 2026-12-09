//go:build !darwin && !windows

package app

// listRailOpeners 在 Linux 上没有统一的「能打开这个文件的应用」查询：
// xdg-mime 只给默认程序，桌面条目里的 MimeType 还得逐个解析。这里只返回
// 空清单，界面显示「默认程序」，交给 xdg-open。
func listRailOpeners(path string) ([]RailOpener, error) {
	return nil, nil
}
