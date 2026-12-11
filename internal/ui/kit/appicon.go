package kit

import (
	"github.com/JieSmart/mygo-kubai-icons/line"
	"github.com/egoist/mygo/ui"
)

// AppIcon 绘制 line 图标并播放其悬停动效。hovered 允许外围行或按钮驱动，
// 仅悬停图标本身也计入；系统开启「减少动态效果」时停在静止帧。
//
// 描边固定 1.2：图标集的几何只有 1.5、2、2.5 三套，库按请求的宽度出线、
// 取最近的 1.5 套画形状，与本项目原先的 1.2 描边一致。宽度只写在这
// 一处，调用点不再各自拼 Options。
//
// 没有真实窗口时（测试、截图构建，见 MotionDuration）关掉悬停动效：库的
// painter 在动画期间每帧请求下一帧，而测试器的时钟是静止的，动画永远到
// 不了终点，于是每次 Click 的 settle 都会重试到 20 轮上限，整窗重建四十几
// 遍。静止帧与动效终态是同一张图，视觉上无差别。
func AppIcon(c *ui.Context, icon Icon, size float32, color ui.Color, hovered bool) ui.Element {
	if !MotionEnabled {
		hovered = false
	}
	return icon.View(c, line.Options{
		Size:    size,
		Color:   color,
		Stroke:  IconStroke,
		Hovered: hovered,
		Still:   !MotionEnabled,
	})
}

// IconStroke 是应用里所有图标的描边宽度，单位与图标画布一致。
const IconStroke float32 = 1.2
