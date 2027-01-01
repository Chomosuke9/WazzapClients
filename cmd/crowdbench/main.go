// Command crowdbench measures what WazzapClients costs in a busy account: 20
// made-up people write to it in private and in a group of 128, on a private
// server that speaks WhatsApp's protocol (PrivWa, see privwa/), never on
// WhatsApp. It runs the real executable without a window (-headless) and
// reads its processor time and memory from /proc, so it needs Linux.
//
//	WA_API_PASSWORD=... go run ./cmd/crowdbench -server 127.0.0.1:17000 \
//	    -app main=./wazzap-main -app new=./wazzap-new
//
// Each round links a new account for each executable, in turns, and the
// report gives the medians. It exits with 1 when a message got lost.
package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"
)

type exe struct{ name, path string }

type apps []exe

func (a *apps) String() string { return "" }

func (a *apps) Set(s string) error {
	name, path, ok := strings.Cut(s, "=")
	if !ok {
		name, path = "app", s
	}
	*a = append(*a, exe{name, path})
	return nil
}

var (
	serverAddr = flag.String("server", "127.0.0.1:17000", "PrivWa's host and port; its panel's password is $WA_API_PASSWORD")
	people     = flag.Int("people", 128, "how many are in the group, the app's account included")
	talkers    = flag.Int("talkers", 20, "how many of them write")
	rounds     = flag.Int("rounds", 3, "how often each executable is measured")
	rate       = flag.Float64("rate", 20, "messages a second while the app is online")
	live       = flag.Int("live", 600, "how many messages are sent while it's online")
	missed     = flag.Int("missed", 2000, "how many it misses while it's closed")
	idle       = flag.Duration("idle", 15*time.Second, "how long it's measured with nothing to do")
	crowdDir   = flag.String("crowd", "", "keep the made-up accounts here, for the next run on the same server")
	jsonOut    = flag.String("json", "", "write every round's numbers to this file")
	mdOut      = flag.String("md", "", "append the report to this file (such as $GITHUB_STEP_SUMMARY)")
	executable apps
)

// result is one round of one executable.
type result struct {
	App   string `json:"app"`
	Round int    `json:"round"`

	LiveCPU  float64 `json:"live_cpu_ms"` // processor time a message, while online
	LiveP50  float64 `json:"live_p50_ms"` // from a private message's sending to its receipt, 300 ms of it PrivWa's
	LiveP95  float64 `json:"live_p95_ms"`
	LivePeak float64 `json:"live_peak_mb"`
	Online   float64 `json:"online_ms"`      // from starting to being online, with messages missed
	CatchUp  float64 `json:"catchup_ms"`     // from starting to having all of them
	CatchCPU float64 `json:"catchup_cpu_ms"` // processor time a missed message
	Peak     float64 `json:"catchup_peak_mb"`
	IdleMem  float64 `json:"idle_mb"`
	IdleCPU  float64 `json:"idle_cpu_percent"` // of one core
	Lost     int     `json:"lost"`
}

