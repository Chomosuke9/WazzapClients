package main

import (
	"bufio"
	"bytes"
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/chomosuke9/wazzapclients/internal/model"
	"github.com/chomosuke9/wazzapclients/internal/remote/wire"
)

// token is the app's own, for its linking page.
const token = "crowdbench"

// app is WazzapClients without a window, as anyone would start it, with an
// account on the test's server.
type app struct {
	exe, dir, phone string
	port            int
	window          bool // start with its window
	cmd             *exec.Cmd
	started         time.Time
	done            chan struct{} // closed once it quit

	mu    sync.Mutex
	lines []string
	news  chan struct{} // a line came
}

func newApp(exe, dir, phone string, srv *server, port int) (*app, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	// The app's own way to another server than WhatsApp (internal/wa/server.go).
	conf, err := json.Marshal(map[string]string{"url": "ws://" + srv.addr + "/ws/chat", "ca": hex.EncodeToString(srv.ca[:]), "cert": "server.pem"})
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(dir, "server.pem"), srv.cert, 0o600); err != nil {
		return nil, err
	}
	return &app{exe: exe, dir: dir, phone: phone, port: port}, os.WriteFile(filepath.Join(dir, "server.json"), conf, 0o600)
}

// offline are the environment's settings that leave the app no way to
// WhatsApp, or to anywhere else: a proxy where nobody listens. What goes to
// server.json's server takes no proxy (internal/wa/server.go), so an app that
// doesn't read that file reaches nothing.
var offline = []string{"HTTP_PROXY=http://127.0.0.1:1", "HTTPS_PROXY=http://127.0.0.1:1", "NO_PROXY=", "no_proxy="}

// check makes sure the executable goes where server.json says, before it's
// given a number to link: v0.69.0 and older don't read the file, and would
// ask WhatsApp for a pairing code. One that reads it refuses a broken one.
func (e exe) check(ctx context.Context, dir string, port int) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "server.json"), []byte("{"), 0o600); err != nil {
		return err
	}
	a := &app{exe: e.path, dir: dir, port: port}
	if err := a.start(); err != nil {
		return err
	}
	defer a.stop()
	select {
	case <-a.done:
		if !strings.Contains(a.said(), "server.json") {
			return fmt.Errorf("it quit, but not over its server.json; it said:\n%s", a.said())
		}
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(10 * time.Second):
		return errors.New("it doesn't read server.json (v0.69.0 and older don't), so it would link on WhatsApp")
	}
}

func (a *app) start() error {
	args := []string{"-data", a.dir}
	if !a.window {
		args = append(args, "-headless", "-host", "localhost", "-port", strconv.Itoa(a.port), "-token", token)
	}
	a.cmd = exec.Command(a.exe, args...)
	// On $DISPLAY, where xdotool works, and without the desktop's tray and
	// notifications.
	a.cmd.Env = append(os.Environ(), "WAYLAND_DISPLAY=", "EGL_PLATFORM=x11", "DBUS_SESSION_BUS_ADDRESS=unix:path=/nonexistent")
	a.cmd.Env = append(a.cmd.Env, offline...)
	if a.window {
		// Mesa writes down how long each frame took, whatever the app's version.
		if err := os.MkdirAll(a.frameDir(), 0o700); err != nil {
			return err
		}
		a.cmd.Env = append(a.cmd.Env, "GALLIUM_HUD=frametime", "GALLIUM_HUD_VISIBLE=false", "GALLIUM_HUD_DUMP_DIR="+a.frameDir())
	}
	out, err := a.cmd.StdoutPipe()
	if err != nil {
		return err
	}
	a.cmd.Stderr = a.cmd.Stdout
	a.mu.Lock()
	a.lines, a.news = nil, make(chan struct{}, 1)
	a.mu.Unlock()
	a.done = make(chan struct{})
	a.started = time.Now()
	if err := a.cmd.Start(); err != nil {
		return err
	}
	go func() {
		defer close(a.done)
		for s := bufio.NewScanner(out); s.Scan(); {
			a.mu.Lock()
			a.lines = append(a.lines, s.Text())
			a.mu.Unlock()
			select {
			case a.news <- struct{}{}:
			default:
			}
		}
		a.cmd.Wait()
	}()
	return nil
}

// stop quits it as Ctrl+C does.
func (a *app) stop() {
	if a.cmd == nil || a.cmd.Process == nil {
		return
	}
	a.cmd.Process.Signal(syscall.SIGTERM)
	select {
	case <-a.done:
	case <-time.After(20 * time.Second):
		a.cmd.Process.Kill()
		<-a.done
	}
	a.cmd = nil
}

// line waits for the app to print something that matches.
func (a *app) line(ctx context.Context, want *regexp.Regexp, within time.Duration) ([]string, error) {
	late := time.After(within)
	for n := 0; ; {
		a.mu.Lock()
		fresh := a.lines[n:]
		n = len(a.lines)
		a.mu.Unlock()
		for _, l := range fresh {
			if m := want.FindStringSubmatch(l); m != nil {
				return m, nil
			}
		}
		select {
		case <-a.news:
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-a.done:
			return nil, fmt.Errorf("the app quit; it said:\n%s", a.said())
		case <-late:
			return nil, fmt.Errorf("the app didn't say %q in %s; it said:\n%s", want, within, a.said())
		}
	}
}

