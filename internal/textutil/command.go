package textutil

import (
	"net/url"
	"path/filepath"
	"strings"
)

// CommandTitle 返回一条 shell 命令的简短标题，例如「删除 draw_probe_test.go」
// 「测试 internal/app」。它看命令链里的第一个实际动作，跳过 cd 与 sudo 这类
// 只改变上下文或修饰的命令，并尽量带上操作对象；认不出的命令用
// 「运行 <命令名>」。空命令返回「运行命令」。
func CommandTitle(command string) string {
	command = strings.TrimSpace(command)
	if command == "" {
		return "运行命令"
	}
	for _, segment := range splitCommandChain(command) {
		fields := trimCommandPrefix(strings.Fields(segment))
		if len(fields) == 0 || fields[0] == "cd" {
			continue
		}
		return titleForCommand(fields)
	}
	return "切换目录"
}

// splitCommandChain 按 &&、||、;、换行与管道把命令切成一段段，让
// 「cat a.txt | grep x」按第一个动作 cat 识别。引号里的这些字符是参数
// 的一部分（例如 grep "a\|b"），因此不参与切分。
func splitCommandChain(command string) []string {
	var out []string
	var current strings.Builder
	var quote rune
	escaped := false
	flush := func() {
		if segment := strings.TrimSpace(current.String()); segment != "" {
			out = append(out, segment)
		}
		current.Reset()
	}
	for _, r := range command {
		switch {
		case escaped:
			current.WriteRune(r)
			escaped = false
		case r == '\\' && quote != '\'':
			current.WriteRune(r)
			escaped = true
		case quote != 0:
			current.WriteRune(r)
			if r == quote {
				quote = 0
			}
		case r == '"' || r == '\'':
			current.WriteRune(r)
			quote = r
		case r == '&' || r == '|' || r == ';' || r == '\n':
			flush()
		default:
			current.WriteRune(r)
		}
	}
	flush()
	return out
}

// trimCommandPrefix 去掉 sudo、env、time 这类修饰词，以及 env 的赋值参数，
// 让后面的真正命令排到最前。
func trimCommandPrefix(fields []string) []string {
	for len(fields) > 0 {
		switch fields[0] {
		case "sudo", "env", "time", "nohup", "command", "exec", "nice":
			fields = fields[1:]
			for len(fields) > 0 && strings.Contains(fields[0], "=") && !strings.HasPrefix(fields[0], "-") {
				fields = fields[1:]
			}
		default:
			return fields
		}
	}
	return fields
}

// titleForCommand 把命令与它的参数映射成一句话标题。
func titleForCommand(fields []string) string {
	name := strings.ToLower(filepath.Base(fields[0]))
	args := fields[1:]
	switch name {
	case "rm":
		return withObject("删除", objectArg(args), "")
	case "rmdir":
		return withObject("删除", objectArg(args), " 目录")
	case "mkdir":
		return withObject("创建", objectArg(args), " 目录")
	case "mv":
		return withObject("移动", objectArg(args), "")
	case "cp":
		return withObject("复制", objectArg(args), "")
	case "ls":
		if dir := objectArg(args); dir != "" {
			return "列出 " + shortObject(dir)
		}
		return "列出文件"
	case "cat", "head", "tail", "less", "more":
		return withObject("查看", objectArg(args), "")
	case "grep", "rg", "ag":
		if pattern := objectArg(args); pattern != "" {
			pattern = unquote(pattern)
			if strings.Contains(pattern, "^func") {
				return "搜索函数定义"
			}
			// 能认出来的标识符读成大白话，认不出时退回可读的原文。
			if words := plainWords(pattern); words != "" {
				return "查找" + words + "相关代码"
			}
			return "搜索 " + readablePattern(pattern)
		}
		return "搜索内容"
	case "find", "fd":
		if target := lastObject(args); target != "" {
			return "查找 " + TruncateRunes(unquote(target), 28)
		}
		return "查找文件"
	case "curl", "wget":
		if target := objectArg(args); target != "" {
			if host := urlHost(target); host != "" {
				return "下载 " + host
			}
			return "下载文件"
		}
		return "下载文件"
	case "chmod", "chown":
		if target := lastObject(args); target != "" {
			return "修改 " + shortObject(target) + " 权限"
		}
		return "修改权限"
	case "gofmt", "gofumpt":
		return withObject("格式化", objectArg(args), "")
	case "make":
		return "构建项目"
	case "docker":
		return dockerTitle(args)
	case "ps", "kill", "pkill":
		return "管理进程"
	case "sed", "awk":
		return "处理文本"
	case "echo", "printf":
		return "输出文本"
	case "git":
		return gitTitle(args)
	case "go":
		return goTitle(args)
	case "npm", "pnpm", "yarn", "bun":
		return nodeTitle(args)
	case "cargo":
		return cargoTitle(args)
	case "python", "python3", "node", "ruby", "perl":
		return "运行脚本"
	case "swift", "xcodebuild", "zig":
		return "构建项目"
	}
	return "运行 " + TruncateRunes(fields[0], 24)
}

