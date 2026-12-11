package gameplay

import (
	"fmt"
	"math"
	"math/rand/v2"
	"strconv"

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/bus"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/clock"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/core"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/economy"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/ecs"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/events"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/items"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/protocol"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/sim"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/tilemap"
)

// ActionAttack : frapper un monstre à portée.
const ActionAttack = "attaquer"

// Événements publiés sur le bus.
const (
	EventMonsterKilled = "monstre_tue" // {entite, monstre, carte}
	EventPlayerDown    = "joueur_mort" // {entite, par, perte}
)

const (
	meleeRange = 1.6 // portée d'un coup (cases)
	leash      = 4   // distance hors de la zone où un monstre poursuit encore
)

// CombatRules : règles du combat (configuration).
type CombatRules struct {
	Cooldown float64 // secondes entre deux coups d'un personnage
	BaseDmg  int     // dégâts à mains nues (plus la force)
	LossPct  int     // part de l'argent perdue en tombant
	Respawn  events.Destination
}

// SetCombat règle le combat.
func (e *Engine) SetCombat(r CombatRules) { e.combat = r }

func (e *Engine) monsterDef(id string) *items.MonsterDef {
	if e.mods == nil {
		return nil
	}
	return e.mods.Monster(id)
}

// roll : dégâts bruts à ±20 %, moins la défense, au moins 1.
func roll(raw float64, defense float64) int {
	d := raw * (0.8 + 0.4*rand.Float64())
	return max(int(math.Round(d-defense)), 1)
}

// broadcast envoie un message à tous les joueurs d'une carte.
func (e *Engine) broadcast(w *ecs.World, carte string, msg any) {
	for id, p := range e.players {
		if pos := ecs.Get[core.Position](w, id); pos != nil && pos.Carte == carte {
			p.out.Send(msg)
		}
	}
}

// monsterActions : « Attaquer » les monstres à portée (en tête de liste :
// la touche d'interaction frappe).
func (e *Engine) monsterActions(w *ecs.World, id ecs.EntityID, pos *core.Position) []protocol.Action {
	var list []protocol.Action
	target := ecs.EntityID(0)
	if p := e.players[id]; p != nil {
		target = p.target
	}
	ecs.Each2(w, func(mid ecs.EntityID, m *core.Monstre, mp *core.Position) {
		if mp.Carte != pos.Carte || math.Hypot(mp.X-pos.X, mp.Y-pos.Y) > meleeRange {
			return
		}
		a := protocol.Action{ID: ActionAttack, Libelle: "Attaquer « " + core.NameOf(w, mid) + " »",
			Cible: "entite:" + strconv.FormatUint(uint64(mid), 10)}
		if mid == target {
			list = append([]protocol.Action{a}, list...) // la cible choisie d'abord
		} else {
			list = append(list, a)
		}
	})
	return list
}

// attack : le joueur frappe un monstre (à portée, vérifié par Act).
func (e *Engine) attack(ctx *sim.Context, id, mid ecs.EntityID) {
	p := e.players[id]
	w := ctx.World
	m := ecs.Get[core.Monstre](w, mid)
	if p == nil || m == nil || p.attackWait > 0 {
		return
	}
	p.attackWait = e.combat.Cooldown
	def := e.monsterDef(m.Espece)
	defense := 0.0
	if def != nil {
		defense = float64(def.Defense)
	}
	dmg := roll(float64(e.combat.BaseDmg)+e.Stats(w, id)["force"], defense)
	life := ecs.Get[core.Vie](w, mid)
	life.Points -= float64(dmg)
	if def != nil && def.Attaque > 0 {
		m.Cible = id // il riposte
	}
	pos := ecs.Get[core.Position](w, mid)
	dead := life.Points <= 0
	e.broadcast(w, pos.Carte, protocol.Combat{Type: protocol.TypeCombat, Source: uint64(id), Cible: uint64(mid), Degats: dmg, Mort: dead})
	if dead {
		e.killMonster(ctx, id, mid, m, def)
	}
}

