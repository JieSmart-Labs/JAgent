package app

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"jagent/internal/logx"

	"github.com/egoist/mygo/ui/richtext"
)

// suggestionPrompt 指示模型只预测用户的下一条消息。预测请求不带工具，
// 也不进入会话历史。
const suggestionPrompt = `你要站在对话中用户的第一人称视角，预测用户接下来最可能发送的一条消息。
只输出这条消息本身，不要解释、不要引号、不要 Markdown，也不要以“预测”或“用户”开头。
使用与用户相同的语言，尽量简短：一句话，不超过 40 个字。
如果上下文不足以预测，只输出 <NONE>。`

const (
	// suggestionMessages、suggestionMessageRunes 与 suggestionHistoryRunes
	// 限制请求只看最近的上下文，避免为了一个提示把整段对话重发一遍。
	suggestionMessages     = 6
	suggestionMessageRunes = 700
	suggestionHistoryRunes = 3600
	// suggestionMaxRunes 是展示与采纳的预测长度上限。
	suggestionMaxRunes = 120
	// suggestionTimeout 防止预测请求在后台挂得太久。
	suggestionTimeout = 20 * time.Second
)

// PredictFunc 生成一条下一条用户消息的预测。返回空字符串表示模型认为
// 没有可用预测；测试会替换它，生产实现是 CollectSuggestion。
type PredictFunc func(ctx context.Context, req StreamRequest) (string, error)

// CollectSuggestion 流式读取预测结果，在攒够长度上限后主动结束请求，
// 避免模型把一条提示写成整篇回答。思考增量不进入结果。
func CollectSuggestion(ctx context.Context, req StreamRequest) (string, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var text strings.Builder
	runes, capped := 0, false
	err := StreamProvider(ctx, req, func(ev StreamEvent) {
		if ev.Kind != StreamText || capped {
			return
		}
		text.WriteString(ev.Text)
		runes += utf8.RuneCountInString(ev.Text)
		if runes >= suggestionMaxRunes {
			capped = true
			cancel()
		}
	})
	if err != nil && !(capped && errors.Is(err, context.Canceled)) {
		return "", err
	}
	return cleanSuggestion(text.String()), nil
}

// SuggestionVisible 报告输入卡上方是否该显示预测行。它只在当前会话、
// 输入为空、没有附件、不在生成与编辑时显示；关闭设置后始终不显示。
func (a *App) SuggestionVisible() bool {
	if !a.SuggestNext || a.Chat == nil || a.Chat.IsSubagent() || a.Busy || a.EditingKey != 0 {
		return false
	}
	if len(a.Attachments) > 0 {
		return false
	}
	if a.Doc == nil || strings.TrimSpace(a.Doc.Text().PlainText()) != "" {
		return false
	}
	if a.suggestionChat != a.Chat.ID || a.suggestionEpoch != a.ChatEpoch {
		return false
	}
	return a.suggestionPending || a.suggestion != ""
}

// SuggestionPending 报告当前预测还在生成。
func (a *App) SuggestionPending() bool {
	return a.SuggestionVisible() && a.suggestionPending
}

// SuggestionText 返回可采纳的预测文本；还在生成时为空。
func (a *App) SuggestionText() string {
	if !a.SuggestionVisible() || a.suggestionPending {
		return ""
	}
	return a.suggestion
}

// AcceptSuggestion 把预测填进输入框，光标停在末尾。它只填入草稿，不发送；
// 采纳后清掉预测，等下一轮回复完成再生成。
func (a *App) AcceptSuggestion() bool {
	text := a.SuggestionText()
	if text == "" || a.Doc == nil {
		return false
	}
	a.Doc.SetText(richtext.NewText(text))
	n := len([]rune(text))
	a.Doc.SetSelection(n, n)
	a.Completion = Completion{}
	a.clearSuggestion()
	a.FocusComposer = true
	logx.Noticef("chat", "suggestion accepted conversation=%s chars=%d", a.Chat.ID, n)
	return true
}

// SetSuggestNext 开关下一条消息预测并存进偏好。重新开启时，如果当前会话
// 已有完成的回复，就立即补一条预测，不用等下一轮。
func (a *App) SetSuggestNext(on bool) {
	a.SuggestNext = on
	logx.Noticef("settings", "suggest next=%v", on)
	a.savePreferences()
	if !on {
		a.clearSuggestion()
		return
	}
	a.suggestLatest()
}

