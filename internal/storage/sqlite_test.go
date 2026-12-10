package storage_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/zarya8096-max/nero-sandbox/internal/storage"
)

func TestPersistenceRestartAndSnapshots(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "nero.db")
	ctx := context.Background()

	// Session 1: create entities, messages, and snapshot
	st, err := storage.Open(dbPath)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	if _, err := st.EnsureDefaultProject(ctx); err != nil {
		t.Fatalf("default project: %v", err)
	}

	bot := &storage.BotRecord{ProjectID: "default", Username: "persist_bot", FirstName: "PersistBot"}
	if err := st.CreateBot(ctx, bot); err != nil {
		t.Fatalf("create bot: %v", err)
	}
	user := &storage.UserRecord{ProjectID: "default", Username: "alice", FirstName: "Alice", StarBalance: 750}
	if err := st.CreateUser(ctx, user); err != nil {
		t.Fatalf("create user: %v", err)
	}
	chat := &storage.ChatRecord{ID: user.ID, ProjectID: "default", Type: "private", Title: "Alice"}
	if err := st.CreateChat(ctx, chat); err != nil {
		t.Fatalf("create chat: %v", err)
	}
	msg := &storage.MessageRecord{ProjectID: "default", BotID: bot.ID, ChatID: chat.ID, FromUserID: user.ID, Text: "before snapshot", PayloadJSON: `{"text":"before snapshot"}`}
	if err := st.CreateMessage(ctx, msg); err != nil {
		t.Fatalf("create msg: %v", err)
	}

	snap, err := st.CreateSnapshot(ctx, "default", "baseline")
	if err != nil {
		t.Fatalf("create snapshot: %v", err)
	}

	// Mutate state after snapshot
	if err := st.CreateMessage(ctx, &storage.MessageRecord{ProjectID: "default", BotID: bot.ID, ChatID: chat.ID, FromUserID: user.ID, Text: "after snapshot", PayloadJSON: `{}`}); err != nil {
		t.Fatalf("create msg 2: %v", err)
	}
	_ = st.Close()

	// Session 2: reopen after restart and verify persistence + snapshot restore
	st2, err := storage.Open(dbPath)
	if err != nil {
		t.Fatalf("reopen db: %v", err)
	}
	defer st2.Close()

	msgs, total, err := st2.ListMessages(ctx, "default", chat.ID, "", 50, 0)
	if err != nil || total != 2 || len(msgs) != 2 {
		t.Fatalf("expected 2 persisted messages after restart, got total=%d err=%v", total, err)
	}

	if _, err := st2.RestoreSnapshot(ctx, snap.ID); err != nil {
		t.Fatalf("restore snapshot: %v", err)
	}
	msgsAfter, totalAfter, err := st2.ListMessages(ctx, "default", chat.ID, "", 50, 0)
	if err != nil || totalAfter != 1 || msgsAfter[0].Text != "before snapshot" {
		t.Fatalf("expected 1 message after snapshot restore, got total=%d msgs=%+v", totalAfter, msgsAfter)
	}
}
