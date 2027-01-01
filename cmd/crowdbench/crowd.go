package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"log"
	"math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	whatsmeow "github.com/polymorfa/hypermeow"
	waBinary "github.com/polymorfa/hypermeow/binary"
	"github.com/polymorfa/hypermeow/proto/waE2E"
	"github.com/polymorfa/hypermeow/store"
	"github.com/polymorfa/hypermeow/store/sqlstore"
	"github.com/polymorfa/hypermeow/types"
	"github.com/polymorfa/hypermeow/types/events"
	waLog "github.com/polymorfa/hypermeow/util/log"
	"google.golang.org/protobuf/proto"
	_ "modernc.org/sqlite"
)

// crowd is the made-up people: clients of their own, in this process, so
// what the app costs is measured apart from them.
type crowd struct {
	ctx    context.Context
	srv    *server
	db     *sql.DB
	store  *sqlstore.Container
	people []*person
	talk   int // the first so many write

	media *media
	// app has the numbers and LIDs the app's account goes by, and answers
	// gets the messages it sends the group.
	app     atomic.Pointer[map[string]bool]
	answers chan *waE2E.Message
	// reads gets a word for each read receipt the app sends.
	reads chan struct{}

	about sync.Map // message ID to what it was, for those that get lost
	sent  sync.Map // message ID to the time.Time it was sent, until its receipt
	mu    sync.Mutex
	took  []time.Duration // from a private message's sending to its receipt
}

type person struct {
	n     int
	phone string
	cli   *whatsmeow.Client
	up    chan struct{} // closed once it's logged in
	once  sync.Once
	rnd   *rand.Rand
}

// server is a PrivWa server and its panel. Everything here goes there,
// whatever host it asks for: a test must never reach WhatsApp.
type server struct {
	addr string // host:port
	pass string
	ca   [32]byte
	cert []byte // PEM: its certificate, for files, in WhatsApp's names
	http *http.Client
}

func newServer(ctx context.Context, addr, pass string) (*server, error) {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.Proxy = nil
	d := &net.Dialer{Timeout: 15 * time.Second}
	t.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return d.DialContext(ctx, network, addr)
	}
	s := &server{addr: addr, pass: pass, http: &http.Client{Transport: t}}
	var noise struct {
		CA string `json:"ca_root_public"`
	}
	if err := s.api(ctx, "GET", "/api/noise", nil, &noise); err != nil {
		return nil, err
	}
	ca, err := hex.DecodeString(noise.CA)
	if err != nil || len(ca) != len(s.ca) {
		return nil, fmt.Errorf("the server's Noise key: %q", noise.CA)
	}
	s.ca = [32]byte(ca)
	// It signs its certificate itself: the app is told to trust that one.
	conn, err := tls.DialWithDialer(d, "tcp", addr, &tls.Config{ServerName: "mmg.whatsapp.net", InsecureSkipVerify: true})
	if err != nil {
		return nil, fmt.Errorf("the server's certificate: %w", err)
	}
	defer conn.Close()
	roots := x509.NewCertPool()
	for _, c := range conn.ConnectionState().PeerCertificates {
		roots.AddCert(c)
		s.cert = append(s.cert, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: c.Raw})...)
	}
	t.TLSClientConfig = &tls.Config{RootCAs: roots}
	return s, nil
}

func (s *server) api(ctx context.Context, method, path string, body, out any) error {
	var b bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&b).Encode(body); err != nil {
			return err
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, "http://"+s.addr+path, &b)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.SetBasicAuth("admin", s.pass)
	resp, err := s.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s %s: HTTP %s", method, path, resp.Status)
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

// approve has the server's simulated phone accept phone's pairing code.
func (s *server) approve(ctx context.Context, phone, code string) error {
	var list struct {
		Pending []struct {
			Ref   string `json:"ref_id"`
			Phone string `json:"phone"`
		} `json:"pending"`
	}
	if err := s.api(ctx, "GET", "/api/pairings", nil, &list); err != nil {
		return err
	}
	for _, r := range list.Pending {
		if r.Phone == phone {
			var ok struct{}
			return s.api(ctx, "POST", "/api/pairings/"+url.PathEscape(r.Ref)+"/approve", map[string]string{"code": code}, &ok)
		}
	}
	return fmt.Errorf("the server has no pairing of %s", phone)
}

