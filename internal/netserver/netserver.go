// Package netserver est l'entrée publique du serveur : le client web
// (fichiers statiques), les cartes et leurs images, et le WebSocket de jeu.
//
// Le réseau ne touche jamais le monde directement : les connexions déposent
// des commandes dans une file, que la boucle de simulation vide au début de
// chaque tick (système InputSystem) ; à la fin du tick, OutputSystem envoie à
// chaque joueur l'état de sa carte. Les champs marqués « boucle » ne sont lus
// et écrits que depuis ces systèmes.
package netserver

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/accounts"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/ecs"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/gameplay"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/protocol"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/tilemap"
)

// Config règle l'entrée publique.
type Config struct {
	Addr         string // adresse d'écoute, par exemple ":8080"
	StartMap     string // carte d'apparition des nouveaux personnages
	StartPoint   string // objet « point » de cette carte
	ResourcesDir string // dossier servi sous /monde/ (images des tilesets)
	Client       fs.FS  // fichiers du client web
	SendEvery    int    // envoi de l'état tous les N ticks
	PlayerSpeed  float64
	// MaxCharacters : nombre de personnages par compte.
	MaxCharacters int
	// Game : moteur de jeu (actions, événements) ; facultatif.
	Game *gameplay.Engine
	// Public : API publique servie sous /api/v1/ ; facultative.
	Public http.Handler
	// TLS : HTTPS ; nil : HTTP simple (derrière un relais qui fait HTTPS).
	TLS *TLSOptions
}

// Limites de protection.
const (
	maxMessageSize   = 4096
	maxAdminMessage  = 64 << 10 // scripts d'événements du mode créateur
	loginTimeout     = 20 * time.Second
	writeTimeout     = 5 * time.Second
	outQueue         = 64 // messages en attente par joueur avant déconnexion
	maxMsgsPerSecond = 40 // au-delà, le client est déconnecté
	commandQueue     = 4096
	maxPathNodes     = 4000
)

// Server est l'entrée publique.
type Server struct {
	cfg      Config
	atlas    *tilemap.Atlas
	accounts *accounts.Service
	log      *slog.Logger

	cmds   chan command
	nextID atomic.Uint64

	mu       sync.Mutex
	sessions map[uint64]*session // toutes les connexions ouvertes

	mapJSON sync.Map // nom de carte → []byte (cartes prêtes pour le client)

	httpSrv  *http.Server
	listener net.Listener
	// Redirection HTTP → HTTPS (et défis Let's Encrypt).
	redirect  *http.Server
	redirectL net.Listener

	// boucle
	online    map[ecs.EntityID]*session // personnages en jeu
	byAccount map[string]*session       // sessions authentifiées, par clé de compte
	tickCount int
}

// New crée l'entrée publique.
func New(cfg Config, atlas *tilemap.Atlas, acc *accounts.Service, log *slog.Logger) (*Server, error) {
	m, ok := atlas.Get(cfg.StartMap)
	if !ok {
		return nil, fmt.Errorf("carte de départ %q introuvable", cfg.StartMap)
	}
	if _, ok := m.Point(cfg.StartPoint); !ok {
		return nil, fmt.Errorf("point de départ %q introuvable dans la carte %s", cfg.StartPoint, cfg.StartMap)
	}
	if cfg.SendEvery < 1 {
		cfg.SendEvery = 1
	}
	if cfg.PlayerSpeed <= 0 {
		cfg.PlayerSpeed = 4
	}
	if cfg.MaxCharacters < 1 {
		cfg.MaxCharacters = 1
	}
	s := &Server{
		cfg: cfg, atlas: atlas, accounts: acc, log: log,
		cmds:      make(chan command, commandQueue),
		sessions:  map[uint64]*session{},
		online:    map[ecs.EntityID]*session{},
		byAccount: map[string]*session{},
	}
	return s, nil
}

// Handler renvoie le routeur HTTP (utile aussi pour les tests).
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /ws", s.handleWS)
	mux.HandleFunc("GET /api/cartes/{nom}", s.handleMap)
	if s.cfg.Public != nil {
		mux.Handle("GET /api/v1/", s.cfg.Public)
		mux.Handle("OPTIONS /api/v1/", s.cfg.Public)
		mux.Handle("GET /api/v1", http.RedirectHandler("/api/v1/", http.StatusMovedPermanently))
	}
	mux.Handle("GET /monde/", http.StripPrefix("/monde/", noDirListing(http.FileServer(http.Dir(s.cfg.ResourcesDir)))))
	mux.Handle("GET /", noDirListing(http.FileServerFS(s.cfg.Client)))
	return mux
}

