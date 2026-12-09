package recorder

import "testing"

// TestParseAvIndex 检查从 avfoundation 设备表里按名字找音频序号。
func TestParseAvIndex(t *testing.T) {
	list := `[AVFoundation indev @ 0x7b80c18140] AVFoundation video devices:
[AVFoundation indev @ 0x7b80c18140] [0] Capture screen 0
[AVFoundation indev @ 0x7b80c18140] AVFoundation audio devices:
[AVFoundation indev @ 0x7b80c18140] [0] vivo TWS A4
[AVFoundation indev @ 0x7b80c18140] [1] MiRemoteV 2ch`
	if got := parseAvIndex(list, "MiRemoteV 2ch"); got != "1" {
		t.Fatalf("序号 = %q, want 1", got)
	}
	if got := parseAvIndex(list, "vivo TWS A4"); got != "0" {
		t.Fatalf("序号 = %q, want 0", got)
	}
	if got := parseAvIndex(list, "不存在的设备"); got != "" {
		t.Fatalf("找不到时应返回空，得到 %q", got)
	}
	// 视频设备的序号不该被当音频序号返回。
	if got := parseAvIndex(list, "Capture screen 0"); got != "" {
		t.Fatalf("视频设备应被忽略，得到 %q", got)
	}
}

// TestInputArgsDarwin 检查输入参数：空设备用默认输入。
func TestInputArgsDarwin(t *testing.T) {
	if got, err := inputArgs(Options{}); err == nil {
		if len(got) == 0 {
			t.Fatal("应当返回参数")
		}
	}
	if got, err := inputArgs(Options{Device: "1"}); err == nil {
		found := false
		for _, a := range got {
			if a == ":1" {
				found = true
			}
		}
		if !found {
			t.Fatalf("参数里没有 :1：%v", got)
		}
	}
}
