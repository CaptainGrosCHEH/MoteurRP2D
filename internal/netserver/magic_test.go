package netserver_test

import (
	"testing"
	"time"

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/core"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/ecs"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/protocol"
)

func TestMagic(t *testing.T) {
	h := newHarness(t, "base", "alchimie", "bestiaire", "magie")
	c, me := h.play("Merlin", "brocel1", "Merlin")
	c.character(func(p map[string]any) bool { return p["mana"] == 50.0 && p["mana_max"] == 50.0 })
	cast := func(s string) { c.send(protocol.ClientMessage{Type: protocol.TypeLancer, Sort: s}) }
	use := func(item string) {
		c.t.Helper()
		var sac []any
		c.inv(func(s []any, _ map[string]any) bool { sac = s; return slotOf(s, item) >= 0 })
		c.item("utiliser", slotOf(sac, item))
	}

	// Sort inconnu.
	cast("magie.boule_feu")
	if e := c.next(protocol.TypeErreur); e["message"] != "sort inconnu" {
		t.Fatalf("%v", e)
	}

	// Apprendre par un parchemin (consommé), pas deux fois.
	h.give(me, "magie.parchemin_boule_feu", 2)
	use("magie.parchemin_boule_feu")
	c.notification("nouveau sort : 🔥 Boule de feu")
	c.character(func(p map[string]any) bool { s := p["sorts"].([]any); return len(s) == 1 && s[0] == "magie.boule_feu" })
	use("magie.parchemin_boule_feu")
	c.notification("vous connaissez déjà")
	c.inv(func(s []any, _ map[string]any) bool { return count(s, "magie.parchemin_boule_feu") == 1 })

	// Pas de cible à portée.
	cast("magie.boule_feu")
	c.notification("Aucune cible")

	// Un lapin à portée : la boule de feu le tue (8 dégâts ± 20 % ≥ 6 de vie).
	h.freezeMonster("bestiaire.lapin", 3, 2)
	c.walkTo(me, 3, 5)
	cast("magie.boule_feu")
	r := c.next(protocol.TypeSortLance)
	m := c.next(protocol.TypeCombat)
	if m["source"] != me || m["icone"] != "🔥" || m["mort"] != true { // le lapin le plus proche
		t.Fatalf("combat : %v", m)
	}
	if r["sort"] != "magie.boule_feu" || r["recharge_s"] != 2.0 {
		t.Fatalf("%v", r)
	}
	c.character(func(p map[string]any) bool { return p["mana"].(float64) >= 40 && p["mana"].(float64) < 42 })
	// Recharge : un second lancer immédiat ne part pas.
	h.freezeMonster("bestiaire.lapin", 3, 3)
	cast("magie.boule_feu")
	time.Sleep(200 * time.Millisecond)
	h.mu.Lock()
	mana := ecs.Get[core.Mana](h.world, ecs.EntityID(me)).Points
	h.mu.Unlock()
	if mana < 39 {
		t.Fatalf("le sort a été relancé pendant la recharge (mana %v)", mana)
	}

	// Sort sur soi : soin, et mana insuffisant.
	h.give(me, "magie.parchemin_soin", 1)
	use("magie.parchemin_soin")
	c.notification("nouveau sort")
	h.mu.Lock()
	ecs.Get[core.Vie](h.world, ecs.EntityID(me)).Points = 50
	ecs.Get[core.Mana](h.world, ecs.EntityID(me)).Points = 20
	h.mu.Unlock()
	cast("magie.soin")
	if m := c.next(protocol.TypeCombat); m["soin"] != 25.0 || m["cible"] != me {
		t.Fatalf("soin : %v", m)
	}
	c.character(func(p map[string]any) bool { return p["vie"] == 75.0 })
	h.mu.Lock()
	ecs.Get[core.Mana](h.world, ecs.EntityID(me)).Points = 5
	h.mu.Unlock()
	h.give(me, "magie.potion_mana", 1)
	use("magie.potion_mana")
	c.notification("+40 mana")
	c.character(func(p map[string]any) bool { return p["mana"].(float64) >= 45 })
}