// noDirListing refuse l'affichage du contenu des dossiers (sauf la racine,
// qui sert index.html).
func noDirListing(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" && r.URL.Path != "" && strings.HasSuffix(r.URL.Path, "/") {
			http.NotFound(w, r)
			return
		}
		h.ServeHTTP(w, r)
	})
}

// Listen ouvre le port d'écoute (séparé de Serve pour connaître l'adresse
// réelle, utile avec le port 0 dans les tests).
func (s *Server) Listen() (net.Addr, error) {
	l, err := net.Listen("tcp", s.cfg.Addr)
	if err != nil {
		return nil, err
	}
	if s.cfg.TLS.Enabled() {
		cfg, redirect, err := tlsSetup(s.cfg.TLS, l.Addr().String(), s.log)
		if err != nil {
			l.Close()
			return nil, err
		}
		l = tls.NewListener(l, cfg)
		if s.cfg.TLS.RedirectAddr != "" {
			rl, err := net.Listen("tcp", s.cfg.TLS.RedirectAddr)
			if err != nil {
				l.Close()
				return nil, fmt.Errorf("redirection HTTP : %w", err)
			}
			s.redirect = &http.Server{Handler: redirect, ReadHeaderTimeout: 10 * time.Second}
			s.redirectL = rl
		}
	}
	s.listener = l
	return l.Addr(), nil
}

// RedirectAddr : adresse de la redirection HTTP → HTTPS (nil sans elle).
func (s *Server) RedirectAddr() net.Addr {
	if s.redirectL == nil {
		return nil
	}
	return s.redirectL.Addr()
}

// Serve sert les requêtes jusqu'à l'annulation de ctx, puis ferme toutes
// les connexions.
func (s *Server) Serve(ctx context.Context) error {
	if s.listener == nil {
		if _, err := s.Listen(); err != nil {
			return err
		}
	}
	s.httpSrv = &http.Server{
		Handler:           s.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return context.WithoutCancel(ctx) },
	}
	errc := make(chan error, 1)
	go func() { errc <- s.httpSrv.Serve(s.listener) }()
	if s.redirect != nil {
		go s.redirect.Serve(s.redirectL)
		defer s.redirect.Close()
		s.log.Info("redirection HTTP vers HTTPS", "adresse", s.redirectL.Addr().String())
	}
	s.log.Info("entrée publique ouverte", "adresse", s.listener.Addr().String(), "https", s.cfg.TLS.Enabled())
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	s.mu.Lock()
	for _, sess := range s.sessions {
		sess.sendNow(protocol.Erreur{Type: protocol.TypeErreur, Message: "le serveur s'arrête", Fatale: true})
		sess.close(websocket.StatusGoingAway, "arrêt du serveur")
	}
	s.mu.Unlock()
	shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return s.httpSrv.Shutdown(shutCtx)
}

func (s *Server) handleMap(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("nom")
	if b, ok := s.mapJSON.Load(name); ok {
		writeJSON(w, b.([]byte))
		return
	}
	m, ok := s.atlas.Get(name)
	if !ok {
		http.NotFound(w, r)
		return
	}
	b, err := tilemap.ClientJSON(m, s.cfg.ResourcesDir, "/monde")
	if err != nil {
		s.log.Error("préparation de la carte pour le client", "carte", name, "erreur", err)
		http.Error(w, "carte indisponible", http.StatusInternalServerError)
		return
	}
	s.mapJSON.Store(name, b)
	writeJSON(w, b)
}

func writeJSON(w http.ResponseWriter, b []byte) {
	w.Header().Set("Content-Type", "application/json")
	w.Write(b)
}

// --- Connexions ---

type session struct {
	id      uint64
	remote  string
	conn    *websocket.Conn
	out     chan []byte
	done    chan struct{}
	closing sync.Once
	log     *slog.Logger

	account string // nom du compte, fixé avant l'entrée dans la boucle
	key     string // clé du compte (accounts.Key)
	role    string // joueur, moderateur, admin
	created bool

	// boucle
	entity  ecs.EntityID
	mapName string
}

func (ss *session) close(code websocket.StatusCode, reason string) {
	ss.closing.Do(func() {
		close(ss.done)
		go ss.conn.Close(code, reason)
	})
}

