package storage

import (
	"context"
	"database/sql"
	"time"

	"github.com/google/uuid"
)

// --- Ephemeral Messages (Bot API 10.2–10.5) ---

func (s *Store) GetEphemeralMessage(ctx context.Context, chatID, ephemeralMsgID int64) (*MessageRecord, error) {
	return scanMessage(s.db.QueryRowContext(ctx,
		`SELECT `+msgCols+` FROM messages WHERE chat_id = ? AND ephemeral_message_id = ? AND is_ephemeral = 1`,
		chatID, ephemeralMsgID,
	))
}

func (s *Store) NextEphemeralMessageID(ctx context.Context, chatID int64) int64 {
	var maxID sql.NullInt64
	_ = s.db.QueryRowContext(ctx, `SELECT MAX(ephemeral_message_id) FROM messages WHERE chat_id = ?`, chatID).Scan(&maxID)
	if maxID.Valid && maxID.Int64 > 0 {
		return maxID.Int64 + 1
	}
	return 1
}

// --- Business Connections (Bot API 7.2–10.x) ---

func (s *Store) UpsertBusinessConnection(ctx context.Context, bc *BusinessConnectionRecord) error {
	if bc.ID == "" {
		bc.ID = "bc_" + uuid.NewString()[:12]
	}
	if bc.RightsJSON == "" {
		bc.RightsJSON = `{"can_reply":true,"can_read_messages":true,"can_delete_outgoing_messages":true,"can_edit_name":true,"can_edit_bio":true,"can_view_gifts_and_stars":true}`
	}
	if bc.CreatedAt.IsZero() {
		bc.CreatedAt = time.Now().UTC()
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO business_connections (id, project_id, bot_id, user_id, user_chat_id, can_reply, is_enabled, rights_json, bio, star_balance, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			can_reply = excluded.can_reply, is_enabled = excluded.is_enabled,
			rights_json = excluded.rights_json, bio = excluded.bio, star_balance = excluded.star_balance`,
		bc.ID, bc.ProjectID, bc.BotID, bc.UserID, bc.UserChatID, boolToInt(bc.CanReply),
		boolToInt(bc.IsEnabled), bc.RightsJSON, bc.Bio, bc.StarBalance, bc.CreatedAt,
	)
	return err
}

func (s *Store) GetBusinessConnection(ctx context.Context, id string) (*BusinessConnectionRecord, error) {
	var bc BusinessConnectionRecord
	var canReply, enabled int
	err := s.db.QueryRowContext(ctx, `
		SELECT id, project_id, bot_id, user_id, user_chat_id, can_reply, is_enabled, rights_json, bio, star_balance, created_at
		FROM business_connections WHERE id = ?`, id,
	).Scan(&bc.ID, &bc.ProjectID, &bc.BotID, &bc.UserID, &bc.UserChatID, &canReply, &enabled, &bc.RightsJSON, &bc.Bio, &bc.StarBalance, &bc.CreatedAt)
	if err != nil {
		return nil, err
	}
	bc.CanReply = canReply != 0
	bc.IsEnabled = enabled != 0
	return &bc, nil
}

// --- Chat Invite Links & Join Requests ---

func (s *Store) CreateChatInviteLink(ctx context.Context, l *ChatInviteLinkRecord) error {
	if l.CreatedAt.IsZero() {
		l.CreatedAt = time.Now().UTC()
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO chat_invite_links (invite_link, chat_id, creator_id, name, expire_date, member_limit, creates_join_request, is_primary, is_revoked, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		l.InviteLink, l.ChatID, l.CreatorID, l.Name, l.ExpireDate, l.MemberLimit,
		boolToInt(l.CreatesJoinRequest), boolToInt(l.IsPrimary), boolToInt(l.IsRevoked), l.CreatedAt,
	)
	return err
}

func (s *Store) RevokeChatInviteLink(ctx context.Context, chatID int64, link string) (*ChatInviteLinkRecord, error) {
	var l ChatInviteLinkRecord
	var cjr, prim, rev int
	err := s.db.QueryRowContext(ctx, `
		SELECT invite_link, chat_id, creator_id, name, expire_date, member_limit, creates_join_request, is_primary, is_revoked, created_at
		FROM chat_invite_links WHERE chat_id = ? AND invite_link = ?`, chatID, link,
	).Scan(&l.InviteLink, &l.ChatID, &l.CreatorID, &l.Name, &l.ExpireDate, &l.MemberLimit, &cjr, &prim, &rev, &l.CreatedAt)
	if err != nil {
		return nil, err
	}
	l.CreatesJoinRequest = cjr != 0
	l.IsPrimary = prim != 0
	l.IsRevoked = true
	_, err = s.db.ExecContext(ctx, `UPDATE chat_invite_links SET is_revoked = 1 WHERE chat_id = ? AND invite_link = ?`, chatID, link)
	return &l, err
}

func (s *Store) UpsertChatJoinRequest(ctx context.Context, r *ChatJoinRequestRecord) error {
	if r.Status == "" {
		r.Status = "pending"
	}
	if r.CreatedAt.IsZero() {
		r.CreatedAt = time.Now().UTC()
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO chat_join_requests (chat_id, user_id, user_chat_id, bio, invite_link, status, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(chat_id, user_id) DO UPDATE SET status = excluded.status, bio = excluded.bio, invite_link = excluded.invite_link`,
		r.ChatID, r.UserID, r.UserChatID, r.Bio, r.InviteLink, r.Status, r.CreatedAt,
	)
	return err
}

func (s *Store) GetChatJoinRequest(ctx context.Context, chatID, userID int64) (*ChatJoinRequestRecord, error) {
	var r ChatJoinRequestRecord
	err := s.db.QueryRowContext(ctx, `
		SELECT chat_id, user_id, user_chat_id, bio, invite_link, status, created_at
		FROM chat_join_requests WHERE chat_id = ? AND user_id = ?`, chatID, userID,
	).Scan(&r.ChatID, &r.UserID, &r.UserChatID, &r.Bio, &r.InviteLink, &r.Status, &r.CreatedAt)
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// --- Paid Media, Sent Gifts, Prepared Inline Messages, Communities ---

func (s *Store) CreatePaidMedia(ctx context.Context, pm *PaidMediaRecord) error {
	if pm.ID == "" {
		pm.ID = "pm_" + uuid.NewString()[:12]
	}
	if pm.CreatedAt.IsZero() {
		pm.CreatedAt = time.Now().UTC()
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO paid_media (id, project_id, bot_id, chat_id, message_id, star_count, payload, media_json, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		pm.ID, pm.ProjectID, pm.BotID, pm.ChatID, pm.MessageID, pm.StarCount, pm.Payload, pm.MediaJSON, pm.CreatedAt,
	)
	return err
}

func (s *Store) GetPaidMediaByMessage(ctx context.Context, chatID, msgID int64) (*PaidMediaRecord, error) {
	var pm PaidMediaRecord
	err := s.db.QueryRowContext(ctx, `
		SELECT id, project_id, bot_id, chat_id, message_id, star_count, payload, media_json, created_at
		FROM paid_media WHERE chat_id = ? AND message_id = ?`, chatID, msgID,
	).Scan(&pm.ID, &pm.ProjectID, &pm.BotID, &pm.ChatID, &pm.MessageID, &pm.StarCount, &pm.Payload, &pm.MediaJSON, &pm.CreatedAt)
	if err != nil {
		return nil, err
	}
	return &pm, nil
}

func (s *Store) CreateSentGift(ctx context.Context, g *SentGiftRecord) error {
	if g.ID == "" {
		g.ID = "sg_" + uuid.NewString()[:12]
	}
	if g.CreatedAt.IsZero() {
		g.CreatedAt = time.Now().UTC()
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO sent_gifts (id, project_id, bot_id, user_id, chat_id, gift_id, star_count, text, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		g.ID, g.ProjectID, g.BotID, g.UserID, g.ChatID, g.GiftID, g.StarCount, g.Text, g.CreatedAt,
	)
	return err
}

func (s *Store) SavePreparedInlineMessage(ctx context.Context, id string, botID, userID int64, resultJSON string, exp int64) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO prepared_inline_messages (id, bot_id, user_id, result_json, expiration_date, created_at)
		VALUES (?, ?, ?, ?, ?, ?)`,
		id, botID, userID, resultJSON, exp, time.Now().UTC(),
	)
	return err
}

func (s *Store) CreateCommunity(ctx context.Context, c *CommunityRecord) error {
	if c.ID == "" {
		c.ID = "com_" + uuid.NewString()[:10]
	}
	if c.CreatedAt.IsZero() {
		c.CreatedAt = time.Now().UTC()
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO communities (id, project_id, title, description, created_at) VALUES (?, ?, ?, ?, ?)`,
		c.ID, c.ProjectID, c.Title, c.Description, c.CreatedAt,
	)
	return err
}

func (s *Store) GetCommunity(ctx context.Context, id string) (*CommunityRecord, error) {
	var c CommunityRecord
	err := s.db.QueryRowContext(ctx, `SELECT id, project_id, title, description, created_at FROM communities WHERE id = ?`, id).
		Scan(&c.ID, &c.ProjectID, &c.Title, &c.Description, &c.CreatedAt)
	if err != nil {
		return nil, err
	}
	return &c, nil
}

func (s *Store) DeleteForumTopic(ctx context.Context, chatID, threadID int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM forum_topics WHERE chat_id = ? AND thread_id = ?`, chatID, threadID)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

func (s *Store) UpdateForumTopicName(ctx context.Context, chatID, threadID int64, name string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE forum_topics SET name = ? WHERE chat_id = ? AND thread_id = ?`, name, chatID, threadID)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return sql.ErrNoRows
	}
	return nil
}
