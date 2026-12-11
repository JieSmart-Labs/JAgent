package tool

import (
	"context"
	"fmt"
	"reflect"
	"sync"

	"jagent/internal/chat"
	"jagent/internal/skills"
)

// 注册表是工具目录的唯一来源：内置工具在启动时注册，MCP 服务器与插件在
// 各自的工具列表变化时按来源整体替换。模型看到的 Spec、审批用的风险分类
// 与真正执行的函数都从这里取，宿主不再维护第二份清单。
//
// 并发模型：写侧只在主线程或 MCP/插件的回调线程上按来源替换，读侧取到
// 副本后不再持有锁；Registry 自己用读写锁保证两者互不撕裂。

// Source 标记一个工具条目来自哪里。排序按常量值：内置在前，MCP 居中，
// 插件在后，与 /tools 的输出顺序一致。
type Source int

const (
	// SourceBuiltin 是应用自带的工具。
	SourceBuiltin Source = iota
	// SourceMCP 是 MCP 服务器提供的工具，Owner 是服务器名。
	SourceMCP
	// SourcePlugin 是插件进程提供的工具，Owner 是插件名。
	SourcePlugin
)

// String 返回来源的中文名，供日志与诊断使用。
func (s Source) String() string {
	switch s {
	case SourceBuiltin:
		return "内置"
	case SourceMCP:
		return "MCP"
	case SourcePlugin:
		return "插件"
	}
	return "未知"
}

// Input 是一次工具调用的输入。Call 是模型给出的调用；Skills 是本轮开始时
// 捕获的技能快照，只有 skill 工具读取它，其余工具忽略。
type Input struct {
	Call   *chat.ToolCall
	Skills []skills.Skill
}

// Handler 执行一次调用并返回结果。实现必须尊重 ctx 的取消，并把运行失败
// 作为 Result{IsError: true} 返回而不是让整个回合失败。
type Handler func(ctx context.Context, in Input) Result

// Entry 是注册表里的一条工具：模型看到的 Spec、来源、归属者与执行函数。
// 内置工具的 Owner 为空。
type Entry struct {
	Spec   Spec
	Source Source
	Owner  string
	Handle Handler
}

// regBlock 是一组同源同归属的工具，注册表按块的顺序输出 Spec。按块存是
// 为了让「整体替换某个 MCP 服务器或插件的工具」不改变其他来源的位置。
type regBlock struct {
	source  Source
	owner   string
	entries []Entry
}

// Registry 保存宿主当前可用的全部工具。零值不可用，用 NewRegistry 构造。
type Registry struct {
	mu     sync.RWMutex
	blocks []regBlock
	byName map[string]Entry
}

// NewRegistry 构造一个空注册表。
func NewRegistry() *Registry {
	return &Registry{byName: map[string]Entry{}}
}

