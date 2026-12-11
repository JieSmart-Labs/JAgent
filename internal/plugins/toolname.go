package plugins

import (
	"strings"

	"jagent/internal/tool"
)

// 插件工具在模型眼里叫 plugin__<插件>__<工具>。插件名由清单校验过，工具名
// 由插件自己给出，两者都可能带模型函数名不接受的字符，因此拼装时统一清洗，
// 并整体压在模型 API 对函数名的 64 字符上限内。

// PluginToolName 把插件名与插件的原始工具名拼成 plugin__<插件>__<工具>。
// 非法字符替换为下划线，连续下划线压成一个，整体不超过 64 字符。插件名
// 清洗后为空（清单已限制为 ascii，正常不会发生）时返回空串；工具名清洗
// 后为空时退回 tool，保证模型至少看到一个能调用的名字。
func PluginToolName(plugin, toolName string) string {
	plugin = sanitizePluginName(plugin)
	toolName = sanitizePluginName(toolName)
	if plugin == "" {
		return ""
	}
	if toolName == "" {
		toolName = "tool"
	}
	name := tool.PluginPrefix + plugin + "__" + toolName
	if len(name) <= pluginToolNameLimit {
		return name
	}
	// 超长时先砍工具名：插件名是来源标识，砍掉就分不清是哪个插件。
	keep := pluginToolNameLimit - len(tool.PluginPrefix) - len(plugin) - 2
	if keep < 1 {
		return ""
	}
	return tool.PluginPrefix + plugin + "__" + toolName[:keep]
}

// SplitPluginToolName 把 plugin__<插件>__<工具> 拆回插件名与工具名。前缀
// 不在、只有一段或任一段为空时返回 false。
func SplitPluginToolName(name string) (plugin, toolName string, ok bool) {
	if !strings.HasPrefix(name, tool.PluginPrefix) {
		return "", "", false
	}
	rest := strings.TrimPrefix(name, tool.PluginPrefix)
	parts := strings.SplitN(rest, "__", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", "", false
	}
	return parts[0], parts[1], true
}

// pluginToolNameLimit 与 MCP 工具名共用模型 API 的函数名上限。
const pluginToolNameLimit = 64

// sanitizePluginName 把插件名或工具名规范成函数名可用的形式：字母、数字、
// 下划线与连字符保留，其余替换为下划线，再压掉首尾与连续下划线。与
// internal/mcp 的清洗规则同源，但两包互不依赖，各自保留一份。
func sanitizePluginName(name string) string {
	name = strings.TrimSpace(name)
	var b strings.Builder
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_', r == '-':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	out := strings.Trim(b.String(), "_")
	for strings.Contains(out, "__") {
		out = strings.ReplaceAll(out, "__", "_")
	}
	return out
}
