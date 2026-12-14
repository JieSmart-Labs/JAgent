package app

import (
	"os"
	"path/filepath"

	"jagent/internal/logx"
)

// 聊天会话的沙箱工作区。不属于任何项目的会话不借用别的项目的文件夹，而是
// 在自己的目录里工作：文件树、终端与工具路径都落在这一个目录，彼此不串。
// 目录名是 chat-<会话 UUID>，位置在 ~/.jagent/workspaces 下。

// chatSandboxPrefix 是沙箱目录名的前缀，一眼能看出它不是用户的项目文件夹。
const chatSandboxPrefix = "chat-"

// WorkspacesDir 返回聊天会话沙箱的根目录：~/.jagent/workspaces。家目录取
// 不到时返回空串，调用方退回启动目录。
func WorkspacesDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".jagent", "workspaces")
}

// ChatWorkspace 返回某个聊天会话的沙箱目录：~/.jagent/workspaces/chat-<UUID>。
// 它只算路径，不建目录；建目录由 ensureChatWorkspace 在真正切过去时做。
// 家目录取不到或会话没有标识时返回空串。
func ChatWorkspace(convID string) string {
	if convID == "" {
		return ""
	}
	base := WorkspacesDir()
	if base == "" {
		return ""
	}
	return filepath.Join(base, chatSandboxPrefix+convID)
}

// ensureChatWorkspace 建好聊天会话的沙箱目录并返回路径。目录已存在时直接
// 复用；建不出来时返回空串，让调用方退回启动目录，并把原因写进日志。
func (a *App) ensureChatWorkspace(convID string) string {
	dir := ChatWorkspace(convID)
	if dir == "" {
		return ""
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		logx.Warnf("workspace", "create sandbox %s: %v", logx.SafePath(dir), logx.SafeError(err))
		return ""
	}
	return dir
}

// isChatSandbox 报告一个目录是不是聊天会话的沙箱：位于 workspaces 根下。
// 侧栏与项目归属都据此判断，避免沙箱目录被当成项目。
func isChatSandbox(root string) bool {
	base := WorkspacesDir()
	if base == "" || root == "" {
		return false
	}
	clean := filepath.Clean(root)
	// 用父目录比对而不是前缀字符串：workspaces-old 不会被误判成 workspaces 下。
	return filepath.Dir(clean) == filepath.Clean(base)
}

// MigrateChatWorkspaces 把已有的旧聊天会话挪进各自的沙箱。早先「不进入项目」
// 的会话沿用的是上一个项目的目录，文件树与工具都落在那里；这里逐条给它们建
// 沙箱并改写会话与库里的工作区，让归属变成真实边界。已经有沙箱的会话跳过，
// 可重复调用。
//
// 它只处理不归属项目、不是子代理的会话；项目会话的文件归属本来就是项目目录，
// 不该动。迁移在后台一次做完，失败只记日志，不影响启动。
func (a *App) MigrateChatWorkspaces() {
	store := a.ChatStore
	if store == nil {
		return
	}
	list, err := store.ListConversations()
	if err != nil {
		logx.Warnf("workspace", "list conversations for sandbox migration: %v", logx.SafeError(err))
		return
	}
	moved := 0
	for _, conv := range list {
		if conv.ParentID != "" || conv.ProjectID != "" {
			continue
		}
		dir := ChatWorkspace(conv.ID)
		if dir == "" {
			continue
		}
		// 目录就是目标位置时已经是沙箱，重复执行不会做事。
		if filepath.Clean(conv.Workspace) == filepath.Clean(dir) {
			continue
		}
		if err := os.MkdirAll(dir, 0o700); err != nil {
			logx.Warnf("workspace", "create sandbox %s: %v", logx.SafePath(dir), logx.SafeError(err))
			continue
		}
		if err := store.UpdateWorkspace(conv.ID, dir); err != nil {
			logx.Warnf("workspace", "migrate conversation=%s to sandbox: %v", conv.ID, logx.SafeError(err))
			continue
		}
		// 当前打开的会话也要跟着换，否则界面和库里会不一致。
		if a.Chat != nil && a.Chat.ID == conv.ID {
			a.SetWorkspace(dir, true)
			a.Chat.ProjectID = ""
		}
		moved++
	}
	if moved > 0 {
		logx.Noticef("workspace", "migrated %d chat conversations into sandboxes", moved)
		a.ProjectsDirty = true
	}
}
