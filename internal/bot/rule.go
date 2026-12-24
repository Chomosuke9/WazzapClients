// Package bot runs the Bot builder's bots (docs/bots.md): rules, which do
// a list of steps when a message says something, flows, which are blocks
// connected to each other (flow.go, flowrun.go), and scripts, which are
// JavaScript written as for Baileys (package usercmd runs them). It wraps
// the Backend, so it goes on without a window, and knows nothing of Gio.
//
// Like the Backend, it's used from the UI goroutine only: what a script
// asks for, and a rule's waits, come back to it in Poll.
package bot

import (
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/chomosuke9/wazzapclients/internal/model"
	"github.com/chomosuke9/wazzapclients/internal/usercmd"
)

// Bot is one of the user's bots: a rule, a flow, or a script when both are
// nil.
type Bot struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	On   bool   `json:"on,omitempty"`
	Rule *Rule  `json:"rule,omitempty"`
	Flow *Flow  `json:"flow,omitempty"`
	// Source is a script's code, and Path the file it was imported from,
	// "" for one written here.
	Source string `json:"source,omitempty"`
	Path   string `json:"path,omitempty"`
}

// Match is how a rule reads a message.
type Match string

const (
	Contains Match = "contains" // the text has the words somewhere
	Exact    Match = "exact"    // it's just the words
	Starts   Match = "starts"   // it starts with them
	Command  Match = "command"  // its first word is one, and what follows are its {args}
	Regex    Match = "regex"    // a regular expression (Go's)
	Any      Match = "any"      // every message
)

// Where is which chats a rule is for.
type Where string

const (
	Everywhere Where = ""
	Private    Where = "private"
	Groups     Where = "groups"
	Chosen     Where = "chosen" // Rule.Chats
)

// From is whose messages a rule reads.
type From string

const (
	Others   From = ""
	Everyone From = "everyone"
	Me       From = "me"
)

// Rule is a bot without code.
type Rule struct {
	Match Match `json:"match"`
	// Words are what it looks for: any of them will do.
	Words []string `json:"words,omitempty"`
	Case  bool     `json:"case,omitempty"` // capitals matter
	Where Where    `json:"where,omitempty"`
	Chats []string `json:"chats,omitempty"`
	From  From     `json:"from,omitempty"`
	// Cooldown is how many seconds it rests in a chat after it ran there.
	Cooldown int    `json:"cooldown,omitempty"`
	Steps    []Step `json:"steps"`
}

// StepKind is what a step does.
type StepKind string

const (
	Reply    StepKind = "reply" // quotes the message
	Send     StepKind = "send"
	React    StepKind = "react"   // Text is the emoji
	File     StepKind = "file"    // Path, with Text under it
	Snippet  StepKind = "snippet" // the saved message ID
	Wait     StepKind = "wait"    // Seconds, showing "typing…"
	MarkRead StepKind = "read"
	Code     StepKind = "code" // Text is JavaScript, given ctx
)

// Kinds are the steps, in the order a menu offers them.
var Kinds = []StepKind{Reply, Send, React, File, Snippet, Wait, MarkRead, Code}

// Step is one thing a rule does.
type Step struct {
	Kind    StepKind `json:"kind"`
	Text    string   `json:"text,omitempty"`
	Path    string   `json:"path,omitempty"`
	ID      int64    `json:"id,omitempty"`
	Seconds int      `json:"seconds,omitempty"`
}

// MaxWait is the longest a Wait may be, in seconds, and MaxCooldown the
// longest rest.
const (
	MaxWait     = 3600
	MaxCooldown = 7 * 24 * 3600
	// maxArgs is how many {arg1}, {arg2}… are filled in.
	maxArgs = 9
)

// Check says what's missing in a bot, or nil when it can run.
func (b *Bot) Check() error {
	if strings.TrimSpace(b.Name) == "" {
		return errors.New("Give it a name.")
	}
	if b.Flow != nil {
		return b.Flow.check(BlockName)
	}
	if b.Rule == nil {
		return usercmd.CheckBot(b.Source)
	}
	return b.Rule.check()
}

func (r *Rule) check() error {
	if r.Match != Any && len(r.words()) == 0 {
		return errors.New("Write what the message should say.")
	}
	if r.Match == Regex {
		for _, w := range r.words() {
			if _, err := r.regex(w); err != nil {
				return fmt.Errorf("That pattern doesn't work: %s.", strings.TrimPrefix(err.Error(), "error parsing regexp: "))
			}
		}
	}
	if r.Where == Chosen && len(r.Chats) == 0 {
		return errors.New("Choose a chat.")
	}
	if len(r.Steps) == 0 {
		return errors.New("Add something for it to do.")
	}
	for i, s := range r.Steps {
		if err := s.check(); err != nil {
			return fmt.Errorf("Step %d: %w", i+1, err)
		}
	}
	return nil
}