// killMonster : le monstre tombe ; son butin va dans le sac du vainqueur.
func (e *Engine) killMonster(ctx *sim.Context, killer, mid ecs.EntityID, m *core.Monstre, def *items.MonsterDef) {
	w := ctx.World
	name := core.NameOf(w, mid)
	carte, zone, espece := m.Carte, m.Zone, m.Espece
	w.Destroy(mid)
	e.scheduleRespawn(ctx, carte, zone)
	if def == nil {
		return
	}
	var got []string
	if bag := ecs.Get[core.Inventaire](w, killer); bag != nil {
		cat := e.catalog()
		for _, d := range def.Butin {
			if rand.IntN(100) >= d.Chance {
				continue
			}
			n := d.Min + rand.IntN(d.Max-d.Min+1)
			if n == 0 {
				continue
			}
			if left := cat.Add(bag, d.Objet, n); left < n {
				got = append(got, fmt.Sprintf("%d × %s", n-left, itemName(cat, d.Objet)))
			} else {
				e.notify(killer, "Votre sac est plein : une partie du butin est perdue.")
			}
		}
	}
	if def.Argent > 0 && e.ledger != nil {
		if err := e.ledger.Mint(ctx, killer, def.Argent, "butin : "+name); err == nil {
			got = append(got, fmt.Sprintf("%d pièces", def.Argent))
		}
	}
	msg := name + " est vaincu."
	if len(got) > 0 {
		msg += " Butin : " + joinFr(got) + "."
	}
	e.notify(killer, msg)
	ctx.RequestSave()
	exploit(ctx.World, killer, func(x *core.Exploits) { x.MonstresTues++ })
	e.gainXP(ctx, killer, e.monsterXP(w, killer, def), name)
	e.publish(ctx, EventMonsterKilled, bus.Data{"entite": uint64(killer), "monstre": espece, "carte": carte})
}

func joinFr(parts []string) string {
	switch len(parts) {
	case 0:
		return ""
	case 1:
		return parts[0]
	}
	s := parts[0]
	for _, p := range parts[1 : len(parts)-1] {
		s += ", " + p
	}
	return s + " et " + parts[len(parts)-1]
}

// hitPlayer : un monstre frappe un personnage ; à 0, il tombe.
func (e *Engine) hitPlayer(ctx *sim.Context, mid, id ecs.EntityID, def *items.MonsterDef) {
	w := ctx.World
	life := ecs.Get[core.Vie](w, id)
	pos := ecs.Get[core.Position](w, id)
	if life == nil || pos == nil {
		return
	}
	dmg := roll(float64(def.Attaque), e.Stats(w, id)["defense"])
	life.Points -= float64(dmg)
	dead := life.Points <= 0
	e.broadcast(w, pos.Carte, protocol.Combat{Type: protocol.TypeCombat, Source: uint64(mid), Cible: uint64(id), Degats: dmg, Mort: dead})
	if dead {
		e.knockOut(ctx, id, core.NameOf(w, mid))
	}
}

// knockOut : le personnage tombe. Il se réveille au point de réapparition
// avec la moitié de sa vie et perd une part de son argent.
func (e *Engine) knockOut(ctx *sim.Context, id ecs.EntityID, by string) {
	w := ctx.World
	life := ecs.Get[core.Vie](w, id)
	life.Points = math.Max(1, math.Round(e.Stats(w, id)[items.StatLifeMax]/2))
	lost := 0
	if e.ledger != nil && e.combat.LossPct > 0 {
		lost = economy.Balance(w, id) * e.combat.LossPct / 100
		if lost > 0 && e.ledger.Burn(ctx, id, lost, "perdu en tombant au combat") != nil {
			lost = 0
		}
	}
	ecs.Each(w, func(_ ecs.EntityID, m *core.Monstre) {
		if m.Cible == id {
			m.Cible = 0
		}
	})
	if p := e.players[id]; p != nil && p.run != nil {
		p.run = nil
		p.shown = false
		p.out.Send(protocol.FinDialogue{Type: protocol.TypeFinDialogue})
	}
	if err := e.teleport(w, id, e.combat.Respawn); err != nil {
		e.log.Error("réapparition impossible", "erreur", err)
	}
	msg := fmt.Sprintf("Vaincu par %s, vous perdez connaissance… Vous vous réveillez au village.", by)
	if lost > 0 {
		msg += fmt.Sprintf(" Vous avez perdu %d pièces.", lost)
	}
	e.notify(id, msg)
	ctx.RequestSave()
	exploit(ctx.World, id, func(x *core.Exploits) { x.Defaites++ })
	e.publish(ctx, EventPlayerDown, bus.Data{"entite": uint64(id), "par": by, "perte": lost})
}

