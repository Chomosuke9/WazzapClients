package wa

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	_ "image/png" // profile photos may be PNG
	"os"
	"strconv"
	"time"

	_ "golang.org/x/image/webp" // or WebP

	"github.com/polymorfa/hypermeow"
	"github.com/polymorfa/hypermeow/appstate"
	waBinary "github.com/polymorfa/hypermeow/binary"
	mstore "github.com/polymorfa/hypermeow/store"
	"github.com/polymorfa/hypermeow/types"
	"github.com/polymorfa/hypermeow/types/events"

	"github.com/chomosuke9/wazzapclients/internal/model"
	"github.com/chomosuke9/wazzapclients/internal/photo"
)

// Meta keys of the account details. accountKey caches what the server
// returned last (privacy, about, blocked contacts), so Settings shows
// them offline too.
const (
	accountKey      = "account"
	linkedKey       = "linked_at"     // when this device was paired (RFC 3339)
	defaultTimerKey = "default_timer" // seconds; set by history sync and SetDefaultTimer
	// prefSecurityNotify mirrors the UI's pref of the same name: show a
	// notice when a contact's security code changes. On unless "off", as
	// WhatsApp Web's toggle starts.
	prefSecurityNotify = "security_notifications"
)

// profilePhotoSize is the side of the square picture WhatsApp keeps.
const profilePhotoSize = 640

// Account implements model.Backend.
func (b *Backend) Account() *model.Account {
	ctx := b.ctx
	a := new(model.Account)
	if raw := b.store.meta(ctx, accountKey); raw != "" {
		_ = json.Unmarshal([]byte(raw), a)
	}
	if t, err := time.Parse(time.RFC3339, b.store.meta(ctx, linkedKey)); err == nil {
		a.Linked = t
	}
	if v := b.store.meta(ctx, defaultTimerKey); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			a.DefaultTimer, a.TimerKnown = time.Duration(n)*time.Second, true
		}
	}
	if cli := b.client(); cli != nil {
		if cli.Store.ID != nil {
			id := cli.Store.ID.ToNonAD()
			a.ID, a.Phone = id.String(), formatPhone(id.User)
		}
		if !cli.Store.LID.IsEmpty() {
			a.LID = cli.Store.LID.ToNonAD().String()
		}
		if cli.Store.PushName != "" {
			a.Name = cli.Store.PushName
		}
		if !b.accountFetched.Swap(true) {
			go b.refreshAccount()
		}
	}
	return a
}

// saveAccount applies change to the cached account details and announces
// the result.
func (b *Backend) saveAccount(change func(a *model.Account)) {
	b.accountMu.Lock()
	defer b.accountMu.Unlock()
	ctx := b.ctx
	var a model.Account
	if raw := b.store.meta(ctx, accountKey); raw != "" {
		_ = json.Unmarshal([]byte(raw), &a)
	}
	change(&a)
	out, _ := json.Marshal(&a)
	_ = b.store.setMetaValue(ctx, accountKey, string(out))
	b.emit(model.AccountEvent{})
}

// refreshAccount fetches your about text, privacy settings and blocked
// contacts.
func (b *Backend) refreshAccount() {
	cli := b.client()
	if cli == nil || !cli.IsConnected() || cli.Store.ID == nil {
		b.accountFetched.Store(false) // try again when asked next
		return
	}
	ctx, cancel := context.WithTimeout(b.ctx, 30*time.Second)
	defer cancel()
	me := cli.Store.ID.ToNonAD()
	if info, err := cli.GetUserInfo(ctx, []types.JID{me}); err != nil {
		b.log.Debugf("own user info: %v", err)
	} else if u, ok := info[me]; ok {
		b.saveAccount(func(a *model.Account) { a.About, a.Username = u.Status, u.Username })
	}
	if ps, err := cli.TryFetchPrivacySettings(ctx, true); err != nil {
		b.log.Debugf("privacy settings: %v", err)
	} else {
		b.saveAccount(func(a *model.Account) { a.Privacy = privacyMap(ps) })
	}
	b.refreshBlocklist(ctx)
	b.refreshDefaultTimer(ctx, me)
	b.refreshBots()
}

// refreshDefaultTimer asks the server for your default message timer.
// History sync brings it only when a device is linked, so a device linked
// earlier (or whose sync didn't carry it) showed "Unknown" where WhatsApp
// shows the setting (Off, most often).
func (b *Backend) refreshDefaultTimer(ctx context.Context, me types.JID) {
	cli := b.client()
	if cli == nil {
		return
	}
	modes, err := cli.GetDisappearingModes(ctx, []types.JID{me})
	if err != nil {
		b.log.Debugf("default timer: %v", err)
		return
	}
	m, ok := modes[me]
	if !ok {
		return
	}
	v := strconv.Itoa(int(m.Duration.Seconds()))
	if b.store.meta(ctx, defaultTimerKey) == v {
		return
	}
	_ = b.store.setMetaValue(ctx, defaultTimerKey, v)
	b.emit(model.AccountEvent{})
}

