package usercmd

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dlclark/regexp2/v2"

	"github.com/chomosuke9/wazzapclients/internal/command"
	"github.com/chomosuke9/wazzapclients/internal/model"
	"github.com/chomosuke9/wazzapclients/internal/protojs"
)

// botHost runs work on goroutines, and what it gives on the test's.
type botHost struct {
	testHost
	fs chan func()
}

func (h *botHost) Do(work func() func()) { go func() { h.fs <- work() }() }

type botBackend struct {
	testBackend
	files    []model.Attachment
	stickers [][]byte
	typing   string
	picture  []byte
}

func (b *botBackend) SendFile(chat string, a model.Attachment, d model.Draft) *model.Message {
	b.files = append(b.files, a)
	b.sent = append(b.sent, d)
	return &model.Message{ID: "f", ChatID: chat, FromMe: true}
}
func (b *botBackend) SendNewSticker(chat string, webp []byte, _ *model.StickerSound, _ *model.Message) *model.Message {
	b.stickers = append(b.stickers, webp)
	return &model.Message{ID: "s", ChatID: chat, FromMe: true}
}
func (b *botBackend) ReportTyping(chat string)        { b.typing = chat }
func (b *botBackend) MediaData(string, string) []byte { return b.picture }
func (b *botBackend) MessagePayload(string, string) (string, error) {
	return "{\n  \"extendedTextMessage\":  {\n    \"text\": \"hi\",\n    \"contextInfo\": {\n      \"mentionedJID\": [\"1@lid\"]\n    }\n  }\n}", nil
}

type botTest struct {
	t     *testing.T
	h     *botHost
	b     *botBackend
	bot   *Bot
	dir   string
	mu    sync.Mutex
	log   []string
	ended bool
	err   error
}

func startBot(t *testing.T, src string, set ...func(*BotOptions)) *botTest {
	t.Helper()
	bt := &botTest{t: t, h: &botHost{fs: make(chan func(), 100)}, b: &botBackend{}, dir: t.TempDir()}
	o := BotOptions{ID: "x", Name: "test.js", Source: src, Dir: bt.dir, Data: bt.dir, Now: time.Now,
		Context: &command.Context{Backend: bt.b, Host: bt.h, Input: "test"},
		Log: func(s string, bad bool) {
			bt.mu.Lock()
			defer bt.mu.Unlock()
			if bad {
				s = "! " + s
			}
			bt.log = append(bt.log, s)
		},
		Mine:  func(string) {},
		Ended: func(err error) { bt.ended, bt.err = true, err }}
	for _, f := range set {
		f(&o)
	}
	bt.bot = StartBot(o)
	t.Cleanup(bt.bot.Stop)
	return bt
}

func (bt *botTest) wait(what string, ok func() bool) {
	bt.t.Helper()
	end := time.After(5 * time.Second)
	for !ok() {
		select {
		case f := <-bt.h.fs:
			f()
		case <-time.After(5 * time.Millisecond):
		case <-end:
			bt.t.Fatalf("no %s; log %q, sent %v, ended %v %v", what, bt.log, bt.b.sent, bt.ended, bt.err)
		}
	}
}

func (bt *botTest) logged(s string) func() bool {
	return func() bool {
		bt.mu.Lock()
		defer bt.mu.Unlock()
		return slices.Contains(bt.log, s)
	}
}

func (bt *botTest) says(text string) {
	bt.bot.Messages("messages.upsert", "notify", &model.Message{ID: "m" + text, ChatID: "g@g.us", SenderID: "22@lid", Sender: "~Budi", Text: text, Time: time.Now()})
}

