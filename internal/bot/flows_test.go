package bot

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

func (f *fake) SendNewSticker(chat string, webp []byte, _ *model.StickerSound, _ *model.Message) *model.Message {
	return f.Send(chat, model.Draft{Text: "sticker " + string(webp[8:12])})
}
func (f *fake) MediaData(string, string) []byte { return f.photo }

// flowsDir has the flows this project shares as files, to import.
const flowsDir = "../../docs/flows/"

// shared reads one of them.
func shared(t *testing.T, file string) Shared {
	t.Helper()
	d, err := os.ReadFile(flowsDir + file)
	if err != nil {
		t.Fatal(err)
	}
	flows, skipped, err := ReadFlows(d)
	if err != nil || len(flows) != 1 || len(skipped) > 0 {
		t.Fatalf("%s: %d flows, %v, %v", file, len(flows), skipped, err)
	}
	return flows[0]
}

// ready is the flow with a title, from its file, connected and on.
func ready(t *testing.T, title string) *rig {
	t.Helper()
	x := shared(t, FlowFile(title))
	for i := range x.Flow.Blocks {
		if b := &x.Flow.Blocks[i]; b.Kind == DoSend && b.To == ToChosen {
			b.Chat = "board@g.us" // the user's to choose
		}
	}
	r := startFlow(t, x.Flow)
	r.f.info = &model.ChatInfo{IsGroup: true, Members: []model.Member{{ID: "me@lid", Name: "Me Myself", Me: true, Admin: true},
		{ID: "22@lid", Name: "Budi Santoso"}, {ID: "33@lid", Name: "Sari"}}}
	return r
}

// gives writes a text, and waits for the next n messages it sends.
func (r *rig) gives(text string, n int) []string {
	r.t.Helper()
	was := len(r.f.sent)
	r.says("g@g.us", text)
	r.wait("answer to "+text, func() bool { return len(r.f.sent) >= was+n })
	r.settle()
	for _, l := range r.b.Log(r.b.List()[0].ID) {
		if l.Bad {
			r.t.Errorf("%s: %s", text, l.Text)
		}
	}
	return r.texts()[was:]
}

// presses answers the message sent in to, as a button does.
func (r *rig) presses(to int, label, who, name string) string {
	r.t.Helper()
	was := len(r.f.sent)
	r.n++
	r.gets(&model.Message{ID: "press" + strconv.Itoa(r.n), ChatID: "g@g.us", Text: label, Time: time.Now(), Sender: name, SenderID: who,
		Quote: &model.Quote{ID: "sent" + string(rune('a'+to))}})
	r.wait("answer to "+label, func() bool { return len(r.f.sent) > was })
	r.settle()
	return r.texts()[was]
}

// roll makes a fresh conversation: a chat is answered 10 times a minute.
func (r *rig) roll() {
	l := r.b.live[r.b.List()[0].ID]
	clear(l.recent)
}

func like(t *testing.T, got, want string) {
	t.Helper()
	if !regexp.MustCompile("(?s)" + want).MatchString(got) {
		t.Errorf("it says %q, not like %q", got, want)
	}
}

// TestReadyFlows: each file can run once imported, says nothing it can't fill
// in, and begins with what it says to try. The zip has them all.
func TestReadyFlows(t *testing.T) {
	d, err := os.ReadFile(flowsDir + "all-flows.zip")
	if err != nil {
		t.Fatal(err)
	}
	all, skipped, err := ReadFlows(d)
	files, _ := filepath.Glob(flowsDir + "*" + FlowExt)
	if err != nil || len(skipped) > 0 || len(all) != len(files) || len(all) < 28 {
		t.Fatalf("%d flows in the zip and %d files, %v, %v", len(all), len(files), skipped, err)
	}
	for _, x := range all {
		alone := shared(t, FlowFile(x.Name))
		a, _ := json.Marshal(alone)
		if b, _ := json.Marshal(x); string(a) != string(b) {
			t.Errorf("%s: the zip has another", x.Name)
		}
		if err := x.Flow.check(BlockName); err != nil && !strings.Contains(err.Error(), "choose a chat") {
			t.Errorf("%s: %v", x.Name, err)
		}
		about, try, ok := strings.Cut(x.About, " Try: ")
		if about == "" {
			t.Errorf("%s: says nothing", x.Name)
		}
		var raw struct{ Links []Link }
		file, _ := os.ReadFile(flowsDir + FlowFile(x.Name))
		if json.Unmarshal(file, &raw); len(raw.Links) != len(x.Flow.Links) {
			t.Errorf("%s: a wire goes wrong", x.Name)
		}
		led := map[int]bool{}
		for _, l := range x.Flow.Links {
			led[l.To] = true
		}
		tried := !ok
		for i := range x.Flow.Blocks {
			b := &x.Flow.Blocks[i]
			if !b.Starts() && !led[b.ID] {
				t.Errorf("%s: nothing leads to block %d", x.Name, b.ID)
			}
			tried = tried || b.Kind == OnMessage && b.Rule().Matches(try) != nil
			for _, s := range append(b.Lines, b.Text) {
				for _, n := range Names(s) {
					if b.Kind != DoCode && !Known(n) && !slices.ContainsFunc(x.Flow.Blocks, func(o Block) bool { return o.Saves() == n || o.SetsVar(n) }) {
						t.Errorf("%s: nothing gives {%s}", x.Name, n)
					}
				}
			}
		}
		if !tried {
			t.Errorf("%s: no start takes %q", x.Name, try)
		}
	}
}

