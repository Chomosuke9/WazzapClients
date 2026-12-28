package ui

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"log"
	"maps"
	"net"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/chomosuke9/wazzapclients/internal/daytime"
	"github.com/chomosuke9/wazzapclients/internal/model"
	"github.com/chomosuke9/wazzapclients/internal/remote"
)

// Smartwatch access: the host serves the open account's chats to the
// Wazzap watch app (internal/remote) while the app runs, with a window or
// in the tray, and all its accounts to WazzapClients on other computers
// (control.go), with the same address and token. It's an extra feature, off until it's turned on; its
// preferences are app preferences (appPrefs), so the watch goes on
// working when another account opens.
const (
	prefRemote      = "remote"       // "on" serves the watch app
	prefRemoteToken = "remote_token" // the token the watch asks with
	prefRemoteAll   = "remote_all"   // "on" listens on every network, not Tailscale alone
	prefRemotePort  = "remote_port"  // "" for remote.DefaultPort
)

// remoteConfig is what a running server was started with: a change
// restarts it.
type remoteConfig struct {
	port  int
	all   bool
	hosts string // the headless mode's, joined by commas
}

func remotePort(b model.Backend) int {
	if p, err := strconv.Atoi(b.Pref(prefRemotePort)); err == nil && p > 0 && p < 65536 {
		return p
	}
	return remote.DefaultPort
}

// newRemoteToken makes a token no one can guess.
func newRemoteToken() string {
	var b [24]byte
	_, _ = rand.Read(b[:])
	return base64.RawURLEncoding.EncodeToString(b[:])
}

// applyRemote starts, restarts or stops the server as the preferences
// say. It runs on the UI goroutine.
func (h *host) applyRemote() {
	b := h.b
	on := extraOn(b, prefRemote)
	tok := b.Pref(prefRemoteToken)
	cfg := remoteConfig{port: remotePort(b), all: extraOn(b, prefRemoteAll)}
	var hosts []string
	if hl := h.o.Headless; hl != nil {
		// Always on, where and with the token the command line says. The
		// token given is kept like one made here, so the Smartwatch page
		// shows it when the app next runs with a window.
		on, hosts = true, hl.Hosts
		cfg.hosts = strings.Join(hosts, ",")
		if hl.Port != 0 {
			cfg.port = hl.Port
		}
		if hl.Token != "" && hl.Token != tok {
			tok = hl.Token
			b.SetPref(prefRemoteToken, tok)
		}
	}
	if on && tok == "" {
		// Made once and kept (an app preference, which outlives logouts
		// and carries over to other accounts): only "New token" changes it.
		tok = newRemoteToken()
		b.SetPref(prefRemoteToken, tok)
	}
	if h.remote != nil && (!on || cfg != h.remoteCfg) {
		h.stopRemote()
	}
	if !on {
		return
	}
	if h.remote == nil {
		h.remote = remote.Start(remote.Options{
			Port: cfg.port, AllNetworks: cfg.all, Hosts: hosts, Token: tok, Version: h.o.Version,
			Do: h.remoteDo, Host: remoteHost{h},
			Control: remoteControl{h}, Dir: h.o.RemoteDir,
		})
		h.remoteCfg = cfg
	}
	h.remote.SetToken(tok)
}

func (h *host) stopRemote() {
	if h.remote != nil {
		h.remote.Close()
		h.remote = nil
		// Nobody uses the accounts any more; a computer that comes back to
		// the next server says so again.
		c := remoteControl{h}
		for dir := range maps.Clone(h.inFront) {
			c.Front(dir, false)
		}
		for dir := range maps.Clone(h.inUse) {
			c.Use(dir, false)
		}
	}
}

var errRemoteBusy = errors.New("the UI goroutine is busy")

// remoteDo runs f on the UI goroutine for a request of the watch, and
// waits for it.
func (h *host) remoteDo(f func()) error {
	t := time.NewTimer(10 * time.Second)
	defer t.Stop()
	done := make(chan bool, 1)
	run := func() {
		ok := false
		defer func() {
			if r := recover(); r != nil {
				// A request of the watch mustn't take the app down.
				log.Printf("remote request panicked: %v", r)
			}
			done <- ok
		}()
		f()
		ok = true
	}
	select {
	case h.remoteCalls <- run:
	case <-t.C:
		return errRemoteBusy
	}
	select {
	case ok := <-done:
		if !ok {
			return errRemoteBusy
		}
		return nil
	case <-t.C:
		return errRemoteBusy
	}
}

// remoteHost is the host as the server sees it.
type remoteHost struct{ h *host }

func (r remoteHost) Backend() model.Backend { return r.h.b }
func (r remoteHost) Conn() model.ConnEvent  { return r.h.conn }
func (r remoteHost) Read(id string)         { r.h.markRead(id) }

func (r remoteHost) Sent(m *model.Message) {
	if h := r.h; h.u != nil {
		h.u.upsertMessage(m)
		h.win.Invalidate()
	}
}

