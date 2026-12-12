// Package admin est l'interface d'administration : une page web et une API
// JSON sur un port privé (réseau local), réservées aux comptes de rôle
// modérateur ou administrateur.
//
// Tout ce qui touche au monde passe par une file de tâches exécutées au
// début d'un tick (même règle que le réseau de jeu : le monde n'est touché
// que par la boucle).
package admin

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/accounts"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/config"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/economy"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/ecs"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/gameplay"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/logging"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/modules"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/netserver"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/persistence"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/sim"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/tilemap"
)

const (
	sessionTTL = 12 * time.Hour
	cookieName = "moteurrp2d_admin"
	jobTimeout = 5 * time.Second
)

// Store : ce dont l'administration a besoin de la base.
type Store interface {
	accounts.AdminStore
	persistence.TransactionLog
}

// Options : ce que le serveur principal fournit.
type Options struct {
	Addr     string
	Accounts *accounts.Service
	Store    Store
	Game     *gameplay.Engine
	Net      *netserver.Server
	Modules  *modules.Manager
	Config   config.Config
	Reload   func() // demande un rechargement à chaud des modules
	Started  time.Time
	Version  string
	Log      *slog.Logger
	UI       fs.FS          // page d'administration (index.html, admin.js, admin.css)
	Atlas    *tilemap.Atlas // pour vérifier les événements modifiés
}

type session struct {
	account string
	role    string
	expires time.Time
}

type job struct {
	fn  func(ctx *sim.Context) (any, error)
	res chan result
}

type result struct {
	v   any
	err error
}

// Server : l'administration.
type Server struct {
	opt      Options
	jobs     chan job
	mu       sync.Mutex
	sessions map[string]*session
	listener net.Listener
}

// New prépare l'administration.
func New(opt Options) *Server {
	return &Server{opt: opt, jobs: make(chan job, 64), sessions: map[string]*session{}}
}

// System exécute les tâches de l'administration (à placer en tête de
// boucle).
func (s *Server) System() sim.System {
	return sim.SystemFunc{SystemName: "administration", Fn: func(ctx *sim.Context) {
		for range 64 {
			select {
			case j := <-s.jobs:
				v, err := j.fn(ctx)
				j.res <- result{v, err}
			default:
				return
			}
		}
	}}
}

// inLoop exécute fn dans la boucle et attend son résultat.
func (s *Server) inLoop(ctx context.Context, fn func(ctx *sim.Context) (any, error)) (any, error) {
	j := job{fn: fn, res: make(chan result, 1)}
	tctx, cancel := context.WithTimeout(ctx, jobTimeout)
	defer cancel()
	select {
	case s.jobs <- j:
	case <-tctx.Done():
		return nil, errors.New("serveur occupé")
	}
	select {
	case r := <-j.res:
		return r.v, r.err
	case <-tctx.Done():
		return nil, errors.New("le serveur n'a pas répondu à temps")
	}
}

// Listen ouvre le port d'administration.
func (s *Server) Listen() (net.Addr, error) {
	l, err := net.Listen("tcp", s.opt.Addr)
	if err != nil {
		return nil, err
	}
	s.listener = l
	return l.Addr(), nil
}

// Serve sert l'administration jusqu'à l'annulation de ctx.
func (s *Server) Serve(ctx context.Context) error {
	if s.listener == nil {
		if _, err := s.Listen(); err != nil {
			return err
		}
	}
	srv := &http.Server{Handler: s.Handler(), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		srv.Shutdown(sctx)
	}()
	if err := srv.Serve(s.listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// --- HTTP ---

type handler func(w http.ResponseWriter, r *http.Request, who *session) (any, error)

// userError : erreur montrée telle quelle (400).
type userError struct{ msg string }

func (e userError) Error() string { return e.msg }

func bad(format string, a ...any) error { return userError{fmt.Sprintf(format, a...)} }

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func (s *Server) wrap(level int, h handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// Contre les requêtes forgées depuis un autre site : en-tête exigé
		// (un formulaire ou un lien ne peut pas le poser).
		if r.Header.Get("X-Admin") != "1" {
			writeJSON(w, http.StatusForbidden, map[string]string{"erreur": "en-tête X-Admin manquant"})
			return
		}
		who := s.session(r)
		if who == nil {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"erreur": "connexion requise"})
			return
		}
		if accounts.RoleLevel(who.role) < level {
			writeJSON(w, http.StatusForbidden, map[string]string{"erreur": "réservé aux administrateurs"})
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		v, err := h(w, r, who)
		var ue userError
		switch {
		case errors.As(err, &ue):
			writeJSON(w, http.StatusBadRequest, map[string]string{"erreur": ue.msg})
		case err != nil:
			s.opt.Log.Error("administration", "chemin", r.URL.Path, "erreur", err)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"erreur": err.Error()})
		default:
			if v == nil {
				v = map[string]bool{"ok": true}
			}
			writeJSON(w, http.StatusOK, v)
		}
	}
}