func TestReadyFortunes(t *testing.T) {
	r := ready(t, "Cek khodam")
	first := r.gives(".cekkhodam", 1)[0]
	like(t, first, `Khodam \*Budi\* adalah.*\*.+\*$`)
	for range 4 {
		if again := r.gives("/khodam", 1)[0]; again != first {
			t.Errorf("the khodam changed from %q to %q", first, again)
		}
	}
	r = ready(t, "Cek apa saja")
	like(t, r.gives(".cek", 1)[0], "^Cek apa")
	for range 8 {
		like(t, r.gives(".cek ganteng banget", 1)[0], `Tingkat \*ganteng banget\* Budi: \*(100|\d\d?)%\*\n\S+`)
	}
	r = ready(t, "Kerang ajaib")
	like(t, r.gives(".kerang apakah aku kaya?", 1)[0], `^🐚 .+\.$`)
	r = ready(t, "Kapankah")
	like(t, r.gives(".kapan aku kaya", 1)[0], `Kapan aku kaya\?\n\n\*\d+ \w+ lagi\.\*`)
	r = ready(t, "Cek jodoh")
	a, b := r.gives(".jodoh Budi & Sari Dewi", 1)[0], r.gives(".jodoh sari dewi dan budi", 1)[0]
	like(t, a, `^Budi ❤️ Sari Dewi\n\n\*\d+%\*`)
	if _, x, _ := strings.Cut(a, "\n"); !strings.HasSuffix(b, x) {
		t.Errorf("%q and %q", a, b)
	}
	like(t, r.gives(".jodoh Budi", 1)[0], "^Tulis dua nama")
	r = ready(t, "Hilih and friends")
	for in, want := range map[string]string{".hilih Jangan marah dong, Eka": "^Jingin mirih ding, Iki$", ".alay sapa aku": "^54p4 4kU$", ".balik abc 🍒": "^🍒 cba$",
		".spoiler Dia | tukang": "^Dia \u200e+\ntukang$", ".hilih": "^Tulis teksnya", ".spoiler x": "^Tulis teksnya"} {
		like(t, r.gives(in, 1)[0], want)
	}
	r = ready(t, "Gombal and pantun")
	like(t, r.gives(".pantun", 1)[0], "^[^\n]+\n[^\n]+\n[^\n]+\n[^\n]+$")
	like(t, r.gives(".bucin", 1)[0], "^[^\n]+$")
	r = ready(t, "Fun menu")
	r.gives(".menu", 1)
	for _, row := range []string{"Cek khodam", "Gombalan", "Pantun", "Hoki hari ini", "Lempar dadu"} {
		like(t, r.presses(1, row, "22@lid", "Budi Santoso"), map[bool]string{true: `Hoki Budi hari ini: \*\d+%`, false: `^\*` + row + `\* untuk Budi:\n\n.+`}[row[0] == 'H'])
	}
}

