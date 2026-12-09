package config

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// Preferences 是应用在启动之间记住的偏好。
type Preferences struct {
	Theme     string `json:"theme"`
	Model     int    `json:"model"`
	Workspace string `json:"workspace,omitempty"`
	// SubagentProvider 与 SubagentModel 是子代理使用的模型，按稳定 ID 保存
	// 而不是索引：增删提供商时索引会错位，ID 不会。两者都为空表示子代理
	// 跟随当前模型。
	SubagentProvider string `json:"subagent_provider,omitempty"`
	SubagentModel    string `json:"subagent_model,omitempty"`
}

// PreferencesFile 返回偏好文件的位置。
func PreferencesFile() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "JAgent", "settings.json")
}

// ReadPreferences 读取 path 处的偏好。文件不存在时返回 fs.ErrNotExist，
// 由调用方决定默认值。
func ReadPreferences(path string) (Preferences, error) {
	var p Preferences
	if path == "" {
		return p, os.ErrNotExist
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return p, err
	}
	if err := json.Unmarshal(b, &p); err != nil {
		return p, err
	}
	return p, nil
}

// WritePreferences 保存偏好。
func WritePreferences(path string, p Preferences) error {
	b, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o644)
}
