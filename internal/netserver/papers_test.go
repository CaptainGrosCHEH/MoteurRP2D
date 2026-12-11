package netserver_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/core"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/ecs"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/protocol"
)

func TestIdentityAndPermits(t *testing.T) {
	h := newHarness(t, "base", "artisanat", "ferme", "bestiaire", "equipement")
	h.mu.Lock()
	h.game.SetNotary(true)
	h.mu.Unlock()
	a, arthur := h.play("Arthur", "excalibur", "Arthur")
	h.store.SetRole(t.Context(), "arthur", "admin")
	adm := h.adminClient()
	adm.ok("POST", "/api/connexion", map[string]string{"compte": "Arthur", "mot_de_passe": "excalibur"})
	a.send(protocol.ClientMessage{Type: protocol.TypeDeplacer, X: 17, Y: 13})
	a.waitEtat(func(ents []any) bool { e := find(ents, arthur); return e["x"] == 17.5 && e["y"] == 13.5 })

	// La recette d'armurier demande une licence.
	r := a.recipe("equipement.bouclier", func(r map[string]any) bool { return r["permis"] == "Licence d'armurier" })
	if r["permis_ok"] == true {
		t.Fatalf("%v", r)
	}

	// Pas de permis sans pièce d'identité.
	a.talkTo("Gaspard")
	a.pick("Papiers et permis")
	a.pick("Demander ou renouveler un permis")
	a.pick("Licence d'armurier")
	a.pick("Oui, le demander")
	if msg := a.finish(); !strings.Contains(msg, "d'abord votre pièce d'identité") {
		t.Fatalf("%s", msg)
	}
	a.talkTo("Gaspard")
	a.pick("Papiers et permis")
	a.pick("Établir ma pièce d'identité")
	if msg := a.finish(); !strings.Contains(msg, "Pièce d'identité n°") {
		t.Fatalf("%s", msg)
	}
	a.inv(func(sac []any, _ map[string]any) bool { return slotOf(sac, "core.piece_identite") >= 0 })

	// Niveau 2 exigé.
	a.talkTo("Gaspard")
	a.pick("Papiers et permis")
	a.pick("Demander ou renouveler un permis")
	a.pick("Licence d'armurier")
	a.pick("Oui, le demander")
	if msg := a.finish(); !strings.Contains(msg, "niveau 2") {
		t.Fatalf("%s", msg)
	}
	h.mu.Lock()
	ecs.Get[core.Niveau](h.world, ecs.EntityID(arthur)).Valeur = 2
	h.mu.Unlock()
	a.talkTo("Gaspard")
	a.pick("Papiers et permis")
	a.pick("Demander ou renouveler un permis")
	a.pick("Licence d'armurier")
	a.pick("Oui, le demander")
	if msg := a.finish(); !strings.Contains(msg, "Voici votre licence d'armurier") {
		t.Fatalf("%s", msg)
	}
	if b := h.balance(arthur); b != 160 {
		t.Fatalf("solde %d", b)
	}
	a.recipe("equipement.bouclier", func(r map[string]any) bool { return r["permis_ok"] == true })

	// La copie se lit au registre.
	var sac []any
	a.inv(func(s []any, _ map[string]any) bool { sac = s; return slotOf(s, "core.permis") >= 0 })
	a.item("utiliser", slotOf(sac, "core.permis"))
	if msg := a.finish(); !strings.Contains(msg, "Licence d'armurier") || !strings.Contains(msg, "Titulaire : Arthur") || !strings.Contains(msg, "en vigueur") {
		t.Fatalf("%s", msg)
	}

	// Lua : vérifier, retirer, donner.
	lua := func(code string) string {
		r := adm.ok("POST", "/api/lua", map[string]any{"code": code, "entite": arthur}).(map[string]any)
		if r["erreur"] != nil {
			t.Fatalf("%s : %v", code, r)
		}
		return fmt.Sprint(r["resultat"])
	}
	if got := lua("return jeu.permis(moi, 'identite'), jeu.permis(moi, 'equipement.armurier'), jeu.permis(moi, 'bestiaire.chasse')"); got != "true, true, false" {
		t.Fatalf("%s", got)
	}
	if got := lua("return jeu.retirer_permis(moi, 'equipement.armurier', 'fraude')"); got != "1" {
		t.Fatalf("%s", got)
	}
	a.recipe("equipement.bouclier", func(r map[string]any) bool { return r["permis_ok"] != true })
	a.item("utiliser", slotOf(sac, "core.permis"))
	if msg := a.finish(); !strings.Contains(msg, "résilié") || !strings.Contains(msg, "fraude") {
		t.Fatalf("%s", msg)
	}
	lua("return jeu.donner_permis(moi, 'bestiaire.chasse')")
	if got := lua("return jeu.permis(moi, 'bestiaire.chasse')"); got != "true" {
		t.Fatalf("%s", got)
	}
	// Un permis de chasse dure 7 jours : expiré ensuite.
	h.mu.Lock()
	ecs.Each(h.world, func(_ ecs.EntityID, d *core.Document) {
		if d.Permis == "bestiaire.chasse" && d.Expire != 1+7-1 {
			t.Errorf("expire %d", d.Expire)
		}
	})
	h.mu.Unlock()
}