func TestReadyGames(t *testing.T) {
	r := ready(t, "Truth or dare")
	r.gives(".tod", 1)
	like(t, r.presses(1, "Dare", "22@lid", "Budi"), `\*Dare\* untuk @22\n\n.+`)

	r = ready(t, "Suit")
	r.gives(".suit", 1)
	won := 0
	for range 30 {
		r.roll()
		s := r.presses(1, "✊ Batu", "22@lid", "Budi")
		if strings.Contains(s, "Kamu menang") {
			won++
			like(t, s, `aku \*Gunting\*.*Total menang: `+strconv.Itoa(won)+"$")
		} else {
			like(t, s, `aku \*Kertas\*\.\nAku menang|aku juga \*Batu\*`)
		}
	}
	// Someone else who presses has wins of their own.
	for range 30 {
		r.roll()
		if s := r.presses(1, "✊ Batu", "33@lid", "Sari"); strings.Contains(s, "Kamu menang") {
			like(t, s, "Total menang: 1$")
			break
		}
	}

	r = ready(t, "Tebak angka")
	like(t, r.gives(".tebakangka", 1)[0], "1 sampai 100")
	lo, hi, tries := 1, 100, 0
	for {
		n := (lo + hi) / 2
		tries++
		s := r.gives(strconv.Itoa(n), 1)[0]
		if strings.Contains(s, "Benar") {
			like(t, s, `angkanya \*`+strconv.Itoa(n)+`\*! Kamu menebak `+strconv.Itoa(tries)+" kali")
			break
		}
		if strings.Contains(s, "terlalu besar") {
			hi = n - 1
		} else {
			like(t, s, "terlalu kecil")
			lo = n + 1
		}
		if lo > hi {
			t.Fatal("it cheats")
		}
	}

	r = ready(t, "Tebak-tebakan")
	like(t, r.gives(".tebak", 1)[0], "Kesempatan 1 dari 3")
	like(t, r.gives("tidak tahu", 1)[0], "Kesempatan 2 dari 3")
	like(t, r.gives("nyerah", 1)[0], "Kesempatan 3 dari 3")
	like(t, r.gives("apa ya", 1)[0], `^Jawabannya \*\w+\*`)
	answers := map[string]string{"kaya": "beruang", "naik": "umur", "leher": "botol", "gigi": "sisir", "ringan": "balon", "ditunggu": "besok", "dibeli": "piring"}
	q := r.gives(".tebak", 1)[0]
	for word, a := range answers {
		if strings.Contains(q, word) {
			like(t, r.gives("Hmm, "+a, 1)[0], `Betul, \*`+a)
		}
	}

	r = ready(t, "Kuis matematika")
	sum := regexp.MustCompile(`\*(\d+) (\S+) (\d+)\*`)
	for i := range 3 {
		m := sum.FindStringSubmatch(r.gives(".math", 1)[0])
		a, _ := strconv.Atoi(m[1])
		b, _ := strconv.Atoi(m[3])
		n := map[string]int{"+": a + b, "-": a - b, "×": a * b}[m[2]]
		like(t, r.gives(strconv.Itoa(n), 1)[0], `Skormu sekarang \*`+strconv.Itoa(10*(i+1)))
	}
	r.gives(".math", 1)
	like(t, r.gives("9999", 1)[0], `Belum tepat\. \d+ \S+ \d+ = \*-?\d+\*`)

	r = ready(t, "Slot")
	coins := 0
	for range 60 {
		r.roll()
		s := r.gives(".slot", 1)[0]
		m := regexp.MustCompile(`\| (\S+) \| (\S+) \| (\S+) \|`).FindStringSubmatch(s)
		switch {
		case m[1] == m[2] && m[2] == m[3]:
			coins += 100
		case m[1] == m[2] || m[2] == m[3] || m[1] == m[3]:
			coins += 10
		default:
			coins -= 5
		}
		like(t, s, `Budi: \*`+strconv.Itoa(coins)+`\*$`)
	}
}

func TestReadyTicTacToe(t *testing.T) {
	for range 6 {
		r := ready(t, "Tic-tac-toe")
		s := r.gives(".ttt", 1)[0]
		for turn := 0; strings.Contains(s, "Tulis angka"); turn++ {
			// The first free one, which a bot that blocks survives.
			for i := 1; i <= 9; i++ {
				if strings.Contains(s, strconv.Itoa(i)+"\ufe0f\u20e3") {
					r.roll()
					s = r.gives(strconv.Itoa(i), 1)[0]
					break
				}
			}
			if x, o := strings.Count(s, "❌"), strings.Count(s, "⭕"); turn > 5 || x < o {
				t.Fatalf("%d moves to %d: %q", x, o, s)
			}
		}
		like(t, s, "menang!|Seri!")
	}
	// A taken place changes nothing.
	r := ready(t, "Tic-tac-toe")
	r.gives(".ttt", 1)
	a := r.gives("1", 1)[0]
	if b := r.gives("1", 1)[0]; a != b {
		t.Errorf("from %q to %q", a, b)
	}
}

