package kit

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// iconNames 是每个导出图标变量与它应当画出的上游 id。变量名按上游 id 的
// 驼峰写法定，所以两串名字应当对得上；把它写下来是为了让「变量名 ↔ 实际
// 图形」的错位在测试里立刻失败，而不是等到界面上才发现。
var iconNames = []struct {
	name string // 期望的上游 id
	icon Icon
}{
	{"plus", IconPlus},
	{"chevron-down", IconChevronDown},
	{"chevron-left", IconChevronLeft},
	{"send", IconSend},
	{"check", IconCheck},
	{"x", IconX},
	{"stop", IconStop},
	{"loader", IconLoader},
	{"message-square-dot", IconMessageSquareDot},
	{"folder", IconFolder},
	{"sparkles", IconSparkles},
	{"settings", IconSettings},
	{"hand", IconHand},
	{"shield-half", IconShieldHalf},
	{"circle-alert", IconCircleAlert},
	{"circle-check", IconCircleCheck},
	{"circle-dot-dashed", IconCircleDotDashed},
	{"clock-fading", IconClockFading},
	{"paperclip", IconPaperclip},
	{"terminal", IconTerminal},
	{"feather", IconFeather},
	{"brain", IconBrain},
	{"file-text", IconFileText},
	{"blocks", IconBlocks},
	{"file", IconFile},
	{"file-image", IconFileImage},
	{"lightbulb", IconLightbulb},
	{"list-check", IconListCheck},
	{"sun", IconSun},
	{"panel-left-close", IconPanelLeftClose},
	{"panel-left-open", IconPanelLeftOpen},
	{"panel-right-close", IconPanelRightClose},
	{"panel-right-open", IconPanelRightOpen},
	{"copy", IconCopy},
	{"pencil", IconPencil},
	{"archive", IconArchive},
	{"trash", IconTrash},
	{"mic", IconMic},
	{"puzzle", IconPuzzle},
	{"phone", IconPhone},
	{"phone-hang-up", IconPhoneHangUp},
	{"audio-waveform", IconAudioWave},
}

// TestIconNames 把变量名钉在它实际画出的图形上：改名、换构造函数或写错
// 一行都会在图标集合升级时立刻暴露。
func TestIconNames(t *testing.T) {
	if len(iconNames) != 42 {
		t.Fatalf("图标清单有 %d 项，期望 42", len(iconNames))
	}
	seen := make(map[Icon]string, len(iconNames))
	for _, entry := range iconNames {
		if got := entry.icon.Name(); got != entry.name {
			t.Errorf("图标画的是 %q，期望 %q", got, entry.name)
		}
		if prev, ok := seen[entry.icon]; ok {
			t.Errorf("%q 与 %q 指向同一颗图标", entry.name, prev)
		}
		seen[entry.icon] = entry.name
	}
}

// TestPermissionIcon 验证三档审批模式各画什么，越界落回请求批准。
func TestPermissionIcon(t *testing.T) {
	cases := []struct {
		mode int
		want Icon
	}{
		{0, IconHand},
		{1, IconShieldHalf},
		{2, IconCircleAlert},
		{3, IconHand},
	}
	for _, c := range cases {
		if got := PermissionIcon(c.mode); got != c.want {
			t.Errorf("PermissionIcon(%d) = %v，期望 %v", c.mode, got, c.want)
		}
	}
}

// TestPluginIcon 验证插件图标名映射与未知名称回落到拼图图标。
func TestPluginIcon(t *testing.T) {
	if got := PluginIcon("sparkles"); got != IconSparkles {
		t.Fatalf("PluginIcon(sparkles) = %v", got)
	}
	if got := PluginIcon("terminal"); got != IconTerminal {
		t.Fatalf("PluginIcon(terminal) = %v", got)
	}
	if got := PluginIcon("not-a-real-icon"); got != IconPuzzle {
		t.Fatalf("未知图标名应回落到 IconPuzzle，实际 %v", got)
	}
	if got := PluginIcon(""); got != IconPuzzle {
		t.Fatalf("空图标名应回落到 IconPuzzle，实际 %v", got)
	}
}

// TestAppIconRenders 走一遍真实的视图构建：静止与悬停两条路径都要能画出
// 元素，且盒子边长等于请求的尺寸。
func TestAppIconRenders(t *testing.T) {
	var widths []float32
	tt := ui.NewTester(func(c *ui.Context) {
		widths = widths[:0]
		for _, hovered := range []bool{false, true} {
			r := AppIcon(c, IconPlus, 16, ui.Hex("#a63d66"), hovered).Bounds()
			widths = append(widths, r.W)
		}
	}, 200, 200)
	tt.Frame()
	if len(widths) != 2 {
		t.Fatalf("渲染了 %d 个图标，期望 2 个", len(widths))
	}
	for i, w := range widths {
		if w != 16 {
			t.Errorf("第 %d 个图标宽 = %v，期望 16", i, w)
		}
	}
}
