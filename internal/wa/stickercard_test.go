package wa

import (
	"archive/zip"
	"bytes"
	"image"
	"image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// TestStickerCardVideo: an animated WebP or Lottie sticker shared to
// status plays, looped to at least stickerCardMin, over its card.
func TestStickerCardVideo(t *testing.T) {
	for _, tool := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip("no " + tool)
		}
	}
	dir := t.TempDir()
	webp := filepath.Join(dir, "a.webp")
	if msg, err := exec.Command("ffmpeg", "-loglevel", "error", "-f", "lavfi", "-i", "testsrc=size=512x512:rate=10:duration=1",
		"-loop", "0", "-c:v", "libwebp", webp).CombinedOutput(); err != nil {
		t.Skipf("ffmpeg can't make WebP: %v %s", err, msg)
	}
	webpData, _ := os.ReadFile(webp)

	b := testBackend(t)
	base := filepath.Join(dir, "base.jpg")
	var buf bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 1080, 1920))
	for i := range img.Pix {
		img.Pix[i] = 0x80
	}
	_ = jpeg.Encode(&buf, img, nil)
	_ = os.WriteFile(base, buf.Bytes(), 0o600)
	area := [4]float64{1.0 / 3, 0.4, 2.0 / 3, 0.4 + 360.0/1920}

	for name, data := range map[string][]byte{"webp": webpData, "lottie": lottieZip(t)} {
		post := &model.Message{ChatID: "1@newsletter", ID: "S-" + name, Media: model.MediaSticker}
		_ = os.MkdirAll(filepath.Dir(b.mediaPath(post.ChatID, post.ID)), 0o700)
		if err := os.WriteFile(b.mediaPath(post.ChatID, post.ID), data, 0o600); err != nil {
			t.Fatal(err)
		}
		out, err := b.stickerCardVideo(post, base, area, cardEncoding(model.QualityHD))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		defer os.Remove(out)
		probe, err := exec.Command("ffprobe", "-v", "error", "-show_entries", "stream=width,height,pix_fmt,color_range:format=duration",
			"-of", "default=nw=1", out).Output()
		if err != nil {
			t.Fatal(err)
		}
		p := string(probe)
		// TV range, as phones read it: full range lost the doodles.
		if !strings.Contains(p, "width=720") || !strings.Contains(p, "height=1280") ||
			!strings.Contains(p, "pix_fmt=yuv420p\n") || !strings.Contains(p, "color_range=tv") {
			t.Errorf("%s: %s", name, p)
		}
		i := strings.Index(p, "duration=")
		d, _ := strconv.ParseFloat(strings.TrimSpace(p[i+len("duration="):]), 64)
		if d < stickerCardMin.Seconds()-0.2 || d > stickerCardMax.Seconds()+0.2 {
			t.Errorf("%s: %.2f s long", name, d)
		}
	}

	if r := videoRect(area); r != image.Rect(240, 512, 480, 752) {
		t.Errorf("the sticker plays at %v", r)
	}

	// A premium sticker's effect covers 387% of it, cut to the video, for
	// its 1.5 s; Raw quality plays 60 frames a second.
	at := image.Rect(240, 573, 480, 813)
	src, err := stickerFrames(lottieZip(t, true), at)
	if err != nil {
		t.Fatal(err)
	}
	if src.fx != 1500*time.Millisecond || src.place.Dx() != cardVideoW || src.place.Dy() < 900 {
		t.Errorf("effect %v over %v", src.fx, src.place)
	}
	blue := func(f *image.RGBA) bool { i := f.PixOffset(4, 4); return f.Pix[i+2] == 0xff && f.Pix[i+3] == 0xff } // near its top left corner
	if f := src.draw(0, 0); !blue(f) {
		t.Error("no effect at the start")
	}
	if f := src.draw(2*time.Second, 0); blue(f) {
		t.Error("the effect plays on after it ends")
	}
	post := &model.Message{ChatID: "1@newsletter", ID: "S-fx", Media: model.MediaSticker}
	_ = os.WriteFile(b.mediaPath(post.ChatID, post.ID), lottieZip(t, true), 0o600)
	out, err := b.stickerCardVideo(post, base, area, cardEncoding(model.QualityRaw))
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(out)
	if probe, _ := exec.Command("ffprobe", "-v", "error", "-show_entries", "stream=r_frame_rate", "-of", "default=nw=1", out).Output(); !strings.Contains(string(probe), "60/1") {
		t.Errorf("Raw video's frame rate: %s", probe)
	}

	// A Lottie frame is drawn: some pixel of it isn't clear.
	src, err = stickerFrames(lottieZip(t), image.Rect(0, 0, 120, 120))
	if err != nil {
		t.Fatal(err)
	}
	f := src.draw(0, 0)
	drawn := false
	for i := 3; i < len(f.Pix); i += 4 {
		drawn = drawn || f.Pix[i] != 0
	}
	if !drawn {
		t.Error("the Lottie frame is empty")
	}
}

// lottieZip is a Lottie sticker of a red square crossing it in a second;
// with fx, a premium one whose effect is a blue square filling it.
func lottieZip(t *testing.T, fx ...bool) []byte {
	const js = `{"v":"5.7.0","fr":30,"ip":0,"op":30,"w":512,"h":512,"layers":[{"ty":4,"ind":1,"ip":0,"op":30,"st":0,
"ks":{"o":{"a":0,"k":100},"r":{"a":0,"k":0},"p":{"a":1,"k":[{"t":0,"s":[100,256,0]},{"t":30,"s":[400,256,0]}]},"a":{"a":0,"k":[0,0,0]},"s":{"a":0,"k":[100,100,100]}},
"shapes":[{"ty":"rc","p":{"a":0,"k":[0,0]},"s":{"a":0,"k":[150,150]},"r":{"a":0,"k":0}},{"ty":"fl","c":{"a":0,"k":[1,0,0,1]},"o":{"a":0,"k":100}}]}]}`
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	w, err := z.Create("animation/animation.json")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.Write([]byte(js))
	if len(fx) > 0 && fx[0] {
		const effect = `{"v":"5.7.0","fr":30,"ip":0,"op":45,"w":512,"h":512,"layers":[{"ty":4,"ind":1,"ip":0,"op":45,"st":0,
"ks":{"o":{"a":0,"k":100},"r":{"a":0,"k":0},"p":{"a":0,"k":[256,256,0]},"a":{"a":0,"k":[0,0,0]},"s":{"a":0,"k":[100,100,100]}},
"shapes":[{"ty":"rc","p":{"a":0,"k":[0,0]},"s":{"a":0,"k":[512,512]},"r":{"a":0,"k":0}},{"ty":"fl","c":{"a":0,"k":[0,0,1,1]},"o":{"a":0,"k":100}}]}]}`
		w, err := z.Create("animation/animation_secondary.json")
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(effect))
	}
	_ = z.Close()
	return buf.Bytes()
}
