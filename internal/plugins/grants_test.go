package plugins

import (
	"errors"
	"strings"
	"sync"
	"testing"
)

func TestGrantDenialCodeAndMessage(t *testing.T) {
	cases := []struct {
		name     string
		denial   GrantDenial
		wantCode string
		wantText []string
	}{
		{
			name:     "未声明",
			denial:   GrantDenial{Plugin: "demo", Grant: GrantSessionsRead},
			wantCode: GrantNotDeclared,
			wantText: []string{"demo", GrantSessionsRead, "未声明"},
		},
		{
			name:     "声明未批准",
			denial:   GrantDenial{Plugin: "demo", Grant: GrantSessionsWrite, Declared: true},
			wantCode: GrantNotApproved,
			wantText: []string{"demo", GrantSessionsWrite, "批准"},
		},
		{
			name:     "未知通道",
			denial:   GrantDenial{Plugin: "demo", Grant: "network"},
			wantCode: GrantNotDeclared,
			wantText: []string{"demo", "network", "未知通道"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.denial.Code(); got != tc.wantCode {
				t.Fatalf("Code() = %q，想要 %q", got, tc.wantCode)
			}
			msg := tc.denial.Error()
			for _, want := range tc.wantText {
				if !strings.Contains(msg, want) {
					t.Fatalf("Error() = %q，缺少 %q", msg, want)
				}
			}
		})
	}
}

func TestGrantsAuthorize(t *testing.T) {
	manifest := Manifest{
		Name:   "demo",
		Grants: []string{GrantSessionsRead, "  " + GrantNotifications + " "},
	}
	cases := []struct {
		name     string
		manifest Manifest
		grant    string
		approve  []string
		wantCode string // 空表示放行
	}{
		{
			name:     "未声明直接拒绝",
			manifest: manifest,
			grant:    GrantSessionsWrite,
			approve:  []string{GrantSessionsWrite},
			wantCode: GrantNotDeclared,
		},
		{
			name:     "未知通道即使批准也拒绝",
			manifest: manifest,
			grant:    "network",
			approve:  []string{"network"},
			wantCode: GrantNotDeclared,
		},
		{
			name:     "声明未批准",
			manifest: manifest,
			grant:    GrantSessionsRead,
			wantCode: GrantNotApproved,
		},
		{
			name:     "声明且批准",
			manifest: manifest,
			grant:    GrantSessionsRead,
			approve:  []string{GrantSessionsRead},
		},
		{
			name:     "清单里的空白被容忍",
			manifest: manifest,
			grant:    GrantNotifications,
			approve:  []string{GrantNotifications},
		},
		{
			name:     "请求名两端空白被裁剪",
			manifest: manifest,
			grant:    " " + GrantSessionsRead + "\t",
			approve:  []string{GrantSessionsRead},
		},
		{
			name:     "没有清单声明就没有通道",
			manifest: Manifest{Name: "demo"},
			grant:    GrantNotifications,
			approve:  []string{GrantNotifications},
			wantCode: GrantNotDeclared,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g := NewGrants()
			for _, grant := range tc.approve {
				g.Set(tc.manifest.Name, grant, true)
			}
			err := g.Authorize(tc.manifest, tc.grant)
			if tc.wantCode == "" {
				if err != nil {
					t.Fatalf("Authorize 返回 %v，想要放行", err)
				}
				return
			}
			if err == nil {
				t.Fatal("Authorize 放行了，想要拒绝")
			}
			var denial *GrantDenial
			if !errors.As(err, &denial) {
				t.Fatalf("错误类型是 %T，想要 *GrantDenial", err)
			}
			if denial.Code() != tc.wantCode {
				t.Fatalf("Code() = %q，想要 %q", denial.Code(), tc.wantCode)
			}
			if denial.Plugin != tc.manifest.Name {
				t.Fatalf("Plugin = %q，想要 %q", denial.Plugin, tc.manifest.Name)
			}
		})
	}
}

func TestGrantsApprovedAndRevoke(t *testing.T) {
	g := NewGrants()
	if g.Approved("demo", GrantSessionsRead) {
		t.Fatal("新表默认应为未批准")
	}

	g.Set("demo", GrantSessionsRead, true)
	g.Set("demo", GrantSessionsWrite, true)
	g.Set("other", GrantSessionsRead, true)
	if !g.Approved("demo", GrantSessionsRead) || !g.Approved("demo", GrantSessionsWrite) {
		t.Fatal("Set(true) 之后应为已批准")
	}

	// Set(false) 等于撤销单个 grant。
	g.Set("demo", GrantSessionsRead, false)
	if g.Approved("demo", GrantSessionsRead) {
		t.Fatal("Set(false) 之后应回到未批准")
	}
	if !g.Approved("demo", GrantSessionsWrite) {
		t.Fatal("撤销一个 grant 不应影响同插件的其他 grant")
	}
	if !g.Approved("other", GrantSessionsRead) {
		t.Fatal("撤销一个插件不应影响其他插件")
	}

	// 撤销从未记录过的组合不建表，也不 panic。
	g.Set("never", GrantSessionsRead, false)
	if g.Approved("never", GrantSessionsRead) {
		t.Fatal("撤销未记录的组合应保持未批准")
	}

	g.RevokeAll("demo")
	if g.Approved("demo", GrantSessionsWrite) {
		t.Fatal("RevokeAll 之后应回到未批准")
	}
	manifest := Manifest{Name: "demo", Grants: []string{GrantSessionsWrite}}
	if err := g.Authorize(manifest, GrantSessionsWrite); err == nil {
		t.Fatal("RevokeAll 之后 Authorize 应拒绝")
	}
	if !g.Approved("other", GrantSessionsRead) {
		t.Fatal("RevokeAll 不应影响其他插件")
	}
}

func TestGrantsConcurrentUse(t *testing.T) {
	g := NewGrants()
	m := Manifest{Name: "demo", Grants: GrantList}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				g.Set("demo", GrantList[j%len(GrantList)], i%2 == 0)
				_ = g.Approved("demo", GrantSessionsRead)
				_ = g.Authorize(m, GrantNotifications)
			}
		}(i)
	}
	wg.Wait()
}
