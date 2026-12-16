// Package store 把对话和消息持久化到 ~/.jagent 下的 SQLite 数据库。
package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"jagent/internal/chat"
	"jagent/internal/logx"

	"github.com/egoist/mygo/plugins/sqlite"
	"github.com/google/uuid"
)

// Store 是对话数据库：~/.jagent 下的一个文件，与提供商配置相邻。
// MyGo 的 SQLite 插件不依赖 cgo，因此应用仍可用 CGO_ENABLED=0 运行测试。
type Store struct {
	db *sqlite.DB
}

// DatabaseFile 返回对话数据库的位置。文件与 config.json 相邻，二者同样
// 私密；无法确定用户目录时返回空串。
func DatabaseFile() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".jagent", "conversations.db")
}

// Open 打开 path 处的数据库，创建文件和目录（目录 0700、文件 0600），
// 并确保表结构存在；path 为空时报错。":memory:" 会创建私有内存库，测试使用。
func Open(path string) (*Store, error) {
	if path == "" {
		return nil, errors.New("没有对话数据库路径")
	}
	if path != ":memory:" {
		dir := filepath.Dir(path)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, fmt.Errorf("创建对话目录：%w", err)
		}
		if err := os.Chmod(dir, 0o700); err != nil {
			logx.Warnf("chatstore", "directory mode: %v", logx.SafeError(err))
		}
	}
	db, err := sqlite.Open(context.Background(), path, sqlite.OpenOptions{})
	if err != nil {
		return nil, fmt.Errorf("打开对话数据库：%w", err)
	}
	s := &Store{db: db}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	if path != ":memory:" {
		if err := os.Chmod(path, 0o600); err != nil {
			logx.Warnf("chatstore", "file mode: %v", logx.SafeError(err))
		}
	}
	logx.Noticef("chatstore", "opened %s", logx.SafePath(path))
	return s, nil
}

// migrate 创建应用读写的表。语句逐条执行，因为插件一次只运行一条。
// 首次发布后新增的列就地补齐，使已有对话在升级后仍可读取。
func (s *Store) migrate() error {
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
		`CREATE TABLE IF NOT EXISTS projects (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL DEFAULT '',
			root TEXT NOT NULL DEFAULT '',
			created_at INTEGER NOT NULL,
			updated_at INTEGER NOT NULL
		)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS projects_root ON projects(root)`,
	}
	for _, statement := range statements {
		if _, err := s.db.Execute(context.Background(), statement); err != nil {
			return fmt.Errorf("初始化对话数据库：%w", err)
		}
	}
	if err := s.ensureColumns("messages", map[string]string{
		"parts":    "TEXT NOT NULL DEFAULT ''",
		"usage":    "TEXT NOT NULL DEFAULT ''",
		"source":   "TEXT NOT NULL DEFAULT ''",
		"agent":    "TEXT NOT NULL DEFAULT ''",
		"agentid":  "TEXT NOT NULL DEFAULT ''",
		"images":   "TEXT NOT NULL DEFAULT ''",
		"reminder": "TEXT NOT NULL DEFAULT ''",
	}); err != nil {
		return err
	}
	return s.ensureColumns("conversations", map[string]string{
		"summary":    "TEXT NOT NULL DEFAULT ''",
		"summary_at": "INTEGER NOT NULL DEFAULT 0",
		"workspace":  "TEXT NOT NULL DEFAULT ''",
		"project_id": "TEXT NOT NULL DEFAULT ''",
		"archived":   "INTEGER NOT NULL DEFAULT 0",
		"permission": "INTEGER NOT NULL DEFAULT 0",
		"parent_id":  "TEXT NOT NULL DEFAULT ''",
		"agent_name": "TEXT NOT NULL DEFAULT ''",
		"agent_type": "TEXT NOT NULL DEFAULT ''",
		"agent_task": "TEXT NOT NULL DEFAULT ''",
	})
}

// ensureColumns 补齐表缺少的列。应用没有迁移版本表，因此读回表结构后
// 直接修补。
func (s *Store) ensureColumns(table string, columns map[string]string) error {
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
		logx.Noticef("chatstore", "added %s.%s", table, name)
	}
	return nil
}

// Close 关闭连接。写入是同步的，没有需要刷盘的数据。
func (s *Store) Close() error {
	return s.db.Close()
}

