// Package sherpa 把 sherpa-onnx 做成可下载的外挂语音引擎与模型集合：引擎库、
// SenseVoice ASR、Silero VAD 与 Kokoro-82M 多语 TTS 都放在 ~/.jagent/voice 下，
// 不进主安装包。
//
// 引擎与模型都可从官方源下载，也可经镜像前缀中转；下载后按 SHA-256 校验，
// 压缩包解压到暂存目录再原子改名、裸模型校验后原子落盘，中途失败不会留下半个安装。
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

// Version 是引擎的版本；升级时连同下面的清单与 internal/sherpac/rust/src/ffi.rs 一起核对。
const Version = "v2.0.4"

// ModelVersion 是 SenseVoice 中文模型的版本。
const ModelVersion = "2025-09-09"

// modelName 是 SenseVoice 模型目录名，与压缩包解压后的顶层目录一致。
const modelName = "sherpa-onnx-sense-voice-zh-en-ja-ko-yue-int8-" + ModelVersion

// ttsModelName 是 Kokoro 多语 int8 TTS 模型目录名。
const ttsModelName = "kokoro-int8-multi-lang-v1_1"

// vadFileName 是 Silero VAD 单模型文件名。
const vadFileName = "silero_vad.onnx"

// manifestStampFile 记录每个已安装组件对应的清单 SHA-256，用于检测引擎升级（如
// Windows 从旧版 -no-tts 升级到含 TTS 版本）并触发原子覆盖。
const manifestStampFile = ".manifest-sha256"

// ErrNoAsset 表示当前平台没有可用的引擎包。
var ErrNoAsset = errors.New("当前平台没有可用的 sherpa-onnx 引擎")

// Asset 是一个可下载的文件：引擎包、压缩模型包或单个裸 ONNX 模型。
type Asset struct {
	// Name 是下载后的文件名。
	Name string
	// URL 是官方下载地址；配置了镜像时会被替换前缀。
	URL string
	// Size 是字节数，用于进度显示。
	Size int64
	// SHA256 是校验和，64 位小写十六进制。
	SHA256 string
	// Archive 为 true 表示 tar.bz2 压缩包，false 表示直接落盘的裸文件（如 silero_vad.onnx）。
	Archive bool
}

// Engine 返回当前平台的引擎包（含 C API 与 TTS 支持）。
func Engine() (Asset, error) {
	a, ok := engineAssets[runtime.GOOS+"-"+runtime.GOARCH]
	if !ok {
		return Asset{}, fmt.Errorf("%w：%s/%s", ErrNoAsset, runtime.GOOS, runtime.GOARCH)
	}
	return a, nil
}

// Model 返回 SenseVoice 多语 ASR 模型包。
func Model() Asset { return modelAsset }

// VADModel 返回 Silero VAD 模型文件（裸 ONNX，非压缩包）。
func VADModel() Asset { return vadAsset }

// TTSModel 返回 Kokoro 多语 int8 TTS 模型包。
func TTSModel() Asset { return ttsAsset }

// engineAssets 是各平台含 TTS 与 C API 的官方 shared 引擎包（均经 GitHub Release
// digest 核验固定 64 位 SHA-256）。macOS Intel 上游无 shared 包，返回 ErrNoAsset。
var engineAssets = map[string]Asset{
	"darwin-arm64": {
		Name:    "sherpa-onnx-" + Version + "-onnxruntime-1.28.0-osx-arm64-shared.tar.bz2",
		URL:     "https://github.com/k2-fsa/sherpa-onnx/releases/download/" + Version + "/sherpa-onnx-" + Version + "-onnxruntime-1.28.0-osx-arm64-shared.tar.bz2",
		Size:    45514696,
		SHA256:  "45bfa7348a563a86ef3e7ae6ad1f77c0f1a92ae99f0a0c899ed62befd13a8c4d",
		Archive: true,
	},
	"windows-amd64": {
		Name:    "sherpa-onnx-" + Version + "-win-x64-shared-MD-Release.tar.bz2",
		URL:     "https://github.com/k2-fsa/sherpa-onnx/releases/download/" + Version + "/sherpa-onnx-" + Version + "-win-x64-shared-MD-Release.tar.bz2",
		Size:    28718737,
		SHA256:  "5a1ad01f99cc4ccb4dfd2078d55bd96a3b22b369e9c55d293202f5851919a84a",
		Archive: true,
	},
	"windows-arm64": {
		Name:    "sherpa-onnx-" + Version + "-win-arm64-shared-MD-Release.tar.bz2",
		URL:     "https://github.com/k2-fsa/sherpa-onnx/releases/download/" + Version + "/sherpa-onnx-" + Version + "-win-arm64-shared-MD-Release.tar.bz2",
		Size:    27664772,
		SHA256:  "e1c27b950c57cbcee6486805e832862b00c24f24b2740bf88f111529aca758b6",
		Archive: true,
	},
	"linux-amd64": {
		Name:    "sherpa-onnx-" + Version + "-linux-x64-shared.tar.bz2",
		URL:     "https://github.com/k2-fsa/sherpa-onnx/releases/download/" + Version + "/sherpa-onnx-" + Version + "-linux-x64-shared.tar.bz2",
		Size:    45551496,
		SHA256:  "941e4d2617bd6cc7a57c0b5db13d1066cecaf1972c500e885bbfd754d441f4d0",
		Archive: true,
	},
	"linux-arm64": {
		Name:    "sherpa-onnx-" + Version + "-linux-aarch64-shared-cpu.tar.bz2",
		URL:     "https://github.com/k2-fsa/sherpa-onnx/releases/download/" + Version + "/sherpa-onnx-" + Version + "-linux-aarch64-shared-cpu.tar.bz2",
		Size:    43867763,
		SHA256:  "e17a7c8a8871863f7d6ea5521d33b1ac9700dbf5ee131772834fbe17a1eced4e",
		Archive: true,
	},
}

