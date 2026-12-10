package tools

import (
	"fmt"
	"strings"

	"jagent/internal/chat"
	"jagent/internal/tool"
)

// TodoItem 是模型提交的一条待办。状态只有三档，界面按它决定图标与颜色；
// active 表示正在进行的那一条，一次清单里通常只有一条。
type TodoItem struct {
	Content string `json:"content"`
	Status  string `json:"status"`
}

// 待办的三档状态。与工具 schema 的 enum 一致，解析时也按它们校验。
const (
	TodoPending = "pending"
	TodoActive  = "active"
	TodoDone    = "done"
)

// ParseTodos 解析 todo_write 的 todos 参数。界面与执行器共用它，因此校验
// 只做一次：状态不在这三档时整份清单作废，避免界面拿到半懂的数据。
func ParseTodos(arguments string) ([]TodoItem, error) {
	var args struct {
		Todos []TodoItem `json:"todos"`
	}
	if err := tool.DecodeArgs(arguments, &args); err != nil {
		return nil, err
	}
	for i := range args.Todos {
		item := &args.Todos[i]
		item.Status = strings.TrimSpace(item.Status)
		switch item.Status {
		case TodoPending, TodoActive, TodoDone:
		default:
			return nil, fmt.Errorf("待办第 %d 项的状态 %q 无效，只能取 pending、active 或 done。", i+1, item.Status)
		}
		if strings.TrimSpace(item.Content) == "" {
			return nil, fmt.Errorf("待办第 %d 项缺少 content。", i+1)
		}
	}
	return args.Todos, nil
}

// TodoWrite 记录一份待办清单。它不写磁盘：清单随这次工具调用留在会话消息
// 里，界面按参数重建，因此旧会话重新打开时进度还在，也不需要新的存储表。
// 空清单表示任务结束，结果文本据此说明。
func TodoWrite(call *chat.ToolCall) tool.Result {
	todos, err := ParseTodos(call.Arguments)
	if err != nil {
		return tool.Result{Text: err.Error(), IsError: true}
	}
	if len(todos) == 0 {
		return tool.Result{Text: "待办清单已清空。"}
	}
	done := 0
	for _, item := range todos {
		if item.Status == TodoDone {
			done++
		}
	}
	return tool.Result{Text: fmt.Sprintf("待办：%d/%d 完成。", done, len(todos))}
}
