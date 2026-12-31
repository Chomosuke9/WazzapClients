package wa

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	waBinary "github.com/polymorfa/hypermeow/binary"
	"github.com/polymorfa/hypermeow/proto/waAdv"
	"github.com/polymorfa/hypermeow/proto/waCert"
	"github.com/polymorfa/hypermeow/proto/waWa6"
	"github.com/polymorfa/hypermeow/socket"
	"github.com/polymorfa/hypermeow/types"
	wakeys "github.com/polymorfa/hypermeow/util/keys"
	"github.com/polymorfa/libsignal-protocol-go/ecc"
	"google.golang.org/protobuf/proto"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// fakeServer is a server of WhatsApp's protocol that links by code alone:
// it takes the Noise handshake, sends no QR codes and answers a request
// for a pairing code. Its files are on the same port.
type fakeServer struct {
	*httptest.Server
	ca     *ecc.ECKeyPair
	cert   []byte // PEM
	mute   string // a number whose requests get no answer
	asked  chan string
	failed chan error
}

func newFakeServer(t *testing.T) *fakeServer {
	t.Helper()
	ca, err := ecc.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		DNSNames: []string{"*.whatsapp.net"}, IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)}}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeServer{ca: ca, cert: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		asked: make(chan string, 1), failed: make(chan error, 8)}
	mux := http.NewServeMux()
	mux.HandleFunc("/ws/chat", func(w http.ResponseWriter, r *http.Request) {
		if err := f.chat(w, r); err != nil {
			f.failed <- err
		}
	})
	mux.HandleFunc("/picture", func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, "picture of "+r.Host) })
	f.Server = httptest.NewUnstartedServer(mux)
	f.TLS = &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}}
	f.Config.ErrorLog = nil
	f.StartTLS()
	t.Cleanup(func() {
		f.CloseClientConnections()
		f.Close()
	})
	return f
}

