package ui

import (
	"bytes"
	"image"
	"image/draw"
	_ "image/jpeg"
	_ "image/png"
	"strings"
	"sync"
	"time"

	"gioui.org/f32"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	_ "golang.org/x/image/webp" // stickers

	"github.com/chomosuke9/wazzapclients/internal/lottie"
	"github.com/chomosuke9/wazzapclients/internal/offheap"
	"github.com/chomosuke9/wazzapclients/internal/photo"
	"github.com/chomosuke9/wazzapclients/internal/webpanim"
)

type imgState int

const (
	imgLoading imgState = iota
	imgReady
	imgMissing
)

// imgEntry is an image of the cache. The UI reads one without the cache's
// lock for the rest of its frame, so an entry never changes once get
// returned it, but for used: a load puts a new entry in its place.
type imgEntry struct {
	state imgState
	op    paint.ImageOp
	size  image.Point
	used  int64 // frame counter of last use, for eviction; under imageCache.mu
	bytes int   // decoded size, counted in imageCache.bytes
	// animated is set for animated stickers; the image is their first frame.
	animated bool
	// live is set for a playing GIF's current frame (gifFrame), which
	// isn't cached: its bubble shows no play button.
	live bool
	// empty is set when load returned nothing: the media isn't downloaded
	// yet, or the download failed. It is asked for again after retryAfter.
	empty    bool
	loadedAt time.Time
	// shrunk is set when the picture was scaled down, to fit asked pixels
	// (or to be askedW wide): asking for a bigger one decodes it again.
	shrunk        bool
	asked, askedW int
}

// fits reports whether a ready picture is big enough to show side pixels
// across, give or take a little.
func (e *imgEntry) fits(side int) bool {
	return !e.shrunk || side*10 <= max(e.asked, e.size.X, e.size.Y)*11
}

// covers reports the same of a picture shown w pixels wide.
func (e *imgEntry) covers(w int) bool {
	return !e.shrunk || w*10 <= max(e.askedW, e.size.X)*11
}

// retryAfter is how long missing media waits before it's asked for again.
// A download can fail without an event (offline, a timeout), and the
// backend only queues one when asked.
const retryAfter = 15 * time.Second

// imageCache decodes and downscales images off the UI goroutine. Decoded
// bitmaps are the biggest memory cost of a chat app, so entries are capped
// and evicted least-recently-used first, by count and by decoded size.
type imageCache struct {
	// seq counts the pictures that finished loading, and doneAt is the
	// count each key finished at: a row laid out before a picture it
	// asked for finished is laid out again (rowcache.go).
	seq    uint64
	doneAt map[string]uint64
	// keys, while set, collects the keys asked for: the pictures a row
	// laid out uses, which a replay of it marks as drawn (rowcache.go).
	keys       *[]string
	mu         sync.Mutex
	m          map[string]*imgEntry
	growing    map[string]bool // pictures decoding again, bigger
	frame      int64
	limit      int // entries
	budget     int // decoded bytes
	bytes      int
	invalidate func()
	// inline loads pictures in get itself, for a test that compares frames.
	inline bool
}

func newImageCache(limit, budget int) *imageCache {
	return &imageCache{m: make(map[string]*imgEntry), limit: limit, budget: budget}
}

// resize sets the cache's budget, its entry limit growing with it. Any
// excess goes at the end of the frame.
func (c *imageCache) resize(budget int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.limit, c.budget = max(60, int(int64(240)*int64(budget)/(32<<20))), budget
}

// usage returns the decoded bytes held and the budget.
func (c *imageCache) usage() (held, budget int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.bytes, c.budget
}

// decodeSlots limits how many images decode at once. A full-size photo
// takes tens of MB while it decodes, and opening a chat full of them
// would otherwise decode them all in parallel and grow the heap for good.
// A big picture takes every slot and decodes alone: Go's JPEG decoder
// keeps all of a progressive JPEG's coefficients (most WhatsApp photos
// are progressive), about 7.5 bytes a pixel, 93 MB for 12 megapixels.
var (
	decodeSlots = make(chan struct{}, 2)
	decodeBig   sync.Mutex // held while a big decode gathers its slots
)

// bigDecode is the pixel count from which a picture decodes alone.
const bigDecode = 4 << 20

