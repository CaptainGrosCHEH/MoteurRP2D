package netserver_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestNamedNPCsAdminAndConsole(t *testing.T) {
	h := newHarness(t, "base", "habitants")
	arthur, id := h.play("Arthur", "excalibur", "Arthur")
	h.store.SetRole(t.Context(), "arthur", "admin")
	adm := h.adminClient()
	adm.ok("POST", "/api/connexion", map[string]string{"compte": "Arthur", "mot_de_passe": "excalibur"})

	// Les trois habitants sont en vie, avec leur activité de 8 h.
	v := adm.ok("GET", "/api/pnj", nil).(map[string]any)
	alive := v["vivants"].([]any)
	if len(alive) != 3 || len(v["definitions"].([]any)) != 3 {
		t.Fatalf("%v", v)
	}
	var bertrand float64
	for _, x := range alive {
		if n := x.(map[string]any); n["nom"] == "Bertrand" {
			bertrand = n["entite"].(float64)
			if n["activite"] != "rester" || n["lieu"] != "devant_forge" {
				t.Fatalf("%v", n)
			}
		}
	}

	// Près de Bertrand, on l'entend ; on lui parle (commande Lua du module).
	adm.ok("POST", fmt.Sprintf("/api/joueurs/%d/teleporter", int(id)), map[string]any{"carte": "village", "point": "devant_forge"})
	repliques := []string{"Le fer, ça se travaille chaud !", "Bien le bonjour !", "Ah, mes pauvres reins…"}
	arthur.heard(func(m map[string]any) bool {
		return m["de"] == "Bertrand" && slices.Contains(repliques, m["texte"].(string))
	})
	arthur.talkTo("Bertrand")
	arthur.pick("Sur quoi travaillez-vous")
	if txt := arthur.finish(); !strings.Contains(txt, "fers à cheval") {
		t.Fatalf("%q", txt)
	}

	// L'administration le fait parler, puis le renvoie à son lieu d'apparition.
	adm.ok("POST", fmt.Sprintf("/api/pnj/%d/dire", int(bertrand)), map[string]any{"texte": "Oyez !"})
	arthur.heard(func(m map[string]any) bool { return m["de"] == "Bertrand" && m["texte"] == "Oyez !" })
	adm.ok("POST", fmt.Sprintf("/api/pnj/%d/reinitialiser", int(bertrand)), map[string]any{})
	if code, _ := adm.call("POST", "/api/pnj/999999/dire", map[string]any{"texte": "x"}, true); code == 200 {
		t.Fatal("PNJ inconnu accepté")
	}

	// Console Lua : bac à sable, module, monde réel.
	r := adm.ok("POST", "/api/lua", map[string]any{"code": "print(jeu.nom(moi)) return 6 * 7", "entite": id}).(map[string]any)
	if r["resultat"] != "42" || r["sortie"].([]any)[0] != "Arthur" {
		t.Fatalf("%v", r)
	}
	r = adm.ok("POST", "/api/lua", map[string]any{"module": "habitants", "code": "jeu.module"}).(map[string]any)
	if r["resultat"] != `"habitants"` {
		t.Fatalf("%v", r)
	}
	r = adm.ok("POST", "/api/lua", map[string]any{"code": "jeu.donner(moi, 'base.pomme', 2)", "entite": id}).(map[string]any)
	if r["erreur"] != nil {
		t.Fatalf("%v", r)
	}
	arthur.inv(func(s []any, _ map[string]any) bool { return count(s, "base.pomme") == 2 })
	r = adm.ok("POST", "/api/lua", map[string]any{"code": "while true do end"}).(map[string]any)
	if !strings.Contains(fmt.Sprint(r["erreur"]), "deadline") {
		t.Fatalf("%v", r)
	}

	// Un modérateur n'a pas accès à la console.
	h.play("Gauvain", "graal456", "Gauvain")
	h.store.SetRole(t.Context(), "gauvain", "moderateur")
	mod := h.adminClient()
	mod.ok("POST", "/api/connexion", map[string]string{"compte": "Gauvain", "mot_de_passe": "graal456"})
	if code, _ := mod.call("POST", "/api/lua", map[string]any{"code": "1"}, true); code != 403 {
		t.Fatalf("console ouverte au modérateur : %d", code)
	}
}
