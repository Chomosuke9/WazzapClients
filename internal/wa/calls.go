package wa

import (
	"context"
	"sync"
	"time"

	"github.com/polymorfa/hypermeow/appstate"
	"github.com/polymorfa/hypermeow/proto/waE2E"
	"github.com/polymorfa/hypermeow/proto/waSyncAction"
	"github.com/polymorfa/hypermeow/proto/waWeb"
	"github.com/polymorfa/hypermeow/types"
	"github.com/polymorfa/hypermeow/types/events"
	"google.golang.org/protobuf/proto"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// A call is a message of its caller's whose payload is a callLogMesssage
// (waE2E field 69: WhatsApp's own spelling), under the call's ID: the card
// model.Message.Call. It comes from several places, each knowing more:
//
//   - The <call> stanzas, while the app is connected. An offer rings
//     (offer_notice for a group call, with nothing after it), and a
//     terminate ends it: with reason="accepted_elsewhere" when one of
//     your devices answered (whose <accept> comes first), otherwise
//     unanswered. Nothing says how long an answered call lasted, or that
//     the phone silenced it (Do Not Disturb, unknown callers).
//   - Call log records (waSyncAction.CallLogRecord), in history sync's
//     callLogRecords and the call_log app state action: what the phone
//     knows, Do Not Disturb and the length included. One replaces what
//     the stanzas made of the same call.
//   - A callLogMesssage itself, and history sync's missed call stubs
//     (CALL_MISSED_*), which earlier versions stored as system messages
//     and fill turns into calls.

// liveCall is a call ringing here, from its offer to its terminate.
type liveCall struct {
	chat, caller types.JID
	at           time.Time
	video        bool
	answered     bool // one of your devices accepted it
	declined     bool // one of your devices rejected it
}

// calls are the calls ringing, by call ID.
type calls struct {
	mu   sync.Mutex
	live map[string]*liveCall
}

func (c *calls) take(id string) *liveCall {
	c.mu.Lock()
	defer c.mu.Unlock()
	lc := c.live[id]
	delete(c.live, id)
	return lc
}

func (c *calls) get(id string) *liveCall {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.live[id]
}

func (c *calls) put(id string, lc *liveCall) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.live == nil {
		c.live = map[string]*liveCall{}
	}
	// A call whose terminate never came is forgotten after a day.
	for k, old := range c.live {
		if lc.at.Sub(old.at) > 24*time.Hour {
			delete(c.live, k)
		}
	}
	c.live[id] = lc
}

// onCall reads the <call> stanzas hypermeow hands out.
func (b *Backend) onCall(evt any) {
	ctx := b.ctx
	switch e := evt.(type) {
	case *events.CallOffer:
		lc := &liveCall{caller: b.canonical(ctx, e.CallCreator), at: e.Timestamp, video: offerHasVideo(e)}
		lc.chat = lc.caller
		if !e.GroupJID.IsEmpty() {
			lc.chat = e.GroupJID
		}
		b.calls.put(e.CallID, lc)
	case *events.CallOfferNotice:
		// A group call rings with a notice and nothing after it: it's
		// stored as it rings, missed unless the phone says otherwise.
		caller := b.canonical(ctx, e.CallCreator)
		chat := caller
		if !e.GroupJID.IsEmpty() {
			chat = e.GroupJID
		}
		msg := &waE2E.CallLogMessage{IsVideo: proto.Bool(e.Media == "video"),
			CallOutcome: waE2E.CallLogMessage_MISSED.Enum(),
			// Two participants mark it a group call (callOf): its caller
			// and you.
			Participants: []*waE2E.CallLogMessage_CallParticipant{
				{JID: proto.String(caller.String()), CallOutcome: waE2E.CallLogMessage_ONGOING.Enum()},
				{JID: proto.String(b.ownJID(chat.String()).String()), CallOutcome: waE2E.CallLogMessage_MISSED.Enum()},
			}}
		b.putCall(callInfo(chat, caller, e.CallID, e.Timestamp, false), msg, false)
	case *events.CallAccept:
		if lc := b.calls.get(e.CallID); lc != nil && b.isMe(e.From) {
			lc.answered = true
		}
	case *events.CallReject:
		if lc := b.calls.get(e.CallID); lc != nil && b.isMe(e.From) {
			lc.declined = true
		}
	case *events.CallTerminate:
		lc := b.calls.take(e.CallID)
		if lc == nil {
			return // it rang before the app connected
		}
		outcome := waE2E.CallLogMessage_MISSED
		switch {
		case lc.answered || e.Reason == "accepted_elsewhere":
			outcome = waE2E.CallLogMessage_ACCEPTED_ELSEWHERE
		case lc.declined || e.Reason == "rejected_elsewhere":
			outcome = waE2E.CallLogMessage_REJECTED
		}
		msg := &waE2E.CallLogMessage{IsVideo: proto.Bool(lc.video), CallOutcome: outcome.Enum()}
		b.putCall(callInfo(lc.chat, lc.caller, e.CallID, lc.at, false), msg,
			outcome == waE2E.CallLogMessage_ACCEPTED_ELSEWHERE)
	}
}

