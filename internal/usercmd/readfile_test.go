package usercmd

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// pickHost picks the file at path whenever a script asks for one, then
// runs picked, if set.
type pickHost struct {
	*testHost
	path   string
	picked func()
}

func (h *pickHost) PickFile(_ string, done func(model.Attachment)) {
	done(model.Attachment{Path: h.path})
	if h.picked != nil {
		h.picked()
	}
}

// newPicker runs body with path as the file sock.pickFile() picks.
func newPicker(t *testing.T, body, path string) *runner {
	t.Helper()
	r := newRunner(t, script(body))
	r.c.Host = &pickHost{testHost: r.h, path: path}
	return r
}

func TestReadFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "cover.jpg")
	if err := os.WriteFile(path, []byte("hi\xff\x00"), 0o600); err != nil {
		t.Fatal(err)
	}
	text := filepath.Join(dir, "notes.txt")
	if err := os.WriteFile(text, []byte("halo ✓"), 0o600); err != nil {
		t.Fatal(err)
	}
	const pick = "const f = await ctx.sock.pickFile('x');\n"
	for _, c := range []struct{ body, path, want string }{
		{"const b = await ctx.readFile(f); await ctx.note(b instanceof Uint8Array && b.length + ':' + b.join(','))", path, "4:104,105,255,0"},
		{"await ctx.note(await ctx.readFile(f, 'base64'))", path, "aGn/AA=="},
		{"await ctx.note(await ctx.readFile(f, 'UTF-8'))", text, "halo ✓"},
		{"await ctx.note(f.name + (await ctx.readFile(f, 'utf8')).length)", text, "notes.txt6"},
	} {
		r := newPicker(t, pick+c.body, c.path)
		r.run()
		if r.failed() != "" || len(r.h.notes) != 1 || r.h.notes[0].Text != c.want {
			t.Errorf("%s: notes %v, failed %q, want %q", c.body, r.h.notes, r.failed(), c.want)
		}
	}

	// What it reads goes into a relayed message as protobuf's JSON has bytes.
	r := newPicker(t, pick+"await ctx.sock.relayMessage('g', { imageMessage: { JPEGThumbnail: await ctx.readFile(f) } })", path)
	r.run()
	if r.failed() != "" || len(r.b.sent) != 1 || !strings.Contains(r.b.sent[0].Text, `"aGn/AA=="`) {
		t.Fatalf("sent %+v, failed %q", r.b.sent, r.failed())
	}
}

func TestReadFileRefuses(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "cover.jpg")
	if err := os.WriteFile(path, []byte("\xff"), 0o600); err != nil {
		t.Fatal(err)
	}
	was := maxRead
	maxRead = 1 << 20
	defer func() { maxRead = was }()
	big := filepath.Join(dir, "big.mp4")
	if err := os.WriteFile(big, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(big, maxRead+1); err != nil {
		t.Fatal(err)
	}
	// The system's own words for a missing file.
	_, err := os.Open(filepath.Join(dir, "gone.jpg"))
	notExist := pathless(err).Error()
	const pick = "const f = await ctx.sock.pickFile('x');\n"
	for _, c := range []struct{ body, path, want string }{
		{"await ctx.readFile('/etc/passwd')", path, "give a file from sock.pickFile()"},
		{"await ctx.readFile({ a: { Path: '/etc/passwd' } })", path, "give a file from sock.pickFile()"},
		{pick + "await ctx.readFile(f, 'hex')", path, `"base64" or "utf8"`},
		{pick + "await ctx.readFile(f, 'utf8')", path, "isn't UTF-8"},
		{pick + "await ctx.readFile(f)", big, "couldn't read big.mp4: it's over 1 MB"},
		{pick + "await ctx.readFile(f)", filepath.Join(dir, "gone.jpg"), "couldn't read gone.jpg: " + notExist},
	} {
		r := newPicker(t, c.body, c.path)
		r.run()
		if got := r.failed(); !strings.Contains(got, c.want) || strings.Contains(got, dir) {
			t.Errorf("%s: %q, want %q without the path", c.body, got, c.want)
		}
	}
}

// A file that changes after it's picked is no longer the one the user chose.
func TestReadFileChanged(t *testing.T) {
	dir := t.TempDir()
	path, other := filepath.Join(dir, "cover.jpg"), filepath.Join(dir, "other.jpg")
	at := time.Now().Add(-time.Hour)
	for name, change := range map[string]func() error{
		"written":    func() error { return os.WriteFile(path, []byte("secret"), 0o600) },
		"moved over": func() error { return os.Rename(other, path) },
	} {
		// As long and as old as each other: only which file it is differs.
		for _, p := range []string{path, other} {
			if err := os.WriteFile(p, []byte("hi"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Chtimes(p, at, at); err != nil {
				t.Fatal(err)
			}
		}
		r := newPicker(t, "const f = await ctx.sock.pickFile('x'); await ctx.readFile(f)", path)
		r.c.Host.(*pickHost).picked = func() {
			if err := change(); err != nil {
				t.Fatal(err)
			}
		}
		r.run()
		if got := r.failed(); !strings.Contains(got, "couldn't read cover.jpg: it changed since it was picked") {
			t.Errorf("%s: %q", name, got)
		}
	}
}

// A read of a run that has ended reads nothing.
func TestReadFileStopped(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "cover.jpg")
	if err := os.WriteFile(path, []byte("hi"), 0o600); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	f := &file{Name: "cover.jpg", a: model.Attachment{Path: path}, picked: fi}
	if _, err := readPicked(ctx, f, ""); !errors.Is(err, errStopped) {
		t.Errorf("read %v, want %v", err, errStopped)
	}
}