func TestReadyWallet(t *testing.T) {
	r := ready(t, "Dompet RPG")
	like(t, r.gives(".dompet", 1)[0], "masih kosong")
	s := r.gives(".kerja", 1)[0]
	like(t, s, `dan dapat \*Rp(\d+) ribu\*\.\nUangmu: Rp(\d+) ribu$`)
	like(t, r.gives(".kerja", 1)[0], "sudah kerja hari ini")
	purse := regexp.MustCompile(`Rp(-?\d+) ribu\*?$`)
	money, _ := strconv.Atoi(purse.FindStringSubmatch(s)[1])
	got := regexp.MustCompile(`\*Rp(\d+) ribu\*`)
	for i := range 40 {
		r.roll()
		s := r.gives([]string{".mancing", ".ngepet"}[i%2], 1)[0]
		if m := got.FindStringSubmatch(s); m != nil {
			n, _ := strconv.Atoi(m[1])
			if strings.Contains(s, "didenda") {
				n = -n
			}
			money += n
			like(t, s, "Uangmu: Rp"+strconv.Itoa(money)+" ribu$")
		} else {
			like(t, s, "sandal")
		}
	}
	r.roll()
	like(t, r.gives(".dompet", 1)[0], `\*Rp`+strconv.Itoa(money)+` ribu\*$`)
}

func TestReadyGroups(t *testing.T) {
	r := ready(t, "Anti group links")
	for i := range 3 {
		s := r.gives("gabung https://chat.whatsapp.com/AbC123 ya", 1)[0]
		if i < 2 {
			like(t, s, `@22, jangan.*\*`+strconv.Itoa(i+1)+`\* dari 3`)
		} else {
			like(t, s, "dikeluarkan")
		}
	}
	del := "delete gabung https://chat.whatsapp.com/AbC123 ya"
	if want := []string{del, del, del, "group 22@lid"}; !slices.Equal(r.f.did, want) {
		t.Errorf("did %q", r.f.did)
	}
	r.f.did = nil
	r.f.info.Members[1].Admin = true
	n := len(r.f.sent)
	r.says("g@g.us", "https://chat.whatsapp.com/AbC123")
	time.Sleep(300 * time.Millisecond)
	if r.settle(); len(r.f.sent) != n || len(r.f.did) > 0 {
		t.Errorf("an admin's link: %q, did %q", r.texts()[n:], r.f.did)
	}

	r = ready(t, "Tag all")
	for _, text := range []string{".tagall kumpul", ".hidetag kumpul"} {
		n := len(r.f.sent)
		r.gets(&model.Message{ID: "mine" + text, ChatID: "g@g.us", FromMe: true, Text: text, Time: time.Now().Add(time.Second)})
		r.wait(text, func() bool { return len(r.f.sent) > n })
		if d := r.f.sent[n]; !slices.Equal(d.Mentions, []string{"22@lid", "33@lid"}) || strings.Contains(d.Text, "@22") != (text[1] == 't') {
			t.Errorf("%s: %+v", text, d)
		}
	}
	r.says("g@g.us", ".tagall spam")
	if time.Sleep(50 * time.Millisecond); len(r.f.sent) != 2 {
		t.Error("anyone can tag all")
	}

	r = ready(t, "Siapa di grup ini")
	like(t, r.gives(".siapa paling ganteng", 1)[0], `Yang paling ganteng adalah\.\.\. @(me|22|33)!`)
	r.gives(".jadian", 1)
	if d := r.f.sent[1]; len(d.Mentions) != 2 || d.Mentions[0] == d.Mentions[1] {
		t.Errorf("%+v", d)
	}
	r = ready(t, "Absen")
	r.gives(".absen", 1)
	like(t, r.gives(".absen", 1)[0], `1\. Budi Santoso\n\nBelum`)

	r = ready(t, "Menfess")
	r.says("rina", ".menfess semangat {name}!")
	r.wait("both", func() bool { return len(r.f.sent) == 2 })
	like(t, r.texts()[0], `^💌 \*Menfess\*\n\nsemangat \{name\}!$`)

	r = ready(t, "Welcome and goodbye")
	r.f.evs = append(r.f.evs, model.MessageEvent{New: true, Msg: &model.Message{ID: "j", ChatID: "g@g.us", Kind: model.KindSystem, Time: time.Now().Add(time.Second),
		Moved: &model.MembersMoved{IDs: []string{"44@lid"}, Names: []string{"Ayu"}}}})
	r.wait("a welcome", func() bool { return len(r.f.sent) == 1 })
	like(t, r.texts()[0], "Selamat datang @44 di")
}

