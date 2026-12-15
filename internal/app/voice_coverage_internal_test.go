package app

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"jagent/internal/asr"
	"jagent/internal/voice/recorder"
	"jagent/internal/voice/sherpa"

	"github.com/egoist/mygo/ui/richtext"
)

// zzCoverVoice 是可完全控制的识别引擎：状态、设备与错误都由测试指定，
// 不会碰麦克风，也不起子进程。
type zzCoverVoice struct {
	devices    []asr.Device
	devicesErr error
	status     asr.Status
	statusErr  error
	stopped    int
	stopErr    error
}

func (f *zzCoverVoice) Devices() ([]asr.Device, error) { return f.devices, f.devicesErr }

func (f *zzCoverVoice) Status(context.Context, string) (asr.Status, error) {
	return f.status, f.statusErr
}

func (f *zzCoverVoice) Transcribe(context.Context, asr.Options, func(string)) (asr.Result, error) {
	return asr.Result{}, context.Canceled
}

func (f *zzCoverVoice) Stop() error {
	f.stopped++
	return f.stopErr
}

// zzCoverApp 隔离 home 后构造应用；配置、偏好、数据库与 sherpa 目录都落在
// 临时目录，不读写真实 ~/.jagent。
func zzCoverApp(t *testing.T) *App {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	a := NewApp()
	t.Cleanup(a.Shutdown)
	return a
}

