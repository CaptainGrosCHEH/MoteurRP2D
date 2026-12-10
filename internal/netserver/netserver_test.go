package netserver_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/coder/websocket"

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/accounts"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/clock"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/core"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/ecs"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/netserver"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/persistence/sqlitestore"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/protocol"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/sim"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/tilemap"
)

// harness : serveur HTTP de test + boucle de simulation pilotée à la main
// (une goroutine fait tourner les ticks).
type harness struct {
	t     *testing.T
	srv   *httptest.Server
	net   *netserver.Server
	loop  *sim.Loop
	world *ecs.World
	mu    sync.Mutex // protège le monde entre la goroutine des ticks et le test
	stop  chan struct{}
	done  chan struct{}
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	atlas, _, err := tilemap.LoadDir("../../monde/cartes")
	if err != nil {
		t.Fatal(err)
	}
	store, err := sqlitestore.Open(filepath.Join(t.TempDir(), "monde.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	acc := accounts.New(store, true).WithIterations(1000)
	ns, err := netserver.New(netserver.Config{
		StartMap: "village", StartPoint: "depart", ResourcesDir: "../../monde",
		Client:    fstest.MapFS{"index.html": {Data: []byte("<html>client</html>")}},
		SendEvery: 1, PlayerSpeed: 4, MaxCharacters: 2,
	}, atlas, acc, log)
	if err != nil {
		t.Fatal(err)
	}
	w := ecs.NewWorld()
	if err := core.Register(w); err != nil {
		t.Fatal(err)
	}
	c, _ := clock.New(clock.Config{TicksPerSecond: 50, TimeScale: 60, DawnHour: 6, DuskHour: 20, TransitionMinutes: 60},
		clock.State{GameTimeMs: 8 * clock.MsPerHour})
	l := sim.New(c, w, nil, sim.Options{Log: log})
	l.AddSystem(ns.InputSystem())
	l.AddSystem(core.MovementSystem(atlas))
	l.AddSystem(ns.OutputSystem())

	h := &harness{t: t, net: ns, loop: l, world: w, stop: make(chan struct{}), done: make(chan struct{})}
	h.srv = httptest.NewServer(ns.Handler())
	go func() {
		defer close(h.done)
		tk := time.NewTicker(20 * time.Millisecond)
		defer tk.Stop()
		for {
			select {
			case <-h.stop:
				return
			case <-tk.C:
				h.mu.Lock()
				l.Step()
				h.mu.Unlock()
			}
		}
	}()
	t.Cleanup(func() {
		close(h.stop)
		<-h.done
		h.srv.Close()
	})
	return h
}

type client struct {
	t    *testing.T
	conn *websocket.Conn
}

func (h *harness) dial(name, password string) *client {
	h.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	url := "ws" + strings.TrimPrefix(h.srv.URL, "http") + "/ws"
	conn, _, err := websocket.Dial(ctx, url, nil)
	if err != nil {
		h.t.Fatal(err)
	}
	h.t.Cleanup(func() { conn.CloseNow() })
	c := &client{t: h.t, conn: conn}
	c.send(protocol.ClientMessage{Type: protocol.TypeConnexion, Compte: name, MotDePasse: password})
	return c
}

// play se connecte et crée (ou reprend) le personnage du même nom ;
// renvoie le client et l'identifiant du personnage.
func (h *harness) play(account, password, character string) (*client, float64) {
	h.t.Helper()
	c := h.dial(account, password)
	acc := c.next(protocol.TypeCompte)
	for _, p := range acc["personnages"].([]any) {
		if pm := p.(map[string]any); pm["nom"] == character {
			c.send(protocol.ClientMessage{Type: protocol.TypeChoisirPersonnage, ID: uint64(pm["id"].(float64))})
			return c, c.next(protocol.TypeBienvenue)["entite"].(float64)
		}
	}
	c.send(protocol.ClientMessage{Type: protocol.TypeCreerPersonnage, Nom: character})
	return c, c.next(protocol.TypeBienvenue)["entite"].(float64)
}

func (c *client) send(m protocol.ClientMessage) {
	c.t.Helper()
	b, _ := json.Marshal(m)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := c.conn.Write(ctx, websocket.MessageText, b); err != nil {
		c.t.Fatal(err)
	}
}

// next lit le prochain message de type typ (en sautant les autres).
func (c *client) next(typ string) map[string]any {
	c.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for {
		_, b, err := c.conn.Read(ctx)
		if err != nil {
			c.t.Fatalf("en attendant %q : %v", typ, err)
		}
		var m map[string]any
		json.Unmarshal(b, &m)
		if m["type"] == typ {
			return m
		}
	}
}

// waitEtat lit des états jusqu'à ce que cond soit vraie.
func (c *client) waitEtat(cond func(ents []any) bool) {
	c.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		m := c.next(protocol.TypeEtat)
		if cond(m["entites"].([]any)) {
			return
		}
	}
	c.t.Fatal("condition jamais remplie")
}

func find(ents []any, id float64) map[string]any {
	for _, e := range ents {
		if em := e.(map[string]any); em["id"] == id {
			return em
		}
	}
	return nil
}

func TestLoginMoveAndSeeEachOther(t *testing.T) {
	h := newHarness(t)

	a := h.dial("Perceval", "graal123")
	acc := a.next(protocol.TypeCompte)
	if acc["compte"] != "Perceval" || acc["nouveau"] != true || acc["version_protocole"] != float64(protocol.Version) ||
		len(acc["personnages"].([]any)) != 0 || acc["max"] != 2.0 {
		t.Fatalf("compte : %v", acc)
	}
	a.send(protocol.ClientMessage{Type: protocol.TypeCreerPersonnage, Nom: "Perceval le Gallois"})
	bv := a.next(protocol.TypeBienvenue)
	if bv["nom"] != "Perceval le Gallois" {
		t.Fatalf("bienvenue : %v", bv)
	}
	me := bv["entite"].(float64)
	if c := a.next(protocol.TypeCarte); c["nom"] != "village" || c["url"] != "/api/cartes/village" {
		t.Fatalf("carte : %v", c)
	}
	// Apparition au point « depart » (20 ; 15).
	a.waitEtat(func(ents []any) bool {
		e := find(ents, me)
		return e != nil && e["x"] == 20.5 && e["y"] == 15.5 && e["sprite"] == "joueur" && e["joueur"] == true
	})

	// Aller en (24 ; 15) : 4 cases à 4 cases/s.
	a.send(protocol.ClientMessage{Type: protocol.TypeDeplacer, X: 24, Y: 15})
	a.waitEtat(func(ents []any) bool { e := find(ents, me); return e["x"] == 24.5 && e["y"] == 15.5 })

	// Destination dans un mur : ignorée.
	a.send(protocol.ClientMessage{Type: protocol.TypeDeplacer, X: 0, Y: 0})

	// Marcher vers le haut au clavier, puis s'arrêter.
	a.send(protocol.ClientMessage{Type: protocol.TypeMarcher, DY: -1})
	a.waitEtat(func(ents []any) bool { return find(ents, me)["y"].(float64) <= 13.5 })
	a.send(protocol.ClientMessage{Type: protocol.TypeMarcher})
	time.Sleep(400 * time.Millisecond)
	h.mu.Lock()
	p := *ecs.Get[core.Position](h.world, ecs.EntityID(me))
	h.mu.Unlock()
	if p.X != 24.5 || p.Y != float64(int(p.Y))+0.5 {
		t.Fatalf("arrêt hors du centre d'une case : %+v", p)
	}

	// Un second joueur voit le premier, et inversement.
	b, other := h.play("Gauvain", "graal456", "Gauvain")
	b.waitEtat(func(ents []any) bool { return find(ents, me) != nil && find(ents, other) != nil })
	a.waitEtat(func(ents []any) bool { return find(ents, other) != nil })

	// Ping.
	a.send(protocol.ClientMessage{Type: protocol.TypePing, N: 42})
	if pong := a.next(protocol.TypePong); pong["n"] != 42.0 {
		t.Fatalf("pong : %v", pong)
	}

	// Quand Gauvain part, il disparaît pour Perceval ; son personnage reste.
	b.conn.Close(websocket.StatusNormalClosure, "")
	a.waitEtat(func(ents []any) bool { return find(ents, other) == nil })
	h.mu.Lock()
	alive := h.world.Alive(ecs.EntityID(other))
	h.mu.Unlock()
	if !alive {
		t.Fatal("le personnage d'un joueur parti doit rester dans le monde")
	}

	// Il revient : son personnage est dans la liste, il le reprend.
	b2 := h.dial("gauvain", "graal456")
	acc2 := b2.next(protocol.TypeCompte)
	list := acc2["personnages"].([]any)
	if acc2["nouveau"] != false || len(list) != 1 || list[0].(map[string]any)["id"] != other ||
		list[0].(map[string]any)["carte"] != "village" {
		t.Fatalf("retour : %v", acc2)
	}
	b2.send(protocol.ClientMessage{Type: protocol.TypeChoisirPersonnage, ID: uint64(other)})
	if b2.next(protocol.TypeBienvenue)["entite"] != other {
		t.Fatal("mauvais personnage repris")
	}
}

func TestSeveralCharacters(t *testing.T) {
	h := newHarness(t)
	c := h.dial("Merlin", "enchanteur")
	c.next(protocol.TypeCompte)

	// Nom invalide, puis premier personnage.
	c.send(protocol.ClientMessage{Type: protocol.TypeCreerPersonnage, Nom: "x"})
	if e := c.next(protocol.TypeErreur); !strings.Contains(e["message"].(string), "invalide") || e["fatale"] == true {
		t.Fatalf("%v", e)
	}
	c.send(protocol.ClientMessage{Type: protocol.TypeCreerPersonnage, Nom: "Merlin"})
	first := c.next(protocol.TypeBienvenue)["entite"].(float64)

	// Changer de personnage : retour à la liste, le premier disparaît du monde.
	c.send(protocol.ClientMessage{Type: protocol.TypeChangerPersonnage})
	if l := c.next(protocol.TypeCompte)["personnages"].([]any); len(l) != 1 {
		t.Fatalf("liste : %v", l)
	}
	// Un nom déjà pris (même par un autre compte, casse différente) est refusé.
	other, _ := h.play("Viviane", "lacdame1", "Viviane")
	_ = other
	c.send(protocol.ClientMessage{Type: protocol.TypeCreerPersonnage, Nom: "VIVIANE"})
	if e := c.next(protocol.TypeErreur); !strings.Contains(e["message"].(string), "déjà pris") {
		t.Fatalf("%v", e)
	}
	c.send(protocol.ClientMessage{Type: protocol.TypeCreerPersonnage, Nom: "Myrddin"})
	second := c.next(protocol.TypeBienvenue)["entite"].(float64)
	if second == first {
		t.Fatal("même identifiant")
	}
	// Maximum de 2 atteint.
	c.send(protocol.ClientMessage{Type: protocol.TypeChangerPersonnage})
	if l := c.next(protocol.TypeCompte)["personnages"].([]any); len(l) != 2 {
		t.Fatalf("liste : %v", l)
	}
	c.send(protocol.ClientMessage{Type: protocol.TypeCreerPersonnage, Nom: "Ambrosius"})
	if e := c.next(protocol.TypeErreur); !strings.Contains(e["message"].(string), "maximal") {
		t.Fatalf("%v", e)
	}
	// On ne peut pas prendre le personnage d'un autre compte.
	vid := h.dial("Viviane", "lacdame1")
	vid.next(protocol.TypeCompte)
	vid.send(protocol.ClientMessage{Type: protocol.TypeChoisirPersonnage, ID: uint64(first)})
	if e := vid.next(protocol.TypeErreur); !strings.Contains(e["message"].(string), "inconnu") {
		t.Fatalf("%v", e)
	}
	// Reprendre le premier.
	c.send(protocol.ClientMessage{Type: protocol.TypeChoisirPersonnage, ID: uint64(first)})
	if c.next(protocol.TypeBienvenue)["entite"] != first {
		t.Fatal("mauvais personnage")
	}
	c.waitEtat(func(ents []any) bool { return find(ents, first) != nil && find(ents, second) == nil })
}

func TestRejectedLogins(t *testing.T) {
	h := newHarness(t)
	h.play("Lancelot", "excalibur", "Lancelot")

	bad := h.dial("Lancelot", "mauvais!")
	if e := bad.next(protocol.TypeErreur); e["fatale"] != true || !strings.Contains(e["message"].(string), "mot de passe") {
		t.Fatalf("mauvais mot de passe : %v", e)
	}
	if e := h.dial("x", "excalibur").next(protocol.TypeErreur); !strings.Contains(e["message"].(string), "nom invalide") {
		t.Fatalf("nom invalide : %v", e)
	}

	// Premier message qui n'est pas « connexion ».
	ctx := context.Background()
	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(h.srv.URL, "http")+"/ws", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	conn.Write(ctx, websocket.MessageText, []byte(`{"type":"deplacer","x":1,"y":1}`))
	_, b, _ := conn.Read(ctx)
	if !strings.Contains(string(b), "premier message") {
		t.Fatalf("%s", b)
	}
}

func TestSecondLoginReplacesFirst(t *testing.T) {
	h := newHarness(t)
	a, id := h.play("Tristan", "iseut123", "Tristan")
	b, id2 := h.play("Tristan", "iseut123", "Tristan")
	if id2 != id {
		t.Fatal("la seconde connexion doit reprendre le même personnage")
	}
	if e := a.next(protocol.TypeErreur); !strings.Contains(e["message"].(string), "autre endroit") {
		t.Fatalf("%v", e)
	}
	// La seconde connexion continue de recevoir l'état.
	b.waitEtat(func(ents []any) bool { return find(ents, id) != nil })
}

func TestHTTPRoutes(t *testing.T) {
	h := newHarness(t)
	get := func(path string) (int, string) {
		r, err := http.Get(h.srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Body.Close()
		b, _ := io.ReadAll(r.Body)
		return r.StatusCode, string(b)
	}
	if code, body := get("/"); code != 200 || !strings.Contains(body, "client") {
		t.Fatalf("/ : %d %s", code, body)
	}
	code, body := get("/api/cartes/village")
	if code != 200 {
		t.Fatalf("carte : %d", code)
	}
	var m struct {
		Tilesets []struct {
			Name     string `json:"name"`
			Image    string `json:"image"`
			FirstGID int    `json:"firstgid"`
			Source   string `json:"source"`
		} `json:"tilesets"`
	}
	json.Unmarshal([]byte(body), &m)
	if len(m.Tilesets) != 1 || m.Tilesets[0].Image != "/monde/tilesets/base.png" || m.Tilesets[0].FirstGID != 1 || m.Tilesets[0].Name != "base" {
		t.Fatalf("tileset non intégré : %+v", m.Tilesets)
	}
	if strings.Contains(body, "carte_cible") {
		t.Fatal("les propriétés des objets ne doivent pas être envoyées au client")
	}
	if code, _ := get("/api/cartes/inconnue"); code != 404 {
		t.Fatalf("carte inconnue : %d", code)
	}
	if code, _ := get("/monde/tilesets/base.png"); code != 200 {
		t.Fatalf("image : %d", code)
	}
	if code, _ := get("/monde/tilesets/"); code != 404 {
		t.Fatalf("liste de dossier : %d", code)
	}
	if code, _ := get("/monde/../go.mod"); code == 200 {
		t.Fatal("sortie du dossier des ressources")
	}
}
