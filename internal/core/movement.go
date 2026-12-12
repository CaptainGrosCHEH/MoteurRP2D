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
// cases par seconde réelle. Direction (composantes -1, 0 ou 1) : quand le
// chemin est vide, l'entité continue case par case dans cette direction
// (marche au clavier) ; (0, 0) = arrêt.
type Trajet struct {
	Chemin    []tilemap.Cell `json:"chemin"`
	Vitesse   float64        `json:"vitesse"`
	Direction tilemap.Cell   `json:"direction"`
}

// Nom affiché d'une entité.
type Nom struct {
	Valeur string `json:"valeur"`
}

// Apparence : ce que le client doit dessiner (identifiant de sprite et
// variante, par exemple le stade de croissance d'un arbre).
type Apparence struct {
	Sprite   string `json:"sprite"`
	Variante int    `json:"variante"`
}

// Joueur : l'entité est le personnage d'un compte.
type Joueur struct {
	Compte string `json:"compte"`
}

// Connecte : le joueur est en ligne. Ce composant n'a pas de sens après
// un redémarrage ; le serveur réseau le retire de toutes les entités au
// démarrage.
type Connecte struct{}

// Register enregistre les composants du cœur.
func Register(w *ecs.World) error {
	for _, err := range []error{
		ecs.Register[Position](w, "core.position"),
		ecs.Register[Trajet](w, "core.trajet"),
		ecs.Register[Nom](w, "core.nom"),
		ecs.Register[Apparence](w, "core.apparence"),
		ecs.Register[Joueur](w, "core.joueur"),
		ecs.Register[Connecte](w, "core.connecte"),
		ecs.Register[Memoire](w, "core.memoire"),
		ecs.Register[MondeGlobal](w, "core.monde"),
		ecs.Register[Dialogue](w, "core.dialogue"),
		ecs.Register[DonneesModules](w, "core.donnees_modules"),
		ecs.Register[Inventaire](w, "core.inventaire"),
		ecs.Register[Equipement](w, "core.equipement"),
		ecs.Register[Conteneur](w, "core.conteneur"),
		ecs.Register[Bourse](w, "core.bourse"),
		ecs.Register[Propriete](w, "core.propriete"),
		ecs.Register[Titre](w, "core.titre"),
		ecs.Register[ObjetPose](w, "core.objet_pose"),
		ecs.Register[Document](w, "core.document"),
		ecs.Register[PNJService](w, "core.pnj_service"),
		ecs.Register[Ressource](w, "core.ressource"),
		ecs.Register[Culture](w, "core.culture"),
		ecs.Register[Animal](w, "core.animal"),
		ecs.Register[Vie](w, "core.vie"),
		ecs.Register[Effets](w, "core.effets"),
		ecs.Register[Recharges](w, "core.recharges"),
		ecs.Register[Monstre](w, "core.monstre"),
		ecs.Register[Mana](w, "core.mana"),
		ecs.Register[Grimoire](w, "core.grimoire"),
		ecs.Register[Boutique](w, "core.boutique"),
		ecs.Register[Guilde](w, "core.guilde"),
		ecs.Register[Membre](w, "core.membre"),
		ecs.Register[Muet](w, "core.muet"),
		ecs.Register[PNJ](w, "core.pnj"),
		ecs.Register[Exploits](w, "core.exploits"),
		ecs.Register[Niveau](w, "core.niveau"),
		ecs.Register[AuSol](w, "core.au_sol"),
		ecs.Register[Ciel](w, "core.ciel"),
	} {
		if err != nil {
			return err
		}
	}
	return nil
}

// NameOf renvoie le nom d'une entité, ou « #id ».
func NameOf(w *ecs.World, id ecs.EntityID) string {
	if n := ecs.Get[Nom](w, id); n != nil {
		return n.Valeur
	}
	return fmt.Sprintf("#%d", id)
}

// MovementSystem fait avancer les entités le long de leur trajet. Si la
// case suivante est devenue infranchissable (carte modifiée), le trajet est
// abandonné.
func MovementSystem(atlas *tilemap.Atlas) sim.System {
	return sim.SystemFunc{SystemName: "core.deplacement", Fn: func(ctx *sim.Context) {
		ecs.Each2(ctx.World, func(_ ecs.EntityID, p *Position, t *Trajet) {
			if len(t.Chemin) == 0 && t.Direction == (tilemap.Cell{}) {
				return
			}
			m, ok := atlas.Get(p.Carte)
			if !ok {
				t.Chemin = nil
				return
			}
			budget := t.Vitesse * ctx.Step.RealSeconds
			for budget > 0 {
				if len(t.Chemin) == 0 {
					next, ok := stepToward(m, p.Cell(), t.Direction)
					if !ok {
						break
					}
					t.Chemin = []tilemap.Cell{next}
				}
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

// stepToward renvoie la case voisine dans la direction d. En diagonale, si
// le passage est bloqué, l'entité glisse le long du mur (axe horizontal,
// puis vertical).
func stepToward(m *tilemap.Map, c, d tilemap.Cell) (tilemap.Cell, bool) {
	if d == (tilemap.Cell{}) {
		return c, false
	}
	try := func(dx, dy int) (tilemap.Cell, bool) {
		if dx == 0 && dy == 0 {
			return c, false
		}
		n := tilemap.Cell{X: c.X + dx, Y: c.Y + dy}
		if !m.Walkable(n) {
			return c, false
		}
		if dx != 0 && dy != 0 && (!m.Walkable(tilemap.Cell{X: c.X + dx, Y: c.Y}) || !m.Walkable(tilemap.Cell{X: c.X, Y: c.Y + dy})) {
			return c, false
		}
		return n, true
	}
	if n, ok := try(d.X, d.Y); ok {
		return n, true
	}
	if d.X != 0 && d.Y != 0 {
		if n, ok := try(d.X, 0); ok {
			return n, true
		}
		return try(0, d.Y)
	}
	return c, false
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
