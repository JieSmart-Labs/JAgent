package tool_test

import (
	"context"
	"fmt"
	"sync"
	"testing"

	"jagent/internal/tool"
)

// mkEntry 造一条测试用的工具，名字唯一、执行函数可区分。
func mkEntry(name string, source tool.Source, owner string) tool.Entry {
	return tool.Entry{
		Spec:   tool.Spec{Name: name, Description: name},
		Source: source,
		Owner:  owner,
		Handle: func(context.Context, tool.Input) tool.Result { return tool.Result{Text: name} },
	}
}

// TestRegistryAddDuplicate 检查重名注册报错而不是静默覆盖，以及空名字、
// 空执行函数被拒绝。
func TestRegistryAddDuplicate(t *testing.T) {
	r := tool.NewRegistry()
	if err := r.Add(mkEntry("read_file", tool.SourceBuiltin, "")); err != nil {
		t.Fatalf("first add: %v", err)
	}
	if err := r.Add(mkEntry("read_file", tool.SourcePlugin, "p")); err == nil {
		t.Fatal("duplicate add did not fail")
	}
	if err := r.Add(tool.Entry{Spec: tool.Spec{Name: "x"}, Handle: func(context.Context, tool.Input) tool.Result { return tool.Result{} }}); err != nil {
		t.Fatalf("valid add: %v", err)
	}
	if err := r.Add(tool.Entry{Spec: tool.Spec{}}); err == nil {
		t.Fatal("empty name accepted")
	}
	if err := r.Add(tool.Entry{Spec: tool.Spec{Name: "无执行函数"}}); err == nil {
		t.Fatal("nil handler accepted")
	}
	if got := r.Len(); got != 2 {
		t.Fatalf("len = %d want 2", got)
	}
}

// TestRegistryLookup 检查按名字取到来源与归属者。
func TestRegistryLookup(t *testing.T) {
	r := tool.NewRegistry()
	_ = r.Add(mkEntry("mcp__fs__read", tool.SourceMCP, "fs"))
	e, ok := r.Lookup("mcp__fs__read")
	if !ok || e.Source != tool.SourceMCP || e.Owner != "fs" {
		t.Fatalf("lookup = %+v ok=%v", e, ok)
	}
	if _, ok := r.Lookup("没有这个工具"); ok {
		t.Fatal("unknown name found")
	}
	if e.Handle == nil {
		t.Fatal("handler missing from lookup")
	}
}

// TestRegistryRemoveOwner 检查删除某个归属者只影响它自己。
func TestRegistryRemoveOwner(t *testing.T) {
	r := tool.NewRegistry()
	_ = r.Add(mkEntry("read_file", tool.SourceBuiltin, ""))
	_ = r.Add(mkEntry("mcp__a__one", tool.SourceMCP, "a"))
	_ = r.Add(mkEntry("mcp__a__two", tool.SourceMCP, "a"))
	_ = r.Add(mkEntry("mcp__b__one", tool.SourceMCP, "b"))

	r.RemoveOwner(tool.SourceMCP, "a")
	names := r.Names()
	if len(names) != 2 {
		t.Fatalf("names = %v", names)
	}
	for _, name := range names {
		if name == "mcp__a__one" || name == "mcp__a__two" {
			t.Fatalf("removed owner still listed: %v", names)
		}
	}
	if _, ok := r.Lookup("mcp__b__one"); !ok {
		t.Fatal("other owner was removed")
	}
	// 删不存在的归属者是空操作。
	r.RemoveOwner(tool.SourceMCP, "没有这个服务器")
	if r.Len() != 2 {
		t.Fatalf("len after no-op remove = %d", r.Len())
	}
}

// TestRegistrySpecsOrder 检查输出顺序为内置、MCP、插件，且块内保持注册
// 顺序；计划模式只去掉会修改的工具。
func TestRegistrySpecsOrder(t *testing.T) {
	r := tool.NewRegistry()
	_ = r.Add(mkEntry("read_file", tool.SourceBuiltin, ""))
	bash := mkEntry("bash", tool.SourceBuiltin, "")
	bash.Spec.Mutating = true
	_ = r.Add(bash)
	_ = r.Add(mkEntry("mcp__fs__read", tool.SourceMCP, "fs"))
	_ = r.Add(mkEntry("plugin__p__x", tool.SourcePlugin, "p"))

	var got []string
	for _, spec := range r.Specs(false) {
		got = append(got, spec.Name)
	}
	want := []string{"read_file", "bash", "mcp__fs__read", "plugin__p__x"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("order = %v want %v", got, want)
	}
	planned := r.Specs(true)
	if len(planned) != 3 {
		t.Fatalf("planned = %d", len(planned))
	}
	for _, spec := range planned {
		if spec.Mutating {
			t.Fatalf("plan mode kept %q", spec.Name)
		}
	}
}

