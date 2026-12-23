package ui

import (
	"net/url"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"

	"gioui.org/layout"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// openURL opens a web link in the default browser. Only http and https
// links are opened.
func openURL(link string) bool {
	p, err := url.Parse(link)
	if err != nil || (p.Scheme != "http" && p.Scheme != "https") || p.Host == "" {
		return false
	}
	return openTarget(p.String())
}

// lastOpen is the target openTarget opened last, and when.
var lastOpen struct {
	sync.Mutex
	target string
	at     time.Time
}

// openTarget hands a URL to the system, which opens it with its app.
func openTarget(target string) bool {
	// The same target again within a moment is a repeated click (the app
	// it opens in can take a while to show): open it once.
	lastOpen.Lock()
	again := target == lastOpen.target && time.Since(lastOpen.at) < 2*time.Second
	lastOpen.target, lastOpen.at = target, time.Now()
	lastOpen.Unlock()
	if again {
		return true
	}
	return startTarget(target)
}

// startTarget starts the system's opener for a URL. Tests replace it, so
// what they click opens nothing.
var startTarget = func(target string) bool {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", target)
	case "darwin":
		cmd = exec.Command("open", target)
	default:
		cmd = exec.Command("xdg-open", target)
	}
	if cmd.Start() != nil {
		return false
	}
	go cmd.Wait() // reap the process
	return true
}

// pressButton runs one of a message's buttons.
func (u *UI) pressButton(m *model.Message, i int) {
	// A double click on a button shouldn't answer twice.
	key := m.ID + ":" + itoa(i)
	if u.lastButton.key == key && u.now().Sub(u.lastButton.at) < time.Second {
		return
	}
	u.lastButton.key, u.lastButton.at = key, u.now()
	if u.flowPressed(m, i) {
		return // in the flow editor's chat, where nothing is sent
	}
	b := m.Buttons[i]
	switch b.Kind {
	case model.ButtonCall:
		// A computer has nothing to call with: the number is copied.
		u.pendingCopy = strings.TrimPrefix(b.Value, "tel:")
		u.toast("Number copied")
	case model.ButtonURL:
		if !openURL(b.Value) {
			u.toast("Couldn't open the link.")
		}
	case model.ButtonCopy:
		u.pendingCopy = b.Value
		u.toast("Code copied")
	case model.ButtonList:
		u.openListPick(m, i)
	case model.ButtonPhone:
		u.toast("This button only works in WhatsApp on your phone.")
	default:
		if r := u.backend.PressButton(m, i, ""); r != nil {
			u.upsertMessage(r)
			u.scrollMessages(layout.Position{})
		}
	}
}
