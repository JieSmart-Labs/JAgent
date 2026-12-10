package kit

import "github.com/egoist/mygo/ui"

// 全应用浮层共用同一档投影。它取自输入卡：磨砂材质会模糊背景，卡片自身的
// 阴影会渗进边缘附近的材质，阴影一重就被读成深色描边。弹出菜单、说明卡、
// 提示气泡与对话框都取这一档，既不必各自写数值，也不会出现某个浮层比输入卡
// 更重的情况。
const (
	ShadowY      float32 = 10 // 投影的纵向偏移
	ShadowBlur   float32 = 26 // 投影的模糊半径
	ShadowSpread float32 = 0  // 投影的扩散
)

// ShadowAlpha 是浮层投影的不透明度。浅色页面比深色还要淡一档，否则投影
// 被毛玻璃采样后会在边缘形成深灰描边。
func ShadowAlpha(t *ui.Theme) float32 {
	if t.Dark {
		return 0.12
	}
	return 0.07
}

// FocusShadowAlpha 是浮层获得焦点时加深一档的不透明度。
func FocusShadowAlpha(t *ui.Theme) float32 {
	if t.Dark {
		return 0.16
	}
	return 0.10
}

// FloatShadow 给浮层套上全局投影。
func FloatShadow(el ui.Element, t *ui.Theme) ui.Element {
	return el.Shadow(0, ShadowY, ShadowBlur, ShadowSpread, ui.RGBA(0, 0, 0, ShadowAlpha(t)))
}

// FocusShadow 换上获得焦点时的投影：偏移与模糊各多半档，浓度高一档。它是
// 替换而不是追加，聚焦只会深一档，不会把两层阴影叠成一片黑边。它连内阴影
// 一起清掉，因此只给没有内阴影的浮层用。
func FocusShadow(el ui.Element, t *ui.Theme) ui.Element {
	return el.NoShadow().Shadow(0, ShadowY+3, ShadowBlur+4, ShadowSpread, ui.RGBA(0, 0, 0, FocusShadowAlpha(t)))
}
