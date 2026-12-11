package netserver_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"testing"

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/core"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/ecs"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/gameplay"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/protocol"
)

type adminClient struct {
	t    *testing.T
	base string
	http *http.Client
}

func (h *harness) adminClient() *adminClient {
	jar, _ := cookiejar.New(nil)
	return &adminClient{t: h.t, base: h.admin.URL, http: &http.Client{Jar: jar}}
}

// call renvoie le code HTTP et la réponse décodée.
func (a *adminClient) call(method, path string, body any, header bool) (int, any) {
	a.t.Helper()
	var r *bytes.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		r = bytes.NewReader(b)
	} else {
		r = bytes.NewReader(nil)
	}
	req, _ := http.NewRequest(method, a.base+path, r)
	if header {
		req.Header.Set("X-Admin", "1")
	}
	resp, err := a.http.Do(req)
	if err != nil {
		a.t.Fatal(err)
	}
	defer resp.Body.Close()
	var v any
	json.NewDecoder(resp.Body).Decode(&v)
	return resp.StatusCode, v
}

func (a *adminClient) ok(method, path string, body any) any {
	a.t.Helper()
	code, v := a.call(method, path, body, true)
	if code != 200 {
		a.t.Fatalf("%s %s : %d %v", method, path, code, v)
	}
	return v
}