// acquireDecode waits for decode slots for data, and returns how to give
// them back.
func acquireDecode(data []byte) (release func()) {
	n := 1
	if c, _, err := image.DecodeConfig(bytes.NewReader(data)); err == nil && c.Width*c.Height >= bigDecode {
		n = cap(decodeSlots)
		decodeBig.Lock()
		defer decodeBig.Unlock()
	}
	for range n {
		decodeSlots <- struct{}{}
	}
	return func() {
		for range n {
			<-decodeSlots
		}
	}
}

// get returns the entry for key, loading it in the background (load may
// block; it runs on its own goroutine) when it isn't cached yet.
func (c *imageCache) get(key string, maxSide int, load func() []byte) *imgEntry {
	return c.getSized(key, load, func(data []byte) (image.Image, bool) { return decodeScaled(data, maxSide) },
		func(e *imgEntry) bool { return e.fits(maxSide) }, imgEntry{asked: maxSide})
}

// getWide is get for a picture shown w pixels wide and cropped: a tall
// one is decoded taller than w rather than scaled up to its place.
func (c *imageCache) getWide(key string, w int, load func() []byte) *imgEntry {
	return c.getWideUpTo(key, w, 4, load)
}

// getWideUpTo is getWide decoding a tall picture at most tall times w.
func (c *imageCache) getWideUpTo(key string, w, tall int, load func() []byte) *imgEntry {
	return c.getSized(key, load, func(data []byte) (image.Image, bool) {
		side := w
		if cfg, _, err := image.DecodeConfig(bytes.NewReader(data)); err == nil && cfg.Width > 0 && cfg.Height > cfg.Width {
			side = min((w*cfg.Height+cfg.Width-1)/cfg.Width, tall*w)
		}
		return decodeScaled(data, side)
	}, func(e *imgEntry) bool { return e.covers(w) }, imgEntry{askedW: w})
}

// blurSide is how many pixels across a blurred picture keeps. Scaled up
// to its place, it shows colors and nothing more.
const blurSide = 12

// getBlurred is get for a picture blurred past recognition (privacy mode):
// decoded blurSide px across and softened, so scaling it up blurs it
// further. It costs a few hundred bytes.
func (c *imageCache) getBlurred(key string, load func() []byte) *imgEntry {
	return c.getWith("blur:"+key, load, func(data []byte) (image.Image, bool) {
		img, _ := decodeScaled(data, blurSide)
		if img == nil {
			return nil, false
		}
		return boxBlur(boxBlur(img)), false
	})
}

// boxBlur averages each pixel with its neighbors, the edges repeating.
func boxBlur(src image.Image) *image.RGBA {
	b := src.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			var r, g, bl, a uint32
			for dy := -1; dy <= 1; dy++ {
				for dx := -1; dx <= 1; dx++ {
					sx := min(max(x+dx, 0), b.Dx()-1)
					sy := min(max(y+dy, 0), b.Dy()-1)
					pr, pg, pb, pa := src.At(b.Min.X+sx, b.Min.Y+sy).RGBA()
					r, g, bl, a = r+pr, g+pg, bl+pb, a+pa
				}
			}
			i := dst.PixOffset(x, y)
			dst.Pix[i], dst.Pix[i+1], dst.Pix[i+2], dst.Pix[i+3] = uint8(r/9>>8), uint8(g/9>>8), uint8(bl/9>>8), uint8(a/9>>8)
		}
	}
	return dst
}

// getWith is get with its own way to decode the loaded data.
func (c *imageCache) getWith(key string, load func() []byte, decode func([]byte) (image.Image, bool)) *imgEntry {
	return c.getSized(key, load, decode, nil, imgEntry{})
}

