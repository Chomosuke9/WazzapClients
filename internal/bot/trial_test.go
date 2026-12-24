package bot

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// tryCode runs code as Try it does, and says what became of it.
func tryCode(t *testing.T, tr *Trial, src string) (vars map[string]string, notes []string, err error) {
	t.Helper()
	fs, ended := make(chan func(), 64), false
	tr.Chat = model.Chat{ID: "try", Name: "Rina"}
	tr.Do = func(work func() func()) { go func() { fs <- work() }() }
	tr.Note = func(s string, _ bool) { notes = append(notes, s) }
	tr.Show = func(m *model.Message) { notes = append(notes, "sent "+m.Text) }
	vars = map[string]string{"text": "hi"}
	tr.Run(&Block{Kind: DoCode, Text: src, Save: "out"}, vars, &model.Message{ID: "in", ChatID: "try", Sender: "Rina", Text: "hi"},
		func(_ int, e error) { err, ended = e, true })
	for end := time.After(10 * time.Second); !ended; {
		select {
		case f := <-fs:
			f()
		case <-end:
			t.Fatalf("%s: goes on", src)
		}
	}
	return vars, notes, err
}

// TestTrial calls everything sock has: what isn't for a trial fails, and
// nothing reaches for the account that isn't there.
func TestTrial(t *testing.T) {
	tr := &Trial{Me: "Budi"}
	defer tr.Close()
	vars, notes, err := tryCode(t, tr, `
		const me = ctx.key, id = ctx.chat.id, done = [];
		for (const c of [{ text: "a" }, { poll: { name: "q", values: ["x", "y"] } }, { react: { text: "👍", key: me } }, { delete: me },
			{ forward: me }, { pin: me }, { contacts: ["try"] }, { image: Buffer.from("x"), caption: "c" }, { edit: me, text: "z" }, { sticker: me }])
			await sock.sendMessage(id, c).then(() => done.push(Object.keys(c)[0]), () => {});
		const s = await sock.sendMessage(id, { text: "b" }, { quoted: me });
		await sock.sendMessage(id, { edit: s.key, text: "bb" });
		await ctx.typing(); await ctx.read();
		await sock.relayMessage(id, { conversation: "raw" });
		// What the script makes itself: an upload, an encrypted answer, a pack.
		const webp = Buffer.from("UklGRhIAAABXRUJQVlA4TAYAAAAvQWxvAGs=", "base64");
		for (const c of [{ image: Buffer.from("x"), contextInfo: { isForwarded: true } }, { eventResponse: { key: me, response: "going" } },
			{ stickerPack: { name: "n", publisher: "p", cover: webp, stickers: [{ data: webp }] } }]) await sock.sendMessage(id, c);
		let refused = 0;
		for (const k in sock) {
			if (typeof sock[k] !== "function" || ["sendMessage", "relayMessage", "uploadMedia", "readMessages", "sendPresenceUpdate", "groupMetadata"].includes(k)) continue;
			try { await Promise.race([sock[k](id, id, id), sleep(300)]); } catch (e) { if (/Try it/.test(e.message)) refused++; }
		}
		return done.join() + " " + (refused >= 15 || refused);`)
	if err != nil || vars["out"] != "text,poll,react,delete,forward,pin,contacts,image true" {
		t.Errorf("%q, %v\n%s", vars["out"], err, strings.Join(notes, "\n"))
	}
}

// TestTrialKeeps starts from what the bot remembers, and doesn't change it.
func TestTrialKeeps(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "db.json")
	if err := os.WriteFile(file, []byte(`{"n":4}`), 0o600); err != nil {
		t.Fatal(err)
	}
	tr := &Trial{Dir: dir}
	const src = `db.set("n", db.get("n", 0) + 1); return db.get("n")`
	for _, want := range []string{"5", "6"} {
		if vars, _, err := tryCode(t, tr, src); err != nil || vars["out"] != want {
			t.Errorf("%q, %v, want %s", vars["out"], err, want)
		}
	}
	data := tr.data
	tr.Close()
	if _, err := os.Stat(data); err == nil {
		t.Error("its folder is still there")
	}
	if s, _ := os.ReadFile(file); string(s) != `{"n":4}` {
		t.Errorf("the bot's own holds %s", s)
	}
}
