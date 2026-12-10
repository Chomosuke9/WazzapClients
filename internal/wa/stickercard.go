package wa

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"io"
	"math"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/chomosuke9/wazzapclients/internal/lottie"
	"github.com/chomosuke9/wazzapclients/internal/model"
	"github.com/chomosuke9/wazzapclients/internal/webpanim"
)

// An animated sticker's post (animated WebP or Lottie) shared to status
// goes as a video, as a video post's does: the sticker playing over the
// card, which the UI drew without it (StatusShare.Base). Its frames are
// drawn here and piped into the system's ffmpeg, which lays them over the
// card; the animation loops for at least stickerCardMin. A premium Lottie
// sticker's effect (animation_secondary.json) plays once over it from the
// start, 387% of its size and centered on it, as WhatsApp plays it the
// first time (ui/stickerfx.go), cut to the video's edges.

const (
	stickerCardMin = 5 * time.Second  // a short animation loops this long at least
	stickerCardMax = 15 * time.Second // and a long one plays this long at most
	stickerFXScale = 3.87             // the effect's size, of the sticker's
)

// cardOutFormat ends a card video's filters: BT.709 in TV range, as
// phones' videos are. The card's JPEG is full range, which ffmpeg kept
// (yuvj420p), and phones that read it as TV range clipped the light
// colors to white: the doodles went.
const cardOutFormat = "scale=out_color_matrix=bt709:out_range=tv,format=yuv420p"

// cardEnc is how a card's video is encoded: Raw quality makes it 60 frames
// a second and less compressed, the others phones' 30.
type cardEnc struct{ fps, crf int }

func cardEncoding(q model.Quality) cardEnc {
	if q == model.QualityRaw {
		return cardEnc{fps: 60, crf: 18}
	}
	return cardEnc{fps: 30, crf: 23}
}

// stickerCardVideo makes the video of an animated sticker's card: post's
// sticker playing in area of the card at base. It returns a temporary MP4
// to remove.
func (b *Backend) stickerCardVideo(post *model.Message, base string, area [4]float64, enc cardEnc) (string, error) {
	data, err := os.ReadFile(b.mediaPath(post.ChatID, post.ID))
	if err != nil {
		return "", errors.New("the sticker isn't downloaded")
	}
	src, err := stickerFrames(data, videoRect(area))
	if err != nil {
		return "", err
	}
	loops := max(1, int(math.Ceil(float64(stickerCardMin)/float64(src.loop))))
	total := min(max(time.Duration(loops)*src.loop, src.fx), stickerCardMax)

	out, err := cardTemp(".mp4") // this share's own (see cardVideo)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(b.ctx, 10*time.Minute)
	defer cancel()
	fps := strconv.Itoa(enc.fps)
	p := src.place
	filter := fmt.Sprintf("[0:v]scale=%d:%d,setsar=1[bg];[1:v]scale=%d:%d,setsar=1[s];[bg][s]overlay=%d:%d:shortest=1,"+cardOutFormat+"[out]",
		cardVideoW, cardVideoH, p.Dx(), p.Dy(), p.Min.X, p.Min.Y)
	cmd := exec.CommandContext(ctx, "ffmpeg", "-y", "-loglevel", "error",
		"-loop", "1", "-framerate", fps, "-i", base,
		"-f", "rawvideo", "-pix_fmt", "rgba", "-s", fmt.Sprintf("%dx%d", src.w, src.h), "-framerate", fps, "-i", "pipe:0",
		"-filter_complex", filter, "-map", "[out]",
		"-c:v", "libx264", "-preset", "veryfast", "-crf", strconv.Itoa(enc.crf), "-r", fps, "-movflags", "+faststart", "-color_range", "tv", "-colorspace", "bt709",
		"-color_primaries", "bt709", "-color_trc", "bt709", out)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		_ = os.Remove(out)
		return "", err
	}
	var msg strings.Builder
	cmd.Stdout, cmd.Stderr = &msg, &msg
	if err := cmd.Start(); err != nil {
		_ = os.Remove(out)
		return "", err
	}
	werr := src.write(stdin, enc.fps, int(total*time.Duration(enc.fps)/time.Second))
	_ = stdin.Close()
	if err := cmd.Wait(); err != nil || werr != nil {
		_ = os.Remove(out)
		if err == nil {
			err = werr
		}
		return "", fmt.Errorf("ffmpeg: %v: %s", err, strings.TrimSpace(msg.String()))
	}
	return out, nil
}

// videoRect is area of the card, as fractions, in the video's pixels, on
// even ones (yuv420p's).
func videoRect(area [4]float64) image.Rectangle {
	even := func(v float64) int { return max(2, int(v)/2*2) }
	// A literal: image.Rect would swap the corners until Max is set.
	r := image.Rectangle{Min: image.Pt(even(area[0]*cardVideoW), even(area[1]*cardVideoH))}
	r.Max = r.Min.Add(image.Pt(even((area[2]-area[0])*cardVideoW), even((area[3]-area[1])*cardVideoH)))
	return r
}

// frameSource draws an animated sticker's frames, w x h each, which
// ffmpeg scales to place in the video.
type frameSource struct {
	w, h  int
	place image.Rectangle
	loop  time.Duration // one play through
	fx    time.Duration // how long its effect plays; 0 without one
	// draw returns the frame showing t into the video, loop the time into
	// the sticker's loop.
	draw func(t, loop time.Duration) *image.RGBA
}