// send met un message en file sans jamais bloquer : un client trop lent
// est déconnecté.
func (ss *session) send(v any) {
	b, err := json.Marshal(v)
	if err != nil {
		ss.log.Error("encodage d'un message", "erreur", err)
		return
	}
	ss.sendBytes(b)
}

func (ss *session) sendBytes(b []byte) {
	select {
	case <-ss.done:
	case ss.out <- b:
	default:
		ss.log.Warn("client trop lent, déconnecté", "session", ss.id, "compte", ss.account)
		ss.close(websocket.StatusPolicyViolation, "trop lent")
	}
}

// player adapte une session à gameplay.Player.
type player struct{ s *session }

func (p player) Send(v any) { p.s.send(v) }

// sendNow écrit directement (hors file), pour les erreurs avant fermeture.
func (ss *session) sendNow(v any) {
	b, _ := json.Marshal(v)
	ctx, cancel := context.WithTimeout(context.Background(), writeTimeout)
	defer cancel()
	ss.conn.Write(ctx, websocket.MessageText, b)
}

// closeAfterFlush ferme la connexion une fois envoyés les messages déjà en
// file (un message vide sert de signal au rédacteur).
func (ss *session) closeAfterFlush() {
	select {
	case ss.out <- nil:
	default:
		ss.close(websocket.StatusPolicyViolation, "connexion remplacée")
	}
}

func (ss *session) writer() {
	for {
		select {
		case <-ss.done:
			return
		case b := <-ss.out:
			if b == nil {
				ss.close(websocket.StatusPolicyViolation, "connexion remplacée")
				return
			}
			ctx, cancel := context.WithTimeout(context.Background(), writeTimeout)
			err := ss.conn.Write(ctx, websocket.MessageText, b)
			cancel()
			if err != nil {
				ss.close(websocket.StatusInternalError, "écriture impossible")
				return
			}
		}
	}
}

func (s *Server) handleWS(w http.ResponseWriter, r *http.Request) {
	conn, err := websocket.Accept(w, r, nil) // refuse les origines étrangères
	if err != nil {
		return
	}
	conn.SetReadLimit(maxMessageSize)
	sess := &session{
		id: s.nextID.Add(1), remote: r.RemoteAddr, conn: conn,
		out: make(chan []byte, outQueue), done: make(chan struct{}),
	}
	sess.log = s.log.With("session", sess.id)
	s.mu.Lock()
	s.sessions[sess.id] = sess
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.sessions, sess.id)
		s.mu.Unlock()
		sess.close(websocket.StatusNormalClosure, "")
	}()

	ctx := context.WithoutCancel(r.Context())
	if !s.login(ctx, sess) {
		return
	}
	go sess.writer()
	s.enqueue(command{kind: cmdLogin, s: sess})
	defer s.enqueue(command{kind: cmdLogout, s: sess})

	window, count := time.Now(), 0
	for {
		_, b, err := conn.Read(ctx)
		if err != nil {
			return
		}
		select {
		case <-sess.done:
			return
		default:
		}
		if time.Since(window) > time.Second {
			window, count = time.Now(), 0
		}
		count++
		if count > maxMsgsPerSecond {
			sess.log.Warn("trop de messages, client déconnecté", "compte", sess.account)
			sess.sendNow(protocol.Erreur{Type: protocol.TypeErreur, Message: "trop de messages", Fatale: true})
			return
		}
		var msg protocol.ClientMessage
		if err := json.Unmarshal(b, &msg); err != nil {
			sess.send(protocol.Erreur{Type: protocol.TypeErreur, Message: "message illisible"})
			continue
		}
		switch msg.Type {
		case protocol.TypePing:
			sess.send(protocol.Pong{Type: protocol.TypePong, N: msg.N})
		case protocol.TypeChoisirPersonnage:
			s.enqueue(command{kind: cmdChoose, s: sess, id: ecs.EntityID(msg.ID)})
		case protocol.TypeCreerPersonnage:
			s.enqueue(command{kind: cmdCreate, s: sess, name: msg.Nom})
		case protocol.TypeChangerPersonnage:
			s.enqueue(command{kind: cmdSwitch, s: sess})
		case protocol.TypeAction:
			s.enqueue(command{kind: cmdAct, s: sess, action: msg.Action, target: msg.Cible})
		case protocol.TypeObjet:
			s.enqueue(command{kind: cmdItem, s: sess, action: msg.Operation, x: msg.Case, y: msg.Vers,
				px: msg.X, py: msg.Y, target: msg.Emplacement, id: ecs.EntityID(max(msg.Quantite, 0))})
		case protocol.TypeEchange, protocol.TypeBoutique, protocol.TypeDire, protocol.TypeGroupe, protocol.TypeGuilde, protocol.TypeCreateur:
			s.enqueue(command{kind: cmdTrade, s: sess, msg: msg})
		case protocol.TypeLancer:
			s.enqueue(command{kind: cmdCast, s: sess, target: msg.Sort})
		case protocol.TypeCibler:
			s.enqueue(command{kind: cmdTarget, s: sess, target: msg.Cible})
		case protocol.TypeFabriquer:
			s.enqueue(command{kind: cmdCraft, s: sess, target: msg.Recette})
		case protocol.TypeDialogueSuite:
			s.enqueue(command{kind: cmdAnswer, s: sess, x: msg.Choix})
		case protocol.TypeDeplacer:
			s.enqueue(command{kind: cmdMoveTo, s: sess, x: msg.X, y: msg.Y})
		case protocol.TypeMarcher:
			s.enqueue(command{kind: cmdWalk, s: sess, x: clamp1(msg.DX), y: clamp1(msg.DY)})
		default:
			sess.send(protocol.Erreur{Type: protocol.TypeErreur, Message: fmt.Sprintf("type de message inconnu %q", msg.Type)})
		}
	}
}