// file writes f's server.json, and its certificate, in dir.
func (f *fakeServer) file(t *testing.T, dir string, ca [32]byte) {
	t.Helper()
	data, _ := json.Marshal(map[string]string{
		"url": "wss://" + f.Listener.Addr().String() + "/ws/chat", "ca": hex.EncodeToString(ca[:]), "cert": "server.pem"})
	for name, data := range map[string][]byte{serverFile: data, "server.pem": f.cert} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func (f *fakeServer) chat(w http.ResponseWriter, r *http.Request) error {
	c, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return err
	}
	defer c.CloseNow()
	ctx := r.Context()
	read := func() ([]byte, error) {
		_, data, err := c.Read(ctx)
		if err == nil && len(data) < 3 {
			err = io.ErrUnexpectedEOF
		}
		if err != nil {
			return nil, err
		}
		return data[3:], nil // one frame a message, as hypermeow sends them
	}
	write := func(data []byte) error {
		n := len(data)
		return c.Write(ctx, websocket.MessageBinary, append([]byte{byte(n >> 16), byte(n >> 8), byte(n)}, data...))
	}

	// Noise XX, from the server's side.
	_, first, err := c.Read(ctx)
	if err != nil {
		return err
	}
	var hello waWa6.HandshakeMessage
	if err := proto.Unmarshal(first[len(socket.WAConnHeader)+3:], &hello); err != nil {
		return err
	}
	theirs := [32]byte(hello.GetClientHello().GetEphemeral())
	eph, static := wakeys.NewKeyPair(), wakeys.NewKeyPair()
	nh := socket.NewNoiseHandshake()
	nh.Start(socket.NoiseStartPattern, socket.WAConnHeader)
	nh.Authenticate(theirs[:])
	nh.Authenticate(eph.Pub[:])
	if err := nh.MixSharedSecretIntoKey(*eph.Priv, theirs); err != nil {
		return err
	}
	sealed := nh.Encrypt(static.Pub[:])
	if err := nh.MixSharedSecretIntoKey(*static.Priv, theirs); err != nil {
		return err
	}
	chain, err := f.chain(static.Pub[:])
	if err != nil {
		return err
	}
	data, _ := proto.Marshal(&waWa6.HandshakeMessage{ServerHello: &waWa6.HandshakeMessage_ServerHello{
		Ephemeral: eph.Pub[:], Static: sealed, Payload: nh.Encrypt(chain)}})
	if err := write(data); err != nil {
		return err
	}
	if data, err = read(); err != nil {
		return err
	}
	var finish waWa6.HandshakeMessage
	if err := proto.Unmarshal(data, &finish); err != nil {
		return err
	}
	noise, err := nh.Decrypt(finish.GetClientFinish().GetStatic())
	if err != nil {
		return err
	}
	if err := nh.MixSharedSecretIntoKey(*eph.Priv, [32]byte(noise)); err != nil {
		return err
	}
	if _, err := nh.Decrypt(finish.GetClientFinish().GetPayload()); err != nil {
		return err
	}
	// Finish wants a socket of the client's: its keys, the other way round.
	salt := reflect.ValueOf(nh).Elem().FieldByName("salt").Bytes()
	both, err := hkdf.Key(sha256.New, nil, salt, "", 64)
	if err != nil {
		return err
	}
	in, out := gcm(both[:32]), gcm(both[32:])
	iv := func(n uint32) []byte { return binary.BigEndian.AppendUint32(make([]byte, 8), n) }

	for n, sent := uint32(0), uint32(0); ; n++ {
		if data, err = read(); err != nil {
			return nil // the client left
		}
		if data, err = in.Open(nil, iv(n), data, nil); err != nil {
			return err
		}
		if data, err = waBinary.Unpack(data); err != nil {
			return err
		}
		node, err := waBinary.Unmarshal(data)
		if err != nil {
			return err
		}
		reg, ok := node.GetOptionalChildByTag("link_code_companion_reg")
		if !ok {
			continue
		}
		phone := reg.AttrGetter().JID("jid").User
		f.asked <- phone
		if phone == f.mute {
			continue
		}
		answer, err := waBinary.Marshal(waBinary.Node{Tag: "iq",
			Attrs: waBinary.Attrs{"id": node.Attrs["id"], "type": "result", "from": types.ServerJID},
			Content: []waBinary.Node{{Tag: "link_code_companion_reg", Attrs: waBinary.Attrs{"stage": "companion_hello"},
				Content: []waBinary.Node{{Tag: "link_code_pairing_ref", Content: []byte("ref")}}}}})
		if err != nil {
			return err
		}
		if err := write(out.Seal(nil, iv(sent), answer, nil)); err != nil {
			return err
		}
		sent++
	}
}

func gcm(key []byte) cipher.AEAD {
	c, err := aes.NewCipher(key)
	if err != nil {
		panic(err)
	}
	a, err := cipher.NewGCM(c)
	if err != nil {
		panic(err)
	}
	return a
}

// chain is the Noise certificate of static, signed by f's authority.
func (f *fakeServer) chain(static []byte) ([]byte, error) {
	mid, err := ecc.GenerateKeyPair()
	if err != nil {
		return nil, err
	}
	sign := func(by *ecc.ECKeyPair, serial, issuer uint32, key []byte) *waCert.CertChain_NoiseCertificate {
		d, _ := proto.Marshal(&waCert.CertChain_NoiseCertificate_Details{Serial: proto.Uint32(serial), IssuerSerial: proto.Uint32(issuer), Key: key,
			NotBefore: proto.Uint64(uint64(time.Now().Add(-time.Hour).Unix())), NotAfter: proto.Uint64(uint64(time.Now().Add(time.Hour).Unix()))})
		sig := ecc.CalculateSignature(by.PrivateKey(), d)
		return &waCert.CertChain_NoiseCertificate{Details: d, Signature: sig[:]}
	}
	pub := mid.PublicKey().PublicKey()
	return proto.Marshal(&waCert.CertChain{Intermediate: sign(f.ca, 1, 0, pub[:]), Leaf: sign(mid, 2, 1, static)})
}

