package tool

import "testing"

func TestHasCompoundShellSyntaxQuotesAndOperators(t *testing.T) {
	safe := []string{
		`go test -run 'TestA|TestB' ./...`,
		`grep -r 'x>y' internal/`,
		`echo "a|b;c>d"`,
		`git status -s`,
	}
	for _, cmd := range safe {
		if HasCompoundShellSyntax(cmd) {
			t.Errorf("false positive compound syntax for %q", cmd)
		}
	}

	compound := []string{
		`ls && rm -rf /`,
		`echo hi | sh`,
		`cat a; whoami`,
		`echo "$(whoami)"`,
		"echo `id`",
		"echo a\nrm -rf /",
		`cat a > /tmp/out`,
	}
	for _, cmd := range compound {
		if !HasCompoundShellSyntax(cmd) {
			t.Errorf("missed compound syntax for %q", cmd)
		}
	}
}

// TestProtectedRiskAlwaysAsks 验证受保护文件在任何权限档位下都要审批，
// 包括完全访问模式：文件保护优先于权限档位。
func TestProtectedRiskAlwaysAsks(t *testing.T) {
	spec := Spec{Name: "read_file"}
	for _, mode := range []int{PermissionAsk, PermissionAuto, PermissionFull} {
		if !NeedsApproval(mode, RiskProtected, spec, "read_file", `{"path":"x"}`) {
			t.Fatalf("mode %d: RiskProtected must ask", mode)
		}
	}
	// 其余风险在完全访问模式下仍然免问，确认上面的分支没有放大成全局。
	if NeedsApproval(PermissionFull, RiskExec, Spec{Name: "bash"}, "bash", `{"command":"ls"}`) {
		t.Fatal("PermissionFull should still bypass ordinary risks")
	}
}
