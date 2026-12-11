package netserver_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"io"
	"log/slog"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/coder/websocket"

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/accounts"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/netserver"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/persistence/sqlitestore"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/tilemap"
)

// selfSigned écrit un certificat auto-signé pour localhost ; renvoie le
// pool qui lui fait confiance.
func selfSigned(t *testing.T, dir, cn string) (string, string, *x509.CertPool) {
	t.Helper()
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tpl := &x509.Certificate{SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: cn},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		DNSNames: []string{"localhost"}, IPAddresses: []net.IP{net.ParseIP("127.0.0.1")},
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	kb, _ := x509.MarshalECPrivateKey(key)
	cert, keyf := filepath.Join(dir, "cert.pem"), filepath.Join(dir, "cle.pem")
	os.WriteFile(cert, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o644)
	os.WriteFile(keyf, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: kb}), 0o600)
	c, _ := x509.ParseCertificate(der)
	pool := x509.NewCertPool()
	pool.AddCert(c)
	return cert, keyf, pool
}

func TestHTTPS(t *testing.T) {
	dir := t.TempDir()
	cert, key, pool := selfSigned(t, dir, "moteurrp2d-test")
	atlas, _, err := tilemap.LoadDir("../../monde/cartes")
	if err != nil {
		t.Fatal(err)
	}
	store, err := sqlitestore.Open(filepath.Join(dir, "monde.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	ns, err := netserver.New(netserver.Config{Addr: "127.0.0.1:0", StartMap: "village", StartPoint: "depart",
		ResourcesDir: dir, Client: fstest.MapFS{"index.html": {Data: []byte("<h1>MoteurRP2D</h1>")}},
		TLS: &netserver.TLSOptions{CertFile: cert, KeyFile: key, RedirectAddr: "127.0.0.1:0"}},
		atlas, accounts.New(store, true).WithIterations(1000), log)
	if err != nil {
		t.Fatal(err)
	}
	addr, err := ns.Listen()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- ns.Serve(ctx) }()
	defer func() { cancel(); <-done }()

	cli := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool}}, Timeout: 5 * time.Second}
	url := "https://" + addr.String() + "/"
	resp, err := cli.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(body), "MoteurRP2D") || resp.TLS == nil {
		t.Fatalf("%d %s", resp.StatusCode, body)
	}
	// Le WebSocket passe en wss.
	conn, _, err := websocket.Dial(ctx, "wss://"+addr.String()+"/ws", &websocket.DialOptions{HTTPClient: cli})
	if err != nil {
		t.Fatal(err)
	}
	conn.Close(websocket.StatusNormalClosure, "")
	// HTTP simple sur le port HTTPS : refusé (pas de page en clair).
	if r, err := (&http.Client{Timeout: 2 * time.Second}).Get("http://" + addr.String() + "/"); err == nil && r.StatusCode == 200 {
		t.Fatal("HTTP en clair servi sur le port HTTPS")
	}

	// La redirection HTTP renvoie vers le port HTTPS.
	noFollow := &http.Client{Timeout: 2 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	r, err := noFollow.Get("http://" + ns.RedirectAddr().String() + "/jeu?x=1")
	if err != nil {
		t.Fatal(err)
	}
	r.Body.Close()
	_, port, _ := net.SplitHostPort(addr.String())
	if want := "https://127.0.0.1:" + port + "/jeu?x=1"; r.StatusCode != http.StatusMovedPermanently || r.Header.Get("Location") != want {
		t.Fatalf("%d %q, attendu %q", r.StatusCode, r.Header.Get("Location"), want)
	}
}

func TestHTTPSOptionsInvalid(t *testing.T) {
	atlas, _, _ := tilemap.LoadDir("../../monde/cartes")
	dir := t.TempDir()
	store, _ := sqlitestore.Open(filepath.Join(dir, "monde.db"))
	defer store.Close()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	ns, err := netserver.New(netserver.Config{Addr: "127.0.0.1:0", StartMap: "village", StartPoint: "depart",
		TLS: &netserver.TLSOptions{CertFile: filepath.Join(dir, "absent.pem"), KeyFile: filepath.Join(dir, "absent.key")}},
		atlas, accounts.New(store, true), log)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ns.Listen(); err == nil || !strings.Contains(err.Error(), "HTTPS") {
		t.Fatalf("certificat absent accepté : %v", err)
	}
}
