package bot

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// Control is an account's bots as the Bot builder shows and changes them:
// the ones that run here (Backend), or those of an account on another
// computer, which run there (package remote/client's Bots).
type Control interface {
	// Enabled reports whether the bots run, and Chosen whether that was
	// ever turned on or off.
	Enabled() bool
	Chosen() bool
	SetEnabled(on bool)
	// List and Find give the bots, which are only to read.
	List() []*Bot
	Find(id string) *Bot
	Save(x Bot) (id string, err error)
	SetOn(id string, on bool) error
	Remove(id string)
	Import(flows []Shared) (ids []string, err error)
	Status(id string) (state State, runs int, last time.Time)
	Log(id string) []Line
	ClearLog(id string)
	// Origin is the file of this computer that a script was imported from,
	// "" for none.
	Origin(id string) string
	// Here is a file a bot sends as one of this computer's. It may take a
	// while: call it on a goroutine.
	Here(path string) string
	// Try gives what runs t where the bots run. id is the bot's, "" for one
	// not saved.
	Try(t *Trial, id string) Trier
}

// Trier runs a flow's code and pages for Try it (Trial).
type Trier interface {
	Run(s *Block, vars map[string]string, in *model.Message, done func(port int, err error))
	Stop()
	Close()
}

var _ Control = (*Backend)(nil)

// Chosen implements Control.
func (b *Backend) Chosen() bool { return b.Pref(PrefOn) != "" }

// Origin implements Control.
func (b *Backend) Origin(id string) string {
	if x := b.Find(id); x != nil {
		return x.Path
	}
	return ""
}

// Here implements Control.
func (b *Backend) Here(path string) string { return path }

// Try implements Control.
func (b *Backend) Try(t *Trial, id string) Trier {
	if b.Find(id) != nil {
		t.Dir, _ = b.Folder(id)
	}
	return t
}

