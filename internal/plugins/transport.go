package plugins

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"jagent/internal/execenv"
	"jagent/internal/logx"
)

// Transport 是一条换行分隔的 JSON-RPC 2.0 连接：宿主往插件 stdin 写，从
// 插件 stdout 读。同一形态既用于真实子进程，也用于测试里的内存管道。
//
// 并发安全：Request 与 Notify 可以被多个 goroutine 同时调用，写一侧串行。
// 连接关闭后所有等待中的请求立刻失败，不会挂到超时。零值不可用。
type Transport struct {
	name string

	// 进程模式下由本传输负责回收进程；内存管道模式为 nil。
	cmd *exec.Cmd
	// out 是写向插件的一端；启动后不再变更，关闭由 closed 标记判断。
	out io.WriteCloser
	// closed 在 Close 后为真，此后写入直接报错。
	closed atomic.Bool
	// stream 是内存管道模式的连接，Close 时关闭对端。
	stream io.Closer

	writeMu sync.Mutex

	pendingMu sync.Mutex
	pending   map[string]chan rpcMessage
	nextID    int64
	err       error

	done     chan struct{}
	doneOnce sync.Once

	closeOnce sync.Once

	onNotify  notifyHandler
	onRequest requestHandler
}

// rpcError 是 JSON-RPC 2.0 的错误对象。
type rpcError struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

// Error 返回错误对象里的说明文字；没有 message 时退回错误码。
func (e *rpcError) Error() string {
	if e == nil {
		return ""
	}
	if e.Message != "" {
		return e.Message
	}
	return fmt.Sprintf("JSON-RPC 错误 %d", e.Code)
}

// rpcMessage 是插件发来的任意一条消息：响应、请求或通知，用有没有
// Method 与 ID 区分。
type rpcMessage struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

// notifyHandler 接收插件发来的通知；可以是 nil。
type notifyHandler func(method string, params json.RawMessage)

// requestHandler 执行插件向宿主发起的请求，返回结果或错误对象；nil 表示
// 宿主不支持任何插件请求。
type requestHandler func(ctx context.Context, method string, params json.RawMessage) (any, *rpcError)

// guard 是后台循环的 panic 守卫。循环崩掉后这条连接已经不可用，所以除
// 记录外还要像 wait 那样让等待中的请求立刻失败，而不是挂到超时。
func (t *Transport) guard(what string) {
	r := recover()
	if r == nil {
		return
	}
	logx.Panicf("plugin", t.name+" "+what, r)
	t.fail(fmt.Errorf("插件 %s 内部错误：%v", t.name, r))
}

// newProcessTransport 启动一个已经配置好目录、环境与进程组的命令，在其
// stdin/stdout 上交换消息。stderr 只在 JAGENT_LOG_MCP_STDERR=1 时写日志，
// 默认丢弃：插件输出可能包含用户数据或凭据。
func newProcessTransport(name string, cmd *exec.Cmd, onNotify notifyHandler, onRequest requestHandler) (*Transport, error) {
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
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("启动插件进程：%w", err)
	}
	t := &Transport{
		name:      name,
		cmd:       cmd,
		out:       stdin,
		pending:   map[string]chan rpcMessage{},
		done:      make(chan struct{}),
		onNotify:  onNotify,
		onRequest: onRequest,
	}
	logx.Noticef("plugin", "%s process started pid=%d", name, cmd.Process.Pid)
	go t.readLoop(stdout)
	go t.logStderr(stderr)
	go t.wait()
	return t, nil
}

// newStreamTransport 在一条现成的内存管道上建立传输，供测试使用；它
// 不启动进程，Close 只关闭管道。
func newStreamTransport(name string, stream io.ReadWriteCloser, onNotify notifyHandler, onRequest requestHandler) *Transport {
	t := &Transport{
		name:      name,
		out:       stream,
		stream:    stream,
		pending:   map[string]chan rpcMessage{},
		done:      make(chan struct{}),
		onNotify:  onNotify,
		onRequest: onRequest,
	}
	go t.readLoop(stream)
	return t
}

// Request 发送一次请求并等待对应响应。ctx 取消时向插件发一条
// notifications/cancelled 并立刻返回 ctx.Err()，同时把自己从待答表里摘掉。
func (t *Transport) Request(ctx context.Context, method string, params any, out any) error {
	t.pendingMu.Lock()
	t.nextID++
	id := t.nextID
	key := strconv.FormatInt(id, 10)
	ch := make(chan rpcMessage, 1)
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
				return fmt.Errorf("解析插件响应：%w", err)
			}
		}
		return nil
	case <-ctx.Done():
		// 取消通知异步发出：等待方必须立刻返回，不能因为对端暂时不读
		// stdin 而卡在写操作上。发不出去只说明连接已断，记一行即可。
		reqID := id
		go func() {
			defer func() {
				if r := recover(); r != nil {
					logx.Panicf("plugin", t.name+" 发送取消通知", r)
				}
			}()
			if err := t.Notify(context.Background(), "notifications/cancelled", map[string]any{
				"requestId": reqID,
				"reason":    "cancelled by caller",
			}); err != nil {
				logx.Verbosef("plugin", "%s send cancellation: %s", t.name, logx.SafeError(err))
			}
		}()
		return ctx.Err()
	case <-t.done:
		if err := t.Err(); err != nil {
			return err
		}
		return errors.New("插件进程已退出")
	}
}

