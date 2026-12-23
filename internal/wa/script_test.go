package wa

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"slices"
	"strings"
	"testing"
	"time"

	whatsmeow "github.com/polymorfa/hypermeow"
	waBinary "github.com/polymorfa/hypermeow/binary"
	"github.com/polymorfa/hypermeow/proto/waCommon"
	"github.com/polymorfa/hypermeow/proto/waE2E"
	"github.com/polymorfa/hypermeow/store"
	"github.com/polymorfa/hypermeow/types"
	"github.com/polymorfa/hypermeow/types/events"
	waLog "github.com/polymorfa/hypermeow/util/log"
	"google.golang.org/protobuf/proto"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// Every function scripts are given is done, and nothing else is.
func TestScriptCalls(t *testing.T) {
	names := append(slices.Clone(model.ScriptCalls), model.ScriptInternals...)
	names = slices.DeleteFunc(names, func(n string) bool { return n == "listen" }) // ScriptCall's own
	for _, n := range names {
		if scriptCalls[n] == nil {
			t.Errorf("%s isn't done", n)
		}
	}
	for n := range scriptCalls {
		if !slices.Contains(names, n) {
			t.Errorf("%s isn't in model.ScriptCalls", n)
		}
	}
	b := testBackend(t)
	if _, err := b.ScriptCall(b.ctx, "groupCreate", nil); err == nil || !strings.Contains(err.Error(), "offline") {
		t.Errorf("offline: %v", err)
	}
	// What's wrong with an argument ends a call before it asks for anything.
	func() {
		defer func() {
			if p, ok := recover().(badArg); !ok || !strings.Contains(p.Error(), "isn't a jid") {
				t.Errorf("a wrong jid: %v", p)
			}
		}()
		_, _ = scriptCalls["groupJoinApprovalMode"](&call{b: b, ctx: b.ctx, args: []any{"nobody", "on"}})
	}()
}

// jsonOf is a script's value as JSON has it.
func jsonOf(v any) string {
	var plain func(v any) any
	plain = func(v any) any {
		switch v := v.(type) {
		case model.Fields:
			m := map[string]any{}
			for i := 0; i+1 < len(v); i += 2 {
				m[v[i].(string)] = plain(v[i+1])
			}
			return m
		case []any:
			l := []any{}
			for _, x := range v {
				l = append(l, plain(x))
			}
			return l
		}
		return v
	}
	d, _ := json.Marshal(plain(v))
	return string(d)
}

