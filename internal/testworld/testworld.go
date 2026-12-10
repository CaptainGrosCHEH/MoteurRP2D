// Package testworld fournit un petit monde de démonstration : des
// villageois qui se déplacent et ont faim, des arbres qui poussent à la
// lumière du jour. Il sert à vérifier que le monde vit et qu'il est
// retrouvé intact après un redémarrage. Il disparaîtra quand les vrais
// modules arriveront.
package testworld

import (
	"fmt"
	"math"

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/ecs"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/sim"
)

// Taille du terrain de test, en cases.
const (
	Largeur = 50.0
	Hauteur = 50.0
)

// Nom d'une entité.
type Nom struct {
	Valeur string `json:"valeur"`
}

// Position sur le terrain, en cases.
type Position struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// Deplacement : vitesse en cases par heure de jeu.
type Deplacement struct {
	VX float64 `json:"vx"`
	VY float64 `json:"vy"`
}

// Faim de 0 (rassasié) à 100 (affamé).
type Faim struct {
	Valeur   float64 `json:"valeur"`
	ParHeure float64 `json:"par_heure"`
	Repas    int     `json:"repas"`
}

// Croissance d'une plante : elle progresse avec la lumière.
type Croissance struct {
	Stade          int     `json:"stade"`
	StadeMax       int     `json:"stade_max"`
	Progression    float64 `json:"progression"`      // 0 à 1 dans le stade courant
	HeuresParStade float64 `json:"heures_par_stade"` // heures de plein jour par stade
}

// Register enregistre les composants du monde de test.
func Register(w *ecs.World) error {
	for _, err := range []error{
		ecs.Register[Nom](w, "test.nom"),
		ecs.Register[Position](w, "test.position"),
		ecs.Register[Deplacement](w, "test.deplacement"),
		ecs.Register[Faim](w, "test.faim"),
		ecs.Register[Croissance](w, "test.croissance"),
	} {
		if err != nil {
			return err
		}
	}
	return nil
}

// Populate crée les entités d'un monde neuf.
func Populate(w *ecs.World) {
	villageois := []struct {
		nom      string
		x, y     float64
		vx, vy   float64
		faim, ph float64
	}{
		{"Aldric le forgeron", 10, 10, 1.5, 0.5, 10, 4},
		{"Brunehilde la meunière", 25, 30, -0.8, 1.2, 40, 3},
		{"Céleste l'herboriste", 40, 5, 0.3, -2, 75, 5},
	}
	for _, v := range villageois {
		e := w.NewEntity()
		ecs.Add(w, e, Nom{v.nom})
		ecs.Add(w, e, Position{v.x, v.y})
		ecs.Add(w, e, Deplacement{v.vx, v.vy})
		ecs.Add(w, e, Faim{Valeur: v.faim, ParHeure: v.ph})
	}
	arbres := []struct {
		nom    string
		x, y   float64
		heures float64
	}{
		{"Chêne de la place", 20, 20, 6},
		{"Pommier du verger", 35, 42, 3},
	}
	for _, a := range arbres {
		e := w.NewEntity()
		ecs.Add(w, e, Nom{a.nom})
		ecs.Add(w, e, Position{a.x, a.y})
		ecs.Add(w, e, Croissance{StadeMax: 5, HeuresParStade: a.heures})
	}
}

// Systems renvoie les systèmes du monde de test, dans leur ordre d'exécution.
func Systems() []sim.System {
	return []sim.System{
		sim.SystemFunc{SystemName: "test.deplacement", Fn: deplacement},
		sim.SystemFunc{SystemName: "test.faim", Fn: faim},
		sim.SystemFunc{SystemName: "test.croissance", Fn: croissance},
	}
}

func wrap(v, max float64) float64 {
	v = math.Mod(v, max)
	if v < 0 {
		v += max
	}
	return v
}

func deplacement(ctx *sim.Context) {
	h := ctx.Step.DeltaHours()
	ecs.Each2(ctx.World, func(_ ecs.EntityID, p *Position, d *Deplacement) {
		p.X = wrap(p.X+d.VX*h, Largeur)
		p.Y = wrap(p.Y+d.VY*h, Hauteur)
	})
}

func faim(ctx *sim.Context) {
	h := ctx.Step.DeltaHours()
	ecs.Each(ctx.World, func(id ecs.EntityID, f *Faim) {
		f.Valeur += f.ParHeure * h
		if f.Valeur >= 100 {
			f.Valeur = 0
			f.Repas++
			ctx.Log.Debug("un villageois mange", "entité", id, "nom", nomDe(ctx.World, id), "repas", f.Repas)
		}
	})
}

func croissance(ctx *sim.Context) {
	h := ctx.Step.DeltaHours() * ctx.Clock.Light()
	if h == 0 {
		return
	}
	ecs.Each(ctx.World, func(id ecs.EntityID, c *Croissance) {
		if c.Stade >= c.StadeMax || c.HeuresParStade <= 0 {
			return
		}
		c.Progression += h / c.HeuresParStade
		for c.Progression >= 1 && c.Stade < c.StadeMax {
			c.Progression--
			c.Stade++
			ctx.Log.Info("un arbre grandit", "nom", nomDe(ctx.World, id), "stade", c.Stade)
		}
		if c.Stade >= c.StadeMax {
			c.Progression = 0
		}
	})
}

func nomDe(w *ecs.World, id ecs.EntityID) string {
	if n := ecs.Get[Nom](w, id); n != nil {
		return n.Valeur
	}
	return fmt.Sprintf("#%d", id)
}

// Describe renvoie une ligne lisible par entité, pour l'affichage de l'état.
func Describe(w *ecs.World) []string {
	var lines []string
	for _, id := range w.Entities() {
		s := fmt.Sprintf("#%d %s", id, nomDe(w, id))
		if p := ecs.Get[Position](w, id); p != nil {
			s += fmt.Sprintf(" — position (%.2f ; %.2f)", p.X, p.Y)
		}
		if f := ecs.Get[Faim](w, id); f != nil {
			s += fmt.Sprintf(" — faim %.1f, %d repas", f.Valeur, f.Repas)
		}
		if c := ecs.Get[Croissance](w, id); c != nil {
			s += fmt.Sprintf(" — stade %d/%d (%.0f %%)", c.Stade, c.StadeMax, c.Progression*100)
		}
		lines = append(lines, s)
	}
	return lines
}