func (s *Step) check() error {
	empty := strings.TrimSpace(s.Text) == ""
	switch s.Kind {
	case Reply, Send:
		if empty {
			return errors.New("write the message.")
		}
	case React:
		if empty {
			return errors.New("choose an emoji.")
		}
	case File:
		if s.Path == "" {
			return errors.New("choose a file.")
		}
	case Snippet:
		if s.ID == 0 {
			return errors.New("choose a snippet.")
		}
	case Wait:
		if s.Seconds < 1 || s.Seconds > MaxWait {
			return fmt.Errorf("wait 1 to %d seconds.", MaxWait)
		}
	case Code:
		return usercmd.CheckBot(s.Text)
	case MarkRead:
	default:
		return errors.New("this version doesn't know that step.")
	}
	return nil
}

func (r *Rule) words() []string {
	var out []string
	for _, w := range r.Words {
		if w = strings.TrimSpace(w); w != "" {
			out = append(out, w)
		}
	}
	return out
}

func (r *Rule) regex(w string) (*regexp.Regexp, error) {
	if !r.Case {
		w = "(?i)" + w
	}
	return regexp.Compile(w)
}

// Hit is what matched in a message: the words found, and what's given
// after them.
type Hit struct {
	Match string
	Args  []string
	Rest  string // Args as typed
}

// Matches reads a message's text. It's nil when the rule isn't for it.
func (r *Rule) Matches(text string) *Hit {
	text = strings.TrimSpace(text)
	if r.Match == Any {
		return after("", text)
	}
	if text == "" {
		return nil
	}
	for _, w := range r.words() {
		switch r.Match {
		case Exact:
			if r.same(text, w) {
				return after(text, "")
			}
		case Starts:
			if n := r.prefix(text, w); n > 0 {
				return after(text[:n], text[n:])
			}
		case Command:
			first, rest := text, ""
			if i := strings.IndexFunc(text, func(c rune) bool { return c == ' ' || c == '\n' || c == '\t' }); i >= 0 {
				first, rest = text[:i], text[i:]
			}
			if r.same(first, w) {
				return after(first, rest)
			}
		case Regex:
			re, err := r.regex(w)
			if err != nil {
				continue
			}
			if m := re.FindStringSubmatch(text); m != nil {
				return &Hit{Match: m[0], Args: m[1:], Rest: strings.Join(m[1:], " ")}
			}
		default:
			for i := range text {
				if n := r.prefix(text[i:], w); n > 0 {
					return after(text[i:i+n], text[i+n:])
				}
			}
		}
	}
	return nil
}

func after(match, rest string) *Hit {
	rest = strings.TrimSpace(rest)
	return &Hit{Match: match, Args: strings.Fields(rest), Rest: rest}
}

func (r *Rule) same(a, b string) bool { return a == b || !r.Case && strings.EqualFold(a, b) }

// prefix is how many bytes of text say w at its start, 0 for none. The
// two can differ in length, as capitals can take other bytes.
func (r *Rule) prefix(text, w string) int {
	if r.Case {
		if strings.HasPrefix(text, w) {
			return len(w)
		}
		return 0
	}
	left := len([]rune(w))
	for i := range text {
		if left == 0 {
			text = text[:i]
			break
		}
		left--
	}
	if left == 0 && strings.EqualFold(text, w) {
		return len(text)
	}
	return 0
}

// Sample is what a step's {variables} are filled from.
type Sample struct {
	Text       string
	Sender     string // the name
	SenderUser string // what @ mentions them with
	Chat, Me   string
	Now        time.Time
}

// Variables are the {names} a rule's texts may have, besides a snippet's.
var Variables = []struct{ Name, Doc string }{
	{"name", "who wrote"}, {"mention", "who wrote, as an @mention"}, {"text", "the whole message"},
	{"args", "what follows the words"}, {"arg1", "its first word (arg2, arg3…)"}, {"match", "the words found"},
	{"chat", "the chat"}, {"time", "the time"}, {"date", "the date"}, {"greeting", "Good morning…"},
}

// Values are the variables' values.
func (h *Hit) Values(s Sample) map[string]string {
	v := model.SnippetValues(s.Sender, s.Chat, s.Me, s.Text, s.Now)
	v["text"], v["args"], v["match"], v["sender"] = s.Text, h.Rest, h.Match, s.Sender
	v["mention"] = "@" + s.SenderUser
	for i := range maxArgs {
		a := ""
		if i < len(h.Args) {
			a = h.Args[i]
		}
		v["arg"+strconv.Itoa(i+1)] = a
	}
	return v
}

// Example is a bot to start from.
type Example struct {
	Title, Doc string
	Bot        Bot
}

