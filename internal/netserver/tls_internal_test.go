package netserver

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"io"
	"log/slog"
	"math/big"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeCert(t *testing.T, dir, cn string, mod time.Time) (string, string) {
	t.Helper()
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: cn},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	der, _ := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	kb, _ := x509.MarshalECPrivateKey(key)
	cert, keyf := filepath.Join(dir, "cert.pem"), filepath.Join(dir, "cle.pem")
	os.WriteFile(cert, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o644)
	os.WriteFile(keyf, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: kb}), 0o600)
	os.Chtimes(cert, mod, mod)
	os.Chtimes(keyf, mod, mod)
	return cert, keyf
}

func TestCertReload(t *testing.T) {
	dir := t.TempDir()
	cert, key := writeCert(t, dir, "ancien", time.Now().Add(-time.Hour))
	r := &certReloader{cert: cert, key: key, log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	if err := r.load(); err != nil {
		t.Fatal(err)
	}
	cn := func() string {
		c, _ := r.get(nil)
		x, _ := x509.ParseCertificate(c.Certificate[0])
		return x.Subject.CommonName
	}
	writeCert(t, dir, "nouveau", time.Now())
	if got := cn(); got != "ancien" {
		t.Fatalf("relu trop tôt : %s", got)
	}
	r.mu.Lock()
	r.checked = time.Now().Add(-2 * time.Minute)
	r.mu.Unlock()
	if got := cn(); got != "nouveau" {
		t.Fatalf("pas relu : %s", got)
	}
	// Un fichier abîmé : l'ancien certificat reste en service.
	os.WriteFile(cert, []byte("abîmé"), 0o644)
	os.Chtimes(cert, time.Now().Add(time.Minute), time.Now().Add(time.Minute))
	r.mu.Lock()
	r.checked = time.Now().Add(-2 * time.Minute)
	r.mu.Unlock()
	if got := cn(); got != "nouveau" {
		t.Fatalf("%s", got)
	}
}
