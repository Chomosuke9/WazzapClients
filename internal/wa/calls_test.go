package wa

import (
	"testing"
	"time"

	waBinary "github.com/polymorfa/hypermeow/binary"
	"github.com/polymorfa/hypermeow/proto/waSyncAction"
	"github.com/polymorfa/hypermeow/types"
	"github.com/polymorfa/hypermeow/types/events"
	"google.golang.org/protobuf/proto"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// TestLiveCalls checks what the <call> stanzas make of calls: one that
// rang out is missed and unread, one answered on the phone is answered
// and quiet, and the phone's call log record replaces what they knew.
func TestLiveCalls(t *testing.T) {
	b := testBackend(t)
	vivy := types.NewJID("524", types.HiddenUserServer)
	at := time.Unix(1_796_476_716, 0)
	meta := func(id string) types.BasicCallMeta {
		return types.BasicCallMeta{From: vivy, Timestamp: at, CallCreator: vivy, CallID: id}
	}
	call := func(id string) *model.Message {
		t.Helper()
		r, ok := b.store.message(b.ctx, vivy.String(), id)
		if !ok {
			t.Fatalf("call %s not stored", id)
		}
		return b.resolve(b.ctx, r, false)
	}

	// A voice call that rang out.
	b.onCall(&events.CallOffer{BasicCallMeta: meta("A"), Data: &waBinary.Node{Tag: "offer",
		Content: []waBinary.Node{{Tag: "audio"}}}})
	b.onCall(&events.CallTerminate{BasicCallMeta: meta("A")})
	if m := call("A"); m.Call == nil || m.Call.Video || m.Call.Outcome != model.CallMissed || m.FromMe ||
		m.Call.Title(false) != "Missed voice call" || m.Call.Group {
		t.Errorf("missed call = %+v", m.Call)
	}
	if c, _ := b.store.chat(b.ctx, vivy.String()); c.Unread != 1 {
		t.Errorf("unread after a missed call = %d", c.Unread)
	}

	// A video call answered on the phone.
	b.onCall(&events.CallOffer{BasicCallMeta: meta("B"), Data: &waBinary.Node{Tag: "offer",
		Content: []waBinary.Node{{Tag: "audio"}, {Tag: "video"}}}})
	b.onCall(&events.CallTerminate{BasicCallMeta: meta("B"), Reason: "accepted_elsewhere"})
	m := call("B")
	if m.Call == nil || !m.Call.Video || m.Call.Outcome != model.CallAnswered ||
		m.Call.Title(false) != "Video call" || m.Call.Detail(false) != "Answered on another device" {
		t.Errorf("answered call = %+v", m.Call)
	}
	if c, _ := b.store.chat(b.ctx, vivy.String()); c.Unread != 1 {
		t.Errorf("an answered call counted as unread: %d", c.Unread)
	}

	// The phone's record of it says how long it lasted.
	b.onCallRecord(&waSyncAction.CallLogRecord{CallID: proto.String("B"), CallResult: waSyncAction.CallLogRecord_CONNECTED.Enum(),
		IsIncoming: proto.Bool(true), IsVideo: proto.Bool(true), Duration: proto.Int64(15),
		StartTime: proto.Int64(at.UnixMilli()), CallCreatorJID: proto.String(vivy.String())})
	if m := call("B"); m.Call.Secs != 15 || m.Call.Detail(false) != "15 secs" {
		t.Errorf("after the record: %+v, %q", m.Call, m.Call.Detail(false))
	}

	// One silenced by Do Not Disturb, known from its record alone.
	b.onCallRecord(&waSyncAction.CallLogRecord{CallID: proto.String("C"), CallResult: waSyncAction.CallLogRecord_MISSED.Enum(),
		IsIncoming: proto.Bool(true), IsDndMode: proto.Bool(true), StartTime: proto.Int64(at.Unix()),
		CallCreatorJID: proto.String(vivy.String())})
	if m := call("C"); m.Call.Outcome != model.CallSilenced || m.Call.Title(false) != "Silenced voice call" ||
		m.Call.Detail(false) != `While in "Do Not Disturb"` || !m.Time.Equal(at) {
		t.Errorf("silenced call = %+v at %v", m.Call, m.Time)
	}
}

// TestCallWords checks the card's lines.
func TestCallWords(t *testing.T) {
	for _, tc := range []struct {
		c             model.Call
		fromMe        bool
		title, detail string
	}{
		{model.Call{}, false, "Missed voice call", "Call back on your phone"},
		{model.Call{Video: true, Outcome: model.CallSilenced}, false, "Silenced video call", `While in "Do Not Disturb"`},
		{model.Call{Outcome: model.CallSilenced, Secs: 15, Group: true, Joined: 1}, false, "Silenced voice call", "15 secs · 1 joined"},
		{model.Call{Video: true, Outcome: model.CallAnswered, Secs: 15}, false, "Video call", "15 secs"},
		{model.Call{}, true, "Voice call", "No answer"},
		{model.Call{Outcome: model.CallAnswered, Secs: 3725}, true, "Voice call", "1 hr 2 mins"},
	} {
		if got := tc.c.Title(tc.fromMe); got != tc.title {
			t.Errorf("%+v title = %q, want %q", tc.c, got, tc.title)
		}
		if got := tc.c.Detail(tc.fromMe); got != tc.detail {
			t.Errorf("%+v detail = %q, want %q", tc.c, got, tc.detail)
		}
	}
}
