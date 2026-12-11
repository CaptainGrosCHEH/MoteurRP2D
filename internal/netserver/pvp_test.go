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

func hasAction(m map[string]any, id, label string) bool {
	for _, a := range m["liste"].([]any) {
		am := a.(map[string]any)
		if am["id"] == id && strings.Contains(am["libelle"].(string), label) {
			return true
		}
	}
	return false
}

func TestPvPAndGroupShare(t *testing.T) {
	h := newHarness(t, "base", "bestiaire")
	a, ida := h.play("Arthur", "excalibur", "Arthur")
	b, idb := h.play("Gauvain", "graal456", "Gauvain")
	place := func(id float64, x, y int) {
		h.mu.Lock()
		*ecs.Get[core.Position](h.world, ecs.EntityID(id)) = core.At("village", tilemap.Cell{X: x, Y: y})
		h.mu.Unlock()
	}
	// Hors de l'arène : pas d'attaque entre joueurs.
	place(ida, 12, 20)
	place(idb, 13, 20)
	a.waitType(protocol.TypeActions, func(m map[string]any) bool { return hasAction(m, gameplay.ActionTrade, "Gauvain") })
	if m := a.latest[protocol.TypeActions]; hasAction(m, gameplay.ActionAttack, "Gauvain") {
		t.Fatal("attaque proposée hors de l'arène")
	}
	// Dans l'arène (2..7, 22..25) : on prévient, l'attaque est proposée.
	place(ida, 3, 23)
	place(idb, 4, 23)
	a.notification("Zone de combat")
	cible := a.actionsWith(gameplay.ActionAttack, "Attaquer « Gauvain »")
	h.mu.Lock()
	ecs.Get[core.Vie](h.world, ecs.EntityID(idb)).Points = 1
	h.mu.Unlock()
	a.send(protocol.ClientMessage{Type: protocol.TypeAction, Action: gameplay.ActionAttack, Cible: cible})
	a.notification("Vous avez vaincu Gauvain et prenez 20 pièces")
	b.notification("Vaincu par Arthur")
	h.mu.Lock()
	ma, mb := economy.Balance(h.world, ecs.EntityID(ida)), economy.Balance(h.world, ecs.EntityID(idb))
	wins := ecs.Get[core.Exploits](h.world, ecs.EntityID(ida)).VictoiresJcJ
	h.mu.Unlock()
	if ma != 220 || mb != 180 || wins != 1 {
		t.Fatalf("argent %d / %d, victoires %d", ma, mb, wins)
	}

	// En groupe : plus d'attaque entre eux, butin et expérience partagés.
	place(idb, 4, 23)
	a.send(protocol.ClientMessage{Type: protocol.TypeAction, Action: gameplay.ActionInviteGroup,
		Cible: a.actionsWith(gameplay.ActionInviteGroup, "Inviter Gauvain")})
	b.next(protocol.TypeInvitation)
	b.send(protocol.ClientMessage{Type: protocol.TypeGroupe, Operation: "accepter"})
	a.waitType(protocol.TypeGroupe, func(m map[string]any) bool { return len(m["membres"].([]any)) == 2 })
	a.waitType(protocol.TypeActions, func(m map[string]any) bool {
		return hasAction(m, gameplay.ActionTrade, "Gauvain") && !hasAction(m, gameplay.ActionAttack, "Gauvain")
	})
	a.send(protocol.ClientMessage{Type: protocol.TypeCibler, Cible: fmt.Sprintf("entite:%d", int(idb))})
	a.next(protocol.TypeCible)

	// Un loup (3 pièces, 13 XP) abattu par Arthur, Gauvain à côté.
	wolf := h.freezeMonster("bestiaire.loup", 2, 3)
	place(ida, 3, 3)
	place(idb, 4, 3)
	h.mu.Lock()
	ecs.Get[core.Vie](h.world, wolf).Points = 1
	h.mu.Unlock()
	time.Sleep(300 * time.Millisecond)
	a.send(protocol.ClientMessage{Type: protocol.TypeAction, Action: gameplay.ActionAttack,
		Cible: a.actionsWith(gameplay.ActionAttack, "Attaquer « Loup »")})
	b.notification("Loup est vaincu par Arthur")
	h.mu.Lock()
	xa := ecs.Get[core.Niveau](h.world, ecs.EntityID(ida)).XP
	xb := ecs.Get[core.Niveau](h.world, ecs.EntityID(idb)).XP
	ma2, mb2 := economy.Balance(h.world, ecs.EntityID(ida)), economy.Balance(h.world, ecs.EntityID(idb))
	h.mu.Unlock()
	// 13 XP de base à deux (+10 %) : 7 chacun (le loup est niveau 3, eux 1 : +30 % → 17 → 9).
	if xa != xb || xa < 7 {
		t.Fatalf("expérience partagée : %d / %d", xa, xb)
	}
	if ma2-ma != 2 || mb2-mb != 1 {
		t.Fatalf("argent partagé : +%d / +%d", ma2-ma, mb2-mb)
	}
}
