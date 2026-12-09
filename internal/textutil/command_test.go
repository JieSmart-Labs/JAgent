package textutil

import "testing"

// TestCommandTitle 覆盖常见命令链、修饰词、操作对象与无法识别时的回退。
func TestCommandTitle(t *testing.T) {
	cases := map[string]string{
		"":                    "运行命令",
		"cd /tmp":             "切换目录",
		"cd /tmp && rm -rf x": "删除 x",
		"rm /Users/x/code/wotefa/draw_probe_test.go": "删除 draw_probe_test.go",
		"sudo rm -rf /tmp/x":                         "删除 x",
		"env FOO=1 make build":                       "构建项目",
		"git status":                                 "查看仓库状态",
		"git -C /tmp status":                         "查看仓库状态",
		"git diff --stat":                            "查看改动",
		"go test ./...":                              "测试全部包",
		"go test ./internal/app":                     "测试 internal/app",
		"go test -run TestX ./internal/app":          "测试 internal/app",
		"go build ./...":                             "构建全部包",
		"npm run build":                              "构建项目",
		"pnpm install":                               "安装依赖",
		"pnpm install lodash":                        "安装 lodash",
		"yarn test":                                  "运行测试",
		"unknowncmd --flag":                          "运行 unknowncmd",
		"cat a.txt | grep x":                         "查看 a.txt",
		"ls -la":                                     "列出文件",
		"ls src":                                     "列出 src",
		"echo hi":                                    "输出文本",
		"mkdir -p build":                             "创建 build 目录",
		"curl -fsSL https://example.com/x":           "下载 example.com",
		"cp a.txt b.txt":                             "复制 a.txt",
		"grep -rn TODO src":                          "搜索 TODO",
		"grep -n \"^func Left\" style":               "搜索函数定义",
		"grep -n \"OnScroll\\|ScrollEvent\" input.go": "查找滚动相关代码",
		"grep -rn OnScroll internal/ui":               "查找滚动相关代码",
		"grep -rn \"WheelEvent\" ui":                  "查找滚轮事件相关代码",
		"grep -rn \"a\\|b\" x.go y.go":                "搜索 a 等",
		"chmod +x build.sh":                           "修改 build.sh 权限",
		"find . -name \"*.go\"":                       "查找 *.go",
	}
	for command, want := range cases {
		if got := CommandTitle(command); got != want {
			t.Errorf("CommandTitle(%q) = %q, want %q", command, got, want)
		}
	}
}
