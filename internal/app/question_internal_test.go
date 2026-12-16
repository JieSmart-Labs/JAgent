package app

import (
	"context"
	"errors"
	"strings"
	"testing"

	"jagent/internal/prompt"
)

func TestAskUserToolScopeAndRisk(t *testing.T) {
	a := NewApp()
	spec, ok := a.ToolSpecNamed("ask_user")
	if !ok {
		t.Fatal("ask_user not registered")
	}
	if spec.Mutating || !spec.ReadOnly {
		t.Fatalf("ask_user should be read-only and non-mutating: %+v", spec)
	}
	if risk := a.ToolRiskOf(&ToolCall{Name: "ask_user", Arguments: `{}`}, spec); risk != RiskRead {
		t.Fatalf("ask_user risk = %v, want RiskRead", risk)
	}

	// 计划模式下主代理仍保留 ask_user，用于动手前澄清需求。
	planSpecs := a.toolSpecs(true)
	foundInPlan := false
	for _, s := range planSpecs {
		if s.Name == "ask_user" {
			foundInPlan = true
			break
		}
	}
	if !foundInPlan {
		t.Fatal("ask_user missing in plan mode")
	}

	// 子代理与 IM 通道不能拿到 ask_user。
	for _, s := range a.subagentSpecs(a.defaultAgent(), false) {
		if s.Name == "ask_user" {
			t.Fatal("ask_user leaked to general subagent")
		}
	}
	for _, s := range a.imToolSpecs(true) {
		if s.Name == "ask_user" {
			t.Fatal("ask_user leaked to IM channel")
		}
	}
}

func TestAskUserToolAskerAndHeadlessFallback(t *testing.T) {
	raw := `{"questions":[{"header":"范围","question":"只改当前包还是全仓？","options":[{"label":"仅当前包"},{"label":"全仓替换"}]}]}`

	a := NewApp()
	// 无窗口且未注入 QuestionAsker 时返回清晰错误，引导模型用文本提问。
	res := a.AskUserTool(context.Background(), &ToolCall{Name: "ask_user", Arguments: raw})
	if !res.IsError || !strings.Contains(res.Text, "直接用文字") {
		t.Fatalf("expected headless fallback error, got %+v", res)
	}

	// 注入 QuestionAsker 返回答案与额外补充。
	a.QuestionAsker = func(_ context.Context, qs []Question) (QuestionAnswer, error) {
		if len(qs) != 1 || qs[0].Header != "范围" {
			t.Fatalf("unexpected questions: %+v", qs)
		}
		return QuestionAnswer{Answers: []string{"仅当前包"}, Extra: "尽量少改动导出 API"}, nil
	}
	res = a.AskUserTool(context.Background(), &ToolCall{Name: "ask_user", Arguments: raw})
	if res.IsError || !strings.Contains(res.Text, "回答：仅当前包") || !strings.Contains(res.Text, "额外补充：尽量少改动导出 API") {
		t.Fatalf("unexpected answer result: %+v", res)
	}

	// 注入 QuestionAsker 模拟用户跳过。
	a.QuestionAsker = func(_ context.Context, _ []Question) (QuestionAnswer, error) {
		return QuestionAnswer{Cancelled: true}, nil
	}
	res = a.AskUserTool(context.Background(), &ToolCall{Name: "ask_user", Arguments: raw})
	if !res.IsError || !strings.Contains(res.Text, "跳过") {
		t.Fatalf("expected cancel result, got %+v", res)
	}
}

