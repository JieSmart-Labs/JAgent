package app_test

import (
	"testing"
	"time"
)

// TestConversationWorkspace stores threads in two folders and checks the
// column, the newest-first list and moving a thread.
func TestConversationWorkspace(t *testing.T) {
	store := openTestStore(t)
	alpha := NewConversation()
	alpha.Workspace = "/tmp/project-alpha"
	if err := store.AppendExchange(alpha,
		storeMessage(1, chatUser, "alpha 一", chatDone),
		storeMessage(2, chatAssistant, "回复", chatDone)); err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Millisecond)
	beta := NewConversation()
	beta.Workspace = "/tmp/project-beta"
	if err := store.AppendExchange(beta,
		storeMessage(1, chatUser, "beta 一", chatDone),
		storeMessage(2, chatAssistant, "回复", chatDone)); err != nil {
		t.Fatal(err)
	}

	loaded, err := store.LatestConversation()
	if err != nil {
		t.Fatal(err)
	}
	if loaded == nil || loaded.ID != beta.ID {
		t.Fatalf("latest %+v", loaded)
	}
	if loaded.Workspace != "/tmp/project-beta" {
		t.Fatalf("workspace %q", loaded.Workspace)
	}

	list, err := store.ListConversations()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].ID != beta.ID || list[1].ID != alpha.ID {
		t.Fatalf("list %+v", list)
	}
	if list[1].Workspace != "/tmp/project-alpha" || list[1].Title != "alpha 一" {
		t.Fatalf("alpha row %+v", list[1])
	}

	if err := store.UpdateWorkspace(alpha.ID, "/tmp/project-gamma"); err != nil {
		t.Fatal(err)
	}
	moved, err := store.ConversationByID(alpha.ID)
	if err != nil {
		t.Fatal(err)
	}
	if moved == nil || moved.Workspace != "/tmp/project-gamma" {
		t.Fatalf("moved %+v", moved)
	}
	if moved.Title != "alpha 一" || len(moved.Messages) != 2 {
		t.Fatalf("message round trip %+v", moved)
	}

	missing, err := store.ConversationByID("missing")
	if err != nil {
		t.Fatal(err)
	}
	if missing != nil {
		t.Fatalf("missing %+v", missing)
	}
}
