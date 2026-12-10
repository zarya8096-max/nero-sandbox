package benchmarks

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/zarya8096-max/nero-sandbox/internal/emulator"
	"github.com/zarya8096-max/nero-sandbox/internal/security"
	"github.com/zarya8096-max/nero-sandbox/internal/storage"
)

func BenchmarkSendMessageAPI(b *testing.B) {
	dir := b.TempDir()
	store, err := storage.Open(filepath.Join(dir, "bench.db"))
	if err != nil {
		b.Fatal(err)
	}
	defer store.Close()

	svc, err := emulator.NewService(store, emulator.Config{DataDir: dir, Security: security.DefaultConfig(), Version: "bench"})
	if err != nil {
		b.Fatal(err)
	}
	ts := httptest.NewServer(svc.Handler())
	defer ts.Close()

	ctx := context.Background()
	bot := &storage.BotRecord{ProjectID: "default", Username: "bench_bot", FirstName: "BenchBot"}
	_ = store.CreateBot(ctx, bot)
	user := &storage.UserRecord{ProjectID: "default", Username: "bench_user", FirstName: "BenchUser"}
	_ = store.CreateUser(ctx, user)
	_ = svc.EnsurePrivateChat(ctx, "default", user)

	payload, _ := json.Marshal(map[string]any{"chat_id": user.ID, "text": "Benchmark message payload"})
	url := fmt.Sprintf("%s/bot%s/sendMessage", ts.URL, bot.Token)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		resp, err := http.Post(url, "application/json", bytes.NewReader(payload))
		if err != nil {
			b.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != 200 {
			b.Fatalf("status %d", resp.StatusCode)
		}
	}
}

func BenchmarkListMessagesPagination(b *testing.B) {
	dir := b.TempDir()
	store, err := storage.Open(filepath.Join(dir, "bench_msg.db"))
	if err != nil {
		b.Fatal(err)
	}
	defer store.Close()

	ctx := context.Background()
	_, _ = store.EnsureDefaultProject(ctx)
	_ = store.CreateChat(ctx, &storage.ChatRecord{ID: 100001, ProjectID: "default", Type: "private", Title: "Bench"})

	// Seed 2,000 messages
	for i := 0; i < 2000; i++ {
		_ = store.CreateMessage(ctx, &storage.MessageRecord{
			ProjectID:   "default",
			ChatID:      100001,
			FromUserID:  100001,
			Text:        fmt.Sprintf("Message number %d for pagination benchmark", i),
			PayloadJSON: `{"text":"bench"}`,
		})
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		msgs, total, err := store.ListMessages(ctx, "default", 100001, "", 50, (i*50)%1950)
		if err != nil || total != 2000 || len(msgs) == 0 {
			b.Fatalf("pagination failed: err=%v total=%d len=%d", err, total, len(msgs))
		}
	}
}