func (a *app) said() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return strings.Join(a.lines, "\n")
}

var (
	addressLine = regexp.MustCompile(`^\s*Linking page:`)
	onlineLine  = regexp.MustCompile(`^Online as`)
)

// link starts it and links its account; it stays running. The code comes
// from the linking page's API: -phone asks for one after the first QR code,
// and PrivWa sends none.
func (a *app) link(ctx context.Context, srv *server) error {
	if err := a.start(); err != nil {
		return err
	}
	if _, err := a.line(ctx, addressLine, 30*time.Second); err != nil {
		return err
	}
	code, err := a.pairingCode(ctx)
	if err != nil {
		return err
	}
	if err := srv.approve(ctx, a.phone, code); err != nil {
		return err
	}
	if _, err = a.line(ctx, onlineLine, 15*time.Second); err == nil || ctx.Err() != nil {
		return err
	}
	// Linked, the server says to connect again and closes the connection.
	// hypermeow loses that word about every other time the two come
	// together (NoiseSocket.consumeFrames picks either), and then waits for
	// good. Linking isn't what's measured: start it again, as people would.
	log.Printf("%s didn't connect again after linking: starting it again", a.exe)
	a.stop()
	if err := a.start(); err != nil {
		return err
	}
	_, err = a.line(ctx, onlineLine, 30*time.Second)
	return err
}

func (a *app) pairingCode(ctx context.Context) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	data, err := a.request(ctx, "POST", "/v1/login/code", []byte(`{"phone":"`+a.phone+`"}`))
	if err != nil {
		return "", fmt.Errorf("no pairing code: %w", err)
	}
	var r struct {
		Code string `json:"code"`
	}
	err = json.Unmarshal(data, &r)
	return r.Code, err
}

// request asks the app's own server, Smartwatch access.
func (a *app) request(ctx context.Context, method, path string, body []byte) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, fmt.Sprintf("http://127.0.0.1:%d%s", a.port, path), bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err == nil && resp.StatusCode != http.StatusOK {
		err = fmt.Errorf("%s %s: HTTP %s %s", method, path, resp.Status, data)
	}
	return data, err
}

// call calls a method of the account's backend, as the app on another
// computer does (internal/remote).
func (a *app) call(ctx context.Context, method string, args []any, out ...any) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	body, err := wire.Args(args...)
	if err != nil {
		return err
	}
	data, err := a.request(ctx, "POST", "/v1/rpc/"+method, body)
	if err != nil {
		return err
	}
	return wire.Results(data, out...)
}

// online waits until the app with its window is connected.
func (a *app) online(ctx context.Context, within time.Duration) error {
	for late := time.Now().Add(within); ; {
		var st struct {
			State string `json:"state"`
		}
		data, err := a.request(ctx, "GET", "/v1/ping", nil)
		if err == nil {
			err = json.Unmarshal(data, &st)
		}
		if st.State == "online" {
			return nil
		}
		if time.Now().After(late) {
			return fmt.Errorf("it isn't online (%q, %v); it said:\n%s", st.State, err, a.said())
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-a.done:
			return fmt.Errorf("the app quit; it said:\n%s", a.said())
		case <-time.After(20 * time.Millisecond):
		}
	}
}

