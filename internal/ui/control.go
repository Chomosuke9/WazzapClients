package ui

import (
	"errors"

	"github.com/chomosuke9/wazzapclients/internal/accounts"
	"github.com/chomosuke9/wazzapclients/internal/model"
	"github.com/chomosuke9/wazzapclients/internal/remote/wire"
)

// This computer's accounts used from others: Smartwatch access' server
// (remote.go) gives WazzapClients elsewhere the same accounts, open or in
// the background (internal/remote's Control). The other end, this app
// using an account of another computer, is a backend like any other's
// (remote/client, opened by openAccount).

// remoteControl is the host as other computers see it.
type remoteControl struct{ h *host }

// Accounts implements remote.Control. Accounts of yet other computers
// aren't passed on: those are asked where they are.
func (c remoteControl) Accounts() []wire.Account {
	h := c.h
	l := h.o.Accounts
	if l == nil {
		return []wire.Account{{ID: h.conn.MeID, Name: h.conn.Me, Open: true}}
	}
	var out []wire.Account
	add := func(a accounts.Account) {
		if a.Remote == nil {
			out = append(out, wire.Account{Dir: a.Dir, ID: a.ID, Name: a.Name, Phone: a.Phone, Open: a.Dir == l.Active, Background: int(a.Background)})
		}
	}
	if a := l.Current(); a != nil {
		add(*a) // linked or not: it can be linked from elsewhere
	}
	for _, a := range l.Others() {
		add(a)
	}
	return out
}

// Account implements remote.Control.
func (c remoteControl) Account(dir string) (model.Backend, wire.Hello) {
	h := c.h
	if l := h.o.Accounts; l != nil {
		if a := l.Find(dir); a == nil || a.Remote != nil {
			return nil, wire.Hello{}
		}
	}
	if dir == h.openDir() {
		return h.b, wire.Hello{Conn: h.conn, Sync: h.sync, CatchUp: h.catchUp}
	}
	bg := h.bg[dir]
	if s := h.switching; bg == nil && s != nil && s.dir == dir {
		bg = s.bg // on its way to the window
	}
	if bg == nil || bg.b == nil {
		return nil, wire.Hello{Conn: model.ConnEvent{State: model.StateConnecting}}
	}
	return bg.b, wire.Hello{Conn: bg.conn, Sync: bg.sync, CatchUp: bg.catchUp}
}

// openDir is the open account's Dir.
func (h *host) openDir() string {
	if h.o.Accounts == nil {
		return ""
	}
	return h.o.Accounts.Active
}

// Use implements remote.Control: an account in use elsewhere stays
// connected here (bgMode).
func (c remoteControl) Use(dir string, on bool) {
	h := c.h
	delete(h.usedUp, dir)
	if h.inUse[dir] == on {
		return
	}
	if bg := h.bg[dir]; !on && bg != nil && bg.b != nil && len(bg.sending) > 0 {
		// What it sent is on its way still: closed now, it would be lost.
		// bgEvents ends the use once it went.
		if h.usedUp == nil {
			h.usedUp = map[string]bool{}
		}
		h.usedUp[dir] = true
		return
	}
	if h.inUse == nil {
		h.inUse = map[string]bool{}
	}
	if on {
		h.inUse[dir] = true
	} else {
		delete(h.inUse, dir)
		h.abandoned(dir)
	}
	if l := h.o.Accounts; l != nil && dir != l.Active && l.Find(dir) != nil {
		h.applyMode(dir)
	}
	h.refreshAccounts()
}

// Front implements remote.Control.
func (c remoteControl) Front(dir string, on bool) {
	h := c.h
	if h.inFront == nil {
		h.inFront = map[string]bool{}
	}
	h.inFront[dir] = on
	if bg := h.bg[dir]; bg != nil && bg.b != nil {
		h.setHidden(bg)
	}
}

// setHidden has a background account show as online or not: it does while
// another computer has it in its window.
func (h *host) setHidden(bg *bgAccount) {
	if x, ok := bg.b.(model.Backgrounder); ok {
		x.SetBackground(!h.inFront[bg.dir])
	}
}

// Sent implements remote.Control.
func (c remoteControl) Sent(dir string, m *model.Message) {
	if dir == c.h.openDir() {
		remoteHost{c.h}.Sent(m)
	}
}

// Read implements remote.Control.
func (c remoteControl) Read(dir, chatID string) {
	h := c.h
	if dir == h.openDir() {
		h.markRead(chatID)
		return
	}
	if bg := h.bg[dir]; bg != nil && bg.b != nil {
		bg.b.Open(chatID)
		bg.notes.read(chatID)
	}
}

// Changed implements remote.Control.
func (c remoteControl) Changed(dir, key string) {
	if h := c.h; dir == h.openDir() && h.u != nil {
		h.u.settings.stale = true
		h.win.Invalidate()
	}
}

// SetMode implements remote.Control.
func (c remoteControl) SetMode(dir string, mode int) { c.h.setBackgroundMode(dir, accounts.Mode(mode)) }

// Logout implements remote.Control.
func (c remoteControl) Logout(dir string) { c.h.logoutAccount(dir) }

// Add implements remote.Control. The account that was open goes on
// connected: nobody asked here to have it, and its bots, stop.
func (c remoteControl) Add() (string, error) {
	h := c.h
	l := h.o.Accounts
	if l == nil || h.o.Open == nil || h.switching != nil {
		return "", errors.New("it can't add an account now")
	}
	if a := l.Current(); a != nil {
		if !a.Linked() {
			return a.Dir, nil // it waits to be linked already
		}
		if a.Remote == nil {
			a.Background = accounts.Always
		}
	}
	dir, err := l.Add()
	if err != nil {
		return "", err
	}
	h.switchAccount(dir)
	return dir, nil
}

// abandoned goes back to an account that is linked once the last computer
// leaves one that was added from elsewhere and never linked. A window shows
// its QR code, and stays on it; headless there's nobody to.
func (h *host) abandoned(dir string) {
	l := h.o.Accounts
	if l == nil || h.headless == nil || h.quitting || dir != l.Active || l.Current().Linked() || h.b.Account().ID != "" {
		return
	}
	if others := l.Others(); len(others) > 0 {
		h.switchAccount(others[0].Dir)
	}
}

// tellRemote passes on an event of the account with dir to the computers
// that use it.
func (h *host) tellRemote(dir string, b model.Backend, e model.Event) {
	if h.remote != nil {
		h.remote.AccountEvent(dir, b, e)
	}
}
