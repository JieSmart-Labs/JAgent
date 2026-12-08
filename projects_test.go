package main

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// storeThread writes one finished exchange under a folder.
func storeThread(t *testing.T, store *chatStore, workspace, text string) *conversation {
	t.Helper()
	conv := newConversation()
	conv.Workspace = workspace
	if err := store.appendExchange(conv,
		storeMessage(1, chatUser, text, chatDone),
		storeMessage(2, chatAssistant, "回复", chatDone)); err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Millisecond)
	return conv
}

// TestProjectPageSwitchesConversation groups threads by folder, folds the
// inactive project, and opens a thread with its folder.
func TestProjectPageSwitchesConversation(t *testing.T) {
	alphaDir, betaDir := t.TempDir(), t.TempDir()
	store := openTestStore(t)
	alphaOne := storeThread(t, store, alphaDir, "alpha 一号")
	alphaTwo := storeThread(t, store, alphaDir, "alpha 二号")
	beta := storeThread(t, store, betaDir, "beta 一号")

	a := newApp()
	a.chatStore = store
	a.workspaceRoot = alphaDir
	a.chat.Workspace = alphaDir
	a.projectsDirty = true
	tt := ui.NewTester(a.view, windowWidth, windowHeight)
	tt.Frame()

	click(t, tt, "项目")
	tt.Frame()
	for _, want := range []string{
		filepath.Base(alphaDir), filepath.Base(betaDir),
		"alpha 一号", "alpha 二号",
	} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in %q", want, tt.Texts())
		}
	}
	// The active project starts open; the other starts folded.
	if tt.HasText("beta 一号") {
		t.Fatalf("inactive project should start folded: %q", tt.Texts())
	}
	click(t, tt, filepath.Base(betaDir))
	tt.Frame()
	if !tt.HasText("beta 一号") {
		t.Fatalf("beta did not open: %q", tt.Texts())
	}

	click(t, tt, "beta 一号")
	tt.Frame()
	if a.chat.ID != beta.ID || a.workspaceRoot != betaDir {
		t.Fatalf("opened chat=%s workspace=%s", a.chat.ID, a.workspaceRoot)
	}
	if a.section != 0 {
		t.Fatalf("section %d", a.section)
	}

	click(t, tt, "项目")
	tt.Frame()
	click(t, tt, filepath.Base(alphaDir))
	tt.Frame()
	click(t, tt, "alpha 二号")
	tt.Frame()
	if a.chat.ID != alphaTwo.ID || a.chat.ID == alphaOne.ID {
		t.Fatalf("opened chat=%s", a.chat.ID)
	}
	if a.workspaceRoot != alphaDir {
		t.Fatalf("workspace %s", a.workspaceRoot)
	}
}
