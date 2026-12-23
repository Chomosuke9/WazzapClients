package bot

import (
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// kora is the assistant (docs/flows/kora-asisten-pintar.flow.json), with the
// sites it reads made up.
func kora(t *testing.T) *rig {
	was := webClient
	t.Cleanup(func() { webClient = was })
	webClient = &http.Client{Transport: pages{
		"search?name=Yogyakarta": `{"results":[{"name":"Yogyakarta","latitude":-7.8,"longitude":110.36,"country":"Indonesia","country_code":"ID"}]}`,
		"search?name=Atlantis":   `{"generationtime_ms":0.1}`,
		"latitude=-7.8&longitude=110.36": `{"current":{"time":"2026-12-23T17:15","temperature_2m":23.4,"apparent_temperature":27.4,"weather_code":51},"hourly":{"precipitation_probability":[` +
			strings.TrimSuffix(strings.Repeat("80,", 72), ",") + `]},"daily":{"weather_code":[61,95,1],"temperature_2m_max":[29,30,31],"temperature_2m_min":[20,21,22],"precipitation_probability_max":[80,80,20]}}`,
		"latest/USD":         `{"rates":{"IDR":16000.5}}`,
		"gsrsearch=Soekarno": `{"query":{"pages":[{"extract":"Soekarno adalah presiden pertama."}]}}`,
	}}
	r := startFlow(t, shared(t, "kora-asisten-pintar.flow.json").Flow)
	t.Cleanup(func() {
		for _, l := range r.b.Log(r.b.List()[0].ID) {
			if l.Bad && !strings.Contains(l.Text, "results.0") {
				t.Errorf("%s", l.Text)
			}
		}
	})
	return r
}

// writes is says, by the flow's clock.
func (r *rig) writes(chat, text string) {
	r.n++
	r.gets(&model.Message{ID: "kora" + strconv.Itoa(r.n), ChatID: chat, Text: text, Time: r.b.now().Add(time.Millisecond), Sender: "Budi Santoso", SenderID: "22@lid"})
}

// tells writes in a private chat, and gives what comes back.
func (r *rig) tells(text string) string {
	r.t.Helper()
	was := len(r.f.sent)
	r.writes("rina", text)
	r.wait("answer to "+text, func() bool { return len(r.f.sent) > was })
	r.settle()
	return r.texts()[was]
}

// silent checks that a message is left alone.
func (r *rig) silent(chat, text string) {
	r.t.Helper()
	was := len(r.f.sent)
	r.writes(chat, text)
	for range 30 {
		time.Sleep(10 * time.Millisecond)
		r.settle()
	}
	if len(r.f.sent) != was {
		r.t.Errorf("%q was answered: %q", text, r.texts()[was:])
	}
}

// quiet settles until nothing more happens by itself: a code that just ended
// has the run go on only with the next poll.
func (r *rig) quiet() {
	for range 3 {
		if r.settle(); len(r.b.flows.parked) > 0 {
			return
		}
	}
}

// passes lets time go by until n more messages were sent.
func (r *rig) passes(most time.Duration, n int) []string {
	r.t.Helper()
	was, now := len(r.f.sent), r.b.now()
	end := now.Add(most)
	r.b.now = func() time.Time { return now }
	for range 4000 {
		r.quiet()
		if len(r.f.sent) >= was+n && len(r.b.flows.parked) == 0 {
			return r.texts()[was:]
		}
		if len(r.b.flows.parked) == 0 {
			next := r.b.nextTime()
			if next.IsZero() || next.After(end) {
				r.t.Fatalf("nothing came until %v; log %v", end, r.b.Log(r.b.List()[0].ID))
			}
			now = next.Add(time.Millisecond)
			r.b.due()
		}
		time.Sleep(time.Millisecond)
	}
	r.t.Fatalf("only %q came", r.texts()[was:])
	return nil
}

func TestKoraTalk(t *testing.T) {
	r := kora(t)
	for _, c := range [][2]string{
		{"kora makan siang 25rb, parkir 2 ribu sama kopi 18k", `Makan siang.*Rp25\.000.*Parkir.*Rp2\.000.*Kopi.*Rp18\.000.*Total \*Rp45\.000\*`},
		{"bensin lima puluh ribu", `Bensin.*Rp50\.000.*bulan ini Rp95\.000`}, // it's still listening
		{"eh 40rb", `bensin jadi \*Rp40\.000`},
		{"batasi jajan 50rb sebulan", `Batas makan.*86%.*Sisa Rp7\.000`},
		{"batal", `Kuhapus: bensin Rp40\.000`},
		{"beli kado 150rb", `sosial`},
		{"itu hiburan", `kado masuk \*hiburan`},
		{"kado 10rb", `_hiburan_`}, // learned
		{"pengeluaran bulan ini", `Keluar   \*Rp205\.000.*hiburan\n▰.*78%.*Terbesar: kado Rp150\.000`},
		{"gajian 5jt", `\+Rp5\.000\.000`},
		{"ingat ya, motorku di parkiran lantai 3", `motormu di parkiran lantai 3`},
		{"motorku dimana ya?", `Motormu di parkiran lantai 3`},
		{"motorku di lantai 5", `lantai 5.*sebelumnya: motormu di parkiran`},
		{"ingat ulang tahun ibu itu 12 maret", "Kuingat"},
		{"berapa hari lagi ulang tahun ibu?", `(hari lagi|Hari ini).*12 Maret`},
		{"240rb dibagi 4 orang tambah 10%", `= \*Rp66\.000\*`},
		{"kalau dibagi 5?", `= \*Rp13\.200\*`},
		{"diskon 20% dari 350rb", `= \*Rp280\.000\*`},
		{"2 + 3 * 4", `= \*14\*`},
		{"belanja telur, sabun, kopi", `\(0/3\)`},
		{"sudah beli telur dan kopi", `telur, kopi\. Tinggal 1 lagi:\n• sabun`},
		{"besok hujan nggak di Jogja?", `Cuaca Yogyakarta besok.*Bawa payung: kemungkinan hujan 80%.*kuingat sebagai kotamu`},
		{"lusa?", `Cuaca Yogyakarta lusa.*20%`},
		{"cuaca di Atlantis", `tidak dapat cuaca untuk “Atlantis”`},
		{"100 dolar berapa rupiah", `100 USD = \*Rp1\.600\.050\*`},
		{"siapa Soekarno?", `📖 Soekarno adalah presiden pertama`},
		{"panggil aku Bos", `\*Bos\*`},
		{"makasih ya", `.`},
		{"pake {name} 5rb", `\{name\}`}, // what they write isn't filled in
		{"ringkasan", `Bos!.*Cuaca Yogyakarta hari ini`},
	} {
		like(t, r.tells(c[0]), c[1])
	}
	// Three requests in one message.
	like(t, r.tells("makan 20rb terus ingatkan aku besok jam 5 sore jemput adik dan besok hujan nggak?"), `Makan .*Rp20\.000.*\*jemput adik\*\n🗓️ besok jam 17\.00.*Cuaca Yogyakarta besok`)
	// What makes no sense ends the talk, and what follows isn't for Kora.
	r.silent("rina", "eh nanti kita jadi nonton?")
	r.silent("rina", "makan siang 25rb")
	like(t, r.tells("kora apa yang kamu ingat"), `motormu di lantai 5\n• ulang tahun ibu`)
}

func TestKoraMenu(t *testing.T) {
	r := kora(t)
	like(t, r.tells("Kora"), `Budi! Aku Kora`)
	like(t, r.tells("Pengeluaran hari ini"), `Belum ada catatan`)
	// In a group it answers who calls, once.
	like(t, r.gives("kora 5 x 5", 1)[0], `= \*25\*`)
	r.silent("g@g.us", "6 x 6")
}

func TestKoraReminders(t *testing.T) {
	r := kora(t)
	like(t, r.tells("kora ingetin gw 3 hari lagi jam 9 bayar listrik"), `\*bayar listrik\*\n.*jam 09\.00 \(\d hari lagi\)`)
	like(t, r.tells("ingatkan minum obat"), `minum obat” kapan`)
	like(t, r.tells("2 jam lagi"), `\*minum obat\*.*\(2 jam lagi\)`)
	like(t, r.tells("pengingatku apa aja"), `1\. minum obat.*2\. bayar listrik`)
	r.restart() // all of it is kept
	// The talk ends, and it keeps time.
	got := r.passes(3*time.Hour, 1)
	like(t, got[0], `Budi, waktunya minum obat!`)
	// The code's clock stood still while the talk waited for more.
	if d := r.b.now().Sub(time.Now()); d < 2*time.Hour-2*time.Minute || d > 2*time.Hour+12*time.Minute {
		t.Errorf("it came after %v", d)
	}
	got = r.passes(4*24*time.Hour, 1)
	like(t, got[0], `waktunya bayar listrik!`)
	if n := len(r.f.ix); n != 1 || len(r.f.ix[0].Buttons) != 3 {
		t.Fatalf("%d with buttons", n)
	}
	// Later, and then done.
	like(t, r.tells("😴 10 menit lagi"), `10 menit lagi kuingatkan: bayar listrik`)
	like(t, r.passes(time.Hour, 1)[0], `waktunya bayar listrik!`)
	like(t, r.tells("✅ Sudah"), `Mantap|Beres|Keren`)
	if len(r.b.flows.waits) > 3 { // the buttons, which can be pressed again
		t.Errorf("%d runs wait", len(r.b.flows.waits))
	}
}

// TestKoraDaily: one that comes every day goes on, and before the flow has
// run too long by itself Kora asks for a press.
func TestKoraDaily(t *testing.T) {
	r := kora(t)
	like(t, r.tells("kora tiap hari jam 9 malam ingatkan aku minum vitamin"), `tiap hari jam 21\.00`)
	r.silent("rina", "hmm oke lah")
	pressed := 0
	for day := 0; day < 9; day++ {
		s := r.passes(30*24*time.Hour, 1)[0] // the code's clock is behind after a press
		if strings.Contains(s, "Masih ada pengingat") {
			like(t, r.tells("👍 Jaga terus"), "kujaga terus")
			pressed++
			continue
		}
		like(t, s, `waktunya minum vitamin!.*Berikutnya`)
		if strings.Contains(s, "Tekan salah satu") {
			like(t, r.tells("✅ Sudah"), `Mantap|Beres|Keren`)
			pressed++
		}
	}
	if pressed == 0 || pressed > 5 {
		t.Errorf("pressed %d times in 9 days", pressed)
	}
	for _, l := range r.b.Log(r.b.List()[0].ID) {
		if strings.Contains(l.Text, "led back to itself") {
			t.Error(l.Text)
		}
	}
	// A new talk takes over: nothing comes twice.
	r.tells("kora hapus semua pengingat")
	r.tells("ingatkan 30 menit lagi angkat jemuran")
	r.silent("rina", "sip lah bro")
	like(t, r.tells("kora eh 20 menit lagi aja"), `Kuubah`)
	r.silent("rina", "sip lah bro")
	like(t, r.passes(time.Hour, 1)[0], "angkat jemuran")
	was, end := len(r.f.sent), r.b.now().Add(2*time.Hour)
	r.b.now = func() time.Time { return end }
	r.b.due()
	for range 50 {
		time.Sleep(5 * time.Millisecond)
		r.settle()
		r.b.due()
	}
	if len(r.f.sent) != was {
		t.Errorf("and then %q", r.texts()[was:])
	}
}