// Examples are what the Bot builder offers.
var Examples = []Example{
	{"Shop menu", "A flow with a list to pick from, a question and a counter", Bot{Name: "Shop menu", Flow: exampleShop}},
	{"Menu", "Answers !menu with what your bot can do", Bot{Name: "Menu", Rule: &Rule{Match: Command, Words: []string{"!menu", "!help"},
		Steps: []Step{{Kind: React, Text: "👋"}, {Kind: Reply, Text: "{greeting}, {first}! Here's what I can do:\n\n- *!menu* shows this\n- *!ping* checks that I'm here"}}}}},
	{"Price list", "Answers whoever asks for the price in a private chat, once an hour", Bot{Name: "Price list", Rule: &Rule{Match: Contains,
		Words: []string{"price", "how much"}, Where: Private, Cooldown: 3600,
		Steps: []Step{{Kind: MarkRead}, {Kind: Wait, Seconds: 2}, {Kind: Reply, Text: "Hi {first}! Our prices:\n\n1. Small: $5\n2. Large: $8\n\nWhich one would you like?"}}}}},
	{"Calculator", "A rule with a step of JavaScript: !calc 12*3", Bot{Name: "Calculator", Rule: &Rule{Match: Command, Words: []string{"!calc"},
		Steps: []Step{{Kind: Code, Text: "const sum = ctx.args.join(\" \");\nif (!/^[\\d\\s.+*\\/()-]+$/.test(sum)) return ctx.reply(\"Numbers only, please.\");\nawait ctx.reply(sum + \" = \" + eval(sum));"}}}}},
	{"Commands in JavaScript", "The bot helper: commands, patterns and what it remembers", Bot{Name: "commands.js", Source: exampleHelper}},
	{"Baileys bot", "Code as you'd write it for Baileys", Bot{Name: "baileys.js", Source: exampleBaileys}},
}

// exampleShop answers menu with a list, and takes the order. The editor
// places its blocks.
var exampleShop = &Flow{
	Blocks: []Block{
		{ID: 1, Kind: OnMessage, Match: Command, Lines: []string{"menu", "!menu"}},
		{ID: 2, Kind: DoInteractive, Unit: 2, Message: NewInteractive(&model.InteractiveDraft{Type: model.IxTypeList, Body: "{greeting}, {first}! What would you like?",
			Footer: "Open every day, 9 to 5",
			List: model.IxButton{Kind: model.IxSingleSelect, Label: "See the menu", Sections: []model.ListSection{{Title: "Drinks", Rows: []model.ListRow{
				{Title: "Coffee", Description: "$3"}, {Title: "Tea", Description: "$2"}, {Title: "Something else"}}}}}})},
		{ID: 3, Kind: DoAsk, Text: "How many cups?", Save: "cups", Want: WantNumber, Unit: 1},
		{ID: 4, Kind: DoSet, Save: "orders", Text: "1", How: SetAdd, Keep: KeepPerson},
		{ID: 5, Kind: DoSend, Text: "{cups} × {button}, coming up! That's order {orders} from you.", Quote: true},
		{ID: 6, Kind: DoSend, Text: "Tell me what you'd like, and I'll see what we have."},
	},
	Links: []Link{{1, 0, 2}, {2, 0, 3}, {2, 1, 3}, {2, 2, 6}, {3, 0, 4}, {4, 0, 5}},
}

// NewScript is what a new script starts with.
const NewScript = `// What this bot does when someone writes. docs/bots.md has everything.
bot.command("ping", async (ctx) => {
  await ctx.reply("pong");
});
`

const exampleHelper = `// Commands start with ! or . (change it with bot.prefix).
bot.command(["ping", "p"], (ctx) => ctx.reply("pong 🏓"));

// !count remembers, in the bot's own folder.
bot.command("count", (ctx) => {
  const n = db.get(ctx.sender.id, 0) + 1;
  db.set(ctx.sender.id, n);
  return ctx.reply(ctx.sender.name + ", you've asked " + n + " times.");
});

// !fact gets one from the web.
bot.command("fact", async (ctx) => {
  await ctx.typing();
  const res = await fetch("https://uselessfacts.jsph.pl/api/v2/facts/random");
  await ctx.reply((await res.json()).text);
});

// !sticker makes one of the picture it's written under.
bot.command("sticker", async (ctx) => {
  if (ctx.message.media !== "image") return ctx.reply("Send it under a picture.");
  await ctx.send({ sticker: await ctx.download() });
});

// Any message that fits a pattern.
bot.hears(/^good (morning|night)/i, (ctx) => ctx.react(ctx.match[1].toLowerCase() === "night" ? "🌙" : "☀️"));
`

const exampleBaileys = `import makeWASocket, { useMultiFileAuthState, DisconnectReason } from "baileys";

async function start() {
  // This account is linked already, so there's no QR code to scan.
  const { state, saveCreds } = await useMultiFileAuthState("auth");
  const sock = makeWASocket({ auth: state });
  sock.ev.on("creds.update", saveCreds);

  sock.ev.on("connection.update", ({ connection, lastDisconnect }) => {
    if (connection === "open") console.log("Connected as", sock.user.name);
    if (connection === "close" && lastDisconnect?.error?.output?.statusCode !== DisconnectReason.loggedOut) start();
  });

  sock.ev.on("messages.upsert", async ({ messages, type }) => {
    if (type !== "notify") return;
    for (const m of messages) {
      if (m.key.fromMe) continue;
      const text = m.message?.conversation ?? m.message?.extendedTextMessage?.text ?? "";
      if (text === "!hello") {
        await sock.sendMessage(m.key.remoteJid, { text: "Hello " + m.pushName + "!" }, { quoted: m });
      }
    }
  });
}

start();
`

// fileName is a bot's name as its script's file.
func fileName(b *Bot) string {
	if b.Path != "" {
		return filepath.Base(b.Path)
	}
	return b.Name
}
