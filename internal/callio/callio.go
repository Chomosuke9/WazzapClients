// Package callio is what a call hears, says, shows and sees: the
// microphone and the speaker as the 16 kHz mono frames calls carry, the
// camera as H.264 and H.264 back into pictures.
//
// Nothing here knows WhatsApp: internal/wa connects these to the call.
// The microphone is internal/record's capture. The speaker is the
// system's (speaker_unix.go: pacat or aplay; speaker_windows.go: winmm's
// waveOut). Video goes through the system's ffmpeg, found on PATH and
// never bundled, as stickers and voice messages do: it reads the camera
// and encodes it (camera.go), and decodes what the other side sends
// (decoder.go). This is the first version, made to work, not to be cheap:
// each video direction is an ffmpeg process.
package callio

import (
	"errors"
	"io"
	"sync"
	"time"

	"github.com/chomosuke9/wazzapclients/internal/record"
)

const (
	// Rate is the sample rate of a call's sound.
	Rate = 16000
	// FrameSamples is how many samples a frame of it holds (60 ms).
	FrameSamples = 960
)

// ErrNoFFmpeg means ffmpeg, which video needs, isn't on PATH.
var ErrNoFFmpeg = errors.New("video calls need ffmpeg, which wasn't found. Install it and add it to PATH")

// Effects is what cleans a call's sound, where the system has it: echo
// cancellation (without it the other side hears itself, from the speaker
// into the microphone), noise suppression and a high-pass filter. A nil
// Effects is none, which is all Windows gets so far.
//
// On Linux it is PipeWire's or PulseAudio's module-echo-cancel with
// WebRTC's processing, loaded for the call and unloaded after it: a
// microphone and a speaker of its own that stand in front of the default
// ones, which stay the system's defaults (effects_unix.go). It can't
// undo a microphone that clips, so the input volume still matters.
type Effects struct {
	mic, out string // the names of its source and sink
	close    func()
	once     sync.Once
}

func (e *Effects) source() string {
	if e == nil {
		return ""
	}
	return e.mic
}

func (e *Effects) sink() string {
	if e == nil {
		return ""
	}
	return e.out
}

// Close takes the effects away, after the microphone and speaker that
// used them were closed. A nil Effects has nothing to close.
func (e *Effects) Close() {
	if e != nil {
		e.once.Do(e.close)
	}
}

// Mic is the microphone as frames of FrameSamples samples.
type Mic struct {
	stop   func()
	frames chan []float32
	done   chan struct{}
	once   sync.Once
	rest   []float32 // samples short of a frame, the capture goroutine's
}

// OpenMic starts the microphone: fx's cleaned one, or with a nil fx the
// system's as it is.
func OpenMic(fx *Effects) (*Mic, error) {
	m := &Mic{frames: make(chan []float32, 8), done: make(chan struct{})}
	stop, err := record.Capture(Rate, 20, fx.source(), m.write, func(error) {})
	if err != nil {
		return nil, err
	}
	m.stop = stop
	return m, nil
}

// write cuts the capture's samples into frames. A reader that fell
// behind loses the oldest, so what it hears stays current.
func (m *Mic) write(pcm []byte) {
	for i := 0; i+1 < len(pcm); i += 2 {
		m.rest = append(m.rest, float32(int16(uint16(pcm[i])|uint16(pcm[i+1])<<8))/32768)
	}
	for len(m.rest) >= FrameSamples {
		f := make([]float32, FrameSamples)
		copy(f, m.rest)
		m.rest = m.rest[:copy(m.rest, m.rest[FrameSamples:])]
		for {
			select {
			case m.frames <- f:
			default:
				select {
				case <-m.frames:
				default:
				}
				continue
			}
			break
		}
	}
}

// ReadFrame returns the next frame, silence when the microphone has
// none soon (the call sends a frame every 60 ms on a clock of its own,
// and waiting longer would make it skip one), and io.EOF once it's closed.
func (m *Mic) ReadFrame() ([]float32, error) {
	t := time.NewTimer(30 * time.Millisecond)
	defer t.Stop()
	select {
	case f := <-m.frames:
		return f, nil
	case <-m.done:
		return nil, io.EOF
	case <-t.C:
		return make([]float32, FrameSamples), nil
	}
}

// Close stops the microphone. It may be called more than once.
func (m *Mic) Close() error {
	m.once.Do(func() {
		close(m.done)
		// The capture's stop waits for its goroutine, which may be
		// handing over a chunk: not on the caller's time.
		go m.stop()
	})
	return nil
}

// Speaker plays a call's sound.
type Speaker struct {
	out  output
	once sync.Once
}

// output is a system's playback: 16-bit little-endian mono samples at
// Rate. write must not block for long; a device that is behind drops.
type output interface {
	write(pcm []byte)
	close()
}

// OpenSpeaker opens the default speaker, through fx (which must hear
// what plays to cancel its echo) unless that is nil.
func OpenSpeaker(fx *Effects) (*Speaker, error) {
	out, err := openOutput(fx.sink())
	if err != nil {
		return nil, err
	}
	return &Speaker{out: out}, nil
}

// WriteFrame plays a frame of samples between -1 and 1.
func (s *Speaker) WriteFrame(frame []float32) error {
	pcm := make([]byte, 2*len(frame))
	for i, v := range frame {
		x := int16(max(-32768, min(32767, v*32768)))
		pcm[2*i], pcm[2*i+1] = byte(x), byte(x>>8)
	}
	s.out.write(pcm)
	return nil
}

// Close stops playing. It may be called more than once.
func (s *Speaker) Close() error {
	s.once.Do(s.out.close)
	return nil
}
