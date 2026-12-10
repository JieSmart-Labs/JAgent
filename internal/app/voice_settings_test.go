package app_test

import (
	"testing"

	"jagent/internal/app"
	"jagent/internal/asr"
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
		"零配置，使用系统自带的识别引擎。",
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

// TestRemoteLocaleNeedsConsent 检查选择只能联网识别的语言时先弹确认框：
// 未确认前语言不变，确认后才生效。
func TestRemoteLocaleNeedsConsent(t *testing.T) {
	a, f := voiceApp(t)
	f.status = asr.Status{Engine: asr.EngineApple, Locale: "th-TH", Ready: true, Remote: true}

	a.SetVoiceLocale("th-TH")
	if a.VoiceLocale == "th-TH" {
		t.Fatal("locale changed without consent")
	}
	if !a.ConfirmOpen {
		t.Fatal("no confirmation for a remote locale")
	}

	a.ConfirmDelete()
	if a.VoiceLocale != "th-TH" {
		t.Fatalf("locale = %q after consent", a.VoiceLocale)
	}
}

// TestLocalLocaleSkipsConsent 检查本机识别的语言直接切换，不打扰用户。
func TestLocalLocaleSkipsConsent(t *testing.T) {
	a, f := voiceApp(t)
	f.status = asr.Status{Engine: asr.EngineApple, Locale: "zh-CN", Ready: true, Remote: false}

	a.SetVoiceLocale("zh-CN")
	if a.VoiceLocale != "zh-CN" {
		t.Fatalf("locale = %q, want zh-CN", a.VoiceLocale)
	}
	if a.ConfirmOpen {
		t.Fatal("confirmation shown for an on-device locale")
	}
}
