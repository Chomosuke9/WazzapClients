package ui

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/chomosuke9/wazzapclients/internal/bot"
	"github.com/chomosuke9/wazzapclients/internal/filepick"
)

// picks makes the file dialog answer with paths, and Downloads a folder of
// the test's own, which it returns.
func picks(t *testing.T, paths *[]string) string {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	old := openFiles
	t.Cleanup(func() { openFiles = old })
	openFiles = func(string, bool, ...filepick.Filter) ([]string, error) { return *paths, nil }
	return filepath.Join(home, "Downloads")
}

// shut closes the editor.
func (ft *flowTest) shut() {
	ft.t.Helper()
	ft.btn("flow:close")
	ft.rest()
	if ft.u.dialog.kind != dialogNone {
		ft.t.Fatal("the editor didn't close")
	}
}

// TestFlowImport imports the zip of the flows in docs/flows, looks at each and
// tries it, exports them all, and imports that.
func TestFlowImport(t *testing.T) {
	paths := []string{"../../docs/flows/all-flows.zip"}
	downloads := picks(t, &paths)
	ft := newFlowTest(t)
	ft.shut()
	had := len(ft.u.bots.List())
	settingRowByKey(t, ft.u, "bot:import:flow").run()
	ft.until("asked", func() bool { return ft.u.dialog.kind == dialogConfirm })
	if d := &ft.u.dialog; d.agreement == "" || !strings.Contains(d.body, "run JavaScript") || !strings.Contains(d.body, "remove people from groups") {
		t.Fatalf("it asks %q", d.body)
	}
	ft.rest()
	ft.btn("dialog:1")
	if len(ft.u.bots.List()) != had {
		t.Fatal("imported without agreeing")
	}
	ft.btn("dialog:agreement")
	ft.btn("dialog:1")
	ft.rest()
	list := ft.u.bots.List()[had:]
	if len(list) < 28 || ft.u.dialog.kind != dialogNone {
		t.Fatalf("%d flows", len(list))
	}
	for _, x := range list {
		if x.On {
			t.Errorf("%s is on", x.Name)
		}
		ft.u.openBot(*x)
		ft.frame()
		f := ft.u.dialog.flow
		if f == nil || len(f.blocks) != len(x.Flow.Blocks) || f.stacked() {
			t.Fatalf("%s didn't open", x.Name)
		}
		for _, b := range f.blocks {
			if s := f.problem(b); s != "" && s != "Choose a chat" {
				t.Errorf("%s: %s: %s", x.Name, flowSpecs[b.kind].name, s)
			}
			f.choose(b.id)
			ft.frame() // its form, whose fields write nothing of their own
		}
		if f.changed() {
			t.Errorf("%s: looking at it changed it", x.Name)
		}
		ft.shut()
	}

	settingRowByKey(t, ft.u, "bot:export").run()
	zip := filepath.Join(downloads, "flows.zip")
	ft.until("exported", func() bool { return strings.Contains(ft.u.toastMsg.text, "flows.zip") })
	flows, skipped, err := readFlows(zip)
	if err != nil || len(skipped) > 0 || len(flows) != len(list) {
		t.Fatalf("%d flows, %v, %v", len(flows), skipped, err)
	}
	paths = []string{zip}
	n := len(ft.u.bots.List())
	settingRowByKey(t, ft.u, "bot:import:flow").run()
	ft.until("asked again", func() bool { return ft.u.dialog.kind == dialogConfirm })
	ft.rest()
	ft.btn("dialog:agreement")
	ft.btn("dialog:1")
	ft.rest()
	if len(ft.u.bots.List()) != n || !strings.Contains(ft.u.toastMsg.text, "Already here") {
		t.Fatalf("%d of %d: %s", len(ft.u.bots.List()), n, ft.u.toastMsg.text)
	}
}

// TestFlowExport exports the flow in the editor and imports it, which opens
// it, off. A file whose blocks have no places is laid out.
func TestFlowExport(t *testing.T) {
	var paths []string
	downloads := picks(t, &paths)
	ft := newFlowTest(t)
	ft.f.name.SetText("Toko: menu & harga")
	n := len(ft.f.blocks)
	ft.btn("flow:export")
	ft.until("exported", func() bool { return strings.Contains(ft.u.toastMsg.text, "toko-menu-harga.flow.json") })
	path := filepath.Join(downloads, "toko-menu-harga.flow.json")
	ft.shut()

	bad := filepath.Join(t.TempDir(), "package.json")
	flat := filepath.Join(t.TempDir(), "flat.json")
	if err := os.WriteFile(bad, []byte(`{"name":"x"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(flat, []byte(`{"wazzapFlow":1,"name":"Flat","blocks":[{"id":1,"kind":"message","match":"command","lines":[".a"]},{"id":2,"kind":"send","text":"a"}],"links":[{"from":1,"to":2}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, x := range []struct {
		paths []string
		name  string
		n     int
	}{{[]string{path, bad}, "Toko: menu & harga", n}, {[]string{flat}, "Flat", 2}} {
		paths = x.paths
		settingRowByKey(t, ft.u, "bot:import:flow").run()
		ft.until("asked", func() bool { return ft.u.dialog.kind == dialogConfirm })
		if len(paths) > 1 && !strings.Contains(ft.u.botNote, "package.json") {
			t.Errorf("the note says %q", ft.u.botNote)
		}
		ft.rest()
		if ft.u.dialog.agreement != "" {
			ft.btn("dialog:agreement")
		}
		ft.btn("dialog:1")
		ft.until("opened", func() bool { return ft.u.dialog.kind == dialogFlow })
		ft.rest()
		f := ft.u.dialog.flow
		if f.name.Text() != x.name || len(f.blocks) != x.n || f.on || f.id == "" || f.stacked() || f.changed() {
			t.Fatalf("%s: %d blocks, on %v, changed %v", f.name.Text(), len(f.blocks), f.on, f.changed())
		}
		ft.shut()
	}

	// Nothing that can be read: it says why, and asks nothing.
	paths = []string{bad}
	settingRowByKey(t, ft.u, "bot:import:flow").run()
	ft.u.botNote = ""
	ft.until("said why", func() bool { return strings.Contains(ft.u.botNote, "isn't a flow") })
	if ft.u.dialog.isOpen() || !slices.ContainsFunc(ft.u.bots.List(), func(b *bot.Bot) bool { return b.Name == "Flat" }) {
		t.Fatal("it asked")
	}
}
