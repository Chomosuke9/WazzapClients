# Build otomatis dan rilis

Workflow `.github/workflows/build.yml` berjalan pada setiap push branch, pull
request, push tag `v*`, dan melalui **Actions > Build and release > Run workflow**.
Pilihan manual tersedia setelah workflow masuk ke default branch.

Versi Go mengikuti `go.mod`. Kedua target menerapkan patch go-text
(`patches/apply.sh`), lalu menjalankan pemeriksaan format, `go mod verify`,
`go vet ./...`, `go test ./...`, dan `go build ./...` sebelum membangun aplikasi:

| File | Isi |
| --- | --- |
| `WazzapClients-Setup.exe` | Installer Windows (Inno Setup, `installer/wazzap.iss`) |
| `WazzapClients-windows-amd64.exe` | Aplikasi Windows portable, tanpa jendela console; juga file yang diunduh oleh tombol update |
| `WazzapClients-linux-amd64.tar.gz` | Paket Linux: executable dengan `install.sh` dan `uninstall.sh` (`installer/linux`) |
| `WazzapClients-linux-amd64` | Executable Linux; juga file yang diunduh oleh tombol update |
| `SHA256SUMS`, `SHA256SUMS.sig` | Checksum semua file di atas dan patch update rilis ini, dan tanda tangan ed25519-nya (hanya di release) |
| `LICENSE`, `THIRD_PARTY_NOTICES.md` | Lisensi aplikasi (MPL-2.0) dan lisensi semua software pihak ketiga di dalamnya (hanya di release) |

CI juga menjalankan `go run ./cmd/notices -check`, yang gagal kalau
`THIRD_PARTY_NOTICES.md` tidak lagi cocok dengan dependensi atau aset yang dibundel.
Jalankan `go run ./cmd/notices` setelah mengubah dependensi, lalu commit hasilnya.

Unduh hasil dari bagian **Artifacts** pada run yang berhasil. Artefak disimpan
selama 14 hari; aset yang sudah dilampirkan ke GitHub Release tetap tersimpan.