// Base is the name of a file in the path another computer gave, whose
// system may be another one.
func Base(path string) string { return path[strings.LastIndexAny(path, `/\`)+1:] }

// NewID makes the ID of a bot.
func NewID() string { return newID() }

// ValidID reports whether id is one NewID could make: it names a folder.
func ValidID(id string) bool { return validID(id) }

// Clone is a copy of x that shares nothing with it. The pictures' previews
// aren't in it.
func (x *Bot) Clone() (Bot, error) {
	var out Bot
	data, err := json.Marshal(x)
	if err == nil {
		err = json.Unmarshal(data, &out)
	}
	return out, err
}

// Files are the paths of the files a bot sends, to change in x, which must
// be a Clone. A script's own Path isn't one of them.
func (x *Bot) Files() []*string {
	var out []*string
	add := func(p *string) {
		if *p != "" {
			out = append(out, p)
		}
	}
	if x.Rule != nil {
		for i := range x.Rule.Steps {
			add(&x.Rule.Steps[i].Path)
		}
	}
	if x.Flow != nil {
		for i := range x.Flow.Blocks {
			b := &x.Flow.Blocks[i]
			add(&b.Path)
			if b.Message != nil {
				add(&b.Message.Draft.Header.File)
				for j := range b.Message.Draft.Cards {
					add(&b.Message.Draft.Cards[j].Header.File)
				}
			}
		}
	}
	return out
}

// Made is a bot saved from another computer.
type Made struct {
	Bot Bot
	// Code are a script's files, its own first, when it was imported there:
	// the others are those it requires.
	Code []CodeFile
}

// CodeFile is a file of a script. Name is its path from the script's own
// folder, with slashes, and Path where it is now.
type CodeFile struct{ Name, Path string }

// Take is Save for a bot made on another computer. Its files that came from
// there are in the folder from, for a while only: they go to the bot's own
// folder. It returns the bot as it was saved.
func (b *Backend) Take(m Made, from string) (*Bot, error) {
	x := m.Bot
	if !validID(x.ID) {
		x.ID = newID()
	}
	dir, err := b.Folder(x.ID)
	if err != nil {
		return nil, err
	}
	for _, p := range x.Files() {
		if inside(from, *p) {
			if *p, err = bring(*p, filepath.Join(dir, "files"), Base(*p), false); err != nil {
				return nil, err
			}
		}
	}
	for i, f := range m.Code {
		if !filepath.IsLocal(filepath.FromSlash(f.Name)) || !inside(from, f.Path) {
			return nil, errors.New(f.Name + " isn't a file of the bot's.")
		}
		to, err := bring(f.Path, filepath.Join(dir, "code"), filepath.FromSlash(f.Name), true)
		if err != nil {
			return nil, err
		}
		if i == 0 {
			x.Path = to
		}
	}
	id, err := b.Save(x)
	if err != nil {
		return nil, err
	}
	return b.Find(id), nil
}

func inside(dir, path string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != "." && filepath.IsLocal(rel)
}

// bring moves a file into dir, under its name, and returns its path there.
// Another file of that name is replaced if over, and else keeps its name;
// the same one is used again. Where it went stays beside where it was, in
// the folder that's only for a while: the call that brings it may be repeated,
// after a restart too.
func bring(from, dir, name string, over bool) (string, error) {
	to := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
		return "", err
	}
	went := from + ".went"
	if _, err := os.Stat(from); err != nil {
		if at, e := os.ReadFile(went); e == nil && inside(dir, string(at)) {
			if _, e := os.Stat(string(at)); e == nil {
				return string(at), nil // the call that brought it is repeated
			}
		}
		return "", errors.New(filepath.Base(name) + " didn't arrive.")
	}
	ext := filepath.Ext(to)
	stem := strings.TrimSuffix(to, ext)
	for i := 2; !over; i++ {
		if _, err := os.Stat(to); err != nil {
			break
		}
		if sameFile(from, to) {
			if err := os.WriteFile(went, []byte(to), 0o600); err != nil {
				return "", err
			}
			_ = os.Remove(from)
			return to, nil
		}
		to = fmt.Sprintf("%s (%d)%s", stem, i, ext)
	}
	if err := os.WriteFile(went, []byte(to), 0o600); err != nil {
		return "", err
	}
	if os.Rename(from, to) == nil {
		return to, nil
	}
	// The folders may be on two disks.
	if err := copyFile(from, to); err != nil {
		return "", err
	}
	_ = os.Remove(from)
	return to, nil
}

func copyFile(from, to string) error {
	src, err := os.Open(from)
	if err != nil {
		return err
	}
	defer src.Close()
	dst, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(dst, src)
	return errors.Join(err, dst.Close())
}

func sameFile(a, b string) bool {
	x, err1 := os.Open(a)
	if err1 != nil {
		return false
	}
	defer x.Close()
	y, err2 := os.Open(b)
	if err2 != nil {
		return false
	}
	defer y.Close()
	s, err1 := x.Stat()
	t, err2 := y.Stat()
	if err1 != nil || err2 != nil || s.Size() != t.Size() {
		return false
	}
	p, q := make([]byte, 64<<10), make([]byte, 64<<10)
	for {
		n, err1 := io.ReadFull(x, p)
		m, err2 := io.ReadFull(y, q)
		if n != m || !bytes.Equal(p[:n], q[:m]) {
			return false
		}
		if err1 != nil || err2 != nil {
			return errors.Is(err1, io.EOF) || errors.Is(err1, io.ErrUnexpectedEOF)
		}
	}
}

// What another computer is told of the bots (Report): only what changed
// since what it has.

// Have is what the other computer has of a Report.
type Have struct {
	At, List int64
	// Logs are the logs it shows, by the bot's ID, and the number of the
	// line it wants next.
	Logs map[string]int64
}

// Report is the bots, and what they're doing.
type Report struct {
	// At counts all the changes, and List those of the bots themselves. A
	// later start of the app counts from higher up.
	At, List int64
	// Bots, On and Chosen are only there if List isn't what they have.
	Bots       []*Bot
	On, Chosen bool
	Doing      map[string]Doing
	Logs       map[string]LogPart
}

// Doing is a bot's Status.
type Doing struct {
	State State
	Runs  int
	Last  time.Time
}

// LogPart is what a log has from a line on. Those before First are gone.
type LogPart struct {
	First, Next int64
	Lines       []Line // the last of them
}

// Changes counts what a Report would tell. It's for any goroutine.
func (b *Backend) Changes() int64 { return b.changes.Load() }

// Report tells what changed since have.
func (b *Backend) Report(have Have) Report {
	r := Report{At: b.changes.Load(), List: b.listed, Doing: make(map[string]Doing, len(b.bots)), Logs: map[string]LogPart{}}
	if have.List != b.listed {
		r.Bots, r.On, r.Chosen = b.bots, b.on, b.Chosen()
	}
	for _, x := range b.bots {
		var d Doing
		d.State, d.Runs, d.Last = b.Status(x.ID)
		r.Doing[x.ID] = d
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	for id, next := range have.Logs {
		ls, first := b.logs[id], b.firstLine(id)
		p := LogPart{First: first, Next: first + int64(len(ls))}
		if at := min(max(next-first, 0), int64(len(ls))); at < int64(len(ls)) {
			p.Lines = slices.Clone(ls[at:])
		}
		r.Logs[id] = p
	}
	return r
}

// firstLine is the number of the first line a bot's log has. It's called
// with b.mu held.
func (b *Backend) firstLine(id string) int64 {
	if n, ok := b.first[id]; ok {
		return n
	}
	return b.began
}

// listChanged says that the bots changed: to this computer's window, and to
// those of others.
func (b *Backend) listChanged() {
	b.listed = b.changes.Add(1)
	b.out = append(b.out, model.BotsEvent{})
	b.wake()
}

// Added are the bots that Import makes of flows, given those that are there.
func Added(bots []*Bot, flows []Shared) []*Bot {
	same := func(f *Flow) string { d, _ := json.Marshal(f.apart()); return string(d) }
	here := map[string]string{}
	for _, x := range bots {
		here[x.Name] = ""
		if x.Flow != nil {
			here[x.Name] = same(x.Flow)
		}
	}
	var out []*Bot
	for _, x := range flows {
		is := same(x.Flow)
		name, taken := x.Name, false
		for i := 2; ; i++ {
			had, ok := here[name]
			if !ok {
				break
			}
			if taken = had == is; taken {
				break
			}
			name = fmt.Sprintf("%s (%d)", x.Name, i)
		}
		if taken {
			continue
		}
		here[name] = is
		out = append(out, &Bot{ID: newID(), Name: name, Flow: x.Flow})
	}
	return out
}
