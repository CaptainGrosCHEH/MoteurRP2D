package netserver_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/clock"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/core"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/ecs"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/gameplay"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/protocol"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/sim"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/tilemap"
)

func TestNPCNeeds(t *testing.T) {
	h := newHarness(t, "base", "habitants", "bestiaire")
	a, ida := h.play("Arthur", "excalibur", "Arthur")
	h.store.SetRole(t.Context(), "arthur", "admin")
	adm := h.adminClient()
	adm.ok("POST", "/api/connexion", map[string]string{"compte": "Arthur", "mot_de_passe": "excalibur"})

	npc := func(name string) (ecs.EntityID, *core.PNJ) {
		var id ecs.EntityID
		ecs.Each(h.world, func(e ecs.EntityID, _ *core.PNJ) {
			if core.NameOf(h.world, e) == name {
				id = e
			}
		})
		return id, ecs.Get[core.PNJ](h.world, id)
	}
	// Les besoins montent avec le temps de jeu.
	h.mu.Lock()
	bertrand, _ := npc("Bertrand")
	h.mu.Unlock()
	waitFor(t, func() bool {
		h.mu.Lock()
		defer h.mu.Unlock()
		_, p := npc("Bertrand")
		return p.Besoins["faim"] > 0
	}, "faim qui monte")

	// Faim urgente : il part manger sur la place, puis revient à la forge.
	h.mu.Lock()
	_, p := npc("Bertrand")
	p.Besoins["faim"] = 80
	h.mu.Unlock()
	waitFor(t, func() bool {
		h.mu.Lock()
		defer h.mu.Unlock()
		_, p := npc("Bertrand")
		return p.Besoin == "faim"
	}, "départ pour manger")
	v := adm.ok("GET", "/api/pnj", nil).(map[string]any)
	found := false
	for _, x := range v["vivants"].([]any) {
		x := x.(map[string]any)
		if x["nom"] == "Bertrand" {
			found = x["besoin"] == "Faim" && x["besoins"].(map[string]any)["faim"].(float64) >= 75
		}
	}
	if !found {
		t.Fatalf("%v", v)
	}
	// Lua : lire et régler un besoin.
	r := adm.ok("POST", "/api/lua", map[string]any{"code": fmt.Sprintf("return jeu.besoin(%d, 'faim') >= 75, jeu.besoin(%d, 'inconnu')", bertrand, bertrand)}).(map[string]any)
	if r["resultat"] != "true, nil" {
		t.Fatalf("%v", r)
	}

	// Un joueur proche lui offre une pomme : il est comblé et donne un pourboire.
	// Bertrand s'arrête (le temps du test) et Arthur le rejoint.
	freeze := func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		_, p := npc("Bertrand")
		p.Pause = 1000
		ecs.Get[core.Trajet](h.world, bertrand).Chemin = nil
		pos := ecs.Get[core.Position](h.world, bertrand)
		*ecs.Get[core.Position](h.world, ecs.EntityID(ida)) = core.At(pos.Carte, tilemap.Cell{X: int(pos.X), Y: int(pos.Y)})
	}
	freeze()
	h.mu.Lock()
	ctx := &sim.Context{World: h.world, Clock: h.loop.Clock()}
	h.game.AdminGive(ctx, ecs.EntityID(ida), "base.pomme", 1, 0, "test")
	h.mu.Unlock()
	before := h.balance(ida)
	var target string
	for range 40 {
		m := a.next(protocol.TypeActions)
		for _, x := range m["liste"].([]any) {
			x := x.(map[string]any)
			if x["id"] == gameplay.ActionOffer && strings.Contains(x["libelle"].(string), "Bertrand") {
				target = x["cible"].(string)
			}
		}
		if target != "" {
			break
		}
		freeze()
	}
	if target == "" {
		t.Fatal("pas d'action « offrir »")
	}
	a.send(protocol.ClientMessage{Type: protocol.TypeAction, Action: gameplay.ActionOffer, Cible: target})
	a.notification("Bertrand vous glisse deux pièces")
	if got := h.balance(ida); got != before+2 {
		t.Fatalf("solde %d → %d", before, got)
	}
	h.mu.Lock()
	_, p = npc("Bertrand")
	if p.Besoin != "" || p.Besoins["faim"] > 1 {
		t.Errorf("faim : %+v", p)
	}
	h.mu.Unlock()

	// Il comble seul un besoin une fois arrivé, au bout de la durée.
	h.mu.Lock()
	_, p = npc("Bertrand")
	p.Besoins["faim"] = 90
	h.mu.Unlock()
	waitFor(t, func() bool {
		h.mu.Lock()
		defer h.mu.Unlock()
		_, p := npc("Bertrand")
		return p.Besoin == "faim"
	}, "nouveau départ")
	// Il est déjà sur la place.
	h.mu.Lock()
	m, _ := h.atlasMap("village")
	for _, o := range m.Objects {
		if o.Name == "place du village" {
			*ecs.Get[core.Position](h.world, bertrand) = core.At("village", o.Cells[len(o.Cells)/2])
			ecs.Get[core.Trajet](h.world, bertrand).Chemin = nil
		}
	}
	h.mu.Unlock()
	waitFor(t, func() bool {
		h.mu.Lock()
		defer h.mu.Unlock()
		_, p := npc("Bertrand")
		if p.Besoin == "faim" && p.BesoinFin > 0 {
			p.BesoinFin = h.loop.Clock().GameTimeMs() - clock.MsPerHour // le temps passe
		}
		return p.Besoin == "" && p.Besoins["faim"] < 1
	}, "faim comblée seul")
}
