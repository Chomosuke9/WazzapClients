//go:build windows

package callio

// The Windows speaker is winmm's waveOut, called through syscall like
// internal/record's waveIn. A ring of buffers goes to the driver one
// frame at a time; a frame that finds them all still queued is dropped.

import (
	"fmt"
	"os/exec"
	"regexp"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	winmm = windows.NewLazySystemDLL("winmm.dll")

	procWaveOutOpen            = winmm.NewProc("waveOutOpen")
	procWaveOutClose           = winmm.NewProc("waveOutClose")
	procWaveOutPrepareHeader   = winmm.NewProc("waveOutPrepareHeader")
	procWaveOutUnprepareHeader = winmm.NewProc("waveOutUnprepareHeader")
	procWaveOutWrite           = winmm.NewProc("waveOutWrite")
	procWaveOutReset           = winmm.NewProc("waveOutReset")
)

// From mmeapi.h.
const (
	waveMapper    = 0xffffffff
	whdrPrepared  = 0x00000002
	whdrInQueue   = 0x00000010
	waveFormatPCM = 1
	outBuffers    = 8
	outBytes      = FrameSamples * 2
)

type waveFormatEx struct {
	formatTag      uint16
	channels       uint16
	samplesPerSec  uint32
	avgBytesPerSec uint32
	blockAlign     uint16
	bitsPerSample  uint16
	cbSize         uint16
}

// waveHdr is WAVEHDR (see internal/record).
type waveHdr struct {
	data          uintptr
	bufferLength  uint32
	bytesRecorded uint32
	user          uintptr
	flags         uint32
	loops         uint32
	next          uintptr
	reserved      uintptr
}

type waveOut struct {
	mu     sync.Mutex
	h      uintptr
	hdrs   [outBuffers]*waveHdr
	bufs   [outBuffers][]byte
	pin    runtime.Pinner
	next   int
	closed bool
}

// OpenEffects returns nil: no effects on Windows yet.
func OpenEffects() *Effects { return nil }

func openOutput(string) (output, error) {
	w := &waveOut{}
	f := &waveFormatEx{formatTag: waveFormatPCM, channels: 1, samplesPerSec: Rate,
		avgBytesPerSec: Rate * 2, blockAlign: 2, bitsPerSample: 16}
	if r, _, _ := procWaveOutOpen.Call(uintptr(unsafe.Pointer(&w.h)), waveMapper, uintptr(unsafe.Pointer(f)), 0, 0, 0); r != 0 {
		return nil, fmt.Errorf("couldn't open the speaker (error %d)", r)
	}
	for i := range w.hdrs {
		w.bufs[i] = make([]byte, outBytes)
		w.hdrs[i] = &waveHdr{data: uintptr(unsafe.Pointer(&w.bufs[i][0]))}
		w.pin.Pin(&w.bufs[i][0])
		w.pin.Pin(w.hdrs[i])
	}
	return w, nil
}

func (w *waveOut) write(pcm []byte) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for len(pcm) > 0 && !w.closed {
		hdr := w.hdrs[w.next]
		flags := atomic.LoadUint32(&hdr.flags)
		if flags&whdrInQueue != 0 {
			return // the driver still holds every buffer: drop
		}
		if flags&whdrPrepared != 0 {
			procWaveOutUnprepareHeader.Call(w.h, uintptr(unsafe.Pointer(hdr)), unsafe.Sizeof(waveHdr{}))
		}
		n := copy(w.bufs[w.next], pcm)
		pcm = pcm[n:]
		hdr.bufferLength, hdr.flags = uint32(n), 0
		if r, _, _ := procWaveOutPrepareHeader.Call(w.h, uintptr(unsafe.Pointer(hdr)), unsafe.Sizeof(waveHdr{})); r != 0 {
			return
		}
		if r, _, _ := procWaveOutWrite.Call(w.h, uintptr(unsafe.Pointer(hdr)), unsafe.Sizeof(waveHdr{})); r != 0 {
			return
		}
		w.next = (w.next + 1) % outBuffers
	}
}

func (w *waveOut) close() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return
	}
	w.closed = true
	procWaveOutReset.Call(w.h) // returns every buffer
	for _, hdr := range w.hdrs {
		if atomic.LoadUint32(&hdr.flags)&whdrPrepared != 0 {
			procWaveOutUnprepareHeader.Call(w.h, uintptr(unsafe.Pointer(hdr)), unsafe.Sizeof(waveHdr{}))
		}
	}
	procWaveOutClose.Call(w.h)
	w.pin.Unpin()
}

// hideWindow keeps ffmpeg from opening a console window.
func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
}

var dshowVideo = regexp.MustCompile(`"([^"]+)" \(video\)`)

// systemCameras lists the names of the system's cameras, as DirectShow has
// them (ffmpeg lists them), virtual ones like OBS's among them.
func systemCameras() []string {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		return nil
	}
	cmd := exec.Command("ffmpeg", "-hide_banner", "-list_devices", "true", "-f", "dshow", "-i", "dummy")
	hideWindow(cmd)
	out, _ := cmd.CombinedOutput() // it always "fails": it only lists
	var names []string
	for _, m := range dshowVideo.FindAllSubmatch(out, -1) {
		names = append(names, string(m[1]))
	}
	return names
}

// systemInput is ffmpeg's arguments that open the camera called name:
// DirectShow opens it by name.
func systemInput(name string) ([]string, error) {
	cams := systemCameras()
	if len(cams) == 0 {
		return nil, ErrNoCamera
	}
	if !slices.Contains(cams, name) {
		name = cams[0]
	}
	return []string{"-f", "dshow", "-framerate", "30", "-video_size", "640x480", "-i", "video=" + name}, nil
}