// offerHasVideo reports whether a call offer asks for video: its <video>.
func offerHasVideo(e *events.CallOffer) bool {
	if e.Data == nil {
		return false
	}
	for _, n := range e.Data.GetChildren() {
		if n.Tag == "video" {
			return true
		}
	}
	return false
}

// callInfo is the envelope of a call's message: in chat, from caller (you
// when fromMe), when it rang.
func callInfo(chat, caller types.JID, id string, at time.Time, fromMe bool) types.MessageInfo {
	return types.MessageInfo{
		MessageSource: types.MessageSource{Chat: chat, Sender: caller, IsFromMe: fromMe,
			IsGroup: chat.Server == types.GroupServer},
		ID: id, Timestamp: at,
	}
}

// putCall stores a call as its message, or what's now known of one stored
// already, and shows it. A quiet one (answered, or from a sync) neither
// counts as unread nor notifies.
func (b *Backend) putCall(info types.MessageInfo, msg *waE2E.CallLogMessage, quiet bool) {
	ctx := b.ctx
	if info.ID == "" || info.Chat.IsEmpty() || skipChat(info.Chat) {
		return
	}
	chat := info.Chat.String()
	payload := &waE2E.Message{CallLogMesssage: msg}
	if _, ok := b.store.message(ctx, chat, info.ID); ok {
		if err := b.store.setRawPayload(ctx, chat, info.ID, payload); err != nil {
			b.log.Warnf("update call %s in %s: %v", info.ID, chat, err)
			return
		}
		b.emitMessage(chat, info.ID)
		return
	}
	var p parsed
	p.msg = callMsg(chat, info.ID, info.Timestamp, info.IsFromMe, msg)
	if !info.Sender.IsEmpty() {
		p.msg.senderJID = info.Sender.ToNonAD().String()
	}
	p.quiet = quiet
	b.apply(&info, p)
}

// callMsg makes the stored message of a call.
func callMsg(chat, id string, at time.Time, fromMe bool, msg *waE2E.CallLogMessage) storedMsg {
	m := &model.Message{ID: id, ChatID: chat, Kind: model.KindText, FromMe: fromMe, Time: at,
		Receipt: model.Sent}
	m.Call = callOf(msg, chat)
	return storedMsg{Message: m, rawPayload: marshal(&waE2E.Message{CallLogMesssage: msg})}
}

// callOf reads a call from its callLogMesssage, in chat.
func callOf(e *waE2E.CallLogMessage, chat string) *model.Call {
	c := &model.Call{Video: e.GetIsVideo(), Secs: int(e.GetDurationSecs())}
	switch e.GetCallOutcome() {
	case waE2E.CallLogMessage_CONNECTED, waE2E.CallLogMessage_ACCEPTED_ELSEWHERE:
		c.Outcome = model.CallAnswered
	case waE2E.CallLogMessage_SILENCED_BY_DND:
		c.Outcome = model.CallSilenced
	case waE2E.CallLogMessage_SILENCED_UNKNOWN_CALLER:
		c.Outcome = model.CallSilencedUnknown
	case waE2E.CallLogMessage_REJECTED:
		c.Outcome = model.CallDeclined
	case waE2E.CallLogMessage_FAILED:
		c.Outcome = model.CallFailed
	case waE2E.CallLogMessage_ONGOING:
		c.Outcome = model.CallOngoing
	}
	ps := e.GetParticipants()
	j, _ := types.ParseJID(chat)
	c.Group = j.Server == types.GroupServer || len(ps) > 1 ||
		e.GetCallType() == waE2E.CallLogMessage_VOICE_CHAT // a group call held in a private chat
	for _, p := range ps {
		if p.GetCallOutcome() == waE2E.CallLogMessage_CONNECTED {
			c.Joined++
		}
	}
	return c
}

// missedCallStub turns history sync's missed call stub into a call, or
// reports false for another stub.
func missedCallStub(t stubType) (*waE2E.CallLogMessage, bool) {
	msg := &waE2E.CallLogMessage{CallOutcome: waE2E.CallLogMessage_MISSED.Enum()}
	switch t {
	case waWeb.WebMessageInfo_CALL_MISSED_VOICE:
	case waWeb.WebMessageInfo_CALL_MISSED_VIDEO:
		msg.IsVideo = proto.Bool(true)
	case waWeb.WebMessageInfo_CALL_MISSED_GROUP_VOICE, waWeb.WebMessageInfo_CALL_MISSED_GROUP_VIDEO:
		msg.IsVideo = proto.Bool(t == waWeb.WebMessageInfo_CALL_MISSED_GROUP_VIDEO)
		msg.CallType = waE2E.CallLogMessage_VOICE_CHAT.Enum() // marks it a group call
	default:
		return nil, false
	}
	return msg, true
}

