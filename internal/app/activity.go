package app

import (
	"fmt"
	"sort"
	"strings"

	"jagent/internal/tools"
)

// ActivityKind 是状态胶囊里一项的种类：命令、子代理或文件改动。
type ActivityKind int

const (
	ActivityCommand ActivityKind = iota
	ActivitySubagent
	ActivityFile
)

// ActivityPane 是输入卡上方胶囊弹出的面板：三颗胶囊共用一个状态，因此
// 同时只会开一个面板。
type ActivityPane int

const (
	ActivityPaneNone ActivityPane = iota
	ActivityPaneTodo
	ActivityPaneFiles
	ActivityPaneLive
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

// TodoItem 是待办清单里的一条，状态取 tools 包的三档之一。
type TodoItem struct {
	Content string
	Status  string
}

// TodoList 是当前会话最后一份待办清单。Done 与 Total 由 Items 数出来，
// 供胶囊直接显示。
type TodoList struct {
	Items []TodoItem
	Done  int
	Total int
}

// Activity 汇总输入卡上方三颗胶囊展示的内容。命令、子代理与文件按整个
// 会话累计；FilesAdded 与 FilesRemoved 是所有改动文件的差异行合计。
// Todo 是最后一条 todo_write 的清单，没有提交过时为 nil。
type Activity struct {
	Items           []ActivityItem
	Commands        int
	RunningCommands int
	FailedCommands  int
	Running         int
	Done            int
	FailedSubagents int
	Files           int
	FilesAdded      int
	FilesRemoved    int
	Todo            *TodoList
}

// Empty 报告三颗胶囊是否都没有可展示的内容。
func (x Activity) Empty() bool { return !x.HasTodo() && !x.HasFiles() && !x.HasLive() }

// HasTodo 报告待办胶囊是否该出现：提交过非空清单。
func (x Activity) HasTodo() bool { return x.Todo != nil && x.Todo.Total > 0 }

// HasFiles 报告文件胶囊是否该出现：本会话改动过文件。
func (x Activity) HasFiles() bool { return x.Files > 0 }

// HasLive 报告活跃胶囊是否该出现：本会话动过命令或子代理。它一旦出现就
// 常驻，跑完之后显示已完成数，与旧胶囊的语义一致。
func (x Activity) HasLive() bool { return x.Commands+x.Running+x.Done > 0 }

// AllDone 报告待办清单是否已全部完成。
func (x Activity) AllDone() bool {
	return x.Todo != nil && x.Todo.Total > 0 && x.Todo.Done == x.Todo.Total
}

// LiveCount 是在跑的命令与子代理之和，即活跃胶囊左侧的数字。
func (x Activity) LiveCount() int { return x.RunningCommands + x.Running }

// FailedCount 是失败的命令与子代理之和，即活跃胶囊右侧的红色数字。
func (x Activity) FailedCount() int { return x.FailedCommands + x.FailedSubagents }

// activityMemo 缓存 CurrentActivity 的结果；会话级扫描要解析工具参数与
// 统计差异行数，不能每帧重做。签名只含计数与状态，足以覆盖会话切换、
// 消息增删、工具状态变化与子代理状态变化。
type activityMemo struct {
	valid bool
	sig   activitySig
	value Activity
}

// activitySig 是会话级活动汇总的缓存签名。chat 区分会话，workspace 影响
// 文件路径的显示与解析，messages 与 parts 覆盖消息增删与片段变化，tools
// 汇总所有工具的状态码与参数长度（流式参数增长也会击穿缓存），subagents
// 与 subState 覆盖子代理的增删与状态变化。
type activitySig struct {
	chat      *Conversation
	workspace string
	messages  int
	parts     int
	tools     int
	subagents int
	subState  int
}

// CurrentActivity 汇总当前会话的全部工作：用过的命令、本会话的子代理（含
// 已结束）与改动过的文件。它只读视图线程的状态，由视图每帧调用；结果按
// 会话与状态签名缓存，重复调用不重新解析工具参数。
func (a *App) CurrentActivity() Activity {
	sig := a.activitySignature()
	if a.activityMemo.valid && a.activityMemo.sig == sig {
		return a.activityMemo.value
	}
	act := a.computeActivity()
	a.activityMemo = activityMemo{valid: true, sig: sig, value: act}
	return act
}

// activitySignature 算出缓存签名。它只遍历片段计数与流式消息的状态码，
// 不解析参数，因此每帧调用也很轻。
func (a *App) activitySignature() activitySig {
	sig := activitySig{chat: a.Chat, workspace: a.WorkspaceRoot}
	if a.Chat == nil {
		return sig
	}
	sig.messages = len(a.Chat.Messages)
	for _, m := range a.Chat.Messages {
		if m == nil {
			continue
		}
		sig.parts += len(m.Parts)
		for i := range m.Parts {
			part := &m.Parts[i]
			if part.Kind == PartTool && part.Tool != nil {
				// 参数长度让尚未完成的工具调用也能在参数增长时刷新标题。
				sig.tools += 3 + toolStatusCode(part.Tool.Status) + len(part.Tool.Arguments)
			}
		}
	}
	sig.subagents = len(a.Subagents)
	sig.subState = a.subagentStateSignature()
	return sig
}

// toolStatusCode 把工具状态映射为签名里的稳定整数；未知状态归到同一档。
func toolStatusCode(status ToolStatus) int {
	switch status {
	case ToolPending:
		return 1
	case ToolAwaiting:
		return 2
	case ToolRunning:
		return 3
	case ToolDone:
		return 4
	case ToolError:
		return 5
	case ToolRejected:
		return 6
	default:
		return 7
	}
}

// subagentStateSignature 按会话标识排序后汇总子代理状态，Map 遍历无序，
// 排序保证每帧得到同一个签名。状态字符串的字节和足以区分 starting、
// running、waiting、done、failed 与 stopped。
func (a *App) subagentStateSignature() int {
	if len(a.Subagents) == 0 {
		return 0
	}
	ids := make([]string, 0, len(a.Subagents))
	for id := range a.Subagents {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	sig := 0
	for _, id := range ids {
		sub := a.Subagents[id]
		if sub == nil {
			continue
		}
		sig += len(id)
		for i := 0; i < len(sub.Status); i++ {
			sig += int(sub.Status[i])
		}
		sig += len(sub.Status) * 31
	}
	return sig
}

// computeActivity 重建会话级汇总：消息里的命令与文件改动按出现顺序收集，
// 文件按工作区内的显示路径去重并累计行数，子代理最后并入。条目排序把仍在
// 运行的项放前面，其余按最近出现的时间倒序。
func (a *App) computeActivity() Activity {
	var out Activity
	if a.Chat == nil {
		return out
	}

	// entry 带着收集顺序，用来在排序时保留“最近优先”，同时不往
	// ActivityItem 上塞只供视图使用的序号。
	type entry struct {
		item ActivityItem
		seq  int
	}
	// fileStat 记同一文件累计的差异行数与条目下标；后续改动更新条目内容，
	// 并把它的 seq 提到最新，让最近碰过的文件排在前面。
	type fileStat struct {
		added   int
		removed int
		index   int
	}

	var entries []entry
	files := map[string]*fileStat{}
	seq := 0
	for _, m := range a.Chat.Messages {
		if m == nil {
			continue
		}
		for pi := range m.Parts {
			part := &m.Parts[pi]
			if part.Kind != PartTool || part.Tool == nil {
				continue
			}
			call := part.Tool
			switch {
			case call.Name == "todo_write":
				// 取最后一条成功提交的清单：后面的清单本来就该覆盖前面的。
				// 解析失败或空清单只清空显示，不影响别的统计。
				todos, err := tools.ParseTodos(call.Arguments)
				if err != nil {
					continue
				}
				if len(todos) == 0 {
					out.Todo = nil
					continue
				}
				list := &TodoList{Items: make([]TodoItem, 0, len(todos)), Total: len(todos)}
				for _, item := range todos {
					list.Items = append(list.Items, TodoItem{Content: item.Content, Status: item.Status})
					if item.Status == tools.TodoDone {
						list.Done++
					}
				}
				out.Todo = list
			case call.Name == "bash":
				// 长跑命令（跑满超时被杀的那种：开发服务器、监听、tail -f）
				// 不进胶囊。它不是一次「干完的活」，主线程本就不会等它跑完；
				// 收进来的后果是跑过一次开发服务器之后活跃胶囊永远常驻。
				if call.TimedOut {
					continue
				}
				out.Commands++
				// 等待批准的命令仍在途：用户还没回答，这一步没结束。
				live := call.Status == ToolRunning || call.Status == ToolAwaiting
				if live {
					out.RunningCommands++
				}
				if call.Status == ToolError {
					out.FailedCommands++
				}
				seq++
				item := ActivityItem{
					Kind:   ActivityCommand,
					Title:  commandTitle(call),
					Detail: commandActivityDetail(call.Status),
					Live:   live,
				}
				if live {
					item.StopKey = ToolApprovalKey(m.Key, part.Round, call.StreamIndex)
				}
				entries = append(entries, entry{item: item, seq: seq})
			case call.Name == "write_file" || call.Name == "edit_file":
				path := ArgString(call.Arguments, "path")
				if path == "" {
					continue
				}
				// 先解析成绝对路径再用工作区内的显示路径作去重键：同一次会话
				// 里模型可能这次写 notes.md、下次写绝对路径，它们应是同一个
				// 文件。解析结果也用于打开右栏差异。
				abs, _ := a.ResolveToolPath(path)
				title := a.RailFileRelPath(abs)
				added, removed := diffStat(call.DiffOld, call.DiffNew)
				if stat, ok := files[title]; ok {
					stat.added += added
					stat.removed += removed
					seq++
					entries[stat.index].item.Detail = fmt.Sprintf("+%d −%d", stat.added, stat.removed)
					entries[stat.index].item.Path = abs
					entries[stat.index].item.DiffOld = call.DiffOld
					entries[stat.index].item.DiffNew = call.DiffNew
					entries[stat.index].seq = seq
					continue
				}
				seq++
				item := ActivityItem{
					Kind:    ActivityFile,
					Title:   title,
					Detail:  fmt.Sprintf("+%d −%d", added, removed),
					Path:    abs,
					DiffOld: call.DiffOld,
					DiffNew: call.DiffNew,
				}
				entries = append(entries, entry{item: item, seq: seq})
				files[title] = &fileStat{added: added, removed: removed, index: len(entries) - 1}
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
			if sub.Status == SubagentFailed {
				out.FailedSubagents++
			}
		}
		seq++
		entries = append(entries, entry{item: item, seq: seq})
	}

	// 文件胶囊右侧的 +行/−行 是全会话合计，按去重后的文件各自累计求和。
	for _, stat := range files {
		out.FilesAdded += stat.added
		out.FilesRemoved += stat.removed
	}

	// 在跑的排前面：面板里最先看到的是可以停的东西；其余按最近出现倒序。
	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].item.Live != entries[j].item.Live {
			return entries[i].item.Live
		}
		return entries[i].seq > entries[j].seq
	})
	out.Items = make([]ActivityItem, len(entries))
	for i := range entries {
		out.Items[i] = entries[i].item
	}
	return out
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

// ActiveSubagents 返回本会话正在跑的各个子代理，按标识排序。活跃胶囊用它
// 画彩色圆片；顺序稳定，颜色与重叠位置每帧一致。
func (a *App) ActiveSubagents() []*Subagent {
	all := a.sessionSubagents()
	out := make([]*Subagent, 0, len(all))
	for _, sub := range all {
		if sub.Active() {
			out = append(out, sub)
		}
	}
	return out
}

// commandActivityDetail 返回命令行的一句话状态说明。
func commandActivityDetail(status ToolStatus) string {
	switch status {
	case ToolAwaiting:
		return "等待批准"
	case ToolRunning:
		return "运行中"
	case ToolDone:
		return "已完成"
	case ToolError:
		return "失败"
	case ToolRejected:
		return "已拒绝"
	default:
		return "准备中"
	}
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
