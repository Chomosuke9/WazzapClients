package remote

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/chomosuke9/wazzapclients/internal/mock"
	"github.com/chomosuke9/wazzapclients/internal/model"
	"github.com/chomosuke9/wazzapclients/internal/remote/wire"
)

// TestEveryMethod checks that each method of model.Backend can be called
// from another computer, but for those that belong to the app here.
func TestEveryMethod(t *testing.T) {
	for i := range backendType.NumMethod() {
		name := backendType.Method(i).Name
		_, plain := methods[name]
		_, own := calls[name]
		if !plain && !own && name != "Start" && name != "Poll" && name != "Close" {
			t.Errorf("%s can't be called", name)
		}
	}
	for _, name := range append(anywhere, whenAsync...) {
		if _, ok := methods[name]; !ok {
			t.Errorf("there's no %s", name)
		}
	}
}

// frontControl is the app around one account, which notes whether it's in a
// window elsewhere.
type frontControl struct {
	*testHost
	front atomic.Bool
}

func (c *frontControl) Accounts() []wire.Account { return []wire.Account{{ID: "me@lid", Open: true}} }
func (c *frontControl) Account(string) (model.Backend, wire.Hello) {
	return c.b, wire.Hello{Conn: c.conn}
}
func (c *frontControl) Use(string, bool)            {}
func (c *frontControl) Front(_ string, on bool)     { c.front.Store(on) }
func (c *frontControl) Sent(string, *model.Message) {}
func (c *frontControl) Read(string, string)         {}
func (c *frontControl) Changed(string, string)      {}
func (c *frontControl) SetMode(string, int)         {}
func (c *frontControl) Logout(string)               {}
func (c *frontControl) Add() (string, error)        { return "", nil }
func (c *frontControl) Update(string) wire.Update   { return wire.Update{} }

// TestSilentClient checks that a client that sleeps, its connection open
// still, doesn't have the account show as online.
func TestSilentClient(t *testing.T) {
	was := silentMax
	silentMax = 300 * time.Millisecond
	defer func() { silentMax = was }()
	h := &testHost{b: mock.New(), conn: model.ConnEvent{State: model.StateOnline}}
	c := &frontControl{testHost: h}
	s := newServer(Options{Token: testToken, Do: h.do, Host: h, Control: c, Dir: t.TempDir()})
	defer close(s.stop)
	srv := httptest.NewServer(s.srv.Handler)
	defer srv.Close()
	ask := func(method, path string) *http.Response {
		r, _ := http.NewRequestWithContext(context.Background(), method, srv.URL+path, nil)
		r.Header.Set("Authorization", "Bearer "+testToken)
		r.Header.Set(wire.ClientHeader, "sleeper")
		res, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	res := ask("GET", "/v1/stream?account=")
	defer res.Body.Close()
	_ = h.do(func() { s.front("", s.ctl.hubs[""], "sleeper", true) })
	for range 10 {
		time.Sleep(60 * time.Millisecond)
		ask("GET", "/v1/here").Body.Close()
	}
	if !c.front.Load() {
		t.Fatal("it left the window though its client is there")
	}
	for range 100 {
		if time.Sleep(30 * time.Millisecond); !c.front.Load() {
			return
		}
	}
	t.Error("it's still in the window of a client that says nothing")
}
