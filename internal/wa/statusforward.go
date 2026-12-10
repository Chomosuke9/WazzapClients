package wa

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"math"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/polymorfa/hypermeow"
	"github.com/polymorfa/hypermeow/proto/waE2E"
	"github.com/polymorfa/hypermeow/proto/waStatusAttributions"
	"github.com/polymorfa/hypermeow/types"
	"google.golang.org/protobuf/proto"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// A channel's post shared to status. Phones draw the post's card (the
// channel's picture, name and follower count over the post on the doodle
// wallpaper, on a backdrop of the post's color) into a 1080x1920 JPEG, or
// for a video post a 720x1280 MP4 that plays it in the card, and post that
// as an ordinary photo or video. Its context names the post
// (forwardedNewsletterMessageInfo, content type UPDATE_CARD, the post's
// text as accessibilityText), says it's a reshare from a channel
// (statusAttributions) and of what (statusSourceType); an annotation of the
// photo or video names the channel again with the card's corners, which
// viewers make a link to the channel. Captured from a phone's (December
// 2026); WhatsApp Web can't share a post to status.
//
// The UI draws the card (ui/statuscard.go); a video's is made here with the
// system's ffmpeg, the video laid over the card's picture, and an animated
// sticker's the same way (stickercard.go).

// channelColumn writes a status's channel origin and where its picture
// shows the card as wz_status.channel keeps them: the JID, the post's
// server ID, the name and the card's area, a line each.
func channelColumn(o *model.ChannelOrigin, area [4]float64) string {
	if o == nil {
		return ""
	}
	return fmt.Sprintf("%s\n%d\n%s\n%g %g %g %g", o.ID, o.ServerID, strings.ReplaceAll(o.Name, "\n", " "),
		area[0], area[1], area[2], area[3])
}

func readChannelColumn(s string) (*model.ChannelOrigin, [4]float64) {
	var area [4]float64
	l := strings.SplitN(s, "\n", 4)
	if l[0] == "" {
		return nil, area
	}
	o := &model.ChannelOrigin{ID: l[0]}
	if len(l) > 1 {
		o.ServerID, _ = strconv.Atoi(l[1])
	}
	if len(l) > 2 {
		o.Name = l[2]
	}
	if len(l) > 3 {
		_, _ = fmt.Sscanf(l[3], "%g %g %g %g", &area[0], &area[1], &area[2], &area[3])
	}
	return o, area
}

// cardArea is where a status's picture shows a channel's card: the bounds
// of its annotation that names a channel, as fractions of the picture.
func cardArea(m *waE2E.Message) (area [4]float64) {
	anns := m.GetImageMessage().GetAnnotations()
	if v := m.GetVideoMessage(); v != nil {
		anns = v.GetAnnotations()
	}
	for _, a := range anns {
		if a.GetNewsletter() == nil || len(a.GetPolygonVertices()) == 0 {
			continue
		}
		area = [4]float64{1, 1, 0, 0}
		for _, p := range a.GetPolygonVertices() {
			x, y := p.GetX(), p.GetY()
			area[0], area[1] = min(area[0], x), min(area[1], y)
			area[2], area[3] = max(area[2], x), max(area[3], y)
		}
		if area[0] < area[2] && area[1] < area[3] {
			return area
		}
		return [4]float64{}
	}
	return area
}

