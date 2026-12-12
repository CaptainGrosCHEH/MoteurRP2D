package netserver_test

import (
	"testing"

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/core"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/ecs"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/gameplay"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/protocol"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/tilemap"
)

func TestDungeon(t *testing.T) {
	h := newHarness(t, "base", "donjon")
	a, ida := h.play("Arthur", "excalibur", "Arthur")
	b, idb := h.play("Gauvain", "graal456", "Gauvain")
	place := func(id float64, carte string, x, y int) {
		h.mu.Lock()
		*ecs.Get[core.Position](h.world, ecs.EntityID(id)) = core.At(carte, tilemap.Cell{X: x, Y: y})
		h.mu.Unlock()
	}
	// Entrée gardée : niveau 3.
	place(ida, "village", 37, 17)
	door := a.actionsWith(gameplay.ActionPass, "Entrée de la crypte")
	a.send(protocol.ClientMessage{Type: protocol.TypeAction, Action: gameplay.ActionPass, Cible: door})
	a.notification("il faut être niveau 3")
	h.mu.Lock()
	for _, id := range []float64{ida, idb} {
		ecs.Get[core.Niveau](h.world, ecs.EntityID(id)).Valeur = 3
	}
	h.mu.Unlock()
	a.send(protocol.ClientMessage{Type: protocol.TypeAction, Action: gameplay.ActionPass, Cible: door})
	a.waitEtat(func(ents []any) bool { e := find(ents, ida); return e != nil && e["x"] == 3.5 && e["y"] == 16.5 })
	if m := a.latest[protocol.TypeCarte]; m["nom"] != "crypte" {
		t.Fatalf("%v", m)
	}

	// Trésor personnel : chacun le sien.
	place(ida, "crypte", 26, 1)
	place(idb, "crypte", 27, 2)
	open := func(c *client) map[string]any {
		c.send(protocol.ClientMessage{Type: protocol.TypeAction, Action: gameplay.ActionOpen, Cible: c.actionsWith(gameplay.ActionOpen, "Trésor d'Aldebert")})
		return c.next(protocol.TypeConteneur)
	}
	ca := open(a)
	if count(ca["cases"].([]any), "donjon.elixir") != 2 {
		t.Fatalf("%v", ca)
	}
	a.send(protocol.ClientMessage{Type: protocol.TypeObjet, Operation: "prendre", Case: slotOf(ca["cases"].([]any), "donjon.elixir")})
	a.waitType(protocol.TypeConteneur, func(m map[string]any) bool { return count(m["cases"].([]any), "donjon.elixir") == 0 })
	if cb := open(b); count(cb["cases"].([]any), "donjon.elixir") != 2 {
		t.Fatalf("le coffre de Gauvain devrait être plein : %v", cb)
	}
	// Un jour plus tard, il se remplit de nouveau.
	h.mu.Lock()
	ecs.Each(h.world, func(_ ecs.EntityID, c *core.Conteneur) {
		if c.Titulaire == ecs.EntityID(ida) {
			c.Rempli -= 25 * 3600 * 1000
		}
	})
	h.mu.Unlock()
	a.send(protocol.ClientMessage{Type: protocol.TypeObjet, Operation: "fermer_conteneur"})
	a.next(protocol.TypeConteneurFerme)
	if ca := open(a); count(ca["cases"].([]any), "donjon.elixir") != 2 {
		t.Fatalf("pas de réapprovisionnement : %v", ca)
	}

	// La Liche : sa chute est annoncée à toute la crypte.
	h.mu.Lock()
	var lich ecs.EntityID
	ecs.Each(h.world, func(id ecs.EntityID, m *core.Monstre) {
		if m.Espece == "donjon.liche" {
			lich = id
			m.Pause = 1e6
			m.Cible = 0
			ecs.Get[core.Trajet](h.world, id).Chemin = nil
			*ecs.Get[core.Position](h.world, id) = core.At("crypte", tilemap.Cell{X: 24, Y: 6})
			ecs.Get[core.Vie](h.world, id).Points = 1
		}
	})
	h.mu.Unlock()
	if lich == 0 {
		t.Fatal("pas de liche")
	}
	place(ida, "crypte", 24, 7)
	a.send(protocol.ClientMessage{Type: protocol.TypeAction, Action: gameplay.ActionAttack, Cible: a.actionsWith(gameplay.ActionAttack, "La Liche")})
	b.notification("La Liche tombe sous les coups de Arthur")
}
