package netserver_test

import (
	"context"
	"encoding/json"
	"fmt"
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
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/admin"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/bus"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/clock"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/config"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/core"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/economy"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/ecs"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/events"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/gameplay"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/modules"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/netserver"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/persistence/sqlitestore"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/protocol"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/publicapi"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/sim"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/tilemap"
)

// harness : serveur HTTP de test + boucle de simulation pilotée à la main
// (une goroutine fait tourner les ticks).
type harness struct {
	game  *gameplay.Engine
	store *sqlitestore.Store
	admin *httptest.Server // administration (port privé)
	t     *testing.T
	srv   *httptest.Server
	net   *netserver.Server
	loop  *sim.Loop
	world *ecs.World
	mu    sync.Mutex // protège le monde entre la goroutine des ticks et le test
	stop  chan struct{}
	done  chan struct{}
	atlas *tilemap.Atlas
}

func (h *harness) atlasMap(name string) (*tilemap.Map, bool) { return h.atlas.Get(name) }

func newHarness(t *testing.T, modulesActifs ...string) *harness {
	t.Helper()
	return newHarnessIn(t, "../../monde", modulesActifs...)
}

// newHarnessIn : monde (cartes, tilesets, événements) pris dans dir.
func newHarnessIn(t *testing.T, dir string, modulesActifs ...string) *harness {
	t.Helper()
	if len(modulesActifs) == 0 {
		modulesActifs = []string{"base"}
	}
	log := slog.New(slog.NewTextHandler(testLogOut, nil))
	atlas, _, err := tilemap.LoadDir(filepath.Join(dir, "cartes"))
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
	if err := mods.Load(modulesActifs, nil); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(mods.Close)
	lib, err := events.LoadDir(filepath.Join(dir, "evenements"), atlas, mods)
	if err != nil {
		t.Fatal(err)
	}
	game := gameplay.New(atlas, lib, log)
	game.SetBus(eventBus)
	game.SetModules(mods)
	ledger := economy.NewLedger(1)
	game.SetEconomy(ledger, 200)
	mods.SetLedger(ledger)
	game.SetCharacters(gameplay.DefaultBaseStats, 4)
	game.SetCombat(gameplay.CombatRules{Cooldown: 0.3, BaseDmg: 2, LossPct: 10, Respawn: events.Destination{Carte: "village", Point: "depart"}})
	apiCfg := config.Default().API
	apiCfg.RafraichirS = 1
	pub := publicapi.New(publicapi.Options{Config: apiCfg, Version: "test", Started: time.Now()})
	ns, err := netserver.New(netserver.Config{
		Game:     game,
		StartMap: "village", StartPoint: "depart", ResourcesDir: dir,
		Client:    fstest.MapFS{"index.html": {Data: []byte("<html>client</html>")}},
		SendEvery: 1, PlayerSpeed: 4, MaxCharacters: 2, Public: pub.Handler(),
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
	game.SetNotary(false)
	game.InitProperties(w, 1)
	game.InitServices(w)
	game.InitNPCs(w)
	game.SetCreatorHistory(filepath.Join(t.TempDir(), "historique"))
	game.SetEventsDir(filepath.Join(dir, "evenements"))
	game.SetWeather(gameplay.WeatherRules{DaysPerSeason: 7, MinHours: 2, MaxHours: 8}) // toujours clair : tests reproductibles
	l := sim.New(c, w, nil, sim.Options{Log: log})
	game.SetKicker(ns.Kick)
	adm := admin.New(admin.Options{Accounts: acc, Store: store, Game: game, Net: ns, Modules: mods,
		Config: config.Default(), Reload: func() {}, Started: time.Now(), Version: "test", Log: log})
	l.AddSystem(adm.System())
	l.AddSystem(ns.InputSystem())
	l.AddSystem(game.FarmSystem())
	l.AddSystem(game.EffectsSystem())
	l.AddSystem(game.MonsterSystem())
	l.AddSystem(game.NPCSystem())
	l.AddSystem(game.WorldSystem())
	l.AddSystem(game.SkySystem())
	l.AddSystem(core.MovementSystem(atlas))
	l.AddSystem(game.System())
	l.AddSystem(ns.OutputSystem())
	l.AddSystem(pub.System())

	mods.SetNotifier(ns)
	h := &harness{game: game, t: t, net: ns, loop: l, world: w, stop: make(chan struct{}), done: make(chan struct{}), store: store, atlas: atlas}
	h.srv = httptest.NewServer(ns.Handler())
	h.admin = httptest.NewServer(adm.Handler())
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
		h.admin.Close()
	})
	return h
}

