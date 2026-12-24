package wa

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/polymorfa/hypermeow"
	"github.com/polymorfa/hypermeow/proto/waE2E"
	"github.com/polymorfa/hypermeow/types"
	"google.golang.org/protobuf/proto"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// PostStatus implements model.Backend. The update is stored in wz_status
// at once, so it shows in your own thread while it uploads; if it can't be
// sent, it is taken out again.
func (b *Backend) PostStatus(p model.StatusPost) {
	cli := b.connected()
	if cli == nil || cli.Store.ID == nil {
		return
	}
	if p.Share != nil {
		b.shareStatus(cli, p)
		return
	}
	if p.GroupID != "" {
		j, err := types.ParseJID(p.GroupID)
		if err != nil || j.Server != types.GroupServer {
			b.emit(model.NoticeEvent{Text: "Invalid group for status."})
			return
		}
	}
	if p.File == nil && strings.TrimSpace(p.Text) == "" {
		return
	}
	st := storedStatus{
		group:  p.GroupID,
		id:     cli.GenerateMessageID(),
		sender: b.ownJID("").String(),
		fromMe: true,
		ts:     time.Now(),
		c:      content{text: p.Text, bg: p.Background},
	}
	if p.File == nil {
		msg := &waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{
			Text:           proto.String(p.Text),
			TextArgb:       proto.Uint32(0xffffffff),
			BackgroundArgb: proto.Uint32(p.Background),
			Font:           waE2E.ExtendedTextMessage_FontType(p.Font).Enum(),
		}}
		if !b.storeStatus(st) {
			return
		}
		go b.sendStatus(cli, st.id, msg, p.GroupID)
		return
	}

	b.postStatusFile(cli, p, st, nil)
}

// statusExtra is what a shared channel post's status adds to its file:
// its context and annotations, and done, run once the file is read.
type statusExtra struct {
	ci   *waE2E.ContextInfo
	ann  []*waE2E.InteractiveAnnotation
	done func()
}

// postStatusFile posts p's photo or video as st, with ex (a shared channel
// post's) when it isn't nil.
func (b *Backend) postStatusFile(cli *whatsmeow.Client, p model.StatusPost, st storedStatus, ex *statusExtra) {
	started := false
	defer func() {
		if !started && ex != nil && ex.done != nil {
			ex.done()
		}
	}()
	a := *p.File
	name := filepath.Base(a.Path)
	m := &model.Message{ID: st.id, ChatID: statusChat, FromMe: true, Kind: model.KindImage, Media: a.Media,
		Text: p.Text, FileName: name, FileType: fileType(a)}
	up := upload{path: a.Path}
	switch a.Media {
	case model.MediaImage:
		if err := up.prepareImage(a.Quality); err != nil {
			b.emit(model.NoticeEvent{Text: "Couldn't read the photo " + name + "."})
			return
		}
		m.Thumb, m.FileType = up.thumb, "image/jpeg"
		if up.png {
			m.FileType = "image/png"
		}
		// Your own update shows without a download.
		up.keep(b.mediaPath(statusChat, m.ID))
	case model.MediaVideo:
		if _, err := os.Stat(a.Path); err != nil {
			b.emit(model.NoticeEvent{Text: "Couldn't read " + name + "."})
			return
		}
		m.Duration = mp4Seconds(a.Path)
	case model.MediaVoice, model.MediaAudio:
		if p.GroupID == "" {
			b.emit(model.NoticeEvent{Text: "Audio posting is available for group status."})
			return
		}
		if _, err := os.Stat(a.Path); err != nil {
			b.emit(model.NoticeEvent{Text: "Couldn't read " + name + "."})
			return
		}
	default:
		b.emit(model.NoticeEvent{Text: "This file cannot be posted as a status."})
		return
	}
	st.c.media, st.c.thumb, st.c.duration = a.Media, m.Thumb, m.Duration
	st.c.file.Type = m.FileType
	if !b.storeStatus(st) {
		return
	}
	started = true
	go func() {
		if ex != nil && ex.done != nil {
			defer ex.done()
		}
		if m.Media == model.MediaVideo || m.Media == model.MediaAudio || m.Media == model.MediaVoice {
			if st, err := os.Stat(a.Path); err == nil && st.Size() <= maxLocalCopy {
				// Your own update plays without a download. Copied here,
				// not on the UI goroutine that posts it.
				up.copyTo(b.mediaFilePath(m))
			}
		}
		ctx, cancel := context.WithTimeout(b.ctx, 30*time.Minute)
		defer cancel()
		videoStill(m, &up)
		msg, inner := fileMessage(m, up, p.Text, nil, false)
		if ex != nil {
			setContext(msg, ex.ci)
			switch x := inner.(type) {
			case *waE2E.ImageMessage:
				x.Annotations = ex.ann
			case *waE2E.VideoMessage:
				x.Annotations = ex.ann
			}
		}
		res, err := up.push(ctx, cli, m.Media, false)
		if err != nil {
			b.statusFailed(st.id, err)
			return
		}
		uploaded(inner, res)
		// Kept so a reply to it can quote it.
		if _, err := b.db.ExecContext(b.ctx, `UPDATE wz_status SET media_blob = ? WHERE id = ?`, marshal(inner), st.id); err != nil {
			b.log.Warnf("store status media %s: %v", st.id, err)
		}
		b.emit(model.MediaEvent{ChatID: statusChat, MsgID: st.id})
		b.sendStatus(cli, st.id, msg, p.GroupID)
	}()
}

