package wa

import (
	"context"
	"os"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/polymorfa/hypermeow/proto/waCompanionReg"
	"github.com/polymorfa/hypermeow/store"
	"github.com/polymorfa/hypermeow/types"
	"google.golang.org/protobuf/proto"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

func TestLinkedName(t *testing.T) {
	for host, want := range map[string]string{
		"DESKTOP-1A2B":          "WazzapClients (DESKTOP-1A2B)",
		"Anas-Mac.local":        "WazzapClients (Anas-Mac)",
		"":                      "WazzapClients",
		"localhost":             "WazzapClients",
		"localhost.localdomain": "WazzapClients",
		"laptop.sales.example":  "WazzapClients (laptop.sales.example)",
		".local":                "WazzapClients",
	} {
		if got := linkedName(host); got != want {
			t.Errorf("linkedName(%q) = %q, want %q", host, got, want)
		}
	}
}

// Accounts linking at the same time each send their own name and history
// setting, and touch nothing they share (run with -race).
func TestLinkPropsPerAccount(t *testing.T) {
	host, _ := os.Hostname()
	shared := proto.Clone(store.DeviceProps)
	var wg sync.WaitGroup
	for i, days := range []string{"30", "90"} {
		b, err := Open(t.TempDir(), false)
		if err != nil {
			t.Fatal(err)
		}
		defer b.Close()
		if i == 0 {
			shared = proto.Clone(store.DeviceProps) // as Open leaves it
		}
		b.SetPref(model.PrefHistorySync, days)
		want := map[string]uint32{"30": 30, "90": 90}[days]
		wg.Go(func() {
			for range 50 {
				b.useDevice(b.container.NewDevice())
				cli := b.client()
				useLinkProps(cli, b.linkProps())
				var got waCompanionReg.DeviceProps
				if err := proto.Unmarshal(cli.GetClientPayload().DevicePairingData.DeviceProps, &got); err != nil {
					t.Error(err)
					return
				}
				if got.GetOs() != linkedName(host) || got.HistorySyncConfig.GetFullSyncDaysLimit() != want ||
					!got.GetRequireFullSync() || got.GetPlatformType() != waCompanionReg.DeviceProps_DESKTOP {
					t.Errorf("sent %v, want %d days", &got, want)
					return
				}
			}
			// Linked: the login payload, as it was.
			cli := b.client()
			jid := types.NewJID("628123456789", types.DefaultUserServer)
			cli.Store.ID = &jid
			if p := cli.GetClientPayload(); p.DevicePairingData != nil || p.GetUsername() != 628123456789 {
				t.Errorf("payload once linked: %v", p)
			}
			cli.Store.ID = nil
		})
	}
	wg.Wait()
	if !proto.Equal(shared, store.DeviceProps) {
		t.Error("linking changed the properties every account shares")
	}
}

// A code is asked for after the first QR code, or once the connection has
// been up a while without one: a server may link by code alone.
func TestPairReady(t *testing.T) {
	for _, c := range []struct {
		name     string
		up, qr   time.Duration // when it connects and shows a QR code; 0 never
		min, max time.Duration
		ok       bool
	}{
		{"QR code", 100 * time.Millisecond, time.Second, time.Second, time.Second, true},
		{"no QR code", 5 * time.Second, 0, 5*time.Second + noQRWait - time.Second, 6*time.Second + noQRWait, true},
		{"never connected", 0, 0, pairWait, pairWait, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				start := time.Now()
				at := &pairAttempt{ready: make(chan struct{})}
				if c.qr > 0 {
					time.AfterFunc(c.qr, func() { close(at.ready) })
				}
				ctx, cancel := context.WithTimeout(t.Context(), pairWait)
				defer cancel()
				err := at.wait(ctx, func() bool { return c.up > 0 && time.Since(start) >= c.up })
				if took := time.Since(start); (err == nil) != c.ok || took < c.min || took > c.max {
					t.Errorf("after %v: %v", took, err)
				}
			})
		})
	}
}