type client struct {
	t      *testing.T
	conn   *websocket.Conn
	latest map[string]map[string]any // dernier message reçu de chaque type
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
	c := &client{t: h.t, conn: conn, latest: map[string]map[string]any{}}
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
		c.latest[m["type"].(string)] = m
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
	m, seen := c.latest[protocol.TypeActions]
	for time.Now().Before(deadline) {
		if !seen {
			m = c.next(protocol.TypeActions)
		}
		seen = false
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
	m, seen := c.latest[protocol.TypeInventaire]
	for time.Now().Before(deadline) {
		if !seen {
			m = c.next(protocol.TypeInventaire)
		}
		seen = false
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
	if cat := c.next(protocol.TypeObjets); len(cat["liste"].([]any)) != 18 {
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

// give met des objets dans le sac d'un personnage (préparation des tests).
func (h *harness) give(id float64, item string, n int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	bag := ecs.Get[core.Inventaire](h.world, ecs.EntityID(id))
	for i := range bag.Cases {
		if bag.Cases[i].Vide() {
			bag.Cases[i] = core.Pile{Objet: item, Quantite: n}
			return
		}
	}
}

// slotOf renvoie la case du sac qui contient l'objet.
func slotOf(sac []any, item string) int {
	for i := range sac {
		if o, _ := pile(sac, i); o == item {
			return i
		}
	}
	return -1
}

// confirmYes : répond « Oui » à une confirmation et renvoie le message qui suit.
func (c *client) confirmYes(question string) string {
	c.t.Helper()
	c.dialogue(question)
	c.answer(0)
	d := c.next(protocol.TypeDialogue)
	c.answer(0)
	c.next(protocol.TypeFinDialogue)
	return d["texte"].(string)
}

func TestPropertiesAndPlacement(t *testing.T) {
	h := newHarness(t)
	c, me := h.play("Arthur", "excalibur", "Arthur")
	c.inv(func(sac []any, _ map[string]any) bool { return true })

	// Champ de l'est (terrain agricole, 150 pièces) : on l'achète.
	c.send(protocol.ClientMessage{Type: protocol.TypeDeplacer, X: 27, Y: 18})
	c.waitEtat(func(ents []any) bool { e := find(ents, me); return e["x"] == 27.5 && e["y"] == 18.5 })
	buy := c.actionsWith(gameplay.ActionBuy, "Champ de l'est")
	c.send(protocol.ClientMessage{Type: protocol.TypeAction, Action: gameplay.ActionBuy, Cible: buy})
	if msg := c.confirmYes("150 pièces"); !strings.Contains(msg, "propriétaire") {
		t.Fatalf("achat : %s", msg)
	}
	h.mu.Lock()
	if b := economy.Balance(h.world, ecs.EntityID(me)); b != 50 {
		h.mu.Unlock()
		t.Fatalf("solde après l'achat : %d", b)
	}
	h.mu.Unlock()

	// Poser des graines (agricole) : oui ; une chaise (meuble) : non ; hors du terrain : non.
	h.give(me, "base.graines", 3)
	h.give(me, "base.chaise", 1)
	var sac []any
	c.inv(func(s []any, _ map[string]any) bool { sac = s; return slotOf(s, "base.chaise") >= 0 })
	c.send(protocol.ClientMessage{Type: protocol.TypeObjet, Operation: "poser", Case: slotOf(sac, "base.chaise"), X: 28, Y: 18})
	if e := c.next(protocol.TypeErreur); !strings.Contains(e["message"].(string), "terrain agricole") {
		t.Fatalf("%v", e)
	}
	c.send(protocol.ClientMessage{Type: protocol.TypeObjet, Operation: "poser", Case: slotOf(sac, "base.graines"), X: 26, Y: 18})
	if e := c.next(protocol.TypeErreur); !strings.Contains(e["message"].(string), "que sur une propriété") {
		t.Fatalf("%v", e)
	}
	c.send(protocol.ClientMessage{Type: protocol.TypeObjet, Operation: "poser", Case: slotOf(sac, "base.graines"), X: 28, Y: 18})
	var placed float64
	c.waitEtat(func(ents []any) bool {
		for _, e := range ents {
			if em := e.(map[string]any); em["sprite"] == "objet:base.graines" && em["x"] == 28.5 {
				placed = em["id"].(float64)
				return true
			}
		}
		return false
	})
	// Un autre joueur ne peut ni poser ni ramasser sur le champ d'Arthur.
	g, gid := h.play("Gauvain", "graal456", "Gauvain")
	h.give(gid, "base.graines", 1)
	g.send(protocol.ClientMessage{Type: protocol.TypeDeplacer, X: 29, Y: 19})
	g.waitEtat(func(ents []any) bool { e := find(ents, gid); return e != nil && e["x"] == 29.5 && e["y"] == 19.5 })
	g.send(protocol.ClientMessage{Type: protocol.TypeObjet, Operation: "poser", Case: 0, X: 30, Y: 19})
	if e := g.next(protocol.TypeErreur); !strings.Contains(e["message"].(string), "ni votre propriété") {
		t.Fatalf("%v", e)
	}
	g.send(protocol.ClientMessage{Type: protocol.TypeAction, Action: gameplay.ActionPickUp, Cible: fmt.Sprintf("entite:%d", int(placed))})
	if e := g.next(protocol.TypeErreur); !strings.Contains(e["message"].(string), "impossible") {
		t.Fatalf("%v", e)
	}
	// Arthur ramasse ses graines.
	pick := c.actionsWith(gameplay.ActionPickUp, "Graines")
	c.send(protocol.ClientMessage{Type: protocol.TypeAction, Action: gameplay.ActionPickUp, Cible: pick})
	c.inv(func(s []any, _ map[string]any) bool {
		i := slotOf(s, "base.graines")
		_, q := pile(s, max(i, 0))
		return q == 3
	})

	// Louer la parcelle du nord (constructible, 10 pièces par jour), y monter une cabane, la rendre.
	h.give(me, "base.cabane", 1)
	c.send(protocol.ClientMessage{Type: protocol.TypeDeplacer, X: 19, Y: 6})
	c.waitEtat(func(ents []any) bool { e := find(ents, me); return e["x"] == 19.5 && e["y"] == 6.5 })
	rent := c.actionsWith(gameplay.ActionRent, "Parcelle du nord")
	c.send(protocol.ClientMessage{Type: protocol.TypeAction, Action: gameplay.ActionRent, Cible: rent})
	if msg := c.confirmYes("10 pièces par jour"); !strings.Contains(msg, "vous louez") {
		t.Fatalf("location : %s", msg)
	}
	c.inv(func(s []any, _ map[string]any) bool { sac = s; return slotOf(s, "base.cabane") >= 0 })
	c.send(protocol.ClientMessage{Type: protocol.TypeObjet, Operation: "poser", Case: slotOf(sac, "base.cabane"), X: 18, Y: 5})
	c.inv(func(s []any, _ map[string]any) bool { return slotOf(s, "base.cabane") < 0 })
	leave := c.actionsWith(gameplay.ActionLeave, "Parcelle du nord")
	c.send(protocol.ClientMessage{Type: protocol.TypeAction, Action: gameplay.ActionLeave, Cible: leave})
	if msg := c.confirmYes("Rendre"); !strings.Contains(msg, "1 objet(s) sont revenus") {
		t.Fatalf("rendre : %s", msg)
	}
	c.inv(func(s []any, _ map[string]any) bool { return slotOf(s, "base.cabane") >= 0 })

	// Bilan : 200 − 150 (achat) − 10 (loyer) = 40 ; tout est au journal.
	h.mu.Lock()
	defer h.mu.Unlock()
	if b := economy.Balance(h.world, ecs.EntityID(me)); b != 40 {
		t.Fatalf("solde final %d", b)
	}
	ecs.Each2(h.world, func(_ ecs.EntityID, p *core.Propriete, ti *core.Titre) {
		switch p.Nom {
		case "Champ de l'est":
			if ti.Proprietaire != ecs.EntityID(me) || ti.Prix != 0 {
				t.Errorf("champ : %+v", ti)
			}
		case "Parcelle du nord":
			if ti.Locataire != 0 {
				t.Errorf("parcelle encore louée : %+v", ti)
			}
		}
	})
}

// pick lit les dialogues (en passant les simples messages) jusqu'à un choix
// dont une option contient text, et la choisit. Renvoie le dialogue.
func (c *client) pick(text string) map[string]any {
	c.t.Helper()
	for range 20 {
		d := c.next(protocol.TypeDialogue)
		choices := d["choix"].([]any)
		if len(choices) == 0 {
			c.answer(0)
			continue
		}
		for i, ch := range choices {
			if strings.Contains(ch.(string), text) {
				c.answer(i)
				return d
			}
		}
		c.t.Fatalf("option %q absente de %v", text, choices)
	}
	c.t.Fatalf("option %q jamais proposée", text)
	return nil
}

// talkTo parle à l'entité dont le nom contient name (à portée).
func (c *client) talkTo(name string) {
	c.t.Helper()
	target := c.actionsWith(gameplay.ActionTalk, name)
	c.send(protocol.ClientMessage{Type: protocol.TypeAction, Action: gameplay.ActionTalk, Cible: target})
}

// finish lit les messages jusqu'à la fin du dialogue ; renvoie leurs textes.
func (c *client) finish() string {
	c.t.Helper()
	var texts []string
	for {
		_, b, err := c.conn.Read(context.Background())
		if err != nil {
			c.t.Fatal(err)
		}
		var m map[string]any
		json.Unmarshal(b, &m)
		c.latest[m["type"].(string)] = m
		switch m["type"] {
		case protocol.TypeDialogue:
			texts = append(texts, m["texte"].(string))
			c.answer(0)
		case protocol.TypeFinDialogue:
			return strings.Join(texts, " | ")
		}
	}
}

func TestNotaryDeedsAndPlayerLease(t *testing.T) {
	h := newHarness(t)
	h.mu.Lock()
	h.game.SetNotary(true)
	h.mu.Unlock()
	a, arthur := h.play("Arthur", "excalibur", "Arthur")
	g, gauvain := h.play("Gauvain", "graal456", "Gauvain")

	// Arthur achète le champ chez le notaire (16 ; 13).
	a.send(protocol.ClientMessage{Type: protocol.TypeDeplacer, X: 17, Y: 13})
	a.waitEtat(func(ents []any) bool { e := find(ents, arthur); return e["x"] == 17.5 && e["y"] == 13.5 })
	// Sur place, plus de bouton « Acheter » direct : il faut passer par le notaire.
	a.talkTo("Gaspard")
	a.pick("Acheter un bien")
	a.pick("Champ de l'est")
	a.pick("Oui, signer")
	if msg := a.finish(); !strings.Contains(msg, "propriétaire de « Champ de l'est » (acte n°") {
		t.Fatalf("achat : %s", msg)
	}
	a.inv(func(sac []any, _ map[string]any) bool { return slotOf(sac, "core.acte_propriete") >= 0 })

	// Il le met en location à 7 pièces par jour.
	a.talkTo("Gaspard")
	a.pick("Mettre un de mes biens en location")
	a.pick("Champ de l'est")
	if d := a.next(protocol.TypeDialogue); d["saisie"] == nil {
		t.Fatalf("saisie attendue : %v", d)
	}
	a.answer(7)
	if msg := a.finish(); !strings.Contains(msg, "7 pièces par jour") {
		t.Fatalf("offre : %s", msg)
	}

	// Gauvain le loue chez le notaire.
	g.send(protocol.ClientMessage{Type: protocol.TypeDeplacer, X: 15, Y: 13})
	g.waitEtat(func(ents []any) bool { e := find(ents, gauvain); return e["x"] == 15.5 && e["y"] == 13.5 })
	g.talkTo("Gaspard")
	g.pick("Louer un bien")
	g.pick("chez Arthur")
	g.pick("Oui, signer le bail")
	if msg := g.finish(); !strings.Contains(msg, "vous louez « Champ de l'est » à Arthur") {
		t.Fatalf("location : %s", msg)
	}
	var sac []any
	g.inv(func(s []any, _ map[string]any) bool { sac = s; return slotOf(s, "core.bail") >= 0 })
	a.inv(func(s []any, _ map[string]any) bool { return slotOf(s, "core.bail") >= 0 }) // exemplaire du bailleur

	// Gauvain lit son bail : le registre fait foi.
	g.item("utiliser", slotOf(sac, "core.bail"))
	if txt := g.finish(); !strings.Contains(txt, "BAIL n°") || !strings.Contains(txt, "Bailleur : Arthur") ||
		!strings.Contains(txt, "Locataire : Gauvain") || !strings.Contains(txt, "en vigueur") {
		t.Fatalf("bail : %s", txt)
	}
	h.mu.Lock()
	if economy.Balance(h.world, ecs.EntityID(arthur)) != 200-150+7 || economy.Balance(h.world, ecs.EntityID(gauvain)) != 193 {
		t.Errorf("soldes : Arthur %d, Gauvain %d", economy.Balance(h.world, ecs.EntityID(arthur)), economy.Balance(h.world, ecs.EntityID(gauvain)))
	}
	h.mu.Unlock()

	// Arthur résilie le bail chez le notaire.
	a.talkTo("Gaspard")
	a.pick("Mes actes et contrats")
	a.pick("Bail n°")
	a.pick("Résilier")
	a.pick("Oui, résilier")
	if msg := a.finish(); !strings.Contains(msg, "est résilié") {
		t.Fatalf("résiliation : %s", msg)
	}
	g.item("utiliser", slotOf(sac, "core.bail"))
	if txt := g.finish(); !strings.Contains(txt, "résilié") || !strings.Contains(txt, "résilié par Arthur") {
		t.Fatalf("bail après résiliation : %s", txt)
	}

	// Registre : un acte de propriété en vigueur, un bail résilié.
	h.mu.Lock()
	defer h.mu.Unlock()
	deeds, leases := 0, 0
	ecs.Each(h.world, func(_ ecs.EntityID, d *core.Document) {
		if d.Type == core.DocDeed && d.Statut == core.DocInForce && d.ProprietaireNom == "Arthur" {
			deeds++
		}
		if d.Type == core.DocLease && d.Statut == core.DocCancelled {
			leases++
		}
	})
	if deeds != 1 || leases != 1 {
		t.Fatalf("registre : %d actes, %d baux résiliés", deeds, leases)
	}
}
