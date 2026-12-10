package netserver_test

import (
	"strings"
	"testing"
	"time"

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/core"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/ecs"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/gameplay"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/protocol"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/tilemap"
)

// entityAt attend une entité de sprite donné sur la case (x, y) et renvoie
// son identifiant.
func (c *client) entityAt(sprite string, x, y int) float64 {
	c.t.Helper()
	var id float64
	c.waitEtat(func(ents []any) bool {
		for _, e := range ents {
			if em := e.(map[string]any); em["sprite"] == sprite && em["x"] == float64(x)+0.5 && em["y"] == float64(y)+0.5 {
				id = em["id"].(float64)
				return true
			}
		}
		return false
	})
	return id
}

func (c *client) noAction(id, label string) {
	c.t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		found := false
		for _, a := range c.next(protocol.TypeActions)["liste"].([]any) {
			am := a.(map[string]any)
			if am["id"] == id && strings.Contains(am["libelle"].(string), label) {
				found = true
			}
		}
		if !found {
			return
		}
	}
	c.t.Fatalf("action %s %q toujours proposée", id, label)
}

func TestFarmAndBreeding(t *testing.T) {
	h := newHarness(t, "base", "ferme")
	c, me := h.play("Lancelot", "lac12345", "Lancelot")
	c.inv(func(sac []any, _ map[string]any) bool { return true })
	act := func(id, label string) {
		c.t.Helper()
		c.send(protocol.ClientMessage{Type: protocol.TypeAction, Action: id, Cible: c.actionsWith(id, label)})
	}

	// Acheter le champ de l'est (terrain agricole).
	c.walkTo(me, 27, 18)
	act(gameplay.ActionBuy, "Champ de l'est")
	c.confirmYes("150 pièces")

	h.give(me, "ferme.graines_carotte", 2)
	h.give(me, "ferme.poule", 1)
	h.give(me, "ferme.grain", 3)
	var sac []any
	c.inv(func(s []any, _ map[string]any) bool { sac = s; return slotOf(s, "ferme.grain") >= 0 })

	// Semer : une culture (pas un objet posé), qui a soif.
	c.item("poser", slotOf(sac, "ferme.graines_carotte"), func(m *protocol.ClientMessage) { m.X, m.Y = 28, 18 })
	crop := c.entityAt("icone:🌱", 28, 18)
	act(gameplay.ActionWater, "Carottes")
	c.notification("Il vous faut")
	h.give(me, "ferme.arrosoir", 1)
	act(gameplay.ActionWater, "Carottes")
	c.notification("Arrosé")
	c.noAction(gameplay.ActionWater, "Carottes")
	c.actionsWith(gameplay.ActionUproot, "Arracher « Carottes »")

	// Une seconde culture, non arrosée, ne pousse pas.
	c.inv(func(s []any, _ map[string]any) bool { sac = s; return true })
	c.item("poser", slotOf(sac, "ferme.graines_carotte"), func(m *protocol.ClientMessage) { m.X, m.Y = 28, 19 })
	dry := c.entityAt("icone:🌱", 28, 19)
	time.Sleep(500 * time.Millisecond)
	h.mu.Lock()
	wet, notWet := ecs.Get[core.Culture](h.world, ecs.EntityID(crop)).Croissance, ecs.Get[core.Culture](h.world, ecs.EntityID(dry)).Croissance
	// La première arrive à maturité.
	ecs.Get[core.Culture](h.world, ecs.EntityID(crop)).Croissance = 12
	h.mu.Unlock()
	if wet <= 0 || notWet != 0 {
		t.Fatalf("croissance : arrosée %v, non arrosée %v", wet, notWet)
	}
	c.entityAt("icone:🥕", 28, 18)
	act(gameplay.ActionReap, "Récolter « Carottes »")
	c.notification("Récolte : 3 × Carotte et 1 × Graines de carotte")
	c.inv(func(s []any, _ map[string]any) bool {
		return count(s, "ferme.carotte") == 3 && count(s, "ferme.graines_carotte") == 1
	})
	act(gameplay.ActionUproot, "Arracher « Carottes » (0 %)")
	c.notification("arrachée")

	// Poule : installer, nourrir, collecter, reprendre.
	c.inv(func(s []any, _ map[string]any) bool { sac = s; return true })
	c.item("poser", slotOf(sac, "ferme.poule"), func(m *protocol.ClientMessage) { m.X, m.Y = 28, 17 })
	if e := c.next(protocol.TypeErreur); !strings.Contains(e["message"].(string), "propriété") {
		t.Fatalf("poule hors du champ : %v", e)
	}
	c.item("poser", slotOf(sac, "ferme.poule"), func(m *protocol.ClientMessage) { m.X, m.Y = 27, 19 })
	hen := c.entityAt("icone:🐔", 27, 19)
	act(gameplay.ActionFeed, "Poule")
	c.notification("Poule mange : Grain")
	c.noAction(gameplay.ActionFeed, "Poule")
	h.mu.Lock()
	ecs.Get[core.Animal](h.world, ecs.EntityID(hen)).Progression = 7.99
	h.mu.Unlock()
	act(gameplay.ActionCollect, "Œuf × 1")
	c.notification("+1 Œuf")
	c.inv(func(s []any, _ map[string]any) bool {
		return count(s, "ferme.oeuf") == 1 && count(s, "ferme.grain") == 2
	})

	// La poule se promène sans quitter le champ (27–33 ; 18–23).
	c.waitEtat(func(ents []any) bool {
		e := find(ents, hen)
		x, y := e["x"].(float64), e["y"].(float64)
		if x < 27 || x > 34 || y < 18 || y > 24 {
			t.Fatalf("poule sortie du champ : %v ; %v", x, y)
		}
		return x != 27.5 || y != 19.5
	})
	// On l'immobilise à côté du joueur pour la reprendre.
	h.mu.Lock()
	ecs.Get[core.Animal](h.world, ecs.EntityID(hen)).Pause = 1e6
	ecs.Get[core.Trajet](h.world, ecs.EntityID(hen)).Chemin = nil
	*ecs.Get[core.Position](h.world, ecs.EntityID(hen)) = core.At("village", tilemap.Cell{X: 30, Y: 19})
	h.mu.Unlock()
	c.walkTo(me, 29, 19)
	act(gameplay.ActionTakeBack, "Poule")
	c.inv(func(s []any, _ map[string]any) bool { return count(s, "ferme.poule") == 1 })
}
