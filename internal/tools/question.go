package tools

import (
	"fmt"
	"strings"

	"jagent/internal/tool"
)

// QuestionOption 是 ask_user 单个问题下的一个候选项。
type QuestionOption struct {
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
}

// Question 是 ask_user 提交的一条结构化提问。
type Question struct {
	Question    string           `json:"question"`
	Header      string           `json:"header,omitempty"`
	Options     []QuestionOption `json:"options"`
	MultiSelect bool             `json:"multi_select,omitempty"`
}

const (
	minQuestions = 1
	maxQuestions = 4
	minOptions   = 2
	maxOptions   = 4
)

// ParseQuestions 解析并校验 ask_user 的 questions 参数。界面与执行器共用它，
// 保证结构非法时立刻返回错误让模型修正。
func ParseQuestions(arguments string) ([]Question, error) {
	var args struct {
		Questions []Question `json:"questions"`
	}
	if err := tool.DecodeArgs(arguments, &args); err != nil {
		return nil, err
	}
	if len(args.Questions) < minQuestions || len(args.Questions) > maxQuestions {
		return nil, fmt.Errorf("questions 数量必须为 %d 到 %d 个，当前为 %d 个。", minQuestions, maxQuestions, len(args.Questions))
	}
	out := make([]Question, len(args.Questions))
	for i, q := range args.Questions {
		q.Question = strings.TrimSpace(q.Question)
		if q.Question == "" {
			return nil, fmt.Errorf("第 %d 个问题缺少 question 正文。", i+1)
		}
		q.Header = strings.TrimSpace(q.Header)
		if len(q.Options) < minOptions || len(q.Options) > maxOptions {
			return nil, fmt.Errorf("第 %d 个问题的 options 数量必须为 %d 到 %d 个，当前为 %d 个。", i+1, minOptions, maxOptions, len(q.Options))
		}
		opts := make([]QuestionOption, len(q.Options))
		for j, opt := range q.Options {
			opt.Label = strings.TrimSpace(opt.Label)
			if opt.Label == "" {
				return nil, fmt.Errorf("第 %d 个问题的第 %d 个选项缺少 label。", i+1, j+1)
			}
			opt.Description = strings.TrimSpace(opt.Description)
			opts[j] = opt
		}
		q.Options = opts
		out[i] = q
	}
	return out, nil
}

// FormatQuestionAnswers 把用户的选择、自定义补充与整体额外补充整理成回传给模型的纯文本。
func FormatQuestionAnswers(questions []Question, answers []string, extra string) string {
	var b strings.Builder
	b.WriteString("用户已回答以下问题：\n")
	for i, q := range questions {
		ans := ""
		if i < len(answers) {
			ans = strings.TrimSpace(answers[i])
		}
		if ans == "" {
			ans = "（未作答）"
		}
		fmt.Fprintf(&b, "%d. %s\n   回答：%s\n", i+1, q.Question, ans)
	}
	if extra = strings.TrimSpace(extra); extra != "" {
		fmt.Fprintf(&b, "\n额外补充：%s\n", extra)
	}
	return strings.TrimRight(b.String(), "\n")
}
