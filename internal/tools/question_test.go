package tools

import (
	"strings"
	"testing"
)

func TestParseQuestionsValid(t *testing.T) {
	raw := `{
		"questions": [
			{
				"header": "存储方案",
				"question": "希望把会话存在哪里？",
				"options": [
					{"label": "SQLite（推荐）", "description": "单文件零依赖"},
					{"label": "PostgreSQL", "description": "适合多机共享"}
				]
			},
			{
				"question": "需要哪些导出格式？",
				"multi_select": true,
				"options": [
					{"label": "Markdown"},
					{"label": "JSON"},
					{"label": "HTML"}
				]
			}
		]
	}`
	qs, err := ParseQuestions(raw)
	if err != nil {
		t.Fatalf("ParseQuestions failed: %v", err)
	}
	if len(qs) != 2 {
		t.Fatalf("got %d questions, want 2", len(qs))
	}
	if qs[0].Header != "存储方案" || len(qs[0].Options) != 2 || !qs[1].MultiSelect {
		t.Fatalf("unexpected parsed questions: %+v", qs)
	}
	formatted := FormatQuestionAnswers(qs, []string{"SQLite（推荐）", "Markdown；JSON"}, "")
	if !strings.Contains(formatted, "1. 希望把会话存在哪里？") ||
		!strings.Contains(formatted, "回答：SQLite（推荐）") ||
		!strings.Contains(formatted, "回答：Markdown；JSON") ||
		strings.Contains(formatted, "额外补充：") {
		t.Fatalf("unexpected formatted output:\n%s", formatted)
	}
	withExtra := FormatQuestionAnswers(qs, []string{"SQLite（推荐）", "Markdown；JSON"}, "保持向后兼容")
	if !strings.Contains(withExtra, "额外补充：保持向后兼容") {
		t.Fatalf("extra note missing:\n%s", withExtra)
	}
}

func TestParseQuestionsInvalid(t *testing.T) {
	cases := []struct {
		name string
		raw  string
	}{
		{"empty questions", `{"questions":[]}`},
		{"too many questions", `{"questions":[
			{"question":"q1","options":[{"label":"a"},{"label":"b"}]},
			{"question":"q2","options":[{"label":"a"},{"label":"b"}]},
			{"question":"q3","options":[{"label":"a"},{"label":"b"}]},
			{"question":"q4","options":[{"label":"a"},{"label":"b"}]},
			{"question":"q5","options":[{"label":"a"},{"label":"b"}]}
		]}`},
		{"blank question", `{"questions":[{"question":"   ","options":[{"label":"a"},{"label":"b"}]}]}`},
		{"single option", `{"questions":[{"question":"q1","options":[{"label":"only"}]}]}`},
		{"too many options", `{"questions":[{"question":"q1","options":[{"label":"1"},{"label":"2"},{"label":"3"},{"label":"4"},{"label":"5"}]}]}`},
		{"blank label", `{"questions":[{"question":"q1","options":[{"label":"a"},{"label":"  "}]}]}`},
	}
	for _, tc := range cases {
		if _, err := ParseQuestions(tc.raw); err == nil {
			t.Errorf("%s: expected error, got nil", tc.name)
		}
	}
}
