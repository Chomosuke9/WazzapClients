//go:build linux

// Command bench measures the memory and CPU programs take. With -pid it watches
// one that's already open, in real use, once, for ten minutes, and only reads
// what the system says about it. The site is built with what that wrote
// (../measured.go): the app with three accounts, and with its window closed,
// then WhatsApp Web and the app with one. Run it in the site's folder, on Linux:
//
//	go run ./bench -pid $(pgrep -x wazzapclients)
//	go run ./bench -pid $(pgrep -x wazzapclients) -o bench/idle.json
//	go run ./bench -pid <Chromium's first process> -o bench/one-web.json
//	go run ./bench -pid $(pgrep -x wazzapclients) -o bench/one-open.json
//	go run ./bench -pid $(pgrep -x wazzapclients) -o bench/one-closed.json
//
// Without it, it compares the released app with its demo chats, WhatsApp Web's
// login page in a fresh Chromium and Chromium alone. Each runs three times, ten
// minutes alone in a hidden 1280x720 window (cage, without a screen), with a home
// of its own, and nobody touches it: give it an hour and a half. The site doesn't
// show what that writes, bench/results.json:
//
//	go run ./bench -app ~/.local/share/WazzapClients/wazzapclients -browser /opt/chromium-snapshot/chrome
package main