// pendingStatus marks, in wz_meta, an update of yours that hasn't been
// sent yet. If the app quits before it is, dropPendingStatuses takes it
// out on the next start, so it doesn't show as posted.
const pendingStatus = "status-pending:"

// storeStatus keeps your new update and announces it.
func (b *Backend) storeStatus(st storedStatus) bool {
	err := b.store.setMetaValue(b.ctx, pendingStatus+st.id, "1")
	if err == nil {
		err = b.store.putStatus(b.ctx, b.db, st)
	}
	if err != nil {
		b.log.Errorf("store status %s: %v", st.id, err)
		b.emit(model.NoticeEvent{Text: "Couldn't post your status."})
		return false
	}
	b.emit(model.StatusEvent{})
	return true
}

// sendStatus sends a status update to the audience your status privacy
// chose (statusAudience).
func (b *Backend) sendStatus(cli *whatsmeow.Client, id string, msg *waE2E.Message, group string) {
	b.sendStatusExtra(cli, whatsmeow.SendRequestExtra{ID: id}, msg, group)
}

// sendStatusExtra is sendStatus with what else extra says of the stanza.
func (b *Backend) sendStatusExtra(cli *whatsmeow.Client, extra whatsmeow.SendRequestExtra, msg *waE2E.Message, group string) error {
	id := extra.ID
	if !cli.IsConnected() {
		err := errors.New("offline")
		b.statusFailed(id, err)
		return err
	}
	to := types.StatusBroadcastJID
	if group != "" {
		to, _ = types.ParseJID(group) // validated by PostStatus
		msg, extra = groupStatusMessage(msg)
		extra.ID = id
	} else {
		meta, recipients, err := b.statusAudience(b.ctx)
		if err != nil {
			b.statusFailed(id, err)
			return err
		}
		extra.StatusRecipients = recipients
		b.log.Infof("posting status %s to %d people", id, len(recipients))
		ci := describe(msg).ctx
		if ci == nil {
			ci = &waE2E.ContextInfo{}
		}
		ci.PosterStatusID = proto.String(posterStatusID())
		ci.StatusAudienceMetadata = meta
		// Whether those who see it may share it, as Status privacy's
		// Allow sharing says (statusreshare.go).
		if ci.FeatureEligibilities == nil {
			ci.FeatureEligibilities = &waE2E.ContextInfo_FeatureEligibilities{}
		}
		ci.FeatureEligibilities.CanBeReshared = proto.Bool(b.statusSharing())
		setContext(msg, ci)
		if meta != nil {
			emoji, name := audienceLabel(meta)
			if _, err := b.db.ExecContext(b.ctx, `UPDATE wz_status SET audience = ?, audience_emoji = ? WHERE id = ?`, name, emoji, id); err != nil {
				b.log.Warnf("status %s audience: %v", id, err)
			}
		}
	}
	if _, err := b.sendMessage(b.ctx, cli, to, msg, extra); err != nil {
		b.statusFailed(id, err)
		return err
	}
	if _, err := b.db.ExecContext(b.ctx, `DELETE FROM wz_meta WHERE key = ?`, pendingStatus+id); err != nil {
		b.log.Warnf("status %s sent: %v", id, err)
	}
	return nil
}

// statusFailed takes an update that couldn't be sent back out. When the
// app is closing, the database may be gone already; the update is still
// marked pending then, and goes on the next start.
func (b *Backend) statusFailed(id string, err error) {
	b.log.Errorf("post status %s: %v", id, err)
	b.dropStatus(b.ctx, id)
	text := "Couldn't post your status."
	if errors.Is(err, errStatusAudience) {
		text = "Your status wasn't posted: the audience you chose has nobody in it, or hasn't synced from your phone yet. " +
			"Check Status privacy, then try again."
	}
	b.emit(model.NoticeEvent{Text: text})
	b.emit(model.StatusEvent{})
}

// dropStatus deletes an unsent update of yours, its media and its mark.
func (b *Backend) dropStatus(ctx context.Context, id string) {
	if _, err := b.db.ExecContext(ctx, `DELETE FROM wz_status WHERE id = ?`, id); err != nil {
		return // keep the mark, to try again on the next start
	}
	path := b.mediaPath(statusChat, id)
	files, _ := filepath.Glob(path + ".*")
	for _, p := range append(files, path) {
		_ = os.Remove(p)
	}
	_, _ = b.db.ExecContext(ctx, `DELETE FROM wz_meta WHERE key = ?`, pendingStatus+id)
}

// dropPendingStatuses takes out the updates the app quit before sending.
func (b *Backend) dropPendingStatuses(ctx context.Context) {
	rows, err := b.db.QueryContext(ctx, `SELECT key FROM wz_meta WHERE key LIKE ?`, pendingStatus+"%")
	if err != nil {
		return
	}
	var ids []string
	for rows.Next() {
		var k string
		if rows.Scan(&k) == nil {
			ids = append(ids, strings.TrimPrefix(k, pendingStatus))
		}
	}
	rows.Close()
	for _, id := range ids {
		b.log.Warnf("status %s was never sent; dropping it", id)
		b.dropStatus(ctx, id)
	}
}
