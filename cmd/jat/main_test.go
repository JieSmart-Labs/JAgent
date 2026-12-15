package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestJatCLIRoundTrip(t *testing.T) {
	src := filepath.Join(t.TempDir(), "cli-demo")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "plugin.json"),
		[]byte(`{"name":"cli-demo","version":"1.0.0","description":"CLI 测试"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	outJat := filepath.Join(t.TempDir(), "cli-demo.jat")
	if err := run([]string{"pack", src, outJat}); err != nil {
		t.Fatalf("pack: %v", err)
	}
	if err := run([]string{"inspect", outJat}); err != nil {
		t.Fatalf("inspect: %v", err)
	}
	target := filepath.Join(t.TempDir(), "plugins")
	if err := run([]string{"install", outJat, target}); err != nil {
		t.Fatalf("install: %v", err)
	}
	if _, err := os.Stat(filepath.Join(target, "cli-demo", "plugin.json")); err != nil {
		t.Fatalf("安装结果缺少 plugin.json：%v", err)
	}
}
