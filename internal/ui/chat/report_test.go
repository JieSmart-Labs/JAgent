package chat

import (
	"strings"
	"testing"
)

func TestStripReportHeaderUnwrapsSubagentReportTag(t *testing.T) {
	raw := "【子代理 general 汇报】\n\n<subagent-report agent=\"general\" status=\"done\">\n## 结论\n\n- 全部通过\n</subagent-report>"
	got := stripReportHeader(raw)
	if strings.Contains(got, "<subagent-report") || strings.Contains(got, "</subagent-report>") || strings.Contains(got, "【子代理") {
		t.Fatalf("wrapper not stripped: %q", got)
	}
	if !strings.HasPrefix(got, "## 结论") || !strings.Contains(got, "- 全部通过") {
		t.Fatalf("markdown body damaged: %q", got)
	}
}
