package client

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/chomosuke9/wazzapclients/internal/model"
	"github.com/chomosuke9/wazzapclients/internal/remote/wire"
)

// queue is what's to do on the other computer, in order. What it can't be
// told now waits, over a restart too.
type queue struct {
	b     *Backend
	mu    sync.Mutex
	jobs  []*job
	ready chan struct{}
	saved bool // the file has jobs
	// due has the jobs saved soon: the connection may be dead without
	// anything saying so, and the app killed meanwhile.
	due chan struct{}
}

// job is a call to make once.
type job struct {
	ID     string
	Method string
	Args   jsontext.Value
	// Msg is the message it sends, as it shows here until the other
	// computer has it.
	Msg *model.Message

	// left is set once nobody waits for its results: an error in them is
	// told then.
	left atomic.Bool
	done chan struct{}
	out  []byte
	err  error
}

func (q *queue) file() string { return filepath.Join(q.b.dir, "queue.json") }

func (q *queue) open(b *Backend) {
	q.b, q.ready, q.due = b, make(chan struct{}, 1), make(chan struct{}, 1)
	data, err := os.ReadFile(q.file())
	if err != nil {
		return
	}
	q.saved = true
	if wire.Unmarshal(data, &q.jobs) != nil {
		q.jobs = nil
	}
	for _, j := range q.jobs {
		j.done = make(chan struct{})
		j.left.Store(true)
	}
}

// save keeps the jobs that wait.
func (q *queue) save() {
	q.mu.Lock()
	defer q.mu.Unlock()
	jobs := slices.Clone(q.jobs)
	jobs = slices.DeleteFunc(jobs, func(j *job) bool { return slices.Contains(passed, j.Method) })
	if len(jobs) == 0 {
		if q.saved {
			_ = os.Remove(q.file())
			q.saved = false
		}
		return
	}
	if data, err := wire.Marshal(jobs); err == nil && writeFile(q.file(), data) == nil {
		q.saved = true
	}
}

func (q *queue) wake() {
	select {
	case q.ready <- struct{}{}:
	default:
	}
}

func (q *queue) add(method string, args []byte, m *model.Message) *job {
	j := &job{ID: randomID(), Method: method, Args: args, Msg: m, done: make(chan struct{})}
	q.mu.Lock()
	q.jobs = append(q.jobs, j)
	q.mu.Unlock()
	if !q.b.connected() {
		q.save()
	} else {
		q.saveSoon()
	}
	q.wake()
	return j
}

func (q *queue) saveSoon() {
	select {
	case q.due <- struct{}{}:
	default:
	}
}

// keep saves the jobs that aren't done soon, which most are.
func (q *queue) keep() {
	for {
		select {
		case <-q.due:
		case <-q.b.ctx.Done():
			return
		}
		select {
		case <-time.After(time.Second):
		case <-q.b.ctx.Done():
			return
		}
		q.save()
	}
}

// setting reports whether a change of a preference waits.
func (q *queue) setting(key string) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	return slices.ContainsFunc(q.jobs, func(j *job) bool {
		var k string
		return j.Method == "SetPref" && wire.Results(j.Args, &k) == nil && k == key
	})
}

// put adds a job nobody waits for.
func (q *queue) put(j *job) {
	j.done = make(chan struct{})
	j.left.Store(true)
	q.mu.Lock()
	q.jobs = append(q.jobs, j)
	q.mu.Unlock()
	q.wake()
}

// settled waits until what's queued now is done.
func (q *queue) settled(ctx context.Context) {
	q.mu.Lock()
	var last *job
	if n := len(q.jobs); n > 0 {
		last = q.jobs[n-1]
	}
	q.mu.Unlock()
	if last != nil {
		select {
		case <-last.done:
		case <-ctx.Done():
		}
	}
}

// waiting are the messages of a chat on their way to the other computer.
func (q *queue) waiting(chat string) []*model.Message {
	q.mu.Lock()
	defer q.mu.Unlock()
	var out []*model.Message
	for _, j := range q.jobs {
		if j.Msg != nil && j.Msg.ChatID == chat {
			m := *j.Msg
			out = append(out, &m)
		}
	}
	return out
}

// arrived notes that the other computer has a message: it shows as it has
// it from now on.
func (q *queue) arrived(id string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, j := range q.jobs {
		if j.Msg != nil && j.Msg.ID == id {
			j.Msg = nil
		}
	}
}

