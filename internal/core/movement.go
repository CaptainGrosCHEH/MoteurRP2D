// Package core contient les composants et systèmes du cœur partagés par
// tous les modules. Pour l'instant : la position sur une carte et le
// déplacement le long d'un chemin.
package core

import (
	"fmt"
	"math"

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/ecs"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/sim"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/tilemap"
)

// Position d'une entité : nom de la carte et coordonnées en cases
// (continues ; la case est la partie entière, le centre de la case (x, y)
// est (x+0,5 ; y+0,5)).
type Position struct {
	Carte string  `json:"carte"`
	X     float64 `json:"x"`
	Y     float64 `json:"y"`
}

// Cell renvoie la case occupée.
func (p Position) Cell() tilemap.Cell {
	return tilemap.Cell{X: int(math.Floor(p.X)), Y: int(math.Floor(p.Y))}
}

// At renvoie la position du centre d'une case.
func At(carte string, c tilemap.Cell) Position {
	return Position{Carte: carte, X: float64(c.X) + 0.5, Y: float64(c.Y) + 0.5}
}

// Trajet : chemin restant à parcourir (cases successives) et vitesse en
// cases par seconde réelle.
type Trajet struct {
	Chemin  []tilemap.Cell `json:"chemin"`
	Vitesse float64        `json:"vitesse"`
}

// Register enregistre les composants du cœur.
func Register(w *ecs.World) error {
	if err := ecs.Register[Position](w, "core.position"); err != nil {
		return err
	}
	return ecs.Register[Trajet](w, "core.trajet")
}

// MovementSystem fait avancer les entités le long de leur trajet. Si la
// case suivante est devenue infranchissable (carte modifiée), le trajet est
// abandonné.
func MovementSystem(atlas *tilemap.Atlas) sim.System {
	return sim.SystemFunc{SystemName: "core.deplacement", Fn: func(ctx *sim.Context) {
		ecs.Each2(ctx.World, func(_ ecs.EntityID, p *Position, t *Trajet) {
			if len(t.Chemin) == 0 {
				return
			}
			m, ok := atlas.Get(p.Carte)
			if !ok {
				t.Chemin = nil
				return
			}
			budget := t.Vitesse * ctx.Step.RealSeconds
			for budget > 0 && len(t.Chemin) > 0 {
				next := t.Chemin[0]
				if !m.Walkable(next) {
					t.Chemin = nil
					return
				}
				tx, ty := float64(next.X)+0.5, float64(next.Y)+0.5
				dx, dy := tx-p.X, ty-p.Y
				dist := math.Hypot(dx, dy)
				if dist <= budget {
					p.X, p.Y = tx, ty
					budget -= dist
					t.Chemin = t.Chemin[1:]
					continue
				}
				p.X += dx / dist * budget
				p.Y += dy / dist * budget
				budget = 0
			}
			if len(t.Chemin) == 0 {
				t.Chemin = nil // forme canonique : nil, pas une tranche vide
			}
		})
	}}
}

// CheckPositions signale les entités placées sur une carte inconnue ou
// hors de sa carte (après modification des cartes).
func CheckPositions(w *ecs.World, atlas *tilemap.Atlas) []string {
	var out []string
	ecs.Each(w, func(id ecs.EntityID, p *Position) {
		m, ok := atlas.Get(p.Carte)
		switch {
		case !ok:
			out = append(out, fmt.Sprintf("entité %d : carte %q introuvable", id, p.Carte))
		case !m.InBounds(p.Cell()):
			out = append(out, fmt.Sprintf("entité %d : position %s hors de la carte %s", id, p.Cell(), p.Carte))
		}
	})
	return out
}
