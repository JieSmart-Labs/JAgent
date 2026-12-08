package main

import "github.com/egoist/mygo/ui"

// brandAccent 返回应用自己的强调色：取自背景的玫瑰色，让选中项、焦点环和
// 勾选控件随场景变暖，而不是使用框架的系统蓝。深色外观用更浅的玫瑰色，
// 让强调色文字能从夜色面板上跳出来。
func brandAccent(t *ui.Theme) ui.Color {
	if t.Dark {
		return ui.Hex("#e79ab8")
	}
	return ui.Hex("#a63d66")
}

// softInk 返回浅色外观的正文墨色。粉玻璃底上框架默认的纯黑显得生硬，改用
// 略带紫的深灰：仍是正文里最深的一档，但不扎眼。
func softInk() ui.Color {
	return ui.Hex("#3f3741")
}

// applyBrandTheme 给当前帧套上品牌强调色，并把浅色外观的正文墨色调柔和。
// 应在视图开始构建前调用，这样帧内所有控件都会采用它。
func applyBrandTheme(c *ui.Context) {
	t := c.Theme()
	if t == nil {
		return
	}
	base := *t
	if !base.Dark {
		base.Text = softInk()
	}
	c.SetTheme(base.WithAccent(brandAccent(&base)))
}
