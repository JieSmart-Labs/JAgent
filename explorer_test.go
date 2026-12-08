package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// TestExplorerBrowsesActiveFolder opens the right rail, folds directories,
// and refreshes the listing.
func TestExplorerBrowsesActiveFolder(t *testing.T) {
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

	a := newApp()
	a.workspaceRoot = root
	tt := ui.NewTester(a.view, windowWidth, windowHeight)
	tt.Frame()
	if tt.HasText("root.txt") {
		t.Fatalf("tree should start closed: %q", tt.Texts())
	}

	click(t, tt, "展开右侧栏")
	tt.Advance(300 * time.Millisecond)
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
	click(t, tt, "刷新")
	tt.Frame()
	if !tt.HasText("new.txt") {
		t.Fatalf("refresh missed new.txt: %q", tt.Texts())
	}

	click(t, tt, "收起右侧栏")
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if a.explorerOpen {
		t.Fatalf("explorer still open")
	}
}
