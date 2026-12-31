package wa

import (
	"context"
	"errors"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/polymorfa/hypermeow"
)

// Linking with a phone number: instead of scanning the QR code, the phone
// takes an 8-character code (WhatsApp > Linked devices > Link a device >
// Link with phone number instead). WhatsApp wants the request on a client
// that is linking already, after its first QR code (pair, pairAttempt.wait).

// pairAttempt is a running pair: its client, and ready, closed once the
// first QR code came.
type pairAttempt struct {
	cli       *whatsmeow.Client
	ready     chan struct{}
	readyOnce sync.Once
}

// ErrLinked is PairPhone's error once this device is linked.
var ErrLinked = errors.New("this device is linked already")

var errNewerCode = errors.New("another code was asked for")

// noQRWait is how long a connection counts as ready without a QR code. A
// server may link by code alone and send none; WhatsApp's come within a
// second, and all they say here is that the connection is up.
var noQRWait = 3 * time.Second

// wait returns once at takes a request for a code: after its first QR
// code, or noQRWait of being connected without one.
func (at *pairAttempt) wait(ctx context.Context, connected func() bool) error {
	const tick = 250 * time.Millisecond
	t := time.NewTicker(tick)
	defer t.Stop()
	for up := time.Duration(0); up < noQRWait; {
		select {
		case <-ctx.Done():
			return codeError(ctx.Err())
		case <-at.ready:
			return nil
		case <-t.C:
		}
		if up += tick; !connected() {
			up = 0
		}
	}
	return nil
}

// codeError says in words why there's no code.
func codeError(err error) error {
	switch {
	case errors.Is(err, whatsmeow.ErrIQRateOverLimit):
		return errors.New("too many tries: wait a while, then try again")
	case errors.Is(err, whatsmeow.ErrIQBadRequest), errors.Is(err, whatsmeow.ErrPhoneNumberTooShort),
		errors.Is(err, whatsmeow.ErrPhoneNumberIsNotInternational):
		return errors.New("WhatsApp doesn't take that number: check it and its country code")
	case errors.Is(err, context.Canceled):
		return errNewerCode
	case errors.Is(err, context.DeadlineExceeded):
		return errors.New("WhatsApp didn't answer in time")
	}
	return err
}

// endAttempt forgets at once its pair loop ended, unless a newer one took
// over.
func (b *Backend) endAttempt(at *pairAttempt) {
	b.pairMu.Lock()
	if b.pairing == at {
		b.pairing = nil
	}
	b.pairMu.Unlock()
}

// pairWait is how long PairPhone waits for a pair to show its first code.
const pairWait = 30 * time.Second

// PairPhone asks WhatsApp for the code that links this device to the
// account of phone (international format, digits; "+62 812-..." is fine)
// and returns it, "ABCD-EFGH". The phone gets a notification to enter it.
// When the QR codes ran out it starts linking again first. It blocks on
// the network: call it from a goroutine of its own, not the UI's.
//
// A new call ends the one before: the client knows only the last code it
// got, so an older request answered later would make the newer code, on
// screen by then, worthless.
func (b *Backend) PairPhone(phone string) (string, error) {
	if b.client().Store.ID != nil {
		return "", ErrLinked
	}
	ctx, cancel := context.WithTimeout(b.ctx, pairWait)
	defer cancel()
	b.codeMu.Lock()
	if b.codeCancel != nil {
		b.codeCancel()
	}
	b.codeCancel = cancel
	b.codeMu.Unlock()
	b.codeOne.Lock()
	defer b.codeOne.Unlock()
	started := false
	for {
		b.pairMu.Lock()
		at := b.pairing
		b.pairMu.Unlock()
		if at == nil {
			// Not linking (the QR codes ran out): start, and wait for it.
			if b.client().Store.ID != nil {
				return "", ErrLinked
			}
			if !started {
				started = true
				go b.pair()
			}
			select {
			case <-ctx.Done():
				if errors.Is(ctx.Err(), context.Canceled) {
					return "", errNewerCode
				}
				return "", errors.New("linking didn't start in time")
			case <-time.After(200 * time.Millisecond):
			}
			continue
		}
		if err := at.wait(ctx, at.cli.IsConnected); err != nil {
			return "", err
		}
		code, err := at.cli.PairPhone(ctx, phone, true, whatsmeow.PairClientChrome, pairDisplayName())
		if err != nil {
			return "", codeError(err)
		}
		return code, nil
	}
}

// linkedName is what the phone's Linked devices list calls this device,
// on the computer named host: "WazzapClients (DESKTOP-1A2B)". The phone
// takes it as the device links, so one linked before keeps its old name.
func linkedName(host string) string {
	const app = "WazzapClients"
	host = strings.TrimSpace(host)
	// macOS adds .local. A real domain stays: it can be all that tells two
	// computers apart.
	for _, suffix := range []string{".local", ".localdomain"} {
		if n := len(host) - len(suffix); n >= 0 && strings.EqualFold(host[n:], suffix) {
			host = host[:n]
			break
		}
	}
	if host == "" || strings.EqualFold(host, "localhost") {
		return app
	}
	return app + " (" + host + ")"
}

// pairDisplayName is how the phone names this device while it links, in
// the form WhatsApp wants ("Browser (OS)").
func pairDisplayName() string {
	switch runtime.GOOS {
	case "windows":
		return "Chrome (Windows)"
	case "darwin":
		return "Chrome (Mac OS)"
	}
	return "Chrome (Linux)"
}
