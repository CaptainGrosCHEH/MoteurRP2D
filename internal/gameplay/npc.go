package gameplay

import (
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"strings"
	"time"

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/bus"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/core"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/ecs"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/items"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/protocol"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/sim"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/tilemap"
)

// EventNPCActivity : un PNJ change d'activité {pnj, nom, activite, lieu}.
const EventNPCActivity = "pnj_activite"

// Dialogue d'un PNJ endormi.
const sleepDialogue = "@dort"

const barkRange = 3.0

func (e *Engine) npcDef(id string) *items.NPCDef {
	if e.mods == nil {
		return nil
	}
	return e.mods.NPC(id)
}

// npcLook : apparence d'un PNJ (sprite, variante).
func npcLook(d *items.NPCDef) core.Apparence {
	switch d.Apparence {
	case "villageois", "notaire":
		return core.Apparence{Sprite: d.Apparence, Variante: d.Variante}
	}
	return core.Apparence{Sprite: "pnj:" + d.Apparence}
}

// InitNPCs fait apparaître les PNJ nommés des objets « apparition_pnj »
// (pnj = « module.id ») qui n'existent pas encore. À rappeler après un
// rechargement des modules. Renvoie les avertissements (PNJ inconnu).
func (e *Engine) InitNPCs(w *ecs.World) []string {
	known := map[string]bool{}
	ecs.Each(w, func(_ ecs.EntityID, p *core.PNJ) { known[fmt.Sprintf("%s#%d", p.Carte, p.Objet)] = true })
	var warnings []string
	for _, name := range e.atlas.Names() {
		m, _ := e.atlas.Get(name)
		for _, o := range m.ObjectsOf(tilemap.ClassNPCSpawn) {
			ref := o.Str("pnj")
			if !strings.Contains(ref, ".") || known[fmt.Sprintf("%s#%d", m.Name, o.ID)] {
				continue
			}
			def := e.npcDef(ref)
			if def == nil {
				warnings = append(warnings, fmt.Sprintf("carte %s, apparition « %s » : PNJ %q inconnu (module absent ou désactivé)", m.Name, o.Name, ref))
				continue
			}
			id := w.NewEntity()
			ecs.Add(w, id, core.At(m.Name, o.Cell()))
			ecs.Add(w, id, core.Nom{Valeur: def.Nom})
			ecs.Add(w, id, npcLook(def))
			ecs.Add(w, id, core.Trajet{Vitesse: def.Speed()})
			if def.Dialogue != "" {
				ecs.Add(w, id, core.Dialogue{Evenement: def.Dialogue})
			}
			ecs.Add(w, id, core.PNJ{Def: def.ID, Carte: m.Name, Objet: o.ID, Plage: -2})
		}
	}
	return warnings
}

// spawnObject : objet d'apparition du PNJ.
func (e *Engine) spawnObject(p *core.PNJ) (*tilemap.Map, *tilemap.Object) {
	m, ok := e.atlas.Get(p.Carte)
	if !ok {
		return nil, nil
	}
	for _, o := range m.ObjectsOf(tilemap.ClassNPCSpawn) {
		if o.ID == p.Objet {
			return m, o
		}
	}
	return m, nil
}

// place : case d'un lieu (point, ou case libre d'une zone) ; vide : le lieu
// d'apparition.
func place(m *tilemap.Map, spawn *tilemap.Object, name string) (tilemap.Cell, bool) {
	if name == "" {
		return spawn.Cell(), true
	}
	if pt, ok := m.Point(name); ok {
		return pt.Cell(), true
	}
	for _, z := range m.ObjectsOf(tilemap.ClassZone) {
		if z.Name == name && len(z.Cells) > 0 {
			for range 10 {
				if c := z.Cells[rand.IntN(len(z.Cells))]; m.Walkable(c) {
					return c, true
				}
			}
		}
	}
	return tilemap.Cell{}, false
}

// ValidateNPCs vérifie les apparitions de PNJ nommés (PNJ connu, lieux de
// l'emploi du temps présents sur la carte, événement de dialogue connu si
// hasEvent n'est pas nil). Renvoie des avertissements.
func ValidateNPCs(atlas *tilemap.Atlas, defs []*items.NPCDef, hasEvent func(string) bool) []string {
	var out []string
	def := func(id string) *items.NPCDef {
		for _, d := range defs {
			if d.ID == id {
				return d
			}
		}
		return nil
	}
	for _, d := range defs {
		if hasEvent != nil && d.Dialogue != "" && !hasEvent(d.Dialogue) {
			out = append(out, fmt.Sprintf("PNJ %s : événement de dialogue %q introuvable", d.ID, d.Dialogue))
		}
	}
	for _, name := range atlas.Names() {
		m, _ := atlas.Get(name)
		for _, o := range m.ObjectsOf(tilemap.ClassNPCSpawn) {
			ref := o.Str("pnj")
			if !strings.Contains(ref, ".") {
				continue
			}
			d := def(ref)
			if d == nil {
				out = append(out, fmt.Sprintf("carte %s, apparition « %s » : PNJ %q inconnu", name, o.Name, ref))
				continue
			}
			for i, s := range d.Emploi {
				for _, l := range append([]string{s.Lieu}, s.Lieux...) {
					if l == "" {
						continue
					}
					if _, ok := place(m, o, l); !ok {
						out = append(out, fmt.Sprintf("PNJ %s (carte %s), plage %d : lieu %q introuvable (ni point ni zone)", ref, name, i+1, l))
					}
				}
			}
		}
	}
	return out
}

