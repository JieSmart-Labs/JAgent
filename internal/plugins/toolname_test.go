package plugins

import (
	"strings"
	"testing"
)

// TestPluginToolNameSanitizes 覆盖拼接与清洗：正常、含非法字符、超长、空入参。
func TestPluginToolNameSanitizes(t *testing.T) {
	cases := []struct {
		name   string
		plugin string
		tool   string
		want   string
	}{
		{name: "普通", plugin: "demo", tool: "search", want: "plugin__demo__search"},
		{name: "连字符保留", plugin: "my-plugin", tool: "do-it", want: "plugin__my-plugin__do-it"},
		{name: "中文工具名退回 tool", plugin: "demo", tool: "读文件", want: "plugin__demo__tool"},
		{name: "斜杠与空格", plugin: "my plugin/v2", tool: "tools read", want: "plugin__my_plugin_v2__tools_read"},
		{name: "点号换成下划线", plugin: "a.b", tool: "c.d", want: "plugin__a_b__c_d"},
		{name: "插件为空", plugin: "", tool: "x", want: ""},
		{name: "工具为空退回 tool", plugin: "demo", tool: "", want: "plugin__demo__tool"},
	}
	for _, tc := range cases {
		if got := PluginToolName(tc.plugin, tc.tool); got != tc.want {
			t.Fatalf("%s: PluginToolName(%q,%q) = %q, want %q", tc.name, tc.plugin, tc.tool, got, tc.want)
		}
	}
}

// TestPluginToolNameLengthCap 检查超长名字被压在上限内，且插件名不被砍掉。
func TestPluginToolNameLengthCap(t *testing.T) {
	plugin := "demo"
	tool := strings.Repeat("x", 200)
	got := PluginToolName(plugin, tool)
	if len(got) > pluginToolNameLimit {
		t.Fatalf("name length = %d, want <= %d: %q", len(got), pluginToolNameLimit, got)
	}
	if !strings.HasPrefix(got, "plugin__demo__") {
		t.Fatalf("plugin name was truncated: %q", got)
	}
	// 插件名本身就长到放不下工具名时返回空串，而不是给出一个拆不开的名字。
	long := strings.Repeat("p", 70)
	if got := PluginToolName(long, "x"); got != "" {
		t.Fatalf("oversized plugin name should yield empty, got %q", got)
	}
}

// TestSplitPluginToolNameShape 覆盖往返与非法输入。
func TestSplitPluginToolNameShape(t *testing.T) {
	plugin, toolName, ok := SplitPluginToolName("plugin__demo__search")
	if !ok || plugin != "demo" || toolName != "search" {
		t.Fatalf("split = %q,%q,%v", plugin, toolName, ok)
	}
	// 工具名里带双下划线时只按第一个分隔符切，后半段原样保留。
	plugin, toolName, ok = SplitPluginToolName("plugin__demo__a__b")
	if !ok || plugin != "demo" || toolName != "a__b" {
		t.Fatalf("split nested = %q,%q,%v", plugin, toolName, ok)
	}
	for _, bad := range []string{"", "mcp__a__b", "plugin__", "plugin__demo", "plugin____x", "plugin__x__"} {
		if _, _, ok := SplitPluginToolName(bad); ok {
			t.Fatalf("%q should not split", bad)
		}
	}

	// 往返：拆回来的两个名字再拼一次必须与原名相同。
	for _, pair := range [][2]string{{"demo", "echo"}, {"my_plugin", "read_file"}, {"p1", "t2"}} {
		built := PluginToolName(pair[0], pair[1])
		plugin, toolName, ok := SplitPluginToolName(built)
		if !ok || plugin != pair[0] || toolName != pair[1] {
			t.Fatalf("round trip %q: got (%q, %q, %v)", built, plugin, toolName, ok)
		}
	}
}