// A bot written for Baileys: import lines, makeWASocket, the events and
// the message's own fields.
func TestBaileysBot(t *testing.T) {
	bt := startBot(t, `import makeWASocket, { useMultiFileAuthState, DisconnectReason,
  getContentType as typeOf } from '@whiskeysockets/baileys'
import { Boom } from "@hapi/boom"
import P from 'pino'

async function start() {
  const { state, saveCreds } = await useMultiFileAuthState('auth')
  const sock = makeWASocket({ auth: state, logger: P({ level: 'silent' }), printQRInTerminal: true })
  sock.ev.on('creds.update', saveCreds)
  sock.ev.on('connection.update', ({ connection, lastDisconnect }) => {
    if (connection === 'close' && lastDisconnect?.error?.output?.statusCode !== DisconnectReason.loggedOut) start()
    console.log('connection', connection)
  })
  sock.ev.on('messages.upsert', async ({ messages, type }) => {
    const m = messages[0]
    if (type !== 'notify' || m.key.fromMe) return
    const text = m.message?.conversation || m.message?.extendedTextMessage?.text
    await sock.sendMessage(m.key.remoteJid, { text: [typeOf(m.message), text, m.pushName, m.message.extendedTextMessage.contextInfo.mentionedJid[0]].join(' ') }, { quoted: m })
  })
}
start()
`)
	bt.wait("listener", func() bool { return bt.bot.Wants("messages.upsert") })
	bt.bot.Connection(true)
	bt.wait("connection", bt.logged("connection open"))
	bt.bot.Connection(false) // it connects again, and hears each message once
	bt.bot.Connection(true)
	bt.says("hi")
	bt.wait("answer", func() bool { return len(bt.b.sent) > 0 })
	if got := bt.b.sent[0]; got.Text != "extendedTextMessage hi Budi 1@lid" || got.Reply == nil {
		t.Errorf("sent %+v", got)
	}
	bt.says("hi")
	bt.wait("second answer", func() bool { return len(bt.b.sent) > 1 })
	time.Sleep(20 * time.Millisecond)
	if len(bt.b.sent) != 2 {
		t.Errorf("answered %d times", len(bt.b.sent))
	}
}

// The bot helper, and errors: one in a handler is logged with its line and
// the bot goes on.
func TestBotHelper(t *testing.T) {
	bt := startBot(t, `bot.command("ping", async (ctx) => { await ctx.reply("pong " + ctx.args.join("+")) })
bot.hears(/^halo (\w+)/i, (ctx) => ctx.send("hai " + ctx.match[1]))
bot.command("bad", () => { nothing.here })
bot.command("worse", async () => { await sleep(1)
  throw new Error("later") })
bot.command("type", (ctx) => ctx.typing())`)
	bt.wait("listener", func() bool { return bt.bot.Wants("messages.upsert") })
	bt.says("!bad")
	bt.wait("error", bt.logged("! Line 3: ReferenceError: nothing is not defined"))
	bt.says(".worse")
	bt.wait("later error", bt.logged("! Line 5: later"))
	bt.says("!ping a  b")
	bt.says("Halo Budi")
	bt.wait("answers", func() bool { return len(bt.b.sent) == 2 })
	if bt.b.sent[0].Text != "pong a+b" || bt.b.sent[1].Text != "hai Budi" {
		t.Errorf("sent %v", bt.b.sent)
	}
	bt.says("!type")
	bt.wait("typing", func() bool { return bt.b.typing == "g@g.us" })
}

