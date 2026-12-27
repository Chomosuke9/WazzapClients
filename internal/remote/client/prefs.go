package client

import (
	"encoding/json"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/chomosuke9/wazzapclients/internal/remote/wire"
)

// prefs are the account's preferences on this computer, kept in a file.
// The window reads some of them every frame.
type prefs struct {
	mu      sync.Mutex
	path    string
	m       map[string]string
	changed bool
	due     chan struct{}
}

func (p *prefs) open(path string) {
	p.path, p.m, p.due = path, map[string]string{}, make(chan struct{}, 1)
	if data, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(data, &p.m)
	}
	if p.m == nil {
		p.m = map[string]string{}
	}
}

func (p *prefs) get(k string) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.m[k]
}

func (p *prefs) set(k, v string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.m[k] == v {
		return
	}
	if v == "" {
		delete(p.m, k)
	} else {
		p.m[k] = v
	}
	p.changed = true
	select {
	case p.due <- struct{}{}:
	default:
	}
}

func (p *prefs) save() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.changed {
		return
	}
	data, err := json.Marshal(p.m)
	if err == nil && writeFile(p.path, data) == nil {
		p.changed = false
	}
}

// writeFile replaces a file, whole or not at all.
func writeFile(path string, data []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Pref implements model.Backend.
func (b *Backend) Pref(key string) string { return b.prefs.get(key) }

// SetPref implements model.Backend.
func (b *Backend) SetPref(key, value string) {
	if b.prefs.get(key) == value {
		return
	}
	b.prefs.set(key, value)
	if slices.Contains(wire.SharedPrefs, key) {
		b.do("SetPref", key, value)
	}
}

// saveEvery is how soon changed preferences are written: one change often
// comes with others.
const saveEvery = 500 * time.Millisecond

func (p *prefs) run(done <-chan struct{}) {
	for {
		select {
		case <-p.due:
		case <-done:
			return
		}
		select {
		case <-time.After(saveEvery):
		case <-done:
			return
		}
		p.save()
	}
}
