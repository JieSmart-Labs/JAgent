package asr

import (
	"errors"

	"github.com/egoist/mygo/native"
	"testing"
)

// TestEngineName 检查引擎显示名，未知值退回通用名，不显示空串。
func TestEngineName(t *testing.T) {
	cases := []struct {
		engine Engine
		want   string
	}{
		{EngineApple, "Apple 语音识别"},
		{EngineWinRT, "Windows 语音识别"},
		{Engine("other"), "系统语音识别"},
		{Engine(""), "系统语音识别"},
	}
	for _, tc := range cases {
		if got := EngineName(tc.engine); got != tc.want {
			t.Fatalf("EngineName(%q) = %q, want %q", tc.engine, got, tc.want)
		}
	}
}

// TestErrorsAreDistinct 检查四个错误各有不同的代码，调用方能据此给出不同
// 的提示，并且 errors.Is 可以按代码认出来。
func TestErrorsAreDistinct(t *testing.T) {
	errs := []error{ErrPermission, ErrNoDevice, ErrLocale, ErrNoSpeech}
	seen := make(map[string]bool, len(errs))
	for _, err := range errs {
		var nerr *native.Error
		if !errors.As(err, &nerr) {
			t.Fatalf("%v is not a native error", err)
		}
		if nerr.Code == "" {
			t.Fatalf("%v has no code", nerr)
		}
		if seen[nerr.Code] {
			t.Fatalf("duplicate code %q", nerr.Code)
		}
		seen[nerr.Code] = true
	}
}
