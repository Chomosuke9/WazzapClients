// Command crowdbench measures what WazzapClients costs in a busy account: 20
// made-up people write to it in private and in a group of 128, with words,
// photos, stickers and interactive messages, while flows look at each one.
// They do so on a private server that speaks WhatsApp's protocol (PrivWa,
// see privwa/), never on WhatsApp. It runs the real executable and reads
// its processor time and memory from /proc, so it needs Linux.
//
//	WA_API_PASSWORD=... go run ./cmd/crowdbench -server 127.0.0.1:17000 \
//	    -app main=./wazzap-main -app new=./wazzap-new
//
// By itself the app runs in the background (-headless). With -window it
// shows its window on $DISPLAY, an X server of its own such as Xvfb's,
// where xdotool opens the group and scrolls it: photos and stickers are
// downloaded and drawn only then. Without a GPU there the drawing counts as
// processor time, so its numbers only compare two executables, by what a
// frame costs (see drawing).
//
// Each round links a new account for each executable, in turns, and the
// report gives the medians. The last -app is the one being tested: it exits
// with 1 when that one lost a message or its flows didn't answer. Those
// before it are there to compare with, and what goes wrong with them is only
// told.
package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"math"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/polymorfa/hypermeow/types"
)

type exe struct{ name, path string }

type apps []exe

func (a *apps) String() string { return "" }

func (a *apps) Set(s string) error {
	name, path, ok := strings.Cut(s, "=")
	if !ok {
		name, path = "app", s
	}
	for _, e := range *a {
		if e.name == name {
			return fmt.Errorf("two are called %q: name them, as in -app old=./wazzap", name)
		}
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
	liveCount  = flag.Int("live", 600, "how many messages are sent while it's online")
	missed     = flag.Int("missed", 2000, "how many it misses while it's closed")
	asks       = flag.Int("asks", 5, "how often each flow is used")
	windowed   = flag.Bool("window", false, "measure the app with its window, on $DISPLAY")
	shots      = flag.String("shots", "", "with -window: keep screenshots in this folder (needs ImageMagick's import)")
	emojiFont  = flag.String("emojifont", "internal/ui/testdata/NotoColorEmoji.ttf", "with -window: the emoji font, or the app downloads it")
	idle       = flag.Duration("idle", 15*time.Second, "how long it's measured with nothing to do")
	crowdDir   = flag.String("crowd", "", "keep the made-up accounts here, for the next run on the same server")
	jsonOut    = flag.String("json", "", "write every round's numbers to this file")
	mdOut      = flag.String("md", "", "append the report to this file (such as $GITHUB_STEP_SUMMARY)")
	executable apps
)

// result is one round of one executable.
type result struct {
	App    string             `json:"app"`
	Round  int                `json:"round"`
	Lost   int                `json:"lost"`   // messages that never arrived
	Silent int                `json:"silent"` // flows that never answered
	Values map[string]float64 `json:"values"` // by the keys of rows
	Memory []stretch          `json:"memory"`
}

// stretch is the app's memory during a part of a round, in MB, a sample
// every sampled.
type stretch struct {
	Of string    `json:"of"`
	MB []float64 `json:"mb"`
}

// sampled is how often the app's memory is looked at. Adding up its pages
// takes the kernel a millisecond or two.
const sampled = 250 * time.Millisecond

// during watches the app's memory while f runs, in which it mustn't be
// started or stopped.
func (r *result) during(a *app, of string, f func() error) error {
	s := stretch{Of: of}
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		for t := time.NewTicker(sampled); ; {
			mb, err := a.pss()
			if err != nil {
				return // it quit, which f will say
			}
			s.MB = append(s.MB, math.Round(mb*10)/10)
			select {
			case <-t.C:
			case <-stop:
				t.Stop()
				return
			}
		}
	}()
	err := f()
	close(stop)
	<-done
	if len(s.MB) > 0 {
		r.Memory = append(r.Memory, s)
		r.Values["high"] = max(r.Values["high"], slices.Max(s.MB))
	}
	return err
}

func (r *result) set(key string, v float64) { r.Values[key] = v }

// lose notes which of ids never arrived.
func (r *result) lose(c *crowd, a *app, ids []string) error {
	n, err := a.lost(c, ids)
	r.Lost += n
	return err
}

// peak notes the most memory the app has had since it started, as the
// kernel keeps it: resident memory, which counts shared pages whole.
func (r *result) peak(a *app) error {
	mb, err := a.memory("status", "VmHWM")
	r.set("peak", mb)
	return err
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
	if err := run(ctx); err != nil {
		log.Fatal(err)
	}
}