// --- Apparition et comportement des monstres ---

type zoneKey struct {
	carte string
	zone  int
}

func (e *Engine) scheduleRespawn(ctx *sim.Context, carte string, zone int) {
	m, ok := e.atlas.Get(carte)
	if !ok {
		return
	}
	minutes := 30
	for _, o := range m.ObjectsOf(tilemap.ClassMonsters) {
		if o.ID == zone {
			minutes = o.Int("reapparition_minutes")
		}
	}
	k := zoneKey{carte, zone}
	e.respawns[k] = append(e.respawns[k], ctx.Clock.GameTimeMs()+int64(minutes)*clock.MsPerMinute)
}

// zoneRect : cases de la zone (rectangle englobant de l'objet).
func zoneRect(o *tilemap.Object) (minX, minY, maxX, maxY int) {
	minX, minY = math.MaxInt, math.MaxInt
	maxX, maxY = math.MinInt, math.MinInt
	for _, c := range o.Cells {
		minX, minY = min(minX, c.X), min(minY, c.Y)
		maxX, maxY = max(maxX, c.X), max(maxY, c.Y)
	}
	return
}

func inRect(c tilemap.Cell, o *tilemap.Object, margin int) bool {
	x0, y0, x1, y1 := zoneRect(o)
	return c.X >= x0-margin && c.X <= x1+margin && c.Y >= y0-margin && c.Y <= y1+margin
}

// spawn fait apparaître un monstre sur une case libre de la zone.
func (e *Engine) spawn(w *ecs.World, m *tilemap.Map, o *tilemap.Object, def *items.MonsterDef) bool {
	if len(o.Cells) == 0 {
		return false
	}
	for range 20 {
		c := o.Cells[rand.IntN(len(o.Cells))]
		if !m.Walkable(c) {
			continue
		}
		id := w.NewEntity()
		ecs.Add(w, id, core.At(m.Name, c))
		ecs.Add(w, id, core.Nom{Valeur: def.Nom})
		ecs.Add(w, id, core.Apparence{Sprite: "monstre:" + def.Icone})
		ecs.Add(w, id, core.Trajet{Vitesse: def.Speed()})
		ecs.Add(w, id, core.Vie{Points: float64(def.Vie), Max: float64(def.Vie)})
		ecs.Add(w, id, core.Monstre{Espece: def.ID, Carte: m.Name, Zone: o.ID, Niveau: def.Niveau, Hasard: rand.Uint64(), Pause: 1})
		return true
	}
	return false
}

