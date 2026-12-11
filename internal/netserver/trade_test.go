package netserver_test

import (
	"strings"
	"testing"

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/core"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/economy"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/ecs"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/gameplay"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/protocol"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/tilemap"
)

// trade attend un message « echange » dans l'état voulu.
func (c *client) trade(etat string) map[string]any {
	c.t.Helper()
	for range 30 {
		if m := c.next(protocol.TypeEchange); m["etat"] == etat {
			return m
		}
	}
	c.t.Fatalf("échange jamais dans l'état %q", etat)
	return nil
}

// tradeWhere attend un état d'échange qui vérifie cond (le dernier reçu
// compris).
func (c *client) tradeWhere(cond func(m map[string]any) bool) {
	c.t.Helper()
	if m, ok := c.latest[protocol.TypeEchange]; ok && cond(m) {
		return
	}
	for range 30 {
		if m := c.next(protocol.TypeEchange); cond(m) {
			return
		}
	}
	c.t.Fatalf("échange jamais conforme : %v", c.latest[protocol.TypeEchange])
}

func (h *harness) balance(id float64) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return economy.Balance(h.world, ecs.EntityID(id))
}

func TestTradeBetweenPlayers(t *testing.T) {
	h := newHarness(t, "base")
	a, ida := h.play("Arthur", "excalibur", "Arthur")
	b, idb := h.play("Gauvain", "graal456", "Gauvain")
	a.walkTo(ida, 20, 14)
	b.walkTo(idb, 21, 14)
	a.inv(func(sac []any, _ map[string]any) bool { return true })
	b.inv(func(sac []any, _ map[string]any) bool { return true })
	h.give(ida, "base.pomme", 5)
	h.give(idb, "base.graines", 4)
	var sacA, sacB []any
	a.inv(func(s []any, _ map[string]any) bool { sacA = s; return slotOf(s, "base.pomme") >= 0 })
	b.inv(func(s []any, _ map[string]any) bool { sacB = s; return slotOf(s, "base.graines") >= 0 })

	// Arthur propose, Gauvain accepte.
	op := func(c *client, o string, f ...func(*protocol.ClientMessage)) {
		m := protocol.ClientMessage{Type: protocol.TypeEchange, Operation: o}
		for _, x := range f {
			x(&m)
		}
		c.send(m)
	}
	a.send(protocol.ClientMessage{Type: protocol.TypeAction, Action: gameplay.ActionTrade,
		Cible: a.actionsWith(gameplay.ActionTrade, "Échanger avec Gauvain")})
	a.trade("attente")
	if m := b.trade("demande"); m["autre"].(map[string]any)["nom"] != "Arthur" {
		t.Fatalf("%v", m)
	}
	op(b, "accepter")
	a.trade("ouvert")

	// Offres : 3 pommes et 50 pièces contre 4 graines.
	op(a, "offrir", func(m *protocol.ClientMessage) { m.Case, m.Quantite = slotOf(sacA, "base.pomme"), 3 })
	op(a, "argent", func(m *protocol.ClientMessage) { m.Montant = 50 })
	op(b, "offrir", func(m *protocol.ClientMessage) { m.Case = slotOf(sacB, "base.graines") })
	b.tradeWhere(func(m map[string]any) bool {
		mien, sien := m["mien"].(map[string]any), m["sien"].(map[string]any)
		return len(mien["objets"].([]any)) == 1 && len(sien["objets"].([]any)) == 1 && sien["argent"] == 50.0
	})
	op(a, "valider")
	b.tradeWhere(func(m map[string]any) bool { return m["sien"].(map[string]any)["valide"] == true })
	// Une modification annule les validations.
	op(a, "argent", func(m *protocol.ClientMessage) { m.Montant = 40 })
	b.tradeWhere(func(m map[string]any) bool {
		s := m["sien"].(map[string]any)
		return s["argent"] == 40.0 && s["valide"] == false
	})
	op(b, "valider")
	op(a, "valider")
	if m := a.trade("ferme"); m["raison"] != "Échange conclu." {
		t.Fatalf("%v", m)
	}
	a.inv(func(s []any, _ map[string]any) bool {
		return count(s, "base.pomme") == 2 && count(s, "base.graines") == 4
	})
	b.inv(func(s []any, _ map[string]any) bool {
		return count(s, "base.pomme") == 3 && count(s, "base.graines") == 0
	})
	if ba, bb := h.balance(ida), h.balance(idb); ba != 160 || bb != 240 {
		t.Fatalf("soldes %d, %d", ba, bb)
	}

	// S'éloigner ferme l'échange.
	a.send(protocol.ClientMessage{Type: protocol.TypeAction, Action: gameplay.ActionTrade,
		Cible: a.actionsWith(gameplay.ActionTrade, "Échanger avec Gauvain")})
	b.trade("demande")
	b.walkTo(idb, 26, 14)
	if m := a.trade("ferme"); !strings.Contains(m["raison"].(string), "trop loin") {
		t.Fatalf("%v", m)
	}
}

