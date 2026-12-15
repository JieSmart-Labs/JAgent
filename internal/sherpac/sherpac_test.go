package sherpac

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestErrorIdentity(t *testing.T) {
	if errors.Is(ErrVersionMismatch, ErrLoadFailed) || errors.Is(ErrLoadFailed, ErrModelFailed) {
		t.Fatal("distinct native errors must not match")
	}
}

func TestRealLocalLibraryLoadAndVersionCheck(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no home dir")
	}
	libName := "libsherpa-onnx-c-api.dylib"
	switch runtime.GOOS {
	case "windows":
		libName = "sherpa-onnx-c-api.dll"
	case "linux":
		libName = "libsherpa-onnx-c-api.so"
	}
	libPath := filepath.Join(home, ".jagent", "voice", "engine", "v2.0.4", "lib", libName)
	if _, err := os.Stat(libPath); err != nil {
		t.Skipf("local sherpa library not installed at %s", libPath)
	}

	loader, err := NewLoader()
	if err != nil {
		t.Fatalf("NewLoader: %v", err)
	}

	// 1. 错误的期望版本必须返回 ErrVersionMismatch，防止 ABI 错位。
	if _, err := loader.Load(RuntimeConfig{
		LibPath:     libPath,
		ExpectedVer: "99.9.9",
	}); !errors.Is(err, ErrVersionMismatch) {
		t.Fatalf("version mismatch = %v, want ErrVersionMismatch", err)
	}

	// 2. 正确版本加载成功并读回版本字符串。
	eng, err := loader.Load(RuntimeConfig{
		LibPath:     libPath,
		ExpectedVer: "2.0.4",
		Threads:     2,
	})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	defer eng.Close()
	if v := eng.Version(); v == "" {
		t.Fatal("empty version")
	}

	// 3. 若本机装有 SenseVoice 模型，验证常驻内存连续解码。
	modelDir := filepath.Join(home, ".jagent", "voice", "models", "sherpa-onnx-sense-voice-zh-en-ja-ko-yue-int8-2025-09-09")
	modelPath := filepath.Join(modelDir, "model.int8.onnx")
	tokensPath := filepath.Join(modelDir, "tokens.txt")
	if _, err := os.Stat(modelPath); err != nil {
		t.Skip("SenseVoice model not installed")
	}
	asr, err := eng.NewASR(ASRConfig{
		ModelPath:  modelPath,
		TokensPath: tokensPath,
		Language:   "zh",
		UseITN:     true,
	})
	if err != nil {
		t.Fatalf("NewASR: %v", err)
	}
	defer asr.Close()

	// 连续送 2 段 0.5s 静音（16000Hz * 0.5s * 2 bytes），验证常驻无崩、极速返回。
	silence := make([]byte, 16000)
	for i := 0; i < 2; i++ {
		start := time.Now()
		_, err := asr.Decode(context.Background(), silence)
		if err != nil {
			t.Fatalf("Decode #%d: %v", i, err)
		}
		t.Logf("resident SenseVoice decode #%d took %v", i+1, time.Since(start))
	}
}