func (s *Server) session(r *http.Request) *session {
	c, err := r.Cookie(cookieName)
	if err != nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	ss := s.sessions[c.Value]
	if ss == nil || time.Now().After(ss.expires) {
		delete(s.sessions, c.Value)
		return nil
	}
	return ss
}

func decode(r *http.Request, v any) error {
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		return bad("requête illisible : %v", err)
	}
	return nil
}

// Handler renvoie les routes de l'administration.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	if s.opt.UI != nil {
		mux.Handle("GET /", http.FileServerFS(s.opt.UI))
	}
	mux.HandleFunc("POST /api/connexion", s.login)
	mux.HandleFunc("POST /api/deconnexion", s.logout)
	mod, adm := 1, 2
	mux.Handle("GET /api/moi", s.wrap(mod, func(_ http.ResponseWriter, _ *http.Request, who *session) (any, error) {
		return map[string]string{"compte": who.account, "role": who.role}, nil
	}))
	mux.Handle("GET /api/etat", s.wrap(mod, s.status))
	mux.Handle("GET /api/joueurs", s.wrap(mod, s.players))
	mux.Handle("POST /api/joueurs/{id}/{action}", s.wrap(mod, s.playerAction))
	mux.Handle("GET /api/comptes", s.wrap(mod, s.accountList))
	mux.Handle("POST /api/comptes/{nom}/{action}", s.wrap(mod, s.accountAction))
	mux.Handle("GET /api/discussion", s.wrap(mod, s.chat))
	mux.Handle("POST /api/annonce", s.wrap(mod, s.announce))
	mux.Handle("GET /api/transactions", s.wrap(adm, s.transactions))
	mux.Handle("GET /api/journal", s.wrap(adm, func(_ http.ResponseWriter, r *http.Request, _ *session) (any, error) {
		n, _ := strconv.Atoi(r.URL.Query().Get("n"))
		return logging.Recent(min(max(n, 50), 500)), nil
	}))
	mux.Handle("GET /api/modules", s.wrap(adm, s.moduleList))
	mux.Handle("POST /api/modules", s.wrap(adm, s.moduleSave))
	mux.Handle("GET /api/donnees", s.wrap(adm, s.dataIndex))
	mux.Handle("GET /api/donnees/catalogue", s.wrap(adm, s.catalog))
	mux.Handle("GET /api/donnees/{module}/{fichier}", s.wrap(adm, s.dataGet))
	mux.Handle("PUT /api/donnees/{module}/{fichier}", s.wrap(adm, s.dataPut))
	mux.Handle("DELETE /api/donnees/evenements/{nom}", s.wrap(adm, s.eventDelete))
	mux.Handle("POST /api/donnees/modules", s.wrap(adm, s.moduleCreate))
	mux.Handle("GET /api/pnj", s.wrap(adm, s.npcList))
	mux.Handle("POST /api/pnj/{id}/{action}", s.wrap(adm, s.npcAction))
	mux.Handle("POST /api/lua", s.wrap(adm, s.luaRun))
	mux.Handle("POST /api/recharger", s.wrap(adm, func(_ http.ResponseWriter, _ *http.Request, who *session) (any, error) {
		s.opt.Log.Info("administration : rechargement demandé", "par", who.account)
		s.opt.Reload()
		return nil, nil
	}))
	mux.Handle("POST /api/sauvegarder", s.wrap(adm, func(_ http.ResponseWriter, r *http.Request, who *session) (any, error) {
		_, err := s.inLoop(r.Context(), func(ctx *sim.Context) (any, error) { ctx.RequestSave(); return nil, nil })
		s.opt.Log.Info("administration : sauvegarde demandée", "par", who.account)
		return nil, err
	}))
	return securityHeaders(mux)
}

func securityHeaders(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self'; script-src 'self'")
		w.Header().Set("Referrer-Policy", "no-referrer")
		h.ServeHTTP(w, r)
	})
}

