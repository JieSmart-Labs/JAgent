package config

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
)

func TestLLMConfigRoundTrip(t *testing.T) {
	if runtime.GOOS == "windows" {
		// Windows 没有 POSIX 的文件权限位，下面的 0600 断言无从成立。
		t.Skip("POSIX file mode is not reported on Windows")
	}
	path := filepath.Join(t.TempDir(), "config.json")
	want := LLMConfig{Providers: []Provider{
		{
			Name:     "OpenAI",
			ID:       "openai",
			Protocol: ProtocolOpenAIResponses,
			BaseURL:  "https://example.test/v1",
			APIKey:   "sk-test",
			Models: []Model{
				{Name: "GPT-5.2", ID: "gpt-5.2", Context: 400000, Output: 128000, Efforts: []string{"低", "中", "高", "极高"}},
			},
		},
		{
			Name:     "Claude",
			ID:       "claude",
			Protocol: ProtocolAnthropicMessages,
			APIKey:   "sk-ant-test",
			Models: []Model{
				{Name: "Claude Opus 4.5", ID: "claude-opus-4-5", Context: 200000, Output: 64000, Efforts: []string{"简单", "中度", "深度"}},
			},
		},
	}}
	if err := Write(path, want); err != nil {
		t.Fatal(err)
	}
	got, err := Read(path)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("read %+v, want %+v", got, want)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("mode %o, want 600", perm)
	}
}

func TestReadLLMConfigMissing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if _, err := Read(path); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("err %v, want not exist", err)
	}
}

func TestParseTokenCount(t *testing.T) {
	cases := []struct {
		text string
		want int
		ok   bool
	}{
		{"", 0, true},
		{"200000", 200000, true},
		{"200k", 200000, true},
		{"200K", 200000, true},
		{"1m", 1000000, true},
		{"1,000", 1000, true},
		{"abc", 0, false},
		{"-5", 0, false},
	}
	for _, c := range cases {
		got, ok := ParseTokenCount(c.text)
		if got != c.want || ok != c.ok {
			t.Errorf("ParseTokenCount(%q) = %d, %v; want %d, %v", c.text, got, ok, c.want, c.ok)
		}
	}
}

func TestParseEfforts(t *testing.T) {
	got := ParseEfforts("低, 中、高/极高")
	want := []string{"低", "中", "高", "极高"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("efforts %v, want %v", got, want)
	}
	if got := ParseEfforts(" , "); len(got) != 0 {
		t.Fatalf("empty efforts %v", got)
	}
}
