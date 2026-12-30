package ui

import (
	"cmp"
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/chomosuke9/wazzapclients/internal/remote/wire"
	"github.com/chomosuke9/wazzapclients/internal/update"
)

// updateStep is where an update stands. The Help page's "Check for
// updates" row checks, and once a newer release is found, the same row
// downloads it and restarts the app.
//
// With Automatic updates on (prefAutoUpdate, an app preference, on by
// default) the app checks by itself a minute after it starts and every
// few hours after (autoUpdate). It downloads a newer release and puts it
// in place without restarting: the next start runs it, the Help row
// offers to restart now, and the app restarts by itself, in the
// background, once no window is open (updateReady).
//
// Other computers are told it as it is (wire.Update).
type updateStep string

const (
	updIdle        updateStep = ""
	updChecking    updateStep = "checking"
	updLatest      updateStep = "latest"    // the check found nothing newer
	updAvailable   updateStep = "available" // rel is newer
	updDownloading updateStep = "downloading"
	updRestarting  updateStep = "restarting"
	updFailed      updateStep = "failed" // err; rel is set when the download failed
	updReady       updateStep = "ready"  // rel is in place (an automatic update): it runs once restarted
)

// prefAutoUpdate turns automatic updates off when "off".
const prefAutoUpdate = "autoupdate"

// Automatic updates check autoUpdateDelay after the app starts, then
// every autoUpdateEvery.
const (
	autoUpdateDelay = time.Minute
	autoUpdateEvery = 4 * time.Hour
)

// updater runs updates for the host, so one goes on when the window is
// closed and a new window shows where it stands. Its work runs on
// goroutines of its own, hence the lock.
type updater struct {
	h   *host
	exe string // the running executable, read before anything renames it

	mu          sync.Mutex
	step        updateStep
	rel         *update.Release
	done, total int64
	err         error
	announced   bool // the window has toasted that rel is ready
}

// canUpdate reports whether this build updates itself: a release (not a
// prerelease) that knows how to start again.
func (h *host) canUpdate() bool {
	return update.Supported(h.o.Version) && h.o.Relaunch != nil && h.upd.exe != ""
}

// autoUpdates reports whether the app updates by itself. A server without a
// window only does once told to: it restarts for it, and with it its bots.
func (h *host) autoUpdates() bool {
	if h.o.Headless != nil {
		return h.b.Pref(prefAutoUpdate) == "on"
	}
	return prefOn(h.b, prefAutoUpdate)
}

func (h *host) setAutoUpdates(on bool) {
	if on && h.o.Headless != nil {
		h.b.SetPref(prefAutoUpdate, "on")
		return
	}
	setPref(h.b, prefAutoUpdate, on)
}

func (up *updater) state() (updateStep, *update.Release, int64, int64, error) {
	up.mu.Lock()
	defer up.mu.Unlock()
	return up.step, up.rel, up.done, up.total, up.err
}

func (up *updater) set(f func()) {
	up.mu.Lock()
	f()
	up.mu.Unlock()
	up.h.request(request{kind: reqRedraw})
}

// check looks for a newer release.
func (up *updater) check() {
	up.set(func() { up.step, up.err = updChecking, nil })
	go func() {
		rel, err := update.Check(context.Background(), up.h.o.Version)
		up.set(func() {
			up.rel, up.err = rel, err
			switch {
			case err != nil:
				up.step = updFailed
			case rel == nil:
				up.step = updLatest
			default:
				up.step = updAvailable
			}
		})
	}()
}

// startAuto asks for an automatic check now and then, for as long as the
// app runs. Each tick goes through the UI goroutine (autoUpdate), which
// reads the preference; a tick dropped with the request queue full waits
// for the next.
func (h *host) startAuto() {
	if !h.canUpdate() {
		return
	}
	go func() {
		time.Sleep(autoUpdateDelay)
		for {
			h.request(request{kind: reqAutoUpdate})
			time.Sleep(autoUpdateEvery)
		}
	}()
}