// hypermeow's events reach scripts as Baileys', with people by their LID.
func TestScriptEvents(t *testing.T) {
	b := testBackend(t)
	pn, lid := types.NewJID("62822", types.DefaultUserServer), types.NewJID("22", types.HiddenUserServer)
	me := types.NewJID("62811", types.DefaultUserServer)
	dev := &store.Device{ID: &me, LID: types.NewJID("11", types.HiddenUserServer), LIDs: &oneLID{pn: pn, lid: lid}}
	b.cli = whatsmeow.NewClient(dev, waLog.Noop)
	group := types.NewJID("123", types.GroupServer)
	at := time.Unix(1766500000, 0)
	in := func(m *waE2E.Message, chat types.JID, status bool) *events.Message {
		return &events.Message{Info: types.MessageInfo{MessageSource: types.MessageSource{Chat: chat, Sender: pn, IsGroup: chat == group}, ID: "R", Timestamp: at, PushName: "Budi"}, Message: m}
	}
	reaction := &waE2E.Message{ReactionMessage: &waE2E.ReactionMessage{Text: proto.String("👍"),
		Key: &waCommon.MessageKey{ID: proto.String("MINE"), FromMe: proto.Bool(false), RemoteJID: proto.String("62811@s.whatsapp.net")}}}
	for _, c := range []struct {
		what string
		ev   any
		want []string
	}{
		{"join", &events.GroupInfo{JID: group, Sender: &me, Join: []types.JID{pn}}, []string{`group-participants.update {"action":"add","author":"62811@s.whatsapp.net","id":"123@g.us","participants":["22@lid"]}`}},
		{"subject", &events.GroupInfo{JID: group, Name: &types.GroupName{Name: "New"}, Announce: &types.GroupAnnounce{IsAnnounce: true}}, []string{`"announce":true`, `"subject":"New"`}},
		{"call", &events.CallOffer{BasicCallMeta: types.BasicCallMeta{CallCreator: pn, CallID: "C", Timestamp: at}, Data: &waBinary.Node{}}, []string{`call [{"chatId":"22@lid","date":1766500000000,"from":"22@lid","id":"C"`, `"status":"offer"`}},
		{"read", &events.Receipt{MessageSource: types.MessageSource{Chat: pn, Sender: pn}, MessageIDs: []string{"M"}, Type: types.ReceiptTypeRead, Timestamp: at}, []string{`messages.update [{"key":{"fromMe":true,"id":"M","remoteJid":"22@lid"},"update":{"status":4}}]`, `"readTimestamp":1766500000`}},
		{"group receipt", &events.Receipt{MessageSource: types.MessageSource{Chat: group, Sender: pn, IsGroup: true}, MessageIDs: []string{"M"}, Timestamp: at}, []string{`message-receipt.update [{"key"`, `"receiptTimestamp":1766500000,"userJid":"22@lid"`}},
		{"reaction", in(reaction, pn, false), []string{`messages.reaction [{"key":{"fromMe":true,"id":"MINE","remoteJid":"22@lid"},"reaction":{"key":{"fromMe":false,"id":"R","remoteJid":"22@lid"}`, `messages.upsert {"messages":[{"broadcast":false`, `"reactionMessage"`}},
		{"status", in(&waE2E.Message{Conversation: proto.String("story")}, types.StatusBroadcastJID, true), []string{`"participant":"22@lid","remoteJid":"status@broadcast"`, `"conversation":"story"`}},
		{"away", &events.Presence{From: pn, Unavailable: true, LastSeen: at}, []string{`presence.update {"id":"22@lid","presences":{"22@lid":{"lastKnownPresence":"unavailable","lastSeen":1766500000}}}`}},
		{"block", &events.Blocklist{Changes: []events.BlocklistChange{{JID: pn, Action: events.BlocklistChangeActionBlock}}}, []string{`blocklist.update {"blocklist":["22@lid"],"type":"add"}`}},
		{"text", in(&waE2E.Message{Conversation: proto.String("hi")}, pn, false), nil}, // comes as the app stored it
	} {
		b.scripting.Store(false)
		if b.scriptEvent(c.ev); len(b.Poll()) != 0 {
			t.Errorf("%s: told though nobody listens", c.what)
		}
		if _, err := b.ScriptCall(b.ctx, "listen", nil); err != nil {
			t.Fatal(err)
		}
		b.scriptEvent(c.ev)
		got := ""
		for _, ev := range b.Poll() {
			e := ev.(model.ScriptEvent)
			got += e.Name + " " + jsonOf(e.Value()) + "\n"
		}
		for _, w := range c.want {
			if !strings.Contains(got, w) {
				t.Errorf("%s:\n%swant %s", c.what, got, w)
			}
		}
		if c.want == nil && got != "" {
			t.Errorf("%s: %s", c.what, got)
		}
	}
	if got := b.AltID("22@lid"); got != "62822@s.whatsapp.net" {
		t.Errorf("AltID %q", got)
	}
	if got := b.AltID("11@lid"); got != "62811@s.whatsapp.net" {
		t.Errorf("your AltID %q", got)
	}
}

// A script's nodes go into the stanza with JIDs as such, and without <biz>,
// which hypermeow adds.
func TestStanzaNodes(t *testing.T) {
	ns, err := stanzaNodes([]model.Node{{Tag: "biz"}, {Tag: "bot", Attrs: map[string]string{"biz_bot": "1", "to": "1@lid", "mail": "a@b"}, Content: []model.Node{{Tag: "x", Content: "y"}}}})
	if err != nil || len(ns) != 1 {
		t.Fatal(ns, err)
	}
	n := ns[0]
	if n.Attrs["biz_bot"] != "1" || n.Attrs["to"] != types.NewJID("1", types.HiddenUserServer) || n.Attrs["mail"] != "a@b" || string(n.GetChildren()[0].Content.([]byte)) != "y" {
		t.Errorf("%+v", n)
	}
	if _, err := stanzaNodes([]model.Node{{}}); err == nil {
		t.Error("took a node without a tag")
	}
	back, err := nodeOf(map[string]any{"tag": "iq", "attrs": map[string]any{"id": int64(5)}, "content": []any{map[string]any{"tag": "a", "content": []byte("b")}}})
	if err != nil || jsonOf(nodeValue(&back)) != `{"attrs":{"id":"5"},"content":[{"attrs":{},"content":"Yg==","tag":"a"}],"tag":"iq"}` {
		t.Errorf("%s %v", jsonOf(nodeValue(&back)), err)
	}
}

func TestMediaFacts(t *testing.T) {
	var d bytes.Buffer
	if err := png.Encode(&d, image.NewRGBA(image.Rect(0, 0, 300, 200))); err != nil {
		t.Fatal(err)
	}
	f := mediaFacts("image", d.Bytes())
	if i := slices.Index([]any(f), any("jpegThumbnail")); i < 0 || !strings.Contains(jsonOf(f), `"detected":"image/png","height":200`) || !strings.Contains(jsonOf(f), `"width":300`) {
		t.Errorf("%s", jsonOf(f))
	}
	if f := mediaFacts("document", []byte("x")); len(f) != 0 {
		t.Errorf("a document: %s", jsonOf(f))
	}
}
