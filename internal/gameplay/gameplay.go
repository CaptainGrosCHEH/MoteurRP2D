// Package gameplay relie les joueurs au monde : actions possibles autour
// du personnage (examiner, ouvrir, parler, franchir), déclencheurs des
// événements (action, contact, arrivée sur la carte) et exécution des
// événements avec leurs dialogues.
//
// Toutes les actions passent par Act, qui vérifie que l'action fait bien
// partie de celles que le serveur propose au joueur à cet instant : le
// client ne peut rien imposer.
//
// Le moteur n'est utilisé que depuis la boucle de simulation.
package gameplay

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/bus"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/core"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/economy"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/ecs"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/events"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/items"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/modules"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/protocol"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/sim"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/tilemap"
)

// Identifiants des actions du cœur.
const (
	ActionExamine = "examiner" // objet « evenement » à déclencheur « action »
	ActionOpen    = "ouvrir"   // coffre
	ActionTalk    = "parler"   // entité avec core.Dialogue
	ActionPass    = "franchir" // porte
)

// Portée des interactions.
const (
	objectRange = 1   // en cases (y compris en diagonale)
	entityRange = 1.6 // en cases, distance réelle
)

// Player reçoit les messages destinés à un joueur (sans jamais bloquer).
type Player interface {
	Send(v any)
}

// Engine est le moteur de jeu.
type Engine struct {
	creatorHistory string // dossier d'archives des cartes modifiées en jeu
	eventsDir      string // dossier des événements (écrits en jeu)
	progression    Progression
	groundMinutes  int // minutes de jeu avant qu'un objet au sol disparaisse
	bank           BankRules
	weather        WeatherRules
	obstacleWait   float64              // secondes avant de recalculer les collisions dynamiques
	tileBackups    map[string]time.Time // dernière archive de carte pendant la peinture
	npcScan        float64              // secondes avant de rechercher les PNJ à faire apparaître
	npcWarned      map[string]bool      // avertissements déjà journalisés
	atlas          *tilemap.Atlas
	lib            *events.Library
	log            *slog.Logger
	bus            *bus.Bus
	mods           *modules.Manager
	players        map[ecs.EntityID]*player

	bagSize, chestSize int
	noItems            *items.Catalog // catalogue vide quand aucun module n'est relié

	ledger     *economy.Ledger
	startMoney int
	placement  map[string][]string
	viaNotary  bool
	now        int64 // temps de jeu (ms) du tick en cours
	baseStats  map[string]float64
	walkSpeed  float64
	combat     CombatRules
	respawns   map[zoneKey][]int64 // réapparitions de monstres prévues (temps de jeu)
	trades     []*trade            // échanges en cours entre joueurs
	society    SocietyRules
	groups     []*group
	kicker     func(ctx *sim.Context, id ecs.EntityID, reason string) bool
	chatLog    []ChatLine
}

type player struct {
	out            Player
	lastMap        string
	lastCell       tilemap.Cell
	arrivalPending bool
	run            *events.Run
	runNPC         ecs.EntityID
	shown          bool   // un dialogue est affiché chez le client
	lastActions    string // dernière liste envoyée (JSON)

	container     ecs.EntityID // coffre ouvert, ou 0
	lastInventory string
	lastContainer string
	lastCatalog   any // catalogue déjà envoyé
	lastRecipes   string
	lastCharacter string
	lastResources string
	attackWait    float64            // secondes avant de pouvoir frapper de nouveau
	target        ecs.EntityID       // cible choisie (monstre ou personnage)
	inPvP         bool               // dans une zone de combat entre joueurs
	spellWait     map[string]float64 // secondes avant de relancer chaque sort
	lastTrade     string
	chatTokens    float64
	invites       map[string]*invite // invitations reçues, par genre (groupe, guilde)
	role          string             // rôle du compte : joueur, moderateur, admin
	lastGroup     string
	lastGuild     string
	lastOnline    string
	creator       bool         // mode créateur ouvert
	creatorMap    string       // carte dont les objets ont été envoyés
	shop          ecs.EntityID // étal ouvert, ou 0
	lastShop      string
}

