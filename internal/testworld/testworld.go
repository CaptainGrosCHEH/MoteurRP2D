// Package testworld fournit un petit monde de démonstration : des
// villageois qui apparaissent aux objets « apparition_pnj » des cartes, se
// promènent en calculant leur chemin et ont faim ; des arbres qui poussent à
// la lumière du jour. Il sert à vérifier que le monde vit et qu'il est
// retrouvé intact après un redémarrage. Il disparaîtra quand les vrais
// modules arriveront.
package testworld

import (
	"fmt"

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/core"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/ecs"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/sim"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/tilemap"
)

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

// Flaneur : l'entité se promène autour de son point d'origine.
type Flaneur struct {
	Origine tilemap.Cell `json:"origine"`
	Rayon   int          `json:"rayon"`
	Pause   float64      `json:"pause"`  // secondes réelles avant le prochain départ
	Graine  uint64       `json:"graine"` // état du générateur pseudo-aléatoire
	Trajets int          `json:"trajets"`
}

// Vitesse de marche des villageois, en cases par seconde réelle.
const vitesseMarche = 2.5

// Register enregistre les composants du monde de test (ceux du cœur
// doivent l'être aussi : core.Register).
func Register(w *ecs.World) error {
	for _, err := range []error{
		ecs.Register[Faim](w, "test.faim"),
		ecs.Register[Croissance](w, "test.croissance"),
		ecs.Register[Flaneur](w, "test.flaneur"),
	} {
		if err != nil {
			return err
		}
	}
	return nil
}

var prenoms = []string{
	"Aldric le forgeron", "Brunehilde la meunière", "Céleste l'herboriste",
	"Dagobert le berger", "Ermengarde la tisserande", "Florent le charpentier",
}

// Populate crée les entités d'un monde neuf : un villageois par place
// demandée par les objets « apparition_pnj » dont le pnj vaut
// « villageois », et deux arbres sur la carte « village » si elle existe.
// Renvoie le nombre de villageois créés.
func Populate(w *ecs.World, atlas *tilemap.Atlas) int {
	n := 0
	for _, name := range atlas.Names() {
		m, _ := atlas.Get(name)
		for _, sp := range m.ObjectsOf(tilemap.ClassNPCSpawn) {
			if sp.Str("pnj") != "villageois" {
				continue
			}
			for _, c := range freeCellsAround(m, sp.Cell(), sp.Int("rayon"), sp.Int("nombre")) {
				e := w.NewEntity()
				ecs.Add(w, e, core.Nom{Valeur: prenoms[n%len(prenoms)]})
				ecs.Add(w, e, core.Apparence{Sprite: "villageois", Variante: n})
				ecs.Add(w, e, core.Dialogue{Evenement: "villageois"})
				ecs.Add(w, e, core.At(m.Name, c))
				ecs.Add(w, e, core.Trajet{Vitesse: vitesseMarche})
				ecs.Add(w, e, Faim{Valeur: float64((10 + 30*n) % 90), ParHeure: float64(3 + n%3)})
				ecs.Add(w, e, Flaneur{Origine: c, Rayon: max(4, sp.Int("rayon")),
					Pause: float64(1 + n), Graine: uint64(e)*0x9E3779B97F4A7C15 + 1})
				n++
			}
		}
	}
	if m, ok := atlas.Get("village"); ok {
		for _, a := range []struct {
			nom    string
			c      tilemap.Cell
			heures float64
		}{
			{"Chêne de la place", tilemap.Cell{X: 18, Y: 12}, 6},
			{"Pommier du verger", tilemap.Cell{X: 23, Y: 18}, 3},
		} {
			if !m.InBounds(a.c) {
				continue
			}
			e := w.NewEntity()
			ecs.Add(w, e, core.Nom{Valeur: a.nom})
			ecs.Add(w, e, core.Apparence{Sprite: "arbre"})
			ecs.Add(w, e, core.At(m.Name, a.c))
			ecs.Add(w, e, Croissance{StadeMax: 5, HeuresParStade: a.heures})
		}
	}
	return n
}

