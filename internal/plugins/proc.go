package plugins

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"jagent/internal/execenv"
	"jagent/internal/logx"
)

// ProcState 是插件**进程**的运行状态，与清单层面的 State 分开：State 说
// 清单是否可用，ProcState 说进程此刻在做什么。
type ProcState string

const (
	// ProcInactive 表示进程没有运行，且是被正常停下的（或从未启动）。
	ProcInactive ProcState = "inactive"
	// ProcStarting 表示进程正在启动或激活。
	ProcStarting ProcState = "starting"
	// ProcRunning 表示进程已激活，可以收发请求。
	ProcRunning ProcState = "running"
	// ProcFailed 表示进程异常退出，等待自动重启或人工重试。
	ProcFailed ProcState = "failed"
	// ProcStopped 表示短时间连续崩溃过多，已停止自动重启；手动 Start 可以
	// 恢复。
	ProcStopped ProcState = "stopped"
)

// 生命周期时限与崩溃预算。数值来自 spec 第 6.2 节。
const (
	// ActivateTimeout 是 lifecycle/activate 的等待上限。
	ActivateTimeout = 10 * time.Second
	// DeactivateTimeout 是 lifecycle/deactivate 的等待上限，超时后强杀。
	DeactivateTimeout = 3 * time.Second
	// crashLimit 是崩溃预算：窗口内达到这个次数就停止自动重启。
	crashLimit = 3
	// crashWindow 是崩溃预算的统计窗口。
	crashWindow = 5 * time.Minute
)

// ErrNoExecutable 表示插件清单里没有可运行的 main + runtime 组合。
var ErrNoExecutable = errors.New("插件没有可执行组件")

// ProcessOptions 控制一个插件进程如何启动。
type ProcessOptions struct {
	// Env 是附加给子进程的环境变量，覆盖同名继承值。
	Env map[string]string
	// Workspace 是子进程的工作目录；留空时用插件根目录。
	Workspace string
	// RestartDelay 是崩溃后自动重启前的等待；零值用 1 秒。
	RestartDelay time.Duration
	// ActivateTimeout 覆盖激活等待上限；零值用 ActivateTimeout。测试用它
	// 把 10 秒的等待缩短。
	ActivateTimeout time.Duration
	// DeactivateTimeout 覆盖关闭通知的等待上限；零值用 DeactivateTimeout。
	DeactivateTimeout time.Duration
	// Settings 是插件声明设置项的当前生效值（已与默认值合并）。它在
	// lifecycle/activate 的参数里以 settings 交给插件；nil 时不带该键。
	Settings map[string]any
	// SettingsFile 是插件设置文件路径。插件可以自己读写它来改设置，宿主
	// 在下次激活时读到新值。空串时不带 settingsFile 键。
	SettingsFile string
	// commandLine 覆盖按 runtime 推导出的完整命令行（第一个元素是程序，
	// 其余是参数）。它仅供同包测试注入回显进程，会绕过 main/runtime 校验，
	// 因此不导出；生产调用点无法设置它。
	commandLine []string
}

// Process 是一个插件子进程及其生命周期。字段读写全部经过 mu；导出的方法
// 可以被多个 goroutine 同时调用。
//
// 自动重启：进程在非 Stop/Close 期间退出记为崩溃，crashWindow 内累计
// crashLimit 次后转入 ProcStopped 并停止自动重启，直到调用方再次 Start。
type Process struct {
	plugin Plugin
	opts   ProcessOptions

	mu        sync.Mutex
	state     ProcState
	transport *Transport
	crashes   []time.Time
	// gen 在每次启动、停止与关闭时递增，让过期的启动结果与监视循环失效。
	gen    int
	closed bool

	restartDelay time.Duration
	// activateTimeout 与 deactivateTimeout 是生命周期等待上限，测试可以
	// 通过 ProcessOptions 缩短。
	activateTimeout   time.Duration
	deactivateTimeout time.Duration

	toolsChanged func()
	onRequest    requestHandler
}