// stickerFrames reads an animated sticker shown at at in the video: a
// Lottie one drawn at that size, with its effect around it when it has one;
// an animated WebP at its own size (ffmpeg scales it).
func stickerFrames(data []byte, at image.Rectangle) (*frameSource, error) {
	if lottie.IsWAS(data) {
		return lottieFrames(data, at)
	}
	if !webpanim.IsAnimated(data) {
		return nil, errors.New("not an animated sticker")
	}
	a, err := webpanim.Parse(data)
	if err != nil {
		return nil, err
	}
	var loop time.Duration
	for _, f := range a.Frames {
		loop += max(f.Delay, 10*time.Millisecond)
	}
	// Frames come in order, so each step draws the frames up to its time.
	var (
		canvas *image.RGBA
		shown  time.Duration // when the frame on canvas ends, into the loop
	)
	return &frameSource{w: a.Width, h: a.Height, place: at, loop: loop, draw: func(_, t time.Duration) *image.RGBA {
		if t == 0 || canvas == nil {
			a.Rewind()
			shown, canvas = 0, nil
		}
		for canvas == nil || t >= shown && shown < loop {
			c, d, err := a.Next()
			if err != nil {
				break
			}
			canvas, shown = c, shown+max(d, 10*time.Millisecond)
		}
		return canvas
	}}, nil
}

// lottieFrames draws a Lottie sticker at at, and its effect, if any, over
// it: then each frame covers the effect's square, cut to the video.
func lottieFrames(data []byte, at image.Rectangle) (*frameSource, error) {
	a, err := lottie.Load(data)
	if err != nil {
		return nil, err
	}
	loop := a.Duration()
	if loop <= 0 {
		loop = time.Second
	}
	sw, sh := a.Fit(max(at.Dx(), at.Dy()))
	sticker := image.NewRGBA(image.Rect(0, 0, sw, sh))
	// Centered in at, as a picture of another shape is.
	sAt := image.Rectangle{Min: at.Min.Add(image.Pt((at.Dx()-sw)/2, (at.Dy()-sh)/2))}
	sAt.Max = sAt.Min.Add(image.Pt(sw, sh))

	fx, err := lottie.LoadSecondary(data)
	if err != nil {
		return &frameSource{w: sw, h: sh, place: sAt, loop: loop, draw: func(_, t time.Duration) *image.RGBA {
			a.Render(sticker, t.Seconds()*a.FrameRate)
			return sticker
		}}, nil
	}
	// Drawn at its size in the video: Fit stops at the composition's.
	side := int(float64(max(at.Dx(), at.Dy())) * stickerFXScale)
	fw, fh := side, side
	if fx.Width > fx.Height {
		fh = max(1, side*fx.Height/fx.Width)
	} else if fx.Height > fx.Width {
		fw = max(1, side*fx.Width/fx.Height)
	}
	c := at.Min.Add(at.Size().Div(2))
	fxAt := image.Rect(c.X-fw/2, c.Y-fh/2, c.X-fw/2+fw, c.Y-fh/2+fh)
	// The frame: the effect's square within the video, and the sticker.
	place := fxAt.Intersect(image.Rect(0, 0, cardVideoW, cardVideoH)).Union(sAt)
	place.Min.X, place.Min.Y = place.Min.X/2*2, place.Min.Y/2*2
	place.Max.X, place.Max.Y = place.Min.X+(place.Dx()+1)/2*2, place.Min.Y+(place.Dy()+1)/2*2
	effect := image.NewRGBA(image.Rect(0, 0, fw, fh))
	frame := image.NewRGBA(image.Rect(0, 0, place.Dx(), place.Dy()))
	fxDur := fx.Duration()
	return &frameSource{w: place.Dx(), h: place.Dy(), place: place, loop: loop, fx: fxDur, draw: func(abs, t time.Duration) *image.RGBA {
		clear(frame.Pix)
		a.Render(sticker, t.Seconds()*a.FrameRate)
		draw.Draw(frame, sAt.Sub(place.Min), sticker, image.Point{}, draw.Over)
		if abs < fxDur {
			fx.Render(effect, abs.Seconds()*fx.FrameRate)
			draw.Draw(frame, fxAt.Sub(place.Min), effect, image.Point{}, draw.Over)
		}
		return frame
	}}, nil
}

// write pipes n frames, fps a second, the sticker looping, as
// straight-alpha RGBA (Go's is premultiplied).
func (s *frameSource) write(w io.Writer, fps, n int) error {
	bw := bufio.NewWriterSize(w, 1<<16)
	row := make([]byte, 4*s.w)
	step := time.Second / time.Duration(fps)
	for i := range n {
		abs := time.Duration(i) * step
		t := abs % s.loop
		if i > 0 && t < step {
			t = 0 // a new loop starts the animation over
		}
		img := s.draw(abs, t)
		for y := range s.h {
			if img == nil {
				clear(row)
			} else {
				p := img.Pix[y*img.Stride : y*img.Stride+4*s.w]
				for x := 0; x < len(p); x += 4 {
					a := p[x+3]
					row[x+3] = a
					if a == 0 || a == 0xff {
						row[x], row[x+1], row[x+2] = p[x], p[x+1], p[x+2]
						continue
					}
					for c := range 3 {
						row[x+c] = uint8(min(255, (int(p[x+c])*255+int(a)/2)/int(a)))
					}
				}
			}
			if _, err := bw.Write(row); err != nil {
				return err
			}
		}
	}
	return bw.Flush()
}