// An account whose folder has a server.json connects there and to nothing
// of WhatsApp's: a pairing code without any QR code, and its pictures.
func TestServerFile(t *testing.T) {
	defer func(d time.Duration) { noQRWait = d }(noQRWait)
	noQRWait = 300 * time.Millisecond
	f, dir := newFakeServer(t), t.TempDir()
	f.file(t, dir, f.ca.PublicKey().PublicKey())
	b, err := Open(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	b.Start(func() {})
	code, err := b.PairPhone("+62 812 3456 7890")
	if err != nil {
		select {
		case why := <-f.failed:
			t.Log("the server: ", why)
		default:
		}
		t.Fatal(err)
	}
	if len(code) != 9 || code[4] != '-' {
		t.Errorf("code %q", code)
	}
	if phone := <-f.asked; phone != "6281234567890" {
		t.Errorf("asked for %s", phone)
	}
	for _, host := range []string{"mmg.whatsapp.net", "pps.whatsapp.net", f.Listener.Addr().String()} {
		if got, err := b.httpGet(t.Context(), "https://"+host+"/picture"); err != nil || string(got) != "picture of "+host {
			t.Errorf("%s: %q, %v", host, got, err)
		}
	}
}

// A newer request for a code ends the one before, which could otherwise be
// answered later and make the newer code worthless.
func TestPairPhoneAgain(t *testing.T) {
	defer func(d time.Duration) { noQRWait = d }(noQRWait)
	noQRWait = 300 * time.Millisecond
	f, dir := newFakeServer(t), t.TempDir()
	f.mute = "6281111111111"
	f.file(t, dir, f.ca.PublicKey().PublicKey())
	b, err := Open(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	b.Start(func() {})
	first := make(chan error, 1)
	go func() {
		_, err := b.PairPhone(f.mute)
		first <- err
	}()
	<-f.asked
	if code, err := b.PairPhone("6282222222222"); err != nil || code == "" {
		t.Errorf("the second code: %q, %v", code, err)
	}
	select {
	case err := <-first:
		if !errors.Is(err, errNewerCode) {
			t.Errorf("the first ended with %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Error("the first request goes on")
	}
}

// A server.json that links to a file that's gone isn't none at all.
func TestServerBrokenLink(t *testing.T) {
	dir := t.TempDir()
	if err := os.Symlink(filepath.Join(dir, "gone.json"), filepath.Join(dir, serverFile)); err != nil {
		t.Skip(err) // Windows wants a privilege for it
	}
	if s, err := loadServer(dir); err == nil {
		t.Errorf("taken as %v", s)
	}
}

// Another authority's key isn't taken: that isn't the server meant.
func TestServerWrongCA(t *testing.T) {
	f, dir := newFakeServer(t), t.TempDir()
	f.file(t, dir, [32]byte{1})
	b, err := Open(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	b.Start(func() {})
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		for _, e := range b.Poll() {
			if e, ok := e.(model.ConnEvent); ok && e.State == model.StateError {
				if !strings.Contains(e.Err, "cert") {
					t.Errorf("says %q", e.Err)
				}
				return
			}
		}
		if time.Now().After(end) {
			t.Fatal("it connected")
		}
	}
}

func TestParseServer(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "empty.pem"), []byte("nothing"), 0o600)
	ca := strings.Repeat("ab", 32)
	for in, want := range map[string]string{
		`{"url": "ws://127.0.0.1:17000/ws/chat", "ca": "` + ca + `"}`:                          "127.0.0.1:17000",
		`{"url": "wss://chat.example/ws/chat", "ca": "` + ca + `"}`:                            "chat.example:443",
		`{"url": "ws://[::1]/ws/chat", "ca": "` + ca + `"}`:                                    "[::1]:80",
		`{"url": "ws://localhost:1/ws/chat", "ca": "` + ca + `", "media": "files.example:2"}`:  "files.example:2",
		`{"url": "ws://localhost:1/ws/chat", "ca": "` + ca + `", "media": "files.example"}`:    "error media",
		`{"url": "ws://localhost:1/ws/chat", "ca": "` + ca + `", "cert": "none.pem"}`:          "error cert",
		`{"url": "ws://localhost:1/ws/chat", "ca": "` + ca + `", "cert": "empty.pem"}`:         "error cert",
		`{"url": "ws://localhost:1/ws/chat", "ca": "` + ca + `", "certificate": "server.pem"}`: "error unknown field",
		`{"url": "ws://localhost:1/ws/chat", "ca": "ab"}`:                                      "error ca",
		`{"url": "ws://localhost:1/ws/chat"}`:                                                  "error ca",
		`{"url": "127.0.0.1:17000", "ca": "` + ca + `"}`:                                       "error url",
		`{"url": "http://127.0.0.1:17000", "ca": "` + ca + `"}`:                                "error url",
		`{"url": "ws://localhost:1/ws/chat", "ca": "` + ca + `"} {}`:                           "error something after",
		`{"url": "ws://localhost:1/ws/chat", "ca": "` + ca + `"}}`:                             "error something after",
		`{"url": "ws://localhost:1/ws/chat", "ca": "` + ca + `"}` + "\n":                       "localhost:1",
		`{}`: "error url",
		``:   "error EOF",
	} {
		s, err := parseServer([]byte(in), dir)
		if wrong, ok := strings.CutPrefix(want, "error "); ok {
			if err == nil || !strings.Contains(err.Error(), wrong) {
				t.Errorf("%s: %v, want one of %q", in, err, wrong)
			}
		} else if err != nil || s.media != want {
			t.Errorf("%s: %+v, %v; want media %s", in, s, err, want)
		}
	}
	for host, want := range map[string]bool{"mmg.whatsapp.net": true, "web.WhatsApp.com": true, "whatsapp.net.": true, "notwhatsapp.net": false, "127.0.0.1": false} {
		if whatsAppHost(host) != want {
			t.Errorf("%s is WhatsApp's: %v", host, !want)
		}
	}
}

// A linked account opens only with the server it was linked on, and keeps
// its data when it doesn't.
func TestOtherServer(t *testing.T) {
	dir := t.TempDir()
	file := func(ca string) {
		t.Helper()
		err := os.WriteFile(filepath.Join(dir, serverFile), []byte(`{"url": "ws://127.0.0.1:1/ws/chat", "ca": "`+strings.Repeat(ca, 32)+`"}`), 0o600)
		if ca == "" {
			err = os.Remove(filepath.Join(dir, serverFile))
		}
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
	}
	opens := func(what string, want bool) {
		t.Helper()
		b, err := Open(dir, false)
		if err == nil {
			b.Close()
		}
		if (err == nil) != want {
			t.Errorf("%s: %v", what, err)
		}
	}
	// link links an account as it would on server ca, "" for WhatsApp.
	link := func(ca string) {
		t.Helper()
		file(ca)
		b, err := Open(dir, false)
		if err != nil {
			t.Fatal(err)
		}
		defer b.Close()
		if ca != "" { // an account of WhatsApp's from before has nothing kept
			if err := b.store.setMetaValue(context.Background(), serverKey, b.server.id()); err != nil {
				t.Fatal(err)
			}
		}
		d := b.container.NewDevice()
		jid := types.NewJID("628123456789", types.DefaultUserServer)
		jid.Device = 1
		d.ID = &jid
		d.Account = &waAdv.ADVSignedDeviceIdentity{Details: []byte{1}, AccountSignatureKey: make([]byte, 32), AccountSignature: make([]byte, 64), DeviceSignature: make([]byte, 64)}
		if err := d.Save(context.Background()); err != nil {
			t.Fatal(err)
		}
	}

	link("")
	opens("WhatsApp's, on WhatsApp", true)
	file("ab")
	opens("WhatsApp's, on a private server", false)
	file("")
	opens("WhatsApp's, on WhatsApp again", true)

	dir = t.TempDir()
	link("ab")
	opens("a private server's, there", true)
	file("cd")
	opens("a private server's, on another", false)
	file("")
	opens("a private server's, on WhatsApp", false)
}
