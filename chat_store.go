package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo/plugins/sqlite"
)

// chatStore is the conversation database: one file under ~/.jagent, next
// to the provider config. MyGo's SQLite plugin runs without cgo, so the
// app keeps its usual CGO_ENABLED=0 test command.
type chatStore struct {
	db *sqlite.DB
}

// chatDatabaseFile returns where conversations live. The file sits beside
// config.json, whose keys are as private as the messages.
func chatDatabaseFile() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".jagent", "conversations.db")
}

// openChatStore opens the database at path, creating the file and its
// directory, and makes sure the schema is there. A ":memory:" path makes
// a private database, as tests use.
func openChatStore(path string) (*chatStore, error) {
	if path == "" {
		return nil, errors.New("没有对话数据库路径")
	}
	if path != ":memory:" {
		dir := filepath.Dir(path)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, fmt.Errorf("创建对话目录：%w", err)
		}
		if err := os.Chmod(dir, 0o700); err != nil {
			log.Printf("chat store: directory mode: %v", err)
		}
	}
	db, err := sqlite.Open(context.Background(), path, sqlite.OpenOptions{})
	if err != nil {
		return nil, fmt.Errorf("打开对话数据库：%w", err)
	}
	s := &chatStore{db: db}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	if path != ":memory:" {
		if err := os.Chmod(path, 0o600); err != nil {
			log.Printf("chat store: file mode: %v", err)
		}
	}
	log.Printf("chat store: opened %s", path)
	return s, nil
}

// migrate creates the tables the app reads and writes. The statements are
// separate because the plugin runs one at a time. Columns added after the
// first release are added in place, so an existing conversation survives an
// upgrade.
func (s *chatStore) migrate() error {
	statements := []string{
		`CREATE TABLE IF NOT EXISTS conversations (
			id TEXT PRIMARY KEY,
			title TEXT NOT NULL DEFAULT '',
			created_at INTEGER NOT NULL,
			updated_at INTEGER NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS messages (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			conversation_id TEXT NOT NULL REFERENCES conversations(id) ON DELETE CASCADE,
			role TEXT NOT NULL,
			text TEXT NOT NULL DEFAULT '',
			thinking TEXT NOT NULL DEFAULT '',
			status TEXT NOT NULL DEFAULT 'done',
			error TEXT NOT NULL DEFAULT '',
			created_at INTEGER NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS messages_conversation ON messages(conversation_id, id)`,
	}
	for _, statement := range statements {
		if _, err := s.db.Execute(context.Background(), statement); err != nil {
			return fmt.Errorf("初始化对话数据库：%w", err)
		}
	}
	if err := s.ensureColumns("messages", map[string]string{
		"parts": "TEXT NOT NULL DEFAULT ''",
		"usage": "TEXT NOT NULL DEFAULT ''",
	}); err != nil {
		return err
	}
	return s.ensureColumns("conversations", map[string]string{
		"summary":    "TEXT NOT NULL DEFAULT ''",
		"summary_at": "INTEGER NOT NULL DEFAULT 0",
		"workspace":  "TEXT NOT NULL DEFAULT ''",
	})
}

// ensureColumns adds any column the table lacks. The app has no migration
// version table, so the schema is read back and patched.
func (s *chatStore) ensureColumns(table string, columns map[string]string) error {
	ctx := context.Background()
	rows, err := s.db.Query(ctx, "PRAGMA table_info("+table+")")
	if err != nil {
		return fmt.Errorf("读取 %s 表结构：%w", table, err)
	}
	have := make(map[string]bool, len(rows.Values))
	for _, row := range rows.Values {
		have[asString(row[1])] = true
	}
	for name, definition := range columns {
		if have[name] {
			continue
		}
		if _, err := s.db.Execute(ctx, "ALTER TABLE "+table+" ADD COLUMN "+name+" "+definition); err != nil {
			return fmt.Errorf("升级 %s 表：%w", table, err)
		}
		log.Printf("chat store: added %s.%s", table, name)
	}
	return nil
}

// close shuts the connection down. Writes are synchronous, so there is
// nothing to flush.
func (s *chatStore) close() error {
	return s.db.Close()
}

// appendExchange writes a user message and the assistant placeholder that
// answers it in one transaction, creating the conversation when this is
// its first exchange, and returns their row ids.
func (s *chatStore) appendExchange(conv *conversation, user, assistant *chatMessage) error {
	now := time.Now().UnixMilli()
	if conv.CreatedAt == 0 {
		conv.CreatedAt = now
	}
	title := chatTitle(user.Text)
	statements := []sqlite.Statement{
		{
			SQL:  `INSERT OR IGNORE INTO conversations(id, title, workspace, created_at, updated_at) VALUES(?, ?, ?, ?, ?)`,
			Args: []any{conv.ID, title, conv.Workspace, conv.CreatedAt, now},
		},
		{
			SQL:  `INSERT INTO messages(conversation_id, role, text, thinking, status, error, parts, usage, created_at) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			Args: messageArgs(conv.ID, user),
		},
		{
			SQL:  `INSERT INTO messages(conversation_id, role, text, thinking, status, error, parts, usage, created_at) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			Args: messageArgs(conv.ID, assistant),
		},
		{
			SQL:  `UPDATE conversations SET title = CASE WHEN title = '' THEN ? ELSE title END, workspace = CASE WHEN workspace = '' THEN ? ELSE workspace END, updated_at = ? WHERE id = ?`,
			Args: []any{title, conv.Workspace, now, conv.ID},
		},
	}
	results, err := s.db.Transaction(context.Background(), statements)
	if err != nil {
		return fmt.Errorf("写入对话：%w", err)
	}
	user.ID = results[1].LastInsertID
	assistant.ID = results[2].LastInsertID
	conv.UpdatedAt = now
	return nil
}