// zoneNamed : zone de ce nom sur la carte (nil : aucune).
func zoneNamed(m *tilemap.Map, name string) *tilemap.Object {
	if name == "" {
		return nil
	}
	for _, z := range m.ObjectsOf(tilemap.ClassZone) {
		if z.Name == name {
			return z
		}
	}
	return nil
}

// npcSay : le PNJ parle (bulle chez les joueurs proches, ligne « local »).
func (e *Engine) npcSay(w *ecs.World, id ecs.EntityID, text string) {
	pos := ecs.Get[core.Position](w, id)
	if pos == nil || text == "" {
		return
	}
	name := core.NameOf(w, id)
	msg := protocol.Parole{Type: protocol.TypeParole, Canal: ChanLocal, De: name, DeID: uint64(id), Texte: text}
	for _, o := range sortedPlayers(e.players) {
		if op := ecs.Get[core.Position](w, o); op != nil && op.Carte == pos.Carte && math.Hypot(op.X-pos.X, op.Y-pos.Y) <= e.society.LocalRange {
			e.players[o].out.Send(msg)
		}
	}
	e.logChat(ChatLine{Le: time.Now(), Canal: "pnj", De: name, Texte: text})
}

// NPCSystem fait vivre les PNJ nommés : emploi du temps, déplacements,
// répliques. À placer avant le déplacement.
func (e *Engine) NPCSystem() sim.System {
	return sim.SystemFunc{SystemName: "jeu.pnj", Fn: func(ctx *sim.Context) {
		w := ctx.World
		hour, _ := ctx.Clock.TimeOfDay()
		dt := ctx.Step.RealSeconds
		// PNJ ajoutés par un rechargement des modules.
		if e.npcScan -= dt; e.npcScan <= 0 {
			e.npcScan = 5
			if e.npcWarned == nil {
				e.npcWarned = map[string]bool{}
			}
			for _, msg := range e.InitNPCs(w) {
				if !e.npcWarned[msg] {
					e.npcWarned[msg] = true
					e.log.Warn(msg)
				}
			}
		}
		ecs.Each(w, func(id ecs.EntityID, p *core.PNJ) {
			def := e.npcDef(p.Def)
			pos, t := ecs.Get[core.Position](w, id), ecs.Get[core.Trajet](w, id)
			if def == nil || pos == nil || t == nil {
				return
			}
			m, spawn := e.spawnObject(p)
			if spawn == nil || pos.Carte != p.Carte {
				return
			}
			// Définition modifiée (rechargement) : nom, apparence, vitesse.
			if n := ecs.Get[core.Nom](w, id); n != nil && n.Valeur != def.Nom {
				n.Valeur = def.Nom
			}
			if a := ecs.Get[core.Apparence](w, id); a != nil && *a != npcLook(def) {
				*a = npcLook(def)
			}
			t.Vitesse = def.Speed()

			idx, slot := def.SlotAt(hour)
			activity, lieu := items.ActWander, ""
			if slot != nil {
				activity, lieu = slot.Activite, slot.Lieu
				if activity == items.ActPatrol {
					lieu = slot.Lieux[p.Etape%len(slot.Lieux)]
				}
			}
			if idx != p.Plage {
				p.Plage, p.Etape, p.Pause = idx, 0, 0
				t.Chemin = nil
				if slot != nil {
					e.npcSay(w, id, slot.Replique)
					if activity == items.ActPatrol {
						lieu = slot.Lieux[0]
					}
				}
				// Dialogue : on ne parle pas à un PNJ qui dort.
				switch {
				case activity == items.ActSleep:
					ecs.Add(w, id, core.Dialogue{Evenement: sleepDialogue})
				case def.Dialogue != "":
					ecs.Add(w, id, core.Dialogue{Evenement: def.Dialogue})
				default:
					ecs.Remove[core.Dialogue](w, id)
				}
				e.publish(ctx, EventNPCActivity, bus.Data{"pnj": def.ID, "nom": def.Nom, "activite": activity, "lieu": lieu})
			}
			// Un besoin urgent passe avant l'emploi du temps.
			if na, nl, ok := e.needsTick(ctx, id, p, def, activity, t); ok {
				activity, lieu = na, nl
			}

			// Répliques quand un joueur passe près de lui.
			p.Replique = math.Max(0, p.Replique-dt)
			if p.Replique == 0 && len(def.Repliques) > 0 && activity != items.ActSleep {
				for _, o := range sortedPlayers(e.players) {
					if op := ecs.Get[core.Position](w, o); op != nil && op.Carte == pos.Carte && math.Hypot(op.X-pos.X, op.Y-pos.Y) <= barkRange {
						e.npcSay(w, id, def.Repliques[rand.IntN(len(def.Repliques))])
						p.Replique = 60 + 60*rand.Float64()
						break
					}
				}
			}

			if len(t.Chemin) > 0 {
				return
			}
			if p.Pause > 0 {
				p.Pause -= dt
				return
			}
			here := pos.Cell()
			zone := zoneNamed(m, lieu)
			radius := 0
			if activity == items.ActWander && zone == nil {
				radius = 4
			}
			// Arrivé ? (dans la zone, ou assez près du point)
			var target tilemap.Cell
			if zone != nil && slices.Contains(zone.Cells, here) {
				target = here
			} else {
				var ok bool
				if target, ok = place(m, spawn, lieu); !ok {
					return
				}
				if max(abs(here.X-target.X), abs(here.Y-target.Y)) > radius {
					if path, ok := m.FindPath(here, target, 4000); ok {
						t.Chemin = path
					} else {
						p.Pause = 5
					}
					return
				}
			}
			arrivedForNeed(ctx.Clock.GameTimeMs(), p, def)
			switch activity {
			case items.ActWander:
				// Un pas au hasard autour du lieu.
				d := []tilemap.Cell{{X: 1}, {X: -1}, {Y: 1}, {Y: -1}}[rand.IntN(4)]
				next := tilemap.Cell{X: here.X + d.X, Y: here.Y + d.Y}
				inside := max(abs(next.X-target.X), abs(next.Y-target.Y)) <= radius
				if zone != nil {
					inside = slices.Contains(zone.Cells, next)
				}
				if m.Walkable(next) && inside {
					t.Chemin = []tilemap.Cell{next}
				}
				p.Pause = 2 + 5*rand.Float64()
			case items.ActPatrol:
				p.Etape++
				p.Pause = 3 + 3*rand.Float64()
			default:
				p.Pause = 5
			}
		})
	}}
}

