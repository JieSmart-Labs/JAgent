package app_test

import (
	"testing"

	"jagent/internal/app"
)

// TestOpenSubagentUsesRailTab 验证子代理过程开在右栏标签里，而不是切走
// 主对话：主会话的消息与当前视图都留在原处。
func TestOpenSubagentUsesRailTab(t *testing.T) {
	a, _ := newTester(t)
	a.Chat.Add(chatUser, "看看", chatDone)
	a.Chat.Add(chatAssistant, "好", chatDone)
	a.Subagents["child-1"] = &Subagent{
		ConvID: "child-1", Name: "explore", Task: "审计保存调用点", Status: SubagentRunning,
	}

	a.OpenSubagent("child-1")

	if a.SubagentView != "" {
		t.Fatalf("打开子代理不应切走主对话，SubagentView=%q", a.SubagentView)
	}
	if !a.ExplorerOpen {
		t.Fatal("打开子代理应展开右栏")
	}
	tab := a.ActiveRailTab()
	if tab == nil || tab.Kind != app.RailTabSubagent || tab.Sub != "child-1" {
		t.Fatalf("活动标签 = %+v，期望子代理标签 child-1", tab)
	}
	if len(a.RailTabs) != 1 {
		t.Fatalf("标签数 = %d，期望 1", len(a.RailTabs))
	}
}

// TestOpenSubagentReusesTab 验证同一个子代理点两次只切换、不再堆一个标签；
// 两个不同子代理则各占一个标签。
func TestOpenSubagentReusesTab(t *testing.T) {
	a, _ := newTester(t)
	a.Subagents["child-1"] = &Subagent{ConvID: "child-1", Name: "explore", Status: SubagentRunning}
	a.Subagents["child-2"] = &Subagent{ConvID: "child-2", Name: "general", Status: SubagentRunning}

	a.OpenSubagent("child-1")
	a.OpenSubagent("child-2")
	if len(a.RailTabs) != 2 {
		t.Fatalf("两个子代理后标签数 = %d，期望 2", len(a.RailTabs))
	}

	a.OpenSubagent("child-1")
	if len(a.RailTabs) != 2 {
		t.Fatalf("重复打开后标签数 = %d，期望仍为 2", len(a.RailTabs))
	}
	if tab := a.ActiveRailTab(); tab == nil || tab.Sub != "child-1" {
		t.Fatalf("重复打开应切回原标签，活动 = %+v", tab)
	}
}

// TestOpenSubagentReplacesChooser 验证空的选择页原地变成子代理标签，不留下
// 一张空页。
func TestOpenSubagentReplacesChooser(t *testing.T) {
	a, _ := newTester(t)
	a.OpenRailTab(app.RailTabChooser)
	a.Subagents["child-1"] = &Subagent{ConvID: "child-1", Name: "explore", Status: SubagentRunning}

	a.OpenSubagent("child-1")

	if len(a.RailTabs) != 1 {
		t.Fatalf("标签数 = %d，期望 1（选择页原地变身）", len(a.RailTabs))
	}
	if tab := a.ActiveRailTab(); tab == nil || tab.Kind != app.RailTabSubagent {
		t.Fatalf("标签 = %+v，期望子代理", tab)
	}
}
