package netserver_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/core"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/ecs"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/gameplay"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/protocol"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/sim"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/tilemap"
)

func TestBankAndGuildVault(t *testing.T) {
	h := newHarness(t, "base")
	a, ida := h.play("Arthur", "excalibur", "Arthur")
	b, idb := h.play("Gauvain", "graal456", "Gauvain")
	h.mu.Lock()
	ctx := &sim.Context{World: h.world, Clock: h.loop.Clock()}
	h.game.AdminGive(ctx, ecs.EntityID(ida), "base.pomme", 3, 0, "test")
	h.game.AdminGive(ctx, ecs.EntityID(idb), "base.pomme", 3, 0, "test")
	for _, id := range []float64{ida, idb} {
		*ecs.Get[core.Position](h.world, ecs.EntityID(id)) = core.At("village", tilemap.Cell{X: 17, Y: 14})
	}
	h.mu.Unlock()
	a.inv(func(s []any, _ map[string]any) bool { return count(s, "base.pomme") == 3 })

	// Compte personnel : argent et objets.
	a.send(protocol.ClientMessage{Type: protocol.TypeAction, Action: gameplay.ActionBank, Cible: a.actionsWith(gameplay.ActionBank, "Mon compte")})
	if m := a.next(protocol.TypeConteneur); m["banque"] != true || m["nom"] != "Compte de Arthur" || m["retrait"] != true {
		t.Fatalf("%v", m)
	}
	a.send(protocol.ClientMessage{Type: protocol.TypeObjet, Operation: "deposer_argent", Quantite: 50})
	a.waitType(protocol.TypeConteneur, func(m map[string]any) bool { return m["argent"] == 50.0 })
	if h.balance(ida) != 150 {
		t.Fatalf("solde %d", h.balance(ida))
	}
	a.send(protocol.ClientMessage{Type: protocol.TypeObjet, Operation: "deposer_argent", Quantite: 1000})
	a.waitType(protocol.TypeErreur, func(m map[string]any) bool { return strings.Contains(m["message"].(string), "pas 1000") })
	sac := a.latest[protocol.TypeInventaire]["sac"].([]any)
	a.send(protocol.ClientMessage{Type: protocol.TypeObjet, Operation: "deposer", Case: slotOf(sac, "base.pomme")})
	a.waitType(protocol.TypeConteneur, func(m map[string]any) bool { return count(m["cases"].([]any), "base.pomme") == 3 })
	a.send(protocol.ClientMessage{Type: protocol.TypeObjet, Operation: "retirer_argent", Quantite: 20})
	a.waitType(protocol.TypeConteneur, func(m map[string]any) bool { return m["argent"] == 30.0 })

	// Gauvain a son propre compte, vide.
	b.send(protocol.ClientMessage{Type: protocol.TypeAction, Action: gameplay.ActionBank, Cible: b.actionsWith(gameplay.ActionBank, "Mon compte")})
	if m := b.next(protocol.TypeConteneur); m["nom"] != "Compte de Gauvain" || m["argent"] != nil {
		t.Fatalf("%v", m)
	}

	// Coffre de guilde : tout membre dépose, seuls chef et officiers retirent.
	a.send(protocol.ClientMessage{Type: protocol.TypeGuilde, Operation: "fonder", Nom: "Table Ronde"})
	a.waitType(protocol.TypeGuilde, func(m map[string]any) bool { return m["rang"] == "chef" })
	a.send(protocol.ClientMessage{Type: protocol.TypeGuilde, Operation: "inviter", Cible: fmt.Sprintf("entite:%d", int(idb))})
	b.next(protocol.TypeInvitation)
	b.send(protocol.ClientMessage{Type: protocol.TypeGuilde, Operation: "accepter"})
	b.waitType(protocol.TypeGuilde, func(m map[string]any) bool { return m["rang"] == "membre" })
	b.send(protocol.ClientMessage{Type: protocol.TypeAction, Action: gameplay.ActionGuildVault, Cible: b.actionsWith(gameplay.ActionGuildVault, "Table Ronde")})
	if m := b.waitType(protocol.TypeConteneur, func(m map[string]any) bool { return m["nom"] == "Coffre de la guilde Table Ronde" }); m["retrait"] != nil {
		t.Fatalf("un simple membre peut retirer : %v", m)
	}
	sac = b.latest[protocol.TypeInventaire]["sac"].([]any)
	b.send(protocol.ClientMessage{Type: protocol.TypeObjet, Operation: "deposer", Case: slotOf(sac, "base.pomme")})
	b.send(protocol.ClientMessage{Type: protocol.TypeObjet, Operation: "deposer_argent", Quantite: 40})
	c := b.waitType(protocol.TypeConteneur, func(m map[string]any) bool {
		return m["argent"] == 40.0 && count(m["cases"].([]any), "base.pomme") == 3
	})
	b.send(protocol.ClientMessage{Type: protocol.TypeObjet, Operation: "prendre", Case: slotOf(c["cases"].([]any), "base.pomme")})
	b.waitType(protocol.TypeErreur, func(m map[string]any) bool { return strings.Contains(m["message"].(string), "officiers") })
	b.send(protocol.ClientMessage{Type: protocol.TypeObjet, Operation: "retirer_argent", Quantite: 10})
	b.waitType(protocol.TypeErreur, func(m map[string]any) bool { return strings.Contains(m["message"].(string), "officiers") })
	a.send(protocol.ClientMessage{Type: protocol.TypeAction, Action: gameplay.ActionGuildVault, Cible: a.actionsWith(gameplay.ActionGuildVault, "Table Ronde")})
	a.waitType(protocol.TypeConteneur, func(m map[string]any) bool { return m["argent"] == 40.0 && m["retrait"] == true })
	a.send(protocol.ClientMessage{Type: protocol.TypeObjet, Operation: "retirer_argent", Quantite: 40})
	a.waitType(protocol.TypeConteneur, func(m map[string]any) bool { return m["argent"] == nil })

	// Loin du guichet, le coffre se ferme.
	h.mu.Lock()
	*ecs.Get[core.Position](h.world, ecs.EntityID(ida)) = core.At("village", tilemap.Cell{X: 25, Y: 20})
	h.mu.Unlock()
	a.next(protocol.TypeConteneurFerme)
}
