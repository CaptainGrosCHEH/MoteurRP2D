package gameplay

import (
	"fmt"
	"math"
	"strconv"
	"time"

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/bus"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/clock"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/core"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/ecs"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/protocol"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/sim"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/tilemap"
)

// Objets au sol et collisions dynamiques.

const pickRange = 1.5 // cases

// SetGroundMinutes : minutes de jeu avant qu'un objet au sol disparaisse.
func (e *Engine) SetGroundMinutes(n int) { e.groundMinutes = n }

// dropOnGround pose une pile au sol sur une case (près d'une pile du même
// objet, elle s'y ajoute).
func (e *Engine) dropOnGround(ctx *sim.Context, carte string, c tilemap.Cell, objet string, n int) {
	if n <= 0 {
		return
	}
	w := ctx.World
	expire := ctx.Clock.GameTimeMs() + int64(max(e.groundMinutes, 1))*clock.MsPerMinute
	var merged bool
	ecs.Each2(w, func(id ecs.EntityID, g *core.AuSol, p *core.Position) {
		if !merged && p.Carte == carte && p.Cell() == c && g.Pile.Objet == objet && g.Pile.Ref == 0 {
			g.Pile.Quantite += n
			g.Expire = expire
			ecs.Get[core.Nom](w, id).Valeur = groundName(e, g.Pile)
			merged = true
		}
	})
	if merged {
		return
	}
	gid := w.NewEntity()
	pile := core.Pile{Objet: objet, Quantite: n}
	ecs.Add(w, gid, core.At(carte, c))
	ecs.Add(w, gid, core.AuSol{Pile: pile, Expire: expire})
	ecs.Add(w, gid, core.Nom{Valeur: groundName(e, pile)})
	ecs.Add(w, gid, core.Apparence{Sprite: "objet:" + objet})
}

func groundName(e *Engine, p core.Pile) string {
	name := itemName(e.catalog(), p.Objet)
	if p.Quantite > 1 {
		return fmt.Sprintf("%s ×%d", name, p.Quantite)
	}
	return name
}

// groundActions : « Ramasser » les objets au sol à portée.
func (e *Engine) groundActions(w *ecs.World, pos *core.Position) []protocol.Action {
	var list []protocol.Action
	ecs.Each2(w, func(gid ecs.EntityID, g *core.AuSol, p *core.Position) {
		if p.Carte == pos.Carte && math.Hypot(p.X-pos.X, p.Y-pos.Y) <= pickRange {
			list = append(list, protocol.Action{ID: ActionPickUp, Libelle: "Ramasser « " + core.NameOf(w, gid) + " »",
				Cible: "entite:" + strconv.FormatUint(uint64(gid), 10)})
		}
	})
	return list
}

// pickUpGround : le joueur ramasse ce qui tient dans son sac.
func (e *Engine) pickUpGround(ctx *sim.Context, id, gid ecs.EntityID) {
	w := ctx.World
	g := ecs.Get[core.AuSol](w, gid)
	bag := ecs.Get[core.Inventaire](w, id)
	if g == nil || bag == nil {
		return
	}
	left := e.catalog().Add(bag, g.Pile.Objet, g.Pile.Quantite)
	took := g.Pile.Quantite - left
	if took == 0 {
		e.notify(id, "Votre sac est plein.")
		return
	}
	e.notify(id, fmt.Sprintf("Vous ramassez %d × %s.", took, itemName(e.catalog(), g.Pile.Objet)))
	e.publish(ctx, EventItemPickedUp, bus.Data{"entite": uint64(id), "objet": g.Pile.Objet, "quantite": took})
	if left == 0 {
		w.Destroy(gid)
	} else {
		g.Pile.Quantite = left
		ecs.Get[core.Nom](w, gid).Valeur = groundName(e, g.Pile)
	}
	ctx.RequestSave()
}

// WorldSystem : objets au sol qui disparaissent, collisions dynamiques
// (ressources « bloquant », objets posés bloquants), recalculées deux fois
// par seconde.
func (e *Engine) WorldSystem() sim.System {
	return sim.SystemFunc{SystemName: "jeu.sol", Fn: func(ctx *sim.Context) {
		if e.obstacleWait -= ctx.Step.RealSeconds; e.obstacleWait > 0 {
			return
		}
		e.obstacleWait = 0.5
		w := ctx.World
		now := ctx.Clock.GameTimeMs()
		e.now = now
		var gone []ecs.EntityID
		ecs.Each(w, func(id ecs.EntityID, g *core.AuSol) {
			if g.Expire > 0 && g.Expire <= now {
				gone = append(gone, id)
			}
		})
		for _, id := range gone {
			w.Destroy(id)
		}
		e.updateObstacles(w)
	}}
}

// updateObstacles recalcule les collisions dynamiques de chaque carte.
func (e *Engine) updateObstacles(w *ecs.World) {
	start := time.Now()
	cat := e.catalog()
	placed := map[string]map[tilemap.Cell]bool{}
	ecs.Each2(w, func(_ ecs.EntityID, o *core.ObjetPose, p *core.Position) {
		if d, ok := cat.Get(o.Objet); ok && d.Bloquant {
			if placed[p.Carte] == nil {
				placed[p.Carte] = map[tilemap.Cell]bool{}
			}
			placed[p.Carte][p.Cell()] = true
		}
	})
	for _, name := range e.atlas.Names() {
		m, _ := e.atlas.Get(name)
		blocked, freed := map[tilemap.Cell]bool{}, map[tilemap.Cell]bool{}
		for c := range placed[name] {
			blocked[c] = true
		}
		for _, o := range m.ObjectsOf(tilemap.ClassResource) {
			if !o.Bool("bloquant") {
				continue
			}
			down := e.exhausted(w, m, o) && o.Bool("masquer_epuisee")
			for _, c := range o.Cells {
				if down {
					freed[c] = true
				} else {
					blocked[c] = true
				}
			}
		}
		m.Dynamic().Set(blocked, freed)
	}
	if d := time.Since(start); d > 20*time.Millisecond {
		e.log.Warn("collisions dynamiques lentes", "duree", d)
	}
}