// What Node has: files, require of the bot's own files and node_modules,
// fetch, programs, Buffer, crypto, db and timers.
func TestBotNode(t *testing.T) {
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		d, _ := io.ReadAll(q.Body)
		w.Header().Set("X-Got", q.Header.Get("X-Give"))
		w.WriteHeader(201)
		_, _ = w.Write([]byte(`{"method":"` + q.Method + `","body":` + string(d) + `}`))
	}))
	defer web.Close()
	src := `const fs = require("node:fs"), path = require("path"), { helper } = require("./lib/helper"), pad = require("tiny-pad");
const eq = (a, b, what) => { if (JSON.stringify(a) !== JSON.stringify(b)) throw new Error(what + ": " + JSON.stringify(a)); };
eq(helper(2), 4, "helper"); eq(pad("a"), "[a]", "node_modules"); eq(require("./data.json").n, 7, "json");
fs.mkdirSync("a/b", { recursive: true }); fs.writeFileSync("a/b/c.txt", "héllo"); fs.appendFileSync(path.join(__dirname, "a", "b", "c.txt"), "!");
eq(await fs.promises.readFile("a/b/c.txt", "utf8"), "héllo!", "read"); eq(fs.readdirSync("a"), ["b"], "readdir");
eq(fs.statSync("a").isDirectory(), true, "stat");
try { fs.readFileSync("none"); eq(1, 2, "missing") } catch (e) { eq(e.code, "ENOENT", "code") }
fs.rmSync("a", { recursive: true, force: true }); eq(fs.existsSync("a"), false, "rm");
eq(path.resolve("/x/y", "../z"), path.sep === "/" ? "/x/z" : path.resolve("/x/z"), "resolve"); eq(path.extname("a/b.tar.gz"), ".gz", "ext"); eq(path.basename("/q/w.js", ".js"), "w", "base");
const r = await fetch("` + web.URL + `", { method: "post", headers: { "X-Give": "yes" }, body: JSON.stringify({ a: 1 }) });
eq([r.status, r.ok, r.headers.get("x-got"), await r.json()], [201, true, "yes", { method: "POST", body: { a: 1 } }], "fetch");
eq(Buffer.from("hi").toString("base64"), "aGk=", "buffer"); eq(atob("aGk="), "hi", "atob"); eq(new TextDecoder().decode(new TextEncoder().encode("é")), "é", "text");
eq(require("crypto").createHash("sha256").update("a").digest("hex").slice(0, 8), "ca978112", "hash"); eq(crypto.randomUUID().length, 36, "uuid");
db.set("n", { v: 1 }); eq(JSON.parse(fs.readFileSync("db.json", "utf8")), { n: { v: 1 } }, "db"); eq(db.get("x", 5), 5, "db default");
let n = 0; await new Promise((ok) => { const t = setInterval(() => { if (++n === 3) { clearInterval(t); ok(); } }, 1) }); eq(n, 3, "interval");
eq(new URL("https://a.b/c?d=e").searchParams.get("d"), "e", "url");
const m = await import("./lib/helper.js"); eq(m.helper(1), 2, "import()");
eq(require("util").format("%s-%d", "a", 1), "a-1", "format"); eq(structuredClone({ a: [new Date(0)] }).a[0].getTime(), 0, "clone");
process.on("uncaughtException", () => {}); eq(process.cwd(), __dirname, "cwd");
const { exec } = require("child_process"); eq((await require("util").promisify(exec)("echo hi")).stdout.trim(), "hi", "exec");
for (const m of ["fs/promises", "os", "events", "buffer", "url", "timers", "process", "node:fs"]) eq(!!require(m), true, m);
console.log("done"); process.exit(); console.log("never")`
	bt := startBot(t, src, func(o *BotOptions) {
		for name, s := range map[string]string{"lib/helper.js": "import path from 'path'\nexport const helper = (n) => n * 2\nexport default path", "node_modules/tiny-pad/package.json": `{"main":"m.js"}`,
			"node_modules/tiny-pad/m.js": `module.exports = s => "[" + s + "]"`, "data.json": `{"n":7}`} {
			p := filepath.Join(o.Dir, filepath.FromSlash(name))
			_ = os.MkdirAll(filepath.Dir(p), 0o755)
			_ = os.WriteFile(p, []byte(s), 0o644)
		}
	})
	bt.wait("end", func() bool { return bt.ended })
	if bt.err != nil || !slices.Equal(bt.log, []string{"done"}) {
		t.Errorf("ended %v, log %q", bt.err, bt.log)
	}
}

