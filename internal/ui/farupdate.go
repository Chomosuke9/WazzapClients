package ui

import (
	"context"
	"strings"
	"time"

	"github.com/chomosuke9/wazzapclients/internal/accounts"
	"github.com/chomosuke9/wazzapclients/internal/remote/client"
	"github.com/chomosuke9/wazzapclients/internal/remote/wire"
)

// While an account of another computer is open, the Help page's update rows
// are about the app there: nobody may be at that computer (cmd/wazzap
// -headless). It does the update itself (remoteControl.Update); here it's only
// asked where that stands.

// Update implements remote.Control.
func (c remoteControl) Update(what string) wire.Update {
	h := c.h
	up := &h.upd
	step, rel, _, _, _ := up.state()
	if h.canUpdate() {
		switch what {
		case "check":
			if step == updIdle || step == updLatest || step == updFailed {
				up.check()
			}
		case "install":
			if rel != nil && (step == updAvailable || step == updFailed) {
				up.install()
			}
		case "restart":
			if step == updReady {
				// Once the answer is out.
				time.AfterFunc(500*time.Millisecond, up.restart)
			}
		case "auto", "manual":
			h.setAutoUpdates(what == "auto")
		}
	}
	w := up.wire()
	w.Current, w.Able, w.Run, w.Auto = h.o.Version, h.canUpdate(), h.run, h.autoUpdates()
	if w.Err == errNoConnection {
		w.Err = "It couldn't reach GitHub"
	}
	return w
}

// updateFar is client.Update; tests replace it.
var updateFar = func(ctx context.Context, r accounts.Remote, what string) (*wire.Update, error) {
	return client.Update(ctx, r.URL, r.Token, what)
}

// farUpdateEvery is how often another computer is asked while it's updating,
// and farRestart how long it may take to come back.
var (
	farUpdateEvery = time.Second
	farRestart     = 2 * time.Minute
)

// farUpdate is the update of the app on another computer, as last heard.
type farUpdate struct {
	st    *wire.Update
	at    time.Time
	asked int // counts the questions: only the last one's answer counts
	busy  bool
	err   string
	// since is when it began to restart, zero while it doesn't: it doesn't
	// answer meanwhile.
	since time.Time
}

// farUpdateRows are the update rows of the computer the open account is on.
func (u *UI) farUpdateRows(r accounts.Remote) []settingRow {
	f := &u.farUpd
	if !f.busy && u.now().Sub(f.at) > farFor {
		u.doFarUpdate(r, "", 0)
	}
	switch {
	case f.st != nil:
		return updateRowsOf(*f.st, r.Computer, func(what string) { u.doFarUpdate(r, what, 0) })
	case f.err != "":
		return []settingRow{{key: "update", ic: icRefresh, title: "Couldn't ask " + r.Computer + " about updates", sub: f.err + " · Try again",
			run: func() { u.doFarUpdate(r, "", 0) }}}
	}
	return []settingRow{{key: "update", ic: icRefresh, title: "Asking " + r.Computer + " about its version…"}}
}

// doFarUpdate asks the computer of r to do what (remote.Control.Update), or
// only where its update stands, after wait. While it's at something, it goes
// on asking.
func (u *UI) doFarUpdate(r accounts.Remote, what string, wait time.Duration) {
	f := &u.farUpd
	f.asked++
	f.busy = true
	n := f.asked
	u.slashDo(func() func() {
		time.Sleep(wait)
		ctx, cancel := context.WithTimeout(context.Background(), lookTimeout)
		defer cancel()
		st, err := updateFar(ctx, r, what)
		return func() {
			if f.asked != n {
				return
			}
			f.busy, f.at = false, u.now()
			u.settings.stale = true
			if u.farUpdateCame(r, st, err, what != "") {
				u.doFarUpdate(r, "", farUpdateEvery)
			}
		}
	})
}

// farUpdateCame takes in an answer, and reports whether to ask again soon.
func (u *UI) farUpdateCame(r accounts.Remote, st *wire.Update, err error, asked bool) bool {
	f := &u.farUpd
	if err != nil {
		if f.since.IsZero() && f.st != nil && (f.st.Step == string(updDownloading) || f.st.Step == string(updRestarting)) {
			f.since = u.now() // it stopped answering to restart
			f.st.Step = string(updRestarting)
		}
		if !f.since.IsZero() {
			if u.now().Sub(f.since) < farRestart {
				return true
			}
			f.since, f.st = time.Time{}, nil
			err = errNotBack
		}
		f.err = err.Error()
		if asked {
			u.toast(f.err)
		}
		return false
	}
	was := f.st
	f.st, f.err = st, ""
	switch restarting := st.Step == string(updRestarting); {
	case was != nil && was.Run != st.Run:
		f.since = time.Time{}
		if was.Current != st.Current {
			u.toast(r.Computer + " runs " + st.Current + " now")
		}
	case restarting && f.since.IsZero():
		f.since = u.now()
	case !restarting:
		f.since = time.Time{}
	}
	switch updateStep(st.Step) {
	case updChecking, updDownloading, updRestarting:
		return true
	}
	return false
}

// farOf is where the open account is, when it's another computer's.
func (u *UI) farOf() (r accounts.Remote, ok bool) {
	h := u.host
	if h == nil || h.o.Accounts == nil {
		return r, false
	}
	if a := h.o.Accounts.Current(); a != nil && a.Remote != nil {
		return *a.Remote, true
	}
	return r, false
}

// ownUpdateRows are this computer's update rows under another computer's:
// its version alone, unless an update of it is under way or no account is
// linked here, whose Help page would have them.
func (u *UI) ownUpdateRows() []settingRow {
	const here = "this computer"
	h := u.host
	st, act := u.ownUpdate()
	step := updateStep(st.Step)
	show := st.Able && step != updIdle && step != updLatest && step != updChecking
	if !show && st.Able {
		show = true
		for _, a := range h.o.Accounts.Accounts {
			show = show && a.Remote != nil
		}
	}
	if !show {
		st.Able = false
	}
	rows := updateRowsOf(st, here, act)
	for i := range rows {
		rows[i].key = "own:" + rows[i].key
	}
	return rows
}

// releasePage is a page of the app's own releases, or "": another computer
// says which one.
func releasePage(s string) string {
	if !strings.HasPrefix(strings.ToLower(s), strings.ToLower(sourceURL)+"/") {
		return ""
	}
	return s
}