import (
	"bufio"
	"cmp"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Results is what comparing them writes.
type Results struct {
	Date     string    `json:"date"`
	CPU      string    `json:"cpu"`
	Kernel   string    `json:"kernel"`
	Browser  string    `json:"browser"`
	Every    float64   `json:"every"` // seconds between two samples
	Runs     int       `json:"runs"`
	Subjects []Subject `json:"subjects"`
}

// Subject is one thing measured. Its memory is that of the run in the middle, by
// what it held at the end. CPU time and graphics memory don't go with it from run
// to run, so each is the middle one of its own.
type Subject struct {
	ID    string    `json:"id"`
	MB    []float64 `json:"mb"`   // memory at each sample
	Ends  []float64 `json:"ends"` // every run's memory at the end, sorted
	Peak  float64   `json:"peak"`
	GPU   float64   `json:"gpu"`   // graphics memory at the end, in MB, not in MB above
	Procs int       `json:"procs"` // processes at the end
	CPU   float64   `json:"cpu"`   // seconds of CPU, start to end
	CPUs  []float64 `json:"cpus"`  // every run's, sorted
	Idle  float64   `json:"idle"`  // of them, in the second half

	loaded bool // Chromium showed WhatsApp Web
}

// Real is a program watched as somebody used it.
type Real struct {
	Date     string    `json:"date"`
	Computer string    `json:"computer"` // its processor
	Kernel   string    `json:"kernel"`
	Open     float64   `json:"open"` // seconds it had been open before
	Every    float64   `json:"every"`
	MB       []float64 `json:"mb"`     // memory at each sample, the first at the start
	GPU      float64   `json:"gpu"`    // graphics memory at the end, not in MB above
	Procs    int       `json:"procs"`  // the most at once
	CPU      float64   `json:"cpu"`    // seconds of CPU in this time
	Before   float64   `json:"before"` // and since it was opened
}

// stopped gets the signal that ends the measuring early.
var stopped = make(chan os.Signal, 1)

// port is where Chromium says which page it shows (loaded).
const port = "9377"

func main() {
	log.SetFlags(0)
	signal.Notify(stopped, os.Interrupt, syscall.SIGTERM)
	if err := bench(); err != nil {
		log.Fatal(err)
	}
}

func bench() error {
	app := flag.String("app", "", "the released app's executable")
	browser := flag.String("browser", "", "Chromium's executable, not a script that starts it")
	runs := flag.Int("runs", 3, "runs of each; a short one before them, for what's downloaded once, doesn't count")
	length := flag.Duration("for", 10*time.Minute, "how long each run is")
	every := flag.Duration("every", time.Second, "time between two samples")
	out := flag.String("o", "", "where the results go (bench/results.json, or bench/real.json with -pid)")
	pid := flag.Int("pid", 0, "watch this process, already open, instead")
	flag.Parse()
	if *pid != 0 {
		got, err := watch(*pid, *length, *every)
		if err != nil {
			return err
		}
		fmt.Printf("open for %.1f h before; %.0f to %.0f MB, %.0f at the end, %.0f of the GPU's, %d processes, CPU %.1f s\n", got.Open/3600,
			slices.Min(got.MB), slices.Max(got.MB), got.MB[len(got.MB)-1], got.GPU, got.Procs, got.CPU)
		return save(cmp.Or(*out, "bench/real.json"), got)
	}
	*out = cmp.Or(*out, "bench/results.json")
	if *app == "" || *browser == "" {
		return fmt.Errorf("need -app and -browser")
	}
	// What a program leaves behind as it ends comes to this process, so that
	// it's counted, and stopped, too.
	const setChildSubreaper = 36
	if _, _, e := syscall.RawSyscall(syscall.SYS_PRCTL, setChildSubreaper, 1, 0); e != 0 {
		return e
	}
	res := Results{Date: time.Now().Format("2006-01-02"), CPU: cpuName(), Kernel: read("/proc/sys/kernel/osrelease"),
		Browser: version(*browser), Every: every.Seconds()}
	// Not in the temporary folder, which is often in memory.
	cache, err := os.UserCacheDir()
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp(cache, "wazzap-bench")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	// Copies: the code of a program that's also open elsewhere is shared with
	// it, and would count here in part.
	if *app, err = own(*app, filepath.Join(dir, "app"), false); err != nil {
		return err
	}
	if *browser, err = own(*browser, filepath.Join(dir, "browser"), true); err != nil {
		return err
	}

	profile := func(name string) string { return "--user-data-dir=" + filepath.Join(dir, name) }
	flags := []string{"--ozone-platform=wayland", "--no-first-run", "--no-default-browser-check",
		// Or it waits, with nothing on screen, for a keyring's password.
		"--password-store=basic", "--remote-debugging-port=" + port}
	subjects := []struct {
		id  string
		cmd []string
	}{
		{"app", []string{*app, "-demo", "-data", filepath.Join(dir, "data")}},
		{"web", append([]string{*browser, profile("web"), "https://web.whatsapp.com/"}, flags...)},
		{"blank", append([]string{*browser, profile("blank"), "about:blank"}, flags...)},
	}
	all := make([][]Subject, len(subjects))
	for run := range *runs + 1 {
		length := *length
		if run == 0 {
			length = min(length, 30*time.Second)
		}
		for i, s := range subjects {
			got, err := measure(filepath.Join(dir, "home-"+s.id), s.cmd, length, *every)
			if err != nil {
				return fmt.Errorf("%s: %w", s.id, err)
			}
			got.ID = s.id
			if s.id == "web" && !got.loaded {
				return fmt.Errorf("WhatsApp Web's page didn't load")
			}
			fmt.Printf("run %d %-6s %6.1f MB at the end, %6.1f at most, %5.1f of the GPU's, %2d processes, CPU %5.2f s, %4.2f s of it in the second half\n",
				run, s.id, got.MB[len(got.MB)-1], got.Peak, got.GPU, got.Procs, got.CPU, got.Idle)
			if run > 0 {
				all[i] = append(all[i], got)
			}
		}
		if run == 0 {
			continue
		}
		// After every round, so that stopping early leaves something.
		res.Runs, res.Subjects = run, middle(all)
		if err := save(*out, res); err != nil {
			return err
		}
	}
	return nil
}

func save(file string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return os.WriteFile(file, append(b, '\n'), 0o644)
}

// watch samples a program that's open already, and whatever it starts, and only
// reads what the system says about them.
func watch(pid int, length, every time.Duration) (Real, error) {
	f := stat(pid)
	if len(f) < 20 {
		return Real{}, fmt.Errorf("no process %d", pid)
	}
	up, _, _ := strings.Cut(read("/proc/uptime"), " ")
	now, _ := strconv.ParseFloat(up, 64)
	began, _ := strconv.ParseFloat(f[19], 64) // clock ticks after the computer started
	got := Real{Date: time.Now().Format("2006-01-02"), Computer: cpuName(), Kernel: read("/proc/sys/kernel/osrelease"), Open: now - began/100, Every: every.Seconds(), Before: cpuTime(pid)}
	cpu, base := map[int]float64{}, map[int]float64{pid: got.Before}
	if got.Open < 5 { // it was just opened: starting counts too
		base[pid] = 0
	}
	start := time.Now()
	for i := 0; ; i++ {
		select {
		case sig := <-stopped:
			return got, fmt.Errorf("stopped: %v", sig)
		case <-time.After(time.Until(start.Add(time.Duration(i) * every))):
		}
		mb, gpu, procs, err := sample(append(descendants(pid), pid), cpu)
		if err != nil {
			return got, err
		}
		if len(stat(pid)) == 0 {
			return got, fmt.Errorf("it was closed after %v", time.Since(start).Round(time.Second))
		}
		got.MB = append(got.MB, tenth(mb))
		got.GPU, got.Procs = gpu, max(got.Procs, procs)
		if time.Duration(i)*every >= length {
			break
		}
	}
	for p, v := range cpu {
		got.CPU += v - base[p]
	}
	return got, nil
}

func tenth(mb float64) float64 { return float64(int(mb*10+.5)) / 10 }

// sample adds up what the processes hold, and notes each one's CPU time.
func sample(pids []int, cpu map[int]float64) (mb, gpu float64, procs int, err error) {
	clients := map[string]bool{}
	for _, pid := range pids {
		m, err := memory(pid)
		if err != nil {
			return 0, 0, 0, err
		}
		if m == 0 {
			continue // it just ended
		}
		mb += m
		procs++
		gpu += graphics(pid, clients)
		cpu[pid] = cpuTime(pid)
	}
	return mb, gpu, procs, nil
}

// middle makes one of every subject's runs.
func middle(all [][]Subject) (mids []Subject) {
	for _, a := range all {
		end := func(s Subject) float64 { return s.MB[len(s.MB)-1] }
		a = slices.SortedFunc(slices.Values(a), func(a, b Subject) int { return cmp.Compare(end(a), end(b)) })
		mid := a[len(a)/2]
		var idle, gpu []float64
		for _, s := range a {
			mid.Ends = append(mid.Ends, end(s))
			mid.CPUs = append(mid.CPUs, s.CPU)
			idle, gpu = append(idle, s.Idle), append(gpu, s.GPU)
		}
		for _, v := range [][]float64{mid.CPUs, idle, gpu} {
			slices.Sort(v)
		}
		mid.CPU, mid.Idle, mid.GPU = mid.CPUs[len(a)/2], idle[len(a)/2], gpu[len(a)/2]
		mids = append(mids, mid)
	}
	return mids
}

// own copies a program, or all of its folder, to the folder to, and returns
// where the copy is.
func own(exe, to string, folder bool) (string, error) {
	exe, err := filepath.EvalSymlinks(exe)
	if err != nil {
		return "", err
	}
	if err := os.Mkdir(to, 0o700); err != nil {
		return "", err
	}
	from := exe
	if folder {
		from = filepath.Dir(exe) + "/."
	}
	if b, err := exec.Command("cp", "-r", "--reflink=auto", from, to).CombinedOutput(); err != nil {
		return "", fmt.Errorf("copying %s: %s", from, b)
	}
	return filepath.Join(to, filepath.Base(exe)), nil
}

// measure runs cmd in a window nobody sees and samples it until the time is up.
func measure(home string, cmd []string, length, every time.Duration) (Subject, error) {
	exe, err := filepath.EvalSymlinks(cmd[0])
	if err != nil {
		return Subject{}, err
	}
	folder := filepath.Dir(exe)
	run := filepath.Join(home, "run")
	if err := os.MkdirAll(run, 0o700); err != nil {
		return Subject{}, err
	}
	c := exec.Command("dbus-run-session", append([]string{"--", "cage", "--"}, cmd...)...)
	c.Env = []string{"HOME=" + home, "XDG_RUNTIME_DIR=" + run, "TMPDIR=" + home, "PATH=" + os.Getenv("PATH"),
		"LANG=C.UTF-8", "WLR_BACKENDS=headless", "WLR_LIBINPUT_NO_DEVICES=1"}
	if d := os.Getenv("WLR_RENDER_DRM_DEVICE"); d != "" { // on a computer with two GPUs
		c.Env = append(c.Env, "WLR_RENDER_DRM_DEVICE="+d)
	}
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := c.Start(); err != nil {
		return Subject{}, err
	}
	defer stop(c)
	var s Subject
	cpu := map[int]float64{}
	total := func() (t float64) {
		for _, v := range cpu {
			t += v
		}
		return t
	}
	start, idle := time.Now(), -1.0
	for i := 1; ; i++ {
		select {
		case sig := <-stopped:
			return s, fmt.Errorf("stopped: %v", sig)
		case <-time.After(time.Until(start.Add(time.Duration(i) * every))):
		}
		// The program's own processes, not the desktop's services it woke up.
		pids := slices.DeleteFunc(descendants(os.Getpid()), func(pid int) bool {
			exe, _ := os.Readlink(fmt.Sprintf("/proc/%d/exe", pid))
			return filepath.Dir(exe) != folder
		})
		var mb float64
		if mb, s.GPU, s.Procs, err = sample(pids, cpu); err != nil {
			return s, err
		}
		s.MB = append(s.MB, tenth(mb))
		s.Peak = max(s.Peak, mb)
		at := time.Since(start)
		if idle < 0 && at >= length/2 {
			idle = total()
		}
		if at >= length {
			break
		}
	}
	if s.Procs == 0 {
		return s, fmt.Errorf("nothing runs any more")
	}
	if r, err := http.Get("http://127.0.0.1:" + port + "/json/list"); err == nil {
		b, _ := io.ReadAll(r.Body)
		r.Body.Close()
		s.loaded = strings.Contains(string(b), `"title": "WhatsApp`)
	}
	s.CPU = total()
	s.Idle = s.CPU - idle
	return s, nil
}

// stop ends everything a run started.
func stop(c *exec.Cmd) {
	for _, sig := range []syscall.Signal{syscall.SIGTERM, syscall.SIGKILL} {
		for _, pid := range descendants(os.Getpid()) {
			syscall.Kill(pid, sig)
		}
		time.Sleep(time.Second)
	}
	c.Wait()
	for {
		if pid, err := syscall.Wait4(-1, nil, syscall.WNOHANG, nil); pid <= 0 || err != nil {
			return
		}
	}
}

func descendants(of int) (all []int) {
	kids := map[int][]int{}
	dirs, _ := filepath.Glob("/proc/[0-9]*")
	for _, d := range dirs {
		pid, _ := strconv.Atoi(filepath.Base(d))
		if f := stat(pid); len(f) > 1 {
			parent, _ := strconv.Atoi(f[1])
			kids[parent] = append(kids[parent], pid)
		}
	}
	var walk func(int)
	walk = func(pid int) {
		for _, k := range kids[pid] {
			all = append(all, k)
			walk(k)
		}
	}
	walk(of)
	return all
}

// stat is /proc/<pid>/stat from the state on, after the name in brackets.
func stat(pid int) []string {
	s := read(fmt.Sprintf("/proc/%d/stat", pid))
	return strings.Fields(s[strings.LastIndex(s, ")")+1:])
}

func cpuTime(pid int) float64 {
	f := stat(pid)
	if len(f) < 13 {
		return 0
	}
	user, _ := strconv.ParseFloat(f[11], 64)
	kernel, _ := strconv.ParseFloat(f[12], 64)
	return (user + kernel) / 100 // clock ticks, 100 a second on Linux
}

// memory is a process's share of the memory in use, in MB: its own pages, and
// of those it shares, its part (PSS), wherever they are, compressed swap too.
func memory(pid int) (float64, error) {
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/smaps_rollup", pid))
	if os.IsPermission(err) {
		return 0, err
	}
	kb := 0.0
	for line := range strings.Lines(string(b)) {
		if name, rest, _ := strings.Cut(line, ":"); name == "Pss" || name == "SwapPss" {
			n, _ := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(rest), " kB"), 64)
			kb += n
		}
	}
	return kb / 1024, nil
}

