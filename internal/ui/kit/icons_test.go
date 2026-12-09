package kit

import (
	"math"
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestIconsHaveMotion keeps every icon on the Kubai hover engine: a new
// icon needs its iconMotionDef, and a missing one would quietly fall back
// to a still glyph.
func TestIconsHaveMotion(t *testing.T) {
	icons := []struct {
		name string
		icon *ui.SVG
	}{
		{"plus", IconPlus},
		{"chevron-down", IconChevronDown},
		{"send", IconSend},
		{"check", IconCheck},
		{"x", IconX},
		{"stop", IconStop},
		{"loader", IconLoader},
		{"message", IconMessage},
		{"folder", IconFolder},
		{"sparkles", IconSparkles},
		{"gear", IconGear},
		{"hand", IconHand},
		{"shield-half", IconShieldHalf},
		{"circle-alert", IconCircleAlert},
		{"paperclip", IconPaperclip},
		{"terminal", IconTerminal},
		{"feather", IconFeather},
		{"brain", IconBrain},
		{"file-lines", IconFileLines},
		{"blocks", IconBlocks},
		{"file", IconFile},
		{"file-image", IconFileImage},
		{"bulb", IconBulb},
		{"list-check", IconListCheck},
		{"sun", IconSun},
		{"panel-left-close", IconPanelLeftClose},
		{"panel-left-open", IconPanelLeftOpen},
		{"panel-right-close", IconPanelRightClose},
		{"panel-right-open", IconPanelRightOpen},
		{"copy", IconCopy},
		{"pencil", IconPencil},
		{"archive", IconArchive},
		{"microphone", IconMicrophone},
	}
	for _, entry := range icons {
		def := iconMotionDefs[entry.icon]
		if def == nil {
			t.Errorf("%s: no hover motion", entry.name)
			continue
		}
		if def.span <= 0 {
			t.Errorf("%s: motion has no length", entry.name)
		}
	}
}

// TestOrbitMotionSettles 检查铅笔的轨道效果从静止点出发、跑完一圈回到
// 原点，且整段动画里不产生 NaN。
func TestOrbitMotionSettles(t *testing.T) {
	def := iconMotionDefs[IconPencil]
	if def == nil {
		t.Fatal("pencil has no motion")
	}
	var fx iconFx
	for _, f := range def.fxs {
		if f.kind == "orbit" {
			fx = f
		}
	}
	if fx.kind != "orbit" {
		t.Fatalf("pencil motion %+v", def.fxs)
	}
	for _, at := range []float64{0, def.span / 4, def.span / 2, def.span} {
		p := fxPose(fx, at, 0, 1)
		if math.IsNaN(p.x) || math.IsNaN(p.y) {
			t.Fatalf("pose at %.0f is NaN", at)
		}
	}
	if p := fxPose(fx, 0, 0, 1); p.x != 0 || p.y != 0 {
		t.Fatalf("starts at %v,%v", p.x, p.y)
	}
	if p := fxPose(fx, def.span, 0, 1); math.Abs(p.x) > 1e-9 || math.Abs(p.y) > 1e-9 {
		t.Fatalf("ends at %v,%v", p.x, p.y)
	}
}
