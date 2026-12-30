// Package wire is how WazzapClients on two computers talk: one has a
// WhatsApp account, and its server (package remote) lets the other use it,
// through a model.Backend that calls it over the network (package
// remote/client).
//
// Nothing here is written out method by method. A call of the Backend goes
// as POST /v1/rpc/<method> with its arguments as a JSON array, and its
// results come back as one; what the backend reports comes as its events,
// a JSON line each, in GET /v1/stream. Structs go by their Go names, without
// the fields that are zero.
package wire

import (
	jsonv1 "encoding/json"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"math"
	"reflect"
	"time"

	"github.com/chomosuke9/wazzapclients/internal/auto"
	"github.com/chomosuke9/wazzapclients/internal/bot"
	"github.com/chomosuke9/wazzapclients/internal/model"
)

// Proto is the version of what goes over the wire. Two computers with
// another one can't talk; a method or an event only one of them knows is
// no reason to raise it.
const Proto = 1

// ClientHeader names the client a request is from: a random ID it keeps
// while it runs.
const ClientHeader = "X-Wazzap-Client"

// AccountHeader is the ID of the account a call is for, once the client knows
// it: another one may be linked in its place by the time the call arrives.
const AccountHeader = "X-Wazzap-Account"

// Account is an account another computer lets use.
type Account struct {
	// Dir names it there (accounts.Account.Dir); "" is its first one.
	Dir   string
	ID    string // the account's own JID, once linked
	Name  string
	Phone string
	// Open is set on the one in that computer's window.
	Open bool
	// Background is how it runs there while another one is open
	// (accounts.Mode): it stays connected, and its bots run, only if it's
	// -1 or the account is Open.
	Background int
}

// Computer is what GET /v1/accounts answers.
type Computer struct {
	Proto   int
	Name    string // the computer's
	Version string // of the app there
	// Accounts can be used from elsewhere, the open one first.
	Accounts []Account
	// Added is the Dir of the account just added there.
	Added string
}

// Update is what GET /v1/update answers: the version of the app there and
// where its update stands.
type Update struct {
	Current string // the version that runs, "" for a development build
	Able    bool   // it updates itself
	// Run is another one each time the app starts.
	Run string
	// Step is "", "checking", "latest", "available", "downloading",
	// "restarting", "failed" or "ready" (in place, for the next start).
	Step string
	// Version, Size and Page are the newer release's.
	Version     string
	Size        int64
	Page        string
	Done, Total int64  // of the download
	Err         string // why it failed
	Auto        bool   // it updates without being asked
}

// Hello is the first line of a stream.
type Hello struct {
	Proto int
	// Cursor is where the events that follow go on from. Reset is set
	// when some since the client's own cursor are gone: what it keeps may
	// be old.
	Cursor string
	Reset  bool
	// ID is the account's own JID, once linked: its Dir can hold another
	// account than the client knows.
	ID string
	// Conn, Sync and CatchUp are what the account is at.
	Conn    model.ConnEvent
	Sync    model.SyncEvent
	CatchUp model.CatchUpEvent
	// Prefs are the values of SharedPrefs.
	Prefs map[string]string
}

// Line is a line of a stream: its Hello, an event, or a sign of life (all
// of it empty).
type Line struct {
	Hello *Hello `json:",omitempty"`
	// Cursor is the event's, to go on after it.
	Cursor string `json:",omitempty"`
	// Type is an event's type (EventName), and Event its fields.
	Type  string         `json:",omitempty"`
	Event jsontext.Value `json:",omitempty"`
	// ID is the account's own JID, as Hello has it, with a ConnEvent that
	// says it's linked: who knows that knows which account it is too.
	ID string `json:",omitempty"`
	// Pref is set when one of SharedPrefs changed.
	Pref *Pref `json:",omitempty"`
	// Chats is set for a ChatsEvent, which doesn't carry the chats: they're
	// many, so they're asked for (Backend.Chats), once for several.
	Chats bool `json:",omitempty"`
}

// Pref is a preference's value.
type Pref struct{ Key, Value string }

