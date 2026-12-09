package kit

import "jagent/internal/appearance"

// 应用呈现的外观，由设置中的分段控件选择；场景配色与设置页共用这两个值。
// 数值定义在 appearance，状态层也用同一套值而不必依赖界面包。
const (
	AppearanceLight = appearance.Light
	AppearanceDark  = appearance.Dark
)
