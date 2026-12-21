package ui

import (
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/chomosuke9/wazzapclients/internal/video"
)

// Notifications > Play sound for outgoing messages, as WhatsApp has: a
// short pop as a message goes. The sound is made here, not WhatsApp's.

var (
	outSoundOnce sync.Once
	outSoundPath string
)

// outSoundFile writes the pop as a WAV file once, and returns its path,
// or "" when it can't be written.
func outSoundFile() string {
	outSoundOnce.Do(func() {
		const rate = 44100
		n := rate * 14 / 100
		pcm := make([]byte, 2*n)
		for i := range n {
			t := float64(i) / rate
			// A falling blip, quickly fading: a soft pop.
			f := 1100 - 3000*t
			v := math.Sin(2*math.Pi*f*t) * math.Exp(-t*38) * 0.35
			binary.LittleEndian.PutUint16(pcm[2*i:], uint16(int16(v*math.MaxInt16)))
		}
		var h [44]byte
		copy(h[0:], "RIFF")
		binary.LittleEndian.PutUint32(h[4:], uint32(36+len(pcm)))
		copy(h[8:], "WAVEfmt ")
		binary.LittleEndian.PutUint32(h[16:], 16)
		binary.LittleEndian.PutUint16(h[20:], 1) // PCM
		binary.LittleEndian.PutUint16(h[22:], 1) // mono
		binary.LittleEndian.PutUint32(h[24:], rate)
		binary.LittleEndian.PutUint32(h[28:], rate*2)
		binary.LittleEndian.PutUint16(h[32:], 2)
		binary.LittleEndian.PutUint16(h[34:], 16)
		copy(h[36:], "data")
		binary.LittleEndian.PutUint32(h[40:], uint32(len(pcm)))
		p := filepath.Join(os.TempDir(), "wazzapclients-sent.wav")
		if os.WriteFile(p, append(h[:], pcm...), 0o600) == nil {
			outSoundPath = p
		}
	})
	return outSoundPath
}

// playOutSound plays the pop when the setting is on.
func (u *UI) playOutSound() {
	if u.backend == nil || u.backend.Pref(prefOutSound) != "on" {
		return
	}
	path := outSoundFile()
	if path == "" {
		return
	}
	p, err := video.OpenAudio(path, func() {})
	if err != nil {
		return
	}
	p.SetVolume(gain(u.volume))
	p.Play()
	time.AfterFunc(2*time.Second, p.Close)
}