// NewProcess 为一个插件创建进程对象；此时不启动任何东西。opts.CommandLine
// 只给测试用，生产调用点传零值即可。
func NewProcess(plugin Plugin, opts ProcessOptions) *Process {
	delay := opts.RestartDelay
	if delay <= 0 {
		delay = time.Second
	}
	p := &Process{
		plugin:       plugin,
		opts:         opts,
		state:        ProcInactive,
		restartDelay: delay,
	}
	if opts.ActivateTimeout > 0 {
		p.activateTimeout = opts.ActivateTimeout
	} else {
		p.activateTimeout = ActivateTimeout
	}
	if opts.DeactivateTimeout > 0 {
		p.deactivateTimeout = opts.DeactivateTimeout
	} else {
		p.deactivateTimeout = DeactivateTimeout
	}
	return p
}

// State 返回当前进程状态。
func (p *Process) State() ProcState {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.state
}

// Transport 返回当前连接；进程未运行时为 nil。调用方拿到它后不应自行
// 关闭，生命周期由 Process 管理。
func (p *Process) Transport() *Transport {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.transport
}

// OnRequest 注册宿主处理插件请求的回调，必须在 Start 之前调用。nil 表示
// 所有插件请求都回 -32601。
func (p *Process) OnRequest(fn func(ctx context.Context, method string, params json.RawMessage) (any, error)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if fn == nil {
		p.onRequest = nil
		return
	}
	p.onRequest = func(ctx context.Context, method string, params json.RawMessage) (any, *rpcError) {
		result, err := fn(ctx, method, params)
		if err != nil {
			return nil, &rpcError{Code: -32603, Message: err.Error()}
		}
		return result, nil
	}
}

// Start 启动并激活插件进程。已在运行或正在启动时直接返回 nil；ProcStopped
// 与 ProcFailed 状态会被手动重试恢复，并清空崩溃预算。
//
// 激活失败或超过 ActivateTimeout 时进程被强杀，状态置 ProcFailed，错误
// 返回给调用方；自动重启交由监视循环负责。
func (p *Process) Start(ctx context.Context) error {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return errors.New("插件进程管理器已关闭")
	}
	if p.state == ProcRunning || p.state == ProcStarting {
		p.mu.Unlock()
		return nil
	}
	// 手动启动视为恢复：清空崩溃预算，避免一次历史崩溃立刻触发 stopped。
	p.crashes = nil
	p.state = ProcStarting
	p.gen++
	gen := p.gen
	p.mu.Unlock()

	return p.startAttempt(ctx, gen)
}

// startAttempt 组装命令行、起进程并激活。gen 用于在并发 Stop/Close 后放弃
// 结果；只有仍是最新一次启动时才把连接挂到 Process 上。
func (p *Process) startAttempt(ctx context.Context, gen int) error {
	cmd, err := p.command()
	if err != nil {
		p.markFailed(gen)
		return err
	}
	name := p.plugin.Name
	transport, err := newProcessTransport(name, cmd, p.handleNotify, p.handleRequest)
	if err != nil {
		logx.Errorf("plugin", "%s start: %s", name, logx.SafeError(err))
		p.markFailed(gen)
		return err
	}

	activateCtx, cancel := context.WithTimeout(ctx, p.activateTimeout)
	defer cancel()
	params := map[string]any{
		"name":      name,
		"version":   p.plugin.Manifest.Version,
		"root":      p.plugin.Dir,
		"workspace": p.opts.Workspace,
	}
	// 设置项只在插件声明过时才带：没声明 settings 的插件收到一个空对象反而
	// 会让作者以为「宿主有东西没给」，带上声明项的完整值更明确。
	if len(p.plugin.Manifest.Settings) > 0 {
		params["settings"] = p.opts.Settings
	}
	if p.opts.SettingsFile != "" {
		params["settingsFile"] = p.opts.SettingsFile
	}
	if err := transport.Request(activateCtx, "lifecycle/activate", params, nil); err != nil {
		logx.Errorf("plugin", "%s activate failed: %s", name, logx.SafeError(err))
		_ = transport.Close()
		p.markFailed(gen)
		return fmt.Errorf("插件 %s 激活失败：%w", name, err)
	}

	p.mu.Lock()
	if p.gen != gen || p.closed {
		p.mu.Unlock()
		_ = transport.Close()
		return errors.New("启动被取消")
	}
	p.transport = transport
	p.state = ProcRunning
	p.mu.Unlock()

	logx.Noticef("plugin", "%s activated", name)
	go p.watch(gen, transport)
	return nil
}

