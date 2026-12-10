package storage

import (
	"context"
	"database/sql"
	"time"
)

// MarkBotUserStarted records that a user has initiated conversation with a bot (e.g. sent /start or message).
func (s *Store) MarkBotUserStarted(ctx context.Context, botID, userID int64) error {
	if botID == 0 || userID == 0 {
		return nil
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT OR IGNORE INTO bot_user_sessions (bot_id, user_id, started_at) VALUES (?, ?, ?)`,
		botID, userID, time.Now().UTC(),
	)
	return err
}

// HasBotUserStarted checks if userID has previously started/interacted with botID.
func (s *Store) HasBotUserStarted(ctx context.Context, botID, userID int64) (bool, error) {
	var c int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM bot_user_sessions WHERE bot_id = ? AND user_id = ?`, botID, userID).Scan(&c)
	return c > 0, err
}

// AgeMessage overrides created_at on a message (used to test Telegram's 48-hour deleteMessage limit without waiting 48 hours).
func (s *Store) AgeMessage(ctx context.Context, chatID, messageID int64, createdAt time.Time) error {
	_, err := s.db.ExecContext(ctx, `UPDATE messages SET created_at = ? WHERE chat_id = ? AND message_id = ?`, createdAt.UTC(), chatID, messageID)
	return err
}

// AgeCallbackQuery overrides created_at on a callback query (used to test Telegram's ~60s callback expiration deterministically).
func (s *Store) AgeCallbackQuery(ctx context.Context, callbackID string, createdAt time.Time) error {
	_, err := s.db.ExecContext(ctx, `UPDATE callback_queries SET created_at = ? WHERE id = ?`, createdAt.UTC(), callbackID)
	return err
}

// NextRealistic64BitUserID generates a Telegram-realistic 64-bit user ID (> 2^31-1, starting at 5,000,000,001)
// to catch 32-bit int overflow bugs in bot code.
func (s *Store) NextRealistic64BitUserID(ctx context.Context) (int64, error) {
	var maxID sql.NullInt64
	if err := s.db.QueryRowContext(ctx, `SELECT MAX(id) FROM users WHERE id >= 5000000000`).Scan(&maxID); err != nil {
		return 0, err
	}
	if !maxID.Valid {
		return 5000000001, nil
	}
	return maxID.Int64 + 1, nil
}

// --- Forum Topics ---

func (s *Store) CreateForumTopic(ctx context.Context, t *ForumTopicRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if t.ThreadID == 0 {
		var maxT sql.NullInt64
		_ = s.db.QueryRowContext(ctx, `SELECT MAX(thread_id) FROM forum_topics WHERE chat_id = ?`, t.ChatID).Scan(&maxT)
		if maxT.Valid && maxT.Int64 >= 2 {
			t.ThreadID = maxT.Int64 + 1
		} else {
			t.ThreadID = 2 // thread 1 is Telegram's General topic
		}
	}
	if t.IconColor == 0 {
		t.IconColor = 7322096
	}
	if t.CreatedAt.IsZero() {
		t.CreatedAt = time.Now().UTC()
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO forum_topics (chat_id, thread_id, name, icon_color, is_closed, created_at)
		VALUES (?, ?, ?, ?, ?, ?)`,
		t.ChatID, t.ThreadID, t.Name, t.IconColor, boolToInt(t.IsClosed), t.CreatedAt,
	)
	return err
}

func (s *Store) SetForumTopicClosed(ctx context.Context, chatID, threadID int64, closed bool) error {
	res, err := s.db.ExecContext(ctx, `UPDATE forum_topics SET is_closed = ? WHERE chat_id = ? AND thread_id = ?`, boolToInt(closed), chatID, threadID)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

func (s *Store) ListForumTopics(ctx context.Context, chatID int64) ([]ForumTopicRecord, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT chat_id, thread_id, name, icon_color, is_closed, created_at FROM forum_topics WHERE chat_id = ? ORDER BY thread_id ASC`, chatID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]ForumTopicRecord, 0)
	for rows.Next() {
		var r ForumTopicRecord
		var closed int
		if err := rows.Scan(&r.ChatID, &r.ThreadID, &r.Name, &r.IconColor, &closed, &r.CreatedAt); err != nil {
			return nil, err
		}
		r.IsClosed = closed != 0
		out = append(out, r)
	}
	return out, rows.Err()
}

// --- Inline Queries ---

func (s *Store) CreateInlineQuery(ctx context.Context, q *InlineQueryRecord) error {
	if q.CreatedAt.IsZero() {
		q.CreatedAt = time.Now().UTC()
	}
	if q.ResultsJSON == "" {
		q.ResultsJSON = "[]"
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO inline_queries (id, project_id, bot_id, from_user_id, query, offset, answered, results_json, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		q.ID, q.ProjectID, q.BotID, q.FromUserID, q.Query, q.Offset, boolToInt(q.Answered), q.ResultsJSON, q.CreatedAt,
	)
	return err
}

func (s *Store) GetInlineQuery(ctx context.Context, id string) (*InlineQueryRecord, error) {
	var q InlineQueryRecord
	var ans int
	err := s.db.QueryRowContext(ctx, `
		SELECT id, project_id, bot_id, from_user_id, query, offset, answered, results_json, created_at
		FROM inline_queries WHERE id = ?`, id,
	).Scan(&q.ID, &q.ProjectID, &q.BotID, &q.FromUserID, &q.Query, &q.Offset, &ans, &q.ResultsJSON, &q.CreatedAt)
	if err != nil {
		return nil, err
	}
	q.Answered = ans != 0
	return &q, nil
}

func (s *Store) AnswerInlineQuery(ctx context.Context, id, resultsJSON string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE inline_queries SET answered = 1, results_json = ? WHERE id = ? AND answered = 0`, resultsJSON, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return sql.ErrNoRows
	}
	return nil
}