// onCallLogAppState reads a call log record the phone syncs (call_log).
func (b *Backend) onCallLogAppState(e *events.AppState) {
	if len(e.Index) == 0 || e.Index[0] != appstate.IndexCallLog || e.GetCallLogAction() == nil {
		return
	}
	b.onCallRecord(e.GetCallLogAction().GetCallLogRecord())
}

// onCallRecord stores a call log record as its call, quietly: it's old
// news by the time a sync brings it.
func (b *Backend) onCallRecord(r *waSyncAction.CallLogRecord) {
	info, msg, ok := b.callRecord(b.ctx, r)
	if ok {
		b.putCall(info, msg, true)
	}
}

// callRecord reads a call log record: its envelope and its call.
func (b *Backend) callRecord(ctx context.Context, r *waSyncAction.CallLogRecord) (types.MessageInfo, *waE2E.CallLogMessage, bool) {
	if r == nil || r.GetCallID() == "" || r.GetCallResult() == waSyncAction.CallLogRecord_UPCOMING {
		return types.MessageInfo{}, nil, false
	}
	incoming := r.GetIsIncoming()
	creator, _ := types.ParseJID(r.GetCallCreatorJID())
	var peer types.JID
	others := 0
	for _, p := range r.GetParticipants() {
		if j, err := types.ParseJID(p.GetUserJID()); err == nil && !b.isMe(j) {
			if others == 0 {
				peer = j
			}
			others++
		}
	}
	chat := peer
	if incoming && !creator.IsEmpty() {
		chat = creator
	}
	group := others > 1 || r.GetCallType() == waSyncAction.CallLogRecord_VOICE_CHAT
	if g, err := types.ParseJID(r.GetGroupJID()); err == nil && !g.IsEmpty() {
		chat, group = g, true
	}
	if chat.IsEmpty() {
		return types.MessageInfo{}, nil, false
	}
	chat = b.canonical(ctx, chat.ToNonAD())
	caller := types.EmptyJID
	if incoming {
		caller = creator
		if caller.IsEmpty() {
			caller = peer
		}
		caller = b.canonical(ctx, caller.ToNonAD())
	}
	at := r.GetStartTime()
	if at > 1e11 {
		at /= 1000 // milliseconds
	}

	outcome := waE2E.CallLogMessage_FAILED
	switch r.GetCallResult() {
	case waSyncAction.CallLogRecord_CONNECTED:
		outcome = waE2E.CallLogMessage_CONNECTED
	case waSyncAction.CallLogRecord_ACCEPTEDELSEWHERE:
		outcome = waE2E.CallLogMessage_ACCEPTED_ELSEWHERE
	case waSyncAction.CallLogRecord_REJECTED:
		outcome = waE2E.CallLogMessage_REJECTED
	case waSyncAction.CallLogRecord_ONGOING:
		outcome = waE2E.CallLogMessage_ONGOING
	case waSyncAction.CallLogRecord_MISSED, waSyncAction.CallLogRecord_CANCELLED,
		waSyncAction.CallLogRecord_UNAVAILABLE, waSyncAction.CallLogRecord_ABANDONED:
		outcome = waE2E.CallLogMessage_MISSED
	}
	if incoming && outcome == waE2E.CallLogMessage_MISSED {
		switch {
		case r.GetIsDndMode():
			outcome = waE2E.CallLogMessage_SILENCED_BY_DND
		case r.GetSilenceReason() == waSyncAction.CallLogRecord_PRIVACY:
			outcome = waE2E.CallLogMessage_SILENCED_UNKNOWN_CALLER
		}
	}
	msg := &waE2E.CallLogMessage{IsVideo: proto.Bool(r.GetIsVideo()), CallOutcome: outcome.Enum(),
		DurationSecs: proto.Int64(r.GetDuration())}
	if !group {
		// A call with one person: its participants would read as a group's.
		return callInfo(chat, caller, r.GetCallID(), time.Unix(at, 0), !incoming), msg, true
	}
	msg.CallType = waE2E.CallLogMessage_VOICE_CHAT.Enum() // marks it a group call (callOf)
	for _, p := range r.GetParticipants() {
		po := waE2E.CallLogMessage_MISSED
		switch p.GetCallResult() {
		case waSyncAction.CallLogRecord_CONNECTED:
			po = waE2E.CallLogMessage_CONNECTED
		case waSyncAction.CallLogRecord_REJECTED:
			po = waE2E.CallLogMessage_REJECTED
		}
		msg.Participants = append(msg.Participants,
			&waE2E.CallLogMessage_CallParticipant{JID: proto.String(p.GetUserJID()), CallOutcome: po.Enum()})
	}
	return callInfo(chat, caller, r.GetCallID(), time.Unix(at, 0), !incoming), msg, true
}
