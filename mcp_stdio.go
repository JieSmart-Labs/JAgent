package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// The stdio transport launches a server as a child process and exchanges
// newline-delimited JSON-RPC messages on its stdin and stdout. stderr is
// forwarded to the app log, as the spec allows.

// stdioTransport is one child process and its message pump.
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

func newStdioTransport(cfg mcpServerConfig, workspace string, onNotify func(string, json.RawMessage), onRequest func(context.Context, string, json.RawMessage) (any, *jrpcError)) (*stdioTransport, error) {
	command := strings.TrimSpace(cfg.Command)
	if command == "" {
		return nil, errors.New("stdio 服务器缺少 command")
	}
	cmd := exec.Command(command, cfg.Args...)
	cmd.Dir = workspace
	// A GUI launch may leave PATH thin; the shell tool's usual folders help
	// a server started with npx or uvx.
	cmd.Env = append(environWithPath(), mcpEnvList(cfg.Env)...)
	configureProcess(cmd)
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
	go t.readLoop(stdout)
	go t.logStderr(stderr)
	go t.wait()
	return t, nil
}

func (t *stdioTransport) SetVersion(version string) { t.protocolVers = version }

// Request sends one request and waits for its response.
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

// Notify sends a notification, which has no response.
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

// readLoop routes responses, notifications and server requests.
func (t *stdioTransport) readLoop(r io.Reader) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64<<10), 8<<20)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var message jrpcIncoming
		if err := json.Unmarshal([]byte(line), &message); err != nil {
			log.Printf("mcp: %s stdout is not JSON-RPC: %v", t.name, err)
			continue
		}
		t.dispatch(message)
	}
	if err := scanner.Err(); err != nil {
		log.Printf("mcp: %s stdout: %v", t.name, err)
	}
}

// dispatch handles one incoming message without blocking the read loop.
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
		go t.answer(message)
	case message.Method != "":
		if t.onNotify != nil {
			t.onNotify(message.Method, message.Params)
		}
	}
}

// answer runs a server request and writes its response.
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
		log.Printf("mcp: %s answer %s: %v", t.name, message.Method, err)
	}
}

// logStderr forwards the server's stderr to the app log.
func (t *stdioTransport) logStderr(r io.Reader) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 16<<10), 1<<20)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line != "" {
			log.Printf("mcp: %s: %s", t.name, truncateRunes(line, 500))
		}
	}
}

// wait reaps the process and fails whatever was still pending.
func (t *stdioTransport) wait() {
	err := t.cmd.Wait()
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
				_ = killProcessGroup(t.cmd)
			}
			select {
			case <-t.done:
			case <-time.After(2 * time.Second):
			}
		}
	})
	return err
}