// autoUpdate checks for a newer release and, when there's one, downloads
// it and puts it in place, unless the user turned automatic updates off
// or an update is under way.
func (h *host) autoUpdate() {
	up := &h.upd
	if !h.canUpdate() || !h.autoUpdates() {
		return
	}
	up.mu.Lock()
	prev := up.step
	busy := prev != updIdle && prev != updLatest && prev != updFailed
	if !busy {
		up.step = updChecking
	}
	up.mu.Unlock()
	if busy {
		return
	}
	go func() {
		rel, err := update.Check(context.Background(), h.o.Version)
		if err != nil {
			// Offline, most likely: a check of its own says nothing.
			up.set(func() { up.step = prev })
			return
		}
		if rel == nil {
			up.set(func() { up.step, up.rel, up.err = updLatest, nil, nil })
			return
		}
		up.set(func() { up.rel, up.step, up.done, up.total, up.err = rel, updDownloading, 0, rel.Size(), nil })
		err = rel.Download(context.Background(), up.exe, h.o.Version, func(done, total int64) {
			up.set(func() { up.done, up.total = done, total })
		})
		if err == nil {
			err = update.Apply(up.exe)
		}
		if err != nil {
			os.Remove(update.Staged(up.exe))
			up.set(func() { up.step, up.err = updFailed, err })
			return
		}
		up.set(func() { up.step = updReady })
	}()
}

// updateReady runs on the UI goroutine when an update moved on: with one
// in place, it restarts the app if no window is open, or else toasts once.
// It reports whether the app is quitting.
func (h *host) updateReady() bool {
	up := &h.upd
	up.mu.Lock()
	ready, rel := up.step == updReady, up.rel
	announce := ready && h.u != nil && !up.announced
	if announce {
		up.announced = true
	}
	up.mu.Unlock()
	if !ready {
		return false
	}
	if h.win == nil {
		return h.restart()
	}
	if announce {
		h.u.toast(rel.Version + " is ready. Restart from Settings > Help and feedback, or it runs next time.")
	}
	return false
}

// install downloads the release found, puts it in place and restarts.
func (up *updater) install() {
	rel := up.rel
	up.set(func() { up.step, up.done, up.total, up.err = updDownloading, 0, rel.Size(), nil })
	go func() {
		err := rel.Download(context.Background(), up.exe, up.h.o.Version, func(done, total int64) {
			up.set(func() { up.done, up.total = done, total })
		})
		if err == nil {
			err = update.Apply(up.exe)
		}
		if err != nil {
			os.Remove(update.Staged(up.exe))
			up.set(func() { up.step, up.err = updFailed, err })
			return
		}
		up.set(func() { up.step = updRestarting })
		up.h.reqs <- request{kind: reqRestart} // not dropped, as a redraw can be
	}()
}

// restart runs the release that is in place. It waits for the UI goroutine.
func (up *updater) restart() {
	up.set(func() { up.step = updRestarting })
	up.h.reqs <- request{kind: reqRestart}
}

// restart starts the updated executable and quits. The new process waits
// for this one to exit, which lets go of the single-instance lock. Without
// a window open it starts in the background too. The headless mode's Run
// does it by itself, once everything is closed.
func (h *host) restart() bool {
	if h.o.Headless != nil {
		h.headless.say("Restarting to run the new version.")
		h.again = true
		return true
	}
	args := append(append([]string(nil), h.o.Relaunch...), "-wait-pid", strconv.Itoa(os.Getpid()))
	if h.win == nil {
		args = append(args, "-background")
	}
	if err := exec.Command(h.upd.exe, args...).Start(); err != nil {
		h.upd.set(func() { h.upd.step, h.upd.err = updFailed, err })
		return false
	}
	return h.handle(request{kind: reqQuit})
}

// updateRows are the Help page's rows about this version and updates, or
// those of the computer the open account is on.
func (u *UI) updateRows() []settingRow {
	if r, ok := u.farOf(); ok {
		return append(u.farUpdateRows(r), u.ownUpdateRows()...)
	}
	st, act := u.ownUpdate()
	return updateRowsOf(st, "", act)
}

// wire is where the update stands, as another computer is told.
func (up *updater) wire() wire.Update {
	step, rel, done, total, err := up.state()
	w := wire.Update{Step: string(step), Done: done, Total: total}
	if rel != nil {
		w.Version, w.Size, w.Page = rel.Version, rel.Size(), rel.Page
	}
	if err != nil {
		w.Err = updateError(err, up.exe)
	}
	return w
}