// stored gives the kind of each message the app's database has.
func (a *app) stored() (map[string]model.Kind, error) {
	db, err := sql.Open("sqlite", "file:"+filepath.Join(a.dir, "wazzap.db")+"?mode=ro&_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, err
	}
	defer db.Close()
	rows, err := db.Query(`SELECT id, kind FROM wz_messages WHERE from_me = 0`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	have := map[string]model.Kind{}
	for rows.Next() {
		var id string
		var kind model.Kind
		if err := rows.Scan(&id, &kind); err != nil {
			return nil, err
		}
		have[id] = kind
	}
	return have, rows.Err()
}

// missing are those of ids the app doesn't have, or can't read.
func (a *app) missing(ids []string) ([]string, map[string]model.Kind, error) {
	have, err := a.stored()
	if err != nil {
		return nil, nil, err
	}
	var gone []string
	for _, id := range ids {
		if k, ok := have[id]; !ok || k == model.KindWaiting || k == model.KindSystem {
			gone = append(gone, id)
		}
	}
	return gone, have, nil
}

// lost counts those of ids the app doesn't have, after waiting for them,
// and says what they were and what the app's log has about them.
func (a *app) lost(c *crowd, ids []string) (int, error) {
	gone, have, err := a.missing(ids)
	if err != nil || len(gone) == 0 {
		return 0, err
	}
	text, _ := os.ReadFile(filepath.Join(a.dir, "wazzap.log"))
	for _, id := range gone {
		what, _ := c.about.Load(id)
		state := "not there"
		if k, ok := have[id]; ok {
			state = fmt.Sprintf("there as kind %d", k)
		}
		log.Printf("lost %s (%s): %v", id, state, what)
		for l := range strings.Lines(string(text)) {
			if strings.Contains(l, id) {
				log.Printf("\tthe app's log: %.300s", strings.TrimSpace(l))
			}
		}
	}
	return len(gone), nil
}

// waitStored returns when the app has all of ids, or how many it has once
// none has come for quiet.
func (a *app) waitStored(ctx context.Context, ids []string, quiet time.Duration) (int, time.Time, error) {
	last, since := -1, time.Now()
	for {
		gone, _, err := a.missing(ids)
		if err != nil {
			return 0, time.Time{}, err
		}
		n := len(ids) - len(gone)
		if n != last {
			last, since = n, time.Now()
		}
		if n == len(ids) || time.Since(since) > quiet {
			return n, since, nil
		}
		select {
		case <-ctx.Done():
			return n, since, ctx.Err()
		case <-a.done:
			return n, since, fmt.Errorf("the app quit; it said:\n%s", a.said())
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// cpu is the processor time the app has used.
func (a *app) cpu() (time.Duration, error) {
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", a.cmd.Process.Pid))
	if err != nil {
		return 0, err
	}
	// The name, in parentheses, may have spaces; utime and stime are the
	// 12th and 13th fields after it, in hundredths of a second.
	f := strings.Fields(string(b[strings.LastIndexByte(string(b), ')')+1:]))
	if len(f) < 13 {
		return 0, fmt.Errorf("/proc's stat: %q", b)
	}
	user, err1 := strconv.Atoi(f[11])
	sys, err2 := strconv.Atoi(f[12])
	if err1 != nil || err2 != nil {
		return 0, fmt.Errorf("/proc's stat: %q", b)
	}
	return time.Duration(user+sys) * 10 * time.Millisecond, nil
}

// memory adds up lines of one of the app's files in /proc, in MB.
func (a *app) memory(file string, keys ...string) (float64, error) {
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/%s", a.cmd.Process.Pid, file))
	if err != nil {
		return 0, err
	}
	var mb float64
	for _, key := range keys {
		found := false
		for l := range strings.Lines(string(b)) {
			if v, ok := strings.CutPrefix(l, key+":"); ok {
				kb, err := strconv.ParseFloat(strings.Fields(v)[0], 64)
				if err != nil {
					return 0, fmt.Errorf("/proc's %s: %q", file, l)
				}
				mb, found = mb+kb/1024, true
				break
			}
		}
		if !found {
			return 0, fmt.Errorf("no %s in /proc's %s", key, file)
		}
	}
	return mb, nil
}

// pss is the app's memory as the website counts it: its own and its part of
// what it shares, swapped out or not.
func (a *app) pss() (float64, error) { return a.memory("smaps_rollup", "Pss", "SwapPss") }

func (a *app) frameDir() string { return filepath.Join(a.dir, "frames") }

// frames are how long each frame of the window took so far, from the end of
// the one before, in ms.
func (a *app) frames() ([]float64, error) {
	files, err := filepath.Glob(filepath.Join(a.frameDir(), "frametime*"))
	if err != nil {
		return nil, err
	}
	if len(files) != 1 {
		return nil, fmt.Errorf("%d logs of the window's frames, not 1: Mesa's drivers write it (GALLIUM_HUD)", len(files))
	}
	b, err := os.ReadFile(files[0])
	if err != nil {
		return nil, err
	}
	// Up to the last line's end: it may be writing the next one.
	lines := strings.Fields(string(b[:bytes.LastIndexByte(b, '\n')+1]))
	took := make([]float64, len(lines))
	for i, l := range lines {
		if took[i], err = strconv.ParseFloat(l, 64); err != nil {
			return nil, fmt.Errorf("the log of the window's frames: %w", err)
		}
	}
	return took, nil
}

// drawing is what the window's frames cost over a while. The processor draws
// them without a pause, so a slower frame makes fewer of them, and not more
// work in all: only the cost of one tells.
type drawing struct {
	a   *app
	cpu time.Duration
	n   int
}

func (a *app) drawing() (drawing, error) {
	cpu, err := a.cpu()
	if err != nil {
		return drawing{}, err
	}
	took, err := a.frames()
	return drawing{a, cpu, len(took)}, err
}

// end gives the processor time a frame took since d began, and how long it
// was at the median, both in ms.
func (d drawing) end() (cpu, took float64, err error) {
	now, err := d.a.drawing()
	if err != nil {
		return 0, 0, err
	}
	all, err := d.a.frames()
	if err != nil {
		return 0, 0, err
	}
	n := now.n - d.n
	if n < 20 {
		return 0, 0, fmt.Errorf("the window drew %d frames: too few to measure one", n)
	}
	return ms(now.cpu-d.cpu) / float64(n), median(all[d.n:now.n]), nil
}
