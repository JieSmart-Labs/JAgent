package app_test

import (
	"testing"

	"jagent/internal/app"
)

// TestInstallSherpaNeedsConfirmation 检查首次下载先打开确认框，并说明这是一次
// 普通（非删除）操作；确认前不会开始下载。
func TestInstallSherpaNeedsConfirmation(t *testing.T) {
	a, tt := newTester(t)
	click(t, tt, "设置")
	click(t, tt, "语音")
	click(t, tt, "sherpa-onnx")

	click(t, tt, "下载并安装")
	if !a.ConfirmOpen {
		t.Fatal("download started without confirmation")
	}
	if a.ConfirmKind != app.ConfirmSherpaInstall {
		t.Fatalf("confirm kind = %v, want install", a.ConfirmKind)
	}
	if a.ConfirmDestructive() {
		t.Fatal("install confirmation should not use the destructive style")
	}
	if a.SherpaInstalling {
		t.Fatal("download started before the user confirmed")
	}
	tt.Frame()
}
