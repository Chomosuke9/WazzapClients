// Command wazzap is a lightweight native WhatsApp desktop client.
package main

//go:generate go run ../winres

import (
	"flag"
	"fmt"
	"log"
	"net/http"
	_ "net/http/pprof"
	"os"
	"path/filepath"
	"runtime"
	rdebug "runtime/debug"
	"slices"
	"strings"
	"time"

	"gioui.org/app"
	"gioui.org/unit"

	"github.com/chomosuke9/wazzapclients/internal/accounts"
	"github.com/chomosuke9/wazzapclients/internal/desktop"
	"github.com/chomosuke9/wazzapclients/internal/mock"
	"github.com/chomosuke9/wazzapclients/internal/model"
	"github.com/chomosuke9/wazzapclients/internal/record"
	"github.com/chomosuke9/wazzapclients/internal/remote"
	"github.com/chomosuke9/wazzapclients/internal/ui"
	"github.com/chomosuke9/wazzapclients/internal/update"
	"github.com/chomosuke9/wazzapclients/internal/wa"
)

// version is the release this build is, set by the release build
// (-ldflags "-X main.version=v1.2.3"). Builds without one don't update.
var version = ""

// klipyKey is the KLIPY app key GIF search uses, set by the release build
// (-ldflags "-X main.klipyKey=..."). KLIPY's keys aren't secrets, but it
// stays out of the repository; without one, users enter their own.
var klipyKey = ""