func (b *Backend) refreshBlocklist(ctx context.Context) {
	cli := b.client()
	if cli == nil {
		return
	}
	list, err := cli.GetBlocklist(ctx, "")
	if err != nil {
		b.log.Debugf("blocklist: %v", err)
		return
	}
	b.setBlocklist(ctx, list)
}

func (b *Backend) setBlocklist(ctx context.Context, list *types.Blocklist) {
	if list == nil {
		return
	}
	// The list gives each LID its phone number (pn_jid), inactive
	// accounts' too; hypermeow keeps only the active ones' mappings, so
	// the rest were listed by their bare LID where WhatsApp shows the
	// number. Keep them all, then name each.
	var maps []mstore.LIDMapping
	cli := b.client()
	for _, it := range list.Items {
		if it.LID.Server == types.HiddenUserServer && it.PN.Server == types.DefaultUserServer && !it.Active {
			maps = append(maps, mstore.LIDMapping{LID: it.LID, PN: it.PN})
		}
	}
	if len(maps) > 0 && cli != nil {
		if err := cli.Store.LIDs.PutManyLIDMappings(ctx, maps); err != nil {
			b.log.Debugf("blocklist LID mappings: %v", err)
		} else {
			b.names.clear()
		}
	}
	blocked := make([]model.Contact, 0, len(list.Items))
	for _, it := range list.Items {
		j := b.canonical(ctx, it.LID)
		c := model.Contact{ID: j.String(), Name: b.chatName(ctx, j), Inactive: !it.Active}
		if !it.PN.IsEmpty() {
			c.Phone = formatPhone(it.PN.User)
			if c.Name == j.User {
				c.Name = c.Phone
			}
		}
		blocked = append(blocked, c)
	}
	b.saveAccount(func(a *model.Account) { a.Blocked, a.BlockedKnown = blocked, true })
}

func privacyMap(ps *types.PrivacySettings) map[string]string {
	m := map[string]string{}
	set := func(k string, v types.PrivacySetting) {
		if v != types.PrivacySettingUndefined {
			m[k] = string(v)
		}
	}
	set(model.PrivacyLastSeen, ps.LastSeen)
	set(model.PrivacyOnline, ps.Online)
	set(model.PrivacyPhoto, ps.Profile)
	set(model.PrivacyAbout, ps.Status)
	set(model.PrivacyGroups, ps.GroupAdd)
	set(model.PrivacyReadReceipts, ps.ReadReceipts)
	set(model.PrivacyDefense, ps.Defense)
	return m
}

// onAccountEvent handles the hypermeow events that change account details.
func (b *Backend) onAccountEvent(evt any) {
	ctx := b.ctx
	switch e := evt.(type) {
	case *events.PairSuccess:
		_ = b.store.setMetaValue(ctx, linkedKey, time.Now().Format(time.RFC3339))
	case *events.PrivacySettings:
		ps := e.NewSettings
		b.saveAccount(func(a *model.Account) { a.Privacy = privacyMap(&ps) })
	case *events.Blocklist:
		go func() {
			ctx, cancel := context.WithTimeout(b.ctx, 30*time.Second)
			defer cancel()
			b.refreshBlocklist(ctx)
		}()
	case *events.PushNameSetting:
		b.emit(model.AccountEvent{})
	case *events.Picture:
		b.onPicture(e)
	case *events.IdentityChange:
		if b.Pref(prefSecurityNotify) == "off" || e.JID.Server == types.GroupServer {
			return
		}
		name := b.chatName(ctx, b.canonical(ctx, e.JID))
		b.emit(model.NoticeEvent{Text: "Your security code with " + name + " changed."})
	}
}

// SetProfileName implements model.Backend.
func (b *Backend) SetProfileName(name string) {
	cli := b.connected()
	if cli == nil || name == "" {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(b.ctx, 30*time.Second)
		defer cancel()
		if err := b.setPushName(ctx, cli, name); err != nil {
			b.log.Warnf("set push name: %v", err)
			b.emit(model.NoticeEvent{Text: "Couldn't change your name."})
		}
	}()
}

func (b *Backend) setPushName(ctx context.Context, cli *whatsmeow.Client, name string) error {
	if err := cli.SendAppState(ctx, appstate.BuildSettingPushName(name)); err != nil {
		return err
	}
	cli.Store.PushName = name
	if err := cli.Store.Save(ctx); err != nil {
		b.log.Warnf("save push name: %v", err)
	}
	b.names.clear()
	b.emit(model.AccountEvent{})
	return nil
}