// command 按 runtime 组装命令行。main 必须是插件根内的路径；node 运行时
// 需要 PATH 里有 node，exec 运行时 main 本身就是可执行文件。
func (p *Process) command() (*exec.Cmd, error) {
	m := p.plugin.Manifest
	var name string
	var args []string
	if len(p.opts.commandLine) > 0 {
		name = p.opts.commandLine[0]
		args = append(args, p.opts.commandLine[1:]...)
	} else {
		if m.Main == "" || m.Runtime == "" {
			return nil, ErrNoExecutable
		}
		mainPath := filepath.Join(p.plugin.Dir, m.Main)
		if !insideDir(p.plugin.Dir, mainPath) {
			return nil, fmt.Errorf("插件 %s 的 main 指向插件目录之外", p.plugin.Name)
		}
		switch m.Runtime {
		case RuntimeNode:
			node, err := exec.LookPath("node")
			if err != nil {
				return nil, fmt.Errorf("找不到 node：%w", err)
			}
			name = node
			args = []string{mainPath}
		case RuntimeExec:
			if !fileExists(mainPath) {
				return nil, fmt.Errorf("插件 %s 的 main 不是可执行文件：%s", p.plugin.Name, logx.SafePath(mainPath))
			}
			name = mainPath
		default:
			return nil, fmt.Errorf("不支持的 runtime %q", m.Runtime)
		}
	}

	cmd := exec.Command(name, args...)
	cmd.Dir = p.opts.Workspace
	if cmd.Dir == "" {
		cmd.Dir = p.plugin.Dir
	}
	cmd.Env = append(execenv.EnvironWithPath(), sortedEnv(p.opts.Env)...)
	execenv.ConfigureProcess(cmd)
	return cmd, nil
}

// watch 等待进程退出，按崩溃预算决定自动重启或转 stopped。gen 不匹配说明
// 期间发生过 Stop/Close/重新启动，本次监视直接退出。
func (p *Process) watch(gen int, transport *Transport) {
	defer func() {
		if r := recover(); r != nil {
			logx.Panicf("plugin", p.plugin.Name+" 监视循环", r)
		}
	}()
	<-transport.Done()

	p.mu.Lock()
	if p.gen != gen || p.closed || p.transport != transport {
		p.mu.Unlock()
		return
	}
	p.transport = nil
	p.state = ProcFailed
	count, exhausted := p.recordCrashLocked(time.Now())
	if exhausted {
		p.state = ProcStopped
	}
	p.mu.Unlock()

	logx.Warnf("plugin", "%s exited unexpectedly (crash %d/%d in %s)", p.plugin.Name, count, crashLimit, crashWindow)
	if exhausted {
		logx.Noticef("plugin", "%s stopped auto-restart after %d crashes", p.plugin.Name, count)
		return
	}
	go p.restartAfter(gen)
}

// recordCrashLocked 记一次崩溃并返回窗口内次数与预算是否用尽；调用方持锁。
func (p *Process) recordCrashLocked(now time.Time) (int, bool) {
	kept := p.crashes[:0]
	for _, at := range p.crashes {
		if now.Sub(at) < crashWindow {
			kept = append(kept, at)
		}
	}
	p.crashes = append(kept, now)
	return len(p.crashes), len(p.crashes) >= crashLimit
}

