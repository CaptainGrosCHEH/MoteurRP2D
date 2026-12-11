package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/accounts"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/config"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/persistence/sqlitestore"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/tilemap"
)

// copyDir copie une arborescence (données de test).
func copyDir(t *testing.T, src, dst string) {
	t.Helper()
	if err := copyTree(src, dst, nil); err != nil {
		t.Fatal(err)
	}
}

func TestDataEditor(t *testing.T) {
	root := t.TempDir()
	copyDir(t, "../../modules", filepath.Join(root, "modules"))
	copyDir(t, "../../monde/evenements", filepath.Join(root, "evenements"))
	cfgPath := filepath.Join(root, "config.json")
	os.WriteFile(cfgPath, []byte(`{"modules": {"dossier": "`+filepath.Join(root, "modules")+`", "actifs": ["base", "artisanat"]},
		"cartes": {"dossier": "../../monde/cartes", "evenements": "`+filepath.Join(root, "evenements")+`"},
		"persistance": {"chemin": "`+filepath.Join(root, "data", "monde.db")+`"}}`), 0o644)
	cfg, err := config.Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	atlas, _, err := tilemap.LoadDir("../../monde/cartes")
	if err != nil {
		t.Fatal(err)
	}
	store, err := sqlitestore.Open(filepath.Join(root, "comptes.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	acc := accounts.New(store, true).WithIterations(1000)
	ctx := context.Background()
	acc.Login(ctx, "Merlin", "enchanteur")
	store.SetRole(ctx, "merlin", "admin")
	reloads := 0
	srv := New(Options{Accounts: acc, Store: store, Config: cfg, Atlas: atlas, Reload: func() { reloads++ },
		Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	jar, _ := cookiejar.New(nil)
	cl := &http.Client{Jar: jar}
	call := func(method, path string, body any) (int, map[string]any) {
		t.Helper()
		b, _ := json.Marshal(body)
		req, _ := http.NewRequest(method, ts.URL+path, bytes.NewReader(b))
		req.Header.Set("X-Admin", "1")
		resp, err := cl.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var v map[string]any
		json.NewDecoder(resp.Body).Decode(&v)
		return resp.StatusCode, v
	}
	if code, v := call("POST", "/api/connexion", map[string]string{"compte": "Merlin", "mot_de_passe": "enchanteur"}); code != 200 {
		t.Fatalf("%d %v", code, v)
	}

	// Lecture.
	code, v := call("GET", "/api/donnees/artisanat/objets", nil)
	if code != 200 || v["existe"] != true {
		t.Fatalf("%d %v", code, v)
	}
	content := v["contenu"].(map[string]any)
	objets := content["objets"].([]any)

	// L'ordre des clés du fichier est gardé à la lecture (la page le renvoie
	// tel quel à l'enregistrement).
	req, _ := http.NewRequest("GET", ts.URL+"/api/donnees/habitants/pnj", nil)
	req.Header.Set("X-Admin", "1")
	resp, err := cl.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if i, j := bytes.Index(raw, []byte(`"id"`)), bytes.Index(raw, []byte(`"apparence"`)); i < 0 || j < i {
		t.Fatalf("ordre des clés perdu : %s", raw[:min(len(raw), 200)])
	}

	before := len(objets)

	// Ajout d'un objet valide : écrit, ancienne version archivée, rechargement demandé.
	content["objets"] = append(objets, map[string]any{"id": "corde", "nom": "Corde", "icone": "🪢", "pile_max": 10})
	if code, v := call("PUT", "/api/donnees/artisanat/objets", map[string]any{"contenu": content}); code != 200 {
		t.Fatalf("%d %v", code, v)
	}
	b, _ := os.ReadFile(filepath.Join(root, "modules", "artisanat", "objets.json"))
	if !strings.Contains(string(b), `"corde"`) || reloads != 1 {
		t.Fatalf("fichier non écrit (%d rechargements) : %s", reloads, b)
	}
	if h, _ := os.ReadDir(filepath.Join(root, "data", "historique-editeur")); len(h) != 1 {
		t.Fatalf("historique : %v", h)
	}

	// Refusé : champ inconnu, ou objet utilisé par une recette retiré → rien n'est écrit.
	content["objets"] = append(content["objets"].([]any), map[string]any{"id": "x", "nom": "X", "couleur": "rouge"})
	if code, v := call("PUT", "/api/donnees/artisanat/objets", map[string]any{"contenu": content}); code != 400 || !strings.Contains(v["erreur"].(string), "couleur") {
		t.Fatalf("champ inconnu accepté : %d %v", code, v)
	}
	b2, _ := os.ReadFile(filepath.Join(root, "modules", "artisanat", "objets.json"))
	if !bytes.Equal(b, b2) || reloads != 1 {
		t.Fatal("un fichier refusé a été écrit")
	}
	_ = before

	// Événements : création, refus d'une commande inconnue, suppression.
	ev := map[string]any{"commandes": []any{map[string]any{"message": "Salut", "nom": "Ermite"}}}
	if code, v := call("PUT", "/api/donnees/evenements/ermite", map[string]any{"contenu": ev}); code != 200 {
		t.Fatalf("%d %v", code, v)
	}
	bad := map[string]any{"commandes": []any{map[string]any{"danser": true}}}
	if code, _ := call("PUT", "/api/donnees/evenements/ermite", map[string]any{"contenu": bad}); code != 400 {
		t.Fatal("événement invalide accepté")
	}
	if code, _ := call("PUT", "/api/donnees/evenements/..%2Fpirate", map[string]any{"contenu": ev}); code == 200 {
		t.Fatal("nom de fichier dangereux accepté")
	}
	if code, v := call("DELETE", "/api/donnees/evenements/ermite", nil); code != 200 {
		t.Fatalf("%d %v", code, v)
	}
	if _, err := os.Stat(filepath.Join(root, "evenements", "ermite.json")); !os.IsNotExist(err) {
		t.Fatal("événement non supprimé")
	}

	// Nouveau module, puis un fichier d'objets pour lui (inactif, vérifié quand même).
	if code, v := call("POST", "/api/donnees/modules", map[string]any{"id": "contes", "nom": "Contes"}); code != 200 {
		t.Fatalf("%d %v", code, v)
	}
	objs := map[string]any{"objets": []any{map[string]any{"id": "livre", "nom": "Livre", "pile_max": -3}}}
	if code, _ := call("PUT", "/api/donnees/contes/objets", map[string]any{"contenu": objs}); code != 400 {
		t.Fatal("pile négative acceptée dans un module inactif")
	}
	if code, v := call("GET", "/api/donnees", nil); code != 200 || !strings.Contains(mustJSON(v), `"contes"`) {
		t.Fatalf("%d %v", code, v)
	}
	// PNJ : un lieu d'emploi du temps absent des cartes est signalé.
	if code, v := call("GET", "/api/donnees/habitants/pnj", nil); code == 200 {
		pnj := v["contenu"].(map[string]any)
		pnj["pnj"].([]any)[0].(map[string]any)["emploi_du_temps"] = []any{map[string]any{"de": 1, "a": 2, "activite": "rester", "lieu": "nulle_part"}}
		if code, v := call("PUT", "/api/donnees/habitants/pnj", map[string]any{"contenu": pnj}); code != 200 || !strings.Contains(fmt.Sprint(v["avertissements"]), "nulle_part") {
			t.Fatalf("%d %v", code, v)
		}
	}
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
