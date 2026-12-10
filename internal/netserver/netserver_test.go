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
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/bus"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/clock"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/core"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/ecs"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/events"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/gameplay"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/modules"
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
	log := slog.New(slog.NewTextHandler(testLogOut, nil))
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
	eventBus := bus.New(log)
	mods := modules.NewManager("../../modules", eventBus, log)
	if err := mods.Load([]string{"base"}, nil); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(mods.Close)
	lib, err := events.LoadDir("../../monde/evenements", atlas, mods)
	if err != nil {
		t.Fatal(err)
	}
	game := gameplay.New(atlas, lib, log)
	game.SetBus(eventBus)
	game.SetModules(mods)
	ns, err := netserver.New(netserver.Config{
		Game:     game,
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
	l.AddSystem(game.System())
	l.AddSystem(ns.OutputSystem())

	mods.SetNotifier(ns)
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

// actionsWith attend une liste d'actions contenant l'action id et renvoie sa cible.
func (c *client) actionsWith(id, label string) string {
	c.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		m := c.next(protocol.TypeActions)
		for _, a := range m["liste"].([]any) {
			am := a.(map[string]any)
			if am["id"] == id && strings.Contains(am["libelle"].(string), label) {
				return am["cible"].(string)
			}
		}
	}
	c.t.Fatalf("action %s %q jamais proposée", id, label)
	return ""
}

func (c *client) dialogue(contains string) map[string]any {
	c.t.Helper()
	d := c.next(protocol.TypeDialogue)
	if !strings.Contains(d["texte"].(string), contains) {
		c.t.Fatalf("dialogue %q, attendu %q", d["texte"], contains)
	}
	return d
}

func (c *client) answer(choice int) {
	c.send(protocol.ClientMessage{Type: protocol.TypeDialogueSuite, Choix: choice})
}

func TestActionsAndEvents(t *testing.T) {
	h := newHarness(t)
	// Un villageois qui parle, en (21 ; 14).
	h.mu.Lock()
	npc := h.world.NewEntity()
	ecs.Add(h.world, npc, core.Nom{Valeur: "Aldric"})
	ecs.Add(h.world, npc, core.At("village", tilemap.Cell{X: 21, Y: 14}))
	ecs.Add(h.world, npc, core.Dialogue{Evenement: "villageois"})
	h.mu.Unlock()

	c, me := h.play("Perceval", "graal123", "Perceval")
	_ = me
	// Au départ (20 ; 15) : le villageois est à portée, pas le panneau (19 ; 13).
	talk := c.actionsWith(gameplay.ActionTalk, "Aldric")
	c.send(protocol.ClientMessage{Type: protocol.TypeAction, Action: gameplay.ActionTalk, Cible: talk})
	d := c.dialogue("On m'appelle Aldric")
	if d["nom"] != "Aldric" {
		t.Fatalf("orateur : %v", d)
	}
	// Pendant le dialogue, impossible de bouger.
	c.send(protocol.ClientMessage{Type: protocol.TypeDeplacer, X: 24, Y: 15})
	c.answer(0)
	c.dialogue("bavardé 1 fois")
	c.answer(0)
	c.next(protocol.TypeFinDialogue)
	h.mu.Lock()
	if p := ecs.Get[core.Position](h.world, ecs.EntityID(me)); p.X != 20.5 {
		h.mu.Unlock()
		t.Fatalf("déplacement pendant le dialogue : %+v", p)
	}
	h.mu.Unlock()
	// Deuxième conversation : il se souvient de nous.
	c.send(protocol.ClientMessage{Type: protocol.TypeAction, Action: gameplay.ActionTalk, Cible: talk})
	c.dialogue("Re-bonjour, Perceval")
	c.answer(0)
	c.dialogue("bavardé 2 fois")
	c.answer(0)
	c.next(protocol.TypeFinDialogue)

	// Action hors de portée : refusée.
	c.send(protocol.ClientMessage{Type: protocol.TypeAction, Action: gameplay.ActionOpen, Cible: "objet:village:6"})
	if e := c.next(protocol.TypeErreur); !strings.Contains(e["message"].(string), "impossible") {
		t.Fatalf("%v", e)
	}

	// Aller près du panneau, l'examiner, accepter d'entrer dans la maison.
	c.send(protocol.ClientMessage{Type: protocol.TypeDeplacer, X: 20, Y: 14})
	panneau := c.actionsWith(gameplay.ActionExamine, "panneau")
	c.send(protocol.ClientMessage{Type: protocol.TypeAction, Action: gameplay.ActionExamine, Cible: panneau})
	c.dialogue("Bienvenue au village")
	c.answer(0)
	ch := c.dialogue("Y aller ?")
	if len(ch["choix"].([]any)) != 2 {
		t.Fatalf("choix : %v", ch)
	}
	c.answer(0) // Oui
	c.next(protocol.TypeFinDialogue)
	// Événement automatique à l'arrivée (une seule fois), puis la carte.
	c.dialogue("Il fait bon")
	if m := c.next(protocol.TypeCarte); m["nom"] != "maison" {
		t.Fatalf("carte : %v", m)
	}
	c.answer(0)
	c.next(protocol.TypeFinDialogue)

	// Sortir par la porte (contact) : retour au village devant la maison.
	c.send(protocol.ClientMessage{Type: protocol.TypeDeplacer, X: 6, Y: 9})
	if m := c.next(protocol.TypeCarte); m["nom"] != "village" {
		t.Fatalf("carte : %v", m)
	}
	c.waitEtat(func(ents []any) bool { e := find(ents, me); return e["x"] == 10.5 && e["y"] == 10.5 })

	// Revenir dans la maison : pas de second message d'accueil (une_fois).
	c.send(protocol.ClientMessage{Type: protocol.TypeDeplacer, X: 10, Y: 9})
	if m := c.next(protocol.TypeCarte); m["nom"] != "maison" {
		t.Fatalf("carte : %v", m)
	}
	// Ouvrir le coffre verrouillé de la maison.
	c.send(protocol.ClientMessage{Type: protocol.TypeDeplacer, X: 3, Y: 3})
	coffre := c.actionsWith(gameplay.ActionOpen, "coffre_maison")
	c.send(protocol.ClientMessage{Type: protocol.TypeAction, Action: gameplay.ActionOpen, Cible: coffre})
	c.dialogue("verrouillé")
	c.answer(0)
	c.next(protocol.TypeFinDialogue)

	// La dalle gravée du village se déclenche au contact.
	c.send(protocol.ClientMessage{Type: protocol.TypeDeplacer, X: 6, Y: 9})
	c.next(protocol.TypeCarte)
	c.send(protocol.ClientMessage{Type: protocol.TypeDeplacer, X: 26, Y: 15})
	c.dialogue("dalle gravée")

	// La mémoire du personnage est dans le monde (donc sauvegardée).
	h.mu.Lock()
	mem := ecs.Get[core.Memoire](h.world, ecs.EntityID(me))
	h.mu.Unlock()
	if mem == nil || !mem.Switch("salue_village") || mem.Var("lectures_panneau") != 1 || !mem.Switch("_fait:maison#5") {
		t.Fatalf("mémoire : %+v", mem)
	}
}

var testLogOut io.Writer = io.Discard

// inv lit les messages « inventaire » jusqu'à ce que cond soit vraie.
func (c *client) inv(cond func(sac []any, eq map[string]any) bool) {
	c.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		m := c.next(protocol.TypeInventaire)
		if cond(m["sac"].([]any), m["equipement"].(map[string]any)) {
			return
		}
	}
	c.t.Fatal("inventaire jamais conforme")
}

