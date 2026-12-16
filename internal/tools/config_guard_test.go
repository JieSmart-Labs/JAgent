package tools

import (
	"os"
	"path/filepath"
	"testing"
)

// TestProtectedPathRecognition 是文件保护策略的识别侧测试：受保护范围必须
// 在符号链接与等价写法下都能认出来。执行层不再拦截，拦截与否由审批层按
// 这个识别结果决定（见 internal/tool 的 RiskProtected）。
func TestProtectedPathRecognition(t *testing.T) {
	realBase := t.TempDir()
	realHome := filepath.Join(realBase, "real-home")
	linkHome := filepath.Join(realBase, "link-home")
	if err := os.MkdirAll(filepath.Join(realHome, ".jagent"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(realHome, linkHome); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}
	cfgPath := filepath.Join(realHome, ".jagent", "config.json")
	if err := os.WriteFile(cfgPath, []byte(`{"key":"sk-secret-123"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	// 模拟 macOS /var -> /private/var：HOME 指向符号链接路径，实际访问解析后的真实路径。
	t.Setenv("HOME", linkHome)

	// 真实路径、软链接路径与内部的其它文件都算受保护。
	for _, target := range []string{
		cfgPath,
		filepath.Join(linkHome, ".jagent", "config.json"),
		filepath.Join(realHome, ".jagent", "skills", "a.md"),
	} {
		if !IsProtectedPath(target) {
			t.Errorf("IsProtectedPath(%q) = false", target)
		}
	}
	// 只有 config.json 本身算受保护配置文件，同目录下的其它文件不算。
	if !IsProtectedConfigFile(cfgPath) {
		t.Error("config.json should be a protected config file")
	}
	if IsProtectedConfigFile(filepath.Join(realHome, ".jagent", "settings.json")) {
		t.Error("sibling file must not be a protected config file")
	}

	// 工作区外的普通文件不属于受保护范围。
	if IsProtectedPath(filepath.Join(realBase, "notes.md")) {
		t.Error("unrelated file marked protected")
	}

	// 遍历型工具从家目录起步会走进受保护目录，按触及处理；从工作区起步不会。
	if !ReachesProtected(realHome) {
		t.Error("home dir should reach protected dir")
	}
	if ReachesProtected(filepath.Join(realBase, "proj")) {
		t.Error("unrelated project dir must not reach protected dir")
	}
}

// TestCommandTouchesProtected 覆盖命令的各种等价写法：全部命中，不需要
// 维护命令黑名单。
func TestCommandTouchesProtected(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	if err := os.MkdirAll(filepath.Join(home, ".jagent"), 0o755); err != nil {
		t.Fatal(err)
	}

	for _, cmd := range []string{
		`cat ~/.jagent/config.json`,
		`cat $HOME/.jagent/config.json`,
		`cat ${HOME}/.jagent/config.json`,
		`cat ~/.jagent/conf*`,
		`cat ~/.jagent/config.jso?`,
		`cat ~/.jagent/./config.json`,
		`cat $HOME/.jagent//config.json`,
		`cd ~/.jagent && cat config.json`,
		`cp ~/.jagent/config.json /tmp/x`,
		`echo '{}' > ~/.jagent/config.json`,
		`less ~/.jagent/config.json`,
		`grep sk ~/.jagent`,
	} {
		if !CommandTouchesProtected(cmd) {
			t.Errorf("missed protected command: %s", cmd)
		}
	}

	for _, cmd := range []string{
		`ls -la`,
		`go test ./...`,
		`git status`,
		`cat ./internal/app/main.go`,
		`grep -r "config" internal/`,
	} {
		if CommandTouchesProtected(cmd) {
			t.Errorf("false positive protected command: %s", cmd)
		}
	}
}

// TestProtectedWithoutHome 在家目录不可用时，识别一律返回否而不是误判。
func TestProtectedWithoutHome(t *testing.T) {
	t.Setenv("HOME", "")
	if IsProtectedPath("/anything/config.json") {
		t.Error("empty HOME must not mark paths protected")
	}
	if IsProtectedConfigFile("/anything/config.json") {
		t.Error("empty HOME must not mark config protected")
	}
	if CommandTouchesProtected("cat ~/.jagent/config.json") {
		t.Error("empty HOME must not touch protected")
	}
}

// TestCanonicalPathThroughSymlink 覆盖逐级向上解析：目标不存在时按最近存在
// 的祖先解析，使不存在的路径与已存在的真实路径可比。
func TestCanonicalPathThroughSymlink(t *testing.T) {
	// macOS 的 /var 是指向 /private/var 的软链接，期望值也要用解析后的基路径。
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	real := filepath.Join(base, "real")
	if err := os.MkdirAll(filepath.Join(real, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "link")
	if err := os.Symlink(real, link); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}
	// 经过软链接、且末段尚不存在：解析后应与真实路径一致。
	got := canonicalPath(filepath.Join(link, "sub", "not-yet.txt"))
	want := filepath.Join(real, "sub", "not-yet.txt")
	if got != want {
		t.Fatalf("canonicalPath = %q, want %q", got, want)
	}
	// 已存在的文件同样按真实路径返回。
	existing := filepath.Join(real, "sub", "a.txt")
	if err := os.WriteFile(existing, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := canonicalPath(filepath.Join(link, "sub", "a.txt")); got != existing {
		t.Fatalf("canonicalPath existing = %q, want %q", got, existing)
	}
}

// TestReachesProtectedBoundaries 覆盖"是否够得着受保护目录"的边界：受保护
// 目录本身、它的祖先、它的子目录，以及无关路径。
func TestReachesProtectedBoundaries(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", base)
	protected := filepath.Join(base, ".jagent")
	if err := os.MkdirAll(filepath.Join(protected, "skills"), 0o755); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		path string
		want bool
	}{
		{base, true},      // 家目录：遍历会走进 .jagent
		{protected, true}, // 受保护目录本身
		{filepath.Join(protected, "skills"), true}, // 受保护目录内部
		{filepath.Join(base, "proj"), false},       // 无关目录
		{"", false},                                // 空路径
	}
	for _, c := range cases {
		if got := ReachesProtected(c.path); got != c.want {
			t.Errorf("ReachesProtected(%q) = %v, want %v", c.path, got, c.want)
		}
	}
}
