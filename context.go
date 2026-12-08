package main

import (
	"fmt"

	"github.com/egoist/mygo/ui"
)

// contextPercent 返回下一次请求预计占用模型窗口的比例。
// 目前是占位值：始终返回 0，尚未按真实用量估算。
func (a *app) contextPercent() int {
	return 0
}

// contextRing 是模型胶囊旁的小进度环：点击显示请求估算卡片，悬停显示缓存
// 用量。
func (a *app) contextRing(c *ui.Context) ui.Element {
	t := c.Theme()
	pct := a.contextPercent()
	label := fmt.Sprintf("Context %d%%", pct)
	b := ui.ButtonBase(c).Size(28, 28).Radius(14).Center().
		Label(label).Cursor(ui.CursorPointer)
	switch {
	case a.contextOpen:
		b.Background(t.Accent.Alpha(0.12))
	case b.Hovered():
		b.Background(t.SurfaceHover.Alpha(0.45))
	}
	b.Draw(func(p *ui.Painter, r ui.Rect) {
		drawContextRing(p, r, float32(pct)/100, contextRingColor(pct, t), t.TextMuted.Alpha(0.3))
	})
	if b.Clicked() {
		a.contextOpen = !a.contextOpen
		a.plusOpen, a.permissionOpen, a.modelOpen = false, false, false
		a.closeCompletionForMenu()
	}
	a.contextUsageTip(c, b)
	return b
}

// contextUsageTip 在指针停在圆环上时显示会话的提示缓存总量。
func (a *app) contextUsageTip(c *ui.Context, anchor ui.Element) {
	t := c.Theme()
	total := conversationUsage(a.chat)
	ui.TooltipBase(c, anchor, func(tip ui.Element) {
		tip.Width(216).Padding(10, 12).Radius(14).
			Shadow(0, 12, 30, 0, ui.RGBA(0, 0, 0, 0.35)).
			MarginBottom(8)
		frostPanel(tip, t, 20)
		tip.Children(func() {
			usageRows(c, total)
		})
	})
}

// contextRingColor 沿用参考设计：常态为安静的灰色，接近占满时变琥珀色，
// 下一次请求几乎填满窗口时变红。
func contextRingColor(pct int, t *ui.Theme) ui.Color {
	switch {
	case pct >= 92:
		return ui.Hex("#dc4b41")
	case pct >= 80:
		return ui.Hex("#d99015")
	default:
		return t.TextMuted
	}
}

func drawContextRing(p *ui.Painter, r ui.Rect, ratio float32, color, track ui.Color) {
	if ratio < 0 {
		ratio = 0
	}
	if ratio > 1 {
		ratio = 1
	}
	cx, cy := r.X+r.W/2, r.Y+r.H/2
	const radius, width = float32(6), float32(2)
	p.StrokePath((&ui.Path{}).Circle(cx, cy, radius), width, track)
	if ratio > 0 {
		p.StrokePath((&ui.Path{}).Circle(cx, cy, radius).Trim(0, ratio), width, color)
	}
}

// contextCard 打开圆环的说明卡：展示下一次请求的估算值。该值目前是固定
// 占位，尚未接入真实估算。
func (a *app) contextCard(c *ui.Context, anchor ui.Element) {
	t := c.Theme()
	pct := a.contextPercent()
	ui.PopoverBase(c, anchor, &a.contextOpen, func(p ui.Element) {
		p = p.Width(240).Padding(12, 14).Radius(16).
			Shadow(0, 16, 40, 0, ui.RGBA(0, 0, 0, 0.4)).
			AttachTo(anchor, ui.AnchorTopEnd, ui.AnchorBottomEnd).
			AttachEdgeMargin(8).
			MarginBottom(8)
		frostPanel(p, t, 24)
		p.Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Baseline).Children(func() {
				ui.Text(c, "预计下一次请求").FontSize(textSmall).FontWeight(600).TextColor(t.Text)
				ui.Spacer(c)
				ui.Text(c, fmt.Sprintf("%d%%", pct)).FontSize(textSection).FontWeight(600).TextColor(t.Text)
			})
			ui.Box(c).FillWidth().MarginTop(10).Children(func() {
				usageRows(c, conversationUsage(a.chat))
			})
		})
	})
}

// usageRows 写出会话的缓存与 token 总量；第一次回复上报用量之前显示空状态。
func usageRows(c *ui.Context, total usageInfo) {
	t := c.Theme()
	if total.IsZero() {
		ui.Text(c, "还没有用量记录").FontSize(textSmall).TextColor(t.TextMuted)
		return
	}
	ui.Row(c).FillWidth().AlignItems(ui.Baseline).Children(func() {
		ui.Text(c, "缓存命中").FontSize(textSmall).FontWeight(600).TextColor(t.Text)
		ui.Spacer(c)
		ui.Text(c, fmt.Sprintf("%d%%", total.HitPercent())).FontSize(textSection).FontWeight(600).TextColor(t.Text)
	})
	ui.Text(c, "命中 "+usageTokens(total.CacheReadTokens)+" · 输入 "+usageTokens(total.TotalInput())).
		FontSize(textSmall).TextColor(t.TextMuted).MarginTop(6)
	detail := "输出 " + usageTokens(total.OutputTokens)
	if total.CacheWriteTokens > 0 {
		detail += " · 写入 " + usageTokens(total.CacheWriteTokens)
	}
	ui.Text(c, detail).FontSize(textSmall).TextColor(t.TextMuted).MarginTop(2)
}

// usageTokens 写出统计项的 token 数；零写作 0，而不是模型列表里的破折号。
func usageTokens(n int) string {
	if n <= 0 {
		return "0"
	}
	return formatTokens(n)
}
