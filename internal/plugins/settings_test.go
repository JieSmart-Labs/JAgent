package plugins

import (
	"os"
	"path/filepath"
	"testing"
)

// 插件自带设置项的测试：清单声明校验、值文件读写、声明与已存值的合并。

// TestParseSettingsDeclared 检查一份合法声明被解析成预期结构，顺序保留。
func TestParseSettingsDeclared(t *testing.T) {
	dir := t.TempDir()
	manifest := `{
		"name":"demo",
		"settings":[
			{"key":"outputDir","type":"path","title":"输出目录","description":"写到哪","default":""},
			{"key":"autoOpen","type":"bool","title":"自动打开","default":true},
			{"key":"keepCount","type":"int","title":"保留份数","default":30,"min":0,"max":500}
		]
	}`
	m, state, diags := ParseManifest("demo", dir, []byte(manifest))
	if state != StateOK {
		t.Fatalf("state = %s, diags = %v", state, diags)
	}
	if len(m.Settings) != 3 {
		t.Fatalf("settings = %d", len(m.Settings))
	}
	// 顺序必须与声明一致，设置页按这个顺序渲染。
	if m.Settings[0].Key != "outputDir" || m.Settings[2].Key != "keepCount" {
		t.Fatalf("顺序不对：%+v", m.Settings)
	}
	if m.Settings[1].Type != SettingBool || m.Settings[1].Default != true {
		t.Fatalf("bool 项 = %+v", m.Settings[1])
	}
	if m.Settings[2].Type != SettingInt || m.Settings[2].Default != 30 {
		t.Fatalf("int 项 = %+v", m.Settings[2])
	}
	if m.Settings[2].Min != 0 || m.Settings[2].Max != 500 {
		t.Fatalf("区间 = [%d,%d]", m.Settings[2].Min, m.Settings[2].Max)
	}
	// 没写 title 时用 key 兜底。
	if m.Settings[0].Title != "输出目录" {
		t.Fatalf("title = %q", m.Settings[0].Title)
	}
}

// TestParseSettingsDefaults 检查缺省 default 时按类型给零值。
func TestParseSettingsDefaults(t *testing.T) {
	dir := t.TempDir()
	manifest := `{"name":"demo","settings":[
		{"key":"text","type":"string"},
		{"key":"flag","type":"bool"},
		{"key":"count","type":"int"}
	]}`
	m, state, diags := ParseManifest("demo", dir, []byte(manifest))
	if state != StateOK {
		t.Fatalf("state = %s, diags = %v", state, diags)
	}
	if m.Settings[0].Default != "" || m.Settings[1].Default != false || m.Settings[2].Default != 0 {
		t.Fatalf("默认值 = %+v", m.Settings)
	}
	// 没写 title 时用 key。
	if m.Settings[0].Title != "text" {
		t.Fatalf("title 应为 key，实际 %q", m.Settings[0].Title)
	}
}

// TestParseSettingsRejects 检查各类非法声明都被判为非法清单并给出字段。
func TestParseSettingsRejects(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		name     string
		manifest string
		field    string
	}{
		{"missing key", `{"name":"demo","settings":[{"type":"bool"}]}`, "settings[0].key"},
		{"bad key", `{"name":"demo","settings":[{"key":"1bad","type":"bool"}]}`, "settings[0].key"},
		{"duplicate key", `{"name":"demo","settings":[{"key":"a","type":"bool"},{"key":"a","type":"int"}]}`, "settings[1].key"},
		{"bad type", `{"name":"demo","settings":[{"key":"a","type":"float"}]}`, "settings[0].type"},
		{"default type mismatch", `{"name":"demo","settings":[{"key":"a","type":"int","default":"x"}]}`, "settings[0].default"},
		{"bool default as string", `{"name":"demo","settings":[{"key":"a","type":"bool","default":"true"}]}`, "settings[0].default"},
		{"min greater than max", `{"name":"demo","settings":[{"key":"a","type":"int","min":10,"max":1}]}`, "settings[0]"},
		{"default out of range", `{"name":"demo","settings":[{"key":"a","type":"int","default":99,"min":0,"max":10}]}`, "settings[0].default"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, state, diags := ParseManifest("demo", dir, []byte(tc.manifest))
			if state != StateInvalid {
				t.Fatalf("state = %s，应非法", state)
			}
			found := false
			for _, d := range diags {
				if d.Field == tc.field {
					found = true
				}
			}
			if !found {
				t.Fatalf("没有指向 %q 的诊断：%v", tc.field, diags)
			}
		})
	}
}