// getSized is getWith for a picture whose size depends on the place it's
// shown: one decoded for a smaller place (a quote's thumbnail, a gallery
// tile) that isn't enough is decoded again, and shows as it is meanwhile.
// ask is what is asked of it, for its entry.
func (c *imageCache) getSized(key string, load func() []byte, decode func([]byte) (image.Image, bool), enough func(*imgEntry) bool, ask imgEntry) *imgEntry {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.keys != nil {
		*c.keys = append(*c.keys, key)
	}
	e, ok := c.m[key]
	grow := false // decoding a ready picture again, bigger
	if ok && e.empty && time.Since(e.loadedAt) >= retryAfter {
		c.remove(key)
		ok = false
	}
	if ok {
		e.used = c.frame
		if e.state != imgReady || enough == nil || enough(e) || c.growing[key] {
			return e
		}
		if c.growing == nil {
			c.growing = make(map[string]bool)
		}
		c.growing[key] = true
		grow = true
		ask.asked, ask.askedW = max(ask.asked, e.asked), max(ask.askedW, e.askedW)
	} else {
		e = &imgEntry{state: imgLoading, used: c.frame}
		c.m[key] = e
	}
	fetch := func() {
		data := load()
		release := acquireDecode(data)
		img, animated := decode(data)
		release()
		// Not into e, which the UI may be reading: into the entry that
		// replaces it.
		done := &imgEntry{state: imgMissing, empty: len(data) == 0, loadedAt: time.Now()}
		if img != nil {
			img = outsideHeap(img)
			done = &imgEntry{state: imgReady, op: paint.NewImageOp(img), size: img.Bounds().Size(),
				animated: animated, loadedAt: done.loadedAt, asked: ask.asked, askedW: ask.askedW}
			done.bytes = 4 * done.size.X * done.size.Y
			done.shrunk = enough != nil && scaledDown(data, done.size)
		}
		c.mu.Lock()
		if grow {
			delete(c.growing, key)
		}
		if c.m[key] == e { // not forgotten meanwhile
			done.used = e.used
			if grow && done.state != imgReady {
				// It didn't come this time: keep the smaller one, and
				// don't ask for this size again.
				kept := *e
				kept.asked, kept.askedW = ask.asked, ask.askedW
				done = &kept
			}
			c.bytes += done.bytes - e.bytes
			c.m[key] = done
			c.seq++
			if c.doneAt == nil {
				c.doneAt = make(map[string]uint64)
			}
			c.doneAt[key] = c.seq
		}
		c.mu.Unlock()
		if c.invalidate != nil {
			c.invalidate()
		}
	}
	if c.inline {
		c.mu.Unlock()
		fetch()
		c.mu.Lock()
		if done := c.m[key]; done != nil {
			return done
		}
		return e
	}
	go fetch()
	return e
}

// offheapMin is the size in bytes from which a cached picture's pixels are
// kept outside the Go heap: the system hands that memory out in 64 KB
// steps of address space, so smaller ones (profile pictures) stay in it.
const offheapMin = 64 << 10

// outsideHeap returns img with its pixels outside the Go heap. The cache
// keeps its pictures a long time, and in the heap each MB of them let the
// GC leave as much garbage again or more before it collects (2 MB at the
// GC target of 200 that Settings > Performance offers): a full cache of
// 128 MB made room for 256 MB of garbage. The ImageOp made from the
// picture keeps it, and so its pixels, reachable.
func outsideHeap(img image.Image) image.Image {
	src, ok := img.(*image.RGBA)
	if !ok || len(src.Pix) < offheapMin || src.Stride != 4*src.Rect.Dx() {
		return img
	}
	dst := offheap.NewRGBA(image.Rectangle{Max: src.Rect.Size()})
	copy(dst.Pix, src.Pix)
	return dst
}

// forget drops key so the next get reloads it.
func (c *imageCache) forget(key string) {
	c.mu.Lock()
	c.remove(key)
	c.mu.Unlock()
}

// forgetPrefix drops every entry whose key starts with prefix.
func (c *imageCache) forgetPrefix(prefix string) {
	c.mu.Lock()
	for k := range c.m {
		if strings.HasPrefix(k, prefix) {
			c.remove(k)
		}
	}
	c.mu.Unlock()
}

func (c *imageCache) remove(key string) {
	if e, ok := c.m[key]; ok {
		c.bytes -= e.bytes
		delete(c.m, key)
	}
	delete(c.doneAt, key)
}

// clearAll drops every picture that has loaded, so the next get loads it
// again (the emoji pictures, when the emoji style changes).
func (c *imageCache) clearAll() {
	c.mu.Lock()
	for k, e := range c.m {
		if e.state != imgLoading {
			c.remove(k)
		}
	}
	c.mu.Unlock()
}

// retryMissing drops media that wasn't there, so the next get asks the
// backend again. Called when the connection comes back.
func (c *imageCache) retryMissing() {
	c.mu.Lock()
	for k, e := range c.m {
		if e.empty {
			c.remove(k)
		}
	}
	c.mu.Unlock()
}

// endFrame evicts least recently used entries beyond the limits. Images
// drawn in the frame that just ended stay.
func (c *imageCache) endFrame() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.frame++
	for len(c.m) > c.limit || c.bytes > c.budget {
		oldest, key := c.frame-1, ""
		for k, e := range c.m {
			if e.state != imgLoading && e.used < oldest {
				oldest, key = e.used, k
			}
		}
		if key == "" {
			return
		}
		c.remove(key)
	}
}

