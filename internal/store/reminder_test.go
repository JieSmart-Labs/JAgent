package store

import (
	"path/filepath"
	"testing"

	"jagent/internal/chat"
)

func TestStorePersistsReminderAndRebuildsInjectedSkills(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "chat.db")
	st, err := Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	conv := chat.NewConversation()
	user := conv.Add(chat.RoleUser, "按技能执行", chat.StatusDone)
	user.Reminder = "<system-reminder>\n## 本轮已加载的技能说明\n\n<skill name=\"My-Skill\">\n## 正文二级标题\n### 正文三级标题\n</skill>\n\n<skill name=\"Second-Skill\">\n内容\n</skill>\n</system-reminder>"
	assistant := conv.Add(chat.RoleAssistant, "好的", chat.StatusDone)
	if err := st.AppendExchange(conv, user, assistant); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

	st2, err := Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer st2.Close()
	loaded, err := st2.ConversationByID(conv.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Messages) != 2 || loaded.Messages[0].Reminder != user.Reminder {
		t.Fatalf("reminder not persisted: %+v", loaded.Messages)
	}
	if !loaded.InjectedSkills["my-skill"] || !loaded.InjectedSkills["second-skill"] {
		t.Fatalf("InjectedSkills not reconstructed on reload: %+v", loaded.InjectedSkills)
	}
	if loaded.InjectedSkills["正文三级标题"] {
		t.Fatalf("body heading polluted InjectedSkills: %+v", loaded.InjectedSkills)
	}
}

func TestStoreReloadExcludesCompactedInjectedSkills(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "chat.db")
	st, err := Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	conv := chat.NewConversation()
	u1 := conv.Add(chat.RoleUser, "第一轮", chat.StatusDone)
	u1.Reminder = "<system-reminder>\n<skill name=\"Old-Skill\">\nold\n</skill>\n</system-reminder>"
	a1 := conv.Add(chat.RoleAssistant, "回复一", chat.StatusDone)
	if err := st.AppendExchange(conv, u1, a1); err != nil {
		t.Fatal(err)
	}
	conv.Summary = "第一轮摘要"
	conv.SummaryAt = a1.ID
	if err := st.SaveSummary(conv); err != nil {
		t.Fatal(err)
	}
	u2 := conv.Add(chat.RoleUser, "第二轮", chat.StatusDone)
	u2.Reminder = "<system-reminder>\n<skill name=\"Fresh-Skill\">\nfresh\n</skill>\n</system-reminder>"
	a2 := conv.Add(chat.RoleAssistant, "回复二", chat.StatusDone)
	if err := st.AppendExchange(conv, u2, a2); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

	st2, err := Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer st2.Close()
	loaded, err := st2.ConversationByID(conv.ID)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.InjectedSkills["old-skill"] {
		t.Fatalf("compacted skill should not be in InjectedSkills after reload: %+v", loaded.InjectedSkills)
	}
	if !loaded.InjectedSkills["fresh-skill"] {
		t.Fatalf("post-compact skill missing from InjectedSkills after reload: %+v", loaded.InjectedSkills)
	}
}
