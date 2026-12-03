package wa

import (
	"context"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// Translations: what messages were translated to on this computer
// (internal/translate), in wz_translations. WhatsApp's are made on the
// phone and never synced.

const translationsSchema = `
CREATE TABLE IF NOT EXISTS wz_translations (
	chat  TEXT NOT NULL,
	id    TEXT NOT NULL,
	src   TEXT NOT NULL DEFAULT '', -- the language translated from
	dst   TEXT NOT NULL DEFAULT '', -- and into
	of    TEXT NOT NULL DEFAULT '', -- a hash of the text translated
	said  TEXT NOT NULL DEFAULT '', -- '' when it was in another language already
	PRIMARY KEY (chat, id)
);
`

// Translation implements model.Backend.
func (b *Backend) Translation(chatID, id string) *model.Translation {
	return b.store.translation(b.ctx, chatID, id)
}

// SetTranslation implements model.Backend.
func (b *Backend) SetTranslation(chatID, id string, t model.Translation) {
	if err := b.store.setTranslation(b.ctx, chatID, id, t); err != nil {
		b.log.Warnf("store translation of %s: %v", id, err)
	}
}

func (s *msgStore) translation(ctx context.Context, chat, id string) *model.Translation {
	var t model.Translation
	err := s.db.QueryRowContext(ctx, `SELECT src, dst, of, said FROM wz_translations WHERE chat = ? AND id = ?`, chat, id).
		Scan(&t.From, &t.To, &t.Of, &t.Text)
	if err != nil {
		return nil
	}
	return &t
}

// setTranslation keeps t, unless the message was deleted meanwhile.
func (s *msgStore) setTranslation(ctx context.Context, chat, id string, t model.Translation) error {
	_, err := s.db.ExecContext(ctx, `INSERT OR REPLACE INTO wz_translations (chat, id, src, dst, of, said)
		SELECT ?1, ?2, ?3, ?4, ?5, ?6 WHERE EXISTS (SELECT 1 FROM wz_messages WHERE chat = ?1 AND id = ?2)`,
		chat, id, t.From, t.To, t.Of, t.Text)
	return err
}
