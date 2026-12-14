// Package logx 提供 JAgent 的分级日志。
//
// 等级是 1-10 的整数：1-2 是逐帧与逐 token 的细节，3-4 是流程细节与计数，
// 5-6 是关键业务动作与状态迁移，7-8 是降级与可恢复异常，9-10 是致命错误。
// 默认只写 5 级及以上，环境变量 JAGENT_LOG_LEVEL=1..10 可以调整阈值。
//
// 日志同时写到标准错误与 PathLogs/jagent.log，文件权限 0600。Setup 之后，
// 标准库 log（mygo 与第三方库）的输出会桥接为 4 级、域名为 mygo。
package logx

import (
	"context"
	"fmt"
	"io"
	"log"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/egoist/mygo"
)

// 日志等级。数值越大越重要。
const (
	LevelTrace    slog.Level = 1
	LevelDebug    slog.Level = 2
	LevelVerbose  slog.Level = 3
	LevelInfo     slog.Level = 4
	LevelNotice   slog.Level = 5
	LevelEvent    slog.Level = 6
	LevelWarn     slog.Level = 7
	LevelError    slog.Level = 8
	LevelCritical slog.Level = 9
	LevelFatal    slog.Level = 10
)

const (
	logFileName  = "jagent.log"
	maxLogSize   = 20 << 20
	logBackups   = 3
	errorMaxSize = 300
)

var (
	setupOnce sync.Once
	mu        sync.RWMutex
	logger    = slog.New(newHandler(os.Stderr, envLevel()))
)

// Setup 打开应用日志并把它设为默认输出。调用多次只有第一次生效。
func Setup() {
	setupOnce.Do(func() {
		dir, err := mygo.App.Path(mygo.PathLogs)
		if err != nil {
			Logf(LevelError, "logging", "no log directory: %s", SafeError(err))
			return
		}
		path := filepath.Join(dir, logFileName)
		if err := setupAt(path); err != nil {
			Logf(LevelError, "logging", "open %s: %s", SafePath(path), SafeError(err))
			return
		}
		// 标准库 log 不再自带时间与级别，统一交给 logx。
		log.SetFlags(0)
		log.SetOutput(stdlogWriter{})
		Logf(LevelNotice, "logging", "writing to %s", SafePath(path))
	})
}

// setupAt 打开 path 并把分级 logger 指向它与标准错误。轮转在打开前完成。
func setupAt(path string) error {
	rotate(path)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if err := os.Chmod(path, 0o600); err != nil {
		Logf(LevelWarn, "logging", "mode %s: %s", SafePath(path), SafeError(err))
	}
	mu.Lock()
	logger = slog.New(newHandler(io.MultiWriter(os.Stderr, f), envLevel()))
	mu.Unlock()
	return nil
}

// Logf 写一条日志。domain 作为消息前缀，例如 chat: send ...。
func Logf(level slog.Level, domain, format string, args ...any) {
	msg := format
	if len(args) > 0 {
		msg = fmt.Sprintf(format, args...)
	}
	if domain != "" {
		msg = domain + ": " + msg
	}
	mu.RLock()
	l := logger
	mu.RUnlock()
	l.Log(context.Background(), level, msg)
}

// Debugf 写一条 2 级日志，用于流程细节。
func Debugf(domain, format string, args ...any) { Logf(LevelDebug, domain, format, args...) }

// Verbosef 写一条 3 级日志，用于更细的流程跟踪。
func Verbosef(domain, format string, args ...any) { Logf(LevelVerbose, domain, format, args...) }

// Infof 写一条 4 级日志。
func Infof(domain, format string, args ...any) { Logf(LevelInfo, domain, format, args...) }

// Noticef 写一条 5 级日志，用于关键业务动作。
func Noticef(domain, format string, args ...any) { Logf(LevelNotice, domain, format, args...) }

// Eventf 写一条 6 级日志。
func Eventf(domain, format string, args ...any) { Logf(LevelEvent, domain, format, args...) }

// Warnf 写一条 7 级日志，用于可恢复异常。
func Warnf(domain, format string, args ...any) { Logf(LevelWarn, domain, format, args...) }

// Errorf 写一条 8 级日志，用于失败但可继续的错误。
func Errorf(domain, format string, args ...any) { Logf(LevelError, domain, format, args...) }

// Criticalf 写一条 9 级日志，用于严重错误。
func Criticalf(domain, format string, args ...any) { Logf(LevelCritical, domain, format, args...) }

// Fatalf 写一条 10 级日志并退出进程，用于无法继续启动的错误。
func Fatalf(domain, format string, args ...any) {
	Logf(LevelFatal, domain, format, args...)
	os.Exit(1)
}

// stackLines 是 Panicf 最多写出的堆栈行数：够看清调用链，又不至于把
// 20MB 的日志配额一次吃掉。
const stackLines = 40

