// Package accounts keeps the list of WhatsApp accounts linked on this
// computer. Each account has its own data directory: the first one is the
// data directory itself, so an install that had a single account keeps
// its data where it was, and the ones added later live in accounts/<n>.
// One account is open (in the window) at a time; the others are closed
// or, as their Mode says, run in the background.
package accounts

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"time"
)

const (
	listFile    = "accounts.json"
	pictureFile = "account.jpg"
)

// Account is a linked account, or one being linked.
type Account struct {
	// Dir is the account's data directory, relative to the root and
	// slash-separated; "" is the root itself.
	Dir string `json:"dir"`
	// ID is the account's own JID, once linked.
	ID    string `json:"id,omitempty"`
	Name  string `json:"name,omitempty"`
	Phone string `json:"phone,omitempty"` // international format, with a leading +
	// Background is how the account runs while another one is open.
	Background Mode `json:"background,omitempty"`
	// Checked is when the account last caught up with WhatsApp: a check
	// in the background finished, or it stopped being the open one.
	Checked time.Time `json:"checked,omitzero"`
	// Remote is set for an account that is another computer's: this one
	// uses it through that computer, where it stays linked.
	Remote *Remote `json:"remote,omitempty"`
}

// Remote is where an account of another computer is.
type Remote struct {
	// URL is its server's address ("http://100.64.0.1:8642") and Token
	// what it asks for (its Smartwatch access).
	URL   string `json:"url"`
	Token string `json:"token"`
	// Dir is the account's Dir there, and Computer that computer's name.
	Dir      string `json:"dir"`
	Computer string `json:"computer,omitempty"`
}

// Linked reports whether the account was linked, or is another computer's.
func (a *Account) Linked() bool { return a.ID != "" || a.Remote != nil }

// Label names the account in notifications and lists: its name, or its
// number.
func (a *Account) Label() string {
	if a.Name != "" {
		return a.Name
	}
	return a.Phone
}

// Mode is how an account runs while another one is open: not at all
// (Off, the default), connected all the time (Always), or connecting
// every so many minutes to take the messages WhatsApp kept for it (a
// positive Mode, one of Checks).
type Mode int

const (
	Off    Mode = 0
	Always Mode = -1
)

// Checks are the intervals a Mode can check at, in minutes.
var Checks = []Mode{5, 15, 30, 60}

// Every is how often an account in this mode checks for messages, or 0
// if it doesn't check.
func (m Mode) Every() time.Duration {
	if m <= 0 {
		return 0
	}
	return time.Duration(m) * time.Minute
}

// String describes the mode in settings.
func (m Mode) String() string {
	switch {
	case m == Off:
		return "Only while open"
	case m == Always:
		return "Always connected"
	case m == 60:
		return "Check every hour"
	}
	return "Check every " + strconv.Itoa(int(m)) + " minutes"
}

// InBackground reports whether the account runs while another one is
// open: it's linked and its mode isn't Off.
func (a *Account) InBackground() bool { return a.Linked() && a.Background != Off }

// List is the accounts of a root data directory.
type List struct {
	root     string
	Active   string    `json:"active"` // the open account's Dir
	Accounts []Account `json:"accounts"`
}

// Load reads the accounts of root. Without a list (the first run, or an
// install from before accounts), root itself is the only account.
func Load(root string) *List {
	l := &List{root: root}
	if data, err := os.ReadFile(filepath.Join(root, listFile)); err == nil {
		_ = json.Unmarshal(data, l)
	}
	if len(l.Accounts) == 0 {
		l.Accounts = []Account{{Dir: ""}}
	}
	if l.Find(l.Active) == nil {
		l.Active = l.Accounts[0].Dir
	}
	return l
}

// Save writes the list.
func (l *List) Save() error {
	data, err := json.MarshalIndent(l, "", "\t")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(l.root, 0o700); err != nil {
		return err
	}
	tmp := filepath.Join(l.root, listFile+".tmp")
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(l.root, listFile))
}

// Path returns the data directory of the account with dir.
func (l *List) Path(dir string) string {
	return filepath.Join(l.root, filepath.FromSlash(dir))
}

// PicturePath is where an account's profile picture is kept, for showing
// it while another account is open.
func (l *List) PicturePath(dir string) string {
	return filepath.Join(l.Path(dir), pictureFile)
}

// Find returns the account with dir, or nil.
func (l *List) Find(dir string) *Account {
	for i := range l.Accounts {
		if l.Accounts[i].Dir == dir {
			return &l.Accounts[i]
		}
	}
	return nil
}

// Current returns the open account.
func (l *List) Current() *Account { return l.Find(l.Active) }

// Others lists the linked accounts besides the open one.
func (l *List) Others() []Account {
	var out []Account
	for _, a := range l.Accounts {
		if a.Dir != l.Active && a.Linked() {
			out = append(out, a)
		}
	}
	return out
}

// Add appends a new account, not linked yet, with an unused data
// directory, and returns its Dir. Leftovers of a removed account in that
// directory are deleted first.
func (l *List) Add() (string, error) {
	if l.Find("") == nil {
		return l.add("")
	}
	return l.AddApart()
}

// AddApart is Add for an account of another computer, which never gets the
// root: what it keeps goes with its directory, and nothing else wipes it.
func (l *List) AddApart() (string, error) {
	dir := ""
	for n := 2; dir == "" || l.Find(dir) != nil; n++ {
		dir = path.Join("accounts", strconv.Itoa(n))
	}
	return l.add(dir)
}

func (l *List) add(dir string) (string, error) {
	if dir != "" {
		if err := os.RemoveAll(l.Path(dir)); err != nil {
			return "", err
		}
	}
	l.Accounts = append(l.Accounts, Account{Dir: dir})
	return dir, nil
}

// Remove takes an account off the list and deletes its data directory,
// which must not be open. The root's data stays: it holds the other
// accounts too, and logging out already wiped its session and messages.
func (l *List) Remove(dir string) error {
	i := slices.IndexFunc(l.Accounts, func(a Account) bool { return a.Dir == dir })
	if i < 0 {
		return nil
	}
	l.Accounts = slices.Delete(l.Accounts, i, i+1)
	if len(l.Accounts) == 0 {
		l.Accounts = []Account{{Dir: ""}}
	}
	if l.Find(l.Active) == nil {
		l.Active = l.Accounts[0].Dir
	}
	if dir == "" {
		err := os.Remove(l.PicturePath(dir))
		if errors.Is(err, fs.ErrNotExist) {
			err = nil
		}
		return err
	}
	return os.RemoveAll(l.Path(dir))
}
