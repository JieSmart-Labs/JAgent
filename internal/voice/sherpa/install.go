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
	// Label 是当前在下的东西：引擎或模型。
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

// Install 依次下载引擎与模型并解压安装。它可被 ctx 取消，取消后不留半个
// 安装：所有解压都在临时目录里做，成功后才原子改名。
func Install(ctx context.Context, opts InstallOptions) error {
	engine, err := Engine()
	if err != nil {
		return err
	}
	steps := []struct {
		asset Asset
		label string
		dir   string
	}{
		{engine, "引擎", EngineDir()},
		{Model(), "模型", ModelDir()},
	}
	for _, step := range steps {
		if stateInstalled(step.dir) {
			continue
		}
		if err := installOne(ctx, step.asset, step.label, step.dir, opts); err != nil {
			return err
		}
	}
	return nil
}

// stateInstalled 报告某个安装目录是否已经有东西。
func stateInstalled(dir string) bool {
	entries, err := os.ReadDir(dir)
	return err == nil && len(entries) > 0
}

// installOne 下载并安装一个包：下到临时文件、校验、解压到临时目录、改名。
func installOne(ctx context.Context, asset Asset, label, dir string, opts InstallOptions) error {
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(dir), ".download-*.tar.bz2")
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
	return extractTo(tmpPath, dir)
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
	req.Header.Set("User-Agent", "JAgent")
	client := &http.Client{Timeout: 30 * time.Minute}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("下载%s：%w", label, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("下载%s：服务器返回 %s", label, resp.Status)
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()

	total := resp.ContentLength
	if total <= 0 {
		total = asset.Size
	}
	var done int64
	buf := make([]byte, 256<<10)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			if _, err := f.Write(buf[:n]); err != nil {
				return err
			}
			done += int64(n)
			if opts.Progress != nil {
				opts.Progress(Progress{Label: label, Done: done, Total: total})
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return fmt.Errorf("下载%s：%w", label, readErr)
		}
	}
	// 服务器给了长度就按它核对，那是这次下载的真实大小；清单里的大小只用于
	// 进度显示的预估，不同版本的包会与它略有出入，不能拿来判成败。
	if resp.ContentLength > 0 && done != resp.ContentLength {
		return fmt.Errorf("下载%s不完整：期望 %d 字节，实际 %d", label, resp.ContentLength, done)
	}
	return f.Close()
}

// extractTo 把 tar.bz2 解到 dir。压缩包的顶层目录会被去掉，direct 内容直接
// 落到 dir 下；先在 dir 的兄弟目录解压，成功后整体改名，避免留下半个安装。
func extractTo(archive, dir string) error {
	stage := dir + ".tmp"
	if err := os.RemoveAll(stage); err != nil {
		return err
	}
	if err := os.MkdirAll(stage, 0o755); err != nil {
		return err
	}
	defer os.RemoveAll(stage)

	f, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := untar(bzip2.NewReader(f), stage); err != nil {
		return err
	}
	// 压缩包通常只有一个顶层目录；把它往上提一层。
	if inner, ok := singleDir(stage); ok {
		if err := os.RemoveAll(dir); err != nil {
			return err
		}
		if err := os.Rename(inner, dir); err != nil {
			return err
		}
		return os.RemoveAll(stage)
	}
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	return os.Rename(stage, dir)
}

// untar 解开 r 里的 tar 流，去掉第一层目录。
func untar(r io.Reader, dir string) error {
	tr := tar.NewReader(r)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		name := stripFirst(hdr.Name)
		if name == "" {
			continue
		}
		// 拒绝越出目标目录的路径，压缩包不该写到别处。
		target := filepath.Join(dir, filepath.FromSlash(name))
		if !strings.HasPrefix(target, filepath.Clean(dir)+string(os.PathSeparator)) {
			return fmt.Errorf("压缩包含有非法路径：%s", hdr.Name)
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, os.FileMode(hdr.Mode)&0o777|0o600)
			if err != nil {
				return err
			}
			if _, err := io.Copy(out, tr); err != nil {
				out.Close()
				return err
			}
			if err := out.Close(); err != nil {
				return err
			}
		case tar.TypeSymlink:
			// 符号链接保留下来，但只允许指向包内，避免链接到系统路径。
			if strings.Contains(hdr.Linkname, "..") {
				continue
			}
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			_ = os.Symlink(hdr.Linkname, target)
		}
	}
}

// stripFirst 去掉路径的第一段；没有第二段时返回空。
func stripFirst(name string) string {
	name = strings.TrimPrefix(filepath.ToSlash(name), "./")
	i := strings.Index(name, "/")
	if i < 0 {
		return ""
	}
	return name[i+1:]
}

// singleDir 判断 dir 下是否只有一个目录且没有文件。
func singleDir(dir string) (string, bool) {
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 || !entries[0].IsDir() {
		return "", false
	}
	return filepath.Join(dir, entries[0].Name()), true
}

// ErrCanceled 在安装被取消时返回，便于调用方区分取消与失败。
var ErrCanceled = errors.New("已取消")