// restartAfter 在退避时间后自动重启；期间 Stop/Close/手动 Start 会让 gen
// 失配，从而放弃本次重启。重启本身失败（起不来或激活超时）也算一次崩溃，
// 预算用尽同样转入 ProcStopped，避免坏插件无限重试。
func (p *Process) restartAfter(gen int) {
	time.Sleep(p.restartDelay)
	p.mu.Lock()
	if p.closed || p.gen != gen || p.state == ProcStopped || p.state == ProcInactive {
		p.mu.Unlock()
		return
	}
	p.state = ProcStarting
	p.mu.Unlock()
	if err := p.startAttempt(context.Background(), gen); err != nil {
		logx.Warnf("plugin", "%s auto-restart failed: %s", p.plugin.Name, logx.SafeError(err))
		p.mu.Lock()
		if p.gen != gen || p.closed {
			p.mu.Unlock()
			return
		}
		count, exhausted := p.recordCrashLocked(time.Now())
		if exhausted {
			p.state = ProcStopped
		} else {
			p.state = ProcFailed
		}
		p.mu.Unlock()
		logx.Warnf("plugin", "%s restart attempt counted (crash %d/%d in %s)", p.plugin.Name, count, crashLimit, crashWindow)
		if exhausted {
			logx.Noticef("plugin", "%s stopped auto-restart after %d crashes", p.plugin.Name, count)
			return
		}
		go p.restartAfter(gen)
	}
}

// markFailed 把仍属于 gen 的启动失败记为 ProcFailed；过期结果不覆盖当前
// 状态。
func (p *Process) markFailed(gen int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.gen == gen && !p.closed {
		p.state = ProcFailed
	}
}

// Stop 先发 lifecycle/deactivate，再结束整个进程组。重复调用安全；进程本来
// 没运行时只把状态归到 ProcInactive。
func (p *Process) Stop() error {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil
	}
	p.gen++
	transport := p.transport
	p.transport = nil
	p.state = ProcInactive
	p.mu.Unlock()

	return p.shutdownTransport(transport)
}

// shutdownTransport 走完 deactivate → 强杀的收尾。transport 为 nil 时什么
// 都不做，让重复的 Stop/Close 保持幂等。
func (p *Process) shutdownTransport(transport *Transport) error {
	if transport == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), p.deactivateTimeout)
	if err := transport.Request(ctx, "lifecycle/deactivate", nil, nil); err != nil {
		logx.Verbosef("plugin", "%s deactivate: %s", p.plugin.Name, logx.SafeError(err))
	}
	cancel()
	return transport.Close()
}

// Close 关闭进程并标记为已关闭，之后 Start 返回错误。可重复调用；先
// deactivate 再强杀，保证退出流程不被插件拖住。
func (p *Process) Close() error {
	p.mu.Lock()
	alreadyClosed := p.closed
	p.closed = true
	p.gen++
	transport := p.transport
	p.transport = nil
	p.mu.Unlock()
	if alreadyClosed && transport == nil {
		return nil
	}
	return p.shutdownTransport(transport)
}

// handleNotify 把插件发来的通知转给工具变更回调；其他通知忽略。
func (p *Process) handleNotify(method string, params json.RawMessage) {
	if method != "notifications/tools/list_changed" {
		return
	}
	p.mu.Lock()
	fn := p.toolsChanged
	p.mu.Unlock()
	if fn == nil {
		return
	}
	go func() {
		defer func() {
			if r := recover(); r != nil {
				logx.Panicf("plugin", p.plugin.Name+" 工具变更回调", r)
			}
		}()
		fn()
	}()
}

// handleRequest 把插件向宿主的请求转给已注册的处理器。
func (p *Process) handleRequest(ctx context.Context, method string, params json.RawMessage) (any, *rpcError) {
	p.mu.Lock()
	fn := p.onRequest
	p.mu.Unlock()
	if fn == nil {
		return nil, &rpcError{Code: -32601, Message: "不支持 " + method}
	}
	return fn(ctx, method, params)
}

// sortedEnv 把环境变量 map 转成 KEY=VALUE 列表并按 key 排序，保证命令行
// 输出稳定。
func sortedEnv(env map[string]string) []string {
	if len(env) == 0 {
		return nil
	}
	keys := make([]string, 0, len(env))
	for key := range env {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	out := make([]string, 0, len(keys))
	for _, key := range keys {
		out = append(out, key+"="+env[key])
	}
	return out
}

// fileExists 报告 path 是否是存在的普通文件；exec 运行时用它给出更清楚的
// 错误。
func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}