// withObject 拼接动词与对象；没有对象时退回只给动词，suffix 跟在对象后。
func withObject(verb, object, suffix string) string {
	if object == "" {
		return verb
	}
	return verb + " " + shortObject(object) + suffix
}

// plainWords 把正则里的标识符读成中文白话，例如 OnScroll 读成「滚动」。
// 它只看第一个分支（多个分支只是同一个概念的不同写法），按 _ 与驼峰切词，
// 逐词查一张常见词表；只要有一个词认不出就返回空串，让调用方退回原文，
// 避免拼出半中半英的怪标题。
func plainWords(pattern string) string {
	pattern = strings.Split(pattern, "|")[0]
	words := splitIdentifier(pattern)
	if len(words) == 0 {
		return ""
	}
	glossary := map[string]string{
		"on": "监听", "scroll": "滚动", "click": "点击", "press": "按压", "release": "松开",
		"pointer": "指针", "mouse": "鼠标", "wheel": "滚轮", "key": "按键", "keyboard": "键盘",
		"input": "输入", "change": "变更", "focus": "焦点", "blur": "失焦", "hover": "悬停",
		"resize": "尺寸变化", "drag": "拖动", "drop": "放下", "touch": "触摸", "gesture": "手势",
		"event": "事件", "handler": "处理函数", "listener": "监听", "callback": "回调",
		"func": "函数", "type": "类型", "struct": "结构体", "interface": "接口", "method": "方法",
		"theme": "主题", "color": "颜色", "font": "字体", "size": "尺寸", "layout": "布局",
		"style": "样式", "view": "视图", "window": "窗口", "dialog": "对话框", "menu": "菜单",
		"button": "按钮", "text": "文本", "image": "图片", "icon": "图标", "state": "状态",
		"config": "配置", "setting": "设置", "file": "文件", "path": "路径", "dir": "目录",
		"user": "用户", "message": "消息", "chat": "对话", "session": "会话", "model": "模型",
		"tool": "工具", "skill": "技能", "command": "命令", "terminal": "终端", "editor": "编辑器",
		"diff": "差异", "render": "渲染", "draw": "绘制", "paint": "绘制", "animation": "动画",
		"transition": "过渡", "motion": "动效", "error": "错误", "warning": "警告", "log": "日志",
	}
	var parts []string
	for _, word := range words {
		plain, ok := glossary[word]
		if !ok {
			return ""
		}
		parts = append(parts, plain)
	}
	// 标题后面已经跟着「相关代码」，开头的 on（监听）与结尾的函数/类型
	// 这类词就是多余的：OnScroll 读作「滚动」，不是「监听滚动函数」。
	if len(parts) > 1 && parts[0] == "监听" {
		parts = parts[1:]
	}
	switch last := parts[len(parts)-1]; last {
	case "函数", "方法", "类型", "结构体", "接口", "定义":
		if len(parts) > 1 {
			parts = parts[:len(parts)-1]
		}
	}
	return strings.Join(parts, "")
}