// warn says what the run's page on GitHub should show too.
func warn(title, text string) {
	if os.Getenv("GITHUB_ACTIONS") != "" {
		fmt.Printf("::warning title=%s::%s\n", title, strings.ReplaceAll(text, "\n", "%0A"))
		return
	}
	log.Printf("%s: %s", title, text)
}

// appPort is where the app's own server listens.
const appPort = 18650

func run(ctx context.Context) error {
	tmp, err := os.MkdirTemp("", "crowdbench")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	for i, e := range executable {
		if err := e.check(ctx, filepath.Join(tmp, fmt.Sprint("check", i)), appPort); err != nil {
			return fmt.Errorf("%s isn't measured: %w", e.name, err)
		}
	}
	srv, err := newServer(ctx, *serverAddr, os.Getenv("WA_API_PASSWORD"))
	if err != nil {
		return err
	}
	began := time.Now()
	dir := cmp.Or(*crowdDir, tmp)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	c, err := gather(ctx, srv, dir, *people-1, *talkers)
	if err != nil {
		return fmt.Errorf("gathering the crowd: %w", err)
	}
	defer c.leave()
	log.Printf("%d people online after %s", len(c.people), time.Since(began).Round(time.Second))

	var all []result
	tested := executable[len(executable)-1]
	number := time.Now().Unix() % 1e7 // a number nobody has on a server used before
	for round := range *rounds {
		order := slices.Clone(executable)
		if round%2 == 1 {
			slices.Reverse(order) // whatever drifts over time hits both
		}
		for _, e := range order {
			if !slices.Contains(executable, e) {
				continue // it failed in an earlier round
			}
			number++
			c.begin(round + 1)
			r := &result{App: e.name, Round: round + 1, Values: map[string]float64{}}
			a, err := newApp(e.path, filepath.Join(tmp, fmt.Sprint(number)), fmt.Sprintf("62877%07d", number), srv, appPort)
			if err != nil {
				return err
			}
			if *windowed {
				err = measureWindow(ctx, c, a, r)
			} else {
				err = measure(ctx, c, a, r)
			}
			a.stop()
			if err != nil {
				err = fmt.Errorf("%s, round %d: %w", e.name, round+1, err)
				if e == tested || ctx.Err() != nil {
					return err
				}
				// A bug of an older version's mustn't keep the new one from
				// being measured.
				warn("Nothing to compare with", err.Error())
				executable = slices.DeleteFunc(executable, func(x exe) bool { return x == e })
				all = slices.DeleteFunc(all, func(r result) bool { return r.App == e.name })
				continue
			}
			log.Printf("%s, round %d: lost %d, silent %d, %v", e.name, round+1, r.Lost, r.Silent, r.Values)
			all = append(all, *r)
		}
	}
	if *jsonOut != "" {
		b, err := json.MarshalIndent(summary(all), "", "\t")
		if err != nil {
			return err
		}
		if err := os.WriteFile(*jsonOut, append(b, '\n'), 0o644); err != nil {
			return err
		}
	}
	text := report(all)
	fmt.Print(text)
	for _, w := range heavier(all) {
		warn("Heavier", w)
	}
	if *mdOut != "" {
		f, err := os.OpenFile(*mdOut, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err != nil {
			return err
		}
		_, err = f.WriteString(text)
		if err = errors.Join(err, f.Close()); err != nil {
			return err
		}
	}
	for _, e := range executable {
		n := lost(all, e.name)
		if n == 0 {
			continue
		}
		if e == tested {
			err = fmt.Errorf("%s: %d messages or flows' answers never arrived", e.name, n)
		} else {
			warn("Lost", fmt.Sprintf("%s, which is only compared with: %d messages or flows' answers never arrived", e.name, n))
		}
	}
	return err
}

// lost is how many messages and flows' answers never came, in all rounds.
func lost(all []result, app string) (n int) {
	for _, r := range all {
		if r.App == app {
			n += r.Lost + r.Silent
		}
	}
	return n
}

// prepare links the app's account, makes the group and gives the app its
// flows; it stays running, in the background.
func prepare(ctx context.Context, c *crowd, a *app, r *result) (types.JID, error) {
	if err := a.link(ctx, c.srv); err != nil {
		return types.JID{}, fmt.Errorf("linking: %w", err)
	}
	group, err := c.group(a.phone)
	if err != nil {
		return types.JID{}, fmt.Errorf("making the group: %w", err)
	}
	if err := a.addFlows(ctx); err != nil {
		return types.JID{}, fmt.Errorf("adding the flows: %w", err)
	}
	// The first messages set up encryption sessions, once per writer: they
	// aren't the steady state.
	ids, err := c.say(a.phone, group, 4**talkers, 0)
	if err != nil {
		return types.JID{}, err
	}
	_, _, err = a.waitStored(ctx, ids, 20*time.Second)
	if err != nil {
		return types.JID{}, err
	}
	err = r.lose(c, a, ids)
	time.Sleep(2 * time.Second)
	return group, err
}

// live has the crowd write while the app is online.
func live(ctx context.Context, c *crowd, a *app, r *result, group types.JID) error {
	c.latencies()
	before, err := a.cpu()
	if err != nil {
		return err
	}
	var drawn drawing
	if a.window {
		if drawn, err = a.drawing(); err != nil {
			return err
		}
	}
	ids, err := c.say(a.phone, group, *liveCount, *rate)
	if err != nil {
		return err
	}
	_, _, err = a.waitStored(ctx, ids, 20*time.Second)
	if err != nil {
		return err
	}
	if err := r.lose(c, a, ids); err != nil {
		return err
	}
	time.Sleep(time.Second)
	if a.window {
		cpu, _, err := drawn.end()
		if err != nil {
			return err
		}
		r.set("live_frame", cpu)
	} else {
		after, err := a.cpu()
		if err != nil {
			return err
		}
		r.set("live_cpu", ms(after-before)/float64(len(ids)))
	}
	took := c.latencies()
	if len(took) == 0 {
		return errors.New("no receipt came")
	}
	slices.Sort(took)
	r.set("delivered", ms(took[len(took)/2]))
	return nil
}

// ask has someone use the flows.
func ask(ctx context.Context, c *crowd, a *app, r *result, group types.JID) error {
	before, err := a.cpu()
	if err != nil {
		return err
	}
	took, silent, err := c.askFlows(group, *asks)
	if err != nil {
		return err
	}
	r.Silent += silent
	after, err := a.cpu()
	if err != nil {
		return err
	}
	slices.Sort(took)
	r.set("flow", ms(took[len(took)/2]))
	if !a.window { // its frames take the processor too
		r.set("flow_cpu", ms(after-before)/float64(len(took)))
	}
	return nil
}

// rest measures the app with nothing to do.
func rest(ctx context.Context, a *app, r *result) error {
	select { // memtrim gives memory back after 10 s without work
	case <-time.After(15 * time.Second):
	case <-ctx.Done():
		return ctx.Err()
	}
	before, err := a.cpu()
	if err != nil {
		return err
	}
	time.Sleep(*idle)
	after, err := a.cpu()
	if err != nil {
		return err
	}
	r.set("idle_cpu", 100*float64(after-before)/float64(*idle))
	mb, err := a.pss()
	r.set("idle", mb)
	return err
}

// measure measures the app in the background.
func measure(ctx context.Context, c *crowd, a *app, r *result) error {
	group, err := prepare(ctx, c, a, r)
	if err != nil {
		return err
	}
	if err := r.during(a, "busy", func() error {
		if err := live(ctx, c, a, r, group); err != nil {
			return err
		}
		return ask(ctx, c, a, r, group)
	}); err != nil {
		return err
	}

	a.stop()
	if err := c.srv.left(ctx, a.phone); err != nil {
		return err
	}
	ids, err := c.say(a.phone, group, *missed, 0)
	if err != nil {
		return err
	}
	time.Sleep(2 * time.Second) // the server writes its queues down
	if err := a.start(); err != nil {
		return err
	}
	if err := r.during(a, "catchup", func() error { return r.caughtUp(ctx, c, a, ids) }); err != nil {
		return err
	}
	used, err := a.cpu()
	if err != nil {
		return err
	}
	r.set("catchup_cpu", ms(used)/float64(len(ids)))
	if err := r.peak(a); err != nil {
		return err
	}
	return r.during(a, "quiet", func() error { return rest(ctx, a, r) })
}

// caughtUp waits for what the app missed.
func (r *result) caughtUp(ctx context.Context, c *crowd, a *app, ids []string) error {
	_, at, err := a.waitStored(ctx, ids, 20*time.Second)
	if err != nil {
		return err
	}
	r.set("catchup", ms(at.Sub(a.started)))
	return r.lose(c, a, ids)
}

func ms(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }

// rows are what the report shows, those that were measured.
var rows = []struct{ key, name, format string }{
	{"window", "Start: window there after", "%.0f ms"},
	{"catchup", "Start: caught up after", "%.0f ms"},
	{"catchup_cpu", "Start: CPU a missed message, starting included", "%.2f ms"},
	{"open", "Opening the group, until it's read", "%.0f ms"},
	{"live_cpu", "Online: CPU a message", "%.2f ms"},
	{"live_frame", "Online: CPU a frame", "%.1f ms"},
	{"delivered", "Online: sent to delivered (PrivWa holds each 300 ms)", "%.0f ms"},
	{"flow", "Flows: answer after", "%.0f ms"},
	{"flow_cpu", "Flows: CPU an answer", "%.1f ms"},
	{"scroll_frame", "Scrolling: CPU a frame", "%.1f ms"},
	{"scroll_time", "Scrolling: time a frame", "%.1f ms"},
	{"stalls", "Window stuck for 2 s or more, times", "%.0f"},
	{"peak", "Peak memory (resident)", "%.0f MB"},
	{"high", "Highest memory (PSS)", "%.0f MB"},
	{"idle", "Idle: memory (PSS)", "%.0f MB"},
	{"idle_cpu", "Idle: CPU, of one core", "%.2f %%"},
	{"lost", "Messages lost", "%.0f"},
	{"silent", "Flows that didn't answer", "%.0f"},
}

// results is what -json writes: how it was measured, each executable's
// medians by the keys of rows, and every round.
type results struct {
	Window  bool                          `json:"window"`
	People  int                           `json:"people"`
	Talkers int                           `json:"talkers"`
	Rate    float64                       `json:"rate"`
	Live    int                           `json:"live"`
	Missed  int                           `json:"missed"`
	Every   float64                       `json:"every"` // seconds between a stretch's samples
	Apps    []string                      `json:"apps"`
	Medians map[string]map[string]float64 `json:"medians"`
	Rounds  []result                      `json:"rounds"`
}

func summary(all []result) results {
	s := results{Window: *windowed, People: *people, Talkers: *talkers, Rate: *rate, Live: *liveCount, Missed: *missed, Every: sampled.Seconds(),
		Medians: map[string]map[string]float64{}, Rounds: all}
	for _, e := range executable {
		s.Apps = append(s.Apps, e.name)
		m := map[string]float64{}
		for _, row := range rows {
			if v := values(all, e.name, row.key); len(v) > 0 {
				m[row.key] = median(v)
			}
		}
		s.Medians[e.name] = m
	}
	return s
}

// values are one app's for a row, from the lowest, none if it wasn't
// measured.
func values(all []result, app, key string) []float64 {
	var v []float64
	for _, r := range all {
		if r.App != app {
			continue
		}
		switch x, ok := r.Values[key]; {
		case key == "lost":
			v = append(v, float64(r.Lost))
		case key == "silent":
			v = append(v, float64(r.Silent))
		case ok:
			v = append(v, x)
		}
	}
	slices.Sort(v)
	return v
}

// heavier says what the second of two executables takes clearly more of:
// over 10% at the median, and in its best round more than in the first's
// worst, which chance alone hardly does.
func heavier(all []result) []string {
	if len(executable) != 2 {
		return nil
	}
	var out []string
	for _, row := range rows {
		was, now := values(all, executable[0].name, row.key), values(all, executable[1].name, row.key)
		if len(was) < 2 || len(now) < 2 || row.key == "idle_cpu" { // next to nothing, and one tick more is a lot
			continue
		}
		if a, b := median(was), median(now); b > 1.1*a && now[0] > was[len(was)-1] {
			out = append(out, fmt.Sprintf("%s: "+row.format+" in %s, "+row.format+" in %s", row.name, a, executable[0].name, b, executable[1].name))
		}
	}
	return out
}

// report is a Markdown table of medians; with two executables it compares
// the second with the first.
func report(all []result) string {
	var b strings.Builder
	title := "in the background"
	if *windowed {
		title = "with its window"
	}
	fmt.Fprintf(&b, "## Busy account, %s\n\n%d people writing in private and in a group of %d: %d messages at %g a second and %d missed while closed, "+
		"two thirds words and the rest photos, stickers and interactive messages. Medians of %d rounds, with the lowest and highest.\n\n",
		title, *talkers, *people, *liveCount, *rate, *missed, *rounds)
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
		if len(values(all, executable[0].name, row.key)) == 0 {
			continue
		}
		fmt.Fprintf(&b, "| %s |", row.name)
		var med []float64
		for _, e := range executable {
			v := values(all, e.name, row.key)
			m := median(v)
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
