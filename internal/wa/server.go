package wa

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/polymorfa/hypermeow"
	"github.com/polymorfa/hypermeow/store"
)

// An account can be one of another server that speaks WhatsApp's protocol
// (a private one, for tests): server.json in its data directory says which.
//
//	{
//	  "url": "ws://127.0.0.1:17000/ws/chat",
//	  "ca": "<its Noise certificate authority's public key, 64 hex digits>",
//	  "media": "127.0.0.1:17000",
//	  "cert": "server.pem"
//	}
//
// It's read as the account opens. An account belongs to the server it was
// linked on: on another one it would count as logged out, and logging out
// deletes its data. So one with another server's file doesn't open
// (sameServer).
const serverFile = "server.json"

// server is the server of server.json; nil is WhatsApp's own.
type server struct {
	url   string
	ca    [32]byte
	media string       // host:port, for the hosts of WhatsApp's own names
	http  *http.Client // for everything that isn't the chats' connection
}

// loadServer reads dir's server.json. Without one the server is nil. One
// that's wrong is an error: going on would connect to WhatsApp.
func loadServer(dir string) (*server, error) {
	path := filepath.Join(dir, serverFile)
	// Lstat: a link to a file that's gone is a wrong one, not none.
	if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	s, err := parseServer(data, dir)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return s, nil
}

func parseServer(data []byte, dir string) (*server, error) {
	var f struct {
		// URL is the WebSocket's, ws or wss.
		URL string `json:"url"`
		// CA is the key that signs the server's Noise certificate.
		CA string `json:"ca"`
		// Media is where files go when the server names a host of
		// WhatsApp's, such as mmg.whatsapp.net; URL's host by default.
		Media string `json:"media"`
		// Cert is a PEM file of TLS certificates to trust besides the
		// system's, relative to dir.
		Cert string `json:"cert"`
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields() // a typo would otherwise go unseen
	if err := d.Decode(&f); err != nil {
		return nil, err
	}
	if _, err := d.Token(); err != io.EOF {
		return nil, errors.New("there's something after its closing }")
	}
	s := &server{url: f.URL, media: f.Media}
	u, err := url.Parse(f.URL)
	if err != nil || u.Hostname() == "" || u.Scheme != "ws" && u.Scheme != "wss" {
		return nil, fmt.Errorf("url: want one like ws://127.0.0.1:17000/ws/chat, not %q", f.URL)
	}
	ca, err := hex.DecodeString(f.CA)
	if err != nil || len(ca) != len(s.ca) {
		return nil, fmt.Errorf("ca: want the 64 hex digits of the server's Noise CA key, not %q", f.CA)
	}
	s.ca = [32]byte(ca)
	if s.media == "" {
		port := u.Port()
		if port == "" {
			port = map[string]string{"ws": "80", "wss": "443"}[u.Scheme]
		}
		s.media = net.JoinHostPort(u.Hostname(), port)
	} else if host, port, err := net.SplitHostPort(s.media); err != nil || host == "" || port == "" {
		return nil, fmt.Errorf("media: want a host and port like 127.0.0.1:17000, not %q", f.Media)
	}
	var roots *x509.CertPool
	if f.Cert != "" {
		path := f.Cert
		if !filepath.IsAbs(path) {
			path = filepath.Join(dir, path)
		}
		pem, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("cert: %w", err)
		}
		if roots, err = x509.SystemCertPool(); err != nil {
			roots = x509.NewCertPool()
		}
		if !roots.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("cert: %s has no PEM certificate", path)
		}
	}
	s.http = s.client(roots)
	return s, nil
}

// client reaches the hosts of WhatsApp's names at s.media, so nothing meant
// for this server goes to WhatsApp, and any other host as it is.
func (s *server) client(roots *x509.CertPool) *http.Client {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.Proxy = nil
	t.TLSClientConfig = &tls.Config{RootCAs: roots}
	dial := t.DialContext
	t.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if host, _, err := net.SplitHostPort(addr); err == nil && whatsAppHost(host) {
			addr = s.media
		}
		return dial(ctx, network, addr)
	}
	return &http.Client{Transport: progressTransport{t}}
}

func whatsAppHost(host string) bool {
	host = "." + strings.ToLower(strings.TrimSuffix(host, "."))
	return strings.HasSuffix(host, ".whatsapp.net") || strings.HasSuffix(host, ".whatsapp.com")
}

// use has cli connect to s.
func (s *server) use(cli *whatsmeow.Client) {
	if s == nil {
		cli.SetMediaHTTPClient(mediaClient()) // tells how far files have got (transfer.go)
		return
	}
	cli.SocketConfig = &whatsmeow.SocketConfig{URL: s.url, NoiseCertificateAuthority: &s.ca}
	cli.SetWebsocketHTTPClient(s.http)
	cli.SetPreLoginHTTPClient(s.http)
	cli.SetMediaHTTPClient(s.http)
}

// id tells servers apart: the address of one may change, its key doesn't.
// WhatsApp's own is "".
func (s *server) id() string {
	if s == nil {
		return ""
	}
	return hex.EncodeToString(s.ca[:])
}

// serverKey keeps, in wz_meta, the id of the server the account links on.
const serverKey = "server"

// sameServer is an error when the device was linked on another server.
func (b *Backend) sameServer(device *store.Device) error {
	if device.ID == nil {
		return nil // not linked: it links on this one
	}
	was, err := b.store.metaErr(b.ctx, serverKey)
	if err != nil {
		return err
	}
	switch {
	case was == b.server.id():
		return nil
	case was == "":
		return fmt.Errorf("the account in %s is linked on WhatsApp, not on the server of its %s: use a new folder for that server", b.dataDir, serverFile)
	case b.server == nil:
		return fmt.Errorf("the account in %s is linked on another server than WhatsApp, and its %s is gone", b.dataDir, serverFile)
	}
	return fmt.Errorf("the account in %s is linked on another server than that of its %s (another ca): use a new folder for this one", b.dataDir, serverFile)
}

// httpGet reads a picture or list the server gave the address of.
func (b *Backend) httpGet(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	cli := http.DefaultClient
	if b.server != nil {
		cli = b.server.http
	}
	resp, err := cli.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %s", resp.Status)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 10<<20))
}
