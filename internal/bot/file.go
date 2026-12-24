package bot

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"path"
	"slices"
	"strings"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// A flow as a file (.flow.json), or several in a zip, to give to someone or
// take to another account. It has the blocks and wires alone: not what the
// flow remembers, nor what's only on this computer or account (chats, files
// and snippets), which whoever imports it chooses again.

// FlowExt ends the name of a flow's file.
const FlowExt = ".flow.json"

const (
	// fileVersion is the format written. A file of a later one is refused.
	fileVersion = 1
	// MaxFlowFile is the size of the biggest flow's file, and MaxFlowZip
	// that of a zip.
	MaxFlowFile = 4 << 20
	MaxFlowZip  = 32 << 20
	// maxZipped is how much of a zip is unpacked, and maxFlows how many
	// flows are taken from it.
	maxZipped  = 16 << 20
	maxFlows   = 200
	maxBlocks  = 2000
	maxZipList = 5000
)

// flowFile is what's in a file.
type flowFile struct {
	Version int    `json:"wazzapFlow"`
	Name    string `json:"name"`
	About   string `json:"about,omitempty"`
	*Flow
}

// Shared is a flow read from a file.
type Shared struct {
	Name, About string
	Flow        *Flow
}

// apart is f without what's this account's or computer's.
func (f *Flow) apart() *Flow {
	out := &Flow{Blocks: slices.Clone(f.Blocks), Links: slices.Clone(f.Links)}
	for i := range out.Blocks {
		b := &out.Blocks[i]
		b.Chat, b.Chats, b.Path, b.Snippet = "", nil, "", 0
		if b.Message != nil {
			d := b.Message.Draft.Clone()
			d.Header.File, d.Header.Thumb = "", nil
			for j := range d.Cards {
				d.Cards[j].Header.File, d.Cards[j].Header.Thumb = "", nil
			}
			b.Message = &Interactive{Draft: *d}
		}
	}
	return out
}

// WriteFlow is a flow as a file.
func WriteFlow(name, about string, f *Flow) ([]byte, error) {
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	err := enc.Encode(flowFile{fileVersion, name, about, f.apart()})
	return out.Bytes(), err
}

// ZipFlows is several flows in a zip.
func ZipFlows(flows []Shared) ([]byte, error) {
	var out bytes.Buffer
	z := zip.NewWriter(&out)
	used := map[string]bool{}
	for _, x := range flows {
		d, err := WriteFlow(x.Name, x.About, x.Flow)
		if err != nil {
			return nil, err
		}
		base := strings.TrimSuffix(FlowFile(x.Name), FlowExt)
		name := base
		for i := 2; used[strings.ToLower(name)]; i++ {
			name = fmt.Sprintf("%s-%d", base, i)
		}
		used[strings.ToLower(name)] = true
		w, err := z.Create(name + FlowExt)
		if err == nil {
			_, err = w.Write(d)
		}
		if err != nil {
			return nil, err
		}
	}
	err := z.Close()
	return out.Bytes(), err
}

// FlowFile is the name of the file a flow goes in: letters, digits and
// dashes, which every system takes.
func FlowFile(name string) string {
	s := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			return r
		case r >= 'A' && r <= 'Z':
			return r + 'a' - 'A'
		}
		return ' '
	}, name)
	s = strings.Join(strings.Fields(s), "-")
	if len(s) > 60 {
		s = strings.Trim(s[:60], "-")
	}
	if s == "" {
		s = "flow"
	}
	return s + FlowExt
}