// New crée le moteur.
func New(atlas *tilemap.Atlas, lib *events.Library, log *slog.Logger) *Engine {
	return &Engine{atlas: atlas, lib: lib, log: log, players: map[ecs.EntityID]*player{}, respawns: map[zoneKey][]int64{},
		bagSize: DefaultBagSize, chestSize: DefaultChestSize, placement: DefaultPlacementRules, viaNotary: true,
		combat:  CombatRules{Cooldown: 1, BaseDmg: 3, LossPct: 10},
		society: SocietyRules{LocalRange: 12, World: true, GroupMax: 6, GuildCost: 100, LootShare: "hasard", ShareRange: 20}, progression: DefaultProgression, groundMinutes: 120, bank: BankRules{Size: 48, GuildSize: 60, GuildTake: "officier"},
		weather: WeatherRules{DaysPerSeason: 7, MinHours: 2, MaxHours: 8, Active: true}}
}

// SetBus relie le moteur au bus d'événements (joueur_entre, joueur_sort,
// action).
func (e *Engine) SetBus(b *bus.Bus) { e.bus = b }

// SetModules donne accès aux commandes et conditions Lua des modules.
func (e *Engine) SetModules(m *modules.Manager) { e.mods = m }

// SetLibrary remplace les événements (rechargement à chaud). Un événement
// en cours continue avec l'ancienne version.
func (e *Engine) SetLibrary(lib *events.Library) { e.lib = lib }

func (e *Engine) publish(ctx *sim.Context, name string, data bus.Data) {
	if e.bus != nil {
		e.bus.Publish(ctx, name, data)
	}
}

// Join : le personnage entre dans le monde (connexion). Les événements
// automatiques de sa carte se déclenchent.
func (e *Engine) Join(ctx *sim.Context, id ecs.EntityID, out Player) {
	p := &player{out: out, arrivalPending: true, chatTokens: chatBurst, invites: map[string]*invite{}}
	e.ensureInventory(ctx.World, id)
	e.ensureMoney(ctx, id)
	e.ensureCharacter(ctx.World, id)
	if pos := ecs.Get[core.Position](ctx.World, id); pos != nil {
		p.lastMap, p.lastCell = pos.Carte, pos.Cell()
	}
	e.players[id] = p
	compte := ""
	if j := ecs.Get[core.Joueur](ctx.World, id); j != nil {
		compte = j.Compte
	}
	e.publish(ctx, bus.PlayerEnter, bus.Data{"entite": uint64(id), "nom": core.NameOf(ctx.World, id), "compte": compte})
}

// Leave : le personnage quitte le monde. Un événement en cours est
// abandonné.
func (e *Engine) Leave(ctx *sim.Context, id ecs.EntityID) {
	if _, ok := e.players[id]; !ok {
		return
	}
	e.leaveGroup(id, core.NameOf(ctx.World, id)+" s'est déconnecté et quitte le groupe.")
	delete(e.players, id)
	e.publish(ctx, bus.PlayerLeave, bus.Data{"entite": uint64(id), "nom": core.NameOf(ctx.World, id)})
}

// Busy indique si le personnage est pris par un événement (il ne peut
// alors pas se déplacer).
func (e *Engine) Busy(id ecs.EntityID) bool {
	p := e.players[id]
	return p != nil && p.run != nil
}

// --- Actions disponibles ---