// splitIdentifier 按 _、-、空格与驼峰把一个标识符切成小写单词，
// 例如 OnScroll 切成 on、scroll，PointerEventKind 切成 pointer、event、kind。
func splitIdentifier(pattern string) []string {
	var words []string
	var current []rune
	flush := func() {
		if len(current) > 0 {
			words = append(words, strings.ToLower(string(current)))
			current = current[:0]
		}
	}
	runes := []rune(pattern)
	for i, r := range runes {
		switch {
		case r == '_' || r == '-' || r == ' ' || r == '.':
			flush()
		case r >= 'A' && r <= 'Z':
			// 大写开头且前面有小写字母时是驼峰边界。
			if i > 0 && runes[i-1] >= 'a' && runes[i-1] <= 'z' {
				flush()
			}
			current = append(current, r)
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			current = append(current, r)
		default:
			flush()
		}
	}
	flush()
	return words
}

// readablePattern 把正则改写成人读的样子：只留第一个分支，去掉锚点与转义，
// 还有别的分支时用「等」收尾。它只用于标题，不改变实际搜索。
func readablePattern(pattern string) string {
	branches := strings.Split(pattern, "|")
	first := strings.Trim(branches[0], "^$")
	first = strings.TrimPrefix(first, `\`)
	first = strings.Trim(first, `"\`)
	first = strings.TrimSpace(first)
	if first == "" {
		first = "内容"
	}
	title := TruncateRunes(first, 28)
	if len(branches) > 1 {
		title += " 等"
	}
	return title
}

// objectArg 返回第一个非选项参数，用作命令操作的对象。
func objectArg(args []string) string {
	for _, arg := range args {
		if arg != "" && !strings.HasPrefix(arg, "-") {
			return arg
		}
	}
	return ""
}

// lastObject 返回最后一个非选项参数，用于 chmod、find 这类对象在参数末尾
// 的命令。
func lastObject(args []string) string {
	for i := len(args) - 1; i >= 0; i-- {
		arg := args[i]
		if arg != "" && !strings.HasPrefix(arg, "-") {
			return arg
		}
	}
	return ""
}

// shortObject 把路径压成名字，绝对路径也能读；过长的名字截断。
func shortObject(object string) string {
	object = strings.TrimRight(strings.TrimSpace(unquote(object)), "/")
	if object == "" {
		return ""
	}
	name := filepath.Base(object)
	if name == "." || name == "/" || name == "" {
		return ""
	}
	return TruncateRunes(name, 32)
}

// unquote 去掉参数两端的引号，让标题不带着 shell 的引号读。
func unquote(s string) string {
	return strings.Trim(s, `"'`)
}

// urlHost 返回 URL 的主机名，解析失败时为空。
func urlHost(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return u.Hostname()
}

// gitTitle 识别 git 的子命令。
func gitTitle(args []string) string {
	sub, _ := splitSubcommand(args)
	switch sub {
	case "status":
		return "查看仓库状态"
	case "diff":
		return "查看改动"
	case "log":
		return "查看提交历史"
	case "add":
		return "暂存改动"
	case "commit":
		return "提交改动"
	case "push":
		return "推送改动"
	case "pull", "fetch":
		return "拉取更新"
	case "clone":
		return "克隆仓库"
	case "checkout", "switch":
		return "切换分支"
	case "branch":
		return "管理分支"
	case "merge", "rebase":
		return "合并分支"
	case "stash":
		return "暂存工作区"
	case "tag":
		return "管理标签"
	}
	return "运行 git"
}

// goTitle 识别 go 的子命令，并带上包或模块名。
func goTitle(args []string) string {
	sub, rest := splitSubcommand(args)
	switch sub {
	case "test":
		return goPackageTitle("测试", rest, "运行测试")
	case "build":
		return goPackageTitle("构建", rest, "构建项目")
	case "vet":
		return goPackageTitle("检查", rest, "检查代码")
	case "fmt":
		return goPackageTitle("格式化", rest, "格式化代码")
	case "run":
		if pkg := packageArg(rest); pkg != "" {
			return "运行 " + shortObject(pkg)
		}
		return "运行程序"
	case "mod", "get", "install":
		if target := packageArg(rest); target != "" {
			return "安装 " + TruncateRunes(target, 28)
		}
		return "管理依赖"
	}
	return "运行 Go 工具"
}

// goPackageTitle 拼接 go 子命令与包名；./... 读作全部包。
func goPackageTitle(verb string, args []string, fallback string) string {
	pkg := packageArg(args)
	if pkg == "" {
		return fallback
	}
	if pkg == "./..." || pkg == "..." || pkg == "all" {
		return verb + "全部包"
	}
	return verb + " " + packageName(pkg)
}

// packageArg 返回第一个包参数，跳过带值的 go 选项（如 -run TestX）。
func packageArg(args []string) string {
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "" {
			continue
		}
		if strings.HasPrefix(arg, "-") {
			if goValuedFlag(arg) && !strings.Contains(arg, "=") {
				i++ // 跳过选项值
			}
			continue
		}
		return arg
	}
	return ""
}