func TestPlayerShop(t *testing.T) {
	h := newHarness(t, "base", "commerce")
	a, ida := h.play("Arthur", "excalibur", "Arthur")
	b, idb := h.play("Gauvain", "graal456", "Gauvain")
	a.inv(func(sac []any, _ map[string]any) bool { return true })
	// Un étal d'Arthur posé en (20 ; 13).
	h.mu.Lock()
	shop := h.world.NewEntity()
	ecs.Add(h.world, shop, core.At("village", tilemap.Cell{X: 20, Y: 13}))
	ecs.Add(h.world, shop, core.ObjetPose{Objet: "commerce.etal", PosePar: ecs.EntityID(ida)})
	ecs.Add(h.world, shop, core.Nom{Valeur: "Étal de marchand"})
	ecs.Add(h.world, shop, core.Apparence{Sprite: "objet:commerce.etal"})
	ecs.Add(h.world, shop, core.Boutique{})
	h.mu.Unlock()
	h.give(ida, "base.pomme", 5)
	var sac []any
	a.inv(func(s []any, _ map[string]any) bool { sac = s; return slotOf(s, "base.pomme") >= 0 })

	a.walkTo(ida, 20, 14)
	a.send(protocol.ClientMessage{Type: protocol.TypeAction, Action: gameplay.ActionShop,
		Cible: a.actionsWith(gameplay.ActionShop, "Gérer « Étal de marchand »")})
	if m := a.next(protocol.TypeBoutique); m["gerant"] != true {
		t.Fatalf("%v", m)
	}
	a.send(protocol.ClientMessage{Type: protocol.TypeBoutique, Operation: "ajouter", Case: slotOf(sac, "base.pomme"), Quantite: 3, Prix: 4})
	for {
		if m := a.next(protocol.TypeBoutique); len(m["articles"].([]any)) == 1 {
			break
		}
	}
	a.inv(func(s []any, _ map[string]any) bool { return count(s, "base.pomme") == 2 })

	// Gauvain achète deux pommes.
	b.walkTo(idb, 21, 14)
	b.send(protocol.ClientMessage{Type: protocol.TypeAction, Action: gameplay.ActionShop,
		Cible: b.actionsWith(gameplay.ActionShop, "Voir l'étal de Arthur")})
	if m := b.next(protocol.TypeBoutique); m["gerant"] != false || m["vendeur"] != "Arthur" {
		t.Fatalf("%v", m)
	}
	b.send(protocol.ClientMessage{Type: protocol.TypeBoutique, Operation: "acheter", Article: 0, Quantite: 2})
	b.notification("Acheté : 2 × Pomme pour 8 pièces")
	a.notification("Gauvain vous a acheté 2 × Pomme (8 pièces)")
	b.inv(func(s []any, _ map[string]any) bool { return count(s, "base.pomme") == 2 })
	if ba, bb := h.balance(ida), h.balance(idb); ba != 208 || bb != 192 {
		t.Fatalf("soldes %d, %d", ba, bb)
	}
	// Gauvain ne gère pas l'étal ; Arthur ne peut pas ramasser un étal garni.
	b.send(protocol.ClientMessage{Type: protocol.TypeBoutique, Operation: "retirer", Article: 0})
	if e := b.next(protocol.TypeErreur); !strings.Contains(e["message"].(string), "impossible") {
		t.Fatalf("%v", e)
	}
	a.send(protocol.ClientMessage{Type: protocol.TypeAction, Action: gameplay.ActionPickUp,
		Cible: a.actionsWith(gameplay.ActionPickUp, "Étal")})
	a.notification("Retirez d'abord")
	a.send(protocol.ClientMessage{Type: protocol.TypeBoutique, Operation: "retirer", Article: 0})
	a.inv(func(s []any, _ map[string]any) bool { return count(s, "base.pomme") == 3 })
}

func TestNoDeedInShopOrTrade(t *testing.T) {
	h := newHarness(t, "base", "commerce")
	a, ida := h.play("Arthur", "excalibur", "Arthur")
	b, idb := h.play("Gauvain", "graal456", "Gauvain")
	a.walkTo(ida, 20, 14)
	b.walkTo(idb, 21, 14)
	h.mu.Lock()
	ecs.Get[core.Inventaire](h.world, ecs.EntityID(ida)).Cases[0] = core.Pile{Objet: "core.bail", Quantite: 1, Ref: 99}
	h.mu.Unlock()
	a.send(protocol.ClientMessage{Type: protocol.TypeAction, Action: gameplay.ActionTrade,
		Cible: a.actionsWith(gameplay.ActionTrade, "Échanger avec Gauvain")})
	b.trade("demande")
	b.send(protocol.ClientMessage{Type: protocol.TypeEchange, Operation: "accepter"})
	a.trade("ouvert")
	a.send(protocol.ClientMessage{Type: protocol.TypeEchange, Operation: "offrir", Case: 0})
	if e := a.next(protocol.TypeErreur); !strings.Contains(e["message"].(string), "registre") {
		t.Fatalf("%v", e)
	}
}
