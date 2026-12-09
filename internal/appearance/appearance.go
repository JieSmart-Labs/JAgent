// Package appearance 定义应用的两套外观。状态层与界面层共用这两个值，
// 让 internal/app 不必反向依赖任何界面包。
package appearance

const (
	// Light 是浅色外观。
	Light = iota
	// Dark 是深色外观。
	Dark
)