// ReadFlows reads a flow's file, or a zip of them. skipped says what in a
// zip looks like a flow and can't be read, each with why.
func ReadFlows(data []byte) (flows []Shared, skipped []string, err error) {
	if !bytes.HasPrefix(data, []byte("PK")) {
		x, err := readFlow(data)
		if err != nil {
			return nil, nil, err
		}
		return []Shared{x}, nil, nil
	}
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, nil, errors.New("The zip can't be opened: it's damaged or incomplete.")
	}
	if len(z.File) > maxZipList {
		return nil, nil, errors.New("The zip has too many files.")
	}
	left := int64(maxZipped)
	for _, f := range z.File {
		base := path.Base(strings.ReplaceAll(f.Name, `\`, "/"))
		if f.FileInfo().IsDir() || strings.HasPrefix(base, ".") || strings.HasPrefix(f.Name, "__MACOSX/") || !strings.EqualFold(path.Ext(base), ".json") {
			continue
		}
		if len(flows) == maxFlows {
			return nil, nil, fmt.Errorf("The zip has over %d flows.", maxFlows)
		}
		d, err := unzip(f, min(left, MaxFlowFile))
		left -= int64(len(d))
		var x Shared
		if err == nil {
			x, err = readFlow(d)
		}
		if err != nil {
			skipped = append(skipped, base+": "+err.Error())
			continue
		}
		flows = append(flows, x)
	}
	if len(flows) == 0 {
		if len(skipped) > 0 {
			return nil, nil, errors.New("No flow in the zip can be read. " + skipped[0])
		}
		return nil, nil, errors.New("There are no flows in the zip.")
	}
	return flows, skipped, nil
}

// unzip is a file of a zip. What the zip says of its size isn't trusted.
func unzip(f *zip.File, most int64) ([]byte, error) {
	r, err := f.Open()
	if err != nil {
		return nil, errors.New("It can't be unpacked.")
	}
	defer r.Close()
	d, err := io.ReadAll(io.LimitReader(r, most+1))
	switch {
	case err != nil:
		return d, errors.New("It can't be unpacked.")
	case int64(len(d)) > most:
		return d, errors.New("It's too big.")
	}
	return d, nil
}

// readFlow reads a flow's file, and doubts it: someone else may have made it.
func readFlow(d []byte) (Shared, error) {
	bad := func(s string) (Shared, error) { return Shared{}, errors.New(s) }
	d = bytes.TrimPrefix(d, []byte("\ufeff"))
	if len(d) > MaxFlowFile {
		return bad(fmt.Sprintf("It's over %d MB.", MaxFlowFile>>20))
	}
	var is struct {
		Version int `json:"wazzapFlow"`
	}
	if err := json.Unmarshal(d, &is); err != nil || is.Version < 1 {
		return bad("It isn't a flow of this app.")
	}
	if is.Version > fileVersion {
		return bad("It was made by a newer version of this app. Update to import it.")
	}
	var x flowFile
	if err := json.Unmarshal(d, &x); err != nil {
		return bad("It's damaged: " + strings.TrimPrefix(err.Error(), "json: ") + ".")
	}
	if x.Flow == nil || len(x.Blocks) == 0 {
		return bad("It has no blocks.")
	}
	if len(x.Blocks) > maxBlocks {
		return bad("It has too many blocks.")
	}
	ids := map[int]*Block{}
	for i := range x.Blocks {
		b := &x.Blocks[i]
		if b.ID < 1 || b.ID > 1<<30 || ids[b.ID] != nil {
			return bad("It's damaged: two blocks have the same number.")
		}
		if !slices.Contains(blockKinds, b.Kind) {
			return bad("It has a kind of block this version doesn't know, “" + cut(string(b.Kind)) + "”. Update to import it.")
		}
		b.X, b.Y = min(max(b.X, -1e6), 1e6), min(max(b.Y, -1e6), 1e6)
		ids[b.ID] = b
	}
	f := x.Flow.apart()
	// Wires to nowhere are left out.
	from := map[[2]int]bool{}
	f.Links = slices.DeleteFunc(f.Links, func(l Link) bool {
		a := ids[l.From]
		k := [2]int{l.From, l.Port}
		if a == nil || ids[l.To] == nil || ids[l.To].Starts() || l.Port < 0 || l.Port >= len(a.Paths()) || from[k] {
			return true
		}
		from[k] = true
		return false
	})
	name := strings.Join(strings.Fields(x.Name), " ")
	if r := []rune(name); len(r) > 60 {
		name = string(r[:60])
	}
	if name == "" {
		name = "Flow"
	}
	about := strings.Join(strings.Fields(x.About), " ")
	if r := []rune(about); len(r) > 200 {
		about = string(r[:200]) + "…"
	}
	return Shared{Name: name, About: about, Flow: f}, nil
}

// blockKinds are all the kinds there are.
var blockKinds = []BlockKind{OnMessage, OnJoin, OnLeave, OnReact, OnClock,
	DoSend, DoButtons, DoInteractive, DoFile, DoPoll, DoSnippet, DoForward, DoReact,
	DoAsk, DoIf, DoChoose, DoHours, DoRepeat, DoRandom, DoWait,
	DoSet, DoWeb, DoCode, DoRead, DoDelete, DoGroup}

// Powers is what a flow can do that whoever gets it from someone else should
// know, in a few words each: "run JavaScript", "open example.com".
func (f *Flow) Powers() []string {
	var out []string
	add := func(s string) {
		if !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	code, sites := false, []string{}
	for i := range f.Blocks {
		switch b := &f.Blocks[i]; b.Kind {
		case DoCode:
			code = true
		case DoWeb:
			site := "a site that depends on what's written"
			if u, err := url.Parse(strings.TrimSpace(plainVars(b.Text))); err == nil && u.Host != "" && !strings.Contains(hostOf(b.Text), "{") {
				site = u.Host
			}
			if !slices.Contains(sites, site) {
				sites = append(sites, site)
			}
		}
	}
	if code {
		add("run JavaScript")
	}
	for _, s := range sites {
		add("open " + s)
	}
	for i := range f.Blocks {
		switch b := &f.Blocks[i]; b.Kind {
		case DoDelete:
			add("delete messages")
		case DoGroup:
			if b.How == GroupKick {
				add("remove people from groups")
			} else {
				add("change groups and their admins")
			}
		}
	}
	return out
}

// hostOf is an address's part before its path.
func hostOf(at string) string {
	_, s, _ := strings.Cut(at, "://")
	if i := strings.IndexAny(s, "/?#"); i >= 0 {
		s = s[:i]
	}
	return s
}

// Strays reports whether a flow has something its file goes without: a chat,
// a file of this computer or a snippet.
func (f *Flow) Strays() bool {
	return slices.ContainsFunc(f.Blocks, func(b Block) bool {
		if b.Message != nil {
			d := &b.Message.Draft
			if d.Header.File != "" || slices.ContainsFunc(d.Cards, func(c model.IxCard) bool { return c.Header.File != "" }) {
				return true
			}
		}
		return b.Chat != "" || len(b.Chats) > 0 || b.Path != "" || b.Snippet != 0
	})
}

// RunsCode reports whether a flow has JavaScript, which can do anything.
func (f *Flow) RunsCode() bool {
	return slices.ContainsFunc(f.Blocks, func(b Block) bool { return b.Kind == DoCode })
}

// Import keeps flows as bots, switched off, and returns the IDs of the new
// ones. One that's here already under its name, but for what's chosen again,
// is left out; another flow of that name gets a number.
func (b *Backend) Import(flows []Shared) (ids []string, err error) {
	same := func(f *Flow) string { d, _ := json.Marshal(f.apart()); return string(d) }
	here := map[string]string{}
	for _, x := range b.bots {
		here[x.Name] = ""
		if x.Flow != nil {
			here[x.Name] = same(x.Flow)
		}
	}
	bots := slices.Clone(b.bots)
	for _, x := range flows {
		is := same(x.Flow)
		name, taken := x.Name, false
		for i := 2; ; i++ {
			had, ok := here[name]
			if !ok {
				break
			}
			if taken = had == is; taken {
				break
			}
			name = fmt.Sprintf("%s (%d)", x.Name, i)
		}
		if taken {
			continue
		}
		here[name] = is
		id := newID()
		bots = append(bots, &Bot{ID: id, Name: name, Flow: x.Flow})
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		return nil, nil
	}
	return ids, b.keep(bots)
}
