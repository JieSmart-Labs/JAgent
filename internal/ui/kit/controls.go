package kit

import (
	"fmt"
	"time"

	"github.com/egoist/mygo/ui"
)

// ConfigButtonStyle 决定小设置按钮的着色方式。
type ConfigButtonStyle int

const (
	ConfigNeutral ConfigButtonStyle = iota
	ConfigPrimary
	ConfigDanger
)

// ConfigLabel 是设置字段上方的说明。
func ConfigLabel(c *ui.Context, label string) {
	ui.Text(c, label).FontSize(TextMeta).TextColor(c.Theme().TextMuted)
}

// ConfigInput 是使用设置圆角表面的文本输入框。
func ConfigInput(c *ui.Context, key, label, placeholder string, value *string) ui.Element {
	t := c.Theme()
	in := ui.TextInputBase(c.Key(key), value).
		FillWidth().Height(32).Padding(4, 9).Radius(RadiusField).
		Background(t.Surface.Alpha(0.35)).
		Border(1, t.Border.Alpha(0.7)).
		Placeholder(placeholder).Label(label)
	if in.Focused() {
		in.Border(1, t.Accent.Alpha(0.8))
	}
	return in
}

// ConfigInputCompact 是 28 高的紧凑输入框，用于键值对与参数行：与标准尺寸
// 同一套底、边与焦点环，只是更矮、更紧的内边距。
func ConfigInputCompact(c *ui.Context, key, label, placeholder string, value *string) ui.Element {
	t := c.Theme()
	in := ui.TextInputBase(c.Key(key), value).
		FillWidth().Height(28).Padding(3, 8).Radius(RadiusField).
		Background(t.Surface.Alpha(0.35)).
		Border(1, t.Border.Alpha(0.7)).
		Placeholder(placeholder).Label(label)
	if in.Focused() {
		in.Border(1, t.Accent.Alpha(0.8))
	}
	return in
}

// ConfigButton 是设置模型分区中的小胶囊按钮。
func ConfigButton(c *ui.Context, label string, style ConfigButtonStyle, disabled bool) ui.Element {
	t := c.Theme()
	text := t.Text
	bg := t.SurfaceHover.Alpha(HoverWashControl)
	switch style {
	case ConfigPrimary:
		text = t.Accent
		bg = t.Accent.Alpha(0.14)
	case ConfigDanger:
		text = t.Danger
		bg = t.Danger.Alpha(0.10)
	}
	b := ui.ButtonBase(c).Height(26).Padding(0, 10).Radius(RadiusPill(26)).
		Label(label).Cursor(ui.CursorPointer).Disabled(disabled)
	hover := bg
	if disabled {
		text = t.TextMuted
		bg = t.SurfaceHover.Alpha(HoverWashSubtle)
	} else {
		switch style {
		case ConfigPrimary:
			hover = t.Accent.Alpha(0.22)
		case ConfigDanger:
			hover = t.Danger.Alpha(0.18)
		default:
			hover = t.SurfaceHover
		}
	}
	b.Background(HoverTint(b, bg, hover))
	b.Children(func() {
		ui.Text(c, label).FontSize(TextSmall).FontWeight(500).TextColor(text).SingleLine()
	})
	return PressFeedback(b)
}

// ChatAction 是行内操作使用的安静文字按钮。
func ChatAction(c *ui.Context, label string, enabled bool) ui.Element {
	t := c.Theme()
	b := ui.ButtonBase(c).Height(22).Padding(0, 6).Radius(RadiusMicro).
		AlignItems(ui.Center).Label(label).Cursor(ui.CursorPointer).Disabled(!enabled)
	b.Background(HoverWash(b, t, HoverWashRow))
	color := t.TextMuted
	switch {
	case !enabled:
		color = t.TextMuted.Alpha(0.45)
	case b.Hovered():
		color = t.Text
	}
	b.Children(func() {
		ui.Text(c, label).FontSize(TextMeta).FontWeight(500).TextColor(color).SingleLine()
	})
	return PressFeedback(b)
}

// RelativeTime 以页面的本地表述说明会话最后变更的时间。
func RelativeTime(ms int64, now time.Time) string {
	if ms <= 0 {
		return ""
	}
	at := time.UnixMilli(ms)
	d := now.Sub(at)
	switch {
	case d < time.Minute:
		return "刚刚"
	case d < time.Hour:
		return fmt.Sprintf("%d 分钟前", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%d 小时前", int(d.Hours()))
	case d < 48*time.Hour:
		return "昨天"
	case at.Year() == now.Year():
		return at.Format("01-02")
	default:
		return at.Format("2006-01-02")
	}
}

// TitleBand 返回窗口顶部留给窗口控件的高度。没有窗口控件时（例如全屏或
// 视图测试），侧栏开关仍会保留自己的高度。
func TitleBand(bar ui.TitleBar) float32 {
	band := max(bar.Height, bar.Bottom)
	if band <= 0 {
		band = 34
	}
	return band
}
