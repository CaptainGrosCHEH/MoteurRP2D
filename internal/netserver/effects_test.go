package netserver_test

import (
	"testing"
	"time"

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/core"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/ecs"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/gameplay"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/protocol"
)

// character attend un message « personnage » qui vérifie cond.
func (c *client) character(cond func(p map[string]any) bool) map[string]any {
	c.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	m, seen := c.latest[protocol.TypePersonnage]
	for time.Now().Before(deadline) {
		if !seen {
			m = c.next(protocol.TypePersonnage)
		}
		seen = false
		if cond(m) {
			return m
		}
	}
	c.t.Fatalf("personnage jamais conforme : %v", m)
	return nil
}

func stat(p map[string]any, k string) float64 {
	return p["caracteristiques"].(map[string]any)[k].(float64)
}

func hasEffect(p map[string]any, id string) bool {
	for _, e := range p["effets"].([]any) {
		if e.(map[string]any)["id"] == id {
			return true
		}
	}
	return false
}

func TestEquipmentAndEffects(t *testing.T) {
	h := newHarness(t, "base", "artisanat", "alchimie", "equipement")
	c, me := h.play("Galaad", "graal999", "Galaad")
	c.character(func(p map[string]any) bool {
		return p["vie"] == 100.0 && p["vie_max"] == 100.0 && stat(p, "vitesse") == 1
	})
	use := func(item string) {
		c.t.Helper()
		var sac []any
		c.inv(func(s []any, _ map[string]any) bool { sac = s; return slotOf(s, item) >= 0 })
		c.item("utiliser", slotOf(sac, item))
	}
	equip := func(item string) {
		c.t.Helper()
		var sac []any
		c.inv(func(s []any, _ map[string]any) bool { sac = s; return slotOf(s, item) >= 0 })
		c.item("equiper", slotOf(sac, item))
	}

	// Équipement : l'amulette augmente la vie maximale.
	h.give(me, "equipement.amulette", 1)
	equip("equipement.amulette")
	c.character(func(p map[string]any) bool { return p["vie_max"] == 125.0 && p["vie"] == 100.0 })

	// Champignon cru : dégâts et poison (vie qui baisse, marche ralentie).
	h.give(me, "alchimie.champignon", 1)
	use("alchimie.champignon")
	c.notification("Empoisonnement")
	c.character(func(p map[string]any) bool {
		return hasEffect(p, "alchimie.poison") && stat(p, "vitesse") == 0.8 && p["vie"].(float64) <= 95
	})
	h.mu.Lock()
	before := ecs.Get[core.Vie](h.world, ecs.EntityID(me)).Points
	speed := ecs.Get[core.Trajet](h.world, ecs.EntityID(me)).Vitesse
	h.mu.Unlock()
	if speed != 3.2 {
		t.Fatalf("vitesse de marche empoisonné : %v", speed)
	}
	time.Sleep(500 * time.Millisecond)
	h.mu.Lock()
	after := ecs.Get[core.Vie](h.world, ecs.EntityID(me)).Points
	h.mu.Unlock()
	if after >= before {
		t.Fatalf("le poison ne fait rien : %v → %v", before, after)
	}

	// Antidote : retire le poison, lance la régénération.
	h.give(me, "alchimie.antidote", 1)
	use("alchimie.antidote")
	c.notification("fin de « Empoisonnement »")
	c.character(func(p map[string]any) bool {
		return !hasEffect(p, "alchimie.poison") && hasEffect(p, "alchimie.regeneration") && stat(p, "vitesse") == 1
	})

	// Potion de soin, puis recharge.
	h.give(me, "alchimie.potion_soin", 2)
	use("alchimie.potion_soin")
	c.notification("+40 vie")
	c.character(func(p map[string]any) bool { return p["vie"] == 125.0 })
	use("alchimie.potion_soin")
	c.notification("pas encore")
	c.inv(func(s []any, _ map[string]any) bool { return count(s, "alchimie.potion_soin") == 1 })

	// Fin d'un effet.
	h.mu.Lock()
	for i := range ecs.Get[core.Effets](h.world, ecs.EntityID(me)).Actifs {
		ecs.Get[core.Effets](h.world, ecs.EntityID(me)).Actifs[i].Fin = 1
	}
	h.mu.Unlock()
	c.notification("se dissipe")

	// Gants de cueilleur : une branche de plus à chaque récolte.
	h.give(me, "equipement.gants", 1)
	equip("equipement.gants")
	c.character(func(p map[string]any) bool { return stat(p, "recolte") == 1 })
	c.walkTo(me, 3, 25)
	c.send(protocol.ClientMessage{Type: protocol.TypeAction, Action: gameplay.ActionHarvest,
		Cible: c.actionsWith(gameplay.ActionHarvest, "Branches mortes")})
	c.notification("+2 Bois")
}