// TestRegistryReplaceSource 检查整体替换某个来源：块位置不变、同来源其他
// 归属者保留、与其他来源重名的条目被跳过并返回名字。
func TestRegistryReplaceSource(t *testing.T) {
	r := tool.NewRegistry()
	_ = r.Add(mkEntry("read_file", tool.SourceBuiltin, ""))
	_ = r.Add(mkEntry("mcp__a__one", tool.SourceMCP, "a"))
	_ = r.Add(mkEntry("mcp__b__one", tool.SourceMCP, "b"))
	_ = r.Add(mkEntry("plugin__p__x", tool.SourcePlugin, "p"))

	skipped := r.ReplaceSource(tool.SourceMCP, []tool.Entry{
		mkEntry("mcp__a__new", tool.SourceMCP, "a"),
		mkEntry("read_file", tool.SourceMCP, "a"),    // 与内置重名，跳过
		mkEntry("plugin__p__x", tool.SourceMCP, "b"), // 与插件重名，跳过
	})
	if len(skipped) != 2 {
		t.Fatalf("skipped = %v", skipped)
	}
	var got []string
	for _, spec := range r.Specs(false) {
		got = append(got, spec.Name)
	}
	want := []string{"read_file", "mcp__a__new", "plugin__p__x"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("after replace = %v want %v", got, want)
	}
	// 清空某个来源。
	r.ReplaceSource(tool.SourceMCP, nil)
	if _, ok := r.Lookup("mcp__a__new"); ok {
		t.Fatal("cleared source still registered")
	}
	if r.Len() != 2 {
		t.Fatalf("len = %d", r.Len())
	}
}

// TestRegistryReplaceSourceIdempotent 检查同一集合重复替换不改变状态：宿主
// 可以在每次重建工具表时无条件同步，不必自己判断有没有变化。
func TestRegistryReplaceSourceIdempotent(t *testing.T) {
	r := tool.NewRegistry()
	entries := []tool.Entry{
		mkEntry("mcp__a__one", tool.SourceMCP, "a"),
		mkEntry("mcp__b__one", tool.SourceMCP, "b"),
	}
	r.ReplaceSource(tool.SourceMCP, entries)
	before := r.Specs(false)
	if skipped := r.ReplaceSource(tool.SourceMCP, entries); skipped != nil {
		t.Fatalf("idempotent replace reported skips: %v", skipped)
	}
	if fmt.Sprint(r.Specs(false)) != fmt.Sprint(before) {
		t.Fatalf("specs changed: %v -> %v", before, r.Specs(false))
	}
	// 空到空也是空操作。
	empty := tool.NewRegistry()
	if s := empty.ReplaceSource(tool.SourcePlugin, nil); s != nil {
		t.Fatalf("empty replace = %v", s)
	}
}

// TestRegistryReplaceSourceRebindHandler 检查同一工具换了实现（例如插件
// 进程重启后重新绑定）时替换照常生效，不被「Spec 相同即空操作」挡掉。
func TestRegistryReplaceSourceRebindHandler(t *testing.T) {
	r := tool.NewRegistry()
	first := mkEntry("mcp__a__one", tool.SourceMCP, "a")
	r.ReplaceSource(tool.SourceMCP, []tool.Entry{first})
	second := first
	second.Handle = func(context.Context, tool.Input) tool.Result { return tool.Result{Text: "rebound"} }
	r.ReplaceSource(tool.SourceMCP, []tool.Entry{second})
	entry, ok := r.Lookup("mcp__a__one")
	if !ok {
		t.Fatal("tool disappeared")
	}
	if got := entry.Handle(context.Background(), tool.Input{}); got.Text != "rebound" {
		t.Fatalf("handler not rebound: %+v", got)
	}
	// 空执行函数在替换时被跳过而不是注册进去。
	if skipped := r.ReplaceSource(tool.SourceMCP, []tool.Entry{{Spec: tool.Spec{Name: "mcp__a__two"}, Source: tool.SourceMCP, Owner: "a"}}); len(skipped) != 1 || skipped[0] != "mcp__a__two" {
		t.Fatalf("nil handler entry not skipped: %v", skipped)
	}
}

// TestRegistryConcurrentReads 在 -race 下检查读侧与写侧并发安全。
func TestRegistryConcurrentReads(t *testing.T) {
	r := tool.NewRegistry()
	_ = r.Add(mkEntry("read_file", tool.SourceBuiltin, ""))

	var wg sync.WaitGroup
	stop := make(chan struct{})
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				r.Specs(false)
				r.Specs(true)
				r.Lookup("read_file")
				r.Names()
				r.Len()
			}
		}()
	}
	for i := 0; i < 50; i++ {
		owner := fmt.Sprintf("srv%d", i%3)
		r.ReplaceSource(tool.SourceMCP, []tool.Entry{
			mkEntry(fmt.Sprintf("mcp__%s__t%d", owner, i), tool.SourceMCP, owner),
		})
		r.RemoveOwner(tool.SourceMCP, owner)
	}
	close(stop)
	wg.Wait()
	if r.Len() != 1 {
		t.Fatalf("final len = %d", r.Len())
	}
}

// TestSourceString 检查来源的中文名。
func TestSourceString(t *testing.T) {
	cases := map[tool.Source]string{
		tool.SourceBuiltin: "内置",
		tool.SourceMCP:     "MCP",
		tool.SourcePlugin:  "插件",
		tool.Source(99):    "未知",
	}
	for src, want := range cases {
		if got := src.String(); got != want {
			t.Errorf("%d = %q want %q", src, got, want)
		}
	}
}
