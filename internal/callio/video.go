package callio

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"image"
	"io"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// FrameTime is how long one of the camera's frames lasts.
const FrameTime = time.Second / cameraFPS

const cameraFPS = 15

// findNAL finds the first NAL unit of data whose start code is at or
// after from and whose type is one of types (any, with none): where its
// start code begins, or -1, and its type.
func findNAL(data []byte, from int, types ...byte) (at int, typ byte) {
	for i := from; i+3 < len(data); i++ {
		if data[i] != 0 || data[i+1] != 0 || data[i+2] != 1 {
			continue
		}
		t := data[i+3] & 31
		if len(types) == 0 || bytes.IndexByte(types, t) >= 0 {
			if i > 0 && data[i-1] == 0 {
				return i - 1, t // a four-byte start code
			}
			return i, t
		}
		i += 2
	}
	return -1, 0
}

// Keyframe reports whether an access unit can start a stream: it holds
// a sequence's parameters or an IDR picture.
func Keyframe(au []byte) bool {
	at, _ := findNAL(au, 0, 5, 7)
	return at >= 0
}

// Decoder turns H.264 access units (Annex B) into pictures, through an
// ffmpeg that reads them from a pipe and writes PAM pictures to another.
type Decoder struct {
	cmd    *exec.Cmd
	in     chan []byte
	notify func()
	once   sync.Once

	mu      sync.Mutex
	started bool // a keyframe went in
	frame   *image.RGBA
	serial  uint64
	turns   int
}

// NewDecoder starts a decoder. notify is called, from another
// goroutine, when Frame has a new picture.
func NewDecoder(notify func()) (*Decoder, error) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		return nil, ErrNoFFmpeg
	}
	cmd := exec.Command("ffmpeg", "-hide_banner", "-loglevel", "error",
		// A small probe starts it at the first frame, and one thread with
		// low_delay hands each picture out as it's decoded. (With -fflags
		// nobuffer it stayed 16 frames behind.)
		"-flags", "low_delay", "-threads", "1", "-probesize", "32",
		"-f", "h264", "-i", "pipe:0",
		"-an", "-fps_mode", "passthrough", "-f", "image2pipe", "-c:v", "pam", "-pix_fmt", "rgba", "pipe:1")
	hideWindow(cmd)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	d := &Decoder{cmd: cmd, in: make(chan []byte, 64), notify: notify}
	go func() {
		for au := range d.in {
			if _, err := stdin.Write(au); err != nil {
				break
			}
		}
		stdin.Close()
		cmd.Process.Kill()
		for range d.in {
		}
	}()
	go func() {
		d.read(bufio.NewReaderSize(stdout, 1<<16))
		cmd.Wait()
	}()
	return d, nil
}

// Write hands the decoder the stream's next access unit. Those before
// the first keyframe are left out, and so is one that finds the decoder
// too far behind (the picture then breaks until the next keyframe).
func (d *Decoder) Write(au []byte) {
	d.mu.Lock()
	if !d.started {
		if !Keyframe(au) {
			d.mu.Unlock()
			return
		}
		d.started = true
	}
	d.mu.Unlock()
	if at, _ := findNAL(au, 0); at != 0 {
		au = append([]byte{0, 0, 0, 1}, au...) // a bare NAL unit
	} else {
		au = bytes.Clone(au)
	}
	defer func() { recover() }() // closed meanwhile
	select {
	case d.in <- au:
	default:
	}
}

// SetOrientation turns the pictures by quarter turns clockwise, which
// shows a phone's video upright.
func (d *Decoder) SetOrientation(turns int) {
	d.mu.Lock()
	d.turns = ((turns % 4) + 4) % 4
	d.mu.Unlock()
}

// Frame returns the newest picture, which isn't written to again, and a
// number that changes with it; nil before the first.
func (d *Decoder) Frame() (*image.RGBA, uint64) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.frame, d.serial
}

// Close stops the decoder. It may be called more than once.
func (d *Decoder) Close() {
	d.once.Do(func() { close(d.in) })
}

// read takes PAM pictures off ffmpeg's output until it ends.
func (d *Decoder) read(r *bufio.Reader) {
	for {
		img, err := readPAM(r)
		if err != nil {
			return
		}
		d.mu.Lock()
		turns := d.turns
		d.mu.Unlock()
		img = rotate(img, turns)
		d.mu.Lock()
		d.frame = img
		d.serial++
		d.mu.Unlock()
		if d.notify != nil {
			d.notify()
		}
	}
}