func TestPendingQuestionInteractionFlow(t *testing.T) {
	a := NewApp()
	qs := []Question{
		{
			Question: "采用哪种模式？",
			Options:  []QuestionOption{{Label: "A"}, {Label: "B"}},
		},
		{
			Question:    "开启哪些检查？",
			MultiSelect: true,
			Options:     []QuestionOption{{Label: "Lint"}, {Label: "Race"}},
		},
	}
	pq := newPendingQuestion(qs)
	key := ToolApprovalKey(1, 0, 0)
	a.PendingQuestions[key] = pq

	if pq.TotalSteps() != 3 || pq.Step != 0 || pq.IsExtraStep() {
		t.Fatalf("unexpected initial step state: step=%d total=%d", pq.Step, pq.TotalSteps())
	}
	if CanAdvanceQuestion(pq) || CanSubmitQuestion(pq) {
		t.Fatal("should not advance or submit before answering")
	}
	// 未作答时点下一步不前进
	a.NextQuestionStep(1, 0, 0)
	if pq.Step != 0 {
		t.Fatalf("advanced on unanswered step: %d", pq.Step)
	}

	// 第 1 题单选互斥切换 -> 进入第 2 题
	a.ToggleQuestionOption(1, 0, 0, 0, 0)
	a.ToggleQuestionOption(1, 0, 0, 0, 1)
	if pq.Selected[0][0] || !pq.Selected[0][1] {
		t.Fatalf("single-select should be mutually exclusive: %+v", pq.Selected[0])
	}
	a.NextQuestionStep(1, 0, 0)
	if pq.Step != 1 || pq.IsExtraStep() {
		t.Fatalf("expected step 1, got %d", pq.Step)
	}

	// 第 2 题多选可叠加 + 自定义补充 -> 进入「额外补充」页
	a.ToggleQuestionOption(1, 0, 0, 1, 0)
	a.ToggleQuestionOption(1, 0, 0, 1, 1)
	pq.Custom[1] = "顺便跑 vet"
	a.NextQuestionStep(1, 0, 0)
	if pq.Step != 2 || !pq.IsExtraStep() {
		t.Fatalf("expected extra step (2), got %d", pq.Step)
	}
	// 支持返回上一步再前进回额外补充页
	a.PrevQuestionStep(1, 0, 0)
	if pq.Step != 1 {
		t.Fatalf("expected step 1 after prev, got %d", pq.Step)
	}
	a.NextQuestionStep(1, 0, 0)
	if !pq.IsExtraStep() {
		t.Fatal("expected to return to extra step")
	}
	pq.Extra = "  先别改数据库迁移  "
	if !CanSubmitQuestion(pq) {
		t.Fatal("should be submittable once all questions answered")
	}

	a.SubmitQuestionAnswer(1, 0, 0)
	if a.PendingQuestionFor(1, 0, 0) != nil {
		t.Fatal("pending question not removed after submit")
	}
	ans := <-pq.Ch
	if ans.Cancelled || len(ans.Answers) != 2 || ans.Answers[0] != "B" || ans.Answers[1] != "Lint；Race；顺便跑 vet" || ans.Extra != "先别改数据库迁移" {
		t.Fatalf("unexpected submitted answer: %+v", ans)
	}

	// 跳过流程
	pq2 := newPendingQuestion(qs[:1])
	a.PendingQuestions[key] = pq2
	a.CancelQuestion(1, 0, 0)
	if a.PendingQuestionFor(1, 0, 0) != nil {
		t.Fatal("pending question not removed after cancel")
	}
	ans2 := <-pq2.Ch
	if !ans2.Cancelled {
		t.Fatalf("expected cancelled answer, got %+v", ans2)
	}
}

func TestPromptClarificationDiscipline(t *testing.T) {
	mainPrompt := prompt.Build(prompt.Input{Workspace: "/tmp/ws"})
	for _, want := range []string{"澄清与执行纪律", "ask_user", "先查后问", "失败止损", "改动与验证"} {
		if !strings.Contains(mainPrompt, want) {
			t.Errorf("main prompt missing %q", want)
		}
	}
	planPrompt := prompt.Build(prompt.Input{Workspace: "/tmp/ws", PlanMode: true})
	if strings.Contains(planPrompt, "改动与验证") {
		t.Error("plan mode prompt should omit 改动与验证")
	}
	agentPrompt := prompt.BuildAgent(prompt.AgentInput{Name: "general", Workspace: "/tmp/ws"})
	if !strings.Contains(agentPrompt, "列出缺口回报主代理") {
		t.Error("subagent prompt missing gap-reporting guardrail")
	}
	callPrompt := prompt.BuildCall("/tmp/ws", false)
	if !strings.Contains(callPrompt, "关键歧义") {
		t.Error("call prompt missing ambiguity clarification rule")
	}
}

