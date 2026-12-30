package wa

import (
	"slices"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// FirstUnread implements model.Backend.
func (b *Backend) FirstUnread(chatID string, n int) (id string) {
	const incoming = `SELECT id FROM wz_messages WHERE chat = ? AND from_me = 0 AND kind != ? `
	kind := int(model.KindSystem)
	if b.store.db.QueryRowContext(b.ctx, incoming+`ORDER BY ts DESC, rowid DESC LIMIT 1 OFFSET ?`, chatID, kind, max(n-1, 0)).Scan(&id) != nil {
		_ = b.store.db.QueryRowContext(b.ctx, incoming+`ORDER BY ts, rowid LIMIT 1`, chatID, kind).Scan(&id)
	}
	return id
}

// UnreadMentions implements model.Backend.
func (b *Backend) UnreadMentions(chatID, meID string, n int) (ids []string) {
	const page = 100
	for ms := b.Messages(chatID, page); len(ms) > 0 && n > 0; ms = b.MessagesBefore(chatID, ms[0].ID, page) {
		var some []string
		_, some, n = model.Unread(ms, meID, n)
		ids = append(some, ids...)
		if len(ms) < page {
			break
		}
	}
	return slices.Clip(ids)
}
