package gameplay

import (
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/core"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/ecs"
)

// exploit met à jour les compteurs d'un personnage joueur.
func exploit(w *ecs.World, id ecs.EntityID, fn func(*core.Exploits)) {
	if !ecs.Has[core.Joueur](w, id) {
		return
	}
	if !ecs.Has[core.Exploits](w, id) {
		ecs.Add(w, id, core.Exploits{})
	}
	fn(ecs.Get[core.Exploits](w, id))
}
