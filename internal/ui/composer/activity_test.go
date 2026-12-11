package composer

import (
	"testing"

	"jagent/internal/tools"
	"jagent/internal/ui/kit"

	"github.com/egoist/mygo/ui"
)

// TestTodoIcon 钉住待办三态各画哪颗图标、用什么颜色：未开始是灰钟、
// 进行中是强调色虚线圈、已完成是绿圆勾。状态越界时按未开始处理。
func TestTodoIcon(t *testing.T) {
	light := ui.LightTheme()
	dark := ui.DarkTheme()
	cases := []struct {
		status string
		icon   kit.Icon
	}{
		{tools.TodoPending, kit.IconClockFading},
		{tools.TodoActive, kit.IconCircleDotDashed},
		{tools.TodoDone, kit.IconCircleCheck},
		{"bogus", kit.IconClockFading},
	}
	for _, tc := range cases {
		for _, th := range []*ui.Theme{light, dark} {
			icon, color := todoIcon(tc.status, th)
			if icon != tc.icon {
				t.Errorf("状态 %q 画 %q，期望 %q", tc.status, icon.Name(), tc.icon.Name())
			}
			want := th.TextMuted
			switch tc.status {
			case tools.TodoDone:
				want = th.Success
			case tools.TodoActive:
				want = th.Accent
			}
			if color != want {
				t.Errorf("状态 %q 颜色 = %v，期望 %v", tc.status, color, want)
			}
		}
	}
}
