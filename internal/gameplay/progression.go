package gameplay

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/bus"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/core"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/ecs"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/items"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/protocol"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/sim"
)

// Expérience, niveaux et cible choisie.

// EventLevelUp : un personnage passe un niveau {entite, niveau}.
const EventLevelUp = "niveau"

// Progression : règles de l'expérience (configuration).
type Progression struct {
	Base   int                // expérience du niveau 1 au 2
	Factor float64            // multiplicateur d'un niveau au suivant
	Max    int                // niveau maximal
	Bonus  map[string]float64 // caractéristiques gagnées par niveau
}

// DefaultProgression : valeurs par défaut (celles de config.Default).
var DefaultProgression = Progression{Base: 20, Factor: 1.4, Max: 30,
	Bonus: map[string]float64{"vie_max": 5, "force": 1, "mana_max": 3, "magie": 0.5, "defense": 0.3}}

// SetProgression règle l'expérience et les niveaux.
func (e *Engine) SetProgression(p Progression) { e.progression = p }

// Level : niveau d'un personnage (1 s'il n'en a pas encore).
func Level(w *ecs.World, id ecs.EntityID) int {
	if n := ecs.Get[core.Niveau](w, id); n != nil && n.Valeur > 0 {
		return n.Valeur
	}
	return 1
}

// XPFor : expérience pour passer du niveau lvl au suivant (0 au maximum).
func (e *Engine) XPFor(lvl int) int {
	p := e.progression
	if lvl >= p.Max {
		return 0
	}
	return max(1, int(math.Round(float64(p.Base)*math.Pow(p.Factor, float64(lvl-1)))))
}

// monsterXP : expérience d'un monstre pour ce personnage ; réduite face à
// un monstre de niveau bien plus bas, accrue face à un plus fort.
func (e *Engine) monsterXP(w *ecs.World, id ecs.EntityID, def *items.MonsterDef) int {
	if def == nil {
		return 0
	}
	xp := float64(def.XP())
	if def.Niveau > 0 {
		gap := float64(def.Niveau - Level(w, id))
		xp *= math.Min(math.Max(1+0.15*gap, 0.1), 1.5)
	}
	return max(1, int(math.Round(xp)))
}

// gainXP ajoute de l'expérience et fait passer les niveaux.
func (e *Engine) gainXP(ctx *sim.Context, id ecs.EntityID, amount int, from string) {
	w := ctx.World
	if amount <= 0 || !ecs.Has[core.Joueur](w, id) {
		return
	}
	if !ecs.Has[core.Niveau](w, id) {
		ecs.Add(w, id, core.Niveau{Valeur: 1})
	}
	n := ecs.Get[core.Niveau](w, id)
	n.Valeur = max(n.Valeur, 1)
	if e.XPFor(n.Valeur) == 0 {
		n.XP = 0 // niveau maximal
		return
	}
	n.XP += amount
	up := false
	for need := e.XPFor(n.Valeur); need > 0 && n.XP >= need; need = e.XPFor(n.Valeur) {
		n.XP -= need
		n.Valeur++
		up = true
	}
	if e.XPFor(n.Valeur) == 0 {
		n.XP = 0
	}
	if !up {
		return
	}
	// Nouveau niveau : vie et mana pleines.
	st := e.Stats(w, id)
	if v := ecs.Get[core.Vie](w, id); v != nil {
		v.Max, v.Points = st[items.StatLifeMax], st[items.StatLifeMax]
	}
	if m := ecs.Get[core.Mana](w, id); m != nil {
		m.Max, m.Points = st[items.StatManaMax], st[items.StatManaMax]
	}
	if pos := ecs.Get[core.Position](w, id); pos != nil {
		e.broadcast(w, pos.Carte, protocol.NiveauAtteint{Type: protocol.TypeNiveau, Entite: uint64(id), Niveau: n.Valeur})
	}
	e.notify(id, fmt.Sprintf("Vous passez niveau %d !", n.Valeur))
	ctx.RequestSave()
	e.publish(ctx, EventLevelUp, bus.Data{"entite": uint64(id), "niveau": n.Valeur, "source": from})
}

// SetTarget : le joueur choisit sa cible (« entite:N » ; vide : aucune).
func (e *Engine) SetTarget(ctx *sim.Context, id ecs.EntityID, target string) {
	p := e.players[id]
	if p == nil {
		return
	}
	var tid ecs.EntityID
	if s, ok := strings.CutPrefix(target, "entite:"); ok {
		n, _ := strconv.ParseUint(s, 10, 64)
		tid = ecs.EntityID(n)
	}
	w := ctx.World
	if tid != 0 {
		pos, tp := ecs.Get[core.Position](w, id), ecs.Get[core.Position](w, tid)
		if tid == id || !e.targetable(w, tid) || pos == nil || tp == nil || tp.Carte != pos.Carte {
			tid = 0
		}
	}
	p.target = tid
	p.out.Send(protocol.Cible{Type: protocol.TypeCible, Entite: uint64(tid)})
}

// targetable : ce qu'on peut prendre pour cible (monstres, personnages
// connectés : on ne les attaque que si le combat entre joueurs le permet).
func (e *Engine) targetable(w *ecs.World, id ecs.EntityID) bool {
	return ecs.Has[core.Monstre](w, id) || (ecs.Has[core.Joueur](w, id) && e.players[id] != nil)
}

// targetTick : la cible tombée ou partie sur une autre carte est oubliée.
func (e *Engine) targetTick(w *ecs.World, id ecs.EntityID, p *player, carte string) {
	if p.target == 0 {
		return
	}
	tp := ecs.Get[core.Position](w, p.target)
	if !e.targetable(w, p.target) || tp == nil || tp.Carte != carte {
		p.target = 0
		p.out.Send(protocol.Cible{Type: protocol.TypeCible, Entite: 0})
	}
}
