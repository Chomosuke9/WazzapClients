package ui

import (
	"errors"
	"strings"
	"testing"

	"gioui.org/io/key"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// pairBackend answers PairPhone as its test says.
type pairBackend struct {
	model.Backend
	asked   chan string
	answer  chan error
	retried int
	events  []model.Event
}

func (b *pairBackend) Poll() []model.Event {
	ev := b.events
	b.events = nil
	return ev
}

func (b *pairBackend) PairPhone(phone string) (string, error) {
	b.asked <- phone
	if err := <-b.answer; err != nil {
		return "", err
	}
	return "ABCD-" + phone[len(phone)-4:], nil
}

func (b *pairBackend) Retry() { b.retried++ }

func newLoginTest(t *testing.T) (*slashTest, *pairBackend) {
	st := newSlashTest(t, "rina")
	b := &pairBackend{Backend: st.u.backend, asked: make(chan string, 4), answer: make(chan error, 4)}
	st.u.backend = b
	st.u.conn = model.ConnEvent{State: model.StateQR, QR: "x"}
	st.frame()
	return st, b
}

// typeNumber asks for the code of a number from the keyboard.
func (st *slashTest) typeNumber(s string) {
	st.u.login.phone.number.SetText(s)
	st.focusTag(&st.u.login.phone.number)
	st.press(key.NameReturn)
}

func TestLoginNumber(t *testing.T) {
	for in, want := range map[string]string{
		"+62 812-3456-7890": "6281234567890",
		"0062 81234567890":  "6281234567890",
		"081234567890":      "",
		"+62":               "",
		"":                  "",
		"6281234567890123":  "",
	} {
		if got, wrong := loginNumber(in); got != want || (wrong == "") != (want != "") {
			t.Errorf("loginNumber(%q) = %q, %q; want %q", in, got, wrong, want)
		}
	}
}

func TestLoginPhone(t *testing.T) {
	st, b := newLoginTest(t)
	st.u.backend = hostBackend{Backend: b} // as a window has it
	if st.u.phonePairer() != b {
		t.Fatal("a window's backend can't link with a phone number")
	}
	st.u.backend = b
	s := &st.u.login.phone
	st.clickKey("login:byphone")
	for range 3 {
		st.frame()
	}
	if !s.on || !st.r.Source().Focused(&s.number) {
		t.Fatalf("shown %v: the number isn't focused", s.on)
	}

	st.typeNumber("0812 3456 7890")
	if !strings.Contains(s.err, "country code") || s.busy {
		t.Errorf("a number without its country code: %q, asking %v", s.err, s.busy)
	}

	b.answer <- errors.New("no network")
	st.typeNumber("+62 812 3456 7890")
	if got := <-b.asked; got != "6281234567890" {
		t.Errorf("asked for %q", got)
	}
	st.later("the error", func() bool { return strings.Contains(s.err, "no network") })
	b.answer <- nil
	st.clickKey("login:code")
	<-b.asked
	st.later("the code", func() bool { return s.code == "ABCD-7890" && s.err == "" })

	// It ran out: a new one for the same number.
	st.u.conn = model.ConnEvent{State: model.StateQRExpired}
	st.frame()
	b.answer <- nil
	st.clickKey("login:code")
	if got := <-b.asked; got != "6281234567890" {
		t.Errorf("asked again for %q", got)
	}
	st.later("another code", func() bool { return s.code != "" })

	// A new history choice starts linking over, so the code is gone.
	st.u.conn = model.ConnEvent{State: model.StateQR, QR: "x"}
	st.clickKey("login:full")
	if s.code != "" || b.retried != 1 {
		t.Errorf("code %q after linking started over %d times", s.code, b.retried)
	}

	st.press(key.NameEscape)
	if s.on {
		t.Error("Esc doesn't go back to the QR code")
	}
}

// The code that linked the account doesn't show again after a logout.
func TestLoginPhoneLinked(t *testing.T) {
	st, b := newLoginTest(t)
	s := &st.u.login.phone
	st.clickKey("login:byphone")
	b.answer <- nil
	st.typeNumber("+62 812 3456 7890")
	<-b.asked
	st.later("the code", func() bool { return s.code != "" })
	b.events = []model.Event{model.ConnEvent{State: model.StateStarting}}
	st.frame()
	if s.code == "" {
		t.Error("linking that starts for the code drops it")
	}
	b.events = []model.Event{model.ConnEvent{State: model.StateConnecting}}
	st.frame()
	b.events = []model.Event{model.ConnEvent{State: model.StateQR, QR: "y"}}
	st.frame()
	if s.on || s.code != "" || s.number.Len() > 0 {
		t.Errorf("after a logout: shown %v, code %q, number %q", s.on, s.code, s.number.Text())
	}
}

// A code that comes after its number was given up isn't shown.
func TestLoginPhoneLate(t *testing.T) {
	st, b := newLoginTest(t)
	s := &st.u.login.phone
	st.clickKey("login:byphone")
	st.typeNumber("+62 812 3456 7890")
	<-b.asked
	st.clickKey("login:byqr")
	st.clickKey("login:byphone")
	b.answer <- nil
	b.answer <- nil
	st.typeNumber("+62 812 3456 1111")
	<-b.asked
	st.later("the second code", func() bool { return s.code != "" })
	for range 5 {
		st.frame()
	}
	if s.code != "ABCD-1111" {
		t.Errorf("shows %q, the code of the number given up", s.code)
	}
}