// Panicf 记录一次被 recover 的 panic：先写一行头信息说明在哪里崩、崩溃值
// 是什么，再把 runtime 堆栈拆成逐行日志。
//
// 拆行是因为 TextHandler 会把整段消息转义成一行；逐行写能让堆栈保持可读，
// 也复用既有的文件轮转。崩溃值走 SafeText 截断，堆栈只含函数名与文件路径。
func Panicf(domain, what string, r any) {
	Logf(LevelCritical, domain, "panic in %s: %s", what, SafeText(fmt.Sprint(r), errorMaxSize))
	for _, line := range stackLinesOf(debug.Stack()) {
		Logf(LevelCritical, domain, "  %s", SafeText(line, 400))
	}
}

// stackLinesOf 把 debug.Stack 的多行输出拆成非空行，最多 stackLines 行；
// 超出时以一行省略号结束。
func stackLinesOf(stack []byte) []string {
	var out []string
	for _, line := range strings.Split(string(stack), "\n") {
		if line = strings.TrimSpace(line); line == "" {
			continue
		}
		if len(out) == stackLines {
			out = append(out, "…")
			break
		}
		out = append(out, line)
	}
	return out
}

// MCPStderrEnabled 报告是否把 MCP 子进程的 stderr 写进应用日志。默认关闭：
// 服务器输出可能包含用户数据或凭据。
func MCPStderrEnabled() bool {
	return os.Getenv("JAGENT_LOG_MCP_STDERR") == "1"
}

// SafeURL 去掉 URL 里的用户信息，并把常见的凭据查询参数替换为 REDACTED。
func SafeURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	u.User = nil
	if u.RawQuery != "" {
		q := u.Query()
		for key := range q {
			if sensitiveQueryKeys[strings.ToLower(key)] {
				q.Set(key, "REDACTED")
			}
		}
		u.RawQuery = q.Encode()
	}
	return u.String()
}

// SafeError 把错误压成一行并截断，避免响应体或整段堆栈灌进日志。
func SafeError(err error) string {
	if err == nil {
		return ""
	}
	return truncate(stripControl(err.Error()), errorMaxSize)
}

// SafeText 清理一行外部文本：去掉控制字符并截断其长度。
func SafeText(text string, max int) string {
	return truncate(stripControl(text), max)
}

// SafePath 把用户主目录替换为 ~，避免日志暴露用户名。
func SafePath(p string) string {
	home, err := os.UserHomeDir()
	if err == nil && home != "" && strings.HasPrefix(p, home) {
		return "~" + strings.TrimPrefix(p, home)
	}
	return p
}

var sensitiveQueryKeys = map[string]bool{
	"key": true, "api_key": true, "apikey": true,
	"token": true, "access_token": true, "auth": true,
	"sig": true, "signature": true, "password": true, "secret": true,
}

// newHandler 生成 1-10 级别、时间可读的 TextHandler。
func newHandler(w io.Writer, level slog.Level) slog.Handler {
	return slog.NewTextHandler(w, &slog.HandlerOptions{
		Level: level,
		ReplaceAttr: func(groups []string, a slog.Attr) slog.Attr {
			switch a.Key {
			case slog.TimeKey:
				if a.Value.Kind() == slog.KindTime {
					return slog.String("time", a.Value.Time().Format("2006-01-02 15:04:05.000000"))
				}
			case slog.LevelKey:
				if lv, ok := a.Value.Any().(slog.Level); ok {
					return slog.String("level", "L"+strconv.Itoa(int(lv)))
				}
			}
			return a
		},
	})
}

// stdlogWriter 把标准库 log 的整行输出桥接成 4 级日志。
type stdlogWriter struct{}

func (stdlogWriter) Write(p []byte) (int, error) {
	line := strings.TrimRight(string(p), "\n")
	if strings.TrimSpace(line) != "" {
		Logf(LevelInfo, "mygo", "%s", line)
	}
	return len(p), nil
}

// envLevel 读取 JAGENT_LOG_LEVEL，缺省或非法时用 5。
func envLevel() slog.Level {
	raw := strings.TrimSpace(os.Getenv("JAGENT_LOG_LEVEL"))
	if n, err := strconv.Atoi(raw); err == nil && n >= 1 && n <= 10 {
		return slog.Level(n)
	}
	return LevelNotice
}

// rotate 在文件超过上限时把它改名，最多保留 logBackups 份。
func rotate(path string) {
	info, err := os.Stat(path)
	if err != nil || info.Size() < maxLogSize {
		return
	}
	for i := logBackups - 1; i >= 1; i-- {
		old := path + "." + strconv.Itoa(i)
		next := path + "." + strconv.Itoa(i+1)
		_ = os.Rename(old, next)
	}
	_ = os.Rename(path, path+".1")
}

func stripControl(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\t':
			return ' '
		case r < 32 || r == 127:
			return -1
		}
		return r
	}, s)
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	cut := n
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "…"
}