// suggestionHistory 截取最近的对话文本作为预测的上下文。它不走
// RequestHistory：这里不需要摘要、工具结果和整段历史，只要最后几轮
// 足以判断用户接下来会说什么。结果按角色合并成交替的轮次，保证各协议
// 都接受。
func (a *App) suggestionHistory() ([]ChatMessage, bool) {
	if a.Chat == nil {
		return nil, false
	}
	type line struct {
		role ChatRole
		text string
	}
	lines := make([]line, 0, suggestionMessages)
	total := 0
	for i := len(a.Chat.Messages) - 1; i >= 0; i-- {
		m := a.Chat.Messages[i]
		if m == nil || m.Role == ChatLocal || m.Status == ChatFailed || strings.HasPrefix(m.Source, "plugin:") {
			continue
		}
		// 摘要点之前的内容已经不在本次请求的上下文里，预测也不该读它。
		if a.Chat.SummaryAt > 0 && m.ID != 0 && m.ID <= a.Chat.SummaryAt {
			continue
		}
		text := strings.TrimSpace(m.Text)
		if text == "" {
			continue
		}
		text = truncateSuggestionText(text, suggestionMessageRunes)
		runes := len([]rune(text))
		if total+runes > suggestionHistoryRunes && len(lines) > 0 {
			break
		}
		lines = append(lines, line{role: m.Role, text: text})
		total += runes
		if len(lines) >= suggestionMessages {
			break
		}
	}
	for left, right := 0, len(lines)-1; left < right; left, right = left+1, right-1 {
		lines[left], lines[right] = lines[right], lines[left]
	}
	for len(lines) > 0 && lines[0].role != ChatUser {
		lines = lines[1:]
	}
	if len(lines) == 0 {
		return nil, false
	}
	// 把最近对话包裹在 <dialogue> 标签中作为单条 ChatUser 消息发送，避免以
	// assistant 结尾触发 Anthropic Prefill 续写或 HTTP 400。
	var b strings.Builder
	b.WriteString("以下是最近的对话记录，请站在用户第一人称视角预测用户下一条最可能发送的消息（若无法预测只输出 <NONE>）：\n<dialogue>\n")
	for _, l := range lines {
		if l.role == ChatAssistant {
			b.WriteString("助手：")
		} else {
			b.WriteString("用户：")
		}
		b.WriteString(l.text)
		b.WriteString("\n\n")
	}
	b.WriteString("</dialogue>")
	return []ChatMessage{{Role: ChatUser, Text: b.String()}}, true
}

// truncateSuggestionText 保留末尾的文本：越靠近当前的消息越能说明用户
// 接下来要做什么。
func truncateSuggestionText(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return "…" + string(runes[len(runes)-limit:])
}

// cleanSuggestion 把模型输出整理成一条可填入输入框的消息：压平空白、
// 去掉常见标签与整段包裹的引号，并按上限截断。
func cleanSuggestion(text string) string {
	text = strings.Join(strings.Fields(text), " ")
	labels := []string{
		"预测：", "预测:", "下一条消息：", "下一条消息:",
		"用户：", "用户:", "建议：", "建议:", "Prediction:", "Next message:",
	}
	for _, label := range labels {
		if strings.HasPrefix(text, label) {
			text = strings.TrimSpace(strings.TrimPrefix(text, label))
			break
		}
	}
	text = trimSuggestionQuotes(text)
	if runes := []rune(text); len(runes) > suggestionMaxRunes {
		text = string(runes[:suggestionMaxRunes]) + "…"
	}
	switch strings.ToLower(strings.TrimSpace(text)) {
	case "", "<none>", "none", "empty", "n/a", "na", "nothing", "null", "空", "（空）", "(空)", "无", "（无）", "(无)", "无预测", "…", "...", "——":
		return ""
	}
	if strings.HasPrefix(text, "无法预测") || strings.HasPrefix(text, "（无法预测") || strings.HasPrefix(text, "(无法预测") {
		return ""
	}
	return text
}