// Available renvoie les actions possibles pour le personnage, dans un ordre
// stable (objets de la carte par numéro, puis entités par identifiant).
func (e *Engine) Available(w *ecs.World, id ecs.EntityID) []protocol.Action {
	pos := ecs.Get[core.Position](w, id)
	if pos == nil {
		return []protocol.Action{}
	}
	list := append([]protocol.Action{}, e.monsterActions(w, id, pos)...)
	m, ok := e.atlas.Get(pos.Carte)
	if !ok {
		return list
	}
	here := pos.Cell()
	for _, o := range m.Objects {
		if !near(o, here) {
			continue
		}
		target := fmt.Sprintf("objet:%s:%d", m.Name, o.ID)
		label := o.Name
		switch o.Class {
		case tilemap.ClassEvent:
			if o.Str("declencheur") != "action" {
				continue
			}
			if label == "" {
				label = "les lieux"
			}
			list = append(list, protocol.Action{ID: ActionExamine, Libelle: "Examiner « " + label + " »", Cible: target})
		case tilemap.ClassChest:
			list = append(list, protocol.Action{ID: ActionOpen, Libelle: "Ouvrir « " + label + " »", Cible: target})
		case tilemap.ClassBank:
			list = append(list, e.bankActions(w, id, m, o)...)
		case tilemap.ClassDoor:
			if label == "" {
				label = "la porte"
			}
			list = append(list, protocol.Action{ID: ActionPass, Libelle: "Franchir « " + label + " »", Cible: target})
		case tilemap.ClassResource:
			label := resourceLabel(o)
			if e.exhausted(w, m, o) {
				label += " (épuisé)"
			}
			list = append(list, protocol.Action{ID: ActionHarvest, Libelle: label, Cible: target})
		case tilemap.ClassStation:
			list = append(list, protocol.Action{ID: ActionWork, Libelle: "Travailler à « " + label + " »", Cible: target, Poste: o.Str("tag")})
		}
	}
	list = append(list, e.groundActions(w, pos)...)
	list = append(list, e.tradeActions(w, id, pos)...)
	list = append(list, e.groupActions(w, id, pos)...)
	ecs.Each2(w, func(other ecs.EntityID, d *core.Dialogue, op *core.Position) {
		if other == id || op.Carte != pos.Carte || math.Hypot(op.X-pos.X, op.Y-pos.Y) > entityRange {
			return
		}
		list = append(list, protocol.Action{ID: ActionTalk, Libelle: "Parler à " + core.NameOf(w, other),
			Cible: "entite:" + strconv.FormatUint(uint64(other), 10)})
	})
	list = append(list, e.offerActions(w, id, pos)...)
	list = append(list, e.shopActions(w, id, pos)...)
	list = append(list, e.placedStations(w, id, pos)...)
	list = append(list, e.farmActions(w, id, pos)...)
	return append(list, e.propertyActions(w, id, pos)...)
}