// goValuedFlag 报告 go 的某个选项是否带一个独立的值。
func goValuedFlag(arg string) bool {
	switch arg {
	case "-run", "-bench", "-tags", "-o", "-p", "-count", "-timeout", "-ldflags", "-gcflags", "-coverprofile":
		return true
	}
	return false
}

// packageName 去掉包路径的前缀，只留下可读的名字。
func packageName(pkg string) string {
	pkg = strings.TrimPrefix(strings.TrimSpace(pkg), "./")
	return TruncateRunes(pkg, 32)
}

// nodeTitle 识别 npm、pnpm、yarn 与 bun 的子命令。
func nodeTitle(args []string) string {
	sub, rest := splitSubcommand(args)
	switch sub {
	case "install", "i", "add":
		if target := objectArg(rest); target != "" {
			return "安装 " + TruncateRunes(target, 28)
		}
		return "安装依赖"
	case "test":
		return "运行测试"
	case "build":
		return "构建项目"
	case "run":
		script, _ := splitSubcommand(rest)
		switch script {
		case "":
			return "运行脚本"
		case "build":
			return "构建项目"
		case "test":
			return "运行测试"
		case "dev", "start", "serve":
			return "启动项目"
		}
		return "运行 " + TruncateRunes(script, 24)
	}
	return "运行脚本"
}

// cargoTitle 识别 cargo 的子命令。
func cargoTitle(args []string) string {
	sub, _ := splitSubcommand(args)
	switch sub {
	case "build":
		return "构建项目"
	case "test":
		return "运行测试"
	case "run":
		return "运行程序"
	case "add":
		return "安装依赖"
	}
	return "运行 cargo"
}

// dockerTitle 识别 docker 的子命令。
func dockerTitle(args []string) string {
	sub, rest := splitSubcommand(args)
	switch sub {
	case "build":
		return "构建镜像"
	case "run":
		return "启动容器"
	case "ps":
		return "查看容器"
	case "compose":
		action, _ := splitSubcommand(rest)
		switch action {
		case "up":
			return "启动服务"
		case "down":
			return "停止服务"
		}
		return "管理服务"
	}
	return "管理容器"
}

// splitSubcommand 返回第一个非选项参数与它之后的参数；带值的全局选项
// （git 的 -C、--git-dir 等）连同值一起跳过。
func splitSubcommand(args []string) (string, []string) {
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch arg {
		case "-C", "-c", "--git-dir", "--work-tree":
			i++ // 跳过选项值
			continue
		}
		if arg != "" && !strings.HasPrefix(arg, "-") {
			return arg, args[i+1:]
		}
	}
	return "", nil
}