// scaledDown reports whether a picture decoded from data to size could be
// decoded bigger.
func scaledDown(data []byte, size image.Point) bool {
	if lottie.IsWAS(data) || webpanim.IsAnimated(data) {
		return true // drawn from shapes, or of a size DecodeConfig can't tell
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	return err == nil && (cfg.Width > size.X || cfg.Height > size.Y)
}

// decodeScaled decodes an image to fit in maxSide. Animated stickers (WebP,
// or Lottie's .was) decode to their first frame, and animated is set.
func decodeScaled(data []byte, maxSide int) (img image.Image, animated bool) {
	if len(data) == 0 {
		return nil, false
	}
	if lottie.IsWAS(data) {
		// A Lottie sticker: its first frame, drawn at the size it shows.
		a, err := lottie.Load(data)
		if err != nil {
			return nil, false
		}
		w, h := a.Fit(maxSide)
		dst := image.NewRGBA(image.Rect(0, 0, w, h))
		a.Render(dst, 0)
		return dst, true
	}
	var src image.Image
	if webpanim.IsAnimated(data) {
		a, err := webpanim.Parse(data)
		if err != nil {
			return nil, false
		}
		if src, _, err = a.Next(); err != nil {
			return nil, false
		}
		animated = true
	} else {
		var err error
		if src, _, err = image.Decode(bytes.NewReader(data)); err != nil {
			return nil, false
		}
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w == 0 || h == 0 {
		return nil, false
	}
	if s := max(w, h); s > maxSide {
		w, h = max(1, w*maxSide/s), max(1, h*maxSide/s)
	}
	if w != b.Dx() || h != b.Dy() {
		return photo.Shrink(src, w, h), animated
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(dst, dst.Bounds(), src, b.Min, draw.Src)
	return dst, animated
}

// paintCover paints img scaled to cover r (like CSS object-fit: cover),
// clipped to the current clip.
func paintCover(gtx C, img paint.ImageOp, size image.Point, r image.Rectangle) {
	paintCoverFlip(gtx, img, size, r, false)
}

// paintCoverFlip is paintCover, with the picture mirrored left to right
// when flip is set. The clip isn't under the mirroring, which would make
// it a path.
func paintCoverFlip(gtx C, img paint.ImageOp, size image.Point, r image.Rectangle, flip bool) {
	defer clip.Rect(r).Push(gtx.Ops).Pop()
	s := max(float32(r.Dx())/float32(size.X), float32(r.Dy())/float32(size.Y))
	off := f32.Pt(
		float32(r.Min.X)+(float32(r.Dx())-float32(size.X)*s)/2,
		float32(r.Min.Y)+(float32(r.Dy())-float32(size.Y)*s)/2,
	)
	sx := s
	if flip {
		sx, off.X = -s, off.X+float32(size.X)*s
	}
	defer op.Affine(f32.AffineId().Scale(f32.Point{}, f32.Pt(sx, s)).Offset(off)).Push(gtx.Ops).Pop()
	img.Filter = paint.FilterLinear
	img.Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)
}

// touch marks the pictures of keys as drawn this frame, as a get would,
// for a row drawn from a recording of its layout (rowcache.go). Without
// it the cache evicted what replayed rows showed, and they showed a
// placeholder, or no emoji, the next time they were laid out.
func (c *imageCache) touch(keys []string) {
	if len(keys) == 0 {
		return
	}
	c.mu.Lock()
	for _, k := range keys {
		if e, ok := c.m[k]; ok {
			e.used = c.frame
		}
	}
	c.mu.Unlock()
}

// collect sets where the keys asked for go from now on (nil: nowhere) and
// returns where they went before.
func (c *imageCache) collect(keys *[]string) *[]string {
	c.mu.Lock()
	prev := c.keys
	c.keys = keys
	c.mu.Unlock()
	return prev
}

// loaded is the count of pictures that finished loading so far.
func (c *imageCache) loaded() uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.seq
}

// loadedSince reports whether a picture of keys finished loading after
// the count since, or is no longer in the cache: evicted, its record of
// finishing went with it, and a row that drew it loading must ask again.
func (c *imageCache) loadedSince(keys []string, since uint64) bool {
	if len(keys) == 0 {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, k := range keys {
		if c.m[k] == nil || c.seq != since && c.doneAt[k] > since {
			return true
		}
	}
	return false
}