// freeCellsAround renvoie jusqu'à n cases franchissables, en anneaux
// autour de c (jusqu'au rayon, puis un peu au-delà s'il le faut).
func freeCellsAround(m *tilemap.Map, c tilemap.Cell, rayon, n int) []tilemap.Cell {
	var out []tilemap.Cell
	for r := 0; len(out) < n && r <= max(rayon, 0)+10; r++ {
		for dy := -r; dy <= r && len(out) < n; dy++ {
			for dx := -r; dx <= r && len(out) < n; dx++ {
				if max(abs(dx), abs(dy)) != r {
					continue
				}
				cc := tilemap.Cell{X: c.X + dx, Y: c.Y + dy}
				if m.Walkable(cc) {
					out = append(out, cc)
				}
			}
		}
	}
	return out
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// Systems renvoie les systèmes du monde de test, dans leur ordre
// d'exécution (à placer avant core.MovementSystem).
func Systems(atlas *tilemap.Atlas) []sim.System {
	return []sim.System{
		sim.SystemFunc{SystemName: "test.flanerie", Fn: func(ctx *sim.Context) { flanerie(ctx, atlas) }},
		sim.SystemFunc{SystemName: "test.faim", Fn: faim},
		sim.SystemFunc{SystemName: "test.croissance", Fn: croissance},
	}
}

// next fait avancer le générateur (splitmix64) et renvoie un nombre.
func (f *Flaneur) next() uint64 {
	f.Graine += 0x9E3779B97F4A7C15
	z := f.Graine
	z = (z ^ (z >> 30)) * 0xBF58476D1CE4E5B9
	z = (z ^ (z >> 27)) * 0x94D049BB133111EB
	return z ^ (z >> 31)
}

func (f *Flaneur) intn(n int) int { return int(f.next() % uint64(n)) }

func flanerie(ctx *sim.Context, atlas *tilemap.Atlas) {
	ecs.Each(ctx.World, func(id ecs.EntityID, f *Flaneur) {
		p := ecs.Get[core.Position](ctx.World, id)
		t := ecs.Get[core.Trajet](ctx.World, id)
		if p == nil || t == nil || len(t.Chemin) > 0 {
			return
		}
		if f.Pause > 0 {
			f.Pause -= ctx.Step.RealSeconds
			return
		}
		m, ok := atlas.Get(p.Carte)
		if !ok {
			return
		}
		// Quelques essais pour trouver une destination accessible.
		for range 5 {
			dest := tilemap.Cell{
				X: f.Origine.X + f.intn(2*f.Rayon+1) - f.Rayon,
				Y: f.Origine.Y + f.intn(2*f.Rayon+1) - f.Rayon,
			}
			path, ok := m.FindPath(p.Cell(), dest, 2000)
			if ok && len(path) > 0 {
				t.Chemin = path
				f.Trajets++
				break
			}
		}
		f.Pause = 2 + float64(f.intn(60))/10 // 2 à 8 secondes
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
			if a := ecs.Get[core.Apparence](ctx.World, id); a != nil {
				a.Variante = c.Stade
			}
			ctx.Log.Info("un arbre grandit", "nom", nomDe(ctx.World, id), "stade", c.Stade)
		}
		if c.Stade >= c.StadeMax {
			c.Progression = 0
		}
	})
}

func nomDe(w *ecs.World, id ecs.EntityID) string { return core.NameOf(w, id) }

// Describe renvoie une ligne lisible par entité, pour l'affichage de l'état.
func Describe(w *ecs.World) []string {
	var lines []string
	for _, id := range w.Entities() {
		s := fmt.Sprintf("#%d %s", id, nomDe(w, id))
		if j := ecs.Get[core.Joueur](w, id); j != nil {
			s += " (joueur)"
		}
		if p := ecs.Get[core.Position](w, id); p != nil {
			s += fmt.Sprintf(" — %s (%.2f ; %.2f)", p.Carte, p.X, p.Y)
		}
		if t := ecs.Get[core.Trajet](w, id); t != nil && len(t.Chemin) > 0 {
			s += fmt.Sprintf(" — en marche vers %s", t.Chemin[len(t.Chemin)-1])
		}
		if f := ecs.Get[Flaneur](w, id); f != nil {
			s += fmt.Sprintf(" — %d trajets", f.Trajets)
		}
		if b := ecs.Get[core.Bourse](w, id); b != nil {
			s += fmt.Sprintf(" — %d pièces", b.Solde)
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
