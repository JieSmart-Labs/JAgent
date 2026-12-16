package tools

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// 受保护范围是用户凭据所在的位置。这里只做识别，不做拦截：执行层放行，
// 审批层（internal/tool 的 RiskProtected）在每次调用前强制问一次。
//
// 识别的口径是「落点」而不是「命令写法」：路径参数按解析后的真实路径比较，
// shell 命令则先展开 ~ / $HOME / ${HOME}，再判断是否提到受保护目录。这样
// cat ~/.jagent/conf*、cd ~/.jagent && cat config.json、cp ... /tmp 之类
// 的写法都能命中，不需要维护命令黑名单。

// protectedDirName 是受保护目录名：家目录下的 .jagent。
const protectedDirName = ".jagent"

// protectedFileName 是含密钥的配置文件。
const protectedFileName = "config.json"

// canonicalPath 尽量解析路径中的符号链接（如 macOS 的 /var -> /private/var）。
// 目标本身可能还不存在（新建文件、未创建的目录），因此逐级向上找到最近一个
// 存在的祖先解析，再把剩下的段拼回去；否则两边的比较会一边解析一边没解析。
func canonicalPath(p string) string {
	clean := filepath.Clean(p)
	if resolved, err := filepath.EvalSymlinks(clean); err == nil {
		return filepath.Clean(resolved)
	}
	var missing []string
	for {
		parent := filepath.Dir(clean)
		if parent == clean {
			// 到了根还不存在，只能原样返回。
			return filepath.Clean(p)
		}
		missing = append([]string{filepath.Base(clean)}, missing...)
		clean = parent
		if resolved, err := filepath.EvalSymlinks(clean); err == nil {
			return filepath.Join(append([]string{filepath.Clean(resolved)}, missing...)...)
		}
	}
}

// protectedRoot 返回受保护目录的真实路径；无法确定家目录时返回空串。
func protectedRoot() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return canonicalPath(filepath.Join(home, protectedDirName))
}

// IsProtectedPath 报告 abs 是否落在受保护范围：受保护目录内的任意文件，
// 或直接指向受保护的配置文件。传入的路径可以是绝对路径，也可以是带 ~
// 的写法（工具参数不会自动展开）。
func IsProtectedPath(abs string) bool {
	root := protectedRoot()
	if root == "" || strings.TrimSpace(abs) == "" {
		return false
	}
	clean := canonicalPath(expandHome(abs))
	if clean == root {
		return true
	}
	return strings.HasPrefix(clean, root+string(filepath.Separator))
}

// IsProtectedConfigFile 报告 abs 是否正是受保护的配置文件。
func IsProtectedConfigFile(abs string) bool {
	root := protectedRoot()
	if root == "" {
		return false
	}
	return strings.EqualFold(canonicalPath(expandHome(abs)), canonicalPath(filepath.Join(root, protectedFileName)))
}

// ReachesProtected 报告对 abs 的一次访问是否可能读到受保护文件。它比
// IsProtectedPath 宽：abs 是受保护目录的祖先时（例如工作区就是家目录），
// 遍历型工具会走进受保护目录，同样要按触及处理。
func ReachesProtected(abs string) bool {
	root := protectedRoot()
	if root == "" || strings.TrimSpace(abs) == "" {
		return false
	}
	if IsProtectedPath(abs) {
		return true
	}
	clean := canonicalPath(expandHome(abs))
	return strings.HasPrefix(root, clean+string(filepath.Separator)) || clean == filepath.Dir(root)
}

var (
	// dupSlashRe 合并重复的斜杠。用于把命令里的等价写法归一，避免靠字面
	// 匹配；去掉 /./ 段在 normalizeCommandPath 里按字符处理（Go 的 RE2 不支持
	// 前瞻，正则做不到）。
	dupSlashRe = regexp.MustCompile(`/{2,}`)
)

// expandHome 把路径或命令里的 ~ / $HOME / ${HOME} 展开成家目录。工具参数
// 不像 shell 那样先经过展开，模型写 "~/.jagent/config.json" 时会原样落到
// 这里，所以落点判断必须自己展开，否则保护会被这种写法绕过。
func expandHome(s string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return s
	}
	// 用解析后的家目录，才能与 protectedRoot() 的比较口径一致（macOS 的
	// /var 是指向 /private/var 的软链接）。
	home = canonicalPath(home)
	s = strings.ReplaceAll(s, "${HOME}", home)
	s = strings.ReplaceAll(s, "$HOME", home)
	if s == "~" {
		return home
	}
	if strings.HasPrefix(s, "~/") {
		return home + s[1:]
	}
	return strings.ReplaceAll(s, " ~/", " "+home+"/")
}

// normalizeCommandPath 展开 home 简写并归一化路径分隔，让命令文本里的路径
// 与真实路径可比。
func normalizeCommandPath(command string) string {
	command = expandHome(command)
	command = dupSlashRe.ReplaceAllString(command, "/")
	for strings.Contains(command, "/./") {
		command = strings.ReplaceAll(command, "/./", "/")
	}
	return command
}

// CommandTouchesProtected 报告 shell 命令是否提到受保护目录。它只看命令
// 文本是否涉及那个目录，不判断具体动作：读、写、复制、通配、cd 进去再
// 操作，全都算触及，由审批层统一问一次。
func CommandTouchesProtected(command string) bool {
	root := protectedRoot()
	if root == "" {
		return false
	}
	normalized := normalizeCommandPath(command)
	if strings.Contains(normalized, root) {
		return true
	}
	// 相对写法（如 ~ 展开成家目录后仍写 .jagent/config.json）兜底。
	return strings.Contains(normalized, protectedDirName+"/"+protectedFileName)
}
