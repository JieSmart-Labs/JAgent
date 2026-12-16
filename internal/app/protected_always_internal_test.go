package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// TestProtectedToolIgnoresAlwaysAllow 守住本次改动的核心承诺：受保护文件的
// 调用即使已经在「总是允许」表里，也必须重新问一次；普通调用仍然可以被
// 记住。这是"文件保护优先于用户勾选"的唯一实现点。
func TestProtectedToolIgnoresAlwaysAllow(t *testing.T) {
	// zzMoreChatApp 自己会设 HOME，受保护路径必须建在它之后再取，否则会被
	// 换成另一个临时目录而落在保护范围外。
	a := zzMoreChatApp(t)
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(home, ".jagent"), 0o700); err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(home, ".jagent", "config.json")
	if err := os.WriteFile(cfg, []byte(`{"key":"v"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	spec, ok := a.ToolSpecNamed("read_file")
	if !ok {
		t.Fatal("read_file not registered")
	}

	protected := &ToolCall{Name: "read_file", Arguments: `{"path":"` + cfg + `"}`}
	normal := &ToolCall{Name: "read_file", Arguments: `{"path":"main.go"}`}

	// 即使两笔都已记录为「总是允许」，受保护那笔仍要问，普通那笔不问。
	a.ToolAlways[ApprovalKey(protected)] = true
	a.ToolAlways[ApprovalKey(normal)] = true

	riskProtectedTool := a.ToolRiskOf(protected, spec)
	if riskProtectedTool != RiskProtected {
		t.Fatalf("protected risk = %v, want RiskProtected", riskProtectedTool)
	}
	if !a.requiresApproval(PermissionFull, riskProtectedTool, spec, protected) {
		t.Fatal("protected call must ask despite always-allow and full mode")
	}

	riskNormal := a.ToolRiskOf(normal, spec)
	if a.requiresApproval(PermissionFull, riskNormal, spec, normal) {
		t.Fatal("ordinary always-allowed call should not ask")
	}

	// 受保护调用走审批时由审批器决定，与「总是允许」无关。
	call := &ToolCall{Name: "read_file", Arguments: `{"path":"` + cfg + `"}`, StreamIndex: 0}
	a.ToolApprover = func(*ToolCall, ToolSpec) bool { return true }
	if !a.askToolApproval(context.Background(), a.ChatEpoch, 1, 0, call, spec, RiskProtected) {
		t.Fatal("approver said yes, expect approved")
	}
}

// TestExecuteToolCallAsksForProtectedInFullMode 走一遍主回合的真实执行链路：
// 完全访问模式下普通读文件不问，但读受保护配置文件必须停在审批上——说明
// 文件保护的判定确实接在 executeToolCall 里，而不只是单测里的独立函数。
func TestExecuteToolCallAsksForProtectedInFullMode(t *testing.T) {
	a := zzMoreChatApp(t)
	zzMoreChatProvider(a)
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(home, ".jagent"), 0o700); err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(home, ".jagent", "config.json")
	if err := os.WriteFile(cfg, []byte(`{"key":"v"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	turn := zzMoreChatTurn(t, a)
	turn.permission = PermissionFull

	// 审批器记下它被问过几次：受保护调用必须恰好问一次。
	asked := 0
	a.ToolApprover = func(*ToolCall, ToolSpec) bool { asked++; return true }

	m := zzMoreChatToolMessage(t, a, &ToolCall{Name: "read_file", Arguments: `{"path":"` + cfg + `"}`, Status: ToolPending})
	call := &ToolCall{Name: "read_file", Arguments: `{"path":"` + cfg + `"}`, Status: ToolPending}
	a.executeToolCall(context.Background(), a.ChatEpoch, m.Key, 0, call, turn)
	if asked != 1 {
		t.Fatalf("protected call asked %d times, want 1", asked)
	}

	// 同一笔再跑一次仍然要问：受保护调用不因上一次批准而被记住。
	asked = 0
	m2 := zzMoreChatToolMessage(t, a, &ToolCall{Name: "read_file", Arguments: `{"path":"` + cfg + `"}`, Status: ToolPending})
	call2 := &ToolCall{Name: "read_file", Arguments: `{"path":"` + cfg + `"}`, Status: ToolPending}
	a.executeToolCall(context.Background(), a.ChatEpoch, m2.Key, 0, call2, turn)
	if asked != 1 {
		t.Fatalf("second protected call asked %d times, want 1", asked)
	}
}
