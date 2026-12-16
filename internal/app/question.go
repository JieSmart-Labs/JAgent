package app

import (
	"context"
	"strings"

	"jagent/internal/logx"
	"jagent/internal/tools"
)

// Question 与 QuestionOption 复用 internal/tools 的定义，方便视图层引用。
type (
	Question       = tools.Question
	QuestionOption = tools.QuestionOption
)

// QuestionAnswer 是用户在提问卡上提交的答复。
type QuestionAnswer struct {
	Answers   []string
	Extra     string
	Cancelled bool
}

// PendingQuestion 保存一张等待用户作答的 ask_user 工具卡的交互状态。
// Step 为当前步骤：0..len(Questions)-1 对应各题，len(Questions) 对应最后的「额外补充」页。
type PendingQuestion struct {
	Questions []Question
	Selected  []map[int]bool
	Custom    []string
	Extra     string
	Step      int
	Ch        chan QuestionAnswer
}

// TotalSteps 返回提问卡的总步骤数：全部问题数 + 最后一页「额外补充」。
func (pq *PendingQuestion) TotalSteps() int {
	if pq == nil {
		return 0
	}
	return len(pq.Questions) + 1
}

// IsExtraStep 报告当前是否处于最后一页「额外补充」。
func (pq *PendingQuestion) IsExtraStep() bool {
	return pq != nil && pq.Step >= len(pq.Questions)
}

// ParseQuestions 是 tools.ParseQuestions 的薄封装，供视图层读取问题列表。
func ParseQuestions(arguments string) ([]Question, error) {
	return tools.ParseQuestions(arguments)
}

func newPendingQuestion(qs []Question) *PendingQuestion {
	sel := make([]map[int]bool, len(qs))
	for i := range sel {
		sel[i] = map[int]bool{}
	}
	return &PendingQuestion{
		Questions: qs,
		Selected:  sel,
		Custom:    make([]string, len(qs)),
		Ch:        make(chan QuestionAnswer, 1),
	}
}

// AskUserTool 暂停当前代理回合，展示结构化提问卡等待用户回答，再把答案返回模型。
func (a *App) AskUserTool(ctx context.Context, call *ToolCall) ToolResult {
	qs, err := tools.ParseQuestions(call.Arguments)
	if err != nil {
		return ToolResult{Text: err.Error(), IsError: true}
	}
	if a.QuestionAsker != nil {
		ans, askErr := a.QuestionAsker(ctx, qs)
		if askErr != nil {
			return ToolResult{Text: askErr.Error(), IsError: true}
		}
		if ans.Cancelled {
			return ToolResult{Text: "用户跳过了本次提问。请根据已有信息说明假设或调整方案，不要原样重复提问。", IsError: true}
		}
		return ToolResult{Text: tools.FormatQuestionAnswers(qs, ans.Answers, ans.Extra)}
	}
	if a.Win == nil {
		return ToolResult{
			Text:    "当前环境不支持交互式提问卡片，请直接用文字向用户提出上述问题并等待下一轮回复。",
			IsError: true,
		}
	}
	snap, ok := turnSnapshotFrom(ctx)
	if !ok || snap.msgKey == 0 {
		return ToolResult{
			Text:    "当前调用上下文不支持交互式提问卡片，请直接用文字向用户提出问题并等待下一轮回复。",
			IsError: true,
		}
	}
	channelKey := ToolApprovalKey(snap.msgKey, snap.round, call.StreamIndex)
	pq := newPendingQuestion(qs)
	cancelPending := func() {
		select {
		case pq.Ch <- QuestionAnswer{Cancelled: true}:
		default:
		}
	}
	a.onMain(func() {
		if snap.epoch != a.ChatEpoch {
			cancelPending()
			return
		}
		m := a.messageByKey(snap.msgKey)
		if m == nil {
			cancelPending()
			return
		}
		part := m.ToolPart(snap.round, call.StreamIndex)
		if part == nil {
			cancelPending()
			return
		}
		part.Status = ToolAwaiting
		part.Approval = "等待用户回答"
		if a.PendingQuestions == nil {
			a.PendingQuestions = map[string]*PendingQuestion{}
		}
		a.PendingQuestions[channelKey] = pq
		a.persistMessage(m)
	})
	logx.Noticef("tool", "ask_user awaiting answers questions=%d key=%s", len(qs), channelKey)
	select {
	case ans := <-pq.Ch:
		a.onMainSync(func() { delete(a.PendingQuestions, channelKey) })
		if ans.Cancelled {
			return ToolResult{Text: "用户跳过了本次提问。请根据已有信息说明假设或调整方案，不要原样重复提问。", IsError: true}
		}
		return ToolResult{Text: tools.FormatQuestionAnswers(qs, ans.Answers, ans.Extra)}
	case <-ctx.Done():
		a.onMainSync(func() { delete(a.PendingQuestions, channelKey) })
		return ToolResult{Text: "提问已取消。", IsError: true}
	}
}

// PendingQuestionFor 返回指定工具卡正在等待作答的提问状态；没有时为 nil。
func (a *App) PendingQuestionFor(msgKey, round, index int) *PendingQuestion {
	if a.PendingQuestions == nil {
		return nil
	}
	return a.PendingQuestions[ToolApprovalKey(msgKey, round, index)]
}

