package wa

import (
	"context"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/polymorfa/hypermeow/proto/waE2E"
	"github.com/polymorfa/hypermeow/proto/waStatusAttributions"
	"github.com/polymorfa/hypermeow/types"
	"google.golang.org/protobuf/proto"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// Resharing a status update, as phones' Reshare does.
//
// Every update says whether those who see it may share it to their own
// status: ContextInfo.featureEligibilities.canBeReshared, set from its
// poster's Status privacy > Allow sharing. Someone mentioned privately in
// one may share it whatever that says. A reshare is the same picture,
// video or text, its media under the same keys, posted as an update of
// your own without the poster's name: statusAttributionType
// RESHARED_FROM_POST (RESHARED_FROM_MENTION for a mention, and
// RESHARED_FROM_POST_MANY_TIMES once it was a reshare already) and a
// RESHARE status attribution, as phones send them.
//
// Allow sharing itself isn't synced to linked devices (no app state action
// nor privacy category holds it), so the account's setting is read from
// the updates your phone posts: each one's canBeReshared, the newest
// winning (noteStatusSharing). It's kept as model.PrefStatusSharing, which
// Status privacy also turns on or off here, and every update posted from
// here says it (sendStatus).

// metaStatusSharingTS is the wz_meta key of when PrefStatusSharing was last
// set (Unix seconds): by an update your phone posted, or here.
const metaStatusSharingTS = "status_sharing_ts"

// canReshare reads an update's canBeReshared, and whether it says at all.
func canReshare(ci *waE2E.ContextInfo) (allowed, known bool) {
	fe := ci.GetFeatureEligibilities()
	if fe == nil || fe.CanBeReshared == nil {
		return false, false
	}
	return fe.GetCanBeReshared(), true
}

// statusSharing reports whether the updates you post may be shared.
func (b *Backend) statusSharing() bool { return b.Pref(model.PrefStatusSharing) == "on" }

// noteStatusSharing follows Allow sharing as an update your phone posted
// at ts says it, unless it was set since.
func (b *Backend) noteStatusSharing(ctx context.Context, ts time.Time, allowed bool) {
	last, _ := strconv.ParseInt(b.store.meta(ctx, metaStatusSharingTS), 10, 64)
	if ts.Unix() < last {
		return
	}
	v := "off"
	if allowed {
		v = "on"
	}
	if b.Pref(model.PrefStatusSharing) != v {
		b.log.Infof("status sharing is %s, as your phone's update of %s says", v, ts.Format(time.RFC3339))
	}
	if err := b.storePref(ctx, model.PrefStatusSharing, v); err != nil {
		b.log.Warnf("save status sharing: %v", err)
	}
	_ = b.store.setMetaValue(ctx, metaStatusSharingTS, strconv.FormatInt(ts.Unix(), 10))
}

// reshareOldStatuses reads, once, whether the updates kept by an earlier
// version may be shared, from their payloads. A text update's isn't kept:
// it may not.
func (s *msgStore) reshareOldStatuses(ctx context.Context) error {
	rows, err := s.db.QueryContext(ctx, `SELECT id, media, media_blob FROM wz_status WHERE reshare = -1`)
	if err != nil {
		return err
	}
	type row struct {
		id      string
		reshare bool
	}
	var found []row
	for rows.Next() {
		var (
			id    string
			media int
			blob  []byte
		)
		if err := rows.Scan(&id, &media, &blob); err != nil {
			rows.Close()
			return err
		}
		r := row{id: id}
		if m := mediaMessage(model.Media(media), blob); m != nil {
			r.reshare, _ = canReshare(describe(m).ctx)
		}
		found = append(found, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, r := range found {
		if _, err := s.db.ExecContext(ctx, `UPDATE wz_status SET reshare = ? WHERE id = ?`, boolInt(r.reshare), r.id); err != nil {
			return err
		}
	}
	return nil
}

// mentionedPrivately reports whether a status update mentioned you (not a
// group of yours), which lets you share it.
func (b *Backend) mentionedPrivately(ctx context.Context, statusID string) bool {
	var chat string
	if b.db.QueryRowContext(ctx, `SELECT chat FROM wz_status_mentions WHERE status = ? LIMIT 1`, statusID).Scan(&chat) != nil {
		return false
	}
	j, err := types.ParseJID(chat)
	return err == nil && j.Server != types.GroupServer
}

// ReshareStatus implements model.Backend.
func (b *Backend) ReshareStatus(statusID string) {
	ctx := b.ctx
	var (
		fromMe, reshare bool
		group, text, ft string
		media, duration int
		bg              int64
		thumb, blob     []byte
	)
	err := b.db.QueryRowContext(ctx, `SELECT from_me, reshare = 1, group_jid, text, file_type, media, duration, bg, thumb, media_blob
		FROM wz_status WHERE id = ?`, statusID).
		Scan(&fromMe, &reshare, &group, &text, &ft, &media, &duration, &bg, &thumb, &blob)
	if err != nil || fromMe || group != "" {
		b.emit(model.NoticeEvent{Text: "This status update can't be shared."})
		return
	}
	mention := !reshare && b.mentionedPrivately(ctx, statusID)
	if !reshare && !mention {
		b.emit(model.NoticeEvent{Text: "Its poster doesn't allow sharing this status update."})
		return
	}
	cli := b.connected()
	if cli == nil || cli.Store.ID == nil {
		return
	}
	st := storedStatus{
		id:     cli.GenerateMessageID(),
		sender: b.ownJID("").String(),
		fromMe: true,
		ts:     time.Now(),
		c:      content{text: text, bg: uint32(bg), media: model.Media(media), thumb: thumb, duration: duration},
	}
	st.c.file.Type = ft
	var (
		msg  *waE2E.Message
		orig *waE2E.ContextInfo
	)
	switch model.Media(media) {
	case model.MediaNone:
		msg = &waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{
			Text:           proto.String(text),
			TextArgb:       proto.Uint32(0xffffffff),
			BackgroundArgb: proto.Uint32(uint32(bg)),
			Font:           waE2E.ExtendedTextMessage_SYSTEM.Enum(),
		}}
	case model.MediaImage, model.MediaVideo:
		if msg = mediaMessage(model.Media(media), blob); msg == nil {
			b.emit(model.NoticeEvent{Text: "This status update can't be shared."})
			return
		}
		c := describe(msg)
		orig, st.c.inner = c.ctx, c.inner
	default:
		b.emit(model.NoticeEvent{Text: "This kind of status update can't be shared."})
		return
	}
	setContext(msg, reshareContext(orig, mention))
	go func() {
		// Your own update shows without a download: the poster's file,
		// when it's here, is yours too.
		src := b.mediaPath(statusChat, statusID)
		files, _ := filepath.Glob(src + ".*")
		for _, f := range append(files, src) {
			if strings.HasSuffix(f, ".part") {
				continue
			}
			(&upload{path: f}).copyTo(b.mediaPath(statusChat, st.id) + strings.TrimPrefix(f, src))
		}
		if !b.storeStatus(st) {
			return
		}
		b.log.Infof("resharing status %s as %s", statusID, st.id)
		b.sendStatus(cli, st.id, msg, "")
	}()
}

// reshareContext is the context of a reshare of an update whose context
// was orig (nil for a text update's, which isn't kept): its song's
// attribution and the kind of update it is stay, and it says it's a
// reshare. sendStatus adds your audience and whether it may be shared on.
func reshareContext(orig *waE2E.ContextInfo, mention bool) *waE2E.ContextInfo {
	kind := waE2E.ContextInfo_RESHARED_FROM_POST
	source := waStatusAttributions.StatusAttribution_StatusReshare_INTERNAL_RESHARE
	switch t := orig.GetStatusAttributionType(); {
	case mention:
		kind = waE2E.ContextInfo_RESHARED_FROM_MENTION
		source = waStatusAttributions.StatusAttribution_StatusReshare_MENTION_RESHARE
	case t == waE2E.ContextInfo_RESHARED_FROM_POST || t == waE2E.ContextInfo_RESHARED_FROM_POST_MANY_TIMES:
		kind = waE2E.ContextInfo_RESHARED_FROM_POST_MANY_TIMES
	}
	ci := &waE2E.ContextInfo{StatusAttributionType: kind.Enum()}
	if orig != nil {
		ci.StatusSourceType = orig.StatusSourceType
	}
	for _, a := range orig.GetStatusAttributions() {
		if a.GetType() == waStatusAttributions.StatusAttribution_MUSIC {
			ci.StatusAttributions = append(ci.StatusAttributions, a)
		}
	}
	ci.StatusAttributions = append(ci.StatusAttributions, &waStatusAttributions.StatusAttribution{
		Type: waStatusAttributions.StatusAttribution_RESHARE.Enum(),
		AttributionData: &waStatusAttributions.StatusAttribution_StatusReshare_{StatusReshare: &waStatusAttributions.StatusAttribution_StatusReshare{
			Source: source.Enum(),
			Metadata: &waStatusAttributions.StatusAttribution_StatusReshare_Metadata{
				HasMultipleReshares: proto.Bool(kind == waE2E.ContextInfo_RESHARED_FROM_POST_MANY_TIMES),
			},
		}},
	})
	if fe := orig.GetFeatureEligibilities(); fe != nil {
		ci.FeatureEligibilities = &waE2E.ContextInfo_FeatureEligibilities{CanReceiveMultiReact: fe.CanReceiveMultiReact}
	}
	return ci
}
