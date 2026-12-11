package chat

import (
	"testing"

	"jagent/internal/app"
	"jagent/internal/ui/kit"
)

// TestPluginToolCard 钉住插件工具卡的三处展示：动作词是「插件」，标题是
// 「插件 <插件> · <工具>」的一行，图标是设置页插件分区同款的拼图块。
func TestPluginToolCard(t *testing.T) {
	call := &app.ToolCall{
		Name:      "plugin__demo__echo",
		Arguments: `{"text":"hi"}`,
	}

	if got := toolTitle(call); got != "插件" {
		t.Fatalf("toolTitle = %q, want 插件", got)
	}
	if got := toolHeadline(call); got != "插件 demo · echo" {
		t.Fatalf("toolHeadline = %q, want 插件 demo · echo", got)
	}
	if got := toolIcon(call); got != kit.IconPuzzle {
		t.Fatalf("toolIcon = %q, want %q", got.Name(), kit.IconPuzzle.Name())
	}
}

// TestPluginToolCardMalformed 校验前缀存在但格式不完整的名字：标题退回
// 动作词而不是空串，仍能看出这是一次插件调用。
func TestPluginToolCardMalformed(t *testing.T) {
	call := &app.ToolCall{Name: "plugin__broken"}
	if got := toolTitle(call); got != "插件" {
		t.Fatalf("toolTitle = %q, want 插件", got)
	}
	if got := toolHeadline(call); got != "插件" {
		t.Fatalf("toolHeadline = %q, want 插件", got)
	}
}
