// sherpasmoke 冒烟验证 ~/.jagent/voice 下已安装的动态库与本地模型（VAD/ASR/TTS）。
package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"jagent/internal/sherpac"
)

func main() {
	home, _ := os.UserHomeDir()
	libName := "libsherpa-onnx-c-api.dylib"
	switch runtime.GOOS {
	case "windows":
		libName = "sherpa-onnx-c-api.dll"
	case "linux":
		libName = "libsherpa-onnx-c-api.so"
	}
	libPath := filepath.Join(home, ".jagent", "voice", "engine", "v2.0.4", "lib", libName)
	loader, err := sherpac.NewLoader()
	if err != nil {
		fmt.Fprintf(os.Stderr, "NewLoader: %v\n", err)
		os.Exit(1)
	}
	eng, err := loader.Load(sherpac.RuntimeConfig{LibPath: libPath, ExpectedVer: "2.0.4"})
	if err != nil {
		fmt.Fprintf(os.Stderr, "Load: %v\n", err)
		os.Exit(1)
	}
	defer eng.Close()
	fmt.Printf("loaded sherpa-onnx %s\n", eng.Version())

	modelDir := filepath.Join(home, ".jagent", "voice", "models", "sherpa-onnx-sense-voice-zh-en-ja-ko-yue-int8-2025-09-09")
	if _, err := os.Stat(filepath.Join(modelDir, "model.int8.onnx")); err == nil {
		asr, err := eng.NewASR(sherpac.ASRConfig{
			ModelPath:  filepath.Join(modelDir, "model.int8.onnx"),
			TokensPath: filepath.Join(modelDir, "tokens.txt"),
			Language:   "zh",
			UseITN:     true,
		})
		if err != nil {
			fmt.Fprintf(os.Stderr, "NewASR: %v\n", err)
			os.Exit(1)
		}
		defer asr.Close()
		start := time.Now()
		text, err := asr.Decode(context.Background(), make([]byte, 16000))
		fmt.Printf("ASR silence decode: text=%q err=%v elapsed=%v\n", text, err, time.Since(start))
	}
}