// run makes the calls, one after another.
func (q *queue) run() {
	for {
		q.mu.Lock()
		var j *job
		if len(q.jobs) > 0 {
			j = q.jobs[0]
		}
		q.mu.Unlock()
		if j == nil || !q.b.connected() {
			select {
			case <-q.ready:
				continue
			case <-q.b.ctx.Done():
				return
			}
		}
		ctx, cancel := q.b.living(callMax)
		out, err := q.b.call(ctx, j.Method, j.ID, j.Args)
		cancel()
		if q.b.ctx.Err() != nil {
			return
		}
		if passing(err) {
			select {
			case <-time.After(retryMin):
			case <-q.ready:
			case <-q.b.ctx.Done():
				return
			}
			continue
		}
		j.out, j.err = out, err
		q.mu.Lock()
		q.jobs = slices.DeleteFunc(q.jobs, func(x *job) bool { return x == j })
		m, empty, saved := j.Msg, len(q.jobs) == 0, q.saved
		q.mu.Unlock()
		if empty && saved {
			q.save()
		} else if saved {
			q.saveSoon()
		}
		close(j.done)
		q.b.ended(j, m)
	}
}

// ended says what became of a job: that it failed, and of a message that
// it won't go.
func (b *Backend) ended(j *job, m *model.Message) {
	if isBots(j.Method) {
		b.bots.ended(j)
	}
	if j.err != nil {
		b.notice("Couldn't do that on " + b.Computer() + ": " + j.err.Error())
	}
	if j.err == nil && j.left.Load() && slices.Contains(failing, j.Method) {
		var vs []jsontext.Value
		var s string
		if wire.Unmarshal(j.out, &vs) == nil && len(vs) > 0 && wire.Unmarshal(vs[len(vs)-1], &s) == nil && s != "" {
			b.notice("Couldn't do that on " + b.Computer() + ": " + s)
		}
	}
	if m == nil {
		return
	}
	var sent *model.Message
	if j.err == nil && wire.Results(j.out, &sent) == nil && sent != nil {
		return // it comes as an event
	}
	failed := *m
	failed.Receipt = model.Failed
	b.emit(model.MessageEvent{Msg: &failed})
}

// dirty are the methods whose answers a call changes: reading them right
// after it waits for it.
var dirty = map[string][]string{
	"SetFavorite": {"Lists"}, "SetInList": {"Lists"}, "CreateList": {"Lists"},
	"SetStatusPrivacy": {"StatusPrivacy"}, "MuteStatus": {"StatusPrivacy", "Statuses"}, "ViewStatus": {"Statuses"}, "LikeStatus": {"Statuses"},
	"AddStickerPack": {"StickerPacks", "PackStickers"}, "SetStickerPackOrder": {"StickerPacks"}, "SetFavoriteSticker": {"Stickers"},
	"FollowChannel": {"Channels", "SuggestedChannels"}, "UnfollowChannel": {"Channels", "SuggestedChannels"}, "MuteChannel": {"Channels"},
	"SetProfileName": {"Account"}, "SetAbout": {"Account"}, "SetPrivacy": {"Account"}, "SetDefaultTimer": {"Account"},
	"SetBlocked": {"Info", "Account"}, "ManageGroup": {"Info"}, "SetDisappearing": {"Info"}, "SetMuteAll": {"Info"},
	"SetLocked": {"ChatLock"}, "Unschedule": {"Scheduled"}, "Schedule": {"Scheduled"}, "ScheduleFile": {"Scheduled"},
	"ShareTheme": {"SharedTheme"}, "DropSharedTheme": {"SharedTheme"},
	"PinMessage": {"PinnedMessages"}, "Star": {"Page"}, "KeepInChat": {"Page"}, "OpenedViewOnce": {"Page"}, "Delete": {"Page"},
	"ClearChat": {"Page"}, "DeleteChat": {"Page", "Chats"}, "React": {"Page"},
}

// failing are the calls whose last result is an error.
var failing = []string{"BotSave", "BotOn", "Schedule", "ScheduleFile", "SendSnippet", "SendPayload", "DeleteGroupStatus"}

// passed are the calls that aren't kept over a restart: they ask for what
// the window shows now.
var passed = []string{"SearchMessages", "Gallery", "MediaSummary", "LookupPhone", "ResolveLink", "GroupInvite", "SecurityCode",
	"DiscoverChannels", "RefreshChannel", "OpenStickerPack", "Open", "Retry", "ReportTyping", "CancelTransfer"}

// do queues a call that gives nothing.
func (b *Backend) do(method string, args ...any) *job { return b.doing(method, nil, args...) }

func (b *Backend) doing(method string, m *model.Message, args ...any) *job {
	data, err := wire.Args(args...)
	if err != nil {
		b.notice("Couldn't do that: " + err.Error())
		j := &job{done: make(chan struct{}), err: err}
		close(j.done)
		return j
	}
	j := b.queue.add(method, data, m)
	if ms := dirty[method]; ms != nil {
		b.cache.stale(ms)
	}
	return j
}

// errLate is of a call that isn't done yet: it goes on.
var errLate = errors.New("The other computer hasn't answered yet.")

// wait waits for a job, for so long at most, and reads its results.
func (j *job) wait(d time.Duration, out ...any) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-j.done:
	case <-t.C:
		j.left.Store(true)
		return errLate
	}
	if j.err != nil {
		return j.err
	}
	return wire.Results(j.out, out...)
}