// zzCoverWait 轮询后台任务写回的状态，超时即失败。
func zzCoverWait(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

// zzCoverRequireSherpaAsset 在没有引擎包的平台上跳过下载测试。
func zzCoverRequireSherpaAsset(t *testing.T) {
	t.Helper()
	if _, err := sherpa.Engine(); err != nil {
		t.Skipf("no sherpa asset on this platform: %v", err)
	}
}

// TestVoiceEngineNames 检查引擎显示名按选中值与状态如实报告。
func TestVoiceEngineNames(t *testing.T) {
	a := zzCoverApp(t)
	if got := EngineName(EngineSherpa); !strings.Contains(got, "sherpa-onnx") {
		t.Fatalf("EngineName(sherpa) = %q", got)
	}
	if got := EngineName(EngineApple); got == "" {
		t.Fatal("EngineName(apple) is empty")
	}

	a.VoiceEngine = EngineSherpa
	if got := a.VoiceEngineName(); got != EngineName(EngineSherpa) {
		t.Fatalf("sherpa engine name = %q", got)
	}

	a.Voice = nil
	a.VoiceEngine = EngineApple
	if got := a.VoiceEngineName(); got != "" {
		t.Fatalf("name without recognizer = %q, want empty", got)
	}

	a.Voice = &zzCoverVoice{status: asr.Status{Engine: asr.EngineApple}}
	a.VoiceStatus = asr.Status{Engine: asr.EngineApple}
	if got := a.VoiceEngineName(); got != asr.EngineName(asr.EngineApple) {
		t.Fatalf("status engine name = %q", got)
	}
}

// TestFormatMB 检查体积格式化覆盖零、MB 与 GB 三档。
func TestFormatMB(t *testing.T) {
	cases := []struct {
		n    int64
		want string
	}{
		{0, "0 MB"},
		{-1, "0 MB"},
		{5 << 20, "5 MB"},
		{519 << 20, "519 MB"},
		{1024 << 20, "1.0 GB"},
		{1536 << 20, "1.5 GB"},
	}
	for _, c := range cases {
		if got := FormatMB(c.n); got != c.want {
			t.Errorf("FormatMB(%d) = %q, want %q", c.n, got, c.want)
		}
	}
}

// TestSherpaStatusLine 检查安装状态说明覆盖缺失、部分、已装与平台
// 不可用四种情况。
func TestSherpaStatusLine(t *testing.T) {
	a := zzCoverApp(t)
	a.SherpaStatus = sherpa.Status{State: sherpa.Missing}
	if got := a.SherpaStatusLine(); !strings.HasPrefix(got, "需要下载引擎") {
		t.Fatalf("missing status line = %q", got)
	}
	a.SherpaStatus = sherpa.Status{State: sherpa.Partial, EngineBytes: 1 << 20, ModelBytes: 2 << 20}
	if got := a.SherpaStatusLine(); !strings.Contains(got, "安装不完整") || !strings.Contains(got, "1 MB") {
		t.Fatalf("partial status line = %q", got)
	}
	a.SherpaStatus = sherpa.Status{State: sherpa.Installed, EngineBytes: 1 << 20, ModelBytes: 1 << 20}
	if got := a.SherpaStatusLine(); !strings.Contains(got, "已安装") || !strings.Contains(got, SherpaVersionLabel()) {
		t.Fatalf("installed status line = %q", got)
	}
	if !a.SherpaAvailable() {
		a.SherpaStatus = sherpa.Status{State: sherpa.Installed}
		if got := a.SherpaStatusLine(); !strings.Contains(got, "暂时只能用系统识别") {
			t.Fatalf("unavailable status line = %q", got)
		}
	}
}

// TestSherpaReadyAndRemove 检查 SherpaReady 依据真实安装文件，删除后
// 目录与状态都回到未安装。
func TestSherpaReadyAndRemove(t *testing.T) {
	a := zzCoverApp(t)
	if a.SherpaReady() {
		t.Fatal("engine reported ready in an empty home")
	}
	if err := os.MkdirAll(filepath.Dir(sherpa.Binary()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sherpa.Binary(), []byte("engine"), 0o755); err != nil {
		t.Fatal(err)
	}
	model := filepath.Join(sherpa.ModelDir(), "model.int8.onnx")
	if err := os.MkdirAll(filepath.Dir(model), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(model, []byte("model"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !a.SherpaReady() {
		t.Fatal("engine with both assets should be ready")
	}
	a.SherpaStatus = sherpa.Status{State: sherpa.Installed, EngineBytes: 6}

	a.RemoveSherpa()
	if got := a.SherpaNote; got != "已删除。" {
		t.Fatalf("note after remove = %q", got)
	}
	if _, err := os.Stat(sherpa.Binary()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("engine binary still present: %v", err)
	}
	zzCoverWait(t, "status refresh after remove", func() bool {
		return a.SherpaStatus.State == sherpa.Missing
	})
}

// TestRequestRemoveSherpa 检查未安装时不弹框，装有一半时弹统一的
// 删除确认。
func TestRequestRemoveSherpa(t *testing.T) {
	a := zzCoverApp(t)
	a.ConfirmOpen = false
	a.RequestRemoveSherpa()
	if a.ConfirmOpen {
		t.Fatal("confirmation opened with nothing installed")
	}

	model := filepath.Join(sherpa.ModelDir(), "model.int8.onnx")
	if err := os.MkdirAll(filepath.Dir(model), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(model, []byte("model"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.RequestRemoveSherpa()
	if !a.ConfirmOpen || a.ConfirmKind != ConfirmSherpa {
		t.Fatalf("confirmation open=%v kind=%d", a.ConfirmOpen, a.ConfirmKind)
	}
	if a.ConfirmID != "" || a.ConfirmIndex != -1 {
		t.Fatalf("confirmation id=%q index=%d", a.ConfirmID, a.ConfirmIndex)
	}
	if got := a.ConfirmName; got != SherpaVersionLabel() {
		t.Fatalf("confirmation name = %q", got)
	}
}

// TestInstallSherpaAlreadyInstalled 检查引擎与模型都已存在时安装直接
// 完成，提示与进度按成功收尾。
func TestInstallSherpaAlreadyInstalled(t *testing.T) {
	zzCoverRequireSherpaAsset(t)
	a := zzCoverApp(t)
	// 写入引擎库、校验戳与模型文件，模拟完整已安装状态以跳过网络下载。
	engAsset, err := sherpa.Engine()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{
		sherpa.LibraryPath(),
		filepath.Join(sherpa.EngineDir(), ".manifest-sha256"),
		filepath.Join(sherpa.ModelDir(), "model.int8.onnx"),
		filepath.Join(sherpa.ModelDir(), ".manifest-sha256"),
	} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		body := []byte("x")
		if filepath.Base(p) == ".manifest-sha256" {
			if strings.HasPrefix(p, sherpa.EngineDir()) {
				body = []byte(engAsset.SHA256 + "\n")
			} else {
				body = []byte(sherpa.Model().SHA256 + "\n")
			}
		}
		if err := os.WriteFile(p, body, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	a.SherpaInstalling = false
	a.InstallSherpa()
	if !a.SherpaInstalling {
		t.Fatal("install did not mark itself running")
	}
	zzCoverWait(t, "install finish", func() bool { return !a.SherpaInstalling })
	if got := a.SherpaNote; got != "安装完成。" {
		t.Fatalf("note = %q, want completion", got)
	}
	if a.SherpaProgress != (sherpa.Progress{}) {
		t.Fatalf("progress = %+v, want reset", a.SherpaProgress)
	}
	if a.sherpaCancel != nil {
		t.Fatal("cancel handle kept after install")
	}
}

// TestInstallSherpaFailure 检查下载失败时给出失败提示，并记录服务器
// 返回的原因。
func TestInstallSherpaFailure(t *testing.T) {
	zzCoverRequireSherpaAsset(t)
	a := zzCoverApp(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()
	a.VoiceMirror = srv.URL

	a.InstallSherpa()
	zzCoverWait(t, "install failure", func() bool { return !a.SherpaInstalling })
	if got := a.SherpaNote; !strings.HasPrefix(got, "安装失败：") {
		t.Fatalf("note = %q, want failure", got)
	}
	if !strings.Contains(a.SherpaNote, "500") {
		t.Fatalf("note = %q, want the server status", a.SherpaNote)
	}
	if a.sherpaCancel != nil {
		t.Fatal("cancel handle kept after failure")
	}
}

// TestInstallSherpaCancel 检查下载中可以取消，提示取消而不是失败。
func TestInstallSherpaCancel(t *testing.T) {
	zzCoverRequireSherpaAsset(t)
	a := zzCoverApp(t)
	reached := make(chan struct{})
	var notified bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		flusher, _ := w.(http.Flusher)
		buf := make([]byte, 16<<10)
		for {
			if _, err := w.Write(buf); err != nil {
				return
			}
			if flusher != nil {
				flusher.Flush()
			}
			if !notified {
				notified = true
				close(reached)
			}
			select {
			case <-r.Context().Done():
				return
			case <-time.After(5 * time.Millisecond):
			}
		}
	}))
	defer srv.Close()
	a.VoiceMirror = srv.URL

	a.InstallSherpa()
	select {
	case <-reached:
	case <-time.After(5 * time.Second):
		t.Fatal("download never started")
	}
	zzCoverWait(t, "progress update", func() bool { return a.SherpaProgress.Done > 0 })
	if got := a.SherpaProgress.Label; got == "" {
		t.Fatal("progress label is empty")
	}
	a.CancelSherpaInstall()
	zzCoverWait(t, "install cancel", func() bool { return !a.SherpaInstalling })
	if got := a.SherpaNote; got != "已取消下载。" {
		t.Fatalf("note = %q, want cancellation", got)
	}
}

// TestInstallSherpaSkipsWhileInstalling 检查重复触发安装不会重置状态。
func TestInstallSherpaSkipsWhileInstalling(t *testing.T) {
	a := zzCoverApp(t)
	a.SherpaInstalling = true
	a.SherpaNote = "keep"
	a.SherpaProgress = sherpa.Progress{Label: "keep", Done: 7}
	a.InstallSherpa()
	if !a.SherpaInstalling || a.SherpaNote != "keep" {
		t.Fatalf("state changed: installing=%v note=%q", a.SherpaInstalling, a.SherpaNote)
	}
	if a.SherpaProgress.Label != "keep" || a.SherpaProgress.Done != 7 {
		t.Fatalf("progress reset: %+v", a.SherpaProgress)
	}
	a.sherpaCancel = nil
	a.CancelSherpaInstall()
}

// TestInitVoice 检查初始化后引擎与相位一致；平台没有识别器时保持
// 不可用状态。
func TestInitVoice(t *testing.T) {
	a := zzCoverApp(t)
	a.InitVoice()
	if a.Voice != nil {
		if phase := a.VoicePhase(); phase != VoiceIdle {
			t.Fatalf("phase = %v with an engine", phase)
		}
		return
	}
	if phase := a.VoicePhase(); phase != VoiceUnavailable {
		t.Fatalf("phase = %v without an engine", phase)
	}
}

// TestRefreshVoiceDevices 检查设备列表后台读入成功与失败都会清掉
// 忙碌标记。每个场景用独立的应用，避免在后台 goroutine 读 a.Voice 时改它。
func TestRefreshVoiceDevices(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		a := zzCoverApp(t)
		a.Voice = &zzCoverVoice{devices: []asr.Device{{ID: "1", Name: "内置麦克风"}}}
		a.RefreshVoiceDevices()
		if !a.VoiceDeviceBusy {
			t.Fatal("device refresh did not mark itself busy")
		}
		zzCoverWait(t, "devices", func() bool { return !a.VoiceDeviceBusy })
		if len(a.VoiceDevices) != 1 || a.VoiceDevices[0].ID != "1" {
			t.Fatalf("devices = %+v", a.VoiceDevices)
		}
		if a.VoiceDevicesErr != "" {
			t.Fatalf("unexpected error %q", a.VoiceDevicesErr)
		}
	})

	t.Run("error", func(t *testing.T) {
		a := zzCoverApp(t)
		a.Voice = &zzCoverVoice{devicesErr: errors.New("设备读取失败")}
		a.RefreshVoiceDevices()
		zzCoverWait(t, "devices error", func() bool {
			return !a.VoiceDeviceBusy && a.VoiceDevicesErr != ""
		})
		if got := a.VoiceDevicesErr; got != "设备读取失败" {
			t.Fatalf("error = %q", got)
		}
	})

	t.Run("no engine", func(t *testing.T) {
		a := zzCoverApp(t)
		a.Voice = nil
		a.RefreshVoiceDevices()
		if a.VoiceDeviceBusy {
			t.Fatal("nil engine started a device refresh")
		}
	})
}

// TestRefreshVoiceStatus 检查状态查询成功写回，失败保留旧值，没有
// 引擎时直接返回。每个场景用独立的应用，避免与后台读取冲突。
func TestRefreshVoiceStatus(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		a := zzCoverApp(t)
		a.Voice = &zzCoverVoice{status: asr.Status{Engine: asr.EngineApple, Locale: "zh-CN", Ready: true}}
		a.VoiceStatus = asr.Status{}
		a.RefreshVoiceStatus()
		zzCoverWait(t, "voice status", func() bool { return a.VoiceStatus.Locale == "zh-CN" })
		if !a.VoiceStatus.Ready {
			t.Fatal("status should be ready")
		}
	})

	t.Run("error keeps the old status", func(t *testing.T) {
		a := zzCoverApp(t)
		a.Voice = &zzCoverVoice{statusErr: errors.New("查询失败")}
		a.VoiceStatus = asr.Status{Locale: "keep"}
		a.RefreshVoiceStatus()
		// 错误路径不写回；等一小会儿确认状态没被覆盖。
		time.Sleep(50 * time.Millisecond)
		if a.VoiceStatus.Locale != "keep" {
			t.Fatalf("failed query overwrote status: %+v", a.VoiceStatus)
		}
	})

	t.Run("no engine", func(t *testing.T) {
		a := zzCoverApp(t)
		a.Voice = nil
		a.VoiceStatus = asr.Status{Locale: "keep"}
		a.RefreshVoiceStatus()
		if a.VoiceStatus.Locale != "keep" {
			t.Fatalf("nil engine changed status: %+v", a.VoiceStatus)
		}
	})
}

// TestVoiceLocaleConsent 检查只能联网识别的语言先征得同意；本机
// 识别、外挂引擎与没有引擎时直接生效；查询失败按需要联网处理。
//
// 每个场景用独立的应用：写入语言会启动后台刷新，刷新读取 a.Voice；同一
// 个用例里事后改这些字段会与后台 goroutine 冲突。这里只在启动刷新之前
// 配置引擎，之后不再改它。
func TestVoiceLocaleConsent(t *testing.T) {
	t.Run("remote locale needs consent", func(t *testing.T) {
		a := zzCoverApp(t)
		a.Voice = &zzCoverVoice{status: asr.Status{Engine: asr.EngineApple, Remote: true}}
		a.VoiceLocale = ""
		a.SetVoiceLocale("th-TH")
		if a.VoiceLocale == "th-TH" {
			t.Fatal("remote locale applied without consent")
		}
		if !a.ConfirmOpen || a.ConfirmKind != ConfirmRemoteLocale {
			t.Fatalf("confirm open=%v kind=%d", a.ConfirmOpen, a.ConfirmKind)
		}
		if a.ConfirmID != "th-TH" || a.ConfirmIndex != -1 {
			t.Fatalf("confirm id=%q index=%d", a.ConfirmID, a.ConfirmIndex)
		}
		if a.ConfirmName != VoiceLocaleLabel("th-TH") {
			t.Fatalf("confirm name = %q", a.ConfirmName)
		}
		a.ConfirmDelete()
		if a.VoiceLocale != "th-TH" {
			t.Fatalf("locale = %q after consent", a.VoiceLocale)
		}
	})

	t.Run("same locale is a no-op", func(t *testing.T) {
		a := zzCoverApp(t)
		a.Voice = &zzCoverVoice{status: asr.Status{Engine: asr.EngineApple, Remote: true}}
		a.VoiceLocale = "th-TH"
		a.SetVoiceLocale("th-TH")
		if a.ConfirmOpen {
			t.Fatal("same locale opened a confirmation")
		}
	})

	t.Run("sherpa bypasses consent", func(t *testing.T) {
		a := zzCoverApp(t)
		a.Voice = &zzCoverVoice{status: asr.Status{Engine: asr.EngineApple, Remote: true}}
		a.VoiceEngine = EngineSherpa
		a.SetVoiceLocale("ja-JP")
		if a.VoiceLocale != "ja-JP" || a.ConfirmOpen {
			t.Fatalf("locale = %q confirm=%v with sherpa", a.VoiceLocale, a.ConfirmOpen)
		}
	})

	t.Run("on-device locale skips consent", func(t *testing.T) {
		a := zzCoverApp(t)
		a.Voice = &zzCoverVoice{status: asr.Status{Engine: asr.EngineApple, Remote: false}}
		a.SetVoiceLocale("zh-CN")
		if a.VoiceLocale != "zh-CN" || a.ConfirmOpen {
			t.Fatalf("locale = %q confirm=%v for an on-device locale", a.VoiceLocale, a.ConfirmOpen)
		}
	})

	t.Run("status error asks for consent", func(t *testing.T) {
		a := zzCoverApp(t)
		a.Voice = &zzCoverVoice{statusErr: errors.New("状态查询失败")}
		a.SetVoiceLocale("en-US")
		if !a.ConfirmOpen || a.ConfirmKind != ConfirmRemoteLocale {
			t.Fatalf("status error should ask for consent: open=%v kind=%d", a.ConfirmOpen, a.ConfirmKind)
		}
		if a.VoiceLocale == "en-US" {
			t.Fatal("locale applied after a failed status query")
		}
	})

	t.Run("no engine", func(t *testing.T) {
		a := zzCoverApp(t)
		a.Voice = nil
		a.SetVoiceLocale("ko-KR")
		if a.VoiceLocale != "ko-KR" || a.ConfirmOpen {
			t.Fatalf("locale = %q confirm=%v without an engine", a.VoiceLocale, a.ConfirmOpen)
		}
		if a.voiceLocaleNeedsRemote("en-US") {
			t.Fatal("nil engine should not require remote")
		}
	})
}

// TestVoiceEnginePreferenceRoundTrip 检查引擎选择按字符串写进偏好，
// 切换后落盘内容随之改变。
//
// 这里不调用 SetVoiceEngine：它会起后台 goroutine 刷安装状态，而测试进程
// 没有把那次写入与断言串行化的通道（生产里由窗口线程串行化）。该函数的
// 切换与去重已由 voice_settings_test.go 的视图用例覆盖。
func TestVoiceEnginePreferenceRoundTrip(t *testing.T) {
	a := zzCoverApp(t)
	a.SettingsFile = filepath.Join(t.TempDir(), "settings.json")
	a.VoiceEngine = EngineSherpa
	a.savePreferences()
	if got := ReadSettings(a.SettingsFile).VoiceEngine; got != string(EngineSherpa) {
		t.Fatalf("saved engine = %q", got)
	}
	a.VoiceEngine = EngineApple
	a.savePreferences()
	if got := ReadSettings(a.SettingsFile).VoiceEngine; got != string(EngineApple) {
		t.Fatalf("engine after switch = %q", got)
	}
}

// TestVoiceDevicePersistence 检查语言、设备、引擎与镜像都写进偏好
// 文件，重新读取时字段一致。这里直接改字段而不是调 SetVoiceEngine：那条
// 路径会起后台 goroutine 刷安装状态，在没有窗口的测试里无法等待它收尾。
func TestVoiceDevicePersistence(t *testing.T) {
	a := zzCoverApp(t)
	a.SettingsFile = filepath.Join(t.TempDir(), "settings.json")
	a.SetVoiceLocale("zh-CN")
	a.SetVoiceDevice("CoreAudio-42")
	a.SetVoiceDevice("CoreAudio-42") // 重复选择不改变状态
	a.VoiceMirror = "https://mirror.example"
	a.VoiceEngine = EngineSherpa
	a.savePreferences()

	got := ReadSettings(a.SettingsFile)
	if got.VoiceLocale != "zh-CN" || got.VoiceDevice != "CoreAudio-42" {
		t.Fatalf("voice prefs = %+v", got)
	}
	if got.VoiceEngine != string(EngineSherpa) {
		t.Fatalf("engine = %q", got.VoiceEngine)
	}
	if got.VoiceMirror != "https://mirror.example" {
		t.Fatalf("mirror = %q", got.VoiceMirror)
	}

	a.VoiceEngine = EngineApple
	a.savePreferences()
	if got := ReadSettings(a.SettingsFile).VoiceEngine; got != string(EngineApple) {
		t.Fatalf("engine after switch = %q", got)
	}
}

// TestVoicePicksAndOptions 检查两个下拉框的选项与选中项对齐。
func TestVoicePicksAndOptions(t *testing.T) {
	devices := []asr.Device{{ID: "1", Name: "内置麦克风"}, {ID: "2"}}
	wantOptions := []string{voiceDeviceDefaultLabel, "内置麦克风", "2"}
	if got := VoiceDeviceOptions(devices); !zzCoverEqualStrings(got, wantOptions) {
		t.Fatalf("device options = %v", got)
	}
	if got := VoiceDeviceOptions(nil); len(got) != 1 || got[0] != voiceDeviceDefaultLabel {
		t.Fatalf("empty device options = %v", got)
	}
	cases := []struct {
		label string
		want  string
	}{
		{voiceDeviceDefaultLabel, ""},
		{"内置麦克风", "1"},
		{"2", "2"},
		{"不存在", ""},
	}
	for _, c := range cases {
		if got := VoiceDeviceOfLabel(c.label, devices); got != c.want {
			t.Errorf("VoiceDeviceOfLabel(%q) = %q, want %q", c.label, got, c.want)
		}
	}

	labels := VoiceLocaleOptions()
	if len(labels) != len(voiceLocales) {
		t.Fatalf("locale options = %v", labels)
	}
	for i, label := range labels {
		if got := VoiceLocaleOfLabel(label); got != voiceLocales[i] {
			t.Errorf("VoiceLocaleOfLabel(%q) = %q, want %q", label, got, voiceLocales[i])
		}
	}
	if got := VoiceLocaleOfLabel("不存在的语言"); got != "" {
		t.Fatalf("unknown label = %q", got)
	}

	a := zzCoverApp(t)
	a.VoiceLocale = "zh-CN"
	a.VoiceDevices = devices
	a.VoiceDevice = "2"
	a.SyncVoicePicks()
	if a.VoiceLocalePick != "zh-CN" || a.VoiceDevicePick != "2" {
		t.Fatalf("picks = %q/%q", a.VoiceLocalePick, a.VoiceDevicePick)
	}
	a.VoiceDevice = "1"
	a.SyncVoicePicks()
	if a.VoiceDevicePick != "内置麦克风" {
		t.Fatalf("named device pick = %q", a.VoiceDevicePick)
	}
	a.VoiceDevice = "gone"
	a.SyncVoicePicks()
	if a.VoiceDevicePick != voiceDeviceDefaultLabel {
		t.Fatalf("missing device pick = %q", a.VoiceDevicePick)
	}
	// 已经对齐时再同步不改变任何东西。
	a.SyncVoicePicks()
	if a.VoiceLocalePick != "zh-CN" || a.VoiceDevicePick != voiceDeviceDefaultLabel {
		t.Fatalf("picks changed on re-sync: %q/%q", a.VoiceLocalePick, a.VoiceDevicePick)
	}
}

// TestVoiceStatusLine 检查设置页那一行状态文案覆盖全部分支。
func TestVoiceStatusLine(t *testing.T) {
	a := zzCoverApp(t)
	a.Voice = nil
	if got := a.VoiceStatusLine(); !strings.Contains(got, "没有内置的语音识别") {
		t.Fatalf("no engine line = %q", got)
	}

	a.Voice = &zzCoverVoice{}
	a.VoiceStatus = asr.Status{Message: "系统给了提示"}
	if got := a.VoiceStatusLine(); got != "系统给了提示" {
		t.Fatalf("message line = %q", got)
	}
	a.VoiceStatus = asr.Status{}
	if got := a.VoiceStatusLine(); !strings.Contains(got, "还没有查询") {
		t.Fatalf("empty locale line = %q", got)
	}
	a.VoiceStatus = asr.Status{Locale: "zh-CN", Ready: true}
	if got := a.VoiceStatusLine(); !strings.Contains(got, "zh-CN") || !strings.Contains(got, "已就绪") {
		t.Fatalf("ready line = %q", got)
	}
	a.VoiceStatus = asr.Status{Locale: "zh-CN", Ready: false}
	if got := a.VoiceStatusLine(); !strings.Contains(got, "不可用") {
		t.Fatalf("unready line = %q", got)
	}
}

// TestVoiceElapsedAndNote 检查计时只在实际录音时累计，提示可以收起。
func TestVoiceElapsedAndNote(t *testing.T) {
	a := zzCoverApp(t)
	a.voiceNote = "提示"
	if got := a.VoiceNote(); got != "提示" {
		t.Fatalf("note = %q", got)
	}
	a.DismissVoiceNote()
	if got := a.VoiceNote(); got != "" {
		t.Fatalf("note after dismiss = %q", got)
	}

	a.voicePhase = VoiceRecording
	a.Now = a.Now.Add(time.Hour)
	a.voiceStartedAt = a.Now
	a.Now = a.Now.Add(1500 * time.Millisecond)
	if got := a.VoiceElapsed(); got != 1500*time.Millisecond {
		t.Fatalf("elapsed = %v", got)
	}
	a.voicePhase = VoiceIdle
	if got := a.VoiceElapsed(); got != 0 {
		t.Fatalf("idle elapsed = %v", got)
	}
	a.voicePhase = VoiceRecording
	a.voiceStartedAt = time.Time{}
	if got := a.VoiceElapsed(); got != 0 {
		t.Fatalf("zero-start elapsed = %v", got)
	}
}

// TestVoicePhaseWithSherpa 检查选了外挂引擎但系统识别为空时相位仍
// 由内部状态决定，而不是报告不可用。
func TestVoicePhaseWithSherpa(t *testing.T) {
	a := zzCoverApp(t)
	a.Voice = nil
	a.VoiceEngine = EngineSherpa
	a.voicePhase = VoiceTranscribing
	if got := a.VoicePhase(); got != VoiceTranscribing {
		t.Fatalf("phase = %v", got)
	}
}

// TestVoicePressPhases 检查按住/松开的各条边沿：重复按下、录音中
// 按下、未按下时松开、锁定后松开、短点锁定与长按停止。
func TestVoicePressPhases(t *testing.T) {
	a := zzCoverApp(t)
	f := &zzCoverVoice{}
	a.Voice = f
	a.VoiceEngine = EngineApple

	// 已经按住时再按下没有边沿。
	a.voiceDown = true
	a.VoicePress(true)
	if !a.voiceDown {
		t.Fatal("repeated press cleared the down flag")
	}

	// 录音中按下只记录按下时间，不重新开始。
	a.voicePhase = VoiceRecording
	a.voiceDown = false
	a.Now = a.Now.Add(time.Second)
	a.VoicePress(true)
	if !a.voiceDown || a.voicePhase != VoiceRecording {
		t.Fatalf("press while recording: down=%v phase=%v", a.voiceDown, a.voicePhase)
	}

	// 没按住时松开不做事。
	a.voiceDown = false
	a.VoicePress(false)
	if a.voicePhase != VoiceRecording {
		t.Fatalf("release without press changed phase to %v", a.voicePhase)
	}

	// 锁定录音时松开只清按住标记，不停止。
	a.voiceDown = true
	a.voiceLocked = true
	a.VoicePress(false)
	if !a.voiceLocked || a.voicePhase != VoiceRecording {
		t.Fatalf("locked release: locked=%v phase=%v", a.voiceLocked, a.voicePhase)
	}

	// 短点松开锁定录音。
	a.voiceLocked = false
	a.voiceDown = true
	a.voicePressAt = a.Now
	a.Now = a.Now.Add(80 * time.Millisecond)
	a.VoicePress(false)
	if !a.voiceLocked || a.voicePhase != VoiceRecording {
		t.Fatalf("short tap: locked=%v phase=%v", a.voiceLocked, a.voicePhase)
	}

	// 按住超过阈值松开立即停止并转写。
	a.voiceLocked = false
	a.voiceDown = true
	a.voicePressAt = a.Now
	a.Now = a.Now.Add(500 * time.Millisecond)
	a.VoicePress(false)
	if a.voicePhase != VoiceTranscribing {
		t.Fatalf("long hold phase = %v", a.voicePhase)
	}
	if f.stopped != 1 {
		t.Fatalf("engine stop calls = %d, want 1", f.stopped)
	}

	// 松开时已经空闲：没有可停的录音。
	a.voicePhase = VoiceIdle
	a.voiceDown = true
	a.voicePressAt = a.Now
	a.Now = a.Now.Add(500 * time.Millisecond)
	a.VoicePress(false)
	if a.voicePhase != VoiceIdle || a.voiceDown {
		t.Fatalf("release while idle: phase=%v down=%v", a.voicePhase, a.voiceDown)
	}
}

// TestStopVoicePhases 检查停止录音覆盖启动中、外挂引擎、系统引擎
// 与空闲四种相位。
func TestStopVoicePhases(t *testing.T) {
	a := zzCoverApp(t)

	canceled := false
	a.voicePhase = VoiceStarting
	a.voiceLocked = true
	a.voiceDown = true
	a.voiceCancel = func() { canceled = true }
	a.stopVoice()
	if a.voicePhase != VoiceIdle || a.voiceCancel != nil || !canceled {
		t.Fatalf("stop starting: phase=%v cancel=%v canceled=%v", a.voicePhase, a.voiceCancel, canceled)
	}
	if a.voiceLocked || a.voiceDown {
		t.Fatalf("stop starting left flags: locked=%v down=%v", a.voiceLocked, a.voiceDown)
	}

	a.voicePhase = VoiceRecording
	a.VoiceEngine = EngineSherpa
	stop := make(chan struct{})
	a.voiceStop = stop
	a.voiceLocked = true
	a.stopVoice()
	if a.voicePhase != VoiceTranscribing || a.voiceStop != nil {
		t.Fatalf("stop sherpa: phase=%v stop=%v", a.voicePhase, a.voiceStop)
	}
	select {
	case <-stop:
	default:
		t.Fatal("sherpa stop channel was not closed")
	}

	a.voicePhase = VoiceRecording
	a.VoiceEngine = EngineApple
	f := &zzCoverVoice{}
	a.Voice = f
	a.voiceLocked = true
	a.stopVoice()
	if a.voicePhase != VoiceTranscribing || f.stopped != 1 {
		t.Fatalf("stop apple: phase=%v stops=%d", a.voicePhase, f.stopped)
	}

	// 系统引擎为空时不调用 Stop，但仍进入转写。
	a.voicePhase = VoiceRecording
	a.Voice = nil
	a.stopVoice()
	if a.voicePhase != VoiceTranscribing {
		t.Fatalf("stop without engine phase = %v", a.voicePhase)
	}

	// Stop 报错只记日志，相位照常前进。
	a.voicePhase = VoiceRecording
	a.Voice = &zzCoverVoice{stopErr: errors.New("停止失败")}
	a.stopVoice()
	if a.voicePhase != VoiceTranscribing {
		t.Fatalf("stop failure phase = %v", a.voicePhase)
	}

	a.voicePhase = VoiceIdle
	a.voiceLocked = true
	a.stopVoice()
	if a.voicePhase != VoiceIdle || a.voiceLocked {
		t.Fatalf("stop idle: phase=%v locked=%v", a.voicePhase, a.voiceLocked)
	}
}

// TestFinishVoiceOutcomes 检查系统识别收尾的每个错误文案、取消静默、
// 空结果与成功插入。
func TestFinishVoiceOutcomes(t *testing.T) {
	cases := []struct {
		name     string
		err      error
		wantNote string
		quiet    bool
	}{
		{"not standalone", asr.ErrNotStandalone, "独立的应用", false},
		{"no speech", asr.ErrNoSpeech, "没有听清", false},
		{"permission", asr.ErrPermission, "权限被拒绝", false},
		{"no device", asr.ErrNoDevice, "麦克风", false},
		{"locale", asr.ErrLocale, "语音包", false},
		{"cancelled", context.Canceled, "", true},
		{"other", errors.New("引擎崩了"), "语音识别失败：引擎崩了", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			a := zzCoverApp(t)
			a.voicePhase = VoiceRecording
			a.voiceStartedAt = a.Now.Add(-time.Second)
			cancelCalled := false
			a.voiceCancel = func() { cancelCalled = true }
			a.finishVoice(a.voiceSeq, asr.Result{}, c.err)
			if a.voicePhase != VoiceIdle {
				t.Fatalf("phase = %v", a.voicePhase)
			}
			if a.voiceCancel != nil || cancelCalled {
				t.Fatal("voiceCancel not cleared")
			}
			if c.quiet {
				if a.VoiceNote() != "" {
					t.Fatalf("note = %q after cancel", a.VoiceNote())
				}
				return
			}
			if !strings.Contains(a.VoiceNote(), c.wantNote) {
				t.Fatalf("note = %q, want %q", a.VoiceNote(), c.wantNote)
			}
		})
	}

	t.Run("empty text", func(t *testing.T) {
		a := zzCoverApp(t)
		a.voicePhase = VoiceTranscribing
		a.finishVoice(a.voiceSeq, asr.Result{Text: "   "}, nil)
		if got := a.VoiceNote(); !strings.Contains(got, "没有听清") {
			t.Fatalf("note = %q", got)
		}
		if got := a.Doc.Text().PlainText(); got != "" {
			t.Fatalf("doc = %q", got)
		}
	})

	t.Run("success", func(t *testing.T) {
		a := zzCoverApp(t)
		a.voicePhase = VoiceTranscribing
		a.voiceStartedAt = a.Now.Add(-2 * time.Second)
		a.finishVoice(a.voiceSeq, asr.Result{Text: "  你好世界  ", Engine: asr.EngineApple}, nil)
		if got := a.Doc.Text().PlainText(); got != "你好世界" {
			t.Fatalf("doc = %q", got)
		}
		if !a.FocusComposer {
			t.Fatal("composer was not focused")
		}
		if a.VoiceNote() != "" {
			t.Fatalf("note = %q", a.VoiceNote())
		}
	})
}

// TestFinishSherpaOutcomes 检查外挂引擎收尾的错误文案、取消静默、
// 空结果与成功插入。
func TestFinishSherpaOutcomes(t *testing.T) {
	cases := []struct {
		name     string
		err      error
		wantNote string
		quiet    bool
	}{
		{"too short", recorder.ErrTooShort, "录音太短", false},
		{"no ffmpeg", recorder.ErrNoFFmpeg, recorder.ErrNoFFmpeg.Error(), false},
		{"not installed", sherpa.ErrNotInstalled, "下载", false},
		{"no speech", sherpa.ErrNoSpeech, "没有听清", false},
		{"cancelled", context.Canceled, "", true},
		{"other", errors.New("子进程退出"), "语音识别失败：子进程退出", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			a := zzCoverApp(t)
			a.voicePhase = VoiceTranscribing
			stop := make(chan struct{})
			a.voiceStop = stop
			a.voiceCancel = func() { t.Error("finish must not call cancel") }
			a.voiceStartedAt = a.Now.Add(-time.Second)
			a.finishSherpa(a.voiceSeq, "", time.Second, c.err)
			if a.voicePhase != VoiceIdle {
				t.Fatalf("phase = %v", a.voicePhase)
			}
			if a.voiceStop != nil || a.voiceCancel != nil || !a.voiceStartedAt.IsZero() {
				t.Fatal("finish did not clear recording fields")
			}
			if c.quiet {
				if a.VoiceNote() != "" {
					t.Fatalf("note = %q after cancel", a.VoiceNote())
				}
				return
			}
			if !strings.Contains(a.VoiceNote(), c.wantNote) {
				t.Fatalf("note = %q, want %q", a.VoiceNote(), c.wantNote)
			}
		})
	}

	t.Run("empty text", func(t *testing.T) {
		a := zzCoverApp(t)
		a.finishSherpa(a.voiceSeq, "  ", time.Second, nil)
		if got := a.VoiceNote(); !strings.Contains(got, "没有听清") {
			t.Fatalf("note = %q", got)
		}
	})

	t.Run("success", func(t *testing.T) {
		a := zzCoverApp(t)
		a.finishSherpa(a.voiceSeq, "  你好  ", time.Second, nil)
		if got := a.Doc.Text().PlainText(); got != "你好" {
			t.Fatalf("doc = %q", got)
		}
		if !a.FocusComposer {
			t.Fatal("composer was not focused")
		}
	})

	t.Run("stale sequence", func(t *testing.T) {
		a := zzCoverApp(t)
		a.voiceSeq = 3
		a.voicePhase = VoiceTranscribing
		a.finishSherpa(2, "迟到", time.Second, nil)
		if a.voicePhase != VoiceTranscribing {
			t.Fatalf("stale result changed phase to %v", a.voicePhase)
		}
		if got := a.Doc.Text().PlainText(); got != "" {
			t.Fatalf("stale result inserted %q", got)
		}
	})
}

// TestDiscardVoiceInvalidatesSequence 检查放弃录音会取消在途请求、
// 关闭停止信号并让旧序号的结果作废。
func TestDiscardVoiceInvalidatesSequence(t *testing.T) {
	a := zzCoverApp(t)
	stop := make(chan struct{})
	canceled := false
	a.voiceStop = stop
	a.voiceCancel = func() { canceled = true }
	a.voicePhase = VoiceRecording
	a.voiceLocked = true
	a.voiceDown = true
	a.voiceStartedAt = a.Now
	a.voiceNote = "旧提示"
	seq := a.voiceSeq

	a.discardVoice()
	if a.voicePhase != VoiceIdle || a.voiceLocked || a.voiceDown {
		t.Fatalf("phase=%v locked=%v down=%v", a.voicePhase, a.voiceLocked, a.voiceDown)
	}
	if !a.voiceStartedAt.IsZero() || a.VoiceNote() != "" {
		t.Fatalf("started=%v note=%q", a.voiceStartedAt, a.VoiceNote())
	}
	if a.voiceStop != nil || a.voiceCancel != nil || !canceled {
		t.Fatalf("stop=%v cancel=%v canceled=%v", a.voiceStop, a.voiceCancel, canceled)
	}
	select {
	case <-stop:
	default:
		t.Fatal("stop channel not closed")
	}
	if a.voiceSeq != seq+1 {
		t.Fatalf("sequence = %d, want %d", a.voiceSeq, seq+1)
	}

	// 旧序号的结果回来时不再插入。
	a.finishVoice(seq, asr.Result{Text: "迟到"}, nil)
	if got := a.Doc.Text().PlainText(); got != "" {
		t.Fatalf("stale result inserted %q", got)
	}

	// 没有录音时放弃是空操作，但序号继续前进。
	next := a.voiceSeq
	a.discardVoice()
	if a.voiceSeq != next+1 {
		t.Fatalf("sequence after idle discard = %d", a.voiceSeq)
	}
}

// TestStartVoiceGuards 检查已经开始、外挂引擎未安装与没有系统引擎
// 时开始录音的守卫分支。
func TestStartVoiceGuards(t *testing.T) {
	a := zzCoverApp(t)
	a.VoiceEngine = EngineApple
	a.Voice = &zzCoverVoice{}
	a.voicePhase = VoiceRecording

	a.startVoice()
	if a.voicePhase != VoiceRecording {
		t.Fatalf("start while recording changed phase to %v", a.voicePhase)
	}

	a.voicePhase = VoiceIdle
	a.VoiceEngine = EngineSherpa // HOME 临时目录里没有引擎
	a.startVoice()
	if a.voicePhase != VoiceIdle {
		t.Fatalf("uninstalled sherpa changed phase to %v", a.voicePhase)
	}
	if got := a.VoiceNote(); !strings.Contains(got, "还没下载完") {
		t.Fatalf("note = %q", got)
	}

	a.VoiceEngine = EngineApple
	a.Voice = nil
	a.voiceNote = ""
	a.startVoice()
	if a.voicePhase != VoiceIdle {
		t.Fatalf("start without engine changed phase to %v", a.voicePhase)
	}
}

// TestToggleVoiceNonIdle 检查转写中再点麦克风不改变任何状态。
func TestToggleVoiceNonIdle(t *testing.T) {
	a := zzCoverApp(t)
	a.Voice = &zzCoverVoice{}
	a.voicePhase = VoiceTranscribing
	a.ToggleVoice()
	if a.voicePhase != VoiceTranscribing {
		t.Fatalf("toggle during transcription changed phase to %v", a.voicePhase)
	}
}

// TestSherpaDevice 检查设备换算：空设备直接空、对不上的 ID 回退
// 系统默认。
func TestSherpaDevice(t *testing.T) {
	a := zzCoverApp(t)
	if got := a.sherpaDevice(); got != "" {
		t.Fatalf("empty device = %q", got)
	}
	if runtime.GOOS != "darwin" {
		a.VoiceDevice = "device-name"
		if got := a.sherpaDevice(); got != "device-name" {
			t.Fatalf("non-darwin device = %q", got)
		}
		return
	}
	a.VoiceDevice = "coreaudio-42"
	a.VoiceDevices = []asr.Device{{ID: "other", Name: "别的麦克风"}}
	if got := a.sherpaDevice(); got != "" {
		t.Fatalf("unknown device id = %q, want fallback", got)
	}
	a.VoiceDevices = []asr.Device{{ID: "coreaudio-42", Name: ""}}
	if got := a.sherpaDevice(); got != "" {
		t.Fatalf("nameless device = %q, want fallback", got)
	}
}

// TestSherpaLanguage 检查语言标记到 SenseVoice 语言的换算。
func TestSherpaLanguage(t *testing.T) {
	cases := []struct {
		locale string
		want   string
	}{
		{"", "auto"},
		{"zh-CN", "zh"},
		{"ZH-Hant", "zh"},
		{"en-US", "en"},
		{"ja-JP", "ja"},
		{"ko-KR", "ko"},
		{"yue", "yue"},
		{"x-HK", "yue"},
		{"fr-FR", "auto"},
	}
	for _, c := range cases {
		a := zzCoverApp(t)
		a.VoiceLocale = c.locale
		if got := a.sherpaLanguage(); got != c.want {
			t.Errorf("sherpaLanguage(%q) = %q, want %q", c.locale, got, c.want)
		}
	}
}

// TestInsertAtCaretClamps 检查光标超出文档长度时按末尾插入，空文档
// 与空文本是空操作。
func TestInsertAtCaretClamps(t *testing.T) {
	a := zzCoverApp(t)
	a.Doc = richtext.NewDocument(richtext.NewText(""))
	a.Doc.SetText(richtext.NewText("ab"))
	a.Doc.SetSelection(5, 6)
	a.insertAtCaret("结尾")
	if got := a.Doc.Text().PlainText(); got != "ab 结尾" {
		t.Fatalf("doc = %q", got)
	}
	if start, end := a.Doc.Selection(); start != 5 || end != 5 {
		t.Fatalf("selection = %d/%d, want the caret after the insert", start, end)
	}

	a.Doc = nil
	a.insertAtCaret("忽略")
	a.Doc = richtext.NewDocument(richtext.NewText(""))
	a.insertAtCaret("")
}

// zzCoverEqualStrings 比较两个字符串切片。
func zzCoverEqualStrings(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}