// Try has the other computer run a block of a flow for Try it, or tell more
// of the run under way when there's no Block.
type Try struct {
	Session string // of a flow editor's
	Run     int    // counts its blocks
	After   int    // how many events it has of this one
	Bot     string // the flow's ID, "" for one not saved
	Chat    model.Chat
	Me      string
	Block   *bot.Block
	Vars    map[string]string
	In      *model.Message
}

// Tried is what it did since: Next counts the events so far, and the rest is
// there once it's Done.
type Tried struct {
	Events []TryEvent
	Next   int
	Done   bool
	Port   int
	Err    string
	Vars   map[string]string
}

// TryEvent is a message a trial would send, one shown before that reads
// otherwise now (Again), or what else it would do.
type TryEvent struct {
	Msg   *model.Message
	Again bool
	Text  string
	Bad   bool
}

// SharedPrefs are the preferences that say what the account does, so they
// are its computer's. The rest, how the app looks and notifies, stay with
// the computer it's used on.
var SharedPrefs = []string{
	model.PrefGhost, model.PrefKeepDeleted, model.PrefStatusSharing, model.PrefViewOnceReplay,
	model.PrefPremiumStickers, model.PrefSendPremium, model.PrefHistorySync,
	model.PrefAutoHD, model.PrefAutoAudio, model.PrefAutoVideos, model.PrefAutoDocuments,
	"security_notifications", "cmd_whisper", auto.PrefAway,
}

var options = json.JoinOptions(
	json.OmitZeroStructFields(true),
	json.FormatNilSliceAsNull(true),
	json.FormatNilMapAsNull(true),
	jsontext.AllowInvalidUTF8(true),
	jsonv1.FormatDurationAsNano(true),
	json.WithMarshalers(json.JoinMarshalers(json.MarshalToFunc(marshalNode), json.MarshalToFunc(marshalTime), json.MarshalToFunc(marshalFloat))),
	json.WithUnmarshalers(json.JoinUnmarshalers(json.UnmarshalFromFunc(unmarshalNode), json.UnmarshalFromFunc(unmarshalTime))),
)

// maxYear is the last JSON's times can name. An event's or an offer's is
// whatever its sender wrote (milliseconds for seconds, say): one that's
// past it must not take the page with it down.
const maxYear = 9999

func marshalTime(enc *jsontext.Encoder, t time.Time) error {
	t = t.UTC()
	switch y := t.Year(); {
	case y > maxYear:
		t = time.Date(maxYear, 12, 31, 0, 0, 0, 0, time.UTC)
	case y < 0:
		t = time.Time{}
	}
	return enc.WriteToken(jsontext.String(t.Format(time.RFC3339Nano)))
}

// unmarshalTime reads a time into this computer's time zone, which is what
// the window shows it in.
func unmarshalTime(dec *jsontext.Decoder, t *time.Time) error {
	tok, err := dec.ReadToken()
	if err != nil {
		return err
	}
	if tok.Kind() == jsontext.KindNull {
		*t = time.Time{}
		return nil
	}
	x, err := time.Parse(time.RFC3339, tok.String())
	if err != nil || x.IsZero() {
		*t = time.Time{}
		return err
	}
	*t = x.Local()
	return nil
}

// marshalFloat writes the numbers JSON doesn't have, such as a place's
// that a sender made up, as 0.
func marshalFloat(enc *jsontext.Encoder, f float64) error {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return enc.WriteToken(jsontext.Int(0))
	}
	return errors.ErrUnsupported
}

// Marshal writes v as JSON, without the struct fields that are zero.
func Marshal(v any) ([]byte, error) { return json.Marshal(v, options) }

// Unmarshal reads JSON that Marshal wrote.
func Unmarshal(data []byte, v any) error { return json.Unmarshal(data, v, options) }

