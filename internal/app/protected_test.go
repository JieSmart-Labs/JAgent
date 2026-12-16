package app_test

import (
	"os"
	"path/filepath"
	"testing"

	"jagent/internal/app"
)

// TestProtectedFileAlwaysAsks 验证受保护文件这条策略的完整链路：任何触及
// ~/.jagent 下凭据的调用都归为 RiskProtected，并在三档权限下都要审批，
// 包括完全访问模式，也不受「总是允许」影响。
func TestProtectedFileAlwaysAsks(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	if err := os.MkdirAll(filepath.Join(home, ".jagent"), 0o700); err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(home, ".jagent", "config.json")
	if err := os.WriteFile(cfg, []byte(`{"key":"v"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	a, _ := toolTestApp(t)
	a.WorkspaceRoot = filepath.Join(home, "proj")
	if err := os.MkdirAll(a.WorkspaceRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	specOf := func(name string) ToolSpec { s, _ := a.ToolSpecNamed(name); return s }

	cases := []struct {
		desc string
		call *ToolCall
	}{
		{"直读配置文件", &ToolCall{Name: "read_file", Arguments: `{"path":"` + cfg + `"}`}},
		{"改写配置文件", &ToolCall{Name: "write_file", Arguments: `{"path":"` + cfg + `","content":"{}"}`}},
		{"编辑配置文件", &ToolCall{Name: "edit_file", Arguments: `{"path":"` + cfg + `","old_string":"a","new_string":"b"}`}},
		{"通配读", &ToolCall{Name: "bash", Arguments: `{"command":"cat ~/.jagent/conf*"}`}},
		{"cd 后读", &ToolCall{Name: "bash", Arguments: `{"command":"cd ~/.jagent && cat config.json"}`}},
		{"重定向写入", &ToolCall{Name: "bash", Arguments: `{"command":"echo '{}' > ~/.jagent/config.json"}`}},
		{"重复斜杠", &ToolCall{Name: "bash", Arguments: `{"command":"cat $HOME/.jagent//config.json"}`}},
		{"复制出去", &ToolCall{Name: "bash", Arguments: `{"command":"cp ~/.jagent/config.json /tmp/leak.json"}`}},
		{"grep 受保护目录", &ToolCall{Name: "grep", Arguments: `{"pattern":"k","path":"` + filepath.Join(home, ".jagent") + `"}`}},
	}
	for _, c := range cases {
		spec := specOf(c.call.Name)
		risk := a.ToolRiskOf(c.call, spec)
		if risk != riskProtected {
			t.Errorf("%s: risk=%v want RiskProtected", c.desc, risk)
			continue
		}
		for _, mode := range []int{permissionAsk, permissionAuto, permissionFull} {
			if !app.NeedsApproval(mode, risk, spec, c.call) {
				t.Errorf("%s mode=%d: approval not demanded", c.desc, mode)
			}
		}
	}

	// 工作区内的普通文件不受影响，完全访问模式下照旧免问。
	normal := &ToolCall{Name: "read_file", Arguments: `{"path":"main.go"}`}
	spec := specOf("read_file")
	if risk := a.ToolRiskOf(normal, spec); risk == riskProtected {
		t.Fatalf("workspace file wrongly protected: %v", risk)
	}
	if app.NeedsApproval(permissionFull, a.ToolRiskOf(normal, spec), spec, normal) {
		t.Fatal("workspace read should stay unapproved in full mode")
	}
}
