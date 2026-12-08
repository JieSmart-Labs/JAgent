package main

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestSidebarNewChat(t *testing.T) {
	a, tt := newTester(t)
	tt.Type("你好")
	a.planMode = true
	a.addAttachmentPaths([]string{"README.md"})
	tt.Frame()

	click(t, tt, "新对话")
	if got := a.doc.Text().PlainText(); got != "" {
		t.Fatalf("draft %q", got)
	}
	if a.planMode {
		t.Fatal("plan mode survived the new chat")
	}
	if len(a.attachments) != 0 {
		t.Fatalf("attachments %d", len(a.attachments))
	}
	if a.section != 0 {
		t.Fatalf("section %d", a.section)
	}
}

func TestSidebarNav(t *testing.T) {
	a, tt := newTester(t)
	click(t, tt, "项目")
	if a.section != 1 {
		t.Fatalf("section %d", a.section)
	}
	click(t, tt, "技能")
	if a.section != 2 {
		t.Fatalf("section %d", a.section)
	}
}

func TestSidebarToggle(t *testing.T) {
	a, tt := newTester(t)
	tt.SetTitleBar(ui.TitleBar{Height: 38, Left: 74, Bottom: 34})
	tt.Frame()
	r, ok := tt.Find("收起侧边栏")
	if !ok {
		t.Fatalf("no toggle: texts %q", tt.Texts())
	}
	if r.X < 82 || r.X+r.W > 108 || r.Y < 0 || r.Y+r.H > 38 {
		t.Fatalf("toggle at %v, outside the title bar", r)
	}

	click(t, tt, "收起侧边栏")
	if !a.sidebarCollapsed {
		t.Fatal("sidebar stayed open")
	}
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if tt.HasText("新对话") {
		t.Fatalf("rail survived the collapse: %q", tt.Texts())
	}
	if !tt.HasText("展开侧边栏") {
		t.Fatalf("no way back: %q", tt.Texts())
	}

	click(t, tt, "展开侧边栏")
	if a.sidebarCollapsed {
		t.Fatal("sidebar stayed collapsed")
	}
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("新对话") {
		t.Fatalf("rail did not come back: %q", tt.Texts())
	}
}
