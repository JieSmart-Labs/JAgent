package main

import "github.com/egoist/mygo/ui"

// brandAccent is the app's own accent: a rose taken from the backdrop, so
// selections, focus rings and checked controls warm to the scene instead of
// taking the framework's system blue. The dark appearance uses the lighter
// rose, where accent-colored text has to stand off the night panel.
func brandAccent(t *ui.Theme) ui.Color {
	if t.Dark {
		return ui.Hex("#e79ab8")
	}
	return ui.Hex("#a63d66")
}

// applyBrandTheme gives the frame the brand accent. Call it before the view
// builds anything, so every widget in the frame takes it.
func applyBrandTheme(c *ui.Context) {
	t := c.Theme()
	if t == nil {
		return
	}
	c.SetTheme(t.WithAccent(brandAccent(t)))
}