Linux dibangun di Ubuntu 22.04 dengan CGO serta dukungan X11/Wayland. Paket ini
bukan binary statis atau AppImage; komputer tujuan memerlukan lingkungan desktop
dan library runtime Gio (X11/Wayland, xkbcommon, EGL/GLES). Lihat
[dependensi Linux Gio](https://gioui.org/doc/install/linux). macOS, ARM64, dan
code signing Windows belum disediakan oleh workflow ini.

## Installer Windows

Installer memasang aplikasi untuk user yang sedang login saja, ke
`%LocalAppData%\Programs\WazzapClients`, tanpa meminta hak admin. Installer membuat
shortcut di Start Menu (opsional di Desktop), menyalin `LICENSE.txt` dan
`THIRD_PARTY_NOTICES.txt` ke folder aplikasi, dan mendaftarkan uninstaller di
**Settings > Apps**. Uninstaller menutup aplikasi, menghapus entri registry yang
dibuat aplikasi sendiri (notifikasi dan start at login), lalu menanyakan apakah
chat dan sesi WhatsApp (`%AppData%\WazzapClients`) ikut dihapus. Defaultnya tidak.

Untuk membangunnya secara lokal, pasang [Inno Setup 6](https://jrsoftware.org/isinfo.php),
build exe ke `bin/dist/WazzapClients-windows-amd64.exe`, lalu jalankan
`iscc /DAppVersion=0.10.0 installer\wazzap.iss`.

## Paket Linux

`WazzapClients-linux-amd64.tar.gz` berisi folder `WazzapClients/`: executable
`wazzapclients`, `install.sh`, `uninstall.sh`, file `.desktop`, ikon PNG, `LICENSE`, dan
`THIRD_PARTY_NOTICES.md`. Seperti installer Windows, `install.sh` memasang aplikasi
untuk user yang sedang login saja, tanpa root:

```sh
tar xf WazzapClients-linux-amd64.tar.gz
./WazzapClients/install.sh
```

| Path | Isi |
| --- | --- |
| `~/.local/share/WazzapClients/` | `wazzapclients`, `uninstall.sh`, lisensi |
| `~/.local/bin/wazzapclients` | Symlink ke executable |
| `~/.local/share/applications/wazzapclients.desktop` | Entri menu aplikasi |
| `~/.local/share/icons/hicolor/<ukuran>/apps/wazzapclients.png` | Ikon (32 sampai 256 px) |

Folder aplikasi milik user, jadi update dari dalam aplikasi bisa menukar executable
di sana. Updater tetap mengunduh `WazzapClients-linux-amd64` (atau patch-nya),
bukan tarball; `os.Executable` di Linux memberi path asli, bukan symlink. Nama
executable adalah app ID jendela di Wayland dan X11 (`app.ID` Gio), yang dicocokkan
oleh nama file `.desktop` dan `StartupWMClass`, jadi jangan diubah. Update hanya
mengganti executable: perubahan pada file `.desktop` atau ikon baru terpasang
saat user menjalankan `install.sh` versi baru (aman dijalankan ulang; chat tetap).

`~/.local/share/WazzapClients/uninstall.sh` menutup aplikasi, menghapus semua file di
atas, lalu menanyakan apakah chat dan sesi WhatsApp (`~/.config/WazzapClients`) ikut
dihapus. Defaultnya tidak. Ikon dibuat oleh `go generate ./cmd/wazzap` (`cmd/winres`).

## Update dari dalam aplikasi

**Settings > Help and feedback** menampilkan versi aplikasi dan tombol **Check for updates**.
Kalau ada versi yang lebih baru, tombol yang sama mengunduh exe untuk sistem ini,
mencocokkannya dengan `SHA256SUMS`, memeriksa tanda tangan `SHA256SUMS.sig` dengan
kunci publik di `internal/update`, menukar exe yang sedang berjalan, lalu
me-restart aplikasi.

Di bawahnya ada toggle **Automatic updates** (default menyala). Selama menyala,
aplikasi mengecek sendiri satu menit setelah mulai, lalu setiap 4 jam. Rilis baru
diunduh dan dipasang dengan cara yang sama, tapi aplikasi tidak langsung
me-restart: versi baru jalan saat aplikasi dibuka lagi, baris di Settings > Help and feedback
menawarkan restart sekarang, dan kalau tidak ada jendela yang terbuka (aplikasi
hanya di tray), aplikasi me-restart sendiri di background. Cek otomatis yang gagal
(misalnya offline) tidak menampilkan apa-apa.

- Hanya build dari tag (`-X main.version=v1.2.3`) yang bisa update. Build lain,
  dan prerelease seperti `v1.2.3-rc1`, adalah development build.
- Yang dicek adalah *latest release* GitHub, jadi draft dan prerelease tidak
  pernah ditawarkan.
- Update butuh folder exe yang bisa ditulis. Installer Windows dan `install.sh`
  memasang ke folder seperti itu; untuk versi portable, letakkan exe di folder milik
  user.

### Patch update

Supaya update tidak mengunduh seluruh exe (~60 MB), workflow membuat patch
bsdiff dari exe sepuluh rilis terakhir yang sudah dipublikasikan ke exe rilis baru,
untuk Windows dan Linux, dengan `cmd/mkpatch`. Setiap versi lama punya job sendiri
(**Patches from v1.2.3**) yang berjalan bersamaan setelah build. Patch dari rilis
sebelumnya sekitar 3% dari ukuran exe (v0.68.0 ke v0.69.0: 1,9 MB), dari lima rilis
sebelumnya sekitar 10%.

Untuk versi yang lebih lama, job release mengompres exe-nya dengan bzip2
(`<exe>.to-v1.3.0.bz2`, ~20 MB). Patch dari versi yang jauh lebih lama hampir sebesar
itu (dari v0.40.0 ke v0.69.0: 16 MB), dan patch berantai dari rilis ke rilis lebih besar
daripada satu patch langsung, jadi keduanya tidak dibuat. Aplikasi sampai v0.69.0 belum
mengenal file ini dan mengunduh exe lengkap.

Patch dan exe terkompresi ikut masuk ke `SHA256SUMS` rilis baru sebelum ditandatangani.
Kalau satu job patch gagal, draft release tetap dibuat tanpa patch dari versi itu.
Jalankan ulang job yang gagal sebelum draft dipublikasikan untuk menambahkannya.

Patch tidak dilampirkan ke rilisnya, supaya halaman rilis hanya berisi file yang
diunduh orang. Semuanya ada di satu prerelease bertag `update-patches`, yang dibuat
job release kalau belum ada, dengan nama `<exe>.from-v1.2.3.to-v1.3.0.bsdiff`.
Prerelease tidak pernah jadi *latest release*, jadi tidak ditawarkan sebagai update.
Exe terkompresi disimpan di sana juga. Setiap rilis menghapus file untuk versi yang
bukan rilis terbaru dan bukan draft, karena tidak ada yang memakainya lagi. Jangan hapus prerelease itu; kalau terhapus,
rilis berikutnya membuatnya lagi, dan sampai saat itu update mengunduh exe lengkap.

Kalau ada patch dari versi yang sedang berjalan ke rilis terbaru, aplikasi mengunduh patch
itu, mencocokkannya dengan `SHA256SUMS`, lalu menyusun exe baru dari exe yang
sedang berjalan. Exe hasilnya dicek dengan checksum exe lengkap, sama seperti
unduhan biasa. Kalau ada yang tidak beres (tidak ada patch untuk versi itu karena
user melompati lebih dari sepuluh rilis, patch rusak, atau exe lokal sudah diubah,
misalnya oleh antivirus), aplikasi mengunduh exe terkompresi dan mengekstraknya sambil
mengunduh. Exe lengkap baru diunduh kalau itu juga tidak ada atau rusak.

`cmd/mkpatch` adalah modul Go tersendiri (`go.mod`-nya sendiri), jadi library
bsdiff-nya tidak masuk ke aplikasi. Aplikasi menerapkan patch dengan bspatch
miliknya sendiri (`internal/update/bspatch.go`), memakai bzip2 dari standard
library. Untuk membuat patch secara manual:
`cd cmd/mkpatch && go run . <exe lama> <exe baru> <patch>`.

Patch hanya kecil kalau build-nya bisa direproduksi. Jangan hapus `-trimpath`,
dan jangan kompres exe yang dirilis (misalnya dengan UPX).

### Kunci tanda tangan

Job release menandatangani `SHA256SUMS` dengan `cmd/signrelease` memakai secret
`RELEASE_SIGNING_KEY` (seed ed25519 dalam base64). Tanpa secret itu job release
gagal. Kunci publiknya ada di `publicKey` (`internal/update/update.go`).

Simpan cadangan kunci privat di tempat aman. Kalau kunci hilang atau bocor, buat
kunci baru (`go run ./cmd/signrelease -keygen <file>`, yang mencetak kunci publik
barunya), ganti `publicKey` dan secret-nya. Versi lama aplikasi tidak akan mau
memasang rilis yang ditandatangani kunci baru, jadi penggunanya harus mengunduh
satu rilis itu secara manual.

### Kunci KLIPY

Pencarian GIF (tab GIF di panel emoji) memakai app key KLIPY dari secret
`KLIPY_KEY`, yang dimasukkan ke build lewat `-X main.klipyKey`. Key KLIPY bukan
rahasia (setiap aplikasi membawanya), tapi tidak disimpan di repository. Tanpa
secret itu build tetap jalan, dan pengguna memasukkan key mereka sendiri di
Settings > Extra features > Media. Buat key di partner.klipy.com (API Keys), minta akses
production agar tidak terbatas 100 request per jam, dan biarkan iklannya mati:
aplikasi ini tidak menampilkan iklan.

## Membuat rilis

1. Commit dan push source beserta workflow ke repository GitHub.
2. Pada commit yang akan dirilis, buat dan push tag versi baru, misalnya:

   ```sh
   git tag -a v0.1.0 -m "WazzapClients v0.1.0"
   git push origin v0.1.0
   ```

3. Setelah kedua build berhasil, workflow membuat **draft release** dengan semua
   file di atas dan release notes otomatis.
4. Buka **Releases**, periksa draft, sunting catatan rilis (dan tandai prerelease
   bila diperlukan), lalu pilih **Publish release**. Baru setelah itu aplikasi
   menawarkannya sebagai update.

Hanya job release yang memiliki izin `contents: write`. Kebijakan
repository/organisasi harus mengizinkan GitHub Actions membuat release.

Menjalankan ulang run tag memperbarui aset selama release masih draft. Aset
release yang telah dipublikasikan tidak ditimpa; gunakan tag versi baru.
Run manual dan push branch hanya menghasilkan artefak, tanpa membuat release.

Untuk memeriksa unduhan di Linux, simpan file dan `SHA256SUMS` dalam satu
direktori, lalu jalankan `sha256sum --check --ignore-missing SHA256SUMS`. Di
PowerShell, gunakan `Get-FileHash .\WazzapClients-Setup.exe -Algorithm SHA256`
dan cocokkan hasilnya dengan entri di `SHA256SUMS`.
