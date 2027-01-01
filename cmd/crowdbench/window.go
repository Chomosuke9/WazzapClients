package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// The window's size, and where things are in it.
const (
	windowW, windowH = 1200, 780
	// The first chat of the list, and a place among the open chat's messages.
	chatX, chatY = 270, 250
	textX, textY = 1100, 420
	// The button that goes to the newest message.
	endX, endY = 1160, 672
)

// tool runs xdotool, which clicks and turns the wheel in the window.
func tool(ctx context.Context, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "xdotool", args...).CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("xdotool %s: %w %s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out)), nil
}

// show puts the window where the clicks go, with the focus.
func (a *app) show(ctx context.Context) error {
	for late := time.Now().Add(30 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		ids, err := tool(ctx, "search", "--onlyvisible", "--name", "^WazzapClients$")
		if err != nil || ids == "" {
			if time.Now().After(late) || ctx.Err() != nil {
				return errors.Join(errors.New("its window didn't open"), err)
			}
			continue
		}
		id := strings.Fields(ids)[0]
		_, err = tool(ctx, "windowmove", id, "0", "0", "windowsize", id, strconv.Itoa(windowW), strconv.Itoa(windowH), "windowfocus", id)
		return err
	}
}

// picture keeps what the screen shows, to see that what was measured is
// what was meant.
func picture(ctx context.Context, name string) {
	if *shots == "" {
		return
	}
	if err := os.MkdirAll(*shots, 0o755); err != nil {
		log.Print(err)
		return
	}
	out, err := exec.CommandContext(ctx, "import", "-window", "root", filepath.Join(*shots, name+".png")).CombinedOutput()
	if err != nil {
		log.Printf("no screenshot: %v %s", err, out)
	}
}

// wheel turns it n notches, 20 a second, and waits for the list to stop.
func wheel(ctx context.Context, up bool, n int) error {
	button := "5"
	if up {
		button = "4"
	}
	_, err := tool(ctx, "mousemove", strconv.Itoa(textX), strconv.Itoa(textY), "click", "--repeat", strconv.Itoa(n), "--delay", "50", button)
	time.Sleep(500 * time.Millisecond)
	return err
}

var stallLine = regexp.MustCompile(`(?m): the UI goroutine has been on .* for `)

// measureWindow measures the app with its window: the group open while
// everyone writes, and scrolling through what they wrote.
func measureWindow(ctx context.Context, c *crowd, a *app, r *result) error {
	group, err := prepare(ctx, c, a, r)
	if err != nil {
		return err
	}
	// Its window comes up as at any start, with the group first in the list.
	for _, p := range [][2]string{{"remote", "on"}, {"remote_port", strconv.Itoa(a.port)}, {"link_bar", "off"}} {
		if err := a.call(ctx, "SetPref", []any{p[0], p[1]}); err != nil {
			return err
		}
	}
	if err := a.call(ctx, "SetPinned", []any{group.String(), true}); err != nil {
		return err
	}
	a.stop()
	if err := c.srv.left(ctx, a.phone); err != nil {
		return err
	}
	if *emojiFont != "" { // it would download it
		data, err := os.ReadFile(*emojiFont)
		if err != nil {
			return err
		}
		dir := filepath.Join(a.dir, "emoji", "font")
		if err := errors.Join(os.MkdirAll(dir, 0o755), os.WriteFile(filepath.Join(dir, "NotoColorEmoji.ttf"), data, 0o644)); err != nil {
			return err
		}
	}
	ids, err := c.say(a.phone, group, *missed, 0)
	if err != nil {
		return err
	}
	time.Sleep(2 * time.Second)
	a.window = true
	if err := a.start(); err != nil {
		return err
	}
	if err := r.during(a, "busy", func() error {
		if err := a.show(ctx); err != nil {
			return err
		}
		r.set("window", ms(time.Since(a.started)))
		if err := a.online(ctx, time.Minute); err != nil {
			return err
		}
		if err := r.caughtUp(ctx, c, a, ids); err != nil {
			return err
		}
		time.Sleep(2 * time.Second)

		// Opening it, until the writers hear that their messages were read.
		for len(c.reads) > 0 {
			<-c.reads
		}
		opened := time.Now()
		if _, err := tool(ctx, "mousemove", strconv.Itoa(chatX), strconv.Itoa(chatY), "click", "1"); err != nil {
			return err
		}
		select {
		case <-c.reads:
			r.set("open", ms(time.Since(opened)))
		case <-time.After(15 * time.Second):
			picture(ctx, fmt.Sprintf("%s-%d-not-opened", r.App, r.Round))
			return errors.New("the group didn't open: nobody heard that their messages were read")
		case <-ctx.Done():
			return ctx.Err()
		}
		// To its end, where new messages show.
		if _, err := tool(ctx, "mousemove", strconv.Itoa(endX), strconv.Itoa(endY), "click", "--repeat", "2", "--delay", "700", "1"); err != nil {
			return err
		}
		time.Sleep(time.Second)
		picture(ctx, fmt.Sprintf("%s-%d-open", r.App, r.Round))

		if err := live(ctx, c, a, r, group); err != nil {
			return err
		}
		picture(ctx, fmt.Sprintf("%s-%d-live", r.App, r.Round))
		if err := ask(ctx, c, a, r, group); err != nil {
			return err
		}
		picture(ctx, fmt.Sprintf("%s-%d-flows", r.App, r.Round))
		return nil
	}); err != nil {
		return err
	}

	if err := r.during(a, "scroll", func() error {
		drawn, err := a.drawing()
		if err != nil {
			return err
		}
		const notches = 150
		if err := wheel(ctx, true, notches); err != nil {
			return err
		}
		picture(ctx, fmt.Sprintf("%s-%d-scrolled", r.App, r.Round))
		if err := wheel(ctx, false, notches); err != nil {
			return err
		}
		cpu, took, err := drawn.end()
		if err != nil {
			return err
		}
		r.set("scroll_frame", cpu)
		r.set("scroll_time", took)
		return nil
	}); err != nil {
		return err
	}
	if err := r.peak(a); err != nil {
		return err
	}
	if err := r.during(a, "quiet", func() error { return rest(ctx, a, r) }); err != nil {
		return err
	}
	stalls, err := os.ReadFile(filepath.Join(a.dir, "stalls.log"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	r.set("stalls", float64(len(stallLine.FindAll(stalls, -1))))
	return nil
}

func median(v []float64) float64 {
	v = slices.Sorted(slices.Values(v))
	m := v[len(v)/2]
	if len(v)%2 == 0 {
		m = (v[len(v)/2-1] + m) / 2
	}
	return m
}
