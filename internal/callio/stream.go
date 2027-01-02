package callio

import (
	"sync"
	"time"
)

// The stream source listens all the while it is the chosen camera, not
// only during a call: an app that starts streaming (OBS's Start
// Streaming) is refused when nothing listens, and it can't know when a
// call begins. ListenStream keeps an ffmpeg listening at StreamURL, one
// stream after another, encoding what comes as the camera's would be; a
// call's camera of this source takes the frames from its next keyframe
// (a second at most), and gets none while nothing streams.

var stream struct {
	mu   sync.Mutex
	stop chan struct{} // closed to stop listening; nil while not
	sub  *streamSub
}

// streamSub is the call's camera taking the stream's frames.
type streamSub struct {
	sink    func(au []byte)
	started bool // a keyframe went out
}

// ListenStream starts or stops listening for a stream at StreamURL. It
// may be called again with the same value.
func ListenStream(on bool) {
	stream.mu.Lock()
	defer stream.mu.Unlock()
	if !on {
		if stream.stop != nil {
			close(stream.stop)
			stream.stop = nil
		}
		return
	}
	if stream.stop != nil {
		return
	}
	stop := make(chan struct{})
	stream.stop = stop
	go func() {
		for {
			ended := make(chan struct{})
			cam, err := startCamera([]string{"-listen", "1", "-f", "flv", "-i", StreamURL}, streamFrame,
				func(error) { close(ended) })
			if err != nil {
				return // no ffmpeg
			}
			select {
			case <-stop:
				cam.Close()
				return
			case <-ended: // the stream ended, or the port is taken: listen again
			}
			select {
			case <-stop:
				return
			case <-time.After(time.Second):
			}
		}
	}()
}

// streamFrame hands a frame of the stream to the call's camera.
func streamFrame(au []byte) {
	stream.mu.Lock()
	s := stream.sub
	if s != nil && !s.started {
		if !Keyframe(au) {
			s = nil
		} else {
			s.started = true
		}
	}
	stream.mu.Unlock()
	if s != nil {
		s.sink(au)
	}
}

// openStream is the stream as a call's camera.
func openStream(sink func(au []byte)) *Camera {
	ListenStream(true)
	s := &streamSub{sink: sink}
	stream.mu.Lock()
	stream.sub = s
	stream.mu.Unlock()
	return &Camera{done: make(chan struct{}), closed: func() {
		stream.mu.Lock()
		if stream.sub == s {
			stream.sub = nil
		}
		stream.mu.Unlock()
	}}
}