// TestSettingsFileRoundTrip 检查设置文件的读写：不存在时返回空 map，写入后
// 能读回，权限是 0600。
func TestSettingsFileRoundTrip(t *testing.T) {
	home := t.TempDir()
	path := SettingsFile(home, "demo")
	if path == "" {
		t.Fatal("路径为空")
	}
	// 文件不存在时是空 map，不是错误。
	values, err := ReadSettings(path)
	if err != nil {
		t.Fatalf("读不存在的文件报错：%v", err)
	}
	if len(values) != 0 {
		t.Fatalf("空文件的 map = %v", values)
	}
	// 写入后读回。
	if err := WriteSettings(path, map[string]any{"autoOpen": false, "keepCount": 5}); err != nil {
		t.Fatal(err)
	}
	got, err := ReadSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	if got["autoOpen"] != false || got["keepCount"] != float64(5) {
		t.Fatalf("读回 = %v", got)
	}
	// 权限 0600。
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("权限 = %o", perm)
	}
}

// TestReadSettingsCorrupt 检查损坏文件返回错误而不是静默当空。
func TestReadSettingsCorrupt(t *testing.T) {
	home := t.TempDir()
	path := SettingsFile(home, "demo")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadSettings(path); err == nil {
		t.Fatal("损坏文件应当报错")
	}
}

// TestResolveSettings 检查声明与已存值的合并：没存过用默认值，存过用存的值，
// 类型不对回落默认，未声明的键不出现。
func TestResolveSettings(t *testing.T) {
	specs := []SettingSpec{
		{Key: "text", Type: SettingString, Default: ""},
		{Key: "flag", Type: SettingBool, Default: true},
		{Key: "count", Type: SettingInt, Default: 0, Min: 0, Max: 100},
	}
	saved := map[string]any{
		"text":  "自定义",
		"flag":  "not-a-bool", // 类型不对，回落默认
		"count": float64(250), // 超上限，夹到 100
		"stale": "旧值",         // 未声明，丢弃
	}
	got := ResolveSettings(specs, saved)
	if got["text"] != "自定义" {
		t.Fatalf("text = %v", got["text"])
	}
	if got["flag"] != true {
		t.Fatalf("类型不对时应当回落默认 true，实际 %v", got["flag"])
	}
	if got["count"] != 100 {
		t.Fatalf("超上限应当夹到 100，实际 %v", got["count"])
	}
	if _, ok := got["stale"]; ok {
		t.Fatal("未声明的键不该出现")
	}
	if len(got) != 3 {
		t.Fatalf("结果键数 = %d", len(got))
	}
}

// TestResolveSettingsEmpty 检查空声明返回空 map。
func TestResolveSettingsEmpty(t *testing.T) {
	if got := ResolveSettings(nil, map[string]any{"x": 1}); len(got) != 0 {
		t.Fatalf("空声明 = %v", got)
	}
}

// TestRemoveSettings 检查删除设置文件，不存在时也算成功。
func TestRemoveSettings(t *testing.T) {
	home := t.TempDir()
	path := SettingsFile(home, "demo")
	if err := WriteSettings(path, map[string]any{"a": 1}); err != nil {
		t.Fatal(err)
	}
	if err := RemoveSettings(path); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("文件应当已被删除")
	}
	// 再删一次仍然成功。
	if err := RemoveSettings(path); err != nil {
		t.Fatalf("重复删除报错：%v", err)
	}
}
