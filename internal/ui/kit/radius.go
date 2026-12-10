package kit

// 圆角阶梯：对话框最大，卡片与分组其次，控件更小。同类容器统一用这些
// 常量，避免每处各写一个数字，后续调圆角只改一处。
const (
	RadiusDialog  float32 = 20
	RadiusCard    float32 = 16
	RadiusBubble  float32 = 14
	RadiusControl float32 = 10
	RadiusChip    float32 = 7
)

// RadiusPill 返回高 h 的行的胶囊圆角，即短边的一半（全圆）。
//
// 侧栏里能成为当前项的行都用它：选中项的磨砂胶囊与未选中行的悬停薄膜必须
// 是同一个形状，否则同一行上会同时出现「圆角矩形」和「胶囊」两种轮廓。
func RadiusPill(h float32) float32 {
	return h / 2
}
