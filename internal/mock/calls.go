package mock

import (
	"fmt"
	"hash/fnv"
	"image"
	"image/color"
	"math"
	"slices"
	"sync"
	"time"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// The demo's calls go nowhere: one you start is answered after two
// seconds (a group's by its first members, the last one going on
// ringing), and nothing is heard or seen.

type callState struct {
	mu   sync.Mutex
	call *model.LiveCall
	seq  int
	pics map[string]*image.RGBA // the demo's video, by person
}

func (b *Backend) setCall(f func(c *model.LiveCall)) {
	b.calls.mu.Lock()
	c := b.calls.call
	if c == nil {
		b.calls.mu.Unlock()
		return
	}
	f(c)
	ev := model.CallEvent{Call: *c}
	ev.Call.People = slices.Clone(c.People)
	if c.State == model.CallEnded {
		b.calls.call = nil
	}
	b.calls.mu.Unlock()
	b.emit(ev)
}

func (b *Backend) newCall(c model.LiveCall) bool {
	b.calls.mu.Lock()
	if b.calls.call != nil {
		b.calls.mu.Unlock()
		return false
	}
	b.calls.seq++
	c.ID = fmt.Sprint("call", b.calls.seq)
	b.calls.call = &c
	b.calls.mu.Unlock()
	b.emit(model.CallEvent{Call: c})
	return true
}

// StartCall implements model.CallBackend.
func (b *Backend) StartCall(chatID string, video bool) {
	c := model.LiveCall{ChatID: chatID, Video: video, Camera: video, State: model.CallCalling}
	if info := b.Info(chatID); info != nil && info.IsGroup {
		c.Group = true
		for _, m := range info.Members {
			if !m.Me && len(c.People) < 5 {
				c.People = append(c.People, model.CallPerson{ID: m.ID, Ringing: true})
			}
		}
	} else {
		c.People = []model.CallPerson{{ID: chatID, Ringing: true}}
	}
	if !b.newCall(c) {
		return
	}
	b.calls.mu.Lock()
	id := b.calls.call.ID
	b.calls.mu.Unlock()
	time.AfterFunc(2*time.Second, func() {
		b.setCall(func(c *model.LiveCall) {
			if c.ID == id && c.State == model.CallCalling {
				b.connect(c)
			}
		})
	})
}

// connect makes a call one you're in: everyone answered but a bigger
// group's last person, and in a video call all but the second show video.
func (b *Backend) connect(c *model.LiveCall) {
	c.State, c.Since, c.Camera = model.CallActive, b.now(), c.Video
	for i := range c.People {
		c.People[i].Ringing = len(c.People) > 2 && i == len(c.People)-1
		c.People[i].Video = c.Video && !c.People[i].Ringing && (i != 1 || len(c.People) < 3)
		c.People[i].Muted = i == 1
	}
}

// Ring makes someone call you, as a test or a screenshot wants.
func (b *Backend) Ring(chatID string, video bool) {
	b.newCall(model.LiveCall{ChatID: chatID, People: []model.CallPerson{{ID: chatID}}, Video: video, Incoming: true, State: model.CallRinging})
}

// AnswerCall implements model.CallBackend. In the demo it also answers
// a call you started, for the other side, without the wait.
func (b *Backend) AnswerCall() {
	b.setCall(func(c *model.LiveCall) {
		if c.State == model.CallRinging || c.State == model.CallCalling {
			b.connect(c)
		}
	})
}

// EndCall implements model.CallBackend.
func (b *Backend) EndCall() {
	b.setCall(func(c *model.LiveCall) { c.State, c.Camera = model.CallEnded, false })
}

// SetCallMuted implements model.CallBackend.
func (b *Backend) SetCallMuted(muted bool) {
	b.setCall(func(c *model.LiveCall) { c.Muted = muted })
}

// SetCallCamera implements model.CallBackend.
func (b *Backend) SetCallCamera(on bool) {
	b.setCall(func(c *model.LiveCall) { c.Camera = on })
}

// SetCallCameraSource implements model.CallBackend.
func (b *Backend) SetCallCameraSource(name string) { b.SetPref(model.PrefCamera, name) }

// CallFrame implements model.CallBackend.
// The demo's video is a still picture a person: a gradient in a color
// of their own, upright like a phone's for the others and wide for you.
func (b *Backend) CallFrame(who string) (*image.RGBA, uint64) {
	b.calls.mu.Lock()
	defer b.calls.mu.Unlock()
	c := b.calls.call
	if c == nil || c.State != model.CallActive {
		return nil, 0
	}
	if who == "" && !c.Camera {
		return nil, 0
	}
	if who != "" && !slices.ContainsFunc(c.People, func(p model.CallPerson) bool { return p.ID == who && p.Video }) {
		return nil, 0
	}
	if img := b.calls.pics[who]; img != nil {
		return img, 1
	}
	w, h := 360, 480
	if who == "" {
		w, h = 640, 480
	}
	hash := fnv.New32a()
	hash.Write([]byte(who))
	hue := hash.Sum32()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			t := float64(x+y) / float64(w+h)
			d := math.Hypot(float64(x-w/2), float64(y-h*2/5)) / float64(h)
			v := 1.0
			if d < 0.22 {
				v = 1.5 // a head, of sorts
			}
			img.SetRGBA(x, y, color.RGBA{
				R: uint8(min(255, v*(40+float64(hue&0x7f)*t))),
				G: uint8(min(255, v*(50+float64(hue>>8&0x7f)*(1-t)))),
				B: uint8(min(255, v*(70+float64(hue>>16&0x7f)*t))),
				A: 255,
			})
		}
	}
	if b.calls.pics == nil {
		b.calls.pics = make(map[string]*image.RGBA)
	}
	b.calls.pics[who] = img
	return img, 1
}
