package wa

import (
	"testing"
	"time"

	"github.com/polymorfa/hypermeow/proto/waE2E"
	"github.com/polymorfa/hypermeow/proto/waStatusAttributions"
	"github.com/polymorfa/hypermeow/types"
	"github.com/polymorfa/hypermeow/types/events"
	"google.golang.org/protobuf/proto"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// sharable is a context saying whether a status may be shared, or none
// when allowed is nil.
func sharable(allowed *bool) *waE2E.ContextInfo {
	if allowed == nil {
		return nil
	}
	return &waE2E.ContextInfo{FeatureEligibilities: &waE2E.ContextInfo_FeatureEligibilities{
		CanBeReshared: allowed, CanReceiveMultiReact: proto.Bool(true)}}
}

func statusEvent(id string, fromMe bool, ts time.Time, ci *waE2E.ContextInfo) *events.Message {
	img := &waE2E.ImageMessage{Mimetype: proto.String("image/jpeg"), Caption: proto.String("pic " + id), ContextInfo: ci}
	e := &events.Message{Message: &waE2E.Message{ImageMessage: img}}
	e.Info.ID = id
	e.Info.Chat = types.StatusBroadcastJID
	e.Info.Sender = types.NewJID("1", types.HiddenUserServer)
	e.Info.IsFromMe = fromMe
	e.Info.Timestamp = ts
	return e
}

// Someone's update may be shared when its poster allowed it, and your
// phone's updates say whether yours may, the newest winning.
func TestStatusReshareFlags(t *testing.T) {
	b := testBackend(t)
	now := time.Now()
	b.onStatus(statusEvent("yes", false, now, sharable(proto.Bool(true))))
	b.onStatus(statusEvent("no", false, now, sharable(proto.Bool(false))))
	b.onStatus(statusEvent("unsaid", false, now, nil))
	got := map[string]bool{}
	for _, th := range b.Statuses() {
		for _, u := range th.Updates {
			got[u.ID] = u.Reshare
		}
	}
	if !got["yes"] || got["no"] || got["unsaid"] {
		t.Errorf("reshare = %v", got)
	}

	if b.statusSharing() {
		t.Fatal("sharing is on before the phone said so")
	}
	b.onStatus(statusEvent("mine1", true, now.Add(-time.Hour), sharable(proto.Bool(true))))
	if !b.statusSharing() {
		t.Error("your phone's update allowing sharing didn't turn it on")
	}
	// An older one, coming late, doesn't undo it; nor does one that says nothing.
	b.onStatus(statusEvent("mine0", true, now.Add(-2*time.Hour), sharable(proto.Bool(false))))
	b.onStatus(statusEvent("mine2", true, now, nil))
	if !b.statusSharing() {
		t.Error("an older update or one without the flag turned sharing off")
	}
	b.onStatus(statusEvent("mine3", true, now.Add(-30*time.Minute), sharable(proto.Bool(false))))
	if b.statusSharing() {
		t.Error("a newer update not allowing sharing left it on")
	}
	// Set here, it stands until the phone posts a newer update.
	b.SetPref(model.PrefStatusSharing, "on")
	b.onStatus(statusEvent("mine4", true, now.Add(-time.Minute), sharable(proto.Bool(false))))
	if !b.statusSharing() {
		t.Error("an update older than the setting changed it")
	}
}

// Updates kept by an earlier version get their flag from their payload.
func TestReshareOldStatuses(t *testing.T) {
	b := testBackend(t)
	img := &waE2E.ImageMessage{ContextInfo: sharable(proto.Bool(true))}
	for _, st := range []storedStatus{
		{id: "img", sender: "1@lid", ts: time.Now(), c: content{media: model.MediaImage, inner: img}},
		{id: "txt", sender: "1@lid", ts: time.Now(), c: content{text: "hello"}},
	} {
		if err := b.store.putStatus(b.ctx, b.db, st); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := b.db.Exec(`UPDATE wz_status SET reshare = -1`); err != nil {
		t.Fatal(err)
	}
	if err := b.store.reshareOldStatuses(b.ctx); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]int{"img": 1, "txt": 0} {
		var v int
		if err := b.db.QueryRow(`SELECT reshare FROM wz_status WHERE id = ?`, id).Scan(&v); err != nil || v != want {
			t.Errorf("%s: reshare = %d (%v), want %d", id, v, err, want)
		}
	}
}

func TestReshareContext(t *testing.T) {
	music := &waStatusAttributions.StatusAttribution{Type: waStatusAttributions.StatusAttribution_MUSIC.Enum()}
	orig := &waE2E.ContextInfo{
		StatusSourceType:     waE2E.ContextInfo_VIDEO.Enum(),
		StatusAttributions:   []*waStatusAttributions.StatusAttribution{music, {Type: waStatusAttributions.StatusAttribution_STATUS_MENTION.Enum()}},
		FeatureEligibilities: &waE2E.ContextInfo_FeatureEligibilities{CanBeReshared: proto.Bool(true), CanReceiveMultiReact: proto.Bool(true)},
		MentionedJID:         []string{"2@s.whatsapp.net"},
	}
	reshareOf := func(ci *waE2E.ContextInfo) *waStatusAttributions.StatusAttribution_StatusReshare {
		for _, a := range ci.GetStatusAttributions() {
			if a.GetType() == waStatusAttributions.StatusAttribution_RESHARE {
				return a.GetStatusReshare()
			}
		}
		return nil
	}

	ci := reshareContext(orig, false)
	if ci.GetStatusAttributionType() != waE2E.ContextInfo_RESHARED_FROM_POST || ci.GetStatusSourceType() != waE2E.ContextInfo_VIDEO {
		t.Errorf("reshare context = %v", ci)
	}
	if len(ci.GetStatusAttributions()) != 2 || ci.GetStatusAttributions()[0] != music {
		t.Errorf("attributions = %v, want the song's and the reshare's", ci.GetStatusAttributions())
	}
	if r := reshareOf(ci); r.GetSource() != waStatusAttributions.StatusAttribution_StatusReshare_INTERNAL_RESHARE || r.GetMetadata().GetHasMultipleReshares() {
		t.Errorf("reshare attribution = %v", r)
	}
	if len(ci.GetMentionedJID()) != 0 || ci.GetFeatureEligibilities().CanBeReshared != nil || !ci.GetFeatureEligibilities().GetCanReceiveMultiReact() {
		t.Errorf("kept the poster's context: %v", ci)
	}

	again := reshareContext(ci, false)
	if again.GetStatusAttributionType() != waE2E.ContextInfo_RESHARED_FROM_POST_MANY_TIMES || !reshareOf(again).GetMetadata().GetHasMultipleReshares() {
		t.Errorf("a reshare of a reshare = %v", again)
	}
	m := reshareContext(nil, true)
	if m.GetStatusAttributionType() != waE2E.ContextInfo_RESHARED_FROM_MENTION ||
		reshareOf(m).GetSource() != waStatusAttributions.StatusAttribution_StatusReshare_MENTION_RESHARE {
		t.Errorf("a mention's reshare = %v", m)
	}
}
