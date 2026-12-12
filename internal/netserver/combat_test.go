package netserver_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/core"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/economy"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/ecs"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/gameplay"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/protocol"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/tilemap"
)

// freezeMonster place le premier monstre de l'espèce sur une case et
// l'immobilise ; renvoie son identifiant.
func (h *harness) freezeMonster(espece string, x, y int) ecs.EntityID {
	h.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		h.mu.Lock()
		var found ecs.EntityID
		ecs.Each(h.world, func(id ecs.EntityID, m *core.Monstre) {
			if m.Espece == espece && found == 0 {
				found = id
			}
		})
		if found != 0 {
			ecs.Get[core.Monstre](h.world, found).Pause = 1e6
			ecs.Get[core.Trajet](h.world, found).Chemin = nil
			*ecs.Get[core.Position](h.world, found) = core.At("village", tilemap.Cell{X: x, Y: y})
			h.mu.Unlock()
			return found
		}
		h.mu.Unlock()
		time.Sleep(50 * time.Millisecond)
	}
	h.t.Fatalf("aucun monstre %s", espece)
	return 0
}

func TestCombat(t *testing.T) {
	h := newHarness(t, "base", "bestiaire")
	c, me := h.play("Bohort", "graal123", "Bohort")
	c.inv(func(sac []any, _ map[string]any) bool { return true })

	// Un lapin (qui ne se défend pas) : on le frappe jusqu'à ce qu'il tombe.
	rabbit := h.freezeMonster("bestiaire.lapin", 3, 2)
	c.walkTo(me, 3, 3)
	target := c.actionsWith(gameplay.ActionAttack, "Attaquer « Lapin »")
	hits, dead := 0, false
	for !dead && hits < 20 {
		c.send(protocol.ClientMessage{Type: protocol.TypeAction, Action: gameplay.ActionAttack, Cible: target})
		m := c.next(protocol.TypeCombat)
		if m["source"] != me || m["cible"].(float64) != float64(rabbit) || m["degats"].(float64) < 1 {
			t.Fatalf("combat : %v", m)
		}
		dead = m["mort"] == true
		hits++
		time.Sleep(350 * time.Millisecond) // recharge du coup
	}
	if !dead || hits < 2 {
		t.Fatalf("lapin : %d coups, mort %v", hits, dead)
	}
	c.notification("Lapin est vaincu. Butin : 1 × Viande crue")
	c.inv(func(s []any, _ map[string]any) bool { return count(s, "bestiaire.viande") == 1 })
	h.mu.Lock()
	gone := !ecs.Has[core.Monstre](h.world, rabbit)
	h.mu.Unlock()
	if !gone {
		t.Fatal("le lapin est toujours là")
	}
	// Trop tôt pour qu'il soit remplacé : deux lapins seulement.
	h.mu.Lock()
	n := 0
	ecs.Each(h.world, func(_ ecs.EntityID, m *core.Monstre) {
		if m.Espece == "bestiaire.lapin" {
			n++
		}
	})
	h.mu.Unlock()
	if n != 2 {
		t.Fatalf("%d lapins", n)
	}
	// Un peu d'expérience.
	c.waitType(protocol.TypePersonnage, func(m map[string]any) bool { return m["xp"] == 1.0 && m["niveau"] == 1.0 && m["xp_suivant"] == 20.0 })

	// Choisir sa cible : elle passe en tête des actions ; tombée, elle est oubliée.
	var two []ecs.EntityID
	h.mu.Lock()
	ecs.Each(h.world, func(id ecs.EntityID, m *core.Monstre) {
		if m.Espece == "bestiaire.lapin" && len(two) < 2 {
			two = append(two, id)
			m.Pause = 1e6
			ecs.Get[core.Trajet](h.world, id).Chemin = nil
			*ecs.Get[core.Position](h.world, id) = core.At("village", tilemap.Cell{X: 2 + 2*(len(two)-1), Y: 2})
		}
	})
	h.mu.Unlock()
	if len(two) != 2 {
		t.Fatal("deux lapins attendus")
	}
	for _, want := range two {
		c.send(protocol.ClientMessage{Type: protocol.TypeCibler, Cible: fmt.Sprintf("entite:%d", want)})
		if m := c.next(protocol.TypeCible); m["entite"].(float64) != float64(want) {
			t.Fatalf("cible : %v", m)
		}
		deadline := time.Now().Add(3 * time.Second)
		m := c.latest[protocol.TypeActions]
		for {
			if l, _ := m["liste"].([]any); len(l) > 0 && l[0].(map[string]any)["cible"] == fmt.Sprintf("entite:%d", want) {
				break
			}
			m = c.next(protocol.TypeActions)
			if time.Now().After(deadline) {
				t.Fatalf("la cible %d n'est pas en tête des actions", want)
			}
		}
	}
	c.send(protocol.ClientMessage{Type: protocol.TypeCibler, Cible: "entite:999999"})
	if m := c.next(protocol.TypeCible); m["entite"] != 0.0 {
		t.Fatalf("cible inconnue acceptée : %v", m)
	}
	c.send(protocol.ClientMessage{Type: protocol.TypeCibler, Cible: fmt.Sprintf("entite:%d", two[1])})
	c.next(protocol.TypeCible)
	h.mu.Lock()
	w := h.world
	w.Destroy(two[1])
	h.mu.Unlock()
	if m := c.next(protocol.TypeCible); m["entite"] != 0.0 {
		t.Fatalf("cible disparue non oubliée : %v", m)
	}

	// Un loup (agressif) : il attaque un personnage affaibli, qui tombe et
	// se réveille au village en perdant 10 % de son argent.
	h.freezeMonster("bestiaire.loup", 30, 26)
	h.mu.Lock()
	ecs.Get[core.Vie](h.world, ecs.EntityID(me)).Points = 3
	h.mu.Unlock()
	c.walkTo(me, 30, 20)
	// On s'approche sans attendre d'arriver : le loup peut frapper en chemin.
	c.send(protocol.ClientMessage{Type: protocol.TypeDeplacer, X: 30, Y: 23})
	c.notification("Vaincu par Loup")
	c.waitEtat(func(ents []any) bool { e := find(ents, me); return e["x"] == 20.5 && e["y"] == 15.5 })
	h.mu.Lock()
	life := ecs.Get[core.Vie](h.world, ecs.EntityID(me)).Points
	money := economy.Balance(h.world, ecs.EntityID(me))
	h.mu.Unlock()
	if life != 50 || money != 180 {
		t.Fatalf("après la chute : vie %v, argent %d", life, money)
	}
	if !strings.Contains(c.latest[protocol.TypeNotification]["texte"].(string), "perdu 20 pièces") {
		t.Fatalf("%v", c.latest[protocol.TypeNotification])
	}
	h.mu.Lock()
	x := *ecs.Get[core.Exploits](h.world, ecs.EntityID(me))
	h.mu.Unlock()
	if x.MonstresTues != 1 || x.Defaites != 1 {
		t.Fatalf("exploits : %+v", x)
	}
	// Le classement public des chasseurs le montre (mis à jour chaque seconde).
	h.publicWait("/api/v1/classements/chasseurs", func(v any) bool {
		e := v.(map[string]any)["entrees"].([]any)
		return len(e) == 1 && e[0].(map[string]any)["nom"] == "Bohort"
	})
}
