//go:build windows

package app

// listRailOpeners 在 Windows 上只用系统关联的默认程序：枚举注册表里的
// ProgID 需要读注册表并逐个试开，收益不高，界面保留「默认程序」一项。
func listRailOpeners(path string) ([]RailOpener, error) {
	return nil, nil
}