// trimSuggestionQuotes 只去掉整段包裹的一对引号，保留消息内部的标点。
func trimSuggestionQuotes(text string) string {
	pairs := [][2]string{
		{`"`, `"`}, {`“`, `”`}, {`'`, `'`}, {"`", "`"},
		{`「`, `」`}, {`『`, `』`},
	}
	for _, pair := range pairs {
		if strings.HasPrefix(text, pair[0]) && strings.HasSuffix(text, pair[1]) &&
			len(text) >= len(pair[0])+len(pair[1]) {
			return strings.TrimSpace(text[len(pair[0]) : len(text)-len(pair[1])])
		}
	}
	return text
}

// clearSuggestion 取消生成并清空预测。它用序号作废还在路上的结果，因此
// 切换会话、关闭开关或开始新回合后，旧请求返回时不会把提示重新贴回来。
func (a *App) clearSuggestion() {
	a.suggestionSeq++
	if a.suggestionCancel != nil {
		a.suggestionCancel()
		a.suggestionCancel = nil
	}
	a.suggestion = ""
	a.suggestionChat = ""
	a.suggestionEpoch = 0
	a.suggestionPending = false
}

// suggestLatest 用会话里最后一条完成的助手回复补一次预测，供重新开启
// 功能时立即生效。
func (a *App) suggestLatest() {
	if a.Chat == nil || a.Busy || a.Chat.IsSubagent() {
		return
	}
	for i := len(a.Chat.Messages) - 1; i >= 0; i-- {
		m := a.Chat.Messages[i]
		if m.Role != ChatAssistant || m.Status != ChatDone || strings.TrimSpace(m.Text) == "" {
			continue
		}
		a.startSuggestion(m)
		return
	}
}

// startSuggestion 在回复完成后启动一次后台预测。请求沿用当前提供商与
// 模型，关闭扩展思考，并把输出预算压到提示所需的大小。
func (a *App) startSuggestion(m *ChatMessage) {
	a.clearSuggestion()
	if !a.SuggestNext || a.Predict == nil || a.Chat == nil || a.Chat.IsSubagent() || a.Busy {
		return
	}
	if m == nil || m.Status != ChatDone || strings.TrimSpace(m.Text) == "" {
		return
	}
	provider, model, ok := a.selectedModel()
	if !ok {
		return
	}
	history, ok := a.suggestionHistory()
	if !ok {
		return
	}
	predictionModel := model
	// Anthropic 的思考预算与 max_tokens 挂钩：小于 2048 时不会开启扩展
	// 思考。其余协议不读这个字段，收集器负责在长度上限处结束请求。
	if predictionModel.Output <= 0 || predictionModel.Output > 1024 {
		predictionModel.Output = 1024
	}
	req := StreamRequest{
		Provider:     provider,
		Model:        predictionModel,
		Level:        0,
		NoThinking:   true,
		DisableCache: true,
		System:       suggestionPrompt,
		History:      history,
	}
	logx.Noticef("chat", "suggestion start conversation=%s provider=%s model=%s history=%d",
		a.Chat.ID, DisplayProviderName(provider), predictionModel.ID, len(history))
	chatID, epoch := a.Chat.ID, a.ChatEpoch
	ctx, cancel := context.WithTimeout(context.Background(), suggestionTimeout)
	a.suggestionSeq++
	seq := a.suggestionSeq
	a.suggestionCancel = cancel
	a.suggestionChat = chatID
	a.suggestionEpoch = epoch
	a.suggestionPending = true

	run := func() {
		defer cancel()
		started := time.Now()
		text, err := a.Predict(ctx, req)
		a.onMain(func() {
			if a.suggestionSeq != seq {
				return
			}
			a.suggestionPending = false
			a.suggestionCancel = nil
			if err != nil {
				logx.Warnf("chat", "suggestion conversation=%s failed in %v: %v",
					chatID, time.Since(started).Round(time.Millisecond), logx.SafeError(err))
				return
			}
			if text == "" {
				logx.Debugf("chat", "suggestion conversation=%s empty in %v",
					chatID, time.Since(started).Round(time.Millisecond))
				return
			}
			a.suggestion = text
			logx.Noticef("chat", "suggestion conversation=%s chars=%d in %v",
				chatID, len([]rune(text)), time.Since(started).Round(time.Millisecond))
		})
	}
	if a.Win == nil {
		run()
		return
	}
	go func() {
		defer a.Guard("chat", "预测下一条消息")()
		run()
	}()
}
