// Package sherpa 把 sherpa-onnx 做成可下载的外挂语音引擎：引擎库与中文模型
// 都放在 ~/.jagent/voice 下，不进安装包。识别由一个独立子进程完成——它自己
// 采集麦克风并做离线识别，因此崩溃不会波及主应用，也不需要 Apple 的语音
// 权限。
//
// 引擎与模型都可从官方源下载，也可经镜像前缀中转；下载后按 SHA-256 校验，
// 解压先写临时目录再原子改名，中途失败不会留下半个安装。
package sherpa

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// Version 是引擎与模型的版本；升级时连同下面的清单一起改。
const Version = "v2.0.4"

// ModelVersion 是 SenseVoice 中文模型的版本。
const ModelVersion = "2025-09-09"

// modelName 是模型目录名，与压缩包解压后的顶层目录一致。
const modelName = "sherpa-onnx-sense-voice-zh-en-ja-ko-yue-int8-" + ModelVersion

// ErrNoAsset 表示当前平台没有可用的引擎包。
var ErrNoAsset = errors.New("当前平台没有可用的 sherpa-onnx 引擎")

// Asset 是一个可下载的文件：引擎包或模型包。
type Asset struct {
	// Name 是下载后的文件名。
	Name string
	// URL 是官方下载地址；配置了镜像时会被替换前缀。
	URL string
	// Size 是字节数，用于进度显示。
	Size int64
	// SHA256 是校验和，小写十六进制。
	SHA256 string
}

// Engine 返回当前平台的引擎包。
func Engine() (Asset, error) {
	a, ok := engineAssets[runtime.GOOS+"-"+runtime.GOARCH]
	if !ok {
		return Asset{}, fmt.Errorf("%w：%s/%s", ErrNoAsset, runtime.GOOS, runtime.GOARCH)
	}
	return a, nil
}

// Model 返回中文识别模型包。
func Model() Asset { return modelAsset }

// engineAssets 是各平台的引擎包。只收录实测过、确实带 bin/ 与 lib/ 的包：
// 上游没有提供 macOS Intel 的 shared 包，因此在 Intel Mac 上这里会报
// ErrNoAsset，由调用方回退到系统识别。
var engineAssets = map[string]Asset{
	"darwin-arm64": {
		Name:   "sherpa-onnx-" + Version + "-onnxruntime-1.28.0-osx-arm64-shared.tar.bz2",
		URL:    "https://github.com/k2-fsa/sherpa-onnx/releases/download/" + Version + "/sherpa-onnx-" + Version + "-onnxruntime-1.28.0-osx-arm64-shared.tar.bz2",
		Size:   45514696,
		SHA256: "45bfa7348a563a86ef3e7ae6ad1f77c0f1a92ae99f0a0c899ed62befd13a8c4d",
	},
	"windows-amd64": {
		Name:   "sherpa-onnx-" + Version + "-win-x64-shared-MD-Release-no-tts.tar.bz2",
		URL:    "https://github.com/k2-fsa/sherpa-onnx/releases/download/" + Version + "/sherpa-onnx-" + Version + "-win-x64-shared-MD-Release-no-tts.tar.bz2",
		Size:   27600878,
		SHA256: "1499cb2ef70798fec2cd9061ef7d632b4cd437bb6505d253d19f8fa4156bba24",
	},
	"windows-arm64": {
		Name:   "sherpa-onnx-" + Version + "-win-arm64-shared-MD-MinSizeRel-no-tts.tar.bz2",
		URL:    "https://github.com/k2-fsa/sherpa-onnx/releases/download/" + Version + "/sherpa-onnx-" + Version + "-win-arm64-shared-MD-MinSizeRel-no-tts.tar.bz2",
		Size:   22812471,
		SHA256: "bdbc4282b312ef6e601c64ddb1dc194428ed820a7b9e7a38df0f52f5bd884e24",
	},
}

// modelAsset 是中文识别模型包。
var modelAsset = Asset{
	Name:   modelName + ".tar.bz2",
	URL:    "https://github.com/k2-fsa/sherpa-onnx/releases/download/asr-models/" + modelName + ".tar.bz2",
	Size:   165_783_878,
	SHA256: "7305f7905bfcf77fa0b39388a313f3da35c68d971661a65475b56fb2162c8e63",
}

// Root 是引擎与模型存放的目录。
func Root() string { return filepath.Join(configDir(), "voice") }

// configDir 返回 ~/.jagent，与应用其他状态放在一起。
func configDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".jagent")
}

// EngineDir 是某版本引擎的安装目录。
func EngineDir() string { return filepath.Join(Root(), "engine", Version) }

// ModelDir 是模型的安装目录。
func ModelDir() string { return filepath.Join(Root(), "models", modelName) }

// Binary 返回识别可执行文件的路径。macOS 在 bin/ 下，Windows 直接放 bin 下
// 的 .exe。
func Binary() string {
	name := "sherpa-onnx-offline"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return filepath.Join(EngineDir(), "bin", name)
}

// State 是一次安装的完整程度。
type State int

const (
	// Missing 表示引擎或模型还没下载。
	Missing State = iota
	// Partial 表示只有一半：引擎在而模型缺，或反过来。
	Partial
	// Installed 表示两者都在。
	Installed
)

// String 是状态的显示名。
func (s State) String() string {
	switch s {
	case Installed:
		return "已安装"
	case Partial:
		return "安装不完整"
	default:
		return "未安装"
	}
}

// Status 报告当前安装状态与两部分的体积。
type Status struct {
	State       State
	EngineBytes int64
	ModelBytes  int64
}

// Total 是已占用的总字节数。
func (s Status) Total() int64 { return s.EngineBytes + s.ModelBytes }

// Ready 报告能否直接用这个引擎识别。
func (s Status) Ready() bool { return s.State == Installed }

// Inspect 报告当前安装状态。它只统计目录大小，不校验每个文件的完整性——
// 校验发生在下载与解压时。
func Inspect() Status {
	var st Status
	if _, err := os.Stat(Binary()); err == nil {
		st.EngineBytes = dirSize(EngineDir())
	}
	if _, err := os.Stat(filepath.Join(ModelDir(), "model.int8.onnx")); err == nil {
		st.ModelBytes = dirSize(ModelDir())
	}
	switch {
	case st.EngineBytes > 0 && st.ModelBytes > 0:
		st.State = Installed
	case st.EngineBytes > 0 || st.ModelBytes > 0:
		st.State = Partial
	default:
		st.State = Missing
	}
	return st
}

// dirSize 累计目录下所有普通文件的大小；目录不存在时返回 0。
func dirSize(dir string) int64 {
	var total int64
	_ = filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if info, err := d.Info(); err == nil {
			total += info.Size()
		}
		return nil
	})
	return total
}

// Remove 删掉引擎与模型，回到未安装状态。
func Remove() error {
	if err := os.RemoveAll(filepath.Join(Root(), "engine")); err != nil {
		return err
	}
	return os.RemoveAll(filepath.Join(Root(), "models"))
}

// verify 校验文件的 SHA-256。期望值为空时跳过——有些平台的包我们拿不到
// 上游校验和，此时只保证下载完整（大小一致），不做内容校验。
func verify(path, want string) error {
	if want == "" {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	got := hex.EncodeToString(h.Sum(nil))
	if !strings.EqualFold(got, want) {
		return fmt.Errorf("校验和不符：期望 %s，实际 %s", want, got)
	}
	return nil
}
