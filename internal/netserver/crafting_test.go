package netserver_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/core"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/ecs"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/gameplay"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/protocol"
)

func (c *client) walkTo(me float64, x, y int) {
	c.t.Helper()
	c.send(protocol.ClientMessage{Type: protocol.TypeDeplacer, X: x, Y: y})
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		e := find(c.next(protocol.TypeEtat)["entites"].([]any), me)
		if e["x"] == float64(x)+0.5 && e["y"] == float64(y)+0.5 {
			return
		}
	}
	c.t.Fatalf("(%d ; %d) jamais atteinte (position %v)", x, y, find(c.latest[protocol.TypeEtat]["entites"].([]any), me))
}

func (c *client) notification(contains string) {
	c.t.Helper()
	for range 20 {
		if n := c.next(protocol.TypeNotification); strings.Contains(n["texte"].(string), contains) {
			return
		}
	}
	c.t.Fatalf("notification %q jamais reçue", contains)
}

// recipe attend que la recette vérifie cond, et la renvoie.
func (c *client) recipe(id string, cond func(r map[string]any) bool) map[string]any {
	c.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	m, seen := c.latest[protocol.TypeRecettes]
	for time.Now().Before(deadline) {
		if !seen {
			m = c.next(protocol.TypeRecettes)
		}
		seen = false
		for _, r := range m["liste"].([]any) {
			if rm := r.(map[string]any); rm["id"] == id && cond(rm) {
				return rm
			}
		}
	}
	c.t.Fatalf("recette %s jamais conforme", id)
	return nil
}

// resources attend un message « ressources » dont la liste vérifie cond.
func (c *client) resources(cond func(ep []any) bool) {
	c.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	m, seen := c.latest[protocol.TypeRessources]
	for time.Now().Before(deadline) {
		if !seen {
			m = c.next(protocol.TypeRessources)
		}
		seen = false
		if m["carte"] == "village" && cond(m["epuisees"].([]any)) {
			return
		}
	}
	c.t.Fatalf("ressources jamais conformes : %v", m)
}

func count(sac []any, item string) float64 {
	n := 0.0
	for i := range sac {
		if o, q := pile(sac, i); o == item {
			n += q
		}
	}
	return n
}

func TestHarvestAndCraft(t *testing.T) {
	h := newHarness(t, "base", "artisanat")
	c, me := h.play("Perceval", "graal123", "Perceval")
	c.inv(func(sac []any, _ map[string]any) bool { return true })
	act := func(id, label string) {
		c.t.Helper()
		c.send(protocol.ClientMessage{Type: protocol.TypeAction, Action: id, Cible: c.actionsWith(id, label)})
	}

	// Branches mortes : à la main, 2 récoltes puis épuisées.
	c.walkTo(me, 3, 25)
	act(gameplay.ActionHarvest, "Ramasser « Branches mortes »")
	c.notification("+1 Bois")
	act(gameplay.ActionHarvest, "Ramasser « Branches mortes »")
	c.notification("+1 Bois")
	act(gameplay.ActionHarvest, "(épuisé)")
	c.notification("épuisé")
	c.resources(func(ep []any) bool { return slices.Contains(ep, any(18.0)) }) // Branches mortes : objet n° 18
	c.inv(func(sac []any, _ map[string]any) bool { return count(sac, "artisanat.bois") == 2 })

	// Repousse : on avance l'heure de repousse.
	h.mu.Lock()
	ecs.Each(h.world, func(_ ecs.EntityID, r *core.Ressource) { r.RepousseA = 1 })
	h.mu.Unlock()
	c.walkTo(me, 2, 25)
	c.actionsWith(gameplay.ActionHarvest, "Ramasser « Branches mortes »")
	c.resources(func(ep []any) bool { return !slices.Contains(ep, any(18.0)) })

	// Chêne : il faut une hache.
	c.walkTo(me, 5, 21)
	act(gameplay.ActionHarvest, "Couper « Chêne »")
	c.notification("Il vous faut")

	// Éboulis : de la pierre.
	c.walkTo(me, 2, 20)
	act(gameplay.ActionHarvest, "Éboulis")
	c.notification("+1 Pierre")

	// Établi : 4 bois + 1 pierre, il en manque.
	c.recipe("artisanat.etabli", func(r map[string]any) bool { return r["possible"] == false })
	c.send(protocol.ClientMessage{Type: protocol.TypeFabriquer, Recette: "artisanat.etabli"})
	c.notification("manque")
	h.give(me, "artisanat.bois", 3)
	c.recipe("artisanat.etabli", func(r map[string]any) bool { return r["possible"] == true })
	c.send(protocol.ClientMessage{Type: protocol.TypeFabriquer, Recette: "artisanat.etabli"})
	c.notification("Fabriqué : 1 × Établi")
	c.inv(func(sac []any, _ map[string]any) bool {
		return count(sac, "artisanat.etabli") == 1 && count(sac, "artisanat.bois") == 1 && count(sac, "artisanat.pierre") == 0
	})

	// Planches : il faut un établi à portée (l'établi communal).
	c.recipe("artisanat.planches", func(r map[string]any) bool { return r["poste_ok"] == false })
	c.send(protocol.ClientMessage{Type: protocol.TypeFabriquer, Recette: "artisanat.planches"})
	c.notification("poste")
	c.walkTo(me, 15, 16)
	c.actionsWith(gameplay.ActionWork, "Établi communal")
	for _, a := range c.latest[protocol.TypeActions]["liste"].([]any) {
		if am := a.(map[string]any); am["id"] == gameplay.ActionWork && am["poste"] != "poste:etabli" {
			t.Fatalf("poste de l'action : %v", am)
		}
	}
	c.recipe("artisanat.planches", func(r map[string]any) bool { return r["possible"] == true })
	c.send(protocol.ClientMessage{Type: protocol.TypeFabriquer, Recette: "artisanat.planches"})
	c.inv(func(sac []any, _ map[string]any) bool {
		return count(sac, "artisanat.planche") == 2 && count(sac, "artisanat.bois") == 0
	})

	// Clôture : n'importe quel bois (tag) : les planches conviennent.
	c.send(protocol.ClientMessage{Type: protocol.TypeFabriquer, Recette: "artisanat.cloture"})
	c.inv(func(sac []any, _ map[string]any) bool {
		return count(sac, "base.cloture") == 2 && count(sac, "artisanat.planche") == 0
	})

	// Recette inconnue.
	c.send(protocol.ClientMessage{Type: protocol.TypeFabriquer, Recette: "artisanat.licorne"})
	if e := c.next(protocol.TypeErreur); !strings.Contains(e["message"].(string), "inconnue") {
		t.Fatalf("erreur : %v", e)
	}
}