// Notify 发送一条通知；通知没有响应。
func (t *Transport) Notify(_ context.Context, method string, params any) error {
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

// Done 在连接不可用后关闭，用作退出信号。
func (t *Transport) Done() <-chan struct{} { return t.done }

// Err 返回连接结束的原因；仍在运行时为 nil。
func (t *Transport) Err() error {
	t.pendingMu.Lock()
	defer t.pendingMu.Unlock()
	return t.err
}

// pendingCount 报告仍在等待响应的请求数，供测试检查取消后没有泄漏。
func (t *Transport) pendingCount() int {
	t.pendingMu.Lock()
	defer t.pendingMu.Unlock()
	return len(t.pending)
}

// write 加锁写一行 JSON-RPC 消息。
func (t *Transport) write(body []byte) error {
	t.writeMu.Lock()
	defer t.writeMu.Unlock()
	if t.closed.Load() || t.out == nil {
		return errors.New("插件连接已关闭")
	}
	if _, err := t.out.Write(append(body, '\n')); err != nil {
		return err
	}
	return nil
}

// readLoop 读插件 stdout，把响应、请求与通知分流。
func (t *Transport) readLoop(r io.Reader) {
	defer t.guard("读取循环")
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64<<10), 8<<20)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var message rpcMessage
		if err := json.Unmarshal([]byte(line), &message); err != nil {
			// 只记"不是 JSON"，不记内容：插件的标准输出可能带用户数据。
			logx.Warnf("plugin", "%s stdout is not JSON-RPC", t.name)
			continue
		}
		t.dispatch(message)
	}
	if err := scanner.Err(); err != nil {
		logx.Warnf("plugin", "%s stdout: %s", t.name, logx.SafeError(err))
	}
	// 读到 EOF 说明对端不再说话；让等待中的请求立刻失败，而不是挂到超时。
	// 进程模式下 wait 可能先一步记录退出原因，后者不覆盖前者。
	t.fail(errors.New("插件连接已关闭"))
}

// dispatch 处理一条消息，不阻塞读取循环。
func (t *Transport) dispatch(message rpcMessage) {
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
					logx.Panicf("plugin", t.name+" 应答插件请求", r)
				}
			}()
			t.answer(message)
		}()
	case message.Method != "":
		if t.onNotify != nil {
			t.onNotify(message.Method, message.Params)
		} else {
			logx.Verbosef("plugin", "%s notification %s ignored", t.name, message.Method)
		}
	}
}

// answer 执行插件向宿主发起的请求并写回响应。
func (t *Transport) answer(message rpcMessage) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var result any
	var rpcErr *rpcError
	if t.onRequest != nil {
		result, rpcErr = t.onRequest(ctx, message.Method, message.Params)
	} else {
		rpcErr = &rpcError{Code: -32601, Message: "不支持 " + message.Method}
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
		logx.Warnf("plugin", "%s answer %s: %s", t.name, message.Method, logx.SafeError(err))
	}
}

// logStderr 把插件的 stderr 写进日志；需 JAGENT_LOG_MCP_STDERR=1 显式开启，
// 与 MCP 共用同一个开关。
func (t *Transport) logStderr(r io.Reader) {
	defer t.guard("stderr 读取")
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 16<<10), 1<<20)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line != "" && logx.MCPStderrEnabled() {
			logx.Debugf("plugin", "%s stderr: %s", t.name, logx.SafeText(line, 500))
		}
	}
}

// wait 回收进程，并让仍在等待的请求失败。
func (t *Transport) wait() {
	defer func() {
		if r := recover(); r != nil {
			logx.Panicf("plugin", t.name+" 进程回收", r)
			t.fail(fmt.Errorf("插件 %s 内部错误：%v", t.name, r))
		}
	}()
	err := t.cmd.Wait()
	logx.Eventf("plugin", "%s process exited: %s", t.name, logx.SafeError(err))
	if err != nil {
		t.fail(fmt.Errorf("插件 %s 已退出：%w", t.name, err))
	} else {
		t.fail(fmt.Errorf("插件 %s 已退出", t.name))
	}
}

// fail 记录连接结束的原因，唤醒所有等待中的请求，并关闭 Done。
func (t *Transport) fail(err error) {
	t.pendingMu.Lock()
	if t.err == nil {
		t.err = err
	}
	for _, ch := range t.pending {
		select {
		case ch <- rpcMessage{Error: &rpcError{Code: -32603, Message: err.Error()}}:
		default:
		}
	}
	t.pending = map[string]chan rpcMessage{}
	t.pendingMu.Unlock()
	t.doneOnce.Do(func() { close(t.done) })
}

// Close 关闭写端并回收进程：先等它自己退出，超时后结束整个进程组。重复
// 调用返回 nil。
//
// 关闭不先抢写锁：一次写入可能正卡在满管道上，抢锁会把 Close 一起拖住。
// 关闭管道会让那次写入立刻返回，再交给 wait 收尾。
func (t *Transport) Close() error {
	t.closeOnce.Do(func() {
		t.closed.Store(true)
		if t.out != nil {
			_ = t.out.Close()
		}
		if t.cmd != nil {
			select {
			case <-t.done:
			case <-time.After(2 * time.Second):
				if err := execenv.KillProcessGroup(t.cmd); err != nil {
					logx.Warnf("plugin", "%s kill process group: %s", t.name, logx.SafeError(err))
				}
				select {
				case <-t.done:
				case <-time.After(2 * time.Second):
				}
			}
		} else if t.stream != nil {
			_ = t.stream.Close()
		}
		t.fail(errors.New("插件连接已关闭"))
	})
	return nil
}

// rpcIDKey 规范化请求 ID，使插件无论以数字还是字符串回显都能匹配到对应
// 响应。
func rpcIDKey(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return strings.TrimSpace(string(raw))
	}
	switch v := value.(type) {
	case float64:
		return strconv.FormatInt(int64(v), 10)
	case string:
		return v
	}
	return strings.TrimSpace(string(raw))
}