// shareStatus posts p, a picture of a channel's post's card
// (model.StatusShare): as it is, or for a video or GIF post as a video of
// the post playing on it. p.File is removed once read.
func (b *Backend) shareStatus(cli *whatsmeow.Client, p model.StatusPost) {
	sh := p.Share
	done := func() {
		_ = os.Remove(p.File.Path)
		if sh.Base != "" {
			_ = os.Remove(sh.Base)
		}
	}
	ctx := b.ctx
	raw, ok := b.store.message(ctx, sh.Post.ChatID, sh.Post.ID)
	var f *waE2E.ContextInfo_ForwardedNewsletterMessageInfo
	if ok {
		f = b.forwardedFrom(ctx, &raw, types.StatusBroadcastJID)
	}
	if f == nil || p.File == nil {
		done()
		b.emit(model.NoticeEvent{Text: "This message can't be shared to status."})
		return
	}
	f.ContentType = waE2E.ContextInfo_ForwardedNewsletterMessageInfo_UPDATE_CARD.Enum()
	f.AccessibilityText = proto.String(raw.Text)
	o := channelOrigin(&waE2E.ContextInfo{ForwardedNewsletterMessageInfo: f})
	ex := &statusExtra{
		ci: &waE2E.ContextInfo{
			ForwardedNewsletterMessageInfo: f,
			StatusSourceType:               waE2E.ContextInfo_IMAGE.Enum(),
			StatusAttributions: []*waStatusAttributions.StatusAttribution{{
				Type: waStatusAttributions.StatusAttribution_RESHARE.Enum(),
				AttributionData: &waStatusAttributions.StatusAttribution_StatusReshare_{StatusReshare: &waStatusAttributions.StatusAttribution_StatusReshare{
					Source: waStatusAttributions.StatusAttribution_StatusReshare_CHANNEL_RESHARE.Enum(),
					Metadata: &waStatusAttributions.StatusAttribution_StatusReshare_Metadata{
						ChannelJID: proto.String(f.GetNewsletterJID()), ChannelMessageID: proto.Int32(f.GetServerMessageID()),
					},
				}},
			}},
		},
		ann: []*waE2E.InteractiveAnnotation{{
			Action:          &waE2E.InteractiveAnnotation_Newsletter{Newsletter: proto.Clone(f).(*waE2E.ContextInfo_ForwardedNewsletterMessageInfo)},
			PolygonVertices: corners(sh.Card),
		}},
		done: done,
	}
	st := storedStatus{
		id:      cli.GenerateMessageID(),
		sender:  b.ownJID("").String(),
		fromMe:  true,
		ts:      time.Now(),
		channel: channelColumn(o, sh.Card),
	}
	sticker := raw.Media == model.MediaSticker && sh.Base != ""
	video := (raw.Media == model.MediaVideo || raw.Media == model.MediaGIF || sticker) && sh.Media[2] > sh.Media[0]
	if _, err := exec.LookPath("ffmpeg"); err != nil || !video {
		// Without ffmpeg a video's or animated sticker's card shows its
		// still picture.
		b.postStatusFile(cli, p, st, ex)
		return
	}
	enc := cardEncoding(p.File.Quality)
	go func() {
		var out string
		var err error
		if sticker {
			out, err = b.stickerCardVideo(raw.Message, sh.Base, sh.Media, enc)
		} else {
			out, err = b.cardVideo(raw.Message, p.File.Path, sh.Media, sh.Radius, enc)
		}
		if err != nil {
			b.log.Warnf("share %s to status as a video: %v", raw.ID, err)
			b.postStatusFile(cli, p, st, ex) // its card's still picture
			return
		}
		done()
		ex.done = func() { _ = os.Remove(out) }
		ex.ci.StatusSourceType = waE2E.ContextInfo_VIDEO.Enum()
		vp := model.StatusPost{File: &model.Attachment{Path: out, Media: model.MediaVideo}}
		b.postStatusFile(cli, vp, st, ex)
	}()
}

// corners are an area's corners, clockwise from the top left, as an
// annotation's polygon.
func corners(a [4]float64) []*waE2E.Point {
	pt := func(x, y float64) *waE2E.Point { return &waE2E.Point{X: proto.Float64(x), Y: proto.Float64(y)} }
	return []*waE2E.Point{pt(a[0], a[1]), pt(a[2], a[1]), pt(a[2], a[3]), pt(a[0], a[3])}
}

// Phones send a video post's card at 720x1280, at most a status's minute.
const (
	cardVideoW, cardVideoH = 720, 1280
	cardVideoMax           = 60
)