// readPAM reads one RGBA picture in Netpbm's PAM format.
func readPAM(r *bufio.Reader) (*image.RGBA, error) {
	var w, h, depth int
	for first := true; ; first = false {
		line, err := r.ReadString('\n')
		if err != nil {
			return nil, err
		}
		line = strings.TrimSpace(line)
		if first && line != "P7" {
			return nil, errors.New("not a PAM picture")
		}
		if line == "ENDHDR" {
			break
		}
		fmt.Sscanf(line, "WIDTH %d", &w)
		fmt.Sscanf(line, "HEIGHT %d", &h)
		fmt.Sscanf(line, "DEPTH %d", &depth)
	}
	if w <= 0 || h <= 0 || w > 8192 || h > 8192 || depth != 4 {
		return nil, errors.New("unexpected PAM picture")
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	if _, err := io.ReadFull(r, img.Pix); err != nil {
		return nil, err
	}
	return img, nil
}

// rotate returns img turned by quarter turns clockwise.
func rotate(img *image.RGBA, turns int) *image.RGBA {
	if turns == 0 {
		return img
	}
	w, h := img.Rect.Dx(), img.Rect.Dy()
	dw, dh := w, h
	if turns%2 == 1 {
		dw, dh = h, w
	}
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for y := range h {
		for x := range w {
			var dx, dy int
			switch turns {
			case 1:
				dx, dy = h-1-y, x
			case 2:
				dx, dy = w-1-x, h-1-y
			default:
				dx, dy = y, w-1-x
			}
			copy(dst.Pix[dy*dst.Stride+dx*4:][:4], img.Pix[y*img.Stride+x*4:][:4])
		}
	}
	return dst
}

// Camera is the camera as H.264: an ffmpeg that reads it and encodes
// baseline H.264, 640 pixels wide, FrameTime a frame, with a keyframe
// every second (ffmpeg can't be asked for one, so a viewer that lost
// packets waits at most that long).
type Camera struct {
	cmd    *exec.Cmd // nil for the stream source, which closed lets go of
	closed func()
	once   sync.Once
	done   chan struct{}
}

// StreamURL is where another app can stream the call's video to, on this
// computer only; StreamSource is that as a camera, the last of Cameras.
// OBS streams there with Settings > Stream > Service "Custom" and this as
// the server (any stream key), without the kernel module its virtual
// camera needs on Linux.
const (
	StreamURL    = "rtmp://127.0.0.1:19350/live"
	StreamSource = "Stream from OBS (" + StreamURL + ")"
)

// Cameras lists the names of what a call's video can come from: the
// system's cameras, virtual ones (OBS's, v4l2loopback's) among them, then
// StreamSource.
func Cameras() []string { return append(systemCameras(), StreamSource) }

// cameraInput is ffmpeg's arguments that open the camera called name.
func cameraInput(name string) ([]string, error) { return systemInput(name) }

// ErrNoCamera means the system has no camera.
var ErrNoCamera = errors.New("no camera was found")

// OpenCamera starts the camera called name, one of Cameras' ("" is the
// first; a name that is gone falls back to it). Anything the system
// offers as a camera will do: OBS's virtual camera is one, which makes a
// screen or a scene of OBS's the call's video. sink gets each access unit
// (Annex B), from a goroutine of the camera's; fail is called if it stops
// by itself.
func OpenCamera(name string, sink func(au []byte), fail func(error)) (*Camera, error) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		return nil, ErrNoFFmpeg
	}
	if name == StreamSource {
		return openStream(sink), nil
	}
	input, err := cameraInput(name)
	if err != nil {
		return nil, err
	}
	return startCamera(input, sink, fail)
}

func startCamera(input []string, sink func(au []byte), fail func(error)) (*Camera, error) {
	fps := fmt.Sprint(cameraFPS)
	args := append([]string{"-hide_banner", "-loglevel", "error"}, input...)
	args = append(args, "-an",
		"-vf", "fps="+fps+",scale=640:-2,format=yuv420p",
		"-c:v", "libx264", "-profile:v", "baseline", "-level", "3.1",
		"-preset", "veryfast", "-tune", "zerolatency",
		"-g", fps, "-b:v", "600k", "-maxrate", "600k", "-bufsize", "600k",
		// An access unit delimiter before every frame tells where one ends.
		"-x264-params", "aud=1:repeat-headers=1",
		"-f", "h264", "pipe:1")
	cmd := exec.Command("ffmpeg", args...)
	hideWindow(cmd)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	c := &Camera{cmd: cmd, done: make(chan struct{})}
	go func() {
		splitUnits(stdout, sink)
		cmd.Wait()
		select {
		case <-c.done:
		default:
			msg := strings.TrimSpace(stderr.String())
			if i := strings.LastIndexByte(msg, '\n'); i >= 0 {
				msg = msg[i+1:]
			}
			if msg == "" {
				msg = "it stopped"
			}
			fail(errors.New("the camera couldn't be used: " + msg))
		}
	}()
	return c, nil
}

// Close stops the camera. It may be called more than once.
func (c *Camera) Close() {
	c.once.Do(func() {
		close(c.done)
		if c.cmd != nil {
			c.cmd.Process.Kill()
		}
		if c.closed != nil {
			c.closed()
		}
	})
}

// splitUnits cuts an H.264 stream whose access units each start with a
// delimiter (NAL type 9) into the units, without their delimiters. A
// unit is known to be whole when the next one's delimiter comes.
func splitUnits(r io.Reader, sink func(au []byte)) {
	var buf []byte
	chunk := make([]byte, 1<<16)
	emit := func(unit []byte) {
		// Past the delimiter: from the unit's second NAL on.
		if at, _ := findNAL(unit, 3); at > 0 {
			sink(bytes.Clone(unit[at:]))
		}
	}
	for {
		n, err := r.Read(chunk)
		scanned := max(0, len(buf)-4) // a start code may straddle the chunks
		buf = append(buf, chunk[:n]...)
		for {
			at, _ := findNAL(buf, max(scanned, 3), 9)
			if at < 0 {
				break
			}
			emit(buf[:at])
			buf = buf[:copy(buf, buf[at:])]
			scanned = 0
		}
		if err != nil {
			if len(buf) > 0 {
				emit(buf)
			}
			return
		}
	}
}