// --- Connexion ---

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-Admin") != "1" {
		writeJSON(w, http.StatusForbidden, map[string]string{"erreur": "en-tête X-Admin manquant"})
		return
	}
	var req struct {
		Compte     string `json:"compte"`
		MotDePasse string `json:"mot_de_passe"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if json.NewDecoder(r.Body).Decode(&req) != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"erreur": "requête illisible"})
		return
	}
	refuse := func(why string) {
		time.Sleep(time.Second) // ralentit les essais en série
		s.opt.Log.Warn("administration : connexion refusée", "compte", req.Compte, "raison", why, "adresse", r.RemoteAddr)
		writeJSON(w, http.StatusUnauthorized, map[string]string{"erreur": "identifiants refusés"})
	}
	// Le compte doit exister : l'administration ne crée jamais de compte.
	acc, err := s.opt.Accounts.Account(r.Context(), req.Compte)
	if err != nil || acc == nil {
		refuse("compte inconnu")
		return
	}
	if accounts.RoleLevel(acc.Role) < 1 {
		refuse("rôle insuffisant")
		return
	}
	name, _, err := s.opt.Accounts.Login(r.Context(), req.Compte, req.MotDePasse)
	if err != nil {
		refuse(err.Error())
		return
	}
	b := make([]byte, 32)
	rand.Read(b)
	token := hex.EncodeToString(b)
	s.mu.Lock()
	s.sessions[token] = &session{account: name, role: acc.Role, expires: time.Now().Add(sessionTTL)}
	s.mu.Unlock()
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: token, Path: "/", HttpOnly: true,
		SameSite: http.SameSiteStrictMode, MaxAge: int(sessionTTL.Seconds())})
	s.opt.Log.Info("administration : connexion", "compte", name, "role", acc.Role, "adresse", r.RemoteAddr)
	writeJSON(w, http.StatusOK, map[string]string{"compte": name, "role": acc.Role})
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(cookieName); err == nil {
		s.mu.Lock()
		delete(s.sessions, c.Value)
		s.mu.Unlock()
	}
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: "", Path: "/", MaxAge: -1})
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// --- Tableau de bord ---

func (s *Server) status(_ http.ResponseWriter, r *http.Request, _ *session) (any, error) {
	return s.inLoop(r.Context(), func(ctx *sim.Context) (any, error) {
		ids := []string{}
		for _, m := range s.opt.Modules.Modules() {
			ids = append(ids, m.ID)
		}
		h, mi := ctx.Clock.TimeOfDay()
		return map[string]any{
			"version":        s.opt.Version,
			"demarre_le":     s.opt.Started,
			"tick":           ctx.Step.Tick,
			"jour":           ctx.Clock.Day(),
			"heure":          fmt.Sprintf("%02d:%02d", h, mi),
			"joueurs":        len(s.opt.Game.Players(ctx.World)),
			"connexions":     len(s.opt.Net.Sessions()),
			"entites":        ctx.World.Count(),
			"masse":          economy.MoneySupply(ctx.World),
			"modules":        ids,
			"avertissements": s.opt.Modules.Warnings(),
		}, nil
	})
}

// --- Joueurs en jeu ---

func (s *Server) players(_ http.ResponseWriter, r *http.Request, _ *session) (any, error) {
	return s.inLoop(r.Context(), func(ctx *sim.Context) (any, error) {
		list := s.opt.Game.Players(ctx.World)
		if list == nil {
			list = []gameplay.PlayerInfo{}
		}
		return list, nil
	})
}

func (s *Server) playerAction(_ http.ResponseWriter, r *http.Request, who *session) (any, error) {
	n, err := strconv.ParseUint(r.PathValue("id"), 10, 64)
	if err != nil {
		return nil, bad("personnage invalide")
	}
	id := ecs.EntityID(n)
	var req struct {
		Motif    string `json:"motif"`
		Minutes  int    `json:"minutes"`
		Carte    string `json:"carte"`
		Point    string `json:"point"`
		X        int    `json:"x"`
		Y        int    `json:"y"`
		Objet    string `json:"objet"`
		Quantite int    `json:"quantite"`
		Argent   int    `json:"argent"`
	}
	if err := decode(r, &req); err != nil {
		return nil, err
	}
	action := r.PathValue("action")
	if (action == "donner" || action == "teleporter") && accounts.RoleLevel(who.role) < 2 {
		return nil, bad("réservé aux administrateurs")
	}
	return s.inLoop(r.Context(), func(ctx *sim.Context) (any, error) {
		switch action {
		case "expulser":
			if !s.opt.Game.Kick(ctx, id, req.Motif, who.account) {
				return nil, bad("ce personnage n'est pas en jeu")
			}
		case "muet":
			if err := s.opt.Game.Mute(ctx, id, max(req.Minutes, 0), req.Motif, who.account); err != nil {
				return nil, bad("%v", err)
			}
		case "donner":
			if err := s.opt.Game.AdminGive(ctx, id, req.Objet, req.Quantite, req.Argent, who.account); err != nil {
				return nil, bad("%v", err)
			}
		case "teleporter":
			if err := s.opt.Game.AdminTeleport(ctx, id, req.Carte, req.Point, req.X, req.Y, who.account); err != nil {
				return nil, bad("%v", err)
			}
		default:
			return nil, bad("action inconnue")
		}
		return nil, nil
	})
}

// --- Comptes ---

type accountView struct {
	Nom        string    `json:"nom"`
	Role       string    `json:"role"`
	CreeLe     time.Time `json:"cree_le"`
	BanniJusqa time.Time `json:"banni_jusqua,omitzero"`
	Motif      string    `json:"motif,omitempty"`
	Connecte   bool      `json:"connecte"`
}

func (s *Server) accountList(_ http.ResponseWriter, r *http.Request, _ *session) (any, error) {
	list, err := s.opt.Store.ListAccounts(r.Context(), r.URL.Query().Get("q"), 200)
	if err != nil {
		return nil, err
	}
	online, err := s.inLoop(r.Context(), func(ctx *sim.Context) (any, error) {
		m := map[string]bool{}
		for _, ss := range s.opt.Net.Sessions() {
			m[accounts.Key(ss.Compte)] = true
		}
		return m, nil
	})
	if err != nil {
		return nil, err
	}
	out := []accountView{}
	now := time.Now()
	for _, c := range list {
		v := accountView{Nom: c.Name, Role: c.Role, CreeLe: c.CreatedAt, Connecte: online.(map[string]bool)[accounts.Key(c.Name)]}
		if c.Banned(now) {
			v.BanniJusqa, v.Motif = c.BannedUntil, c.BanReason
		}
		out = append(out, v)
	}
	return out, nil
}

func (s *Server) accountAction(_ http.ResponseWriter, r *http.Request, who *session) (any, error) {
	name := r.PathValue("nom")
	key := accounts.Key(name)
	var req struct {
		Role  string `json:"role"`
		Jours int    `json:"jours"` // bannissement : 0 = définitif
		Motif string `json:"motif"`
	}
	if err := decode(r, &req); err != nil {
		return nil, err
	}
	acc, err := s.opt.Store.GetAccount(r.Context(), key)
	if err != nil {
		return nil, err
	}
	if acc == nil {
		return nil, bad("compte inconnu")
	}
	// On ne touche pas à plus gradé que soi (ni à soi-même).
	if key == accounts.Key(who.account) {
		return nil, bad("pas sur votre propre compte")
	}
	if accounts.RoleLevel(acc.Role) >= accounts.RoleLevel(who.role) {
		return nil, bad("ce compte a un rôle égal ou supérieur au vôtre")
	}
	switch r.PathValue("action") {
	case "role":
		if accounts.RoleLevel(who.role) < 2 {
			return nil, bad("réservé aux administrateurs")
		}
		if !accounts.ValidRole(req.Role) {
			return nil, bad("rôle inconnu (joueur, createur, moderateur, admin)")
		}
		if err := s.opt.Store.SetRole(r.Context(), key, req.Role); err != nil {
			return nil, err
		}
		s.inLoop(r.Context(), func(ctx *sim.Context) (any, error) { s.opt.Net.SetAccountRole(key, req.Role); return nil, nil })
		s.opt.Log.Info("administration : rôle changé", "par", who.account, "compte", acc.Name, "role", req.Role)
	case "bannir":
		until := accounts.Forever
		if req.Jours > 0 {
			until = time.Now().Add(time.Duration(req.Jours) * 24 * time.Hour)
		}
		if err := s.opt.Store.SetBan(r.Context(), key, until, strings.TrimSpace(req.Motif)); err != nil {
			return nil, err
		}
		reason := (&accounts.BanError{Until: until, Reason: strings.TrimSpace(req.Motif)}).Error()
		s.inLoop(r.Context(), func(ctx *sim.Context) (any, error) { return s.opt.Net.KickAccount(ctx, key, reason), nil })
		s.opt.Log.Info("administration : bannissement", "par", who.account, "compte", acc.Name, "jours", req.Jours, "motif", req.Motif)
	case "debannir":
		if err := s.opt.Store.SetBan(r.Context(), key, time.Time{}, ""); err != nil {
			return nil, err
		}
		s.opt.Log.Info("administration : bannissement levé", "par", who.account, "compte", acc.Name)
	default:
		return nil, bad("action inconnue")
	}
	return nil, nil
}

// --- Discussion, annonces, économie ---

func (s *Server) chat(_ http.ResponseWriter, r *http.Request, _ *session) (any, error) {
	return s.inLoop(r.Context(), func(ctx *sim.Context) (any, error) {
		l := s.opt.Game.ChatLog()
		slices.Reverse(l)
		if l == nil {
			l = []gameplay.ChatLine{}
		}
		return l, nil
	})
}

func (s *Server) announce(_ http.ResponseWriter, r *http.Request, who *session) (any, error) {
	var req struct {
		Texte string `json:"texte"`
	}
	if err := decode(r, &req); err != nil {
		return nil, err
	}
	if strings.TrimSpace(req.Texte) == "" {
		return nil, bad("annonce vide")
	}
	return s.inLoop(r.Context(), func(ctx *sim.Context) (any, error) {
		s.opt.Game.Announce(ctx, who.account, req.Texte)
		return nil, nil
	})
}

func (s *Server) transactions(_ http.ResponseWriter, r *http.Request, _ *session) (any, error) {
	n, _ := strconv.Atoi(r.URL.Query().Get("n"))
	list, err := s.opt.Store.RecentTransactions(r.Context(), min(max(n, 20), 500))
	if list == nil {
		list = []persistence.Transaction{}
	}
	return list, err
}

// --- Modules ---

type moduleView struct {
	ID          string                     `json:"id"`
	Nom         string                     `json:"nom"`
	Version     string                     `json:"version"`
	Description string                     `json:"description"`
	Exige       []string                   `json:"exige"`
	Optionnels  []string                   `json:"optionnels"`
	Actif       bool                       `json:"actif"`
	Reglages    map[string]modules.Setting `json:"reglages"`
	Valeurs     map[string]any             `json:"valeurs"`
}

func (s *Server) currentConfig() (config.Config, error) {
	if p := s.opt.Config.SourcePath(); p != "" {
		return config.Load(p)
	}
	return s.opt.Config, nil
}

func (s *Server) moduleList(_ http.ResponseWriter, _ *http.Request, _ *session) (any, error) {
	cfg, err := s.currentConfig()
	if err != nil {
		return nil, err
	}
	all, err := modules.Discover(cfg.Modules.Dossier)
	if err != nil && len(all) == 0 {
		return nil, err
	}
	out := []moduleView{}
	for id, m := range all {
		v := moduleView{ID: id, Nom: m.Nom, Version: m.Version, Description: m.Description, Exige: m.Requires,
			Optionnels: m.Optional, Actif: slices.Contains(cfg.Modules.Actifs, id), Reglages: m.Reglages, Valeurs: map[string]any{}}
		for k, r := range m.Reglages {
			v.Valeurs[k] = r.Defaut
			if over, ok := cfg.Modules.Reglages[id][k]; ok {
				v.Valeurs[k] = over
			}
		}
		out = append(out, v)
	}
	slices.SortFunc(out, func(a, b moduleView) int { return strings.Compare(a.ID, b.ID) })
	return map[string]any{"modules": out, "fichier": s.opt.Config.SourcePath()}, nil
}

func (s *Server) moduleSave(_ http.ResponseWriter, r *http.Request, who *session) (any, error) {
	var req struct {
		Actifs   []string                  `json:"actifs"`
		Reglages map[string]map[string]any `json:"reglages"`
	}
	if err := decode(r, &req); err != nil {
		return nil, err
	}
	path := s.opt.Config.SourcePath()
	if path == "" {
		return nil, bad("le serveur tourne sans fichier config.json : rien à enregistrer")
	}
	cfg, err := s.currentConfig()
	if err != nil {
		return nil, err
	}
	all, _ := modules.Discover(cfg.Modules.Dossier)
	if _, err := modules.Resolve(all, req.Actifs); err != nil {
		return nil, bad("%v", err)
	}
	// Réglages : seulement ceux que les modules déclarent, du bon type.
	for id, values := range req.Reglages {
		m := all[id]
		if m == nil {
			return nil, bad("module %q inconnu", id)
		}
		for k, v := range values {
			r, ok := m.Reglages[k]
			if !ok {
				return nil, bad("module %s : réglage %q inconnu", id, k)
			}
			if err := modules.CheckValue(r.Type, v); err != nil {
				return nil, bad("module %s, réglage %s : %v", id, k, err)
			}
		}
	}
	if err := config.SaveModules(path, req.Actifs, req.Reglages); err != nil {
		return nil, err
	}
	s.opt.Log.Info("administration : modules enregistrés", "par", who.account, "actifs", req.Actifs)
	s.opt.Reload()
	return map[string]string{"message": "Enregistré : les modules sont rechargés au prochain tick (voir le journal en cas d'erreur)."}, nil
}
