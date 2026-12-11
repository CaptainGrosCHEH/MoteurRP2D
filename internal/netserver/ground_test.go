package netserver_test

import (
	"testing"
	"time"

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/core"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/ecs"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/gameplay"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/protocol"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/sim"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/tilemap"
)

func findSprite(ents []any, sprite string) map[string]any {
	for _, e := range ents {
		if m := e.(map[string]any); m["sprite"] == sprite {
			return m
		}
	}
	return nil
}

func TestGroundItemsAndDynamicObstacles(t *testing.T) {
	h := newHarness(t, "base", "artisanat")
	a, ida := h.play("Arthur", "excalibur", "Arthur")
	b, idb := h.play("Gauvain", "graal456", "Gauvain")
	h.mu.Lock()
	if err := h.game.AdminGive(&sim.Context{World: h.world, Clock: h.loop.Clock()}, ecs.EntityID(ida), "base.pomme", 3, 0, "test"); err != nil {
		h.mu.Unlock()
		t.Fatal(err)
	}
	h.mu.Unlock()
	a.inv(func(s []any, _ map[string]any) bool { return count(s, "base.pomme") == 3 })
	sac := a.latest[protocol.TypeInventaire]["sac"].([]any)

	// Jeter deux pommes : elles restent au sol, à ses pieds.
	a.send(protocol.ClientMessage{Type: protocol.TypeObjet, Operation: "jeter", Case: slotOf(sac, "base.pomme"), Quantite: 2})
	a.inv(func(s []any, _ map[string]any) bool { return count(s, "base.pomme") == 1 })
	b.waitEtat(func(ents []any) bool {
		g := findSprite(ents, "objet:base.pomme")
		return g != nil && g["nom"] == "Pomme ×2"
	})
	// Gauvain, à côté, les ramasse.
	b.send(protocol.ClientMessage{Type: protocol.TypeAction, Action: gameplay.ActionPickUp, Cible: b.actionsWith(gameplay.ActionPickUp, "Pomme ×2")})
	b.notification("Vous ramassez 2 × Pomme")
	b.inv(func(s []any, _ map[string]any) bool { return count(s, "base.pomme") == 2 })
	b.waitEtat(func(ents []any) bool { return findSprite(ents, "objet:base.pomme") == nil })
	_ = idb

	// Un objet au sol finit par disparaître.
	a.send(protocol.ClientMessage{Type: protocol.TypeObjet, Operation: "jeter", Case: slotOf(a.latest[protocol.TypeInventaire]["sac"].([]any), "base.pomme"), Quantite: 1})
	a.waitEtat(func(ents []any) bool { return findSprite(ents, "objet:base.pomme") != nil })
	h.mu.Lock()
	ecs.Each(h.world, func(_ ecs.EntityID, g *core.AuSol) { g.Expire = 1 })
	h.mu.Unlock()
	a.waitEtat(func(ents []any) bool { return findSprite(ents, "objet:base.pomme") == nil })

	// Le chêne (bloquant) abattu laisse passer ; repoussé, il bloque.
	oak := tilemap.Cell{X: 5, Y: 22}
	walk := func() bool {
		h.mu.Lock()
		defer h.mu.Unlock()
		m, _ := h.atlasMap("village")
		return m.Walkable(oak)
	}
	if walk() {
		t.Fatal("le chêne devrait bloquer")
	}
	h.mu.Lock()
	state := h.world.NewEntity()
	ecs.Add(h.world, state, core.Ressource{Carte: "village", Objet: 15, Stock: 0, RepousseA: 1 << 60})
	h.mu.Unlock()
	waitFor(t, walk, "souche franchissable")
	h.mu.Lock()
	ecs.Get[core.Ressource](h.world, state).Stock = 3
	h.mu.Unlock()
	waitFor(t, func() bool { return !walk() }, "arbre repoussé bloquant")
	time.Sleep(10 * time.Millisecond)
}
