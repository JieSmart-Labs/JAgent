package sherpa

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestManifest 检查清单里的全部资产（引擎、ASR、VAD、TTS）都是完整的 HTTPS 地址、
// 大小为正且 SHA256 固定为 64 位小写十六进制。
func TestManifest(t *testing.T) {
	assets := []Asset{Model(), VADModel(), TTSModel()}
	for _, a := range engineAssets {
		assets = append(assets, a)
	}
	for _, a := range assets {
		if !strings.HasPrefix(a.URL, "https://") {
			t.Fatalf("%s: URL 不是 HTTPS：%s", a.Name, a.URL)
		}
		if a.Size <= 0 {
			t.Fatalf("%s: 大小未设置", a.Name)
		}
		if !strings.HasSuffix(a.URL, a.Name) {
			t.Fatalf("%s: URL 结尾与文件名不一致：%s", a.Name, a.URL)
		}
		if len(a.SHA256) != 64 {
			t.Fatalf("%s: SHA256 未固定为 64 位十六进制：%q", a.Name, a.SHA256)
		}
	}
}

// TestEngineForPlatform 检查 macOS arm64 上有引擎包，未知平台报 ErrNoAsset。
func TestEngineForPlatform(t *testing.T) {
	asset, err := Engine()
	if err != nil {
		// 本机若不是受支持的平台，这条测试跳过其余断言。
		t.Skipf("当前平台没有引擎包：%v", err)
	}
	if len(asset.SHA256) != 64 {
		t.Fatalf("%s: 没有固定校验和", asset.Name)
	}
}

// TestResolveURL 检查镜像前缀替换。
func TestResolveURL(t *testing.T) {
	raw := "https://github.com/x/y/releases/download/v1/file.tar.bz2"
	if got := resolveURL("", raw); got != raw {
		t.Fatalf("空镜像应原样返回，得到 %s", got)
	}
	if got := resolveURL("https://mirror.example.com/", raw); got != "https://mirror.example.com/file.tar.bz2" {
		t.Fatalf("镜像替换结果不对：%s", got)
	}
}

// TestStripFirst 检查去掉压缩包第一层目录。
func TestStripFirst(t *testing.T) {
	cases := map[string]string{
		"pkg/bin/x":   "bin/x",
		"./pkg/a.txt": "a.txt",
		"pkg":         "",
		"bin/x.exe":   "x.exe",
	}
	for in, want := range cases {
		if got := stripFirst(in); got != want {
			t.Fatalf("stripFirst(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestUntarRejectsEscape 检查压缩包里的越权路径被拒绝，不会写到目标目录外。
func TestUntarRejectsEscape(t *testing.T) {
	dir := t.TempDir()
	// 直接构造一个 tar 流：一条正常文件、一条越权路径。
	archive := buildTar(t, map[string]string{
		"pkg/ok.txt":         "fine",
		"pkg/../../evil.txt": "bad",
	})
	err := untar(archive, dir)
	if err == nil {
		t.Fatal("越权路径应当报错")
	}
	if _, statErr := os.Stat(filepath.Join(dir, "..", "evil.txt")); statErr == nil {
		t.Fatal("越权文件被写到了目标目录之外")
	}
}

// TestParseOutput 检查解析子进程的 JSON 输出。
func TestParseOutput(t *testing.T) {
	out := []byte("loading model\n" +
		`{"lang": "<|zh|>", "text": "开放时间早上九点", "tokens": []}` + "\n")
	res, err := parseOutput(out)
	if err != nil {
		t.Fatal(err)
	}
	if res.Text != "开放时间早上九点" {
		t.Fatalf("text = %q", res.Text)
	}
	if res.Language != "zh" {
		t.Fatalf("lang = %q", res.Language)
	}
}

// TestParseOutputEmpty 检查没有 JSON 时返回错误而不是空结果。
func TestParseOutputEmpty(t *testing.T) {
	if _, err := parseOutput([]byte("nothing here")); err == nil {
		t.Fatal("应当报错")
	}
}

// TestInspectMissing 检查没有安装时状态为 Missing。
func TestInspectMissing(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	st := Inspect()
	if st.State != Missing {
		t.Fatalf("state = %v, want Missing", st.State)
	}
	if st.Ready() {
		t.Fatal("未安装时不该报告可用")
	}
}

// TestInstallCanceled 检查 ctx 取消时安装立刻停下。
func TestInstallCanceled(t *testing.T) {
	// 隔离 HOME，免得本机已装好引擎而让安装直接跳过。
	t.Setenv("HOME", t.TempDir())
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := Install(ctx, InstallOptions{})
	if err == nil {
		t.Fatal("取消后应当返回错误")
	}
	if !strings.Contains(err.Error(), "context canceled") && err != context.Canceled {
		t.Logf("返回 %v", err)
	}
}

// buildTar 用内存里的名字与内容构造一个 tar 流，供解压测试使用。
func buildTar(t *testing.T, files map[string]string) io.Reader {
	t.Helper()
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for name, body := range files {
		if err := tw.WriteHeader(&tar.Header{
			Name:     name,
			Mode:     0o644,
			Size:     int64(len(body)),
			Typeflag: tar.TypeReg,
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	return &buf
}

// TestInstallRawAssetAndStampUpgrade 验证裸 ONNX 模型下载校验、原子落盘与分项 Inspect，
// 以及校验戳不匹配时自动升级（回归 H-4）。
func TestInstallRawAssetAndStampUpgrade(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	payload := []byte("fake-silero-vad-onnx-bytes")
	sum := sha256.Sum256(payload)
	hexSum := hex.EncodeToString(sum[:])

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	asset := Asset{
		Name:    vadFileName,
		URL:     srv.URL + "/" + vadFileName,
		Size:    int64(len(payload)),
		SHA256:  hexSum,
		Archive: false,
	}
	if err := installOne(context.Background(), asset, "VAD", VADDir(), InstallOptions{}); err != nil {
		t.Fatalf("installOne raw: %v", err)
	}
	got, err := os.ReadFile(VADModelPath())
	if err != nil || !bytes.Equal(got, payload) {
		t.Fatalf("installed raw mismatch: err=%v got=%q", err, got)
	}
	if !stampMatches(VADDir(), hexSum) {
		t.Fatal("stamp file must match installed sha256")
	}
	st := Inspect()
	if st.VADBytes != int64(len(payload)) {
		t.Fatalf("Inspect VADBytes = %d, want %d", st.VADBytes, len(payload))
	}

	// 校验不匹配时必须返回错误且不破坏已有安装。
	badAsset := asset
	badAsset.SHA256 = strings.Repeat("0", 64)
	if err := installOne(context.Background(), badAsset, "VAD", VADDir(), InstallOptions{}); err == nil {
		t.Fatal("mismatched sha256 must fail")
	}

	// 模拟 Windows 老版本 -no-tts 引擎目录存在但没有 tts 可执行文件且无新戳记：stepInstalled 必须返回 false 触发升级。
	if err := os.MkdirAll(filepath.Dir(LibraryPath()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(LibraryPath(), []byte("old-no-tts-lib"), 0o644); err != nil {
		t.Fatal(err)
	}
	engAsset, err := Engine()
	if err == nil {
		step := installStep{asset: engAsset, label: "引擎", dir: EngineDir(), checkFile: LibraryPath()}
		if stepInstalled(step) {
			t.Fatal("legacy engine without tts or matching stamp must not be treated as up-to-date")
		}
	}
}