func main() {
	demo := flag.Bool("demo", false, "show demo chats instead of connecting to WhatsApp")
	debug := flag.Bool("debug", false, "verbose protocol logging")
	dataDir := flag.String("data", defaultDataDir(), "directory for the session database and logs")
	pprofAddr := flag.String("pprof", "", "serve runtime profiles on this localhost address (debugging)")
	background := flag.Bool("background", false, "start in the notification area, without a window (used at login)")
	// COM adds -Embedding (or /Embedding) when a notification click
	// starts the app.
	embedding := flag.Bool("Embedding", false, "started by a notification click (set by Windows)")
	waitPID := flag.Int("wait-pid", 0, "wait for this process to exit first (set by an update's restart)")
	headless := flag.Bool("headless", false, "run without a window, as the server of the smartwatch app (see -host, -port, -token, -phone)")
	hosts := flag.String("host", "", "headless: where the server listens, comma-separated: IP addresses or names, \"localhost\", "+
		"\"tailscale\" (this computer's Tailscale addresses) or \"all\" (every network). Default: localhost,tailscale")
	port := flag.Int("port", 0, fmt.Sprintf("headless: the server's port (default %d)", remote.DefaultPort))
	token := flag.String("token", os.Getenv("WAZZAP_TOKEN"), "headless: the token the watch app asks with, kept from then on "+
		"(default $WAZZAP_TOKEN, or the one made before)")
	phone := flag.String("phone", "", "headless: link with a pairing code for this phone number (with its country code) instead of the QR code")
	flag.Parse()
	if *headless {
		headlessConsole()
	}
	if *port < 0 || *port > 65535 {
		log.Fatalf("-port %d: a port is from 1 to 65535", *port)
	}
	*embedding = *embedding || slices.Contains(flag.Args(), "/Embedding")
	// Windows starts the handler of whatsapp: links with the link last
	// (desktop.RegisterLinks). WhatsApp's web links open the same way
	// (wazzapclients https://whatsapp.com/channel/<code>).
	link := ""
	for _, a := range flag.Args() {
		l := strings.ToLower(a)
		for _, prefix := range []string{"whatsapp:", "https://wa.me/", "https://api.whatsapp.com/",
			"https://chat.whatsapp.com/", "https://whatsapp.com/channel/", "https://www.whatsapp.com/channel/"} {
			if strings.HasPrefix(l, prefix) {
				link = a
			}
		}
	}
	// A chat app idles most of the time; trade a little CPU during bursts
	// (history sync) for a smaller heap. No memory limit: a long session's
	// live heap can come near any fixed one, and then the GC runs back to
	// back on several cores, every frame of a scroll (see memprobe
	// -ballast). Idle trims (memtrim) give the memory back instead.
	rdebug.SetGCPercent(50)
	if *pprofAddr != "" {
		go func() { log.Println(http.ListenAndServe(*pprofAddr, nil)) }()
	} else {
		// Nobody reads the heap profile then, and its records only grow.
		runtime.MemProfileRate = 0
	}

	// One instance per data directory: a second launch shows the first
	// one's window, or has it open the link, and exits.
	demoDir := filepath.Join(os.TempDir(), "WazzapClients-demo")
	lockDir := *dataDir
	if *demo {
		lockDir = demoDir
	}
	if *waitPID != 0 {
		desktop.WaitExit(*waitPID, 15*time.Second)
	}
	if !desktop.Lock(lockDir, link) {
		if *headless {
			fmt.Fprintln(os.Stderr, "WazzapClients already runs with this data directory (-data); quit it first.")
			os.Exit(1)
		}
		return
	}
	if exe, err := os.Executable(); err == nil && version != "" {
		update.Cleanup(exe)
	}

	// Each linked account has a data directory of its own (see accounts);
	// the open one's backend runs.
	root := *dataDir
	open := func(dir string) (model.Backend, error) { return wa.Open(dir, *debug) }
	if *demo {
		root = demoDir
		open = func(dir string) (model.Backend, error) { return demoAccount(root, dir), nil }
	}
	list := accounts.Load(root)
	if *headless {
		*background = false
	}
	opts := ui.Options{
		Window: []app.Option{
			app.Title("WazzapClients"),
			app.Size(unit.Dp(1200), unit.Dp(780)),
			app.MinSize(unit.Dp(760), unit.Dp(500)),
			// The UI draws its own WhatsApp-style title bar.
			app.Decorated(false),
		},
		Hidden:    *background || *embedding,
		NotifyDir: filepath.Join(*dataDir, "notifications"),
		// Shared by the demo, which has no data of its own worth keeping.
		EmojiDir:      filepath.Join(*dataDir, "emoji"),
		WallpaperDir:  filepath.Join(*dataDir, "wallpapers"),
		BotDir:        filepath.Join(*dataDir, "bots"),
		TranscriptDir: filepath.Join(*dataDir, "transcripts"),
		TranslateDir:  filepath.Join(*dataDir, "translations"),
		RemoteDir:     *dataDir,
		StallLog:      filepath.Join(*dataDir, "stalls.log"),
		Accounts:      list,
		Open:          open,
		Version:       version,
		KlipyKey:      klipyKey,
		Link:          link,
	}
	if *headless {
		opts.Headless = &ui.Headless{
			Hosts: splitList(*hosts),
			Port:  *port,
			Token: strings.TrimSpace(*token),
			Phone: *phone,
			Out:   os.Stdout,
			ANSI:  ansiTerminal(os.Stdout),
		}
		if isTerminal(os.Stdin) {
			opts.Headless.In = os.Stdin
		}
		// Nothing draws emojis: don't download their font.
		opts.EmojiDir, opts.TranscriptDir, opts.TranslateDir = "", "", ""
	}
	if *demo {
		opts.NotifyDir = demoDir
		record.Demo = true // the mic records a made-up voice
	} else {
		opts.Relaunch = []string{}
		if *dataDir != defaultDataDir() {
			opts.Relaunch = []string{"-data", *dataDir}
		}
		// Once links open here (Settings > General), keep them pointing at
		// this executable. Development builds (go run) live in a
		// temporary directory, so only releases do.
		if version != "" && desktop.LinksRegistered() {
			desktop.RegisterLinks(opts.Relaunch)
		}
	}
	if *headless && opts.Relaunch != nil {
		// An update starts it again as it was started.
		opts.Relaunch = []string{}
		flag.Visit(func(f *flag.Flag) {
			if f.Name != "wait-pid" {
				opts.Relaunch = append(opts.Relaunch, "-"+f.Name+"="+f.Value.String())
			}
		})
	}
	backend, err := ui.OpenAccount(list, list.Active, open)
	if err != nil {
		log.Fatal(err)
	}

	if *headless {
		// No window: Gio's main loop isn't needed.
		if err := ui.Run(backend, opts); err != nil {
			log.Fatal(err)
		}
		return
	}
	go func() {
		if err := ui.Run(backend, opts); err != nil {
			log.Fatal(err)
		}
		os.Exit(0)
	}()
	app.Main()
}

// splitList splits a comma-separated flag.
func splitList(s string) []string {
	var out []string
	for v := range strings.SplitSeq(s, ",") {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}

// demoAccount is the demo backend of an account's directory: the usual
// demo data, under another name for the accounts added after the first.
func demoAccount(root, dir string) model.Backend {
	if filepath.Clean(dir) == filepath.Clean(root) {
		return mock.New()
	}
	n := filepath.Base(dir)
	return mock.NewAccount("Demo account "+n, "+1 555 010"+n, "1555010"+n+"@s.whatsapp.net")
}

func defaultDataDir() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "wazzap-data"
	}
	return filepath.Join(dir, "WazzapClients")
}
