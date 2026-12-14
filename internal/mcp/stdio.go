package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"
	"time"

	"jagent/internal/config"
	"jagent/internal/execenv"
	"jagent/internal/logx"
)

// stdio 传输把服务器作为子进程启动，在其 stdin/stdout 上交换以换行分隔的
// JSON-RPC 消息。stderr 默认丢弃，仅在 JAGENT_LOG_MCP_STDERR=1 时写入
// 应用日志，因为服务器输出可能包含用户数据或凭据。

// stdioTransport 是一个子进程及其消息泵。
type stdioTransport struct {
	name         string
	cmd          *exec.Cmd
	stdin        io.WriteCloser
	writeMu      sync.Mutex
	pendingMu    sync.Mutex
	pending      map[string]chan jrpcIncoming
	nextID       int64
	done         chan struct{}
	doneOnce     sync.Once
	closeOnce    sync.Once
	err          error
	onNotify     func(method string, params json.RawMessage)
	onRequest    func(ctx context.Context, method string, params json.RawMessage) (any, *jrpcError)
	protocolVers string
}

// newStdioTransport 启动服务器子进程；command 为空时报错。
func newStdioTransport(cfg config.MCPServer, workspace string, onNotify func(string, json.RawMessage), onRequest func(context.Context, string, json.RawMessage) (any, *jrpcError)) (*stdioTransport, error) {
	command := strings.TrimSpace(cfg.Command)
	if command == "" {
		return nil, errors.New("stdio 服务器缺少 command")
	}
	cmd := exec.Command(command, cfg.Args...)
	cmd.Dir = workspace
	// GUI 启动时 PATH 可能不全；补上常用目录，方便用 npx 或 uvx 启动的
	// 服务器找到命令。
	cmd.Env = append(execenv.EnvironWithPath(), mcpEnvList(cfg.Env)...)
	execenv.ConfigureProcess(cmd)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return nil, err
	}
	t := &stdioTransport{
		name:      cfg.Name,
		cmd:       cmd,
		stdin:     stdin,
		pending:   map[string]chan jrpcIncoming{},
		done:      make(chan struct{}),
		onNotify:  onNotify,
		onRequest: onRequest,
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("启动 MCP 服务器：%w", err)
	}
	logx.Noticef("mcp", "%s process started pid=%d command=%s", t.name, cmd.Process.Pid, command)
	go t.readLoop(stdout)
	go t.logStderr(stderr)
	go t.wait()
	return t, nil
}

// guardLoop 是 stdio 后台循环的 panic 守卫。循环崩掉后这条连接已经不可用，
// 所以除记录外还要像 wait 那样让等待中的请求立刻失败，而不是挂到超时。
func (t *stdioTransport) guardLoop(what string) {
	r := recover()
	if r == nil {
		return
	}
	logx.Panicf("mcp", t.name+" "+what, r)
	err := fmt.Errorf("内部错误：%v", r)
	t.pendingMu.Lock()
	t.err = err
	for _, ch := range t.pending {
		select {
		case ch <- jrpcIncoming{Error: &jrpcError{Code: -32603, Message: "MCP 服务器内部错误"}}:
		default:
		}
	}
	t.pending = map[string]chan jrpcIncoming{}
	t.pendingMu.Unlock()
	t.doneOnce.Do(func() { close(t.done) })
}

// SetVersion 记录协商出的协议版本。
func (t *stdioTransport) SetVersion(version string) { t.protocolVers = version }

// Request 发送一次请求并等待对应响应。
func (t *stdioTransport) Request(ctx context.Context, method string, params any, out any) error {
	t.pendingMu.Lock()
	t.nextID++
	id := t.nextID
	key := rpcIDKey(json.RawMessage(fmt.Sprintf("%d", id)))
	ch := make(chan jrpcIncoming, 1)
	t.pending[key] = ch
	t.pendingMu.Unlock()
	defer func() {
		t.pendingMu.Lock()
		delete(t.pending, key)
		t.pendingMu.Unlock()
	}()

	message := map[string]any{"jsonrpc": "2.0", "id": id, "method": method}
	if params != nil {
		message["params"] = params
	}
	body, err := json.Marshal(message)
	if err != nil {
		return err
	}
	if err := t.write(body); err != nil {
		return err
	}
	select {
	case response := <-ch:
		if response.Error != nil {
			return response.Error
		}
		if out != nil && len(response.Result) > 0 {
			if err := json.Unmarshal(response.Result, out); err != nil {
				return fmt.Errorf("解析 MCP 响应：%w", err)
			}
		}
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-t.done:
		if t.err != nil {
			return t.err
		}
		return errors.New("MCP 服务器已退出")
	}
}

