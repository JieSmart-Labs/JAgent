package main

import (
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
		{"plus", iconPlus},
		{"chevron-down", iconChevronDown},
		{"send", iconSend},
		{"check", iconCheck},
		{"x", iconX},
		{"stop", iconStop},
		{"loader", iconLoader},
		{"message", iconMessage},
		{"folder", iconFolder},
		{"sparkles", iconSparkles},
		{"gear", iconGear},
		{"hand", iconHand},
		{"shield-half", iconShieldHalf},
		{"circle-alert", iconCircleAlert},
		{"paperclip", iconPaperclip},
		{"terminal", iconTerminal},
		{"feather", iconFeather},
		{"brain", iconBrain},
		{"file-lines", iconFileLines},
		{"blocks", iconBlocks},
		{"file", iconFile},
		{"file-image", iconFileImage},
		{"bulb", iconBulb},
		{"list-check", iconListCheck},
		{"sun", iconSun},
		{"panel-left-close", iconPanelLeftClose},
		{"panel-left-open", iconPanelLeftOpen},
		{"panel-right-close", iconPanelRightClose},
		{"panel-right-open", iconPanelRightOpen},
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