// cardVideo makes the video of a video post's card: the post's video,
// downloaded if it isn't yet, scaled into area of the card's picture at
// still, its corners rounded by radius (a fraction of the card's width) as
// the picture's are, with its sound, encoded as enc says. It returns a
// temporary MP4 to remove.
func (b *Backend) cardVideo(post *model.Message, still string, area [4]float64, radius float64, enc cardEnc) (string, error) {
	src := b.mediaFilePath(post)
	if _, err := os.Stat(src); err != nil {
		t := b.beginTransfer(post.ChatID, post.ID, false)
		ok := b.downloadFile(t, post, src)
		t.end()
		b.emit(model.MediaEvent{ChatID: post.ChatID, MsgID: post.ID, Failed: !ok})
		if !ok {
			return "", errors.New("couldn't download the video")
		}
	}
	even := func(v float64) int { return max(2, int(v)/2*2) }
	x, y := even(area[0]*cardVideoW), even(area[1]*cardVideoH)
	w, h := even((area[2]-area[0])*cardVideoW), even((area[3]-area[1])*cardVideoH)
	// Files of this share's own: another share of the same post may be
	// drawing its card at the same time.
	out, err := cardTemp(".mp4")
	if err != nil {
		return "", err
	}
	mask, err := cardTemp("-mask.png")
	if err != nil {
		_ = os.Remove(out)
		return "", err
	}
	defer os.Remove(mask)
	if err := writeRoundMask(mask, w, h, radius*cardVideoW); err != nil {
		_ = os.Remove(out)
		return "", err
	}
	ctx, cancel := context.WithTimeout(b.ctx, 10*time.Minute)
	defer cancel()
	// The video fills its place, cut around its middle as the still's
	// picture is (under a quote or over a caption it's as wide as the
	// bubble). One scale goes by the shape it shows (dar: a video stored
	// at 720x576 shows at 4:3), so it's cut only where that differs from
	// its place's, and never made bigger than filling it needs. The
	// mask's alpha cuts its corners, showing the still's rounded ones
	// under it.
	const dar = `a*if(gt(sar\,0)\,sar\,1)` // unknown sample aspect: square
	fill := fmt.Sprintf(`scale=w=ceil(if(gt(%[1]s\,%[2]d/%[3]d)\,%[3]d*%[1]s\,%[2]d)/2)*2`+
		`:h=ceil(if(gt(%[1]s\,%[2]d/%[3]d)\,%[3]d\,%[2]d/(%[1]s))/2)*2,crop=%[2]d:%[3]d`, dar, w, h)
	filter := fmt.Sprintf("[0:v]scale=%d:%d,setsar=1[bg];[1:v]%s,setsar=1,format=rgba[v0];[2:v]format=gray[m];"+
		"[v0][m]alphamerge=shortest=1[v];[bg][v]overlay=%d:%d:shortest=1,"+cardOutFormat+"[out]",
		cardVideoW, cardVideoH, fill, x, y)
	cmd := exec.CommandContext(ctx, "ffmpeg", "-y", "-loglevel", "error",
		"-loop", "1", "-framerate", strconv.Itoa(enc.fps), "-i", still, "-i", src,
		"-loop", "1", "-framerate", strconv.Itoa(enc.fps), "-i", mask, "-filter_complex", filter,
		"-map", "[out]", "-map", "1:a?", "-t", strconv.Itoa(cardVideoMax),
		"-c:v", "libx264", "-preset", "veryfast", "-crf", strconv.Itoa(enc.crf), "-r", strconv.Itoa(enc.fps),
		"-c:a", "aac", "-b:a", "128k", "-movflags", "+faststart", "-color_range", "tv", "-colorspace", "bt709",
		"-color_primaries", "bt709", "-color_trc", "bt709", out)
	if msg, err := cmd.CombinedOutput(); err != nil {
		_ = os.Remove(out)
		return "", fmt.Errorf("ffmpeg: %v: %s", err, strings.TrimSpace(string(msg)))
	}
	return out, nil
}

// writeRoundMask writes a w x h grayscale PNG, white inside a rectangle
// whose corners are rounded by r px (anti-aliased) and black outside.
func writeRoundMask(path string, w, h int, r float64) error {
	r = min(r, float64(min(w, h))/2)
	m := image.NewGray(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			// The distance past the corner's circle, from the pixel's center.
			px, py := float64(x)+0.5, float64(y)+0.5
			cx := min(max(px, r), float64(w)-r)
			cy := min(max(py, r), float64(h)-r)
			d := math.Hypot(px-cx, py-cy) - r
			a := min(max(0.5-d, 0), 1)
			m.Pix[y*m.Stride+x] = uint8(a*255 + 0.5)
		}
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	if err := png.Encode(f, m); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// cardTemp makes an empty temporary file for a card's video, named to end
// in suffix, which ffmpeg then writes over.
func cardTemp(suffix string) (string, error) {
	f, err := os.CreateTemp("", "wazzap-card-*"+suffix)
	if err != nil {
		return "", err
	}
	name := f.Name()
	if err := f.Close(); err != nil {
		_ = os.Remove(name)
		return "", err
	}
	return name, nil
}
