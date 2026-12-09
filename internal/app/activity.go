package app

import (
	"fmt"
	"sort"
	"strings"
)

// ActivityKind 是状态胶囊里一项的种类：命令、子代理或文件改动。
type ActivityKind int

const (
	ActivityCommand ActivityKind = iota
	ActivitySubagent
	ActivityFile
)

// ActivityItem 是状态胶囊面板里的一项。Live 表示它还在跑，这时行尾给出
// 停止按钮；StopKey 是停止时回传的标识，OpenID 是子代理的会话标识。
type ActivityItem struct {
	Kind    ActivityKind
	Title   string
	Detail  string
	Live    bool
	StopKey string
	OpenID  string
	Path    string
	DiffOld string
	DiffNew string
}

// Activity 汇总输入卡上方胶囊展示的内容。计数为各类的条数，视图据此决定
// 显示哪几段。
type Activity struct {
	Items    []ActivityItem
	Commands int
	Running  int
	Done     int
	Files    int
}

// Empty 报告胶囊是否没有可展示的内容。
func (x Activity) Empty() bool { return len(x.Items) == 0 }

// CurrentActivity 汇总当前回合的工作：在跑的命令、本会话的子代理（含已
// 结束）与本轮改动的文件。它只读视图线程的状态，由视图每帧调用。
func (a *App) CurrentActivity() Activity {
	var out Activity
	m := a.activityMessage()
	var seenFile = map[string]int{}
	if m != nil {
		for i := range m.Parts {
			part := &m.Parts[i]
			if part.Kind != PartTool || part.Tool == nil {
				continue
			}
			call := part.Tool
			switch {
			case call.Name == "bash" && call.Status == ToolRunning:
				out.Items = append(out.Items, ActivityItem{
					Kind:    ActivityCommand,
					Title:   commandTitle(call),
					Detail:  "运行中",
					Live:    true,
					StopKey: ToolApprovalKey(m.Key, part.Round, call.StreamIndex),
				})
				out.Commands++
			case call.Name == "write_file" || call.Name == "edit_file":
				path := ArgString(call.Arguments, "path")
				if path == "" {
					continue
				}
				added, removed := diffStat(call.DiffOld, call.DiffNew)
				detail := fmt.Sprintf("+%d −%d", added, removed)
				if idx, ok := seenFile[path]; ok {
					// 同一文件改了多次：累计行数，只留一行。
					out.Items[idx].Detail = fmt.Sprintf("%s · %s", out.Items[idx].Detail, detail)
					continue
				}
				seenFile[path] = len(out.Items)
				out.Items = append(out.Items, ActivityItem{
					Kind:    ActivityFile,
					Title:   a.RailFileRelPath(path),
					Detail:  detail,
					Path:    path,
					DiffOld: call.DiffOld,
					DiffNew: call.DiffNew,
				})
				out.Files++
			}
		}
	}
	for _, sub := range a.sessionSubagents() {
		item := ActivityItem{
			Kind:   ActivitySubagent,
			Title:  sub.Name + " · " + sub.Task,
			Detail: subagentActivityDetail(sub),
			Live:   sub.Active(),
			OpenID: sub.ConvID,
		}
		if item.Live {
			item.StopKey = sub.ConvID
			out.Running++
		} else {
			out.Done++
		}
		out.Items = append(out.Items, item)
	}
	// 在跑的排前面：面板里最先看到的是可以停的东西。
	sort.SliceStable(out.Items, func(i, j int) bool {
		return out.Items[i].Live && !out.Items[j].Live
	})
	return out
}

// activityMessage 返回当前回合的助手消息：流式中的占位消息，否则本会话
// 最后一条助手消息。
func (a *App) activityMessage() *ChatMessage {
	if a.StreamMsg != nil {
		return a.StreamMsg
	}
	if a.Chat == nil {
		return nil
	}
	for i := len(a.Chat.Messages) - 1; i >= 0; i-- {
		if a.Chat.Messages[i].Role == ChatAssistant {
			return a.Chat.Messages[i]
		}
	}
	return nil
}

// sessionSubagents 返回属于当前会话的子代理。子代理记着发起它的父会话，
// 别的会话（或没有父会话的手动委派）不在胶囊里出现。
func (a *App) sessionSubagents() []*Subagent {
	if len(a.Subagents) == 0 || a.Chat == nil {
		return nil
	}
	parent := a.Chat.ID
	ids := make([]string, 0, len(a.Subagents))
	for id := range a.Subagents {
		ids = append(ids, id)
	}
	// Map 遍历无序，排序让面板每次的顺序稳定。
	sort.Strings(ids)
	out := make([]*Subagent, 0, len(ids))
	for _, id := range ids {
		sub := a.Subagents[id]
		if sub == nil || sub.Parent != parent {
			continue
		}
		out = append(out, sub)
	}
	return out
}

// commandTitle 返回命令项的一句话：优先模型给的说明，其次命令本身。
func commandTitle(call *ToolCall) string {
	if desc := strings.TrimSpace(ArgString(call.Arguments, "description")); desc != "" {
		return desc
	}
	command := strings.TrimSpace(ArgString(call.Arguments, "command"))
	if command == "" {
		command = call.Name
	}
	return truncateRunes(command, 40)
}

// subagentActivityDetail 返回子代理行的状态说明。
func subagentActivityDetail(sub *Subagent) string {
	switch sub.Status {
	case SubagentStarting:
		return "准备中"
	case SubagentRunning:
		return "运行中"
	case SubagentWaiting:
		return "等待批准"
	case SubagentDone:
		return "已完成"
	case SubagentFailed:
		if sub.Err != "" {
			return "失败：" + truncateRunes(sub.Err, 40)
		}
		return "失败"
	case SubagentStopped:
		return "已停止"
	}
	return string(sub.Status)
}

// diffStat 数出前后文本的行数差，用于文件项上的 +A −B。空的前后文本视为
// 新增或删除整份文件。
func diffStat(oldText, newText string) (added, removed int) {
	oldLines := splitLines(oldText)
	newLines := splitLines(newText)
	counts := map[string]int{}
	for _, line := range oldLines {
		counts[line]++
	}
	for _, line := range newLines {
		if counts[line] > 0 {
			counts[line]--
			continue
		}
		added++
	}
	for _, n := range counts {
		removed += n
	}
	return added, removed
}

// splitLines 按行切分，忽略末尾空行。
func splitLines(text string) []string {
	if text == "" {
		return nil
	}
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	return lines
}