// ownUpdate is the update of the app here, and what its rows do.
func (u *UI) ownUpdate() (wire.Update, func(what string)) {
	h := u.host
	if h == nil {
		return wire.Update{}, nil
	}
	up := &h.upd
	w := up.wire()
	w.Current, w.Able, w.Auto = h.o.Version, h.canUpdate(), prefOn(u.backend, prefAutoUpdate)
	return w, func(what string) {
		switch what {
		case "check":
			up.check()
		case "install":
			up.install()
		case "restart":
			// The UI goroutine can't wait for its own queue.
			go up.restart()
		case "auto", "manual":
			setPref(u.backend, prefAutoUpdate, what == "auto")
		}
	}
}

// updateRowsOf are the rows of the update st of the app on the computer at,
// "" when there's no doubt which one. act does what they say (Control.Update).
func updateRowsOf(st wire.Update, at string, act func(what string)) []settingRow {
	on, app := "", appName
	if at != "" {
		on = " on " + at
		app += on
	}
	rows := []settingRow{{key: "version", kind: setInfo, title: "Version" + on, sub: cmp.Or(st.Current, "Development build")}}
	if !st.Able {
		return rows
	}
	do := func(what string) func() { return func() { act(what) } }
	// "Update to v1" here, "Update vps to v1" elsewhere.
	name := func(verb string) string { return strings.TrimSpace(verb + " " + at) }
	r := settingRow{key: "update", ic: icRefresh, title: "Check for updates" + on, run: do("check")}
	step := updateStep(st.Step)
	switch step {
	case updChecking:
		r.title, r.run = "Checking for updates"+on+"…", nil
	case updLatest:
		r.title, r.sub = app+" is up to date", "Check again"
	case updAvailable:
		r.ic, r.title = icDownload, name("Update")+" to "+st.Version
		r.sub = "Download and restart"
		if st.Size > 0 {
			r.sub = "Download (" + formatSize(st.Size) + ") and restart"
		}
		if at != "" {
			r.sub += " " + appName + " there"
		}
		r.run = do("install")
	case updDownloading:
		r.ic, r.title, r.run = icDownload, "Downloading "+st.Version+on+"…", nil
		if st.Total > 0 {
			r.sub = strconv.Itoa(int(st.Done*100/st.Total)) + "% of " + formatSize(st.Total)
		}
	case updRestarting:
		r.title, r.run = name("Restarting")+"…", nil
	case updFailed:
		r.title, r.sub = "Couldn't check for updates"+on, st.Err+" · Try again"
		if st.Version != "" {
			r.title, r.run = name("Couldn't update")+" to "+st.Version, do("install")
		}
	case updReady:
		r.title, r.sub = name("Restart")+" to update to "+st.Version, "It's downloaded and runs next time "+appName+" starts"
		r.run = do("restart")
	}
	rows = append(rows, r)
	auto := settingRow{key: prefAutoUpdate, kind: setToggle, on: st.Auto, title: "Automatic updates" + on,
		sub: "Download new versions in the background and install them when " + appName + " restarts", run: do("auto")}
	if at != "" {
		auto.sub = "Download new versions in the background, and restart to run them while no window is open there"
	}
	if st.Auto {
		auto.run = do("manual")
	}
	rows = append(rows, auto)
	if page := releasePage(st.Page); st.Version != "" && page != "" && step != updLatest {
		rows = append(rows, settingRow{key: "whatsnew", ic: icInfo, title: "What's new in " + st.Version,
			sub: "Release notes and downloads", trailing: icOpenInNew, run: func() { openURL(page) }})
	}
	return rows
}

// errNoConnection is what most often goes wrong.
const errNoConnection = "Check your connection"

// errNotBack is of another computer that restarted and wasn't heard of since.
var errNotBack = errors.New("It hasn't answered since it restarted")

// updateError says what went wrong in a few words.
func updateError(err error, exe string) string {
	switch {
	case errors.Is(err, update.ErrNoBuild):
		return "There's no build for this system"
	case errors.Is(err, update.ErrSignature):
		return "The release isn't signed by " + appName
	case errors.Is(err, update.ErrDoesntRun):
		return "The new version doesn't run on that system, so the old one stays"
	case errors.Is(err, fs.ErrPermission):
		return "Can't write to " + filepath.Dir(exe) + ". Download it from the release page"
	}
	return errNoConnection
}