// events are the types of event that go over the wire, by name. ChatsEvent
// and ScriptEvent have ways of their own.
var events = func() map[string]reflect.Type {
	m := map[string]reflect.Type{}
	for _, e := range []model.Event{
		model.ConnEvent{}, model.ChatEvent{}, model.MessageEvent{}, model.ScheduledEvent{}, model.ReceiptEvent{},
		model.TypingEvent{}, model.PresenceEvent{}, model.SyncEvent{}, model.CatchUpEvent{}, model.CaughtUpEvent{},
		model.AvatarEvent{}, model.MediaEvent{}, model.TransferEvent{}, model.InfoEvent{}, model.LabelEvent{},
		model.StatusEvent{}, model.ReactionNoticeEvent{}, model.ChatLockEvent{}, model.ChannelsEvent{},
		model.ChannelCreatedEvent{}, model.OlderEvent{}, model.CommunitiesEvent{}, model.NoticeEvent{},
		model.PhoneEvent{}, model.LinkEvent{}, model.GroupCreatedEvent{}, model.StickersEvent{},
		model.StickerPackEvent{}, model.DeletedEvent{}, model.SearchEvent{}, model.ListsEvent{},
		model.GalleryEvent{}, model.MediaSummaryEvent{}, model.SecurityCodeEvent{}, model.AccountEvent{},
		model.GroupEvent{}, model.InviteEvent{}, model.JoinedEvent{}, model.ChatThemeEvent{},
		model.BotsEvent{},
	} {
		t := reflect.TypeOf(e)
		m[t.Name()] = t
	}
	return m
}()

// scriptEvent is a model.ScriptEvent on the wire, its value made.
type scriptEvent struct {
	Name  string
	Value jsontext.Value
}

const scriptEventName = "ScriptEvent"

// EncodeEvent makes the line of an event, without its cursor. It returns
// false for one that doesn't go over the wire.
func EncodeEvent(e model.Event) (Line, bool) {
	switch e := e.(type) {
	case model.ChatsEvent:
		return Line{Chats: true}, true
	case model.ScriptEvent:
		v, err := MarshalAny(e.Value())
		if err != nil {
			return Line{}, false
		}
		data, err := Marshal(scriptEvent{Name: e.Name, Value: v})
		return Line{Type: scriptEventName, Event: data}, err == nil
	}
	name := reflect.TypeOf(e).Name()
	if events[name] == nil {
		return Line{}, false
	}
	data, err := Marshal(e)
	return Line{Type: name, Event: data}, err == nil
}

// DecodeEvent reads the event of a line. It returns nil for a type this
// version doesn't know.
func DecodeEvent(l Line) (model.Event, error) {
	if l.Type == scriptEventName {
		var s scriptEvent
		if err := Unmarshal(l.Event, &s); err != nil {
			return nil, err
		}
		return model.ScriptEvent{Name: s.Name, Value: func() any {
			v, _ := UnmarshalAny(s.Value)
			return v
		}}, nil
	}
	t := events[l.Type]
	if t == nil {
		return nil, nil
	}
	p := reflect.New(t)
	if err := Unmarshal(l.Event, p.Interface()); err != nil {
		return nil, fmt.Errorf("%s: %w", l.Type, err)
	}
	return p.Elem().Interface().(model.Event), nil
}

// Args writes the arguments of a call.
func Args(args ...any) ([]byte, error) {
	if args == nil {
		args = []any{}
	}
	return Marshal(args)
}

// Results reads the results of a call into pointers, in their order. An
// *error gets the text of the error, if there was one.
func Results(data []byte, out ...any) error {
	var vs []jsontext.Value
	if err := Unmarshal(data, &vs); err != nil {
		return err
	}
	if len(vs) < len(out) {
		return errors.New("the other computer's answer is too short")
	}
	for i, p := range out {
		if e, ok := p.(*error); ok {
			var s string
			if err := Unmarshal(vs[i], &s); err != nil {
				return err
			}
			*e = Error(s)
			continue
		}
		if err := Unmarshal(vs[i], p); err != nil {
			return err
		}
	}
	return nil
}

// Error is the error with a text, or nil for "": the one the app compares
// with, if it's one of those.
func Error(s string) error {
	switch s {
	case "":
		return nil
	case model.ErrNoStatus.Error():
		return model.ErrNoStatus
	}
	return errors.New(s)
}

// ErrorText is what Error makes the error of again.
func ErrorText(err error) string {
	if err == nil {
		return ""
	}
	if s := err.Error(); s != "" {
		return s
	}
	return "it failed"
}
