package plugins

import (
	"fmt"
	"strings"
	"sync"
)

// 授权拒绝码。宿主把这两个值交给插件进程，插件据此判断该去改清单还是去
// 请用户批准；日志与界面也只按码分支，不在文案上匹配。
const (
	// GrantNotDeclared 表示清单里没有声明这个 grant，宿主永远不开放。白名单
	// 之外的自称通道同样归到这一类。
	GrantNotDeclared = "grant_not_declared"
	// GrantNotApproved 表示清单声明了，但用户还没有批准或者已经撤销。
	GrantNotApproved = "grant_not_approved"
)

// GrantDenial 描述一次授权拒绝：哪个插件、哪个 grant、卡在哪一层。它是
// Authorize 唯一的失败形态，调用方可以用 errors.As 取出结构化字段，也可以
// 直接看文案。
type GrantDenial struct {
	// Plugin 是插件名，取自 Manifest.Name。
	Plugin string
	// Grant 是请求的通道名。它可能不在 GrantList 里，此时 Declared 恒为
	// false。
	Grant string
	// Declared 报告清单里是否声明了这个 grant。false 表示卡在声明层，
	// true 表示声明了但没批准。
	Declared bool
}

// Error 返回可直接展示给用户的中文原因。未知通道、未声明、未批准三种情况
// 分开措辞：前两种都拒绝，但用户需要知道是插件写错了清单还是没拿到同意。
func (d GrantDenial) Error() string {
	switch {
	case !validGrant(d.Grant):
		return fmt.Sprintf("插件 %s 请求未知通道 %q，宿主只开放 %s",
			d.Plugin, d.Grant, strings.Join(GrantList, "、"))
	case !d.Declared:
		return fmt.Sprintf("插件 %s 未声明 %s，宿主不开放该通道", d.Plugin, d.Grant)
	default:
		return fmt.Sprintf("插件 %s 的 %s 通道还没有得到你的批准", d.Plugin, d.Grant)
	}
}

// Code 返回稳定的拒绝码，取值是 GrantNotDeclared 或 GrantNotApproved。
func (d GrantDenial) Code() string {
	if !d.Declared {
		return GrantNotDeclared
	}
	return GrantNotApproved
}

// Grants 保存运行时批准状态，按「插件名 + grant」两维记录。声明层不在这里
// 判断：清单说没有就是没有，批准表再多也不能绕开，判定统一在 Authorize。
//
// 零值不可用，必须用 NewGrants 构造：零值的批准表是 nil map，读与撤销都
// 安全（一律未批准），但 Set(true) 会写 nil map 而 panic。并发安全：所有
// 方法都可以被多个 goroutine 同时调用。
//
// Authorize 先读清单再读批准表，两次读取之间批准状态可能被撤销：这只可能把
// 放行变成拒绝，不会把拒绝误判成放行；反过来，撤销之后已经在执行的那次
// 访问不会被追回，下一次访问才会被拒。
type Grants struct {
	mu       sync.RWMutex
	approved map[string]map[string]bool
}

// NewGrants 返回一个空的批准表；任何插件的任何通道都默认未批准。
func NewGrants() *Grants {
	return &Grants{approved: make(map[string]map[string]bool)}
}

// Set 记录一个插件对某个 grant 的批准结果。allowed 为 false 是撤销：已有
// 记录会被改成 false 而不是删除，这样调用方仍能区分「用户拒绝过」与「还
// 没问过」，E3 的弹框靠这个决定要不要再问。从未记录过的插件被撤销时什么
// 也不写，避免为拒绝凭空建表。
//
// 它不校验 grant 是否在白名单内：记录下来的越界名字不会让 Authorize 放行。
func (g *Grants) Set(plugin, grant string, allowed bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	per := g.approved[plugin]
	if !allowed {
		if per != nil {
			per[grant] = false
		}
		return
	}
	if per == nil {
		per = make(map[string]bool)
		g.approved[plugin] = per
	}
	per[grant] = true
}

// Approved 报告某个插件的某个 grant 此刻是否已批准。未知插件、未记录的
// grant、被撤销的 grant 都返回 false。
func (g *Grants) Approved(plugin, grant string) bool {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.approved[plugin][grant]
}

// RevokeAll 丢弃一个插件的全部批准记录，插件被禁用、卸载或改名时调用。
// 之后该插件要重新走一遍授权，旧记录不会随同名清单复活。
func (g *Grants) RevokeAll(plugin string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.approved, plugin)
}

// Authorize 判定一次通道访问，先看声明层再看批准层：清单里没有这个 grant
// 直接拒绝，不受批准表影响；声明了再看用户是否同意。通过时返回 nil，否则
// 返回 *GrantDenial。
//
// 声明层不通过返回的是拒绝而不是空结果：插件改清单后必须重新取得信任，
// 不能因为旧批准记录还在就悄悄放行（spec 第 9 节第 2 条）。
//
// 清单是外部数据，解析时保留了原样，所以这里的比对会先 TrimSpace。
func (g *Grants) Authorize(m Manifest, grant string) error {
	grant = strings.TrimSpace(grant)
	declared := false
	if validGrant(grant) {
		for _, item := range m.Grants {
			if strings.TrimSpace(item) == grant {
				declared = true
				break
			}
		}
	}
	if !declared {
		return &GrantDenial{Plugin: m.Name, Grant: grant}
	}
	if !g.Approved(m.Name, grant) {
		return &GrantDenial{Plugin: m.Name, Grant: grant, Declared: true}
	}
	return nil
}