// remoteURLs are the addresses the watch can use, the Tailscale ones
// first, and whether only this computer can connect.
func remoteURLs(st remote.Status, port int) (urls []string, local bool) {
	p := strconv.Itoa(port)
	var all bool
	for _, a := range st.Addrs {
		host, _, err := net.SplitHostPort(a)
		switch {
		case err != nil:
		case host == "":
			all = true
		case host != "127.0.0.1":
			urls = append(urls, "http://"+net.JoinHostPort(host, p))
		}
	}
	if all {
		for _, ip := range remote.TailscaleIPs() {
			urls = append(urls, "http://"+net.JoinHostPort(ip.String(), p))
		}
		for _, ip := range remote.LocalIPs() {
			urls = append(urls, "http://"+net.JoinHostPort(ip.String(), p))
		}
	}
	if len(urls) == 0 && !all && len(st.Addrs) > 0 {
		return []string{"http://" + net.JoinHostPort("127.0.0.1", p)}, true
	}
	// The IPv6 ones only add noise while there's an IPv4 one.
	if v4 := slices.DeleteFunc(slices.Clone(urls), func(u string) bool { return strings.Contains(u, "[") }); len(v4) > 0 {
		urls = v4
	}
	return urls, false
}

// remoteSettings is the extra features' Smartwatch page.
func (u *UI) remoteSettings() []settingsSection {
	b := u.backend
	on := extraOn(b, prefRemote)
	sec := settingsSection{rows: []settingRow{{key: prefRemote, kind: setToggle, on: on,
		title: "Smartwatch access and remote control",
		sub:   "Let the Wazzap app on an Amazfit watch, or " + appName + " on another computer, use your accounts through this one, over Tailscale",
		run: func() {
			setExtra(b, prefRemote, !on)
			if u.host != nil {
				u.host.applyRemote()
			}
		}}}}
	if !on {
		sec.note = "They connect while " + appName + " runs, with its window open or in the tray."
		return []settingsSection{sec}
	}
	var st remote.Status
	if u.host != nil && u.host.remote != nil {
		st = u.host.remote.Status()
	}
	port := remotePort(b)
	urls, local := remoteURLs(st, port)
	addr := strings.Join(urls, ", ")
	switch {
	case len(st.Addrs) == 0 && st.Err != "":
		addr = "Couldn't start: " + st.Err
	case len(st.Addrs) == 0:
		addr = "Not running"
	case local:
		addr = "Tailscale isn't connected, so only this computer can connect: " + addr
	case len(urls) == 0:
		addr = "Every network, on port " + strconv.Itoa(port)
	}
	all := extraOn(b, prefRemoteAll)
	sec.rows = append(sec.rows,
		settingRow{key: "remote:code", title: "Connection code",
			sub: "For another computer: click to copy it, then paste it there under Switch account > Connect to another computer. Whoever has it can use your accounts",
			run: func() {
				if len(urls) == 0 || local {
					u.toast("There's no address another computer can reach yet")
					return
				}
				u.pendingCopy = connectCode(urls[0], b.Pref(prefRemoteToken))
				u.toast("Connection code copied")
			}},
		settingRow{key: "remote:addr", title: "Server address", sub: addr, run: func() {
			if len(urls) > 0 {
				u.pendingCopy = urls[0]
				u.toast("Address copied")
			}
		}},
		settingRow{key: "remote:token", title: "Token", sub: "For a watch: click to copy it, then paste it in the Wazzap settings of the Zepp app",
			run: func() {
				u.pendingCopy = b.Pref(prefRemoteToken)
				u.toast("Token copied")
			}},
		settingRow{key: "remote:newtoken", title: "New token", sub: "The watch and other computers stop connecting until they have the new one",
			run: func() {
				u.confirm("Make a new token?", "The watch stops connecting until you paste the new token in the Zepp app, and other computers until they have the new connection code.",
					dialogButton{label: "New token", primary: true, run: func() {
						b.SetPref(prefRemoteToken, newRemoteToken())
						if u.host != nil {
							u.host.applyRemote()
						}
						u.settings.stale = true
					}})
			}},
		settingRow{key: prefRemoteAll, kind: setToggle, on: all, title: "Every network",
			sub: "Also take connections from your local network, not only from Tailscale. Anyone on it who has the token can read and send your messages",
			run: func() {
				setExtra(b, prefRemoteAll, !all)
				if u.host != nil {
					u.host.applyRemote()
				}
			}},
	)
	switch seen := st.LastSeen; {
	case u.host != nil && len(u.host.inUse) > 0:
		sec.note = "Another computer uses an account of this one now."
	case seen.IsZero():
		sec.note = "Nothing has connected yet."
	case sameDay(seen, u.now()):
		sec.note = "Last connected at " + daytime.Format(seen) + "."
	default:
		sec.note = "Last connected on " + seen.Format("Jan 2") + " at " + daytime.Format(seen) + "."
	}
	return []settingsSection{sec}
}
