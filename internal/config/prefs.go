package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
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
	// VoiceLocale 是语音识别的语言（BCP 47），空表示跟随系统；
	// VoiceDevice 是输入设备的平台 ID，空表示系统默认输入。
	VoiceLocale string `json:"voice_locale,omitempty"`
	VoiceDevice string `json:"voice_device,omitempty"`
	// VoiceEngine 是选中的语音引擎：apple（系统内置，默认）或 sherpa
	// （外挂的 sherpa-onnx，需先下载）。VoiceMirror 是下载镜像前缀，
	// 空表示直连官方源。
	VoiceEngine string `json:"voice_engine,omitempty"`
	VoiceMirror string `json:"voice_mirror,omitempty"`
	// VoiceCallBackend 控制语音通话的音频与识别引擎：auto（默认，优先本地全双工）、
	// local（强制本地离线全双工）或 system（系统识别降级模式）。
	VoiceCallBackend string `json:"voice_call_backend,omitempty"`
	// VoiceCallLocalVoice 是本地 Kokoro TTS 的音色代号（如 zf_001）；空取默认中文女声。
	VoiceCallLocalVoice string `json:"voice_call_local_voice,omitempty"`
	// VoiceCallVoice 是语音通话的系统播报音色（macOS 上是 say 的音色名，如
	// Tingting）；空表示系统默认音色。
	VoiceCallVoice string `json:"voice_call_voice,omitempty"`
	// VoiceCallGap 是判停的静音阈值，毫秒。它对应设置里的「判停灵敏度」：
	// 值越大等得越久，口语停顿越不容易被当成说完。
	VoiceCallGap int `json:"voice_call_gap,omitempty"`
	// VoiceCallProvider 与 VoiceCallModel 是语音通话闲聊通道使用的模型，按
	// 稳定 ID 保存；都为空表示跟随当前模型。与子代理模型同样的理由：索引
	// 会随增删提供商错位，ID 不会。
	VoiceCallProvider string `json:"voice_call_provider,omitempty"`
	VoiceCallModel    string `json:"voice_call_model,omitempty"`
	// VoiceCallSpeakWork 控制后台任务的正文是否也朗读。指针用来区分「没有
	// 这个字段」（默认朗读）与显式关闭。
	VoiceCallSpeakWork *bool `json:"voice_call_speak_work,omitempty"`
	// SuggestNext 控制回复结束后是否预测下一条用户消息。指针用来区分
	// 「没有这个字段」（默认开启）与显式关闭。
	SuggestNext *bool `json:"suggest_next,omitempty"`
	// UIZoom 是界面缩放档位，1 为设计尺寸。指针用来区分「没有这个字段」
	// （按屏幕自动推导）与用户显式选过的档位。
	UIZoom *float32 `json:"ui_zoom,omitempty"`
	// PluginTrust 记住用户同意运行哪些插件的代码，键是「插件名@版本」。
	// 版本升级后键随之变化，用户会被重新询问一次，避免用旧版本的信任去
	// 放行新下载的代码。
	PluginTrust []string `json:"plugin_trust,omitempty"`
	// PluginDeclined 记住用户拒绝运行哪些插件的代码。与 PluginTrust 一起
	// 保证同一次询问只出现一遍：拒绝过的插件降级为仅声明式组件，升级版本
	// 后重新询问。
	PluginDeclined []string `json:"plugin_declined,omitempty"`
	// PluginGrants 记住用户批准过哪些宿主通道，键是「插件名@grant」，如
	// demo-hook@sessions.read。它只约束宿主通道，不改变插件进程已有的文件
	// 与网络权限。
	PluginGrants []string `json:"plugin_grants,omitempty"`
	// PluginGrantDeclined 记住用户拒绝过哪些宿主通道。与 PluginGrants 一起
	// 保证同一个通道只询问一次：拒绝过的通道保持关闭且不再弹框，卸载或改名
	// 后记录随之失去意义。
	PluginGrantDeclined []string `json:"plugin_grant_declined,omitempty"`
	// PluginDisabled 记住用户停用了哪些插件，键是插件名而不是「名字@版本」：
	// 停用是关于这个插件的长期决定，升级版本后不该失效。停用的插件整套不生效
	// （技能、子代理、MCP、代码进程、hook、工具），但信任与授权记录保留，重新
	// 启用时不必再授权一次。
	PluginDisabled []string `json:"plugin_disabled,omitempty"`
}

// PluginTrustKey 返回信任记录的键：插件名与版本。版本缺省时用 0.0.0，
// 与清单解析的默认值保持一致。
func PluginTrustKey(name, version string) string {
	if version == "" {
		version = "0.0.0"
	}
	return name + "@" + version
}

// PluginGrantKey 返回通道批准记录的键：插件名与 grant，如
// demo-hook@sessions.read。grant 先去掉两端空白；插件名或 grant 为空时返回
// 空串，调用方据此跳过，不写一条对不上任何通道的记录。
func PluginGrantKey(name, grant string) string {
	name = strings.TrimSpace(name)
	grant = strings.TrimSpace(grant)
	if name == "" || grant == "" {
		return ""
	}
	return name + "@" + grant
}

// SuggestNextEnabled 报告下一条消息预测是否开启。没有保存过这个字段时
// 按默认开启处理。
func (p Preferences) SuggestNextEnabled() bool {
	return p.SuggestNext == nil || *p.SuggestNext
}

// SpeakWorkEnabled 报告语音通话是否朗读后台任务的正文。没有保存过这个字段
// 时按默认开启处理。
func (p Preferences) SpeakWorkEnabled() bool {
	return p.VoiceCallSpeakWork == nil || *p.VoiceCallSpeakWork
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