// SetAbout implements model.Backend.
func (b *Backend) SetAbout(about string) {
	cli := b.connected()
	if cli == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(b.ctx, 30*time.Second)
		defer cancel()
		// The GraphQL mutation is refused for some accounts (400 Bad
		// Request); the older status IQ still works for them.
		if err := cli.SetStatusMessage(ctx, types.SetStatusInput{Text: &about}); err != nil {
			b.log.Debugf("set about (mex): %v", err)
			if _, err := cli.DangerousInternals().SendIQ(ctx, whatsmeow.DangerousInfoQuery{
				Namespace: "status",
				Type:      "set",
				To:        types.ServerJID,
				Content:   []waBinary.Node{{Tag: "status", Content: []byte(about)}},
			}); err != nil {
				b.log.Warnf("set about: %v", err)
				b.emit(model.NoticeEvent{Text: "Couldn't change your about."})
				return
			}
		}
		b.saveAccount(func(a *model.Account) { a.About = about })
	}()
}

// SetProfilePhoto implements model.Backend. The picture is cropped to a
// centered square and scaled down to profilePhotoSize.
func (b *Backend) SetProfilePhoto(path string) {
	cli := b.connected()
	if cli == nil || cli.Store.ID == nil {
		return
	}
	me := cli.Store.ID.ToNonAD().String()
	go func() {
		var data []byte
		if path != "" {
			var err error
			if data, err = profilePhoto(path); err != nil {
				b.log.Warnf("profile photo %s: %v", path, err)
				b.emit(model.NoticeEvent{Text: "That picture can't be used."})
				return
			}
		}
		ctx, cancel := context.WithTimeout(b.ctx, 60*time.Second)
		defer cancel()
		// Your own picture is set without a target.
		if _, err := cli.SetGroupPhoto(ctx, types.EmptyJID, data); err != nil {
			b.log.Warnf("set profile photo: %v", err)
			b.emit(model.NoticeEvent{Text: "Couldn't change your profile picture."})
			return
		}
		b.fetchAvatar(me)
		if path == "" {
			b.emit(model.NoticeEvent{Text: "Profile picture removed"})
		} else {
			b.emit(model.NoticeEvent{Text: "Profile picture updated"})
		}
	}()
}

// profilePhoto reads a picture and returns it as a square JPEG.
func profilePhoto(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if cfg, _, err := image.DecodeConfig(f); err != nil {
		return nil, err
	} else if cfg.Width*cfg.Height > 50_000_000 {
		return nil, fmt.Errorf("picture too large: %dx%d", cfg.Width, cfg.Height)
	}
	if _, err := f.Seek(0, 0); err != nil {
		return nil, err
	}
	img, _, err := image.Decode(f)
	if err != nil {
		return nil, err
	}
	r := img.Bounds()
	side := min(r.Dx(), r.Dy())
	sq := image.Rectangle{Min: image.Pt(r.Min.X+(r.Dx()-side)/2, r.Min.Y+(r.Dy()-side)/2)}
	sq.Max = sq.Min.Add(image.Pt(side, side))
	sub, ok := img.(interface {
		SubImage(image.Rectangle) image.Image
	})
	if !ok {
		return nil, fmt.Errorf("can't crop %T", img)
	}
	out := min(side, profilePhotoSize)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, photo.Shrink(sub.SubImage(sq), out, out), &jpeg.Options{Quality: 90}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// SetPrivacy implements model.Backend.
func (b *Backend) SetPrivacy(key, value string) {
	cli := b.connected()
	if cli == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(b.ctx, 30*time.Second)
		defer cancel()
		ps, err := cli.SetPrivacySetting(ctx, types.PrivacySettingType(key), types.PrivacySetting(value))
		if err != nil {
			b.log.Warnf("set privacy %s=%s: %v", key, value, err)
			b.emit(model.NoticeEvent{Text: "Couldn't change the privacy setting."})
			b.emit(model.AccountEvent{}) // back to the old value
			return
		}
		b.saveAccount(func(a *model.Account) { a.Privacy = privacyMap(&ps) })
	}()
}

// SetDefaultTimer implements model.Backend.
func (b *Backend) SetDefaultTimer(d time.Duration) {
	cli := b.connected()
	if cli == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(b.ctx, 30*time.Second)
		defer cancel()
		if err := cli.SetDefaultDisappearingTimer(ctx, d); err != nil {
			b.log.Warnf("set default timer: %v", err)
			b.emit(model.NoticeEvent{Text: "Couldn't change the default message timer."})
			b.emit(model.AccountEvent{})
			return
		}
		_ = b.store.setMetaValue(ctx, defaultTimerKey, strconv.Itoa(int(d.Seconds())))
		b.emit(model.AccountEvent{})
	}()
}
