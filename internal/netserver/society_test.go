package netserver_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/gameplay"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/protocol"
)

// heard attend une parole qui vérifie cond.
func (c *client) heard(cond func(m map[string]any) bool) map[string]any {
	c.t.Helper()
	for range 30 {
		if m := c.next(protocol.TypeParole); cond(m) {
			return m
		}
	}
	c.t.Fatal("parole jamais reçue")
	return nil
}

// silent vérifie que la parole « text » n'arrive pas avant le repère
// (un message que le client doit recevoir, envoyé après).
func (c *client) silent(text, marker string) {
	c.t.Helper()
	for range 40 {
		m := c.next(protocol.TypeParole)
		if m["texte"] == text {
			c.t.Fatalf("parole reçue à tort : %v", m)
		}
		if m["texte"] == marker {
			return
		}
	}
	c.t.Fatal("repère jamais reçu")
}

func (c *client) waitType(typ string, cond func(m map[string]any) bool) map[string]any {
	c.t.Helper()
	if m, ok := c.latest[typ]; ok && cond(m) {
		return m
	}
	for range 40 {
		if m := c.next(typ); cond(m) {
			return m
		}
	}
	c.t.Fatalf("%s jamais conforme : %v", typ, c.latest[typ])
	return nil
}

func TestChatGroupsAndGuilds(t *testing.T) {
	h := newHarness(t, "base")
	a, ida := h.play("Arthur", "excalibur", "Arthur")
	b, idb := h.play("Gauvain", "graal456", "Gauvain")
	c, idc := h.play("Perceval", "graal789", "Perceval")
	a.walkTo(ida, 20, 14)
	b.walkTo(idb, 21, 14)
	c.walkTo(idc, 33, 11) // loin (hors de portée du canal local)

	say := func(cl *client, canal, texte, to string) {
		cl.send(protocol.ClientMessage{Type: protocol.TypeDire, Canal: canal, Texte: texte, A: to})
	}
	// Local : Gauvain entend, Perceval non.
	say(a, gameplay.ChanLocal, "Bonjour   à\ttous", "")
	if m := b.heard(func(m map[string]any) bool { return m["canal"] == "local" }); m["de"] != "Arthur" || m["texte"] != "Bonjour à tous" {
		t.Fatalf("%v", m)
	}
	say(a, gameplay.ChanWorld, "repère 1", "")
	c.silent("Bonjour à tous", "repère 1")
	// Monde : tout le monde.
	say(a, gameplay.ChanWorld, "Oyez !", "")
	c.heard(func(m map[string]any) bool { return m["canal"] == "monde" && m["texte"] == "Oyez !" })
	// Privé (casse ignorée), et destinataire inconnu.
	say(c, gameplay.ChanWhisp, "Psst", "arthur")
	if m := a.heard(func(m map[string]any) bool { return m["canal"] == "prive" }); m["de"] != "Perceval" || m["a"] != "Arthur" {
		t.Fatalf("%v", m)
	}
	say(a, gameplay.ChanWorld, "repère 2", "")
	b.silent("Psst", "repère 2")
	say(c, gameplay.ChanWhisp, "Allô", "Lancelot")
	c.heard(func(m map[string]any) bool {
		return m["canal"] == "systeme" && strings.Contains(m["texte"].(string), "Lancelot")
	})
	// Anti-flood.
	for i := range 6 {
		say(b, gameplay.ChanLocal, fmt.Sprintf("bla %d", i), "")
	}
	b.heard(func(m map[string]any) bool {
		return m["canal"] == "systeme" && strings.Contains(m["texte"].(string), "Doucement")
	})
	time.Sleep(2500 * time.Millisecond) // un jeton regagné

	// Groupe : Arthur invite Gauvain (action près de lui).
	a.send(protocol.ClientMessage{Type: protocol.TypeAction, Action: gameplay.ActionInviteGroup,
		Cible: a.actionsWith(gameplay.ActionInviteGroup, "Inviter Gauvain")})
	if m := b.next(protocol.TypeInvitation); m["genre"] != "groupe" || m["de"] != "Arthur" {
		t.Fatalf("%v", m)
	}
	b.send(protocol.ClientMessage{Type: protocol.TypeGroupe, Operation: "accepter"})
	g := a.waitType(protocol.TypeGroupe, func(m map[string]any) bool { return len(m["membres"].([]any)) == 2 })
	if g["chef"] != ida {
		t.Fatalf("%v", g)
	}
	say(b, gameplay.ChanGroup, "On y va ?", "")
	a.heard(func(m map[string]any) bool { return m["canal"] == "groupe" && m["texte"] == "On y va ?" })
	b.send(protocol.ClientMessage{Type: protocol.TypeGroupe, Operation: "quitter"})
	a.waitType(protocol.TypeGroupe, func(m map[string]any) bool { return len(m["membres"].([]any)) == 0 })

	// Guilde : Arthur la fonde (100 pièces), invite Perceval (pas besoin
	// d'être proche), le promeut, puis s'en va : Perceval devient chef.
	a.send(protocol.ClientMessage{Type: protocol.TypeGuilde, Operation: "fonder", Nom: "Table Ronde"})
	a.waitType(protocol.TypeGuilde, func(m map[string]any) bool { return m["nom"] == "Table Ronde" && m["rang"] == "chef" })
	if h.balance(ida) != 100 {
		t.Fatalf("solde après fondation : %d", h.balance(ida))
	}
	b.send(protocol.ClientMessage{Type: protocol.TypeGuilde, Operation: "fonder", Nom: "table ronde"})
	b.heard(func(m map[string]any) bool { return strings.Contains(m["texte"].(string), "porte déjà ce nom") })
	a.send(protocol.ClientMessage{Type: protocol.TypeGuilde, Operation: "inviter", Cible: fmt.Sprintf("entite:%d", int(idc))})
	if m := c.next(protocol.TypeInvitation); m["genre"] != "guilde" || m["guilde"] != "Table Ronde" {
		t.Fatalf("%v", m)
	}
	c.send(protocol.ClientMessage{Type: protocol.TypeGuilde, Operation: "accepter"})
	c.waitType(protocol.TypeGuilde, func(m map[string]any) bool { return m["rang"] == "membre" && len(m["membres"].([]any)) == 2 })
	b.waitEtat(func(ents []any) bool { return find(ents, ida)["guilde"] == "Table Ronde" })
	say(c, gameplay.ChanGuild, "Pour le roi !", "")
	a.heard(func(m map[string]any) bool { return m["canal"] == "guilde" })
	say(a, gameplay.ChanWorld, "repère 3", "")
	b.silent("Pour le roi !", "repère 3")
	a.send(protocol.ClientMessage{Type: protocol.TypeGuilde, Operation: "promouvoir", Cible: fmt.Sprintf("entite:%d", int(idc))})
	c.waitType(protocol.TypeGuilde, func(m map[string]any) bool { return m["rang"] == "officier" })
	a.send(protocol.ClientMessage{Type: protocol.TypeGuilde, Operation: "quitter"})
	c.waitType(protocol.TypeGuilde, func(m map[string]any) bool { return m["rang"] == "chef" && len(m["membres"].([]any)) == 1 })
	a.waitType(protocol.TypeGuilde, func(m map[string]any) bool { return m["nom"] == "" })
}
