package plugins

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// 插件打包与安装：把插件目录打成以 .jat 结尾的压缩包（标准 ZIP 格式），方便
// 分享到其他安装了 JAgent 的设备并直接导入运行。
//
// 打包规范：
//   - 文件名必须以 .jat 结尾。
//   - 打包时所有文件直接落在归档根目录（plugin.json 在顶层），并保留 POSIX
//     可执行权限位，确保 runtime=exec 的二进制与脚本到另一台机器上可直接运行。
//   - 解包同时兼容「plugin.json 在根目录」与「包里套了一层同名目录」两种布局，
//     但拒绝任何路径穿越、符号链接、超限文件数或超限体积，并先在临时目录校验
//     清单通过后再原子替换目标目录。

// PackageExt 是 JAgent 插件包的固定后缀名。
const PackageExt = ".jat"

const (
	// maxPackageFiles 限制单个 .jat 包允许包含的文件数，防止文件炸弹。
	maxPackageFiles = 2000
	// maxPackageBytes 限制单个 .jat 包解压后的总字节数（100 MiB）。
	maxPackageBytes = 100 << 20
	// maxSingleFileBytes 限制包内单个文件解压后的最大字节数（50 MiB）。
	maxSingleFileBytes = 50 << 20
)

// PackageInfo 描述一次打包或检视 .jat 包得到的结果。
type PackageInfo struct {
	Manifest    Manifest
	State       State
	Diagnostics []Diagnostic
	Files       int
	TotalBytes  int64
}

// InstallResult 描述一次 .jat 安装的结果。
type InstallResult struct {
	Name     string
	Version  string
	Dir      string
	Replaced bool
	Manifest Manifest
}

// IsPackageFile 报告路径是否以 .jat 结尾（忽略大小写）。
func IsPackageFile(p string) bool {
	return strings.EqualFold(filepath.Ext(strings.TrimSpace(p)), PackageExt)
}