// appendMessage stores one message on its own, for the app's command notes
// and the compact progress line.
func (s *chatStore) appendMessage(conv *conversation, m *chatMessage) error {
	now := time.Now().UnixMilli()
	if conv.CreatedAt == 0 {
		conv.CreatedAt = now
	}
	results, err := s.db.Transaction(context.Background(), []sqlite.Statement{
		{
			SQL:  `INSERT OR IGNORE INTO conversations(id, title, workspace, created_at, updated_at) VALUES(?, ?, ?, ?, ?)`,
			Args: []any{conv.ID, "", conv.Workspace, conv.CreatedAt, now},
		},
		{
			SQL:  `INSERT INTO messages(conversation_id, role, text, thinking, status, error, parts, usage, created_at) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			Args: messageArgs(conv.ID, m),
		},
		{
			SQL:  `UPDATE conversations SET updated_at = ? WHERE id = ?`,
			Args: []any{now, conv.ID},
		},
	})
	if err != nil {
		return fmt.Errorf("写入消息：%w", err)
	}
	m.ID = results[1].LastInsertID
	conv.UpdatedAt = now
	return nil
}

// saveSummary records the compacted summary and the message it covers up to.
func (s *chatStore) saveSummary(conv *conversation) error {
	now := time.Now().UnixMilli()
	_, err := s.db.Transaction(context.Background(), []sqlite.Statement{
		{
			SQL:  `UPDATE conversations SET summary = ?, summary_at = ?, updated_at = ? WHERE id = ?`,
			Args: []any{conv.Summary, conv.SummaryAt, now, conv.ID},
		},
	})
	if err != nil {
		return fmt.Errorf("保存摘要：%w", err)
	}
	return nil
}

// updateMessage saves the text a streaming reply has reached, its parts and
// the state it ended in.
func (s *chatStore) updateMessage(convID string, m *chatMessage) error {
	now := time.Now().UnixMilli()
	_, err := s.db.Transaction(context.Background(), []sqlite.Statement{
		{
			SQL:  `UPDATE messages SET text = ?, thinking = ?, status = ?, error = ?, parts = ?, usage = ? WHERE id = ? AND conversation_id = ?`,
			Args: []any{m.Text, m.Thinking, string(m.Status), m.Error, partsJSON(m), usageJSON(m), m.ID, convID},
		},
		{
			SQL:  `UPDATE conversations SET updated_at = ? WHERE id = ?`,
			Args: []any{now, convID},
		},
	})
	if err != nil {
		return fmt.Errorf("保存消息：%w", err)
	}
	return nil
}

// deleteFrom removes a message and everything after it, as editing the
// message and sending it again replaces that part of the conversation.
func (s *chatStore) deleteFrom(convID string, fromID int64) error {
	now := time.Now().UnixMilli()
	_, err := s.db.Transaction(context.Background(), []sqlite.Statement{
		{
			SQL:  `DELETE FROM messages WHERE conversation_id = ? AND id >= ?`,
			Args: []any{convID, fromID},
		},
		{
			SQL:  `UPDATE conversations SET updated_at = ? WHERE id = ?`,
			Args: []any{now, convID},
		},
	})
	if err != nil {
		return fmt.Errorf("替换对话：%w", err)
	}
	return nil
}

// conversationSummary is one thread in the project page: which folder it
// belongs to and when it last changed.
type conversationSummary struct {
	ID        string
	Workspace string
	Title     string
	UpdatedAt int64
}

// listConversations reads every thread, newest first, for grouping by
// project folder.
func (s *chatStore) listConversations() ([]conversationSummary, error) {
	rows, err := s.db.Query(context.Background(),
		`SELECT id, workspace, title, updated_at FROM conversations ORDER BY updated_at DESC, id`)
	if err != nil {
		return nil, fmt.Errorf("读取会话列表：%w", err)
	}
	out := make([]conversationSummary, 0, len(rows.Values))
	for _, row := range rows.Values {
		out = append(out, conversationSummary{
			ID:        asString(row[0]),
			Workspace: asString(row[1]),
			Title:     asString(row[2]),
			UpdatedAt: asInt64(row[3]),
		})
	}
	return out, nil
}

// updateConversationWorkspace moves a stored thread to another project
// folder, as changing the active workspace does.
func (s *chatStore) updateConversationWorkspace(id, root string) error {
	if id == "" || root == "" {
		return nil
	}
	if _, err := s.db.Execute(context.Background(),
		`UPDATE conversations SET workspace = ? WHERE id = ?`, root, id); err != nil {
		return fmt.Errorf("更新会话文件夹：%w", err)
	}
	return nil
}

// latestConversation loads the conversation updated last, or nil when the
// database has none yet.
func (s *chatStore) latestConversation() (*conversation, error) {
	rows, err := s.db.Query(context.Background(),
		`SELECT id FROM conversations ORDER BY updated_at DESC, id LIMIT 1`)
	if err != nil {
		return nil, fmt.Errorf("读取对话：%w", err)
	}
	if len(rows.Values) == 0 {
		return nil, nil
	}
	return s.conversationByID(asString(rows.Values[0][0]))
}

// conversationByID loads one thread and its messages. A reply left
// streaming when the app quit reads as stopped, its text kept.
func (s *chatStore) conversationByID(id string) (*conversation, error) {
	ctx := context.Background()
	rows, err := s.db.Query(ctx,
		`SELECT id, title, workspace, created_at, updated_at, summary, summary_at FROM conversations WHERE id = ?`, id)
	if err != nil {
		return nil, fmt.Errorf("读取对话：%w", err)
	}
	if len(rows.Values) == 0 {
		return nil, nil
	}
	row := rows.Values[0]
	conv := &conversation{
		ID:        asString(row[0]),
		Title:     asString(row[1]),
		Workspace: asString(row[2]),
		CreatedAt: asInt64(row[3]),
		UpdatedAt: asInt64(row[4]),
		Summary:   asString(row[5]),
		SummaryAt: asInt64(row[6]),
	}
	messages, err := s.db.Query(ctx,
		`SELECT id, role, text, thinking, status, error, parts, usage, created_at FROM messages WHERE conversation_id = ? ORDER BY id`,
		conv.ID)
	if err != nil {
		return nil, fmt.Errorf("读取消息：%w", err)
	}
	interrupted := false
	for _, values := range messages.Values {
		m := &chatMessage{
			ID:        asInt64(values[0]),
			Role:      chatRole(asString(values[1])),
			Text:      asString(values[2]),
			Thinking:  asString(values[3]),
			Status:    chatStatus(asString(values[4])),
			Error:     asString(values[5]),
			CreatedAt: asInt64(values[8]),
		}
		if raw := asString(values[6]); raw != "" {
			if err := json.Unmarshal([]byte(raw), &m.Parts); err != nil {
				log.Printf("chat store: message %d parts: %v", m.ID, err)
			}
		}
		if raw := asString(values[7]); raw != "" {
			if err := json.Unmarshal([]byte(raw), &m.Usage); err != nil {
				log.Printf("chat store: message %d usage: %v", m.ID, err)
			}
		}
		if m.Status == chatStreaming {
			m.Status = chatStopped
			interrupted = true
		}
		if m.interruptedTools() {
			interrupted = true
			if err := s.updateMessage(conv.ID, m); err != nil {
				log.Printf("chat store: settle tools: %v", err)
			}
		}
		m.ensureParts()
		m.aggregate()
		m.Key = conv.nextKey
		conv.nextKey++
		conv.Messages = append(conv.Messages, m)
	}
	if interrupted {
		if _, err := s.db.Execute(ctx,
			`UPDATE messages SET status = 'stopped' WHERE conversation_id = ? AND status = 'streaming'`, conv.ID); err != nil {
			// The conversation still reads correctly; only the repair write
			// failed, so keep it and say so.
			log.Printf("chat store: settle interrupted reply: %v", err)
		}
	}
	conv.openLatestThinking()
	return conv, nil
}

// messageArgs is one message's values in the insert column order.
func messageArgs(convID string, m *chatMessage) []any {
	return []any{convID, string(m.Role), m.Text, m.Thinking, string(m.Status), m.Error, partsJSON(m), usageJSON(m), m.CreatedAt}
}

// partsJSON encodes the structured parts, empty when a message has none.
func partsJSON(m *chatMessage) string {
	if len(m.Parts) == 0 {
		return ""
	}
	b, err := json.Marshal(m.Parts)
	if err != nil {
		log.Printf("chat store: encode parts: %v", err)
		return ""
	}
	return string(b)
}

// usageJSON encodes the message's token usage, empty when the provider
// reported none.
func usageJSON(m *chatMessage) string {
	if m.Usage.isZero() {
		return ""
	}
	b, err := json.Marshal(m.Usage)
	if err != nil {
		log.Printf("chat store: encode usage: %v", err)
		return ""
	}
	return string(b)
}

// chatTitle is the one-line name a conversation takes from its first user
// message.
func chatTitle(text string) string {
	text = strings.Join(strings.Fields(text), " ")
	if text == "" {
		return "新对话"
	}
	runes := []rune(text)
	if len(runes) > 60 {
		return string(runes[:60]) + "…"
	}
	return text
}

// asString reads a text column, empty when it is null.
func asString(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

// asInt64 reads an integer column, zero when it is not one.
func asInt64(v any) int64 {
	switch n := v.(type) {
	case int64:
		return n
	case int:
		return int64(n)
	case float64:
		return int64(n)
	}
	return 0
}