// graphics is the memory a process's graphics driver holds, in MB: with
// integrated graphics it's the computer's own memory, and in no process's PSS.
// It's all of it, swapped out or not, as in memory: what's resident alone was 0
// after a minute of rest on a computer short of memory.
func graphics(pid int, seen map[string]bool) (mb float64) {
	files, _ := filepath.Glob(fmt.Sprintf("/proc/%d/fdinfo/*", pid))
	for _, f := range files {
		client, kb := "", 0.0
		sc := bufio.NewScanner(strings.NewReader(read(f)))
		for sc.Scan() {
			name, rest, _ := strings.Cut(sc.Text(), ":")
			v := strings.Fields(rest)
			switch {
			case name == "drm-client-id":
				client = v[0]
			case strings.HasPrefix(name, "drm-total-"):
				n, _ := strconv.ParseFloat(v[0], 64)
				if len(v) == 1 {
					n /= 1024
				} else if v[1] == "MiB" {
					n *= 1024
				}
				kb += n
			}
		}
		if client != "" && !seen[client] {
			seen[client] = true
			mb += kb / 1024
		}
	}
	return mb
}

func read(file string) string {
	b, _ := os.ReadFile(file)
	return strings.TrimSpace(string(b))
}

func cpuName() string {
	for line := range strings.Lines(read("/proc/cpuinfo")) {
		if name, v, _ := strings.Cut(line, ":"); strings.TrimSpace(name) == "model name" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func version(exe string) string {
	b, err := exec.Command(exe, "--version").Output()
	if err != nil {
		log.Fatal(err)
	}
	return strings.TrimSpace(string(b))
}
