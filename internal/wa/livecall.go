package wa

// Voice and video calls, through github.com/purpshell/meowcaller: it
// speaks WhatsApp's call signaling and media (its own MLow codec, SRTP,
// the relay) on top of the hypermeow client, and hands over 16 kHz sound
// and H.264 access units. internal/callio is the other end of both: the
// microphone, the speaker, the camera and the pictures.
//
// One call at a time (model.CallBackend): a second incoming call is
// declined, and a background account lets its calls ring on the phone.
//
// A group call (calling a group calls all its members, WhatsApp's limit
// being 32 people) differs in its roster, which meowcaller reports as
// people answer and leave (groupState), and in its video: every access
// unit comes with who sent it, and each sender gets a decoder. Nothing
// says when someone's camera goes off there, so a video without frames
// for a few seconds is taken down (watch). meowcaller mixes the sound.
//
// calls.go makes the chat's card of a call out of its stanzas. They don't
// say that this computer took part, so a call answered, declined or
// started here is stored by finish instead (record).

import (
	"context"
	"image"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/polymorfa/hypermeow"
	"github.com/polymorfa/hypermeow/proto/waE2E"
	"github.com/polymorfa/hypermeow/types"
	"github.com/purpshell/meowcaller"
	"github.com/rs/zerolog"
	"google.golang.org/protobuf/proto"

	"github.com/chomosuke9/wazzapclients/internal/callio"
	"github.com/chomosuke9/wazzapclients/internal/model"
)

// callSession is the call there is, from its first ring to its end.
type callSession struct {
	b *Backend

	mu   sync.Mutex
	info model.LiveCall
	// call is nil while an outgoing call is being placed.
	call *meowcaller.Call
	// over is set once the call ended, here or there; hungUp when it
	// was this side that ended it.
	over, hungUp bool
	// began is when the call was started or rang, and declined is set once
	// it was turned down here, answered once it was answered here.
	began              time.Time
	answered, declined bool
	muteMu             sync.Mutex // orders sendMuted
	audio              bool       // the microphone and speaker were started
	// sentVideo is set once this side announced video, after which the
	// camera is turned on and off instead of asked for.
	sentVideo bool

	player  *meowcaller.Player
	mic     *callio.Mic
	speaker *callio.Speaker
	fx      *callio.Effects // echo cancellation and noise suppression, or nil
	cam     *callio.Camera
	// ownDec decodes the camera's video again, for the picture of
	// yourself, and videos what the others send, by their chat ID.
	ownDec *callio.Decoder
	videos map[string]*personVideo
	// bySender is set once video came with its sender (a group call's);
	// the call's one video sink then leaves the frames to that path.
	bySender bool
	turns    int                  // the other side's orientation, with one person
	ids      map[types.JID]string // chat IDs of the JIDs seen, see chatID
}

// personVideo is one person's video being decoded.
type personVideo struct {
	dec  *callio.Decoder
	last time.Time // when its last frame came
}

// videoGone is how long a video may go without a frame before it's
// taken to be off.
const videoGone = 4 * time.Second

// chatID is the chat ID of someone in the call. Frames ask it many times
// a second, and canonical reads the database.
func (lc *callSession) chatID(j types.JID) string {
	j = j.ToNonAD()
	lc.mu.Lock()
	id, ok := lc.ids[j]
	lc.mu.Unlock()
	if ok {
		return id
	}
	id = lc.b.canonical(lc.b.ctx, j).String()
	lc.mu.Lock()
	if lc.ids == nil {
		lc.ids = make(map[types.JID]string)
	}
	lc.ids[j] = id
	lc.mu.Unlock()
	return id
}

// callLog is meowcaller's logger: into wazzap.log, with its debug lines
// under -debug.
func (b *Backend) callLog() zerolog.Logger {
	level := zerolog.InfoLevel
	if b.debug {
		level = zerolog.DebugLevel
	}
	log := b.log.Sub("Call")
	return zerolog.New(writerFunc(func(p []byte) (int, error) {
		log.Infof("%s", strings.TrimSpace(string(p)))
		return len(p), nil
	})).Level(level)
}

