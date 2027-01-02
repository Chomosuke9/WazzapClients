package callio

import (
	"os/exec"
	"sync"
	"testing"
	"time"
)

// TestCameraToPictures encodes ffmpeg's test pattern as the camera
// would be and decodes it back, turned a quarter.
func TestCameraToPictures(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("no ffmpeg")
	}
	got := make(chan struct{}, 1)
	dec, err := NewDecoder(func() {
		select {
		case got <- struct{}{}:
		default:
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	defer dec.Close()
	dec.SetOrientation(1)
	var mu sync.Mutex
	units, keys := 0, 0
	start := time.Now()
	cam, err := startCamera([]string{"-re", "-f", "lavfi", "-i", "testsrc=size=640x480:rate=30"}, func(au []byte) {
		mu.Lock()
		units++
		if Keyframe(au) {
			keys++
		}
		mu.Unlock()
		if at, typ := findNAL(au, 0); at != 0 || typ == 9 {
			t.Errorf("unit starts at %d with NAL type %d", at, typ)
		}
		dec.Write(au)
	}, func(err error) { t.Error(err) })
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-got:
	case <-time.After(10 * time.Second):
		t.Fatal("no picture")
	}
	t.Logf("first picture after %v", time.Since(start))
	time.Sleep(2 * time.Second)
	cam.Close()
	img, n := dec.Frame()
	mu.Lock()
	defer mu.Unlock()
	t.Logf("%d units, %d keyframes, %d pictures", units, keys, n)
	if img == nil || img.Rect.Dx() != 480 || img.Rect.Dy() != 640 {
		t.Fatalf("picture is %v, want 480x640", img.Rect)
	}
	if units < 20 || keys < 2 || n < uint64(units)/2 {
		t.Errorf("%d units, %d keyframes, %d pictures", units, keys, n)
	}
}

// TestCameras checks that the cameras are named apart and that a name
// that is gone opens the first.
func TestCameras(t *testing.T) {
	names := Cameras()
	t.Logf("cameras: %q", names)
	seen := map[string]bool{}
	for _, n := range names {
		if n == "" || seen[n] {
			t.Errorf("camera names %q aren't distinct", names)
		}
		seen[n] = true
	}
	if len(names) == 0 || names[len(names)-1] != StreamSource {
		t.Fatalf("the stream source isn't last of %q", names)
	}
	if len(names) == 1 {
		return // no camera here
	}
	a, err := cameraInput("")
	if err != nil {
		t.Fatal(err)
	}
	b, err := cameraInput("a camera that was unplugged")
	if err != nil || b[len(b)-1] != a[len(a)-1] {
		t.Errorf("a missing camera opens %v (%v), want %v", b, err, a)
	}
}

// TestStreamSource streams to StreamURL as OBS would, before a call takes
// it and again after that stream ended, and checks that the call gets
// the video.
func TestStreamSource(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("no ffmpeg")
	}
	ListenStream(true)
	defer ListenStream(false)
	time.Sleep(time.Second) // until it listens
	publish := func(secs string) *exec.Cmd {
		obs := exec.Command("ffmpeg", "-hide_banner", "-loglevel", "error", "-re", "-f", "lavfi", "-i", "testsrc=size=1280x720:rate=30",
			"-t", secs, "-c:v", "libx264", "-preset", "veryfast", "-tune", "zerolatency", "-g", "60", "-f", "flv", StreamURL+"/key")
		if err := obs.Start(); err != nil {
			t.Fatal(err)
		}
		return obs
	}
	first := publish("3")
	units := make(chan []byte, 256)
	cam, err := OpenCamera(StreamSource, func(au []byte) {
		select {
		case units <- au:
		default:
		}
	}, func(err error) { t.Error(err) })
	if err != nil {
		t.Fatal(err)
	}
	defer cam.Close()
	take := func(n int) {
		t.Helper()
		for range n {
			select {
			case <-units:
			case <-time.After(10 * time.Second):
				t.Fatal("no video came from the stream")
			}
		}
	}
	select {
	case au := <-units:
		if !Keyframe(au) {
			t.Error("the stream's first frame for the call isn't a keyframe")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("no video came from the stream")
	}
	take(10)
	first.Wait()
	time.Sleep(2500 * time.Millisecond) // it listens again
	for len(units) > 0 {
		<-units
	}
	second := publish("3")
	defer second.Wait()
	defer second.Process.Kill()
	take(10)
}