// near : une des cases de l'objet est à portée de la case du personnage.
func near(o *tilemap.Object, c tilemap.Cell) bool {
	for _, oc := range o.Cells {
		if max(abs(oc.X-c.X), abs(oc.Y-c.Y)) <= objectRange {
			return true
		}
	}
	return false
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// --- Exécution d'une action demandée par le joueur ---

// Act exécute une action demandée par le joueur, si elle fait partie des
// actions disponibles.
func (e *Engine) Act(ctx *sim.Context, id ecs.EntityID, action, target string) {
	p := e.players[id]
	if p == nil || p.run != nil {
		return
	}
	e.now = ctx.Clock.GameTimeMs()
	allowed := false
	for _, a := range e.Available(ctx.World, id) {
		if a.ID == action && a.Cible == target {
			allowed = true
			break
		}
	}
	if !allowed {
		p.out.Send(protocol.Erreur{Type: protocol.TypeErreur, Message: "action impossible ici"})
		return
	}
	if action == ActionInviteGroup {
		e.GroupOp(ctx, id, protocol.ClientMessage{Type: protocol.TypeGroupe, Operation: "inviter", Cible: target})
		return
	}
	if action == ActionTrade || action == ActionShop {
		if action == ActionTrade {
			e.TradeOp(ctx, id, protocol.ClientMessage{Type: protocol.TypeEchange, Operation: "proposer", Cible: target})
		} else {
			p.shop, p.lastShop = parseEntity(target, "entite:"), ""
		}
		e.publish(ctx, bus.ActionDone, bus.Data{"entite": uint64(id), "action": action, "cible": target})
		return
	}
	if action == ActionBank || action == ActionGuildVault {
		e.openVault(ctx, id, action == ActionGuildVault)
		e.publish(ctx, bus.ActionDone, bus.Data{"entite": uint64(id), "action": action, "cible": target})
		return
	}
	if gid := parseEntity(target, "entite:"); action == ActionPickUp && ecs.Has[core.AuSol](ctx.World, gid) {
		e.pickUpGround(ctx, id, gid)
		e.publish(ctx, bus.ActionDone, bus.Data{"entite": uint64(id), "action": action, "cible": target})
		return
	}
	if action == ActionOffer {
		e.offer(ctx, id, target)
		e.publish(ctx, bus.ActionDone, bus.Data{"entite": uint64(id), "action": action, "cible": target})
		return
	}
	if action == ActionAttack {
		e.attack(ctx, id, parseEntity(target, "entite:"))
		e.publish(ctx, bus.ActionDone, bus.Data{"entite": uint64(id), "action": action, "cible": target})
		return
	}
	if e.farmAct(ctx, id, action, target) || e.propertyAct(ctx, id, action, target) {
		e.publish(ctx, bus.ActionDone, bus.Data{"entite": uint64(id), "action": action, "cible": target})
		return
	}
	switch action {
	case ActionTalk:
		n, _ := strconv.ParseUint(strings.TrimPrefix(target, "entite:"), 10, 64)
		other := ecs.EntityID(n)
		d := ecs.Get[core.Dialogue](ctx.World, other)
		if d.Evenement == sleepDialogue {
			e.notify(id, core.NameOf(ctx.World, other)+" dort profondément. Zzz…")
		} else if d.Evenement == notaryDialogue {
			e.start(ctx, id, e.notaryMenu(ctx, id, other), other)
		} else if ev, ok := e.lib.Get(d.Evenement); ok {
			e.start(ctx, id, ev, other)
		} else {
			e.log.Warn("dialogue introuvable", "événement", d.Evenement, "pnj", other)
		}
	default:
		m, o := e.object(ctx.World, id, target)
		if o == nil {
			return
		}
		switch action {
		case ActionExamine:
			e.trigger(ctx, id, m, o)
		case ActionOpen:
			e.openChest(ctx, id, m, o)
		case ActionPass:
			e.passDoor(ctx, id, o)
		case ActionHarvest:
			e.harvest(ctx, id, m, o)
		}
	}
	e.publish(ctx, bus.ActionDone, bus.Data{"entite": uint64(id), "action": action, "cible": target})
}

// object retrouve l'objet visé (« objet:carte:numéro »).
func (e *Engine) object(w *ecs.World, id ecs.EntityID, target string) (*tilemap.Map, *tilemap.Object) {
	parts := strings.Split(target, ":")
	if len(parts) != 3 {
		return nil, nil
	}
	m, ok := e.atlas.Get(parts[1])
	if !ok {
		return nil, nil
	}
	n, _ := strconv.Atoi(parts[2])
	for _, o := range m.Objects {
		if o.ID == n {
			return m, o
		}
	}
	return nil, nil
}

// passDoor fait franchir une porte.
func (e *Engine) passDoor(ctx *sim.Context, id ecs.EntityID, door *tilemap.Object) {
	if n := door.Int("niveau_min"); n > 0 && Level(ctx.World, id) < n {
		e.notify(id, fmt.Sprintf("Un frisson vous arrête : il faut être niveau %d pour entrer (vous êtes niveau %d).", n, Level(ctx.World, id)))
		return
	}
	if why := e.needPermit(ctx.World, id, door.Str("permis")); why != "" {
		e.notify(id, "Un garde vous arrête. "+why)
		return
	}
	dest := events.Destination{Carte: door.Str("carte_cible"), Point: door.Str("point_cible")}
	if err := e.teleport(ctx.World, id, dest); err != nil {
		e.log.Error("porte", "objet", door.ID, "erreur", err)
	}
}

// teleport place le personnage sur un point d'une carte et l'arrête.
func (e *Engine) teleport(w *ecs.World, id ecs.EntityID, d events.Destination) error {
	m, ok := e.atlas.Get(d.Carte)
	if !ok {
		return fmt.Errorf("carte %q introuvable", d.Carte)
	}
	pt, ok := m.Point(d.Point)
	if !ok {
		return fmt.Errorf("point %q introuvable dans %s", d.Point, d.Carte)
	}
	pos := ecs.Get[core.Position](w, id)
	if pos == nil {
		return fmt.Errorf("entité %d sans position", id)
	}
	*pos = core.At(m.Name, pt.Cell())
	if t := ecs.Get[core.Trajet](w, id); t != nil {
		t.Chemin, t.Direction = nil, tilemap.Cell{}
	}
	if p := e.players[id]; p != nil {
		// La nouvelle case n'est pas un « contact » ; l'arrivée sur la
		// carte (événements automatiques) est traitée par le système.
		p.lastCell = pos.Cell()
	}
	return nil
}

// trigger lance l'événement d'un objet « evenement », en respectant
// « une_fois » (une seule fois par personnage).
func (e *Engine) trigger(ctx *sim.Context, id ecs.EntityID, m *tilemap.Map, o *tilemap.Object) {
	ev, ok := e.lib.Get(o.Str("script"))
	if !ok {
		return
	}
	if o.Bool("une_fois") {
		key := fmt.Sprintf("_fait:%s#%d", m.Name, o.ID)
		mem := core.MemoryOf(ctx.World, id)
		if mem.Switch(key) {
			return
		}
		mem.SetSwitch(key, true)
	}
	e.start(ctx, id, ev, 0)
}

// --- Exécution des événements ---

type env struct {
	e   *Engine
	ctx *sim.Context
	id  ecs.EntityID
	npc ecs.EntityID
}

func (v env) Memory(scope string) *core.Memoire {
	if scope == events.ScopeWorld {
		return core.WorldMemory(v.ctx.World)
	}
	return core.MemoryOf(v.ctx.World, v.id)
}

func (v env) Sky() (string, string) { return SkyNow(v.ctx.World) }

func (v env) NPCNeed(need string) (float64, bool) {
	n := NPCNeed(v.ctx.World, v.npc, need)
	return n, n >= 0
}

func (v env) HasPermit(permit string) bool {
	return core.HasPermit(v.ctx.World, v.id, permit, v.ctx.Clock.Day())
}
func (v env) Period() string { return v.ctx.Clock.Period().String() }

func (v env) Teleport(d events.Destination) error { return v.e.teleport(v.ctx.World, v.id, d) }

// Text remplace {joueur}, {pnj}, {heure}, {jour}, {var:nom} (variable du
// personnage) et {monde:nom} (variable du monde).
func (v env) Text(s string) string {
	if !strings.Contains(s, "{") {
		return s
	}
	h, mn := v.ctx.Clock.TimeOfDay()
	r := strings.NewReplacer(
		"{joueur}", core.NameOf(v.ctx.World, v.id),
		"{pnj}", npcName(v.ctx.World, v.npc),
		"{heure}", fmt.Sprintf("%02d:%02d", h, mn),
		"{jour}", strconv.FormatInt(v.ctx.Clock.Day(), 10),
	)
	s = r.Replace(s)
	for _, pre := range []struct {
		tag   string
		scope string
	}{{"{var:", events.ScopeCharacter}, {"{monde:", events.ScopeWorld}} {
		for {
			i := strings.Index(s, pre.tag)
			if i < 0 {
				break
			}
			j := strings.Index(s[i:], "}")
			if j < 0 {
				break
			}
			name := s[i+len(pre.tag) : i+j]
			s = s[:i] + strconv.Itoa(v.Memory(pre.scope).Var(name)) + s[i+j+1:]
		}
	}
	return s
}

func (v env) LuaCommand(name string, args map[string]any) (string, error) {
	if strings.HasPrefix(name, "core.") {
		return v.e.coreCommand(v.ctx, v.id, name, args)
	}
	if v.e.mods == nil || !v.e.mods.HasCommand(name) {
		v.e.log.Warn("commande Lua indisponible, sautée", "commande", name)
		return "", fmt.Errorf("commande Lua %q indisponible", name)
	}
	return v.e.mods.CallCommand(v.ctx, v.id, name, args)
}

func (v env) LuaCondition(name string, args map[string]any) (bool, error) {
	if v.e.mods == nil || !v.e.mods.HasCondition(name) {
		v.e.log.Warn("condition Lua indisponible, considérée fausse", "condition", name)
		return false, fmt.Errorf("condition Lua %q indisponible", name)
	}
	return v.e.mods.TestCondition(v.ctx, v.id, name, args)
}

func (v env) Money() int { return economy.Balance(v.ctx.World, v.id) }

func (v env) Pay(amount int, motif string) error {
	if v.e.ledger == nil {
		return errors.New("monnaie inactive")
	}
	return v.e.ledger.Burn(v.ctx, v.id, amount, motif)
}

func (v env) Receive(amount int, motif string) error {
	if v.e.ledger == nil {
		return errors.New("monnaie inactive")
	}
	return v.e.ledger.Mint(v.ctx, v.id, amount, motif)
}

func npcName(w *ecs.World, id ecs.EntityID) string {
	if id == 0 {
		return ""
	}
	return core.NameOf(w, id)
}

// start lance un événement pour le personnage (s'il n'est pas déjà pris).
func (e *Engine) start(ctx *sim.Context, id ecs.EntityID, ev *events.Event, npc ecs.EntityID) {
	p := e.players[id]
	if p == nil || p.run != nil {
		return
	}
	if t := ecs.Get[core.Trajet](ctx.World, id); t != nil {
		t.Chemin, t.Direction = nil, tilemap.Cell{}
	}
	run, out, err := events.Start(ev, env{e, ctx, id, npc})
	p.run, p.runNPC = run, npc
	e.show(p, out, err, ev.Name)
}

// Answer : le joueur répond au dialogue affiché (choice = numéro de
// l'option, ignoré pour un simple message).
func (e *Engine) Answer(ctx *sim.Context, id ecs.EntityID, choice int) {
	p := e.players[id]
	if p == nil || p.run == nil {
		return
	}
	out, err := p.run.Continue(env{e, ctx, id, p.runNPC}, choice)
	if err == events.ErrBadChoice {
		p.out.Send(protocol.Erreur{Type: protocol.TypeErreur, Message: "choix invalide"})
		return
	}
	e.show(p, out, err, p.run.Event)
}

func (e *Engine) show(p *player, out *events.Output, err error, name string) {
	if err != nil {
		e.log.Error("événement interrompu", "événement", name, "erreur", err)
	}
	if out == nil {
		p.run = nil
		if p.shown {
			p.shown = false
			p.out.Send(protocol.FinDialogue{Type: protocol.TypeFinDialogue})
		}
		return
	}
	p.shown = true
	choices := out.Choices
	if choices == nil {
		choices = []string{}
	}
	msg := protocol.Dialogue{Type: protocol.TypeDialogue, Nom: out.Speaker, Texte: out.Text, Choix: choices}
	if out.Input != nil {
		msg.Saisie = &protocol.Saisie{Min: out.Input.Min, Max: out.Input.Max}
	}
	p.out.Send(msg)
}

// --- Système : contacts, arrivées, actions disponibles ---

// System détecte les contacts (case où l'on vient d'entrer), les arrivées
// sur une carte et met à jour la liste des actions proposées à chaque
// joueur. À placer après le déplacement.
func (e *Engine) System() sim.System {
	return sim.SystemFunc{SystemName: "jeu.declencheurs", Fn: func(ctx *sim.Context) {
		w := ctx.World
		e.now = ctx.Clock.GameTimeMs()
		e.tradeTick(ctx)
		e.societyTick(ctx)
		for _, id := range sortedPlayers(e.players) {
			p := e.players[id]
			pos := ecs.Get[core.Position](w, id)
			if pos == nil {
				continue
			}
			m, ok := e.atlas.Get(pos.Carte)
			if !ok {
				continue
			}
			if pos.Carte != p.lastMap {
				p.lastMap, p.lastCell = pos.Carte, pos.Cell()
				p.arrivalPending = true
			}
			if p.arrivalPending && p.run == nil {
				p.arrivalPending = false
				for _, o := range m.ObjectsOf(tilemap.ClassEvent) {
					if o.Str("declencheur") == "automatique" && p.run == nil {
						e.trigger(ctx, id, m, o)
					}
				}
			}
			if c := pos.Cell(); c != p.lastCell {
				p.lastCell = c
				e.contact(ctx, id, m, c)
			}
			e.sendActions(w, id, p)
			e.sendInventory(w, id, p)
			e.sendRecipes(w, id, p)
			e.sendCharacter(w, id, p)
			e.sendResources(w, p, pos.Carte)
			e.creatorTick(w, id, p, pos.Carte)
			e.targetTick(w, id, p, pos.Carte)
			e.pvpTick(w, id, p)
			e.sendShop(w, id, p)
			e.sendGroup(w, id, p)
			e.sendGuild(w, id, p)
			e.sendOnline(w, p)
		}
	}}
}

// contact : le personnage vient d'entrer dans la case c.
func (e *Engine) contact(ctx *sim.Context, id ecs.EntityID, m *tilemap.Map, c tilemap.Cell) {
	if door, ok := m.DoorAt(c); ok {
		e.passDoor(ctx, id, door)
		return
	}
	if e.Busy(id) {
		return
	}
	for _, o := range m.ObjectsOf(tilemap.ClassEvent) {
		if o.Str("declencheur") != "contact" {
			continue
		}
		for _, oc := range o.Cells {
			if oc == c {
				e.trigger(ctx, id, m, o)
				return
			}
		}
	}
}

func (e *Engine) sendActions(w *ecs.World, id ecs.EntityID, p *player) {
	list := []protocol.Action{}
	if p.run == nil {
		list = e.Available(w, id)
	}
	b, _ := json.Marshal(list)
	if string(b) == p.lastActions {
		return
	}
	p.lastActions = string(b)
	p.out.Send(protocol.Actions{Type: protocol.TypeActions, Liste: list})
}

func sortedPlayers(m map[ecs.EntityID]*player) []ecs.EntityID {
	ids := make([]ecs.EntityID, 0, len(m))
	for id := range m {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids
}
