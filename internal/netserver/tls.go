package netserver

import (
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"sync"
	"time"

	"golang.org/x/crypto/acme"
	"golang.org/x/crypto/acme/autocert"
)

// TLSOptions : HTTPS de l'entrée publique. Deux façons : un certificat
// existant (fichiers PEM, relus quand ils changent : un renouvellement par
// certbot est pris sans redémarrer), ou un certificat Let's Encrypt obtenu
// et renouvelé automatiquement pour les domaines donnés.
type TLSOptions struct {
	CertFile, KeyFile string
	Domains           []string
	Email             string
	CacheDir          string // certificats automatiques (créé au besoin)
	// RedirectAddr : adresse HTTP (« :80 ») qui redirige vers HTTPS et
	// répond aux défis de Let's Encrypt ; vide : rien.
	RedirectAddr string
}

// Enabled indique si HTTPS est demandé.
func (o *TLSOptions) Enabled() bool {
	return o != nil && (o.CertFile != "" || len(o.Domains) > 0)
}

// tlsSetup : configuration TLS et gestionnaire de la redirection HTTP.
func tlsSetup(o *TLSOptions, publicAddr string, log *slog.Logger) (*tls.Config, http.Handler, error) {
	// Port public, pour rediriger vers lui (443 : rien à ajouter).
	_, port, _ := net.SplitHostPort(publicAddr)
	redirect := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		if port != "" && port != "443" {
			host = net.JoinHostPort(host, port)
		}
		http.Redirect(w, r, "https://"+host+r.URL.RequestURI(), http.StatusMovedPermanently)
	})
	cfg := &tls.Config{MinVersion: tls.VersionTLS12, NextProtos: []string{"http/1.1"}}
	switch {
	case o.CertFile != "" && len(o.Domains) > 0:
		return nil, nil, errors.New("HTTPS : soit un certificat (fichiers), soit des domaines (Let's Encrypt), pas les deux")
	case o.CertFile != "":
		r := &certReloader{cert: o.CertFile, key: o.KeyFile, log: log}
		if err := r.load(); err != nil {
			return nil, nil, err
		}
		cfg.GetCertificate = r.get
		return cfg, redirect, nil
	}
	dir := o.CacheDir
	if dir == "" {
		dir = "certificats"
	}
	m := &autocert.Manager{
		Prompt:     autocert.AcceptTOS,
		HostPolicy: autocert.HostWhitelist(o.Domains...),
		Cache:      autocert.DirCache(dir),
		Email:      o.Email,
	}
	cfg.GetCertificate = m.GetCertificate
	// Défi TLS-ALPN-01 (sur le port HTTPS) ; HTTP-01 passe par la redirection.
	cfg.NextProtos = append(cfg.NextProtos, acme.ALPNProto)
	return cfg, m.HTTPHandler(redirect), nil
}

// certReloader sert un certificat lu sur disque et le relit (au plus une
// fois par minute) quand un des fichiers change.
type certReloader struct {
	cert, key string
	log       *slog.Logger
	mu        sync.Mutex
	current   *tls.Certificate
	mod       time.Time
	checked   time.Time
}

func (r *certReloader) modTime() (time.Time, error) {
	var latest time.Time
	for _, f := range []string{r.cert, r.key} {
		st, err := os.Stat(f)
		if err != nil {
			return time.Time{}, err
		}
		if st.ModTime().After(latest) {
			latest = st.ModTime()
		}
	}
	return latest, nil
}

func (r *certReloader) load() error {
	mod, err := r.modTime()
	if err != nil {
		return fmt.Errorf("HTTPS : %w", err)
	}
	c, err := tls.LoadX509KeyPair(r.cert, r.key)
	if err != nil {
		return fmt.Errorf("HTTPS : certificat %s / clé %s : %w", r.cert, r.key, err)
	}
	r.mu.Lock()
	r.current, r.mod, r.checked = &c, mod, time.Now()
	r.mu.Unlock()
	return nil
}

func (r *certReloader) get(*tls.ClientHelloInfo) (*tls.Certificate, error) {
	r.mu.Lock()
	due := time.Since(r.checked) > time.Minute
	if due {
		r.checked = time.Now()
	}
	cur, mod := r.current, r.mod
	r.mu.Unlock()
	if due {
		if m, err := r.modTime(); err == nil && m.After(mod) {
			if err := r.load(); err != nil {
				r.log.Error("certificat non rechargé (l'ancien reste en service)", "erreur", err)
			} else {
				r.log.Info("certificat HTTPS rechargé", "fichier", r.cert)
				r.mu.Lock()
				cur = r.current
				r.mu.Unlock()
			}
		}
	}
	return cur, nil
}