// modelAsset 是 SenseVoice 多语离线 ASR 模型包。
var modelAsset = Asset{
	Name:    modelName + ".tar.bz2",
	URL:     "https://github.com/k2-fsa/sherpa-onnx/releases/download/asr-models/" + modelName + ".tar.bz2",
	Size:    165_783_878,
	SHA256:  "7305f7905bfcf77fa0b39388a313f3da35c68d971661a65475b56fb2162c8e63",
	Archive: true,
}

// vadAsset 是 Silero VAD 单模型文件（裸 .onnx）。
var vadAsset = Asset{
	Name:    vadFileName,
	URL:     "https://github.com/k2-fsa/sherpa-onnx/releases/download/asr-models/" + vadFileName,
	Size:    643_854,
	SHA256:  "9e2449e1087496d8d4caba907f23e0bd3f78d91fa552479bb9c23ac09cbb1fd6",
	Archive: false,
}

// ttsAsset 是 Kokoro 多语 int8 TTS 模型包（支持中英文 103 说话人）。
var ttsAsset = Asset{
	Name:    ttsModelName + ".tar.bz2",
	URL:     "https://github.com/k2-fsa/sherpa-onnx/releases/download/tts-models/" + ttsModelName + ".tar.bz2",
	Size:    147_052_523,
	SHA256:  "259c9c8bc906d6078e4e0570421885dabb68b539c2f970fcbb890a58eeaf3e9c",
	Archive: true,
}

// KokoroVoice 描述一个 Kokoro-82M 多语模型的预置常用音色。
type KokoroVoice struct {
	ID    int    // sherpa-onnx speaker_id
	Code  string // 持久化标识，如 "zf_001"
	Label string // 下拉框显示名
}

// KokoroVoices 返回精选的 Kokoro 多语中英文音色列表（首项为默认中文女声）。
func KokoroVoices() []KokoroVoice {
	return []KokoroVoice{
		{ID: 45, Code: "zf_001", Label: "Kokoro · 清朗女声（中文）"},
		{ID: 46, Code: "zf_002", Label: "Kokoro · 温柔女声（中文）"},
		{ID: 47, Code: "zf_003", Label: "Kokoro · 知性女声（中文）"},
		{ID: 48, Code: "zf_004", Label: "Kokoro · 活泼女声（中文）"},
		{ID: 95, Code: "zm_010", Label: "Kokoro · 沉稳男声（中文）"},
		{ID: 96, Code: "zm_011", Label: "Kokoro · 爽朗男声（中文）"},
		{ID: 0, Code: "af_maple", Label: "Kokoro · Maple（英文女声）"},
		{ID: 3, Code: "af_sol", Label: "Kokoro · Sol（英文女声）"},
		{ID: 4, Code: "bf_vale", Label: "Kokoro · Vale（英式女声）"},
	}
}

// Root 是引擎与模型存放的根目录。
func Root() string { return filepath.Join(configDir(), "voice") }

func configDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".jagent")
}

// EngineDir 是当前版本引擎的安装目录。
func EngineDir() string { return filepath.Join(Root(), "engine", Version) }

// ModelDir 是 SenseVoice ASR 模型的安装目录。
func ModelDir() string { return filepath.Join(Root(), "models", modelName) }

// VADDir 是 Silero VAD 模型存放目录。
func VADDir() string { return filepath.Join(Root(), "models", "silero-vad") }

// VADModelPath 是 silero_vad.onnx 的完整路径。
func VADModelPath() string { return filepath.Join(VADDir(), vadFileName) }

// TTSModelDir 是 Kokoro TTS 模型的安装目录。
func TTSModelDir() string { return filepath.Join(Root(), "models", ttsModelName) }

// Binary 返回离线识别可执行文件的路径（供一次性听写使用）。
func Binary() string {
	name := "sherpa-onnx-offline"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return filepath.Join(EngineDir(), "bin", name)
}

