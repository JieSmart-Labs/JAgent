package sherpa

import (
	"archive/tar"
	"compress/bzip2"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Progress 是一次下载的进度回调数据。
type Progress struct {
	// Label 是当前在下的组件名：引擎、语音识别模型、人声检测模型或语音合成模型。
	Label string
	// Done 与 Total 是已下载与总字节数；Total 为 0 表示长度未知。
	Done, Total int64
}

// InstallOptions 控制一次安装。
type InstallOptions struct {
	// Mirror 是替换官方地址的前缀，例如自建镜像。为空时直连 GitHub。
	Mirror string
	// Progress 每收到一块数据调用一次，可为 nil。
	Progress func(Progress)
}

type installStep struct {
	asset     Asset
	label     string
	dir       string
	checkFile string
}

// Install 依次下载一次性听写所需的引擎与 SenseVoice 模型并安装。
// 取消或出错时清理暂存目录，不留半个安装。
func Install(ctx context.Context, opts InstallOptions) error {
	engine, err := Engine()
	if err != nil {
		return err
	}
	return installSteps(ctx, []installStep{
		{asset: engine, label: "引擎", dir: EngineDir(), checkFile: LibraryPath()},
		{asset: Model(), label: "识别模型", dir: ModelDir(), checkFile: filepath.Join(ModelDir(), "model.int8.onnx")},
	}, opts)
}

// InstallCallBundle 依次下载本地全双工通话所需的全部组件（引擎、SenseVoice、
// Silero VAD 与 Kokoro-82M 多语 TTS）。已装好且校验标记匹配的组件自动跳过；
// Windows 旧版 -no-tts 引擎因校验标记不匹配会自动原子升级。
func InstallCallBundle(ctx context.Context, opts InstallOptions) error {
	engine, err := Engine()
	if err != nil {
		return err
	}
	return installSteps(ctx, []installStep{
		{asset: engine, label: "引擎", dir: EngineDir(), checkFile: LibraryPath()},
		{asset: Model(), label: "识别模型", dir: ModelDir(), checkFile: filepath.Join(ModelDir(), "model.int8.onnx")},
		{asset: VADModel(), label: "人声检测模型", dir: VADDir(), checkFile: VADModelPath()},
		{asset: TTSModel(), label: "语音合成模型", dir: TTSModelDir(), checkFile: filepath.Join(TTSModelDir(), "model.int8.onnx")},
	}, opts)
}

func installSteps(ctx context.Context, steps []installStep, opts InstallOptions) error {
	for _, step := range steps {
		if stepInstalled(step) {
			continue
		}
		if err := installOne(ctx, step.asset, step.label, step.dir, opts); err != nil {
			return err
		}
	}
	return nil
}

// stepInstalled 报告某个步骤的组件是否已经按当前清单完整安装。
// 对于引擎包，若没有 .manifest-sha256 但已包含 sherpa-onnx-offline-tts（例如 V1 装好
// 的 macOS 完整包），视为已就绪；Windows 旧版 -no-tts 无 tts 可执行文件也不会匹配
// 新 SHA256，从而触发自动升级。
func stepInstalled(step installStep) bool {
	if _, err := os.Stat(step.checkFile); err != nil {
		return false
	}
	if stampMatches(step.dir, step.asset.SHA256) {
		return true
	}
	// 兼容 V1 之前已装好但没有 .manifest-sha256 戳记的完整包。
	if step.dir == EngineDir() {
		return engineHasTTS()
	}
	if step.dir == ModelDir() {
		return true
	}
	return false
}

// installOne 下载并安装一个资产：压缩包先解压到暂存目录再原子改名；裸文件校验后
// 直接原子改名落盘，最后写入 .manifest-sha256 标记。
func installOne(ctx context.Context, asset Asset, label, dir string, opts InstallOptions) error {
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(dir), ".download-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	tmp.Close()
	defer os.Remove(tmpPath)

	if err := download(ctx, asset, label, tmpPath, opts); err != nil {
		return err
	}
	if err := verify(tmpPath, asset.SHA256); err != nil {
		return fmt.Errorf("%s校验失败：%w", label, err)
	}
	if !asset.Archive {
		if err := installRawFile(tmpPath, dir, asset.Name, asset.SHA256); err != nil {
			return err
		}
		return nil
	}
	if err := extractTo(tmpPath, dir, asset.SHA256); err != nil {
		return err
	}
	return nil
}

// installRawFile 把校验通过的裸模型文件原子安装到目标目录并写校验标记。
func installRawFile(src, dir, name, sha string) error {
	parent := filepath.Dir(dir)
	staging, err := os.MkdirTemp(parent, ".stage-*")
	if err != nil {
		return err
	}
	ok := false
	defer func() {
		if !ok {
			os.RemoveAll(staging)
		}
	}()
	target := filepath.Join(staging, name)
	if err := os.Rename(src, target); err != nil {
		// 跨挂载点时退回拷贝。
		if err := copyFile(src, target); err != nil {
			return err
		}
	}
	if err := writeStamp(staging, sha); err != nil {
		return err
	}
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	if err := os.Rename(staging, dir); err != nil {
		return err
	}
	ok = true
	return nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// resolveURL 在配置了镜像时把官方地址换成镜像下的同名文件。
func resolveURL(mirror, raw string) string {
	mirror = strings.TrimSpace(mirror)
	if mirror == "" {
		return raw
	}
	mirror = strings.TrimRight(mirror, "/")
	name := raw[strings.LastIndex(raw, "/")+1:]
	return mirror + "/" + name
}

// download 把资产流式写到 path，边下边报进度。
func download(ctx context.Context, asset Asset, label, path string, opts InstallOptions) error {
	url := resolveURL(opts.Mirror, asset.URL)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	client := &http.Client{Timeout: 30 * time.Minute}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("下载%s失败：%w", label, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("下载%s失败：HTTP %d", label, resp.StatusCode)
	}
	total := resp.ContentLength
	if total <= 0 {
		total = asset.Size
	}

	out, err := os.Create(path)
	if err != nil {
		return err
	}
	defer out.Close()

	buf := make([]byte, 64*1024)
	var done int64
	lastReport := time.Time{}
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := out.Write(buf[:n]); werr != nil {
				return werr
			}
			done += int64(n)
			if opts.Progress != nil && (time.Since(lastReport) >= 120*time.Millisecond || rerr == io.EOF) {
				opts.Progress(Progress{Label: label, Done: done, Total: total})
				lastReport = time.Now()
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return fmt.Errorf("下载%s中断：%w", label, rerr)
		}
	}
	if opts.Progress != nil {
		opts.Progress(Progress{Label: label, Done: done, Total: total})
	}
	return out.Close()
}

// extractTo 把 tar.bz2 解压到暂存目录，写入校验标记，再原子替换 target。
func extractTo(archive, target, sha string) error {
	parent := filepath.Dir(target)
	staging, err := os.MkdirTemp(parent, ".stage-*")
	if err != nil {
		return err
	}
	ok := false
	defer func() {
		if !ok {
			os.RemoveAll(staging)
		}
	}()

	f, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer f.Close()

	if err := untar(bzip2.NewReader(f), staging); err != nil {
		return err
	}
	src := singleDir(staging)
	if err := writeStamp(src, sha); err != nil {
		return err
	}
	if err := os.RemoveAll(target); err != nil {
		return err
	}
	if err := os.Rename(src, target); err != nil {
		return err
	}
	if src != staging {
		os.RemoveAll(staging)
	}
	ok = true
	return nil
}

// untar 解包一个 tar 流，阻止路径逃逸，并保留可执行权限。
func untar(r io.Reader, dst string) error {
	tr := tar.NewReader(r)
	cleanDst := filepath.Clean(dst) + string(filepath.Separator)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return fmt.Errorf("解压失败：%w", err)
		}
		rel := filepath.Clean(hdr.Name)
		if rel == "." || rel == "" {
			continue
		}
		out := filepath.Join(dst, rel)
		if !strings.HasPrefix(out, cleanDst) {
			return fmt.Errorf("压缩包包含非法路径：%s", hdr.Name)
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(out, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
				return err
			}
			mode := os.FileMode(hdr.Mode) & 0o755
			if mode == 0 {
				mode = 0o644
			}
			f, err := os.OpenFile(out, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
			if err != nil {
				return err
			}
			if _, err := io.Copy(f, tr); err != nil {
				f.Close()
				return err
			}
			if err := f.Close(); err != nil {
				return err
			}
		case tar.TypeSymlink:
			if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
				return err
			}
			_ = os.Remove(out)
			if err := os.Symlink(hdr.Linkname, out); err != nil {
				return err
			}
		}
	}
}

// stripFirst 去掉压缩包路径的第一段（顶层目录名），供测试验证路径规范化。
func stripFirst(name string) string {
	clean := filepath.ToSlash(filepath.Clean(name))
	slash := strings.IndexByte(clean, '/')
	if slash < 0 {
		return ""
	}
	return clean[slash+1:]
}

// singleDir 检查解压目录是否只含一个顶层子目录；若是，返回那个子目录。
func singleDir(dir string) string {
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 || !entries[0].IsDir() {
		return dir
	}
	return filepath.Join(dir, entries[0].Name())
}

// ErrCanceled 与 context.Canceled 等价，便于调用方按包判断取消。
var ErrCanceled = errors.New("已取消下载")