// login attend le message de connexion et vérifie le compte.
func (s *Server) login(ctx context.Context, sess *session) bool {
	lctx, cancel := context.WithTimeout(ctx, loginTimeout)
	defer cancel()
	_, b, err := sess.conn.Read(lctx)
	if err != nil {
		return false
	}
	var msg protocol.ClientMessage
	if json.Unmarshal(b, &msg) != nil || msg.Type != protocol.TypeConnexion {
		sess.sendNow(protocol.Erreur{Type: protocol.TypeErreur, Message: "le premier message doit être « connexion »", Fatale: true})
		return false
	}
	name, created, err := s.accounts.Login(lctx, msg.Compte, msg.MotDePasse)
	if err != nil {
		text := "connexion impossible"
		if accounts.IsUserError(err) {
			text = err.Error()
		} else {
			sess.log.Error("connexion", "erreur", err)
		}
		sess.log.Info("connexion refusée", "compte", msg.Compte, "raison", text, "adresse", sess.remote)
		sess.sendNow(protocol.Erreur{Type: protocol.TypeErreur, Message: text, Fatale: true})
		return false
	}
	sess.account, sess.key, sess.created, sess.role = name, accounts.Key(name), created, accounts.RolePlayer
	if acc, err := s.accounts.Account(lctx, name); err == nil && acc != nil && acc.Role != "" {
		sess.role = acc.Role
	}
	if accounts.CanCreate(sess.role) {
		sess.conn.SetReadLimit(maxAdminMessage)
	}
	sess.log = sess.log.With("compte", name)
	if created {
		sess.log.Info("compte créé", "adresse", sess.remote)
	}
	return true
}

func clamp1(v int) int { return max(-1, min(1, v)) }

// --- Commandes vers la boucle ---

type cmdKind int

const (
	cmdLogin cmdKind = iota
	cmdLogout
	cmdChoose
	cmdCreate
	cmdSwitch
	cmdMoveTo
	cmdWalk
	cmdAct
	cmdAnswer
	cmdItem
	cmdCraft
	cmdCast
	cmdTarget
	cmdTrade
)

type command struct {
	kind   cmdKind
	s      *session
	msg    protocol.ClientMessage // échange, boutique : message complet
	x, y   int
	px, py int
	id     ecs.EntityID
	name   string
	action string
	target string
}

func (s *Server) enqueue(c command) {
	select {
	case s.cmds <- c:
	default:
		// File pleine : le serveur est saturé ; mieux vaut perdre une
		// commande que bloquer la lecture. Les connexions et déconnexions
		// ne doivent pas être perdues : on attend un peu pour elles.
		if c.kind == cmdLogin || c.kind == cmdLogout {
			select {
			case s.cmds <- c:
			case <-time.After(time.Second):
				s.log.Error("file de commandes saturée, commande perdue", "type", c.kind)
			}
		}
	}
}
