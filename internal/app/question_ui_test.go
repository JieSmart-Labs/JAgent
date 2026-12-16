package app_test

import (
	"testing"

	"jagent/internal/app"
)

// TestToolQuestionCardWizard 验证 ask_user 提问卡在桌面视图中按步骤渲染：
// 第 1 步选题 -> 点击「下一步：额外补充」-> 第 2 步查看已选预览 -> 点击「提交回答」。
func TestToolQuestionCardWizard(t *testing.T) {
	a, tt := newTester(t)
	a.Chat.Add(chatUser, "帮我重构配置模块", chatDone)
	m := a.Chat.Add(chatAssistant, "", chatStreaming)
	args := `{"questions":[{"header":"范围","question":"只改当前包还是全仓？","options":[{"label":"仅当前包","description":"风险最小"},{"label":"全仓替换","description":"一次统一"}]}]}`
	m.Parts = []ChatPart{{Kind: partTool, Round: 0, Tool: &ToolCall{
		ID: "call_q1", Name: "ask_user", Arguments: args,
		Status: toolAwaiting, Approval: "等待用户回答", StreamIndex: 0,
	}}}
	qs, err := app.ParseQuestions(args)
	if err != nil {
		t.Fatal(err)
	}
	ch := make(chan app.QuestionAnswer, 1)
	a.PendingQuestions[toolApprovalKey(m.Key, 0, 0)] = &app.PendingQuestion{
		Questions: qs,
		Selected:  []map[int]bool{{}},
		Custom:    []string{""},
		Ch:        ch,
	}
	tt.Frame()

	for _, want := range []string{"第 1 / 2 步", "范围", "只改当前包还是全仓？", "仅当前包", "下一步：额外补充", "跳过"} {
		if !tt.HasText(want) {
			t.Fatalf("step 1 missing %q in %q", want, tt.Texts())
		}
	}

	click(t, tt, "仅当前包")
	click(t, tt, "下一步：额外补充")

	for _, want := range []string{"第 2 / 2 步 · 额外补充", "已选回答", "仅当前包", "额外补充（可选）", "上一步", "提交回答"} {
		if !tt.HasText(want) {
			t.Fatalf("step 2 missing %q in %q", want, tt.Texts())
		}
	}

	click(t, tt, "提交回答")
	select {
	case ans := <-ch:
		if ans.Cancelled || len(ans.Answers) != 1 || ans.Answers[0] != "仅当前包" {
			t.Fatalf("unexpected answer %+v", ans)
		}
	default:
		t.Fatal("question answer was not sent")
	}
	call := m.ToolPart(0, 0)
	if call == nil || call.Status != toolPending {
		t.Fatalf("call %+v", call)
	}
}