// Media made by the bot goes out as files and stickers; a message's comes
// in as a Buffer.
func TestBotMedia(t *testing.T) {
	bt := startBot(t, `const png = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==", "base64");
await sock.sendMessage("g", { image: png, caption: "pic" });
await sock.sendMessage("g", { document: Buffer.from("a,b"), fileName: "../t.csv", mimetype: "text/csv" });
await sock.sendMessage("g", { audio: Buffer.from("OggS" + "\0".repeat(20)), ptt: true });
await sock.sendMessage("g", { sticker: { url: "data:image/png;base64," + png.toString("base64") } });
await sock.sendMessage("g", { contacts: { displayName: "A", contacts: [{ vcard: "BEGIN:VCARD" }] } });
bot.on("message", async (ctx) => { const b = await ctx.download(); console.log(Buffer.isBuffer(b), b.length) });
try { await sock.sendMessage("g", { image: { url: "./missing.png" } }) } catch (e) { console.log("refused") }`)
	bt.wait("refusal", bt.logged("refused"))
	if len(bt.b.files) != 3 || filepath.Ext(bt.b.files[0].Path) != ".png" || filepath.Base(bt.b.files[1].Path) != "t.csv" ||
		bt.b.files[2].Media != model.MediaVoice || bt.b.files[2].Seconds != 1 || len(bt.b.stickers) != 1 {
		t.Fatalf("files %+v, %d stickers", bt.b.files, len(bt.b.stickers))
	}
	if s := bt.b.sent[len(bt.b.sent)-1].Text; !strings.Contains(s, `"contactMessage"`) {
		t.Errorf("contact sent as %s", s)
	}
	bt.b.picture = []byte("12345")
	bt.wait("listener", func() bool { return bt.bot.Wants("messages.upsert") })
	bt.bot.Messages("messages.upsert", "notify", &model.Message{ID: "p", ChatID: "c", Media: model.MediaImage})
	bt.wait("download", bt.logged("true 5"))
}

// A rule's code runs once, with ctx, and ends.
func TestBotStep(t *testing.T) {
	given := func(o *BotOptions) {
		o.Given, o.Args = &model.Message{ID: "m", ChatID: "c", Text: "!add 1 2"}, []string{"1", "2"}
	}
	bt := startBot(t, `await sleep(1); await ctx.reply(String(ctx.args.reduce((a, b) => a + Number(b), 0)))`, given)
	bt.wait("end", func() bool { return bt.ended })
	if bt.err != nil || len(bt.b.sent) != 1 || bt.b.sent[0].Text != "3" {
		t.Errorf("ended %v, sent %v", bt.err, bt.b.sent)
	}
	bt = startBot(t, "\nthrow new Error('no')", given)
	bt.wait("end", func() bool { return bt.ended })
	if bt.err == nil || bt.err.Error() != "Line 2: no" {
		t.Errorf("ended %v", bt.err)
	}
	bt = startBot(t, "await new Promise(() => {})", given)
	bt.wait("end", func() bool { return bt.ended })
	if bt.err == nil {
		t.Error("a promise that never settles ended well")
	}
}

func TestCheckBot(t *testing.T) {
	for src, want := range map[string]string{"let a = 1\nlet a = 2": "Line 2: Identifier 'a' has already been declared", "": "There's no code yet.",
		"import a from 'b'\nexport default async () => { await a() }": ""} {
		got := ""
		if err := CheckBot(src); err != nil {
			got = err.Error()
		}
		if got != want {
			t.Errorf("%q: %q, want %q", src, got, want)
		}
	}
}

func TestCamel(t *testing.T) {
	for s, want := range map[string]string{"mentionedJID": "mentionedJid", "URL": "url", "fileSHA256": "fileSha256", "JPEGThumbnail": "jpegThumbnail", "PTT": "ptt",
		"extendedTextMessage": "extendedTextMessage", "stanzaID": "stanzaId"} {
		if got := protojs.Spelled(s); got != want {
			t.Errorf("%s: %s, want %s", s, got, want)
		}
	}
}

