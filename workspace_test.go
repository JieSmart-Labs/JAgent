package main

import (
	"testing"
	"time"
)

// TestConversationWorkspace stores threads in two folders and checks the
// column, the newest-first list and moving a thread.
func TestConversationWorkspace(t *testing.T) {
	store := openTestStore(t)
	alpha := newConversation()
	alpha.Workspace = "/tmp/project-alpha"
	if err := store.appendExchange(alpha,
		storeMessage(1, chatUser, "alpha 一", chatDone),
		storeMessage(2, chatAssistant, "回复", chatDone)); err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Millisecond)
	beta := newConversation()
	beta.Workspace = "/tmp/project-beta"
	if err := store.appendExchange(beta,
		storeMessage(1, chatUser, "beta 一", chatDone),
		storeMessage(2, chatAssistant, "回复", chatDone)); err != nil {
		t.Fatal(err)
	}

	loaded, err := store.latestConversation()
	if err != nil {
		t.Fatal(err)
	}
	if loaded == nil || loaded.ID != beta.ID {
		t.Fatalf("latest %+v", loaded)
	}
	if loaded.Workspace != "/tmp/project-beta" {
		t.Fatalf("workspace %q", loaded.Workspace)
	}

	list, err := store.listConversations()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].ID != beta.ID || list[1].ID != alpha.ID {
		t.Fatalf("list %+v", list)
	}
	if list[1].Workspace != "/tmp/project-alpha" || list[1].Title != "alpha 一" {
		t.Fatalf("alpha row %+v", list[1])
	}

	if err := store.updateConversationWorkspace(alpha.ID, "/tmp/project-gamma"); err != nil {
		t.Fatal(err)
	}
	moved, err := store.conversationByID(alpha.ID)
	if err != nil {
		t.Fatal(err)
	}
	if moved == nil || moved.Workspace != "/tmp/project-gamma" {
		t.Fatalf("moved %+v", moved)
	}
	if moved.Title != "alpha 一" || len(moved.Messages) != 2 {
		t.Fatalf("message round trip %+v", moved)
	}

	missing, err := store.conversationByID("missing")
	if err != nil {
		t.Fatal(err)
	}
	if missing != nil {
		t.Fatalf("missing %+v", missing)
	}
}