func pile(sac []any, i int) (string, float64) {
	p := sac[i].(map[string]any)
	o, _ := p["objet"].(string)
	q, _ := p["quantite"].(float64)
	return o, q
}

func (c *client) item(op string, slot int, extra ...func(*protocol.ClientMessage)) {
	m := protocol.ClientMessage{Type: protocol.TypeObjet, Operation: op, Case: slot}
	for _, f := range extra {
		f(&m)
	}
	c.send(m)
}

func TestInventoryAndChests(t *testing.T) {
	h := newHarness(t)
	c, me := h.play("Bohort", "graal123", "Bohort")
	if cat := c.next(protocol.TypeObjets); len(cat["liste"].([]any)) != 7 {
		t.Fatalf("catalogue : %v", cat)
	}
	c.inv(func(sac []any, _ map[string]any) bool { return len(sac) == gameplay.DefaultBagSize })

	// Coffre de la place, en (22 ; 13).
	c.send(protocol.ClientMessage{Type: protocol.TypeDeplacer, X: 21, Y: 14})
	coffre := c.actionsWith(gameplay.ActionOpen, "coffre_place")
	c.send(protocol.ClientMessage{Type: protocol.TypeAction, Action: gameplay.ActionOpen, Cible: coffre})
	ct := c.next(protocol.TypeConteneur)
	cases := ct["cases"].([]any)
	if o, q := pile(cases, 0); o != "base.pomme" || q != 5 {
		t.Fatalf("coffre : %v", cases)
	}
	if o, _ := pile(cases, 2); o != "base.cle_maison" {
		t.Fatalf("coffre : %v", cases)
	}
	c.item("prendre", 2) // la clé
	c.item("prendre", 0) // les pommes
	c.inv(func(sac []any, _ map[string]any) bool {
		o0, _ := pile(sac, 0)
		o1, q1 := pile(sac, 1)
		return o0 == "base.cle_maison" && o1 == "base.pomme" && q1 == 5
	})
	// Déposer une pomme… non : déposer toute la pile, puis la reprendre.
	c.item("deposer", 1)
	c.inv(func(sac []any, _ map[string]any) bool { o, _ := pile(sac, 1); return o == "" })
	c.item("prendre", 0)
	c.inv(func(sac []any, _ map[string]any) bool { o, _ := pile(sac, 1); return o == "base.pomme" })

	// Manger une pomme : une de moins, et le module « base » réagit.
	c.item("utiliser", 1)
	if n := c.next(protocol.TypeNotification); !strings.Contains(n["texte"].(string), "Pomme") {
		t.Fatalf("notification : %v", n)
	}
	c.inv(func(sac []any, _ map[string]any) bool { _, q := pile(sac, 1); return q == 4 })
	// La clé ne s'utilise pas.
	c.item("utiliser", 0)
	if e := c.next(protocol.TypeErreur); !strings.Contains(e["message"].(string), "ne s'utilise pas") {
		t.Fatalf("%v", e)
	}
	// Ranger : la clé passe en case 5.
	c.item("ranger", 0, func(m *protocol.ClientMessage) { m.Vers = 5 })
	c.inv(func(sac []any, _ map[string]any) bool { o, _ := pile(sac, 5); return o == "base.cle_maison" })

	// S'éloigner ferme le coffre.
	c.send(protocol.ClientMessage{Type: protocol.TypeDeplacer, X: 30, Y: 15})
	c.next(protocol.TypeConteneurFerme)

	// Maison : le coffre verrouillé s'ouvre avec la clé.
	c.send(protocol.ClientMessage{Type: protocol.TypeDeplacer, X: 10, Y: 9})
	c.dialogue("Il fait bon")
	c.answer(0)
	c.next(protocol.TypeFinDialogue)
	c.send(protocol.ClientMessage{Type: protocol.TypeDeplacer, X: 3, Y: 3})
	cm := c.actionsWith(gameplay.ActionOpen, "coffre_maison")
	c.send(protocol.ClientMessage{Type: protocol.TypeAction, Action: gameplay.ActionOpen, Cible: cm})
	ct = c.next(protocol.TypeConteneur)
	if o, _ := pile(ct["cases"].([]any), 1); o != "base.hache" {
		t.Fatalf("coffre de la maison : %v", ct)
	}
	c.item("prendre", 1)
	c.inv(func(sac []any, _ map[string]any) bool { o, _ := pile(sac, 0); return o == "base.hache" })
	c.item("equiper", 0)
	c.inv(func(sac []any, eq map[string]any) bool {
		o, _ := pile(sac, 0)
		hand, _ := eq["main_droite"].(map[string]any)
		return o == "" && hand != nil && hand["objet"] == "base.hache"
	})
	c.send(protocol.ClientMessage{Type: protocol.TypeObjet, Operation: "desequiper", Emplacement: "main_droite"})
	c.inv(func(sac []any, eq map[string]any) bool {
		o, _ := pile(sac, 0)
		return o == "base.hache" && len(eq) == 0
	})
	// Jeter la hache.
	c.item("jeter", 0)
	c.inv(func(sac []any, _ map[string]any) bool { o, _ := pile(sac, 0); return o == "" })

	// Le contenu des coffres et le sac font partie du monde (sauvegardés).
	h.mu.Lock()
	defer h.mu.Unlock()
	chests := 0
	ecs.Each(h.world, func(_ ecs.EntityID, _ *core.Conteneur) { chests++ })
	bag := ecs.Get[core.Inventaire](h.world, ecs.EntityID(me))
	if chests != 2 || bag == nil || bag.Cases[5].Objet != "base.cle_maison" {
		t.Fatalf("coffres %d, sac %+v", chests, bag)
	}
}

func TestLockedChestWithoutKey(t *testing.T) {
	h := newHarness(t)
	c, _ := h.play("Galaad", "graal123", "Galaad")
	c.send(protocol.ClientMessage{Type: protocol.TypeDeplacer, X: 10, Y: 9})
	c.dialogue("Il fait bon")
	c.answer(0)
	c.next(protocol.TypeFinDialogue)
	c.send(protocol.ClientMessage{Type: protocol.TypeDeplacer, X: 3, Y: 3})
	cm := c.actionsWith(gameplay.ActionOpen, "coffre_maison")
	c.send(protocol.ClientMessage{Type: protocol.TypeAction, Action: gameplay.ActionOpen, Cible: cm})
	c.dialogue("verrouillé")
}