// TestBotDocs checks that the code in docs/bots.md is read.
func TestBotDocs(t *testing.T) {
	file, err := os.ReadFile("../../docs/bots.md")
	if err != nil {
		t.Fatal(err)
	}
	d := strings.ReplaceAll(string(file), "\r\n", "\n") // a Windows checkout
	blocks := strings.Split(d, "```js\n")[1:]
	if len(blocks) < 3 {
		t.Fatal("no code there")
	}
	for _, b := range blocks {
		src, _, _ := strings.Cut(b, "```")
		if err := CheckBot(src); err != nil {
			t.Errorf("%v in\n%s", err, src)
		}
	}
	// Every module there is, but Baileys' own and what only colors text, which
	// the page has some of.
	mods := regexp.MustCompile(`\b(?:define|weak)\("([^"]+)"`)
	some := []string{"cfonts", "moment-timezone/moment-timezone", "moment/locale/id", "dotenv/config", "lowdb/node", "@cacheable/node-cache"}
	files, err := filepath.Glob("node/*.js")
	if err != nil || len(files) == 0 {
		t.Fatal("no modules", err)
	}
	for _, f := range files {
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range mods.FindAllStringSubmatch(string(src), -1) {
			if n := m[1]; !strings.Contains(n, "baileys") && !slices.Contains(some, n) && !strings.Contains(d, "`"+n+"`") {
				t.Errorf("the module %s isn't in the page", n)
			}
		}
	}

	// And every function of sock, in the section that says it has them all.
	_, list, _ := strings.Cut(d, "### Every function of `sock`")
	list, _, _ = strings.Cut(list, "\n### ")
	bt := startBot(t, `const s = require("baileys").default({}), l = new Set();
for (let p = s; p && p !== Object.prototype; p = Object.getPrototypeOf(p)) for (const k of Object.getOwnPropertyNames(p)) if (typeof s[k] === "function") l.add(k);
console.log([...l].join(" "));
console.log("listed");`)
	bt.wait("list", bt.logged("listed"))
	names := strings.Fields(bt.log[0])
	if len(names) < 150 {
		t.Fatalf("sock has only %q", names)
	}
	for _, n := range names {
		if !regexp.MustCompile("`" + n + "\\b").MatchString(list) {
			t.Errorf("sock.%s isn't in the page", n)
		}
	}
	for _, m := range regexp.MustCompile("`([a-z][A-Za-z0-9]+)[`(]").FindAllStringSubmatch(list, -1) {
		if !slices.Contains(names, m[1]) && !slices.Contains([]string{"await", "before", "type"}, m[1]) {
			t.Errorf("the page has sock.%s, which isn't there", m[1])
		}
	}
}

// TestBotRunaway stops a pattern that never ends and a script that fills the
// memory, without the app going with them.
func TestBotRunaway(t *testing.T) {
	wasTime, wasHeap := regexp2.DefaultMatchTimeout, maxHeap
	regexp2.DefaultMatchTimeout, maxHeap = 200*time.Millisecond, 48<<20
	defer func() { regexp2.DefaultMatchTimeout, maxHeap = wasTime, wasHeap }()
	given := func(o *BotOptions) { o.Given = &model.Message{ID: "m", ChatID: "c", Text: "x"} }
	for src, want := range map[string]string{
		// One goja can't give to Go's own regexp, for the lookahead.
		"/^(a+)+(?!b)$/.test('a'.repeat(40) + '!')":                                     "",
		"const all = []; while (true) all.push(new Array(1000).fill(all.length + 0.5))": errTooMuch.Error(),
	} {
		at := time.Now()
		bt := startBot(t, src, given)
		bt.wait("end", func() bool { return bt.ended })
		if bt.err == nil || !strings.Contains(bt.err.Error(), want) {
			t.Errorf("%s: ended with %v", src, bt.err)
		}
		if d := time.Since(at); d > 20*time.Second {
			t.Errorf("%s: took %v", src, d)
		}
	}
}

type ownBackend struct{ *botBackend }

func (ownBackend) Account() *model.Account {
	return &model.Account{ID: "628@s.whatsapp.net", LID: "1@lid", Name: "Me Myself"}
}

// You're the same person to a script whether you wrote on the phone, whose
// messages say who sent them, or here, whose don't.
func TestOwnSender(t *testing.T) {
	for _, sender := range []string{"", "1@lid"} {
		bt := startBot(t, `console.log(ctx.sender.id, ctx.sender.name, ctx.sender.me)`, func(o *BotOptions) {
			o.Context.Backend = ownBackend{&botBackend{}}
			o.Given = &model.Message{ID: "m", ChatID: "g@g.us", Text: ".hi", FromMe: true, SenderID: sender, Time: time.Now()}
		})
		bt.wait("sender", bt.logged("1@lid Me Myself true"))
	}
}