// Add 追加一条工具。名字为空、缺少执行函数或与已注册工具重名时返回错误，
// 不静默覆盖。
func (r *Registry) Add(e Entry) error {
	if e.Spec.Name == "" {
		return fmt.Errorf("工具名不能为空")
	}
	if e.Handle == nil {
		return fmt.Errorf("工具 %s 缺少执行函数", e.Spec.Name)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.byName[e.Spec.Name]; exists {
		return fmt.Errorf("工具 %s 已注册", e.Spec.Name)
	}
	i := r.blockIndex(e.Source, e.Owner)
	if i < 0 {
		i = insertPointIn(r.blocks, e.Source)
		blocks := make([]regBlock, 0, len(r.blocks)+1)
		blocks = append(blocks, r.blocks[:i]...)
		blocks = append(blocks, regBlock{source: e.Source, owner: e.Owner})
		blocks = append(blocks, r.blocks[i:]...)
		r.blocks = blocks
	}
	r.blocks[i].entries = append(r.blocks[i].entries, e)
	r.reindex()
	return nil
}

// ReplaceSource 用 entries 替换某个来源的全部工具，按 Owner 分组并保持组内
// 顺序。新集合与现有集合相同时什么都不做，因此调用方可以每次构建工具表时
// 顺手同步，不必自己判断有没有变化。
//
// 与其他来源重名的条目被跳过，返回它们的名字供调用方记日志；新集合内部的
// 重名只保留第一条。
func (r *Registry) ReplaceSource(source Source, entries []Entry) []string {
	r.mu.Lock()
	defer r.mu.Unlock()

	var current []Spec
	var currentPtrs []uintptr
	kept := make([]regBlock, 0, len(r.blocks))
	for _, b := range r.blocks {
		if b.source == source {
			for _, e := range b.entries {
				current = append(current, e.Spec)
				currentPtrs = append(currentPtrs, handlerPtr(e.Handle))
			}
			continue
		}
		kept = append(kept, b)
	}
	next := make([]Spec, 0, len(entries))
	nextPtrs := make([]uintptr, 0, len(entries))
	for _, e := range entries {
		next = append(next, e.Spec)
		nextPtrs = append(nextPtrs, handlerPtr(e.Handle))
	}
	if len(current) == 0 && len(next) == 0 {
		return nil
	}
	if reflect.DeepEqual(current, next) && reflect.DeepEqual(currentPtrs, nextPtrs) {
		return nil
	}

	taken := make(map[string]bool, len(r.byName))
	for _, b := range kept {
		for _, e := range b.entries {
			taken[e.Spec.Name] = true
		}
	}
	var skipped []string
	var groups []regBlock
	groupIndex := map[string]int{}
	for _, e := range entries {
		if e.Handle == nil || e.Spec.Name == "" || taken[e.Spec.Name] {
			skipped = append(skipped, e.Spec.Name)
			continue
		}
		taken[e.Spec.Name] = true
		key := e.Owner
		if i, ok := groupIndex[key]; ok {
			groups[i].entries = append(groups[i].entries, e)
			continue
		}
		groupIndex[key] = len(groups)
		groups = append(groups, regBlock{source: source, owner: e.Owner, entries: []Entry{e}})
	}

	at := insertPointIn(kept, source)
	merged := make([]regBlock, 0, len(kept)+len(groups))
	merged = append(merged, kept[:at]...)
	merged = append(merged, groups...)
	merged = append(merged, kept[at:]...)
	r.blocks = merged
	r.reindex()
	return skipped
}

// RemoveOwner 删除某个来源下某个归属者的全部工具；其余来源与归属者不受
// 影响。找不到时什么也不做。
func (r *Registry) RemoveOwner(source Source, owner string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	kept := make([]regBlock, 0, len(r.blocks))
	for _, b := range r.blocks {
		if b.source == source && b.owner == owner {
			continue
		}
		kept = append(kept, b)
	}
	r.blocks = kept
	r.reindex()
}

// Lookup 按名字取一条工具。
func (r *Registry) Lookup(name string) (Entry, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	e, ok := r.byName[name]
	return e, ok
}

// Specs 返回工具目录的副本，顺序为内置、MCP、插件，块内保持注册顺序。
// planMode 为真时去掉会修改内容或运行命令的工具。
func (r *Registry) Specs(planMode bool) []Spec {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []Spec
	for _, b := range r.blocks {
		for _, e := range b.entries {
			if planMode && e.Spec.Mutating {
				continue
			}
			out = append(out, e.Spec)
		}
	}
	return out
}

// Len 返回已注册工具的数量。
func (r *Registry) Len() int {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return len(r.byName)
}

// Names 返回已注册工具的名字，顺序与 Specs 相同。调用方拿到的是副本。
func (r *Registry) Names() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]string, 0, len(r.byName))
	for _, b := range r.blocks {
		for _, e := range b.entries {
			out = append(out, e.Spec.Name)
		}
	}
	return out
}

// blockIndex 找到某个来源与归属者的块下标，没有时返回 -1。
func (r *Registry) blockIndex(source Source, owner string) int {
	for i, b := range r.blocks {
		if b.source == source && b.owner == owner {
			return i
		}
	}
	return -1
}

// insertPointIn 返回某个来源的块应当插入的位置：同来源的块之后、更大来源的
// 块之前。这样替换一个 MCP 服务器不会把它的工具挪到插件工具后面。
func insertPointIn(blocks []regBlock, source Source) int {
	at := 0
	for i, b := range blocks {
		if b.source <= source {
			at = i + 1
		}
	}
	return at
}

// reindex 用当前块重建名字索引，写侧每次改动后调用。工具数量在几十这个
// 量级，整体重建比维护增量索引更难写错。
func (r *Registry) reindex() {
	index := make(map[string]Entry, len(r.byName))
	for _, b := range r.blocks {
		for _, e := range b.entries {
			index[e.Spec.Name] = e
		}
	}
	r.byName = index
}

// handlerPtr 返回执行函数的代码地址，让 ReplaceSource 能识别「同一工具换了
// 实现」（例如插件进程重启后重新绑定）并照常替换。nil 函数返回 0。
func handlerPtr(h Handler) uintptr {
	if h == nil {
		return 0
	}
	return reflect.ValueOf(h).Pointer()
}
