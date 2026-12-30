package ui

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/chomosuke9/wazzapclients/internal/accounts"
	"github.com/chomosuke9/wazzapclients/internal/remote/wire"
	"github.com/chomosuke9/wazzapclients/internal/update"
)

func helpRows(u *UI) map[string]settingRow {
	u.settings.stale = true
	m := map[string]settingRow{}
	for _, sec := range u.settingsRows() {
		for _, r := range sec.rows {
			m[r.key] = r
		}
	}
	return m
}

// farHelp is the Help page of a window with an account of another computer
// open.
func farHelp(t *testing.T) *UI {
	st := newSlashTest(t, "rina")
	h := &host{o: Options{Version: "v0.9.0", Relaunch: []string{}, Accounts: accounts.Load(t.TempDir())}, reqs: make(chan request, 16)}
	h.upd.h, h.upd.exe = h, "WazzapClients"
	l := h.o.Accounts
	dir, err := l.AddApart()
	if err != nil {
		t.Fatal(err)
	}
	l.Find(dir).Remote = &accounts.Remote{URL: "http://vps", Token: "t", Computer: "vps"}
	l.Active = dir
	st.u.host = h
	st.u.ShowPage("help")
	return st.u
}

// The Help page's update button updates the app on the computer the open
// account is on, and sees it through its restart.
func TestUpdateFar(t *testing.T) {
	was, every := updateFar, farUpdateEvery
	t.Cleanup(func() { updateFar, farUpdateEvery = was, every })
	farUpdateEvery = time.Millisecond
	there := wire.Update{Current: "v0.8.0", Able: true, Run: "1"}
	var did []string
	var err error
	type answer struct {
		st  wire.Update
		err error
	}
	asked, answered := make(chan string), make(chan answer)
	updateFar = func(ctx context.Context, r accounts.Remote, what string) (*wire.Update, error) {
		if r.URL != "http://vps" || r.Token != "t" {
			t.Errorf("asked %+v", r)
		}
		select {
		case asked <- what:
			a := <-answered
			return &a.st, a.err
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	u := farHelp(t)
	// answers gives n answers, one at a time.
	answers := func(n int) {
		t.Helper()
		for range n {
			select {
			case what := <-asked:
				if what != "" {
					did = append(did, what)
				}
				answered <- answer{there, err}
				(<-u.slash.done)()
			case <-time.After(5 * time.Second):
				t.Fatal("nothing asks")
			}
		}
	}
	helpRows(u)
	answers(1)
	m := helpRows(u)
	if m["version"].sub != "v0.8.0" || m["version"].title != "Version on vps" || m["own:version"].sub != "v0.9.0" {
		t.Fatalf("versions: %q %q, here %q", m["version"].title, m["version"].sub, m["own:version"].sub)
	}
	there.Step, there.Version, there.Size = "available", "v0.10.0", 20<<20
	m["update"].run()
	answers(1)
	r := helpRows(u)["update"]
	if r.title != "Update vps to v0.10.0" || !strings.Contains(r.sub, "there") {
		t.Fatalf("found one: %q, %q", r.title, r.sub)
	}
	there.Step, there.Done, there.Total = "downloading", 5<<20, 20<<20
	r.run()
	answers(3) // it goes on asking
	if r = helpRows(u)["update"]; r.title != "Downloading v0.10.0 on vps…" || r.run != nil || !strings.HasPrefix(r.sub, "25%") {
		t.Errorf("downloading: %q, %q", r.title, r.sub)
	}
	// It restarts between two questions.
	err = errors.New("nobody there")
	answers(3)
	if r = helpRows(u)["update"]; r.title != "Restarting vps…" {
		t.Errorf("restarting: %q, %q", r.title, r.sub)
	}
	err, there = nil, wire.Update{Current: "v0.10.0", Able: true, Run: "2"}
	answers(1)
	if m = helpRows(u); m["version"].sub != "v0.10.0" || m["update"].title != "Check for updates on vps" || u.toastMsg.text != "vps runs v0.10.0 now" {
		t.Errorf("updated: %q, %q, toast %q", m["version"].sub, m["update"].title, u.toastMsg.text)
	}
	if strings.Join(did, " ") != "check install" {
		t.Errorf("asked for %q", did)
	}
	if u.farUpd.busy {
		t.Error("it goes on asking at rest")
	}
	// It doesn't come back.
	max := farRestart
	farRestart = 0
	t.Cleanup(func() { farRestart = max })
	u.farUpd.st.Step = "restarting"
	err = errors.New("nobody there")
	u.doFarUpdate(*u.host.o.Accounts.Current().Remote, "", 0)
	answers(1)
	if r = helpRows(u)["update"]; !strings.Contains(r.sub, "since it restarted") || r.run == nil {
		t.Errorf("gone for good: %q, %q", r.title, r.sub)
	}
}

// A development build there says so, and has nothing to press.
func TestUpdateFarBuild(t *testing.T) {
	was := updateFar
	t.Cleanup(func() { updateFar = was })
	updateFar = func(context.Context, accounts.Remote, string) (*wire.Update, error) {
		return &wire.Update{Run: "1"}, nil
	}
	u := farHelp(t)
	helpRows(u)
	(<-u.slash.done)()
	m := helpRows(u)
	if m["version"].sub != "Development build" {
		t.Errorf("version %q", m["version"].sub)
	}
	if _, ok := m["update"]; ok {
		t.Error("it offers to update a development build")
	}
	// Nor is this computer's update out of reach once it's ready.
	u.host.upd.step, u.host.upd.rel = updReady, &update.Release{Version: "v0.10.0"}
	if r := helpRows(u)["own:update"]; r.title != "Restart this computer to update to v0.10.0" && r.run == nil {
		t.Errorf("here: %q", r.title)
	}
}

// What the server does when asked.
func TestUpdateHere(t *testing.T) {
	far := newFarHost(t)
	r := reach(far)
	ask := func(what string) *wire.Update {
		t.Helper()
		st, err := updateFar(t.Context(), r, what)
		if err != nil {
			t.Fatal(err)
		}
		return st
	}
	if st := ask("install"); st.Able || st.Current != "" || st.Run == "" || st.Step != "" {
		t.Errorf("a development build: %+v", st)
	}
	far.in(func() {
		h := far.h
		h.o.Version, h.o.Relaunch, h.o.Headless = "v0.9.0", []string{}, &Headless{}
		h.upd.h, h.upd.exe = h, "WazzapClients"
		h.upd.step, h.upd.rel = updDownloading, &update.Release{Version: "v0.10.0"}
	})
	if st := ask("install"); !st.Able || st.Step != "downloading" || st.Version != "v0.10.0" || st.Auto {
		t.Errorf("while it downloads: %+v", st)
	}
	if !ask("auto").Auto || ask("manual").Auto {
		t.Error("automatic updates can't be turned on and off")
	}
	if _, err := updateFar(t.Context(), r, "nonsense"); err == nil {
		t.Error("it does anything")
	}
	far.in(func() { far.h.o.Headless = nil }) // the test's host has no terminal to say goodbye on
}
