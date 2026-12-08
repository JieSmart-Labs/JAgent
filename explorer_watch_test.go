package main

import (
	"path/filepath"
	"testing"

	"github.com/egoist/mygo"
)

// TestExplorerHintsInvalidateDirs checks the watch drops only the caches a
// reported directory change can affect, and everything when the system
// reports it lost changes.
func TestExplorerHintsInvalidateDirs(t *testing.T) {
	a, _ := newTester(t)
	root := a.workspaceRoot
	sub := filepath.Join(root, "a", "b")
	unrelated := filepath.Join(root, "other")
	reset := func() {
		a.explorerDirs = map[string]explorerListing{
			root: {}, filepath.Join(root, "a"): {}, sub: {}, unrelated: {},
		}
	}

	reset()
	a.applyExplorerHints(root, []mygo.FileEvent{{Op: mygo.FileHint, Path: "a/b", IsDir: true}})
	if _, ok := a.explorerDirs[sub]; ok {
		t.Fatal("changed directory kept")
	}
	if _, ok := a.explorerDirs[filepath.Join(root, "a")]; ok {
		t.Fatal("parent directory kept")
	}
	if _, ok := a.explorerDirs[root]; !ok {
		t.Fatal("root dropped")
	}
	if _, ok := a.explorerDirs[unrelated]; !ok {
		t.Fatal("unrelated directory dropped")
	}

	reset()
	a.applyExplorerHints(root, []mygo.FileEvent{{Op: mygo.FileHint, Path: ".", IsDir: true}})
	if len(a.explorerDirs) != 0 {
		t.Fatalf("root hint kept %d listings", len(a.explorerDirs))
	}
}