func TestAdministration(t *testing.T) {
	h := newHarness(t, "base")
	arthur, ida := h.play("Arthur", "excalibur", "Arthur")
	gauvain, idg := h.play("Gauvain", "graal456", "Gauvain")
	gauvain.inv(func(s []any, _ map[string]any) bool { return true })
	adm := h.adminClient()
	login := map[string]string{"compte": "Arthur", "mot_de_passe": "excalibur"}

	// Un joueur ordinaire n'entre pas ; ni sans l'en-tête X-Admin.
	if code, _ := adm.call("POST", "/api/connexion", login, true); code != 401 {
		t.Fatalf("joueur admis : %d", code)
	}
	ctx := context.Background()
	if err := h.store.SetRole(ctx, "arthur", "admin"); err != nil {
		t.Fatal(err)
	}
	h.mu.Lock() // Arthur, déjà connecté, reçoit son rôle tout de suite
	h.net.SetAccountRole("arthur", "admin")
	h.mu.Unlock()
	if code, _ := adm.call("POST", "/api/connexion", login, false); code != 403 {
		t.Fatalf("sans en-tête : %d", code)
	}
	adm.ok("POST", "/api/connexion", login)
	if code, _ := adm.call("GET", "/api/joueurs", nil, false); code != 403 {
		t.Fatalf("requête sans en-tête acceptée : %d", code)
	}

	// Joueurs en jeu.
	players := adm.ok("GET", "/api/joueurs", nil).([]any)
	if len(players) != 2 || players[0].(map[string]any)["nom"] != "Arthur" {
		t.Fatalf("%v", players)
	}
	if e := adm.ok("GET", "/api/etat", nil).(map[string]any); e["joueurs"] != 2.0 {
		t.Fatalf("%v", e)
	}

	// Muet, puis parole rendue.
	adm.ok("POST", fmt.Sprintf("/api/joueurs/%d/muet", int(idg)), map[string]any{"minutes": 5, "motif": "insultes"})
	gauvain.heard(func(m map[string]any) bool { return strings.Contains(m["texte"].(string), "insultes") })
	gauvain.send(protocol.ClientMessage{Type: protocol.TypeDire, Canal: gameplay.ChanLocal, Texte: "Je proteste"})
	gauvain.heard(func(m map[string]any) bool { return strings.Contains(m["texte"].(string), "muet encore") })
	adm.ok("POST", fmt.Sprintf("/api/joueurs/%d/muet", int(idg)), map[string]any{"minutes": 0})
	gauvain.heard(func(m map[string]any) bool { return strings.Contains(m["texte"].(string), "de nouveau parler") })

	// Don d'objets et d'argent.
	adm.ok("POST", fmt.Sprintf("/api/joueurs/%d/donner", int(idg)), map[string]any{"objet": "base.pomme", "quantite": 3, "argent": 50})
	gauvain.inv(func(s []any, _ map[string]any) bool { return count(s, "base.pomme") == 3 })
	if b := h.balance(idg); b != 250 {
		t.Fatalf("solde : %d", b)
	}
	if code, v := adm.call("POST", fmt.Sprintf("/api/joueurs/%d/donner", int(idg)), map[string]any{"objet": "base.licorne", "quantite": 1}, true); code != 400 {
		t.Fatalf("objet inconnu accepté : %d %v", code, v)
	}

	// Annonce en jeu par un administrateur (commande de discussion).
	arthur.send(protocol.ClientMessage{Type: protocol.TypeDire, Canal: gameplay.ChanLocal, Texte: "/annonce Le roi arrive"})
	gauvain.heard(func(m map[string]any) bool { return m["texte"] == "📢 Le roi arrive" })
	if lines := adm.ok("GET", "/api/discussion", nil).([]any); len(lines) == 0 {
		t.Fatal("journal de discussion vide")
	}
	// Un joueur ordinaire n'a pas les commandes.
	gauvain.send(protocol.ClientMessage{Type: protocol.TypeDire, Canal: gameplay.ChanLocal, Texte: "/expulser Arthur"})
	gauvain.heard(func(m map[string]any) bool { return strings.Contains(m["texte"].(string), "Commande inconnue") })

	// Bannissement : expulsé aussitôt, reconnexion refusée ; levée.
	adm.ok("POST", "/api/comptes/Gauvain/bannir", map[string]any{"jours": 1, "motif": "triche"})
	if e := gauvain.next(protocol.TypeErreur); !strings.Contains(e["message"].(string), "triche") || e["fatale"] != true {
		t.Fatalf("%v", e)
	}
	c := h.dial("Gauvain", "graal456")
	if e := c.next(protocol.TypeErreur); !strings.Contains(e["message"].(string), "banni") {
		t.Fatalf("%v", e)
	}
	list := adm.ok("GET", "/api/comptes?q=gau", nil).([]any)
	if len(list) != 1 || list[0].(map[string]any)["motif"] != "triche" {
		t.Fatalf("%v", list)
	}
	adm.ok("POST", "/api/comptes/Gauvain/debannir", map[string]any{})
	g2, idg2 := h.play("Gauvain", "graal456", "Gauvain")
	if idg2 != idg {
		t.Fatalf("personnage différent : %v", idg2)
	}

	// Expulsion.
	adm.ok("POST", fmt.Sprintf("/api/joueurs/%d/expulser", int(idg)), map[string]any{"motif": "repos"})
	if e := g2.next(protocol.TypeErreur); e["message"] != "expulsé : repos" {
		t.Fatalf("%v", e)
	}
	h.mu.Lock()
	connected := ecs.Has[core.Connecte](h.world, ecs.EntityID(idg))
	h.mu.Unlock()
	if connected {
		t.Fatal("toujours connecté après l'expulsion")
	}

	// Un modérateur ne change pas les rôles et ne touche pas à un admin.
	h.play("Perceval", "graal789", "Perceval")
	h.store.SetRole(ctx, "perceval", "moderateur")
	mod := h.adminClient()
	mod.ok("POST", "/api/connexion", map[string]string{"compte": "Perceval", "mot_de_passe": "graal789"})
	if code, _ := mod.call("POST", "/api/comptes/Gauvain/role", map[string]string{"role": "admin"}, true); code != 400 {
		t.Fatalf("modérateur qui change un rôle : %d", code)
	}
	if code, _ := mod.call("POST", "/api/comptes/Arthur/bannir", map[string]any{"jours": 1}, true); code != 400 {
		t.Fatalf("modérateur qui bannit un admin : %d", code)
	}
	if code, _ := mod.call("GET", "/api/transactions", nil, true); code != 403 {
		t.Fatalf("modérateur sur une page d'admin : %d", code)
	}
	_ = ida
}