// AppendExchange 在一个事务里写入一条用户消息和应答它的助手占位消息，
// 首次交换时创建对话，并把行 ID 写回两条消息。出错时返回包装后的错误。
func (s *Store) AppendExchange(conv *chat.Conversation, user, assistant *chat.Message) error {
	now := time.Now().UnixMilli()
	if conv.CreatedAt == 0 {
		conv.CreatedAt = now
	}
	title := chatTitle(user.Text)
	if title == "新对话" && len(user.Images) > 0 {
		// 只发图片的会话：标题按张数写，侧栏不至于一排「新对话」。
		if len(user.Images) == 1 {
			title = "图片"
		} else {
			title = fmt.Sprintf("%d 张图片", len(user.Images))
		}
	}
	statements := []sqlite.Statement{
		{
			SQL: `INSERT OR IGNORE INTO conversations(id, title, workspace, project_id, permission, created_at, updated_at, parent_id, agent_name, agent_type, agent_task)
				VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			Args: []any{conv.ID, title, conv.Workspace, conv.ProjectID, conv.Permission, conv.CreatedAt, now,
				conv.ParentID, conv.AgentName, conv.AgentType, conv.AgentTask},
		},
		{
			SQL:  `INSERT INTO messages(conversation_id, role, text, thinking, status, error, parts, usage, source, agent, agentid, created_at, images, reminder) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			Args: messageArgs(conv.ID, user),
		},
		{
			SQL:  `INSERT INTO messages(conversation_id, role, text, thinking, status, error, parts, usage, source, agent, agentid, created_at, images, reminder) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			Args: messageArgs(conv.ID, assistant),
		},
		{
			SQL:  `UPDATE conversations SET title = CASE WHEN title = '' THEN ? ELSE title END, workspace = CASE WHEN workspace = '' THEN ? ELSE workspace END, permission = ?, updated_at = ? WHERE id = ?`,
			Args: []any{title, conv.Workspace, conv.Permission, now, conv.ID},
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

// AppendMessage 单独保存一条消息，必要时创建会话；用于应用的命令提示
// 和压缩进度行。
func (s *Store) AppendMessage(conv *chat.Conversation, m *chat.Message) error {
	now := time.Now().UnixMilli()
	if conv.CreatedAt == 0 {
		conv.CreatedAt = now
	}
	results, err := s.db.Transaction(context.Background(), []sqlite.Statement{
		{
			SQL: `INSERT OR IGNORE INTO conversations(id, title, workspace, project_id, permission, created_at, updated_at, parent_id, agent_name, agent_type, agent_task)
				VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			Args: []any{conv.ID, "", conv.Workspace, conv.ProjectID, conv.Permission, conv.CreatedAt, now,
				conv.ParentID, conv.AgentName, conv.AgentType, conv.AgentTask},
		},
		{
			SQL:  `INSERT INTO messages(conversation_id, role, text, thinking, status, error, parts, usage, source, agent, agentid, created_at, images, reminder) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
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

// SaveSummary 保存压缩后的摘要及其覆盖到的最后一条消息 ID。
func (s *Store) SaveSummary(conv *chat.Conversation) error {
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

// UpdateMessage 保存消息当前的文本、思考、状态、错误、分段和 token 用量。
func (s *Store) UpdateMessage(convID string, m *chat.Message) error {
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

// DeleteFrom 删除 fromID 及其后的消息，对应编辑消息后重新发送会替换
// 对话的这一部分。
func (s *Store) DeleteFrom(convID string, fromID int64) error {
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

// Summary 是侧栏与项目页里的一个会话：属于哪个文件夹与项目、何时最后
// 更新，以及是否已归档。ParentID 与 AgentName 在子代理会话上有值，侧栏据
// 此把它们分到单独的分区。
type Summary struct {
	ID        string
	Workspace string
	ProjectID string
	Title     string
	UpdatedAt int64
	Archived  bool
	ParentID  string
	AgentName string
}

// ListConversations 读取未归档的会话，最新的在前，供「对话」列表与项目
// 树分组。
func (s *Store) ListConversations() ([]Summary, error) {
	return s.listConversations("archived = 0")
}

// ListArchivedConversations 读取已归档的会话，供设置里的「归档」分区。
func (s *Store) ListArchivedConversations() ([]Summary, error) {
	return s.listConversations("archived = 1")
}

// listConversations 按 where 条件读取会话摘要。条件只由本文件给出，不拼接
// 外部输入。
func (s *Store) listConversations(where string) ([]Summary, error) {
	rows, err := s.db.Query(context.Background(),
		`SELECT id, workspace, project_id, title, updated_at, archived, parent_id, agent_name FROM conversations WHERE `+where+` ORDER BY updated_at DESC, id`)
	if err != nil {
		return nil, fmt.Errorf("读取会话列表：%w", err)
	}
	out := make([]Summary, 0, len(rows.Values))
	for _, row := range rows.Values {
		out = append(out, Summary{
			ID:        asString(row[0]),
			Workspace: asString(row[1]),
			ProjectID: asString(row[2]),
			Title:     asString(row[3]),
			UpdatedAt: asInt64(row[4]),
			Archived:  asInt64(row[5]) != 0,
			ParentID:  asString(row[6]),
			AgentName: asString(row[7]),
		})
	}
	return out, nil
}

// UpdateWorkspace 把已保存的会话移到另一个项目文件夹，与切换工作区
// 的行为一致。
func (s *Store) UpdateWorkspace(id, root string) error {
	if id == "" || root == "" {
		return nil
	}
	if _, err := s.db.Execute(context.Background(),
		`UPDATE conversations SET workspace = ? WHERE id = ?`, root, id); err != nil {
		return fmt.Errorf("更新会话文件夹：%w", err)
	}
	return nil
}

// UpdateProject 把会话改归到另一个项目。会话还没写入数据库时更新不到任何
// 行，值会在第一次写入消息、创建会话行时带上。
func (s *Store) UpdateProject(id, projectID string) error {
	if id == "" {
		return nil
	}
	if _, err := s.db.Execute(context.Background(),
		`UPDATE conversations SET project_id = ? WHERE id = ?`, projectID, id); err != nil {
		return fmt.Errorf("更新会话所属项目：%w", err)
	}
	return nil
}

// UpdatePermission 保存会话最后选择的审批模式下标。会话还没写入数据库时
// 更新不到任何行，值会在第一次写入消息、创建会话行时带上。
func (s *Store) UpdatePermission(id string, permission int) error {
	if id == "" {
		return nil
	}
	if _, err := s.db.Execute(context.Background(),
		`UPDATE conversations SET permission = ? WHERE id = ?`, permission, id); err != nil {
		return fmt.Errorf("更新会话审批模式：%w", err)
	}
	return nil
}

// Project 是用户显式建立的项目：一个文件夹，以及归属它的会话。
type Project struct {
	ID        string
	Name      string
	Root      string
	CreatedAt int64
	UpdatedAt int64
}

// CreateProject 登记一个文件夹作为项目并返回它；同一文件夹已有项目时
// 返回已有记录，不重复创建。名称为空时取文件夹名。
func (s *Store) CreateProject(name, root string) (*Project, error) {
	root = filepath.Clean(strings.TrimSpace(root))
	if root == "" || root == "." {
		return nil, errors.New("没有项目文件夹")
	}
	name = strings.TrimSpace(name)
	if name == "" {
		name = filepath.Base(root)
	}
	now := time.Now().UnixMilli()
	if _, err := s.db.Execute(context.Background(),
		`INSERT OR IGNORE INTO projects(id, name, root, created_at, updated_at) VALUES(?, ?, ?, ?, ?)`,
		uuid.NewString(), name, root, now, now); err != nil {
		return nil, fmt.Errorf("创建项目：%w", err)
	}
	return s.ProjectByRoot(root)
}

// ListProjects 读取全部项目，最新建立的在前。
func (s *Store) ListProjects() ([]Project, error) {
	rows, err := s.db.Query(context.Background(),
		`SELECT id, name, root, created_at, updated_at FROM projects ORDER BY updated_at DESC, name`)
	if err != nil {
		return nil, fmt.Errorf("读取项目列表：%w", err)
	}
	out := make([]Project, 0, len(rows.Values))
	for _, row := range rows.Values {
		out = append(out, Project{
			ID:        asString(row[0]),
			Name:      asString(row[1]),
			Root:      asString(row[2]),
			CreatedAt: asInt64(row[3]),
			UpdatedAt: asInt64(row[4]),
		})
	}
	return out, nil
}

// ProjectByID 读取一个项目，不存在时返回 nil。
func (s *Store) ProjectByID(id string) (*Project, error) {
	return s.queryProject(`SELECT id, name, root, created_at, updated_at FROM projects WHERE id = ?`, id)
}

// ProjectByRoot 读取根目录为 root 的项目，不存在时返回 nil。
func (s *Store) ProjectByRoot(root string) (*Project, error) {
	root = filepath.Clean(strings.TrimSpace(root))
	if root == "" || root == "." {
		return nil, nil
	}
	return s.queryProject(`SELECT id, name, root, created_at, updated_at FROM projects WHERE root = ?`, root)
}

// queryProject 执行一条返回项目行的查询。
func (s *Store) queryProject(sql, arg string) (*Project, error) {
	rows, err := s.db.Query(context.Background(), sql, arg)
	if err != nil {
		return nil, fmt.Errorf("读取项目：%w", err)
	}
	if len(rows.Values) == 0 {
		return nil, nil
	}
	row := rows.Values[0]
	return &Project{
		ID:        asString(row[0]),
		Name:      asString(row[1]),
		Root:      asString(row[2]),
		CreatedAt: asInt64(row[3]),
		UpdatedAt: asInt64(row[4]),
	}, nil
}

// DeleteProject 删除项目及其全部会话（含已归档）与消息；磁盘上的文件夹
// 保持原样。项目不存在时不做任何事。
func (s *Store) DeleteProject(id string) error {
	if id == "" {
		return nil
	}
	_, err := s.db.Transaction(context.Background(), []sqlite.Statement{
		{
			SQL:  `DELETE FROM messages WHERE conversation_id IN (SELECT id FROM conversations WHERE project_id = ?)`,
			Args: []any{id},
		},
		{
			SQL:  `DELETE FROM conversations WHERE project_id = ?`,
			Args: []any{id},
		},
		{
			SQL:  `DELETE FROM projects WHERE id = ?`,
			Args: []any{id},
		},
	})
	if err != nil {
		return fmt.Errorf("删除项目：%w", err)
	}
	return nil
}

// RenameConversation 修改会话标题。标题为空时报错；不更新 updated_at，
// 避免重命名把会话推到列表最前。
func (s *Store) RenameConversation(id, title string) error {
	title = strings.TrimSpace(title)
	if id == "" {
		return errors.New("没有会话 ID")
	}
	if title == "" {
		return errors.New("标题不能为空")
	}
	if _, err := s.db.Execute(context.Background(),
		`UPDATE conversations SET title = ? WHERE id = ?`, title, id); err != nil {
		return fmt.Errorf("重命名会话：%w", err)
	}
	return nil
}

// DeleteConversation 删除会话及其全部消息。
func (s *Store) DeleteConversation(id string) error {
	if id == "" {
		return nil
	}
	_, err := s.db.Transaction(context.Background(), []sqlite.Statement{
		{SQL: `DELETE FROM messages WHERE conversation_id = ?`, Args: []any{id}},
		{SQL: `DELETE FROM conversations WHERE id = ?`, Args: []any{id}},
	})
	if err != nil {
		return fmt.Errorf("删除会话：%w", err)
	}
	return nil
}

// SetConversationArchived 设置会话是否归档；归档的会话不出现在「对话」
// 与项目树中，只在设置的「归档」分区列出。
func (s *Store) SetConversationArchived(id string, archived bool) error {
	if id == "" {
		return nil
	}
	value := 0
	if archived {
		value = 1
	}
	if _, err := s.db.Execute(context.Background(),
		`UPDATE conversations SET archived = ? WHERE id = ?`, value, id); err != nil {
		return fmt.Errorf("更新会话归档状态：%w", err)
	}
	return nil
}

// CreateConversation 显式写入一个会话行，用于分支复制出的新会话。
func (s *Store) CreateConversation(conv *chat.Conversation) error {
	if conv == nil || conv.ID == "" {
		return errors.New("没有会话 ID")
	}
	now := time.Now().UnixMilli()
	if conv.CreatedAt == 0 {
		conv.CreatedAt = now
	}
	if conv.UpdatedAt == 0 {
		conv.UpdatedAt = now
	}
	archived := 0
	if conv.Archived {
		archived = 1
	}
	if _, err := s.db.Execute(context.Background(),
		`INSERT INTO conversations(id, title, workspace, project_id, archived, permission, created_at, updated_at, summary, summary_at, parent_id, agent_name, agent_type, agent_task)
			VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		conv.ID, conv.Title, conv.Workspace, conv.ProjectID, archived, conv.Permission, conv.CreatedAt, conv.UpdatedAt,
		conv.Summary, conv.SummaryAt, conv.ParentID, conv.AgentName, conv.AgentType, conv.AgentTask); err != nil {
		return fmt.Errorf("创建会话：%w", err)
	}
	return nil
}

// DuplicateConversation 把一条会话完整复制成新的会话：新 ID、新时间，
// 沿用 workspace、project_id 与审批模式，复制全部消息；摘要按消息行号
// 映射到副本。中途失败时删除副本，不留下半条会话。
func (s *Store) DuplicateConversation(id string) (string, error) {
	src, err := s.ConversationByID(id)
	if err != nil {
		return "", err
	}
	if src == nil {
		return "", fmt.Errorf("会话不存在：%s", id)
	}
	dup := chat.NewConversation()
	dup.Title = branchTitle(src.Title)
	dup.Workspace = src.Workspace
	dup.ProjectID = src.ProjectID
	dup.Permission = src.Permission
	if err := s.CreateConversation(dup); err != nil {
		return "", err
	}
	summaryAt := int64(0)
	for _, m := range src.Messages {
		oldID := m.ID
		m.ID = 0
		if err := s.AppendMessage(dup, m); err != nil {
			if cleanup := s.DeleteConversation(dup.ID); cleanup != nil {
				logx.Warnf("chatstore", "clean incomplete branch %s: %v", dup.ID, logx.SafeError(cleanup))
			}
			return "", err
		}
		if src.SummaryAt > 0 && oldID == src.SummaryAt {
			summaryAt = m.ID
		}
	}
	if src.Summary != "" && summaryAt > 0 {
		dup.Summary, dup.SummaryAt = src.Summary, summaryAt
		if err := s.SaveSummary(dup); err != nil {
			logx.Warnf("chatstore", "branch %s summary: %v", dup.ID, logx.SafeError(err))
		}
	}
	logx.Noticef("chatstore", "branched conversation=%s into %s messages=%d", id, dup.ID, len(src.Messages))
	return dup.ID, nil
}

// branchTitle 给分支会话一个可辨认的标题。
func branchTitle(title string) string {
	title = strings.TrimSpace(title)
	if title == "" {
		title = "新对话"
	}
	return title + "（分支）"
}

// LatestConversation 加载最后更新的未归档主会话；数据库为空时返回 nil。
// 子代理会话不算主会话，它属于发起它的那条会话。
func (s *Store) LatestConversation() (*chat.Conversation, error) {
	rows, err := s.db.Query(context.Background(),
		`SELECT id FROM conversations WHERE archived = 0 AND parent_id = '' ORDER BY updated_at DESC, id LIMIT 1`)
	if err != nil {
		return nil, fmt.Errorf("读取对话：%w", err)
	}
	if len(rows.Values) == 0 {
		return nil, nil
	}
	return s.ConversationByID(asString(rows.Values[0][0]))
}

// ConversationByID 加载一个会话及其消息，会话不存在时返回 nil。应用
// 退出时仍在流式输出的回复会被读成已停止，已有文本保留，未完成的工具
// 调用会结算为中断。
func (s *Store) ConversationByID(id string) (*chat.Conversation, error) {
	ctx := context.Background()
	rows, err := s.db.Query(ctx,
		`SELECT id, title, workspace, project_id, archived, created_at, updated_at, summary, summary_at, permission, parent_id, agent_name, agent_type, agent_task FROM conversations WHERE id = ?`, id)
	if err != nil {
		return nil, fmt.Errorf("读取对话：%w", err)
	}
	if len(rows.Values) == 0 {
		return nil, nil
	}
	row := rows.Values[0]
	conv := &chat.Conversation{
		ID:         asString(row[0]),
		Title:      asString(row[1]),
		Workspace:  asString(row[2]),
		ProjectID:  asString(row[3]),
		Archived:   asInt64(row[4]) != 0,
		Permission: int(asInt64(row[9])),
		CreatedAt:  asInt64(row[5]),
		UpdatedAt:  asInt64(row[6]),
		Summary:    asString(row[7]),
		SummaryAt:  asInt64(row[8]),
		ParentID:   asString(row[10]),
		AgentName:  asString(row[11]),
		AgentType:  asString(row[12]),
		AgentTask:  asString(row[13]),
	}
	messages, err := s.db.Query(ctx,
		`SELECT id, role, text, thinking, status, error, parts, usage, source, agent, agentid, created_at, images, reminder FROM messages WHERE conversation_id = ? ORDER BY id`,
		conv.ID)
	if err != nil {
		return nil, fmt.Errorf("读取消息：%w", err)
	}
	interrupted := false
	for _, values := range messages.Values {
		m := &chat.Message{
			ID:          asInt64(values[0]),
			Role:        chat.Role(asString(values[1])),
			Text:        asString(values[2]),
			Thinking:    asString(values[3]),
			Status:      chat.Status(asString(values[4])),
			Error:       asString(values[5]),
			Source:      asString(values[8]),
			AgentName:   asString(values[9]),
			AgentConvID: asString(values[10]),
			CreatedAt:   asInt64(values[11]),
			Reminder:    asString(values[13]),
		}
		if raw := asString(values[6]); raw != "" {
			if err := json.Unmarshal([]byte(raw), &m.Parts); err != nil {
				logx.Warnf("chatstore", "message %d parts: %v", m.ID, logx.SafeError(err))
			}
		}
		if raw := asString(values[7]); raw != "" {
			if err := json.Unmarshal([]byte(raw), &m.Usage); err != nil {
				logx.Warnf("chatstore", "message %d usage: %v", m.ID, logx.SafeError(err))
			}
		}
		if raw := asString(values[12]); raw != "" {
			if err := json.Unmarshal([]byte(raw), &m.Images); err != nil {
				logx.Warnf("chatstore", "message %d images: %v", m.ID, logx.SafeError(err))
			}
		}
		if m.Status == chat.StatusStreaming {
			m.Status = chat.StatusStopped
			interrupted = true
		}
		if m.InterruptedTools() {
			interrupted = true
			if err := s.UpdateMessage(conv.ID, m); err != nil {
				logx.Warnf("chatstore", "settle tools: %v", logx.SafeError(err))
			}
		}
		m.EnsureParts()
		m.Aggregate()
		m.Key = conv.NextKey
		conv.NextKey++
		conv.Messages = append(conv.Messages, m)
	}
	chat.RebuildInjectedSkills(conv)
	if interrupted {
		if _, err := s.db.Execute(ctx,
			`UPDATE messages SET status = 'stopped' WHERE conversation_id = ? AND status = 'streaming'`, conv.ID); err != nil {
			// 对话本身仍能正确读取，只是修补写入失败，因此保留并记录日志。
			logx.Warnf("chatstore", "settle interrupted reply: %v", logx.SafeError(err))
		}
	}
	return conv, nil
}

// messageArgs 按插入列的顺序返回一条消息的值。
func messageArgs(convID string, m *chat.Message) []any {
	return []any{convID, string(m.Role), m.Text, m.Thinking, string(m.Status), m.Error,
		partsJSON(m), usageJSON(m), m.Source, m.AgentName, m.AgentConvID, m.CreatedAt, imagesJSON(m), m.Reminder}
}

// imagesJSON 编码消息携带的图片，没有图片或编码失败时返回空串。
func imagesJSON(m *chat.Message) string {
	if len(m.Images) == 0 {
		return ""
	}
	b, err := json.Marshal(m.Images)
	if err != nil {
		logx.Errorf("chatstore", "encode images: %v", logx.SafeError(err))
		return ""
	}
	return string(b)
}

// partsJSON 编码结构化分段，没有分段或编码失败时返回空串。
func partsJSON(m *chat.Message) string {
	if len(m.Parts) == 0 {
		return ""
	}
	b, err := json.Marshal(m.Parts)
	if err != nil {
		logx.Errorf("chatstore", "encode parts: %v", logx.SafeError(err))
		return ""
	}
	return string(b)
}

// usageJSON 编码消息的 token 用量，提供商未报告或编码失败时返回空串。
func usageJSON(m *chat.Message) string {
	if m.Usage.IsZero() {
		return ""
	}
	b, err := json.Marshal(m.Usage)
	if err != nil {
		logx.Errorf("chatstore", "encode usage: %v", logx.SafeError(err))
		return ""
	}
	return string(b)
}

// chatTitle 从第一条用户消息生成一行会话标题；空文本时为「新对话」，
// 超过 60 个字符会截断。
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

// asString 读取文本列，值不是字符串时返回空串。
func asString(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

// asInt64 读取整数列，类型不符时返回零。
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