func TestReadyStickers(t *testing.T) {
	r := ready(t, "Photo to sticker")
	like(t, r.gives(".s", 1)[0], "foto|balas")
	r.f.photo = onePixel
	r.gets(&model.Message{ID: "photo", ChatID: "rina", Text: ".sticker", Media: model.MediaImage, Time: time.Now(), Sender: "Budi", SenderID: "22@lid"})
	r.wait("a sticker", func() bool { return len(r.f.sent) == 2 })
	like(t, r.texts()[1], "^sticker WEBP$")
}

// onePixel is a GIF.
var onePixel = []byte("GIF89a\x01\x00\x01\x00\x80\x00\x00\xff\xff\xff\x00\x00\x00,\x00\x00\x00\x00\x01\x00\x01\x00\x00\x02\x02D\x01\x00;")

type pages map[string]string

func (p pages) RoundTrip(q *http.Request) (*http.Response, error) {
	for k, v := range p {
		if strings.Contains(q.URL.String(), k) {
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(v)), Header: http.Header{}, Request: q}, nil
		}
	}
	return &http.Response{StatusCode: 404, Status: "404 Not Found", Body: io.NopCloser(strings.NewReader("")), Header: http.Header{}, Request: q}, nil
}

func TestReadyWeb(t *testing.T) {
	was := webClient
	t.Cleanup(func() { webClient = was })
	webClient = &http.Client{Transport: pages{
		"autogempa":         `{"Infogempa":{"gempa":{"Tanggal":"23 Des 2026","Jam":"10:00:00 WIB","Magnitude":"5.1","Kedalaman":"10 km","Wilayah":"Laut Jawa","Potensi":"Tidak berpotensi tsunami"}}}`,
		"city=Bandung+Kota": `{"data":{"timings":{"Fajr":"04:10","Dhuhr":"11:50","Asr":"15:15","Maghrib":"18:05","Isha":"19:20"}}}`,
		"wttr.in/Surabaya":  `{"current_condition":[{"temp_C":"31","FeelsLikeC":"35","humidity":"60","windspeedKmph":"9","lang_id":[{"value":"Cerah"}],"weatherDesc":[{"value":"Sunny"}]}]}`,
		"gsrsearch=nasi":    `{"query":{"pages":[{"extract":"Nasi goreng adalah..."}]}}`,
	}}
	for _, c := range [][3]string{
		{"Gempa terkini", ".gempa", `Gempa M 5\.1.*Laut Jawa.*Sumber: BMKG`},
		{"Jadwal sholat", ".sholat Bandung Kota", `sholat Bandung Kota.*Subuh: \*04:10\*.*Isya: \*19:20\*$`},
		{"Cuaca", ".cuaca Surabaya", `Cuaca di Surabaya\*\n\nCerah\n🌡️ 31°C, terasa 35°C.*9 km/jam$`},
		{"Wikipedia", ".wiki nasi goreng", `📖 Nasi goreng adalah`},
	} {
		like(t, ready(t, c[0]).gives(c[1], 1)[0], c[2])
	}
	// What isn't there takes the other way.
	r := ready(t, "Wikipedia")
	r.says("g@g.us", ".wiki qwxz")
	r.wait("an answer", func() bool { return len(r.f.sent) == 1 })
	like(t, r.texts()[0], "Tidak ada artikel tentang qwxz")
}

// TestPick picks among a text's lines, and between two numbers.
func TestPick(t *testing.T) {
	got := map[string]bool{}
	for range 200 {
		vars := map[string]string{"x": "a\nb"}
		b := Block{Kind: DoSet, Save: "v", How: SetPick, Text: " {x} \n\n two\\nlines \nc"}
		b.Decide(vars, nil, time.Now())
		got[vars["v"]] = true
		for text, in := range map[string][2]int{"1 to 6": {1, 6}, "6-1": {1, 6}, "3": {1, 3}, "": {1, 1}} {
			if n := between(text); n < in[0] || n > in[1] {
				t.Fatalf("%d of %q", n, text)
			}
		}
	}
	if len(got) != 3 || !got["a\nb"] || !got["two\nlines"] || !got["c"] {
		t.Errorf("%v", got)
	}
}
