package main

import (
	"fmt"
	"math/rand/v2"
	"strings"
)

// What the crowd says, in the mix of lengths, emojis and answers of a busy
// Indonesian group.

var (
	first   = []string{"Andi", "Budi", "Citra", "Dewi", "Eko", "Fajar", "Gita", "Hadi", "Indah", "Joko", "Kartika", "Lina", "Maya", "Nanda", "Oki", "Putri", "Rian", "Sari", "Tono", "Umi", "Vina", "Wahyu", "Yudi", "Zahra", "Bagas", "Dimas", "Rara", "Tegar", "Ayu", "Galih", "Nisa", "Reza"}
	last    = []string{"Kantor", "RT 05", "Futsal", "Kampus"}
	answers = []string{"setuju", "wkwkwk", "nah ini", "masa sih?", "gas", "iya betul", "kok bisa 😂", "nanti dulu deh", "serius?", "mantap", "aku ikut", "udah basi ah", "siap", "haha kena kamu"}
	calls   = []string{"ikut nggak?", "kemana aja nih?", "tolong cek ya", "gimana menurutmu?", "jangan diem aja 😂", "giliranmu"}
	hello   = []string{"P", "halo", "bro", "eh", "misi", "lagi apa?", "woi", "sibuk nggak?", "", "", "", ""}
	private = []string{
		"file yang kemarin udah kekirim belum?", "nanti malam jadi kan?", "pinjam charger dong", "udah makan?",
		"aku otw, %d menit lagi sampai", "totalnya jadi %d ribu ya", "tolong ingetin aku jam %d", "ada titipan buat kamu nih",
		"barusan hujan deras banget di sini 🌧️", "kamu lihat grup nggak? rame banget", "besok masuk jam berapa?",
		"tadi aku telepon kok nggak diangkat", "makasih ya kemarin 🙏", "nomor antrianku %d, masih lama", "wkwkwk baru sadar aku",
		"jadi gini ceritanya, tadi pagi aku berangkat lebih awal karena takut macet, eh malah jalannya kosong dan aku sampai sejam lebih cepat. Akhirnya nunggu sendirian sambil ngopi.",
		"filmnya bagus, harus nonton", "paketnya udah sampai 📦", "ok", "sip 👍",
	}
	group = []string{
		"pagi semua ☀️", "siapa yang mau pesan makan siang?", "nasi padang %d bungkus ya", "jadwal futsal digeser ke jam %d",
		"ada yang lihat kunci motor?", "iuran bulan ini %d ribu, transfer ke bendahara", "WKWKWKWK", "hujan nih, yang di luar hati-hati",
		"link rapatnya mana?", "udah mulai dari tadi woi", "skor sekarang %d-1 😭", "siapa yang belum absen?", "wifi mati lagi",
		"besok libur nggak sih?", "fix ya jam %d", "aku nggak ikut, lagi di luar kota", "rame amat ini grup", "tes", "parkiran penuh, geser ke belakang",
		"pengumuman: kumpul di lobi jam %d, jangan telat, bawa kartu identitas dan perlengkapan masing-masing. Yang berhalangan kabari ketua kelompok paling lambat malam ini.",
		"ada diskon kopi 50%% ☕", "aku lagi di jalan", "gas lah", "siapa adminnya sih", "😂😂😂",
	}
)

func pick(r *rand.Rand, list []string) string { return list[r.IntN(len(list))] }

// nameOf is the name of the nth person; the first 32 have a first name only.
func nameOf(i int) string {
	n := first[i%len(first)]
	if k := i / len(first); k > 0 {
		n += " " + last[(k-1)%len(last)]
	}
	return n
}

func fill(r *rand.Rand, s string) string {
	for i := range s {
		if s[i] == '%' {
			if s[i+1] == 'd' {
				return fmt.Sprintf(s, 1+r.IntN(23))
			}
			return strings.ReplaceAll(s, "%%", "%")
		}
	}
	return s
}

func privateText(r *rand.Rand) string {
	h := pick(r, hello)
	if h != "" {
		h += " "
	}
	return h + fill(r, pick(r, private))
}

func groupText(r *rand.Rand) string { return fill(r, pick(r, group)) }