// Pack 把 pluginDir 打包成以 .jat 结尾的插件包写到 outPath。打包前会校验
// plugin.json 合法且版本兼容、代码入口文件存在，拒绝把残缺插件打出去。
// 写入采用「临时文件 + 原子改名」，中途失败不会留下半截 .jat。
func Pack(pluginDir, outPath string) (PackageInfo, error) {
	pluginDir = filepath.Clean(strings.TrimSpace(pluginDir))
	outPath = strings.TrimSpace(outPath)
	if pluginDir == "" {
		return PackageInfo{}, errors.New("插件目录为空")
	}
	if !IsPackageFile(outPath) {
		return PackageInfo{}, fmt.Errorf("插件包文件名必须以 %s 结尾", PackageExt)
	}
	st, err := os.Stat(pluginDir)
	if err != nil {
		return PackageInfo{}, fmt.Errorf("读取插件目录失败：%w", err)
	}
	if !st.IsDir() {
		return PackageInfo{}, fmt.Errorf("%s 不是目录", pluginDir)
	}

	manifestData, err := os.ReadFile(filepath.Join(pluginDir, "plugin.json"))
	if err != nil {
		return PackageInfo{}, fmt.Errorf("读取 plugin.json 失败：%w", err)
	}
	manifestName := peekManifestName(manifestData)
	if manifestName == "" {
		manifestName = filepath.Base(pluginDir)
	}
	manifest, state, diags := ParseManifest(manifestName, pluginDir, manifestData)
	if state != StateOK {
		return PackageInfo{Manifest: manifest, State: state, Diagnostics: diags},
			formatManifestError("插件清单校验未通过", state, diags)
	}
	if err := verifyMainExists(pluginDir, manifest); err != nil {
		return PackageInfo{Manifest: manifest, State: state, Diagnostics: diags}, err
	}

	outDir := filepath.Dir(outPath)
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return PackageInfo{}, fmt.Errorf("创建输出目录失败：%w", err)
	}
	tmp, err := os.CreateTemp(outDir, ".jat-pack-*.tmp")
	if err != nil {
		return PackageInfo{}, fmt.Errorf("创建临时打包文件失败：%w", err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	zw := zip.NewWriter(tmp)
	var files int
	var totalBytes int64
	walkErr := filepath.WalkDir(pluginDir, func(cur string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if cur == pluginDir {
			return nil
		}
		base := d.Name()
		if base == ".git" || base == "__MACOSX" {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if base == ".DS_Store" {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			rel, _ := filepath.Rel(pluginDir, cur)
			return fmt.Errorf("插件目录包含符号链接 %q，无法跨设备打包", rel)
		}
		if d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		files++
		if files > maxPackageFiles {
			return fmt.Errorf("插件文件数超过上限（%d）", maxPackageFiles)
		}
		if info.Size() > maxSingleFileBytes {
			return fmt.Errorf("文件 %q 超过单文件大小上限", base)
		}
		totalBytes += info.Size()
		if totalBytes > maxPackageBytes {
			return fmt.Errorf("插件总大小超过上限（%d MiB）", maxPackageBytes>>20)
		}
		rel, err := filepath.Rel(pluginDir, cur)
		if err != nil {
			return err
		}
		fh, err := zip.FileInfoHeader(info)
		if err != nil {
			return err
		}
		fh.Name = filepath.ToSlash(rel)
		fh.Method = zip.Deflate
		fh.SetMode(info.Mode())
		w, err := zw.CreateHeader(fh)
		if err != nil {
			return err
		}
		src, err := os.Open(cur)
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(w, src)
		closeErr := src.Close()
		if copyErr != nil {
			return copyErr
		}
		return closeErr
	})
	if walkErr != nil {
		_ = zw.Close()
		_ = tmp.Close()
		return PackageInfo{}, walkErr
	}
	if err := zw.Close(); err != nil {
		_ = tmp.Close()
		return PackageInfo{}, fmt.Errorf("写入插件包结尾失败：%w", err)
	}
	if err := tmp.Close(); err != nil {
		return PackageInfo{}, fmt.Errorf("关闭插件包失败：%w", err)
	}
	if err := os.Rename(tmpPath, outPath); err != nil {
		return PackageInfo{}, fmt.Errorf("保存插件包失败：%w", err)
	}
	cleanup = false
	return PackageInfo{
		Manifest:    manifest,
		State:       state,
		Diagnostics: diags,
		Files:       files,
		TotalBytes:  totalBytes,
	}, nil
}

// InspectPackage 检视一个 .jat 插件包而不落盘安装：校验归档结构、路径安全与
// plugin.json 内容，返回清单与统计信息。
func InspectPackage(jatPath string) (PackageInfo, error) {
	if !IsPackageFile(jatPath) {
		return PackageInfo{}, fmt.Errorf("只支持 %s 格式的插件包", PackageExt)
	}
	zr, err := zip.OpenReader(jatPath)
	if err != nil {
		return PackageInfo{}, fmt.Errorf("无法打开插件包：%w", err)
	}
	defer zr.Close()

	entries, manifestFile, err := planPackageEntries(zr.File)
	if err != nil {
		return PackageInfo{}, err
	}
	manifestData, err := readZipEntryLimited(manifestFile, 1<<20)
	if err != nil {
		return PackageInfo{}, fmt.Errorf("读取包内 plugin.json 失败：%w", err)
	}
	name := peekManifestName(manifestData)
	// 用虚拟根目录校验相对路径越界；真正安装时会在临时目录再做一遍完整校验。
	manifest, state, diags := ParseManifest(name, filepath.Join(string(filepath.Separator), "plugin-inspect", name), manifestData)
	var total int64
	for _, e := range entries {
		total += int64(e.file.UncompressedSize64)
	}
	return PackageInfo{
		Manifest:    manifest,
		State:       state,
		Diagnostics: diags,
		Files:       len(entries),
		TotalBytes:  total,
	}, nil
}

// InstallPackage 把一个 .jat 插件包校验并安装到 targetRoot/<插件名> 下。
//
// 整个过程先解包到 targetRoot 内的隐藏临时目录，完成清单校验与入口检查后
// 再原子改名到目标位置；如果同名插件已存在，先备份旧目录再替换，替换失败
// 自动回滚旧目录，不会把原有插件弄坏。
func InstallPackage(jatPath, targetRoot string) (InstallResult, error) {
	if !IsPackageFile(jatPath) {
		return InstallResult{}, fmt.Errorf("只支持 %s 格式的插件包", PackageExt)
	}
	targetRoot = filepath.Clean(strings.TrimSpace(targetRoot))
	if targetRoot == "" {
		return InstallResult{}, errors.New("目标插件目录为空")
	}
	zr, err := zip.OpenReader(jatPath)
	if err != nil {
		return InstallResult{}, fmt.Errorf("无法打开插件包：%w", err)
	}
	defer zr.Close()

	entries, _, err := planPackageEntries(zr.File)
	if err != nil {
		return InstallResult{}, err
	}
	if err := os.MkdirAll(targetRoot, 0o755); err != nil {
		return InstallResult{}, fmt.Errorf("创建插件目录失败：%w", err)
	}

	stageDir, err := os.MkdirTemp(targetRoot, ".install-*")
	if err != nil {
		return InstallResult{}, fmt.Errorf("创建安装临时目录失败：%w", err)
	}
	defer os.RemoveAll(stageDir)

	var totalWritten int64
	for _, entry := range entries {
		destPath := filepath.Join(stageDir, filepath.FromSlash(entry.relPath))
		if !insideDir(stageDir, destPath) || filepath.Clean(destPath) == filepath.Clean(stageDir) {
			return InstallResult{}, fmt.Errorf("插件包内路径越界：%q", entry.relPath)
		}
		if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
			return InstallResult{}, fmt.Errorf("创建子目录失败：%w", err)
		}
		written, err := extractZipEntry(entry.file, destPath, maxPackageBytes-totalWritten)
		if err != nil {
			return InstallResult{}, err
		}
		totalWritten += written
	}

	manifestData, err := os.ReadFile(filepath.Join(stageDir, "plugin.json"))
	if err != nil {
		return InstallResult{}, fmt.Errorf("插件包缺少 plugin.json：%w", err)
	}
	name := peekManifestName(manifestData)
	manifest, state, diags := ParseManifest(name, stageDir, manifestData)
	if state != StateOK {
		return InstallResult{}, formatManifestError("插件包校验未通过", state, diags)
	}
	if err := verifyMainExists(stageDir, manifest); err != nil {
		return InstallResult{}, err
	}

	destDir := filepath.Join(targetRoot, manifest.Name)
	if !SameOrInside(targetRoot, destDir) || filepath.Dir(destDir) != targetRoot {
		return InstallResult{}, fmt.Errorf("插件名 %q 无法映射到安全目录", manifest.Name)
	}

	replaced := false
	var backupDir string
	if _, err := os.Stat(destDir); err == nil {
		replaced = true
		backupDir = filepath.Join(targetRoot, fmt.Sprintf(".backup-%s-%d", manifest.Name, os.Getpid()))
		_ = os.RemoveAll(backupDir)
		if err := os.Rename(destDir, backupDir); err != nil {
			return InstallResult{}, fmt.Errorf("备份已安装插件失败：%w", err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return InstallResult{}, fmt.Errorf("检查目标目录失败：%w", err)
	}

	if err := os.Rename(stageDir, destDir); err != nil {
		if backupDir != "" {
			_ = os.Rename(backupDir, destDir)
		}
		return InstallResult{}, fmt.Errorf("安装插件目录失败：%w", err)
	}
	if backupDir != "" {
		_ = os.RemoveAll(backupDir)
	}
	return InstallResult{
		Name:     manifest.Name,
		Version:  manifest.Version,
		Dir:      destDir,
		Replaced: replaced,
		Manifest: manifest,
	}, nil
}

// plannedEntry 是通过路径安全校验、准备解压的包内文件。
type plannedEntry struct {
	relPath string
	file    *zip.File
}

// planPackageEntries 校验包内所有条目并决定根目录布局（直接位于根或单层目录
// 包裹），返回要解压的常规文件列表与 plugin.json 对应条目。
func planPackageEntries(files []*zip.File) ([]plannedEntry, *zip.File, error) {
	type rawEntry struct {
		clean string
		file  *zip.File
	}
	raws := make([]rawEntry, 0, len(files))
	hasRootManifest := false
	topDirs := make(map[string]bool)

	for _, f := range files {
		if f.Mode()&os.ModeSymlink != 0 {
			return nil, nil, fmt.Errorf("插件包不允许包含符号链接：%q", f.Name)
		}
		normalized, ok := cleanZipEntryPath(f.Name)
		if !ok {
			return nil, nil, fmt.Errorf("插件包包含非法路径：%q", f.Name)
		}
		if normalized == "" || isIgnoredPackageEntry(normalized) {
			continue
		}
		if f.FileInfo().IsDir() {
			continue
		}
		raws = append(raws, rawEntry{clean: normalized, file: f})
		if normalized == "plugin.json" {
			hasRootManifest = true
		}
		if slash := strings.IndexByte(normalized, '/'); slash > 0 {
			topDirs[normalized[:slash]] = true
		} else {
			topDirs[""] = true
		}
	}

	if len(raws) == 0 {
		return nil, nil, errors.New("插件包是空的")
	}
	if len(raws) > maxPackageFiles {
		return nil, nil, fmt.Errorf("插件包文件数超过上限（%d）", maxPackageFiles)
	}

	prefix := ""
	if !hasRootManifest && len(topDirs) == 1 {
		for dir := range topDirs {
			if dir != "" {
				prefix = dir + "/"
			}
		}
	}

	out := make([]plannedEntry, 0, len(raws))
	var manifestFile *zip.File
	seen := make(map[string]bool, len(raws))
	for _, r := range raws {
		rel := r.clean
		if prefix != "" {
			if !strings.HasPrefix(rel, prefix) {
				continue
			}
			rel = strings.TrimPrefix(rel, prefix)
		}
		if rel == "" || isIgnoredPackageEntry(rel) {
			continue
		}
		if seen[rel] {
			return nil, nil, fmt.Errorf("插件包内存在重复路径：%q", rel)
		}
		seen[rel] = true
		if rel == "plugin.json" {
			manifestFile = r.file
		}
		out = append(out, plannedEntry{relPath: rel, file: r.file})
	}
	if manifestFile == nil {
		return nil, nil, errors.New("插件包缺少 plugin.json")
	}
	return out, manifestFile, nil
}

// cleanZipEntryPath 清洗并校验 zip 内的相对路径：拒绝反斜杠穿越、绝对路径、
// 盘符前缀与 `..` 段，保证后续拼到解压目录时一定留在目录内。
func cleanZipEntryPath(name string) (string, bool) {
	if strings.ContainsRune(name, '\x00') {
		return "", false
	}
	slash := strings.ReplaceAll(name, "\\", "/")
	if strings.HasPrefix(slash, "/") {
		return "", false
	}
	// 拒绝 Windows 盘符路径（如 C:/foo）。
	if len(slash) >= 2 && slash[1] == ':' {
		return "", false
	}
	cleaned := path.Clean(slash)
	if cleaned == "." {
		return "", true
	}
	if cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return "", false
	}
	return cleaned, true
}

// isIgnoredPackageEntry 跳过系统自动塞进压缩包的元数据垃圾。
func isIgnoredPackageEntry(rel string) bool {
	if rel == ".DS_Store" || strings.HasSuffix(rel, "/.DS_Store") {
		return true
	}
	return rel == "__MACOSX" || strings.HasPrefix(rel, "__MACOSX/")
}

// extractZipEntry 解压单个文件并限制最大读取字节数，同时保留可执行权限位。
func extractZipEntry(f *zip.File, dest string, remaining int64) (int64, error) {
	if remaining < 0 {
		return 0, fmt.Errorf("插件包解压体积超过上限（%d MiB）", maxPackageBytes>>20)
	}
	limit := int64(maxSingleFileBytes)
	if remaining < limit {
		limit = remaining
	}
	rc, err := f.Open()
	if err != nil {
		return 0, fmt.Errorf("读取包内文件 %q 失败：%w", f.Name, err)
	}
	defer rc.Close()

	// 保留可执行位，但始终给属主读写权限，避免只读文件导致后续更新或卸载失败。
	perm := os.FileMode(0o644)
	if f.Mode()&0o111 != 0 {
		perm = 0o755
	}
	out, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
	if err != nil {
		return 0, fmt.Errorf("写入文件 %q 失败：%w", filepath.Base(dest), err)
	}
	n, copyErr := io.Copy(out, io.LimitReader(rc, limit+1))
	closeErr := out.Close()
	if copyErr != nil {
		return 0, fmt.Errorf("解压文件 %q 失败：%w", f.Name, copyErr)
	}
	if closeErr != nil {
		return 0, fmt.Errorf("保存文件 %q 失败：%w", filepath.Base(dest), closeErr)
	}
	if n > limit {
		return 0, fmt.Errorf("插件包内文件 %q 超过体积上限", f.Name)
	}
	return n, nil
}

// readZipEntryLimited 读取 zip 中单个小文件（用于检视 plugin.json）。
func readZipEntryLimited(f *zip.File, limit int64) ([]byte, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	data, err := io.ReadAll(io.LimitReader(rc, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, errors.New("plugin.json 体积超过上限")
	}
	return data, nil
}

// peekManifestName 从原始 JSON 中先取出 name，供解包与独立打包校验使用。
func peekManifestName(data []byte) string {
	var head struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(data, &head); err != nil {
		return ""
	}
	return strings.TrimSpace(head.Name)
}

// verifyMainExists 确认声明了代码入口的插件确实带着入口文件，防止打进或装进
// 一个启动必败的空壳包。
func verifyMainExists(dir string, m Manifest) error {
	if m.Main == "" {
		return nil
	}
	info, err := os.Stat(filepath.Join(dir, m.Main))
	if err != nil {
		return fmt.Errorf("入口文件 %q 不存在：%w", m.Main, err)
	}
	if info.IsDir() {
		return fmt.Errorf("入口文件 %q 不能是目录", m.Main)
	}
	return nil
}

// formatManifestError 把清单校验失败的诊断整理成一句中文错误。
func formatManifestError(prefix string, state State, diags []Diagnostic) error {
	for _, d := range diags {
		if !d.Warning {
			return fmt.Errorf("%s：%s", prefix, d.String())
		}
	}
	return fmt.Errorf("%s（状态：%s）", prefix, state)
}