// ToggleQuestionOption 切换提问卡中某个选项的选中状态。单选会互斥替换，多选会反转。
func (a *App) ToggleQuestionOption(msgKey, round, index, qIdx, optIdx int) {
	pq := a.PendingQuestionFor(msgKey, round, index)
	if pq == nil || qIdx < 0 || qIdx >= len(pq.Questions) {
		return
	}
	q := pq.Questions[qIdx]
	if optIdx < 0 || optIdx >= len(q.Options) {
		return
	}
	if pq.Selected[qIdx] == nil {
		pq.Selected[qIdx] = map[int]bool{}
	}
	if q.MultiSelect {
		if pq.Selected[qIdx][optIdx] {
			delete(pq.Selected[qIdx], optIdx)
		} else {
			pq.Selected[qIdx][optIdx] = true
		}
		return
	}
	wasSelected := pq.Selected[qIdx][optIdx]
	clear(pq.Selected[qIdx])
	if !wasSelected {
		pq.Selected[qIdx][optIdx] = true
	}
}

// QuestionAnswered 报告第 qIdx 题是否已至少选择一个选项或填写自定义回答。
func QuestionAnswered(pq *PendingQuestion, qIdx int) bool {
	if pq == nil || qIdx < 0 || qIdx >= len(pq.Questions) {
		return false
	}
	return len(pq.Selected[qIdx]) > 0 || strings.TrimSpace(pq.Custom[qIdx]) != ""
}

// CanAdvanceQuestion 报告当前步骤是否可以进入下一步。
func CanAdvanceQuestion(pq *PendingQuestion) bool {
	if pq == nil || len(pq.Questions) == 0 {
		return false
	}
	if pq.IsExtraStep() {
		return CanSubmitQuestion(pq)
	}
	return QuestionAnswered(pq, pq.Step)
}

// CanSubmitQuestion 报告每个问题是否都至少选择了一个选项或填写了自定义补充。
func CanSubmitQuestion(pq *PendingQuestion) bool {
	if pq == nil || len(pq.Questions) == 0 {
		return false
	}
	for i := range pq.Questions {
		if !QuestionAnswered(pq, i) {
			return false
		}
	}
	return true
}

// NextQuestionStep 在当前问题已作答时切到下一题；最后一题之后进入「额外补充」页。
func (a *App) NextQuestionStep(msgKey, round, index int) {
	pq := a.PendingQuestionFor(msgKey, round, index)
	if pq == nil || pq.IsExtraStep() || !CanAdvanceQuestion(pq) {
		return
	}
	pq.Step++
}

// PrevQuestionStep 返回上一题。
func (a *App) PrevQuestionStep(msgKey, round, index int) {
	pq := a.PendingQuestionFor(msgKey, round, index)
	if pq == nil || pq.Step <= 0 {
		return
	}
	pq.Step--
}

// QuestionAnswerPreview 返回第 qIdx 题当前的作答摘要，供「额外补充」页提交前回顾。
func QuestionAnswerPreview(pq *PendingQuestion, qIdx int) string {
	if pq == nil || qIdx < 0 || qIdx >= len(pq.Questions) {
		return ""
	}
	q := pq.Questions[qIdx]
	var parts []string
	for j, opt := range q.Options {
		if pq.Selected[qIdx][j] {
			parts = append(parts, opt.Label)
		}
	}
	if custom := strings.TrimSpace(pq.Custom[qIdx]); custom != "" {
		parts = append(parts, custom)
	}
	return strings.Join(parts, "；")
}

// collectQuestionAnswers 按选项顺序拼接选中标签与自定义补充文本。
func collectQuestionAnswers(pq *PendingQuestion) []string {
	out := make([]string, len(pq.Questions))
	for i, q := range pq.Questions {
		var parts []string
		for j, opt := range q.Options {
			if pq.Selected[i][j] {
				parts = append(parts, opt.Label)
			}
		}
		if custom := strings.TrimSpace(pq.Custom[i]); custom != "" {
			parts = append(parts, custom)
		}
		out[i] = strings.Join(parts, "；")
	}
	return out
}

// SubmitQuestionAnswer 提交提问卡的当前选择并恢复代理回合。
func (a *App) SubmitQuestionAnswer(msgKey, round, index int) {
	key := ToolApprovalKey(msgKey, round, index)
	pq, ok := a.PendingQuestions[key]
	if !ok || !CanSubmitQuestion(pq) {
		return
	}
	ans := QuestionAnswer{Answers: collectQuestionAnswers(pq), Extra: strings.TrimSpace(pq.Extra)}
	select {
	case pq.Ch <- ans:
	default:
	}
	delete(a.PendingQuestions, key)
	if m := a.messageByKey(msgKey); m != nil {
		if call := m.ToolPart(round, index); call != nil {
			call.Status = ToolPending
			call.Approval = ""
			a.ChatList.HoldPlace()
			a.persistMessage(m)
		}
	}
}

// CancelQuestion 跳过提问卡并恢复代理回合，让模型按已有信息继续或调整。
func (a *App) CancelQuestion(msgKey, round, index int) {
	key := ToolApprovalKey(msgKey, round, index)
	pq, ok := a.PendingQuestions[key]
	if !ok {
		return
	}
	select {
	case pq.Ch <- QuestionAnswer{Cancelled: true}:
	default:
	}
	delete(a.PendingQuestions, key)
	if m := a.messageByKey(msgKey); m != nil {
		if call := m.ToolPart(round, index); call != nil {
			call.Status = ToolPending
			call.Approval = ""
			a.ChatList.HoldPlace()
			a.persistMessage(m)
		}
	}
}
