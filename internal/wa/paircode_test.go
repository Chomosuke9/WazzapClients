package wa

import (
	"os"
	"sync"
	"testing"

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
