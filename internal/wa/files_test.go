package wa

import (
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/polymorfa/hypermeow/proto/waE2E"

	"github.com/chomosuke9/wazzapclients/internal/download"
	"github.com/chomosuke9/wazzapclients/internal/model"
)

func box(typ string, body []byte) []byte {
	b := make([]byte, 8, 8+len(body))
	binary.BigEndian.PutUint32(b, uint32(8+len(body)))
	copy(b[4:], typ)
	return append(b, body...)
}

func TestMP4Seconds(t *testing.T) {
	mvhd := make([]byte, 100)
	binary.BigEndian.PutUint32(mvhd[12:], 1000)  // time scale
	binary.BigEndian.PutUint32(mvhd[16:], 61500) // duration
	data := append(box("ftyp", []byte("isom0000")), box("moov", append(box("udta", nil), box("mvhd", mvhd)...))...)
	path := filepath.Join(t.TempDir(), "a.mp4")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := mp4Seconds(path); got != 62 {
		t.Errorf("mp4Seconds = %d, want 62", got)
	}
}

func TestOggSeconds(t *testing.T) {
	page := func(granule uint64) []byte {
		p := make([]byte, 27)
		copy(p, "OggS")
		binary.LittleEndian.PutUint64(p[6:], granule)
		return p
	}
	data := append(append(page(0), make([]byte, 500)...), page(48000*42+100)...)
	path := filepath.Join(t.TempDir(), "a.ogg")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := oggSeconds(path, int64(len(data))); got != 42 {
		t.Errorf("oggSeconds = %d, want 42", got)
	}
}

func TestMP3Seconds(t *testing.T) {
	// A 128 kbit/s frame header after an empty ID3 tag, padded to 160 kB:
	// 10 seconds.
	data := make([]byte, 160000+10)
	copy(data, "ID3\x03\x00\x00\x00\x00\x00\x00")
	copy(data[10:], []byte{0xff, 0xfb, 0x90, 0x00})
	path := filepath.Join(t.TempDir(), "a.mp3")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := mp3Seconds(path, int64(len(data))); got != 10 {
		t.Errorf("mp3Seconds = %d, want 10", got)
	}
}

func TestMediaExt(t *testing.T) {
	for _, c := range []struct {
		m    model.Message
		want string
	}{
		{model.Message{Media: model.MediaVoice}, ".ogg"},
		{model.Message{Media: model.MediaDocument, FileName: "Report.PDF"}, ".pdf"},
		{model.Message{Media: model.MediaDocument, FileName: "evil.p/df"}, ".bin"},
		{model.Message{Media: model.MediaAudio, FileType: "audio/mpeg"}, ".mp3"},
		{model.Message{Media: model.MediaVideo}, ".mp4"},
	} {
		if got := download.Ext(&c.m); got != c.want {
			t.Errorf("Ext(%+v) = %q, want %q", c.m, got, c.want)
		}
	}
}

// A GIF goes as a video with gifPlayback, credited to KLIPY when found
// there, and reads back as a GIF.
func TestGIFMessage(t *testing.T) {
	m := &model.Message{Media: model.MediaGIF, FileType: "video/mp4", FileSize: 1000, Duration: 2, Thumb: []byte{0xff, 0xd8}}
	msg, _ := fileMessage(m, upload{w: 498, h: 280, from: waE2E.VideoMessage_KLIPY}, "", nil, false)
	v := msg.GetVideoMessage()
	if v == nil || !v.GetGifPlayback() || v.GetGifAttribution() != waE2E.VideoMessage_KLIPY ||
		v.GetWidth() != 498 || v.GetHeight() != 280 || len(v.GetJPEGThumbnail()) != 2 {
		t.Fatalf("message %v", msg)
	}
	if c := describe(msg); c.media != model.MediaGIF || c.kind != model.KindImage {
		t.Errorf("reads back as %v %v", c.kind, c.media)
	}
}

// A video goes with a preview of its first frame and its size, or a phone
// that hasn't downloaded it shows a gray box of any size.
func TestVideoStill(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("no ffmpeg to make a video")
	}
	path := filepath.Join(t.TempDir(), "clip.mp4")
	out, err := exec.Command("ffmpeg", "-v", "error", "-y", "-f", "lavfi", "-i", "testsrc=size=640x360:rate=30:duration=1",
		"-c:v", "libx264", "-pix_fmt", "yuv420p", path).CombinedOutput()
	if err != nil {
		t.Skipf("ffmpeg can't make a video: %v\n%s", err, out)
	}
	m, up, err := readFile(model.Attachment{Path: path, Media: model.MediaVideo}, "")
	if err != nil {
		t.Fatal(err)
	}
	if !videoStill(m, &up) {
		t.Skip("no video decoder here")
	}
	msg, _ := fileMessage(m, up, "", nil, false)
	v := msg.GetVideoMessage()
	if len(v.GetJPEGThumbnail()) == 0 {
		t.Error("no thumbnail")
	}
	if v.GetWidth() != 640 || v.GetHeight() != 360 {
		t.Errorf("size %dx%d, want 640x360", v.GetWidth(), v.GetHeight())
	}
	if videoStill(m, &up) {
		t.Error("made a second still")
	}
}