// LibraryPath 返回 libsherpa-onnx-c-api 动态库路径（供 internal/sherpac 加载）。
func LibraryPath() string {
	switch runtime.GOOS {
	case "darwin":
		return filepath.Join(EngineDir(), "lib", "libsherpa-onnx-c-api.dylib")
	case "windows":
		// Windows 官方 shared 包的 DLL 可能落在 bin/ 或 lib/，优先取实际存在者。
		pBin := filepath.Join(EngineDir(), "bin", "sherpa-onnx-c-api.dll")
		if _, err := os.Stat(pBin); err == nil {
			return pBin
		}
		return filepath.Join(EngineDir(), "lib", "sherpa-onnx-c-api.dll")
	default:
		return filepath.Join(EngineDir(), "lib", "libsherpa-onnx-c-api.so")
	}
}

// State 是一次听写组件（引擎 + SenseVoice）的安装完整程度。
type State int

const (
	// Missing 表示引擎或模型还没下载。
	Missing State = iota
	// Partial 表示只有一半：引擎在而模型缺，或反过来。
	Partial
	// Installed 表示听写所需组件都已就绪。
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

// Status 报告当前所有本地语音组件的安装状态与占用体积。
type Status struct {
	State       State
	EngineBytes int64
	ModelBytes  int64
	VADBytes    int64
	TTSBytes    int64
	// EngineSupportsTTS 表示当前已安装的引擎是否匹配当前含 TTS 的清单。
	EngineSupportsTTS bool
}

// Total 返回全部已安装本地语音资产的总字节数。
func (s Status) Total() int64 { return s.EngineBytes + s.ModelBytes + s.VADBytes + s.TTSBytes }

// Ready 报告一次性听写（引擎 + SenseVoice）是否就绪。
func (s Status) Ready() bool { return s.State == Installed }

// CallASRReady 报告本地全双工通话「听」（引擎 + SenseVoice + Silero VAD）是否就绪。
func (s Status) CallASRReady() bool {
	return s.EngineBytes > 0 && s.ModelBytes > 0 && s.VADBytes > 0
}

// CallTTSReady 报告本地全双工通话「说」（含 TTS 引擎 + Kokoro 模型）是否就绪。
func (s Status) CallTTSReady() bool {
	return s.EngineBytes > 0 && s.EngineSupportsTTS && s.TTSBytes > 0
}

// CallBundleReady 报告本地全双工通话全套组件（引擎 + ASR + VAD + TTS）是否全部就绪。
func (s Status) CallBundleReady() bool {
	return s.CallASRReady() && s.CallTTSReady()
}

// Inspect 统计当前本地语音资产的安装状态与体积，不做全文件哈希校验。
func Inspect() Status {
	var st Status
	if _, err := os.Stat(Binary()); err == nil {
		st.EngineBytes = dirSize(EngineDir())
		st.EngineSupportsTTS = engineHasTTS()
	} else if _, err := os.Stat(LibraryPath()); err == nil {
		st.EngineBytes = dirSize(EngineDir())
		st.EngineSupportsTTS = engineHasTTS()
	}
	if _, err := os.Stat(filepath.Join(ModelDir(), "model.int8.onnx")); err == nil {
		st.ModelBytes = dirSize(ModelDir())
	}
	if info, err := os.Stat(VADModelPath()); err == nil && info.Size() > 0 {
		st.VADBytes = info.Size()
	}
	if _, err := os.Stat(filepath.Join(TTSModelDir(), "model.int8.onnx")); err == nil {
		st.TTSBytes = dirSize(TTSModelDir())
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

// engineHasTTS 判定已安装的引擎是否包含 TTS 支持：检查 .manifest-sha256 或
// sherpa-onnx-offline-tts 可执行文件（兼容老版本已装好的 macOS 完整包）。
func engineHasTTS() bool {
	if asset, err := Engine(); err == nil {
		if stampMatches(EngineDir(), asset.SHA256) {
			return true
		}
	}
	ttsBin := "sherpa-onnx-offline-tts"
	if runtime.GOOS == "windows" {
		ttsBin += ".exe"
	}
	_, err := os.Stat(filepath.Join(EngineDir(), "bin", ttsBin))
	return err == nil
}

func stampMatches(dir, wantSHA string) bool {
	if wantSHA == "" {
		return false
	}
	raw, err := os.ReadFile(filepath.Join(dir, manifestStampFile))
	if err != nil {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(string(raw)), wantSHA)
}

func writeStamp(dir, sha string) error {
	if sha == "" {
		return nil
	}
	return os.WriteFile(filepath.Join(dir, manifestStampFile), []byte(sha+"\n"), 0o644)
}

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

// Remove 删掉全部已安装的引擎与模型，回到未安装状态。
func Remove() error {
	if err := os.RemoveAll(filepath.Join(Root(), "engine")); err != nil {
		return err
	}
	return os.RemoveAll(filepath.Join(Root(), "models"))
}

// verify 校验文件的 SHA-256。期望值为空时跳过。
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
