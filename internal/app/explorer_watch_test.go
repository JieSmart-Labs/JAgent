package app_test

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
	root := a.WorkspaceRoot
	sub := filepath.Join(root, "a", "b")
	unrelated := filepath.Join(root, "other")
	reset := func() {
		a.ExplorerDirs = map[string]ExplorerListing{
			root: {}, filepath.Join(root, "a"): {}, sub: {}, unrelated: {},
		}
	}

	reset()
	a.ApplyExplorerHints(root, []mygo.FileEvent{{Op: mygo.FileHint, Path: "a/b", IsDir: true}})
	if _, ok := a.ExplorerDirs[sub]; ok {
		t.Fatal("changed directory kept")
	}
	if _, ok := a.ExplorerDirs[filepath.Join(root, "a")]; ok {
		t.Fatal("parent directory kept")
	}
	if _, ok := a.ExplorerDirs[root]; !ok {
		t.Fatal("root dropped")
	}
	if _, ok := a.ExplorerDirs[unrelated]; !ok {
		t.Fatal("unrelated directory dropped")
	}

	reset()
	a.ApplyExplorerHints(root, []mygo.FileEvent{{Op: mygo.FileHint, Path: ".", IsDir: true}})
	if len(a.ExplorerDirs) != 0 {
		t.Fatalf("root hint kept %d listings", len(a.ExplorerDirs))
	}
}
