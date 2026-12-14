package app_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// TestExplorerBrowsesActiveFolder opens the right rail, folds directories,
// and reloads the listing when the watch reports a change.
func TestExplorerBrowsesActiveFolder(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "alpha"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{
		filepath.Join(root, "root.txt"),
		filepath.Join(root, "alpha", "one.txt"),
	} {
		if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	a := NewApp()
	a.WorkspaceRoot = root
	tt := ui.NewTester(func(c *ui.Context) { view(a, c) }, WindowWidth, WindowHeight)
	tt.Frame()
	if tt.HasText("root.txt") {
		t.Fatalf("tree should start closed: %q", tt.Texts())
	}

	click(t, tt, "展开右侧栏")
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	click(t, tt, "打开文件")
	tt.Frame()
	if !tt.HasText("root.txt") || !tt.HasText("alpha") {
		t.Fatalf("tree missing rows: %q", tt.Texts())
	}
	if tt.HasText("one.txt") {
		t.Fatalf("alpha should start folded: %q", tt.Texts())
	}

	click(t, tt, "alpha")
	tt.Frame()
	if !tt.HasText("one.txt") {
		t.Fatalf("alpha did not open: %q", tt.Texts())
	}

	if err := os.WriteFile(filepath.Join(root, "new.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.ApplyExplorerHints(root, []mygo.FileEvent{{Op: mygo.FileHint, Path: ".", IsDir: true}})
	tt.Frame()
	if !tt.HasText("new.txt") {
		t.Fatalf("hint missed new.txt: %q", tt.Texts())
	}

	click(t, tt, "收起右侧栏")
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if a.ExplorerOpen {
		t.Fatalf("explorer still open")
	}
}