func main() {
	flag.Var(&executable, "app", "name=path of an executable to measure (repeat to compare)")
	flag.Parse()
	log.SetFlags(log.Ltime)
	if runtime.GOOS != "linux" {
		log.Fatal("crowdbench reads /proc: it needs Linux")
	}
	if len(executable) == 0 || *talkers < 1 || *people < *talkers+1 {
		log.Fatal("want at least one -app, and more -people than -talkers")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	lost, err := run(ctx)
	if err != nil {
		log.Fatal(err)
	}
	if lost > 0 {
		log.Fatalf("%d messages never arrived", lost)
	}
}

func run(ctx context.Context) (lost int, err error) {
	tmp, err := os.MkdirTemp("", "crowdbench")
	if err != nil {
		return 0, err
	}
	defer os.RemoveAll(tmp)
	srv, err := newServer(ctx, *serverAddr, os.Getenv("WA_API_PASSWORD"))
	if err != nil {
		return 0, err
	}
	began := time.Now()
	dir := cmp.Or(*crowdDir, tmp)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return 0, err
	}
	c, err := gather(ctx, srv, dir, *people-1, *talkers)
	if err != nil {
		return 0, fmt.Errorf("gathering the crowd: %w", err)
	}
	defer c.leave()
	log.Printf("%d people online after %s", len(c.people), time.Since(began).Round(time.Second))

	var all []result
	number := time.Now().Unix() % 1e7 // a number nobody has on a server used before
	for round := range *rounds {
		order := slices.Clone(executable)
		if round%2 == 1 {
			slices.Reverse(order) // whatever drifts over time hits both
		}
		for _, e := range order {
			number++
			r, err := measure(ctx, c, e, filepath.Join(tmp, fmt.Sprint(number)), fmt.Sprintf("62877%07d", number))
			if err != nil {
				return 0, fmt.Errorf("%s, round %d: %w", e.name, round+1, err)
			}
			r.Round = round + 1
			log.Printf("%s, round %d: %+v", e.name, round+1, *r)
			all = append(all, *r)
			lost += r.Lost
		}
	}
	if *jsonOut != "" {
		b, err := json.MarshalIndent(all, "", "\t")
		if err != nil {
			return 0, err
		}
		if err := os.WriteFile(*jsonOut, append(b, '\n'), 0o644); err != nil {
			return 0, err
		}
	}
	text := report(all)
	fmt.Print(text)
	if *mdOut != "" {
		f, err := os.OpenFile(*mdOut, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err != nil {
			return 0, err
		}
		_, err = f.WriteString(text)
		if err = errors.Join(err, f.Close()); err != nil {
			return 0, err
		}
	}
	return lost, nil
}

func measure(ctx context.Context, c *crowd, e exe, dir, phone string) (*result, error) {
	r := &result{App: e.name}
	a, err := newApp(e.path, dir, phone, c.srv, 18650)
	if err != nil {
		return nil, err
	}
	defer a.stop()
	if err := a.link(ctx, c.srv); err != nil {
		return nil, fmt.Errorf("linking: %w", err)
	}
	group, err := c.group(phone)
	if err != nil {
		return nil, fmt.Errorf("making the group: %w", err)
	}

	// The first messages set up encryption sessions, once per writer: they
	// aren't the steady state.
	ids, err := c.say(phone, group, 4**talkers, 0)
	if err != nil {
		return nil, err
	}
	if n, _, err := a.waitStored(ctx, ids, 20*time.Second); err != nil {
		return nil, err
	} else if n < len(ids) {
		r.Lost += len(ids) - n
	}
	time.Sleep(2 * time.Second)
	c.latencies()

	before, err := a.cpu()
	if err != nil {
		return nil, err
	}
	if ids, err = c.say(phone, group, *live, *rate); err != nil {
		return nil, err
	}
	n, _, err := a.waitStored(ctx, ids, 20*time.Second)
	if err != nil {
		return nil, err
	}
	r.Lost += len(ids) - n
	time.Sleep(time.Second)
	after, err := a.cpu()
	if err != nil {
		return nil, err
	}
	r.LiveCPU = ms(after-before) / float64(len(ids))
	took := c.latencies()
	slices.Sort(took)
	if len(took) == 0 {
		return nil, errors.New("no receipt came")
	}
	r.LiveP50, r.LiveP95 = ms(took[len(took)/2]), ms(took[len(took)*95/100])
	if r.LivePeak, err = a.memory("VmHWM"); err != nil {
		return nil, err
	}

	a.stop()
	if ids, err = c.say(phone, group, *missed, 0); err != nil {
		return nil, err
	}
	time.Sleep(2 * time.Second) // the server writes its queues down
	if err := a.start(); err != nil {
		return nil, err
	}
	up := make(chan time.Duration, 1)
	go func() {
		defer close(up)
		if _, err := a.line(ctx, onlineLine, time.Minute); err == nil {
			up <- time.Since(a.started)
		}
	}()
	n, at, err := a.waitStored(ctx, ids, 20*time.Second)
	if err != nil {
		return nil, err
	}
	r.Lost += len(ids) - n
	r.CatchUp = ms(at.Sub(a.started))
	on, ok := <-up
	if !ok {
		return nil, fmt.Errorf("it didn't get online; it said:\n%s", a.said())
	}
	r.Online = ms(on)
	used, err := a.cpu()
	if err != nil {
		return nil, err
	}
	r.CatchCPU = ms(used) / float64(len(ids))
	if r.Peak, err = a.memory("VmHWM"); err != nil {
		return nil, err
	}

	select { // memtrim gives memory back after 10 s without work
	case <-time.After(15 * time.Second):
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if before, err = a.cpu(); err != nil {
		return nil, err
	}
	time.Sleep(*idle)
	if after, err = a.cpu(); err != nil {
		return nil, err
	}
	r.IdleCPU = 100 * float64(after-before) / float64(*idle)
	r.IdleMem, err = a.memory("RssAnon")
	return r, err
}

func ms(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }

// rows are what the report shows: a name, a unit and where it is.
var rows = []struct {
	name, format string
	get          func(*result) float64
}{
	{"Online: CPU a message", "%.2f ms", func(r *result) float64 { return r.LiveCPU }},
	{"Online: sent to delivered, median (PrivWa holds each 300 ms)", "%.1f ms", func(r *result) float64 { return r.LiveP50 }},
	{"Online: sent to delivered, 95th percentile", "%.1f ms", func(r *result) float64 { return r.LiveP95 }},
	{"Online: peak memory", "%.0f MB", func(r *result) float64 { return r.LivePeak }},
	{"Start: online after", "%.0f ms", func(r *result) float64 { return r.Online }},
	{"Start: caught up after", "%.0f ms", func(r *result) float64 { return r.CatchUp }},
	{"Start: CPU a missed message, starting included", "%.2f ms", func(r *result) float64 { return r.CatchCPU }},
	{"Start: peak memory", "%.0f MB", func(r *result) float64 { return r.Peak }},
	{"Idle: memory", "%.0f MB", func(r *result) float64 { return r.IdleMem }},
	{"Idle: CPU, of one core", "%.2f %%", func(r *result) float64 { return r.IdleCPU }},
	{"Messages lost", "%.0f", func(r *result) float64 { return float64(r.Lost) }},
}

// report is a Markdown table of medians; with two executables it compares
// the second with the first.
func report(all []result) string {
	var b strings.Builder
	fmt.Fprintf(&b, "## Busy account\n\n%d people writing in private and in a group of %d: %d messages at %g a second, then %d missed while closed. "+
		"Medians of %d rounds, with the lowest and highest.\n\n", *talkers, *people, *live, *rate, *missed, *rounds)
	b.WriteString("| |")
	for _, e := range executable {
		fmt.Fprintf(&b, " %s |", e.name)
	}
	compare := len(executable) == 2
	if compare {
		b.WriteString(" Change |")
	}
	b.WriteString("\n|---|" + strings.Repeat("---:|", len(executable)))
	if compare {
		b.WriteString("---:|")
	}
	b.WriteByte('\n')
	for _, row := range rows {
		fmt.Fprintf(&b, "| %s |", row.name)
		var med []float64
		for _, e := range executable {
			var v []float64
			for i := range all {
				if all[i].App == e.name {
					v = append(v, row.get(&all[i]))
				}
			}
			slices.Sort(v)
			m := v[len(v)/2]
			if len(v)%2 == 0 {
				m = (v[len(v)/2-1] + m) / 2
			}
			med = append(med, m)
			fmt.Fprintf(&b, " "+row.format, m)
			if len(v) > 1 && v[0] != v[len(v)-1] {
				fmt.Fprintf(&b, " ("+row.format+" – "+row.format+")", v[0], v[len(v)-1])
			}
			b.WriteString(" |")
		}
		if compare {
			if med[0] != 0 {
				fmt.Fprintf(&b, " %+.0f %% |", 100*(med[1]-med[0])/med[0])
			} else {
				b.WriteString(" |")
			}
		}
		b.WriteByte('\n')
	}
	return b.String()
}