// left waits until the server knows that phone's app is gone. PrivWa
// forgets a message once it's written to a connection, acknowledged or
// not: one sent just as the app quit would be lost, which WhatsApp's
// server keeps.
func (s *server) left(ctx context.Context, phone string) error {
	for late := time.Now().Add(20 * time.Second); ; {
		var st struct {
			Connected []string `json:"connected_jids"`
		}
		if err := s.api(ctx, "GET", "/api/stats", nil, &st); err != nil {
			return err
		}
		if len(st.Connected) == 0 {
			return errors.New("the server says nobody is connected")
		}
		if !slices.ContainsFunc(st.Connected, func(j string) bool { return strings.HasPrefix(j, phone+":") || strings.HasPrefix(j, phone+"@") }) {
			time.Sleep(300 * time.Millisecond) // it says so just before it's so
			return nil
		}
		if time.Now().After(late) {
			return errors.New("the server still has the app's connection")
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// gather links n people, or brings back those dir has.
func gather(ctx context.Context, srv *server, dir string, n, talk int) (*crowd, error) {
	c := &crowd{ctx: ctx, srv: srv, talk: talk, answers: make(chan *waE2E.Message, 100), reads: make(chan struct{}, 1000)}
	db, err := sql.Open("sqlite", "file:"+filepath.Join(dir, "crowd.db")+
		"?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(30000)&_pragma=synchronous(OFF)")
	if err != nil {
		return nil, err
	}
	c.db = db
	db.SetMaxOpenConns(4)
	c.store = sqlstore.NewWithDB(db, "sqlite", waLog.Noop)
	if err := c.store.Upgrade(ctx); err != nil {
		return nil, err
	}
	devices, err := c.store.GetAllDevices(ctx)
	if err != nil {
		return nil, err
	}
	known := map[string]*store.Device{}
	for _, d := range devices {
		if d.ID != nil {
			known[d.ID.User] = d
		}
	}
	for i := range n {
		c.people = append(c.people, &person{n: i, phone: fmt.Sprintf("628990000%03d", i+1),
			up: make(chan struct{})})
	}
	c.begin(0)
	// A few at a time: linking is mostly waiting for the server.
	var (
		wg   sync.WaitGroup
		next atomic.Int64
		errs = make(chan error, 6)
	)
	for range cap(errs) {
		wg.Go(func() {
			for {
				i := int(next.Add(1)) - 1
				if i >= n {
					return
				}
				p := c.people[i]
				if err := c.join(p, known[p.phone]); err != nil {
					errs <- fmt.Errorf("%s: %w", p.phone, err)
					return
				}
			}
		})
	}
	wg.Wait()
	select {
	case err := <-errs:
		return nil, err
	default:
	}
	c.media, err = upload(ctx, c.people[0], dir)
	return c, err
}

func (c *crowd) leave() {
	for _, p := range c.people {
		if p.cli != nil {
			p.cli.Disconnect()
		}
	}
	c.db.Close()
}

func (c *crowd) join(p *person, dev *store.Device) error {
	linked := dev != nil
	if !linked {
		dev = c.store.NewDevice()
	}
	dev.PushName = nameOf(p.n)
	p.cli = whatsmeow.NewClient(dev, waLog.Noop)
	p.cli.SocketConfig = &whatsmeow.SocketConfig{URL: "ws://" + c.srv.addr + "/ws/chat", NoiseCertificateAuthority: &c.srv.ca}
	p.cli.SetWebsocketHTTPClient(c.srv.http)
	p.cli.SetPreLoginHTTPClient(c.srv.http)
	p.cli.SetMediaHTTPClient(c.srv.http)
	p.cli.RawNodeHandler = c.ignoreGroups(p)
	p.cli.AddEventHandler(func(evt any) {
		switch evt := evt.(type) {
		case *events.Connected:
			p.once.Do(func() { close(p.up) })
			go p.cli.SendPresence(c.ctx, types.PresenceAvailable) // brings the name too
		case *events.Receipt:
			c.receipt(evt)
		case *events.Message:
			if evt.Info.IsGroup && c.isApp(evt.Info.Sender) {
				select {
				case c.answers <- evt.Message:
				default:
				}
			}
		}
	})
	if err := p.cli.Connect(); err != nil {
		return err
	}
	if !linked {
		time.Sleep(300 * time.Millisecond) // PrivWa sends no QR code to wait for
		code, err := p.cli.PairPhone(c.ctx, p.phone, false, whatsmeow.PairClientChrome, "Chrome (Linux)")
		if err != nil {
			return err
		}
		if err := c.srv.approve(c.ctx, p.phone, code); err != nil {
			return err
		}
	}
	// The server closes the connection once it's linked, and now and then
	// the client doesn't come back by itself.
	for range 12 {
		select {
		case <-p.up:
			return nil
		case <-c.ctx.Done():
			return c.ctx.Err()
		case <-time.After(4 * time.Second):
		}
		if p.cli.Store.ID != nil {
			p.cli.Disconnect()
			p.cli.Connect()
		}
	}
	return errors.New("didn't get online")
}

// ignoreGroups drops what comes from groups, before it's decrypted: the
// crowd's own 127 copies of each message would take most of the computer.
// The first of them reads what the app says, and the app's read receipts
// get through to all.
func (c *crowd) ignoreGroups(p *person) func(context.Context, *waBinary.Node) (*waBinary.Node, bool) {
	return func(_ context.Context, n *waBinary.Node) (*waBinary.Node, bool) {
		ag := n.AttrGetter()
		if ag.OptionalJIDOrEmpty("from").Server != types.GroupServer {
			return nil, false
		}
		switch n.Tag {
		case "message":
			return nil, p.n != 0 || !c.isApp(ag.OptionalJIDOrEmpty("participant"))
		case "receipt":
			typ := ag.OptionalString("type")
			return nil, typ != "retry" && typ != "read"
		}
		return nil, false
	}
}

func (c *crowd) isApp(j types.JID) bool {
	m := c.app.Load()
	return m != nil && (*m)[j.User]
}

func (c *crowd) receipt(r *events.Receipt) {
	if r.Type == types.ReceiptTypeRead && c.isApp(r.Sender) {
		select {
		case c.reads <- struct{}{}:
		default:
		}
	}
	for _, id := range r.MessageIDs {
		if at, ok := c.sent.LoadAndDelete(id); ok {
			c.mu.Lock()
			c.took = append(c.took, time.Since(at.(time.Time)))
			c.mu.Unlock()
		}
	}
}

// latencies hands out the times measured since the last call.
func (c *crowd) latencies() []time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	t := c.took
	c.took = nil
	c.sent.Clear()
	return t
}

// group makes a group of everyone and phone.
func (c *crowd) group(phone string) (types.JID, error) {
	all := []types.JID{types.NewJID(phone, types.DefaultUserServer)}
	for _, p := range c.people[1:] {
		all = append(all, types.NewJID(p.phone, types.DefaultUserServer))
	}
	info, err := c.people[0].cli.CreateGroup(c.ctx, whatsmeow.ReqCreateGroup{Name: "Busy group", Participants: all})
	if err != nil {
		return types.JID{}, err
	}
	if got := len(info.Participants); got != len(c.people)+1 {
		return types.JID{}, fmt.Errorf("the group has %d people, not %d", got, len(c.people)+1)
	}
	for _, m := range info.Participants {
		if m.JID.User == phone || m.PhoneNumber.User == phone {
			c.app.Store(&map[string]bool{phone: true, m.JID.User: true, m.LID.User: true})
		}
	}
	if c.app.Load() == nil || !(*c.app.Load())[phone] {
		return types.JID{}, errors.New("the app's account isn't in the group")
	}
	return info.JID, nil
}

// begin has everyone start over with what they write in this round, which
// is then the same for each executable.
func (c *crowd) begin(round int) {
	for _, p := range c.people {
		p.rnd = rand.New(rand.NewPCG(uint64(round), uint64(p.n)))
	}
}

// say has the talkers send n messages, one in two to the group, rate a
// second (0: as fast as they go), and returns the IDs.
func (c *crowd) say(phone string, group types.JID, n int, rate float64) ([]string, error) {
	type job struct {
		n  int
		at time.Time
	}
	var (
		wg    sync.WaitGroup
		mu    sync.Mutex
		ids   []string
		first error
		start = time.Now()
		last  = map[int]line{} // each talker's latest, for the next to answer
	)
	for t := range c.talk {
		p := c.people[t]
		wg.Go(func() {
			// Each talker has its own messages, whatever the others do: only
			// which message an answer quotes goes by who was first.
			for i := t; i < n; i += c.talk {
				j := job{n: i, at: start}
				if rate > 0 {
					j.at = start.Add(time.Duration(float64(i) / rate * float64(time.Second)))
				}
				select {
				case <-c.ctx.Done():
					return
				case <-time.After(time.Until(j.at)):
				}
				// Talkers take turns: an even lap writes to the group, an
				// odd one in private, half the talkers each way around.
				toGroup := (i/c.talk+t)%2 == 0
				to := types.NewJID(phone, types.DefaultUserServer)
				if toGroup {
					to = group
				}
				msg, text := c.media.write(p.rnd, toGroup)
				if ext := msg.GetExtendedTextMessage(); ext != nil {
					mu.Lock()
					old, ok := last[(t+1)%c.talk]
					mu.Unlock()
					if ok {
						ext.ContextInfo = &waE2E.ContextInfo{
							StanzaID: proto.String(old.id), Participant: proto.String(old.from),
							QuotedMessage: &waE2E.Message{Conversation: proto.String(old.text)},
						}
					}
				}
				id := p.cli.GenerateMessageID()
				if !toGroup {
					c.sent.Store(id, time.Now())
				}
				c.about.Store(id, fmt.Sprintf("%s to %s, sent %s, %.60q", p.phone, to, time.Now().Format("15:04:05.000"), msg.String()))
				_, err := p.cli.SendMessage(c.ctx, to, msg, whatsmeow.SendRequestExtra{ID: id})
				mu.Lock()
				if err != nil {
					if first == nil {
						first = fmt.Errorf("%s couldn't send: %w", p.phone, err)
						log.Print(first)
					}
				} else {
					ids = append(ids, id)
					if toGroup {
						last[t] = line{id, p.phone + "@" + types.DefaultUserServer, text}
					}
				}
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	return ids, first
}

type line struct{ id, from, text string }
