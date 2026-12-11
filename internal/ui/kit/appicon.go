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

// IconImage 把图标取成静止 SVG，供 `ui.Painter.Image` 这类只能吃图片源
// 的地方使用（编辑器覆盖层、消息气泡的内联对象）。颜色直接写进标记，
// 不走 currentColor，所以调用方给的颜色就是画出来的颜色。
//
// 能放 View 的地方用 AppIcon，悬停动效与减少动态支持都在那里；这个函数
// 只用于必须自己画一帧像素的场景。
func IconImage(icon Icon, color ui.Color) *ui.SVG {
	return icon.SVG(line.Options{Color: color, Stroke: IconStroke}, false)
}