// MonsterSystem fait apparaître les monstres de chaque zone, les promène,
// leur fait poursuivre et frapper les personnages. À placer avant le
// déplacement.
func (e *Engine) MonsterSystem() sim.System {
	return sim.SystemFunc{SystemName: "jeu.monstres", Fn: func(ctx *sim.Context) {
		w := ctx.World
		now := ctx.Clock.GameTimeMs()
		dt := ctx.Step.RealSeconds
		for _, p := range e.players {
			p.attackWait = math.Max(0, p.attackWait-dt)
			for k, v := range p.spellWait {
				if v -= dt; v <= 0 {
					delete(p.spellWait, k)
				} else {
					p.spellWait[k] = v
				}
			}
		}

		// Apparitions.
		alive := map[zoneKey]int{}
		ecs.Each(w, func(_ ecs.EntityID, m *core.Monstre) { alive[zoneKey{m.Carte, m.Zone}]++ })
		for _, name := range e.atlas.Names() {
			m, _ := e.atlas.Get(name)
			for _, o := range m.ObjectsOf(tilemap.ClassMonsters) {
				def := e.monsterDef(o.Str("monstre"))
				if def == nil {
					continue
				}
				k := zoneKey{name, o.ID}
				pending := e.respawns[k][:0]
				ready := 0
				for _, t := range e.respawns[k] {
					if t <= now {
						ready++
					} else {
						pending = append(pending, t)
					}
				}
				e.respawns[k] = pending
				// Manquants sans minuterie (démarrage, zone ajoutée) : tout de suite.
				missing := o.Int("nombre") - alive[k] - len(pending)
				for range max(missing, ready) {
					if alive[k] >= o.Int("nombre") {
						break
					}
					if e.spawn(w, m, o, def) {
						alive[k]++
					}
				}
			}
		}

		// Comportement.
		ecs.Each(w, func(id ecs.EntityID, mo *core.Monstre) {
			def := e.monsterDef(mo.Espece)
			pos, t := ecs.Get[core.Position](w, id), ecs.Get[core.Trajet](w, id)
			mp, ok := e.atlas.Get(mo.Carte)
			if def == nil || pos == nil || t == nil || !ok {
				return
			}
			var zone *tilemap.Object
			for _, o := range mp.ObjectsOf(tilemap.ClassMonsters) {
				if o.ID == mo.Zone {
					zone = o
				}
			}
			if zone == nil {
				return
			}
			mo.Recharge = math.Max(0, mo.Recharge-dt)
			mo.Chemin = math.Max(0, mo.Chemin-dt)

			// Cible encore valable ? (en jeu, sur la carte, près de la zone)
			if mo.Cible != 0 {
				tp := ecs.Get[core.Position](w, mo.Cible)
				if _, online := e.players[mo.Cible]; !online || tp == nil || tp.Carte != pos.Carte || !inRect(tp.Cell(), zone, leash) {
					mo.Cible = 0
					t.Chemin = nil
				}
			}
			// Agressif : repère le personnage le plus proche.
			if mo.Cible == 0 && def.Aggro > 0 && def.Attaque > 0 {
				best := math.MaxFloat64
				for pid := range e.players {
					tp := ecs.Get[core.Position](w, pid)
					if tp == nil || tp.Carte != pos.Carte || !inRect(tp.Cell(), zone, leash) {
						continue
					}
					if d := math.Hypot(tp.X-pos.X, tp.Y-pos.Y); d <= float64(def.Aggro) && d < best {
						best, mo.Cible = d, pid
					}
				}
			}
			if mo.Cible != 0 {
				tp := ecs.Get[core.Position](w, mo.Cible)
				if math.Hypot(tp.X-pos.X, tp.Y-pos.Y) <= 1.2 {
					t.Chemin = nil
					if mo.Recharge == 0 {
						mo.Recharge = def.Cooldown()
						e.hitPlayer(ctx, id, mo.Cible, def)
					}
				} else if mo.Chemin == 0 {
					mo.Chemin = 0.5
					if path, ok := mp.FindPath(pos.Cell(), tp.Cell(), 2000); ok {
						t.Chemin = path
					}
				}
				return
			}
			// Promenade dans la zone (ou retour s'il en est sorti).
			if len(t.Chemin) > 0 {
				return
			}
			if !inRect(pos.Cell(), zone, 0) {
				if path, ok := mp.FindPath(pos.Cell(), zone.Cells[rand.IntN(len(zone.Cells))], 2000); ok {
					t.Chemin = path
				}
				return
			}
			if mo.Pause > 0 {
				mo.Pause -= dt
				return
			}
			mo.Pause = 2 + 4*rand.Float64()
			here := pos.Cell()
			d := []tilemap.Cell{{X: 1}, {X: -1}, {Y: 1}, {Y: -1}}[rand.IntN(4)]
			next := tilemap.Cell{X: here.X + d.X, Y: here.Y + d.Y}
			if mp.Walkable(next) && inRect(next, zone, 0) {
				t.Chemin = []tilemap.Cell{next}
			}
		})
	}}
}

// ValidateMonsters vérifie les zones de monstres des cartes (monstre
// inconnu : avertissement).
func ValidateMonsters(atlas *tilemap.Atlas, known func(string) bool) (warnings []string, err error) {
	for _, name := range atlas.Names() {
		m, _ := atlas.Get(name)
		for _, o := range m.ObjectsOf(tilemap.ClassMonsters) {
			if o.Int("nombre") < 1 || o.Int("reapparition_minutes") < 0 {
				return warnings, fmt.Errorf("carte %s, zone « %s » : nombre doit valoir au moins 1, reapparition_minutes ne peut être négatif", name, o.Name)
			}
			if !known(o.Str("monstre")) {
				warnings = append(warnings, fmt.Sprintf("carte %s, zone « %s » : monstre %q inconnu (module absent ou désactivé), la zone reste vide", name, o.Name, o.Str("monstre")))
			}
		}
	}
	return warnings, nil
}
