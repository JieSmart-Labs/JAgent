package app

import (
	"strings"
	"testing"
)

// guardedRun 用 Guard 包住 fn，返回 panic 是否被拦下。
func guardedRun(a *App, fn func()) (escaped bool) {
	defer func() { escaped = recover() != nil }()
	func() {
		defer a.Guard("test", "测试工作")()
		fn()
	}()
	return false
}

// TestGuardRecoversPanic 验证被 Guard 包住的 panic 不外泄，并留下可见摘要：
// 后台 goroutine 里漏掉这一层，整个应用会直接退出。
func TestGuardRecoversPanic(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	a := NewApp()
	if guardedRun(a, func() { panic("boom") }) {
		t.Fatal("panic escaped the guard")
	}
	if !strings.Contains(a.Fault, "boom") {
		t.Fatalf("Fault = %q, want it to mention the panic value", a.Fault)
	}
	if a.FaultAt.IsZero() {
		t.Fatal("FaultAt should be recorded")
	}
}

// TestGuardLeavesHealthyWorkAlone 验证正常返回时不设故障。
func TestGuardLeavesHealthyWorkAlone(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	a := NewApp()
	guardedRun(a, func() {})
	if a.Fault != "" {
		t.Fatalf("Fault = %q, want empty", a.Fault)
	}
}

// TestGuardTurnFinishesReply 验证回合循环 panic 后回复按失败收尾，busy 被
// 清掉：这是输入卡从“停止”回到“发送”的前提。
func TestGuardTurnFinishesReply(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	a := NewApp()
	a.Chat = NewConversation()
	user := a.Chat.Add(ChatUser, "你好", ChatDone)
	assistant := a.Chat.Add(ChatAssistant, "", ChatStreaming)
	a.Busy, a.Stopping = true, false
	a.ChatEpoch = 1

	func() {
		defer a.guardTurn(1, assistant)()
		panic("tool loop exploded")
	}()

	if a.Busy {
		t.Fatal("busy should be cleared after a panicking turn")
	}
	if assistant.Status != ChatFailed {
		t.Fatalf("assistant status = %v, want failed", assistant.Status)
	}
	if !strings.Contains(assistant.Error, "内部错误") {
		t.Fatalf("assistant error = %q", assistant.Error)
	}
	if user.Status != ChatDone {
		t.Fatalf("user message should be untouched, got %v", user.Status)
	}
}

// TestCacheSilentAfterRepeatedZeroUsage 验证同一端点连续多次不回报缓存时置
// CacheSilent，让用量卡能说明原因；有一次命中就撤销。
func TestCacheSilentAfterRepeatedZeroUsage(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	a := NewApp()
	zero := UsageInfo{InputTokens: 1000}
	for i := 0; i < cacheSilentRounds; i++ {
		a.observeCache(ProtocolAnthropicMessages, "p", "m", zero)
	}
	if !a.CacheSilent {
		t.Fatalf("CacheSilent should be set after %d zero-cache requests", cacheSilentRounds)
	}
	if a.LastRequestInput != 1000 {
		t.Fatalf("LastRequestInput = %d, want 1000", a.LastRequestInput)
	}
	a.observeCache(ProtocolAnthropicMessages, "p", "m", UsageInfo{InputTokens: 10, CacheReadTokens: 900})
	if a.CacheSilent {
		t.Fatal("a cache hit should clear CacheSilent")
	}
}

// TestCacheSilentStaysOffBeforeThreshold 验证只差一次时不提前下结论。
func TestCacheSilentStaysOffBeforeThreshold(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	a := NewApp()
	for i := 0; i < cacheSilentRounds-1; i++ {
		a.observeCache(ProtocolAnthropicMessages, "p", "m", UsageInfo{InputTokens: 1000})
	}
	if a.CacheSilent {
		t.Fatalf("CacheSilent set before %d requests", cacheSilentRounds)
	}
}

// TestCacheSilentIgnoresOtherProtocols 验证 OpenAI 协议不参与判定：它不带
// 显式缓存标记，命中为 0 不代表端点有问题。
func TestCacheSilentIgnoresOtherProtocols(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	a := NewApp()
	for i := 0; i < cacheSilentRounds+2; i++ {
		a.observeCache(ProtocolOpenAIChat, "p", "m", UsageInfo{InputTokens: 1000})
	}
	if a.CacheSilent {
		t.Fatal("OpenAI protocol should not trigger CacheSilent")
	}
}

// TestCacheProbeResetsOnModelSwitch 验证换端点时重新计数，不把前一个端点的
// 零命中算到新端点上。
func TestCacheProbeResetsOnModelSwitch(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	a := NewApp()
	zero := UsageInfo{InputTokens: 100}
	a.observeCache(ProtocolAnthropicMessages, "p", "m1", zero)
	a.observeCache(ProtocolAnthropicMessages, "p", "m2", zero)
	if a.CacheSilent {
		t.Fatal("switching models should restart the count")
	}
}

// TestContextPercentUsesLastRequestInput 验证圆环按最近一次请求的输入占模型
// 窗口的比例显示，而不是一直为 0。
func TestContextPercentUsesLastRequestInput(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	a := NewApp()
	a.Providers = []ProviderConfig{{
		Name:     "Test",
		ID:       "test",
		Protocol: ProtocolAnthropicMessages,
		Models:   []ModelConfig{{Name: "M", ID: "m", Context: 100000}},
	}}
	a.Model = 0
	a.LastRequestInput = 25000
	if got := a.ContextPercent(); got != 25 {
		t.Fatalf("ContextPercent = %d, want 25", got)
	}
	a.LastRequestInput = 400000
	if got := a.ContextPercent(); got != 100 {
		t.Fatalf("ContextPercent = %d, want it clamped to 100", got)
	}
}