// Notify 发送通知；通知没有响应。
func (t *stdioTransport) Notify(_ context.Context, method string, params any) error {
	message := map[string]any{"jsonrpc": "2.0", "method": method}
	if params != nil {
		message["params"] = params
	}
	body, err := json.Marshal(message)
	if err != nil {
		return err
	}
	return t.write(body)
}

// write 加锁写一行 JSON-RPC 消息。
func (t *stdioTransport) write(body []byte) error {
	t.writeMu.Lock()
	defer t.writeMu.Unlock()
	if t.stdin == nil {
		return errors.New("MCP 服务器已关闭")
	}
	if _, err := t.stdin.Write(append(body, '\n')); err != nil {
		return err
	}
	return nil
}

// readLoop 分发响应、通知和服务器请求。
func (t *stdioTransport) readLoop(r io.Reader) {
	defer t.guardLoop("读取循环")
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64<<10), 8<<20)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var message jrpcIncoming
		if err := json.Unmarshal([]byte(line), &message); err != nil {
			logx.Warnf("mcp", "%s stdout is not JSON-RPC: %v", t.name, logx.SafeError(err))
			continue
		}
		t.dispatch(message)
	}
	if err := scanner.Err(); err != nil {
		logx.Warnf("mcp", "%s stdout: %v", t.name, logx.SafeError(err))
	}
}

// dispatch 处理一条消息，不阻塞读取循环。
func (t *stdioTransport) dispatch(message jrpcIncoming) {
	switch {
	case message.Method == "" && len(message.ID) > 0:
		key := rpcIDKey(message.ID)
		t.pendingMu.Lock()
		ch := t.pending[key]
		t.pendingMu.Unlock()
		if ch != nil {
			select {
			case ch <- message:
			default:
			}
		}
	case message.Method != "" && len(message.ID) > 0:
		go func() {
			defer func() {
				if r := recover(); r != nil {
					logx.Panicf("mcp", t.name+" 应答服务器请求", r)
				}
			}()
			t.answer(message)
		}()
	case message.Method != "":
		if t.onNotify != nil {
			t.onNotify(message.Method, message.Params)
		}
	}
}

// answer 执行服务器请求并写回响应。
func (t *stdioTransport) answer(message jrpcIncoming) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var result any
	var rpcErr *jrpcError
	if t.onRequest != nil {
		result, rpcErr = t.onRequest(ctx, message.Method, message.Params)
	} else {
		rpcErr = &jrpcError{Code: -32601, Message: "不支持 " + message.Method}
	}
	response := map[string]any{"jsonrpc": "2.0", "id": json.RawMessage(message.ID)}
	if rpcErr != nil {
		response["error"] = rpcErr
	} else {
		response["result"] = result
	}
	body, err := json.Marshal(response)
	if err != nil {
		return
	}
	if err := t.write(body); err != nil {
		logx.Warnf("mcp", "%s answer %s: %v", t.name, message.Method, logx.SafeError(err))
	}
}

// logStderr 把 MCP 服务器的 stderr 写进日志；需 JAGENT_LOG_MCP_STDERR=1
// 显式开启，因为服务器输出可能包含用户数据或凭据。
func (t *stdioTransport) logStderr(r io.Reader) {
	defer func() {
		if r := recover(); r != nil {
			logx.Panicf("mcp", t.name+" stderr 读取", r)
		}
	}()
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 16<<10), 1<<20)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line != "" && logx.MCPStderrEnabled() {
			logx.Debugf("mcp", "%s stderr: %s", t.name, logx.SafeText(line, 500))
		}
	}
}

// wait 回收进程，并让仍在等待的请求失败。
func (t *stdioTransport) wait() {
	defer func() {
		if r := recover(); r != nil {
			logx.Panicf("mcp", t.name+" 进程回收", r)
			t.doneOnce.Do(func() { close(t.done) })
		}
	}()
	err := t.cmd.Wait()
	logx.Eventf("mcp", "%s process exited: %s", t.name, logx.SafeError(err))
	t.pendingMu.Lock()
	t.err = err
	for _, ch := range t.pending {
		select {
		case ch <- jrpcIncoming{Error: &jrpcError{Code: -32603, Message: "MCP 服务器已退出"}}:
		default:
		}
	}
	t.pending = map[string]chan jrpcIncoming{}
	t.pendingMu.Unlock()
	t.doneOnce.Do(func() { close(t.done) })
}

// Close 关闭 stdin 并等待进程退出；超过时限后结束整个进程组，再等一次。
// 当前总是返回 nil。
func (t *stdioTransport) Close() error {
	var err error
	t.closeOnce.Do(func() {
		if t.stdin != nil {
			t.stdin.Close()
		}
		select {
		case <-t.done:
		case <-time.After(2 * time.Second):
			if t.cmd.Process != nil {
				_ = execenv.KillProcessGroup(t.cmd)
			}
			select {
			case <-t.done:
			case <-time.After(2 * time.Second):
			}
		}
	})
	return err
}