// NPCInfo : un PNJ nommé, vu par l'administration.
type NPCInfo struct {
	ID       ecs.EntityID   `json:"entite"`
	Def      string         `json:"def"`
	Nom      string         `json:"nom"`
	Carte    string         `json:"carte"`
	X        float64        `json:"x"`
	Y        float64        `json:"y"`
	Activite string         `json:"activite"`
	Lieu     string         `json:"lieu"`
	Connu    bool           `json:"connu"`             // définition chargée
	Besoins  map[string]int `json:"besoins,omitempty"` // niveau de chaque besoin (0 à 100)
	Besoin   string         `json:"besoin,omitempty"`  // besoin qu'il est parti combler
}

// NPCs : PNJ nommés du monde (à appeler dans la boucle).
func (e *Engine) NPCs(ctx *sim.Context) []NPCInfo {
	w := ctx.World
	hour, _ := ctx.Clock.TimeOfDay()
	list := []NPCInfo{}
	ecs.Each(w, func(id ecs.EntityID, p *core.PNJ) {
		info := NPCInfo{ID: id, Def: p.Def, Nom: core.NameOf(w, id), Carte: p.Carte, Activite: items.ActWander}
		if pos := ecs.Get[core.Position](w, id); pos != nil {
			info.Carte, info.X, info.Y = pos.Carte, math.Round(pos.X*10)/10, math.Round(pos.Y*10)/10
		}
		if def := e.npcDef(p.Def); def != nil {
			info.Connu = true
			if _, s := def.SlotAt(hour); s != nil {
				info.Activite, info.Lieu = s.Activite, s.Lieu
				if s.Activite == items.ActPatrol {
					info.Lieu = strings.Join(s.Lieux, " → ")
				}
			}
			if n := def.Need(p.Besoin); n != nil {
				info.Besoin, info.Activite, info.Lieu = n.Nom, n.Activity(), n.Lieu
			}
		}
		if len(p.Besoins) > 0 {
			info.Besoins = map[string]int{}
			for k, v := range p.Besoins {
				info.Besoins[k] = int(math.Round(v))
			}
		}
		list = append(list, info)
	})
	return list
}

// ResetNPC ramène un PNJ à son lieu d'apparition.
func (e *Engine) ResetNPC(ctx *sim.Context, id ecs.EntityID) error {
	w := ctx.World
	p := ecs.Get[core.PNJ](w, id)
	if p == nil {
		return fmt.Errorf("PNJ inconnu")
	}
	_, spawn := e.spawnObject(p)
	if spawn == nil {
		return fmt.Errorf("lieu d'apparition disparu")
	}
	*ecs.Get[core.Position](w, id) = core.At(p.Carte, spawn.Cell())
	if t := ecs.Get[core.Trajet](w, id); t != nil {
		t.Chemin = nil
	}
	p.Plage, p.Pause = -2, 0
	return nil
}

// NPCSay fait parler un PNJ (administration).
func (e *Engine) NPCSay(ctx *sim.Context, id ecs.EntityID, text string) error {
	if !ecs.Has[core.PNJ](ctx.World, id) {
		return fmt.Errorf("PNJ inconnu")
	}
	e.npcSay(ctx.World, id, cleanText(text))
	return nil
}
