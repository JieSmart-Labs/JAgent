package plugins

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// runningTools 起一个 echo 模式的插件进程并返回工具通道。测试结束时关闭
// 进程。
func runningTools(t *testing.T) (*Process, *Tools) {
	t.Helper()
	plugin := testPlugin(t)
	opts, _ := helperProcess(t, "echo")
	proc := NewProcess(plugin, opts)
	tools := NewTools(proc)
	if err := proc.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = proc.Close() })
	return proc, tools
}

func TestToolsList(t *testing.T) {
	_, tools := runningTools(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	specs, err := tools.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(specs) != 2 {
		t.Fatalf("应过滤掉无名工具，实际 %d 个：%+v", len(specs), specs)
	}
	byName := map[string]bool{}
	for _, spec := range specs {
		byName[spec.Name] = true
	}
	if !byName["echo"] || !byName["fail"] {
		t.Fatalf("工具名应保持插件原名，实际 %+v", specs)
	}
	for _, spec := range specs {
		// 加前缀是 app 层的事，这里不许出现 plugin__。
		if strings.Contains(spec.Name, "__") {
			t.Fatalf("工具名不应带前缀：%q", spec.Name)
		}
		switch spec.Name {
		case "echo":
			if !spec.ReadOnly || spec.Mutating {
				t.Fatalf("echo 应只读：%+v", spec)
			}
			if spec.InputSchema == nil {
				t.Fatal("echo 应保留 inputSchema")
			}
		case "fail":
			if !spec.Mutating {
				t.Fatalf("未标只读的工具应视为会修改：%+v", spec)
			}
			if spec.Description != "Always fails" {
				t.Fatalf("描述 %q", spec.Description)
			}
		}
	}
}

func TestToolsCall(t *testing.T) {
	_, tools := runningTools(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	result := tools.Call(ctx, "echo", `{"text":"hi"}`)
	if result.IsError || !strings.Contains(result.Text, "echo: hi") {
		t.Fatalf("结果 %+v", result)
	}

	failed := tools.Call(ctx, "fail", `{}`)
	if !failed.IsError || failed.Text != "boom" {
		t.Fatalf("失败结果 %+v", failed)
	}
}

func TestToolsCallBadArguments(t *testing.T) {
	_, tools := runningTools(t)
	result := tools.Call(context.Background(), "echo", `{not json`)
	if !result.IsError || !strings.Contains(result.Text, "不是合法 JSON") {
		t.Fatalf("坏参数应作为错误结果返回，实际 %+v", result)
	}
}

func TestToolsCallWhenInactive(t *testing.T) {
	plugin := testPlugin(t)
	proc := NewProcess(plugin, ProcessOptions{})
	tools := NewTools(proc)
	defer proc.Close()
	if _, err := tools.List(context.Background()); err == nil {
		t.Fatal("未运行时拉表应报错")
	}
	result := tools.Call(context.Background(), "echo", `{}`)
	if !result.IsError || !strings.Contains(result.Text, "未运行") {
		t.Fatalf("未运行时调用应报错结果，实际 %+v", result)
	}
}

func TestToolsCallCancelled(t *testing.T) {
	_, tools := runningTools(t)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan bool, 1)
	go func() {
		result := tools.Call(ctx, "slow", `{}`)
		done <- result.IsError
	}()
	// 让请求先到达插件，再取消。
	time.Sleep(100 * time.Millisecond)
	cancel()
	select {
	case isError := <-done:
		if !isError {
			t.Fatal("取消后应返回错误结果")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("取消后调用没有立刻返回")
	}
}

func TestToolsListChangedNotification(t *testing.T) {
	_, tools := runningTools(t)
	got := make(chan struct{}, 1)
	tools.OnToolsChanged(func() { got <- struct{}{} })
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	// notify 工具在应答前发一条 notifications/tools/list_changed。
	_ = tools.Call(ctx, "notify", `{}`)
	select {
	case <-got:
	case <-time.After(3 * time.Second):
		t.Fatal("工具变更通知没有触发回调")
	}
}

func TestToolsListChangedPanicGuard(t *testing.T) {
	_, tools := runningTools(t)
	var calls atomic.Int32
	released := make(chan struct{})
	tools.OnToolsChanged(func() {
		calls.Add(1)
		close(released)
		panic("回调故意崩溃")
	})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = tools.Call(ctx, "notify", `{}`)
	<-released
	// 回调 panic 被守卫吞掉，进程仍然可用。
	result := tools.Call(ctx, "echo", `{"text":"still alive"}`)
	if result.IsError {
		t.Fatalf("回调崩溃后进程应仍可用：%+v", result)
	}
	if calls.Load() != 1 {
		t.Fatalf("回调应执行一次，实际 %d", calls.Load())
	}
}

func TestToolsChangedWithoutCallback(t *testing.T) {
	_, tools := runningTools(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	// 没有回调时通知只记日志，不应影响后续调用。
	_ = tools.Call(ctx, "notify", `{}`)
	tools.OnToolsChanged(nil)
	if result := tools.Call(ctx, "echo", `{"text":"ok"}`); result.IsError {
		t.Fatalf("结果 %+v", result)
	}
}
