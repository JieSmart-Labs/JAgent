package plugins

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

//go:embed all:builtin
var builtinPluginsFS embed.FS

// BuiltinDirName 是应用内置插件释放到本地时的目录名，位于 ~/.jagent 下。
const BuiltinDirName = "builtin-plugins"

const builtinStampFile = ".builtin-stamp"

// EnsureBuiltinPlugins 把随二进制内嵌的官方内置插件（如 plugin-creator）同步
// 释放到 <baseDir>/builtin-plugins 目录并返回该目录路径。
//
// 每次调用先比对内嵌资源的整体 SHA-256 戳记：一致时直接返回，不重复写盘；
// 应用升级或文件缺失时先在临时目录解出再原子替换，避免释放一半留下残缺目录。
func EnsureBuiltinPlugins(baseDir string) (string, error) {
	baseDir = filepath.Clean(strings.TrimSpace(baseDir))
	if baseDir == "" {
		return "", errors.New("内置插件基准目录为空")
	}
	target := filepath.Join(baseDir, BuiltinDirName)
	stamp, files, err := builtinDigest()
	if err != nil {
		return "", err
	}
	if builtinDirIntact(target, stamp, files) {
		return target, nil
	}

	if err := os.MkdirAll(baseDir, 0o755); err != nil {
		return "", fmt.Errorf("创建内置插件父目录失败：%w", err)
	}
	stage, err := os.MkdirTemp(baseDir, ".builtin-stage-*")
	if err != nil {
		return "", fmt.Errorf("创建内置插件临时目录失败：%w", err)
	}
	defer os.RemoveAll(stage)

	for _, rel := range files {
		data, err := fs.ReadFile(builtinPluginsFS, "builtin/"+rel)
		if err != nil {
			return "", fmt.Errorf("读取内嵌插件文件 %s 失败：%w", rel, err)
		}
		dest := filepath.Join(stage, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return "", err
		}
		perm := os.FileMode(0o644)
		if strings.HasSuffix(rel, ".js") || strings.HasSuffix(rel, ".sh") {
			perm = 0o755
		}
		if err := os.WriteFile(dest, data, perm); err != nil {
			return "", fmt.Errorf("写入内置插件文件 %s 失败：%w", rel, err)
		}
	}
	if err := os.WriteFile(filepath.Join(stage, builtinStampFile), []byte(stamp+"\n"), 0o644); err != nil {
		return "", err
	}

	var backup string
	if _, err := os.Stat(target); err == nil {
		backup = filepath.Join(baseDir, fmt.Sprintf(".builtin-old-%d", os.Getpid()))
		_ = os.RemoveAll(backup)
		if err := os.Rename(target, backup); err != nil {
			return "", fmt.Errorf("备份旧内置插件目录失败：%w", err)
		}
	}
	if err := os.Rename(stage, target); err != nil {
		if backup != "" {
			_ = os.Rename(backup, target)
		}
		return "", fmt.Errorf("替换内置插件目录失败：%w", err)
	}
	if backup != "" {
		_ = os.RemoveAll(backup)
	}
	return target, nil
}

// builtinDigest 返回内嵌插件目录全部文件的排序相对路径与内容摘要。
func builtinDigest() (string, []string, error) {
	var files []string
	err := fs.WalkDir(builtinPluginsFS, "builtin", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel := strings.TrimPrefix(p, "builtin/")
		if rel == "" || strings.HasSuffix(rel, ".DS_Store") {
			return nil
		}
		files = append(files, rel)
		return nil
	})
	if err != nil {
		return "", nil, fmt.Errorf("遍历内嵌插件失败：%w", err)
	}
	sort.Strings(files)
	h := sha256.New()
	for _, rel := range files {
		data, err := fs.ReadFile(builtinPluginsFS, "builtin/"+rel)
		if err != nil {
			return "", nil, err
		}
		h.Write([]byte(rel))
		h.Write([]byte{0})
		h.Write(data)
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil)), files, nil
}

// builtinDirIntact 校验已释放的内置插件目录与当前二进制内嵌内容完全一致：
// 不仅核对 .builtin-stamp，还遍历磁盘文件重新计算 SHA-256，防止本地删改、
// 损坏或夹带多余文件/符号链接后仍被跳过释放。
func builtinDirIntact(target, wantStamp string, wantFiles []string) bool {
	cur, err := os.ReadFile(filepath.Join(target, builtinStampFile))
	if err != nil || strings.TrimSpace(string(cur)) != wantStamp {
		return false
	}
	var diskFiles []string
	walkErr := filepath.WalkDir(target, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p == target {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return errors.New("unexpected symlink in builtin plugins")
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(target, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if rel == builtinStampFile || strings.HasSuffix(rel, ".DS_Store") {
			return nil
		}
		diskFiles = append(diskFiles, rel)
		return nil
	})
	if walkErr != nil {
		return false
	}
	sort.Strings(diskFiles)
	if len(diskFiles) != len(wantFiles) {
		return false
	}
	h := sha256.New()
	for i, rel := range diskFiles {
		if rel != wantFiles[i] {
			return false
		}
		data, err := os.ReadFile(filepath.Join(target, filepath.FromSlash(rel)))
		if err != nil {
			return false
		}
		h.Write([]byte(rel))
		h.Write([]byte{0})
		h.Write(data)
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil)) == wantStamp
}
