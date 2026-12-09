package app_test

import (
	"testing"

	"jagent/internal/app"
)

// TestVoiceSettingsSection 检查设置页左列有「语音」入口，点进去能看到两个
// 引擎选项与各自的说明。
func TestVoiceSettingsSection(t *testing.T) {
	_, tt := newTester(t)
	click(t, tt, "设置")
	if !tt.HasText("语音") {
		t.Fatalf("no voice section in %q", tt.Texts())
	}
	click(t, tt, "语音")
	for _, want := range []string{
		"识别引擎",
		"系统语音识别",
		"零配置，在设备上识别，音频不出本机。",
		"sherpa-onnx",
		"中文识别更强，支持长语音。需要下载引擎与模型。",
	} {
		if !tt.HasText(want) {
			t.Fatalf("no %q in voice section: %q", want, tt.Texts())
		}
	}
}

// TestVoiceEngineSwitch 检查点外挂引擎那一行会真的切换引擎，并显示下载入口。
func TestVoiceEngineSwitch(t *testing.T) {
	a, tt := newTester(t)
	click(t, tt, "设置")
	click(t, tt, "语音")
	click(t, tt, "sherpa-onnx")
	if a.VoiceEngine != app.EngineSherpa {
		t.Fatalf("engine = %v, want sherpa", a.VoiceEngine)
	}
	if !tt.HasText("下载并安装") && !tt.HasText("已安装") {
		t.Fatalf("no install entry: %q", tt.Texts())
	}
}