func TestQuestionEdgeCasesAndCoverage(t *testing.T) {
	var nilPQ *PendingQuestion
	if nilPQ.TotalSteps() != 0 || nilPQ.IsExtraStep() || QuestionAnswered(nilPQ, 0) || CanAdvanceQuestion(nilPQ) || CanSubmitQuestion(nilPQ) || QuestionAnswerPreview(nilPQ, 0) != "" {
		t.Fatal("nil PendingQuestion helpers should return zero/false")
	}

	a := NewApp()
	a.PendingQuestions = nil
	if a.PendingQuestionFor(1, 0, 0) != nil {
		t.Fatal("nil map should return nil")
	}
	a.PendingQuestions = map[string]*PendingQuestion{}

	// 非法参数应直接返回错误。
	if res := a.AskUserTool(context.Background(), &ToolCall{Name: "ask_user", Arguments: `{}`}); !res.IsError {
		t.Fatalf("expected invalid args error, got %+v", res)
	}
	// QuestionAsker 返回错误时原样透传。
	a.QuestionAsker = func(_ context.Context, _ []Question) (QuestionAnswer, error) {
		return QuestionAnswer{}, context.Canceled
	}
	raw := `{"questions":[{"question":"q1","options":[{"label":"a"},{"label":"b"}]}]}`
	if res := a.AskUserTool(context.Background(), &ToolCall{Name: "ask_user", Arguments: raw}); !res.IsError {
		t.Fatalf("expected asker error, got %+v", res)
	}

	// 覆盖越界、多选反选、步骤 0 回退、以及卡片状态复位。
	m := a.Chat.Add(ChatAssistant, "", ChatStreaming)
	m.Parts = []ChatPart{{Kind: PartTool, Round: 0, Tool: &ToolCall{Name: "ask_user", Status: ToolAwaiting, StreamIndex: 0}}}
	qs := []Question{{Question: "多选题", MultiSelect: true, Options: []QuestionOption{{Label: "X"}, {Label: "Y"}}}}
	pq := newPendingQuestion(qs)
	a.PendingQuestions[ToolApprovalKey(m.Key, 0, 0)] = pq

	a.PrevQuestionStep(m.Key, 0, 0)
	a.ToggleQuestionOption(m.Key, 0, 0, -1, 0)
	a.ToggleQuestionOption(m.Key, 0, 0, 0, 99)
	a.ToggleQuestionOption(m.Key, 0, 0, 0, 0)
	a.ToggleQuestionOption(m.Key, 0, 0, 0, 0) // 反选
	if QuestionAnswered(pq, 0) {
		t.Fatal("multi-select uncheck failed")
	}
	a.ToggleQuestionOption(m.Key, 0, 0, 0, 1)
	a.NextQuestionStep(m.Key, 0, 0)
	if !CanAdvanceQuestion(pq) || QuestionAnswerPreview(pq, 0) != "Y" {
		t.Fatalf("unexpected extra step state: preview=%q", QuestionAnswerPreview(pq, 0))
	}
	a.CancelQuestion(m.Key, 0, 0)
	if call := m.ToolPart(0, 0); call == nil || call.Status != ToolPending {
		t.Fatalf("cancel did not reset card status: %+v", call)
	}
	// 重复 Cancel / Submit 未知 key 不应 panic。
	a.CancelQuestion(m.Key, 0, 0)
	a.SubmitQuestionAnswer(m.Key, 0, 0)
}

// TestAskUserToolAskerError 覆盖注入的提问器返回错误：错误要原样交给模型，
// 而不是吞掉后假装用户没回答。
func TestAskUserToolAskerError(t *testing.T) {
	raw := `{"questions":[{"question":"选哪个？","options":[{"label":"A"},{"label":"B"}]}]}`
	a := NewApp()
	a.QuestionAsker = func(context.Context, []Question) (QuestionAnswer, error) {
		return QuestionAnswer{}, errAskerFailed
	}
	res := a.AskUserTool(context.Background(), &ToolCall{Name: "ask_user", Arguments: raw})
	if !res.IsError || !strings.Contains(res.Text, "提问器不可用") {
		t.Fatalf("expected asker error propagated, got %+v", res)
	}
}

// errAskerFailed 是测试用的固定错误。
var errAskerFailed = errors.New("提问器不可用")

// TestAskUserToolInvalidArguments 覆盖参数校验失败：结构非法时立刻返回错误，
// 不去弹一张画不出来的卡。
func TestAskUserToolInvalidArguments(t *testing.T) {
	a := NewApp()
	a.QuestionAsker = func(context.Context, []Question) (QuestionAnswer, error) {
		t.Fatal("asker must not run for invalid arguments")
		return QuestionAnswer{}, nil
	}
	res := a.AskUserTool(context.Background(), &ToolCall{Name: "ask_user", Arguments: `{"questions":[]}`})
	if !res.IsError {
		t.Fatalf("expected validation error, got %+v", res)
	}
}

// TestAskUserToolWithoutSnapshot 覆盖没有回合快照的情形（例如未来某个不走
// executeToolCall 的调用点）：必须回退成文本提问的提示，而不是挂住等一张
// 永远画不出来的卡。
func TestAskUserToolWithoutSnapshot(t *testing.T) {
	raw := `{"questions":[{"question":"选哪个？","options":[{"label":"A"},{"label":"B"}]}]}`
	a := NewApp()
	// 伪造一个有窗口的 App 最容易踩到"挂住"：这里只验证没快照时的返回值，
	// 所以直接调内部判定部分——用 nil ctx 走 turnSnapshotFrom 的失败分支。
	res := a.AskUserTool(context.Background(), &ToolCall{Name: "ask_user", Arguments: raw})
	if !res.IsError {
		t.Fatalf("expected error without window, got %+v", res)
	}
	// 有快照但 msgKey 为 0 时同样回退。
	ctx := withTurnSnapshot(context.Background(), turnContext{}, 1, 0, 0)
	res = a.AskUserTool(ctx, &ToolCall{Name: "ask_user", Arguments: raw})
	if !res.IsError || !strings.Contains(res.Text, "直接用文字") {
		t.Fatalf("expected text fallback for zero msgKey, got %+v", res)
	}
}