type writerFunc func(p []byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

// setupCalls gives a new client its calls. It must run before the client
// connects: meowcaller takes over the client's <call> and <ack> handlers.
func (b *Backend) setupCalls(cli *whatsmeow.Client) {
	mc := meowcaller.NewClient(cli, meowcaller.WithLogger(b.callLog()),
		// Not the account in the window: the phone rings, and this device
		// stays out of it.
		meowcaller.WithOfferGate(func(meowcaller.IncomingOffer) bool { return !b.background.Load() }))
	if err := mc.HookError(); err != nil {
		b.log.Errorf("calls don't work: %v", err)
	}
	mc.OnIncomingCall(b.onIncomingCall)
	// A stream chosen as the camera is listened for from the start: the
	// app that streams doesn't wait for a call.
	if !b.background.Load() && b.Pref(model.PrefCamera) == callio.StreamSource {
		callio.ListenStream(true)
	}
	b.callMu.Lock()
	b.caller = mc
	b.callMu.Unlock()
}

func (b *Backend) session() *callSession {
	b.callMu.Lock()
	defer b.callMu.Unlock()
	return b.live
}

// ringing reports a call that came in and wasn't answered here.
func (lc *callSession) ringing() bool {
	lc.mu.Lock()
	defer lc.mu.Unlock()
	return lc.info.Incoming && lc.info.State == model.CallRinging
}

func (b *Backend) onIncomingCall(call *meowcaller.Call) {
	b.callMu.Lock()
	if old := b.live; old != nil {
		b.callMu.Unlock()
		// Busy in a call here. While another only rings, this one is left
		// to the phone: nobody may be at this computer to answer either.
		if !old.ringing() {
			go call.Reject()
		}
		return
	}
	lc := &callSession{b: b, call: call, began: b.now()}
	b.live = lc
	b.callMu.Unlock()
	peer := lc.chatID(call.Peer())
	lc.info = model.LiveCall{
		ID:       call.ID(),
		ChatID:   peer,
		People:   []model.CallPerson{{ID: peer}},
		Incoming: true,
		Video:    call.IsVideo(),
		State:    model.CallRinging,
	}
	if st, ok := call.GroupState(); ok && len(st.Participants) > 2 {
		lc.info.Group = true // groupState fills in who, as wire listens
	}
	lc.sentVideo = lc.info.Video
	lc.wire()
	lc.emit()
}

// StartCall implements model.CallBackend.
func (b *Backend) StartCall(chatID string, video bool) {
	j, err := types.ParseJID(chatID)
	group := err == nil && j.Server == types.GroupServer
	if err != nil || (!group && j.Server != types.DefaultUserServer && j.Server != types.HiddenUserServer) {
		b.emit(model.NoticeEvent{Text: "This chat can't be called."})
		return
	}
	if !group && b.isMe(j) {
		b.emit(model.NoticeEvent{Text: "You can't call yourself."})
		return
	}
	cli := b.client()
	if cli == nil || !cli.IsLoggedIn() {
		b.emit(model.NoticeEvent{Text: "You're offline. Calls need a connection."})
		return
	}
	b.callMu.Lock()
	mc := b.caller
	if b.live != nil || mc == nil {
		b.callMu.Unlock()
		b.emit(model.NoticeEvent{Text: "You're already in a call."})
		return
	}
	lc := &callSession{b: b, sentVideo: video, began: b.now()}
	lc.info = model.LiveCall{ChatID: chatID, Group: group, Video: video, Camera: video, State: model.CallCalling}
	if !group {
		lc.info.People = []model.CallPerson{{ID: chatID, Ringing: true}}
	}
	b.live = lc
	b.callMu.Unlock()
	lc.emit()
	go func() {
		ctx, cancel := context.WithTimeout(b.ctx, 30*time.Second)
		defer cancel()
		var call *meowcaller.Call
		var err error
		if group {
			call, err = mc.GroupCallByIDWithOptions(ctx, j.String(), meowcaller.GroupCallOptions{Video: video})
		} else {
			call, err = mc.CallWithOptions(ctx, j.ToNonAD().String(), meowcaller.CallOptions{Video: video})
		}
		if err != nil {
			b.log.Warnf("call %s: %v", chatID, err)
			text := "The call couldn't be placed."
			switch {
			case strings.Contains(err.Error(), "at least two remote members"):
				text = "A group call needs at least two other members."
			case strings.Contains(err.Error(), "at most 31"):
				text = "This group is too big to call: a call takes 32 people."
			}
			lc.finish(text)
			return
		}
		lc.mu.Lock()
		lc.call = call
		lc.info.ID = call.ID()
		gone := lc.hungUp
		lc.mu.Unlock()
		lc.wire()
		go lc.sendMuted(call) // muted while it was being placed
		if gone {             // hung up while it was being placed
			call.Hangup()
			return
		}
		lc.emit()
	}()
}

// AnswerCall implements model.CallBackend.
func (b *Backend) AnswerCall() {
	lc := b.session()
	if lc == nil {
		return
	}
	lc.mu.Lock()
	call, ringing := lc.call, lc.info.Incoming && lc.info.State == model.CallRinging
	if ringing {
		lc.info.State = model.CallConnecting
		lc.info.Camera = lc.info.Video
		lc.answered = true
	}
	lc.mu.Unlock()
	if !ringing || call == nil {
		return
	}
	b.calls.take(call.ID()) // finish stores it
	lc.emit()
	go func() {
		if err := call.Answer(); err != nil {
			b.log.Warnf("answer call: %v", err)
			call.Hangup()
			lc.finish("The call couldn't be answered.")
		}
	}()
}

// EndCall implements model.CallBackend.
func (b *Backend) EndCall() {
	lc := b.session()
	if lc == nil {
		return
	}
	lc.mu.Lock()
	call, ringing := lc.call, lc.info.Incoming && lc.info.State == model.CallRinging
	lc.hungUp, lc.declined = true, ringing
	lc.mu.Unlock()
	if call == nil {
		lc.finish("") // still being placed: StartCall hangs it up
		return
	}
	if ringing {
		b.calls.take(call.ID()) // finish stores it
	}
	go func() {
		var err error
		if ringing {
			err = call.Reject()
		} else {
			err = call.Hangup()
		}
		if err != nil {
			b.log.Warnf("end call: %v", err)
		}
		lc.finish("") // if the library didn't say so itself
	}()
}

// SetCallMuted implements model.CallBackend.
func (b *Backend) SetCallMuted(muted bool) {
	lc := b.session()
	if lc == nil {
		return
	}
	lc.mu.Lock()
	lc.info.Muted = muted
	call := lc.call
	lc.mu.Unlock()
	lc.emit()
	if call != nil {
		go lc.sendMuted(call)
	}
}

// sendMuted has the call send silence, or your microphone again, and tells
// the other side which. It reads the state as it goes, so that the last of
// two quick presses holds.
func (lc *callSession) sendMuted(call *meowcaller.Call) {
	lc.muteMu.Lock()
	defer lc.muteMu.Unlock()
	lc.mu.Lock()
	muted, over := lc.info.Muted, lc.over
	lc.mu.Unlock()
	if over || call.IsMuted() == muted {
		return
	}
	if err := call.SetMuted(muted); err != nil {
		lc.b.log.Warnf("call mute %v: %v", muted, err)
	}
}

// SetCallCamera implements model.CallBackend.
func (b *Backend) SetCallCamera(on bool) {
	lc := b.session()
	if lc == nil {
		return
	}
	lc.mu.Lock()
	call, active, was, first := lc.call, lc.info.State == model.CallActive, lc.info.Camera, !lc.sentVideo
	lc.mu.Unlock()
	if call == nil || !active || was == on {
		return
	}
	go func() {
		var err error
		switch {
		case !on:
			lc.stopCamera()
			err = call.SetVideoEnabled(false)
		case first:
			// A voice call: ask the other side to make it a video call.
			if err = call.StartVideo(); err == nil {
				lc.mu.Lock()
				lc.sentVideo = true
				lc.mu.Unlock()
			}
		default:
			err = call.SetVideoEnabled(true)
		}
		if err != nil {
			b.log.Warnf("call camera %v: %v", on, err)
			if on {
				b.emit(model.NoticeEvent{Text: "The camera couldn't be turned on in this call."})
				return
			}
		}
		if on {
			lc.startCamera()
		}
	}()
}

// CallFrame implements model.CallBackend.
func (b *Backend) CallFrame(who string) (*image.RGBA, uint64) {
	lc := b.session()
	if lc == nil {
		return nil, 0
	}
	lc.mu.Lock()
	dec := lc.ownDec
	if who != "" {
		dec = nil
		if v := lc.videos[who]; v != nil {
			dec = v.dec
		}
	} else if !lc.info.Camera {
		dec = nil
	}
	lc.mu.Unlock()
	if dec == nil {
		return nil, 0
	}
	return dec.Frame()
}

// endCalls hangs up as the backend closes.
func (b *Backend) endCalls() {
	if lc := b.session(); lc != nil {
		lc.mu.Lock()
		call := lc.call
		lc.hungUp = true
		lc.mu.Unlock()
		if call != nil {
			call.Hangup()
		}
		lc.finish("")
	}
}

// wake has the UI draw again, for a new picture.
func (b *Backend) wake() {
	b.mu.Lock()
	notify := b.notify
	b.mu.Unlock()
	if notify != nil {
		notify()
	}
}

// emit tells the UI the call's state. finish tells of its end itself, so
// nothing follows that.
func (lc *callSession) emit() {
	lc.mu.Lock()
	info, over := lc.info, lc.over
	info.People = slices.Clone(info.People)
	lc.mu.Unlock()
	if !over {
		lc.b.emit(model.CallEvent{Call: info})
	}
}

// update changes the call's state and tells the UI, unless it's over.
func (lc *callSession) update(f func(c *model.LiveCall)) {
	lc.mu.Lock()
	if lc.over {
		lc.mu.Unlock()
		return
	}
	f(&lc.info)
	lc.mu.Unlock()
	lc.emit()
}

// wire listens to the call. The library calls back from its own
// goroutines; what calls into it again from here runs on another.
func (lc *callSession) wire() {
	c := lc.call
	c.OnStateChange(lc.phase)
	c.OnReady(func() { lc.phase(meowcaller.CallPhaseActive) })
	c.OnEnd(func(reason string) { lc.finish(lc.endText(reason)) })
	c.OnMuteState(func(muted bool) {
		lc.update(func(i *model.LiveCall) {
			if !i.Group && len(i.People) == 1 {
				i.People[0].Muted = muted
			}
		})
	})
	c.OnVideoState(lc.videoState)
	c.OnGroupState(lc.groupState)
	c.OnParticipantVideoFrame(func(f meowcaller.ParticipantVideoFrame) {
		if f.Sender.IsEmpty() {
			return
		}
		lc.mu.Lock()
		lc.bySender = true
		lc.mu.Unlock()
		lc.video(lc.chatID(f.Sender), f.AccessUnit, f.Orientation)
	})
	c.ReceiveVideo(peerVideo{lc})
	go lc.watch()
}

// groupState takes a group call's roster: who is in it and who is
// still ringing. Those who left or declined aren't in People.
func (lc *callSession) groupState(st meowcaller.GroupCallState) {
	var people []model.CallPerson
	for _, p := range st.Participants {
		if lc.b.isMe(p.JID) || (!p.PN.IsEmpty() && lc.b.isMe(p.PN)) {
			continue
		}
		person := model.CallPerson{ID: lc.chatID(p.JID)}
		switch p.State {
		case "connected":
		case "outgoing", "ringing", "":
			person.Ringing = true
		default:
			lc.b.log.Debugf("call: %s is %q", person.ID, p.State)
			continue
		}
		people = append(people, person)
	}
	lc.update(func(i *model.LiveCall) {
		for n := range people {
			if k := slices.IndexFunc(i.People, func(o model.CallPerson) bool { return o.ID == people[n].ID }); k >= 0 {
				people[n].Video, people[n].Muted = i.People[k].Video, i.People[k].Muted
			}
		}
		// A call with one person that others were added to is a group's.
		i.Group = i.Group || len(people) > 1
		i.People = people
	})
}

// setPerson changes someone in the call, if they're in it.
func (lc *callSession) setPerson(id string, f func(p *model.CallPerson)) {
	lc.update(func(i *model.LiveCall) {
		for n := range i.People {
			if i.People[n].ID == id {
				f(&i.People[n])
			}
		}
	})
}

// video takes an access unit of who's video, turned by turns.
func (lc *callSession) video(who string, au []byte, turns int) {
	lc.mu.Lock()
	v, over := lc.videos[who], lc.over
	if v != nil {
		v.last = time.Now()
	}
	lc.mu.Unlock()
	if over {
		return
	}
	if v == nil {
		if !callio.Keyframe(au) {
			return
		}
		dec, err := callio.NewDecoder(lc.b.wake)
		if err != nil {
			return // no ffmpeg: startCamera says so, if it comes to that
		}
		v = &personVideo{dec: dec, last: time.Now()}
		lc.mu.Lock()
		if lc.over || lc.videos[who] != nil {
			lc.mu.Unlock()
			dec.Close()
			return
		}
		if lc.videos == nil {
			lc.videos = make(map[string]*personVideo)
		}
		lc.videos[who] = v
		lc.mu.Unlock()
		lc.setPerson(who, func(p *model.CallPerson) { p.Video = true })
	}
	v.dec.SetOrientation(turns)
	v.dec.Write(au)
}

// dropVideo takes who's video down ("" is everyone's).
func (lc *callSession) dropVideo(who string) {
	lc.mu.Lock()
	var gone []*personVideo
	for id, v := range lc.videos {
		if who == "" || id == who {
			gone = append(gone, v)
			delete(lc.videos, id)
		}
	}
	lc.mu.Unlock()
	for _, v := range gone {
		v.dec.Close()
	}
	lc.update(func(i *model.LiveCall) {
		for n := range i.People {
			if who == "" || i.People[n].ID == who {
				i.People[n].Video = false
			}
		}
	})
}

// watch takes down the videos that stopped coming, until the call ends.
func (lc *callSession) watch() {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for range t.C {
		lc.mu.Lock()
		if lc.over {
			lc.mu.Unlock()
			return
		}
		var stale []string
		for id, v := range lc.videos {
			if time.Since(v.last) > videoGone {
				stale = append(stale, id)
			}
		}
		lc.mu.Unlock()
		for _, id := range stale {
			lc.dropVideo(id)
		}
	}
}

func (lc *callSession) phase(p meowcaller.CallPhase) {
	switch p {
	case meowcaller.CallPhaseConnecting:
		lc.update(func(i *model.LiveCall) {
			if i.State != model.CallActive {
				i.State = model.CallConnecting
			}
		})
		go lc.startAudio()
	case meowcaller.CallPhaseActive:
		var camera bool
		lc.update(func(i *model.LiveCall) {
			if i.State != model.CallActive {
				i.State, i.Since = model.CallActive, lc.b.now()
				camera = i.Camera
				if !i.Group && len(i.People) == 1 {
					i.People[0].Ringing = false
				}
			}
		})
		go func() {
			lc.startAudio()
			if camera {
				lc.startCamera()
			}
		}()
	}
}

// endText words why a call ended, when it's worth saying.
func (lc *callSession) endText(reason string) string {
	lc.mu.Lock()
	defer lc.mu.Unlock()
	if lc.hungUp {
		return ""
	}
	connected := !lc.info.Since.IsZero()
	switch {
	case reason == "offer_failed":
		return "The call couldn't connect."
	case reason == "media_lost":
		return "The call's connection was lost."
	case strings.HasPrefix(reason, "server:"):
		return "WhatsApp refused the call (error " + strings.TrimPrefix(reason, "server:") + ")."
	case reason == "rejected" && !lc.info.Incoming:
		return "Call declined"
	case !connected && !lc.info.Incoming:
		return "No answer"
	}
	return ""
}

// startAudio opens the speaker and the microphone, once.
func (lc *callSession) startAudio() {
	lc.mu.Lock()
	if lc.audio || lc.over || lc.call == nil {
		lc.mu.Unlock()
		return
	}
	lc.audio = true
	call := lc.call
	lc.mu.Unlock()

	fx := callio.OpenEffects()
	speaker, err := callio.OpenSpeaker(fx)
	if err != nil {
		lc.b.emit(model.NoticeEvent{Text: "The call has no sound: " + err.Error()})
	}
	mic, err := callio.OpenMic(fx)
	if err != nil {
		lc.b.emit(model.NoticeEvent{Text: "The call can't hear you: " + err.Error()})
	}
	lc.mu.Lock()
	if lc.over {
		lc.mu.Unlock()
		if speaker != nil {
			speaker.Close()
		}
		if mic != nil {
			mic.Close()
		}
		fx.Close()
		return
	}
	lc.speaker, lc.mic, lc.fx = speaker, mic, fx
	var player *meowcaller.Player
	if mic != nil {
		player = meowcaller.NewPlayer()
		lc.player = player
	}
	lc.mu.Unlock()
	if speaker != nil {
		call.Receive(speaker)
	}
	if player != nil {
		call.Subscribe(player)
		player.Play(mic)
	}
}

// startCamera opens the camera and sends what it sees; ownDec shows it.
func (lc *callSession) startCamera() {
	lc.mu.Lock()
	if lc.cam != nil || lc.over || lc.call == nil {
		lc.mu.Unlock()
		return
	}
	lc.mu.Unlock()
	dec, err := callio.NewDecoder(lc.b.wake)
	if err != nil {
		lc.cameraFailed(err)
		return
	}
	cam, err := lc.openCamera(dec)
	if err != nil {
		dec.Close()
		lc.cameraFailed(err)
		return
	}
	lc.mu.Lock()
	if lc.over || lc.cam != nil {
		lc.mu.Unlock()
		cam.Close()
		dec.Close()
		return
	}
	lc.cam, lc.ownDec = cam, dec
	lc.info.Camera = true
	lc.mu.Unlock()
	lc.emit()
}

// openCamera opens the chosen camera (PrefCamera), sending its frames to
// the call and to dec.
func (lc *callSession) openCamera(dec *callio.Decoder) (*callio.Camera, error) {
	call := lc.call
	var cam *callio.Camera
	cam, err := callio.OpenCamera(lc.b.Pref(model.PrefCamera), func(au []byte) {
		// Before the call's video is up this fails, and the frame is lost.
		_ = call.SendVideoWithDuration(au, callio.FrameTime)
		dec.Write(au)
	}, func(err error) {
		lc.mu.Lock()
		current := lc.cam == cam
		lc.mu.Unlock()
		if current { // not one that was swapped for another
			lc.cameraFailed(err)
		}
	})
	return cam, err
}

// cameraFailed turns the camera off in the call after it failed.
func (lc *callSession) cameraFailed(err error) {
	lc.b.log.Warnf("call camera: %v", err)
	lc.b.emit(model.NoticeEvent{Text: err.Error()})
	lc.stopCamera()
	lc.mu.Lock()
	call := lc.call
	lc.mu.Unlock()
	if call != nil {
		go call.SetVideoEnabled(false)
	}
}

// SetCallCameraSource implements model.CallBackend.
func (b *Backend) SetCallCameraSource(name string) {
	if b.Pref(model.PrefCamera) == name {
		return
	}
	b.SetPref(model.PrefCamera, name)
	callio.ListenStream(name == callio.StreamSource)
	lc := b.session()
	if lc == nil {
		return
	}
	// The call's video goes on as it is: the old camera stops (two would
	// send their frames mixed up), the new one starts with a keyframe.
	go func() {
		lc.mu.Lock()
		old, dec := lc.cam, lc.ownDec
		lc.mu.Unlock()
		if old == nil || dec == nil {
			return
		}
		old.Close()
		cam, err := lc.openCamera(dec)
		if err != nil {
			lc.cameraFailed(err)
			return
		}
		lc.mu.Lock()
		if lc.over || lc.cam != old {
			lc.mu.Unlock()
			cam.Close()
			return
		}
		lc.cam = cam
		lc.mu.Unlock()
	}()
}

func (lc *callSession) stopCamera() {
	lc.mu.Lock()
	cam, dec := lc.cam, lc.ownDec
	lc.cam, lc.ownDec = nil, nil
	changed := lc.info.Camera
	lc.info.Camera = false
	lc.mu.Unlock()
	if cam != nil {
		cam.Close()
	}
	if dec != nil {
		dec.Close()
	}
	if changed {
		lc.emit()
	}
}

// videoState follows the other side's camera in a call with one person.
func (lc *callSession) videoState(s meowcaller.VideoState) {
	lc.b.log.Debugf("call video state %d, orientation %d", s.Raw, s.Orientation)
	lc.mu.Lock()
	call := lc.call
	lc.turns = s.Orientation
	lc.mu.Unlock()
	switch {
	case s.Upgrade:
		// They turned their camera on in a voice call: show it. Yours
		// stays as it is.
		go func() {
			if err := call.AcceptVideo(); err != nil {
				lc.b.log.Warnf("accept call video: %v", err)
			}
		}()
	case s.Raw == 0 || s.Raw == 6: // disabled, stopped
		lc.mu.Lock()
		group := lc.info.Group
		lc.mu.Unlock()
		if !group {
			lc.dropVideo("")
		}
	case s.Raw == 5: // they declined your video
		lc.stopCamera()
		lc.b.emit(model.NoticeEvent{Text: "They declined the video call."})
	}
}

// peerVideo is the call's meowcaller.VideoSink: the video of a call
// with one person, which comes without a sender.
type peerVideo struct{ lc *callSession }

// WriteVideo takes one of the other side's access units.
func (p peerVideo) WriteVideo(au []byte) error {
	lc := p.lc
	lc.mu.Lock()
	var who string
	if !lc.bySender && len(lc.info.People) > 0 {
		who = lc.info.People[0].ID
	}
	turns := lc.turns
	lc.mu.Unlock()
	if who != "" {
		lc.video(who, au, turns)
	}
	return nil
}

// SetOrientation implements meowcaller.VideoOrientationSink.
func (p peerVideo) SetOrientation(turns int) {
	p.lc.mu.Lock()
	p.lc.turns = turns
	p.lc.mu.Unlock()
}

func (p peerVideo) Close() error { return nil }

// finish ends the call for the UI and lets go of its devices. It runs
// once, whoever ended it.
func (lc *callSession) finish(text string) {
	lc.mu.Lock()
	if lc.over {
		lc.mu.Unlock()
		return
	}
	lc.over = true
	lc.info.State, lc.info.Err = model.CallEnded, text
	lc.info.Camera = false
	lc.info.People = slices.Clone(lc.info.People)
	for n := range lc.info.People {
		lc.info.People[n].Video = false
	}
	info := lc.info
	mic, speaker, cam, player, fx := lc.mic, lc.speaker, lc.cam, lc.player, lc.fx
	decs := []*callio.Decoder{lc.ownDec}
	for _, v := range lc.videos {
		decs = append(decs, v.dec)
	}
	lc.mic, lc.speaker, lc.cam, lc.player, lc.ownDec, lc.videos = nil, nil, nil, nil, nil, nil
	lc.mu.Unlock()

	if player != nil {
		player.Stop()
	}
	if mic != nil {
		mic.Close()
	}
	if speaker != nil {
		speaker.Close()
	}
	fx.Close() // after the devices that go through it
	if cam != nil {
		cam.Close()
	}
	for _, d := range decs {
		if d != nil {
			d.Close()
		}
	}
	b := lc.b
	b.callMu.Lock()
	if b.live == lc {
		b.live = nil
	}
	b.callMu.Unlock()
	b.emit(model.CallEvent{Call: info})
	lc.record(info)
}

// record stores the card of a call this computer took part in: one started,
// answered or declined here. The rest are stored from their stanzas
// (onCall), and the phone's call log replaces either when it comes.
func (lc *callSession) record(info model.LiveCall) {
	b := lc.b
	if info.ID == "" {
		return
	}
	lc.mu.Lock()
	began, declined := lc.began, lc.declined
	answered := lc.answered
	lc.mu.Unlock()
	if info.Incoming && !answered && !declined {
		return
	}
	chat, err := types.ParseJID(info.ChatID)
	if err != nil {
		return
	}
	msg := &waE2E.CallLogMessage{IsVideo: proto.Bool(info.Video), CallOutcome: waE2E.CallLogMessage_MISSED.Enum()}
	switch {
	case declined:
		msg.CallOutcome = waE2E.CallLogMessage_REJECTED.Enum()
	case !info.Since.IsZero():
		msg.CallOutcome = waE2E.CallLogMessage_CONNECTED.Enum()
		msg.DurationSecs = proto.Int64(int64(b.now().Sub(info.Since).Seconds()))
	case answered:
		msg.CallOutcome = waE2E.CallLogMessage_FAILED.Enum()
	}
	if info.Group {
		msg.CallType = waE2E.CallLogMessage_VOICE_CHAT.Enum() // marks it a group call (callOf)
	}
	caller := types.EmptyJID
	if info.Incoming {
		caller = chat
	}
	b.putCall(callInfo(chat, caller, info.ID, began, !info.Incoming), msg, true)
}
