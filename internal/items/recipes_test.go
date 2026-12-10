package items

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/core"
)

func writeRecipes(t *testing.T, body string) string {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "recettes.json"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestLoadRecipes(t *testing.T) {
	cat := NewCatalog()
	cat.Define(&Def{ID: "m.bois", Nom: "Bois", PileMax: 50, Tags: []string{"materiau:bois"}})
	cat.Define(&Def{ID: "m.planche", Nom: "Planche", PileMax: 50, Tags: []string{"materiau:bois"}})

	if r, w, err := LoadRecipes("m", t.TempDir(), cat); r != nil || w != nil || err != nil {
		t.Fatalf("sans fichier : %v %v %v", r, w, err)
	}
	dir := writeRecipes(t, `{"recettes": [
		{"id": "planches", "nom": "Planches", "resultat": "m.planche", "quantite": 2, "ingredients": [{"objet": "m.bois"}]},
		{"id": "chaise", "nom": "Chaise", "resultat": "autre.chaise", "ingredients": [{"tag": "materiau:bois", "quantite": 3}]}
	]}`)
	r, w, err := LoadRecipes("m", dir, cat)
	if err != nil || len(r) != 1 || r[0].ID != "m.planches" || r[0].Qty() != 2 || r[0].Ingredients[0].Qty() != 1 {
		t.Fatalf("recettes : %+v %v", r, err)
	}
	if len(w) != 1 || !strings.Contains(w[0], "autre.chaise") {
		t.Fatalf("avertissements : %v", w)
	}

	for _, bad := range []string{
		`{"recettes": [{"id": "x", "nom": "X", "resultat": "m.bois", "ingredients": [{"objet": "m.bois", "tag": "materiau:bois"}]}]}`,
		`{"recettes": [{"id": "x", "nom": "X", "resultat": "m.bois", "ingredients": []}]}`,
		`{"recettes": [{"id": "Pas bien", "nom": "X", "resultat": "m.bois", "ingredients": [{"objet": "m.bois"}]}]}`,
		`{"recettes": [{"id": "x", "nom": "X", "resultat": "m.bois", "ingredients": [{"objet": "m.bois"}], "inconnu": 1}]}`,
	} {
		if _, _, err := LoadRecipes("m", writeRecipes(t, bad), cat); err == nil {
			t.Errorf("accepté à tort : %s", bad)
		}
	}
}

func TestTagHelpers(t *testing.T) {
	cat := NewCatalog()
	cat.Define(&Def{ID: "m.bois", Nom: "Bois", PileMax: 50, Tags: []string{"materiau:bois"}})
	cat.Define(&Def{ID: "m.planche", Nom: "Planche", PileMax: 50, Tags: []string{"materiau:bois"}})
	inv := NewInventory(4)
	inv.Cases[0] = core.Pile{Objet: "m.bois", Quantite: 2}
	inv.Cases[2] = core.Pile{Objet: "m.planche", Quantite: 2}
	if n := cat.CountTag(&inv, "materiau:bois"); n != 4 {
		t.Fatalf("CountTag = %d", n)
	}
	if cat.RemoveTag(&inv, "materiau:bois", 5) {
		t.Fatal("retrait de 5 sur 4 accepté")
	}
	if !cat.RemoveTag(&inv, "materiau:bois", 3) || inv.Cases[2].Objet != "" || inv.Cases[0].Quantite != 1 {
		t.Fatalf("RemoveTag : %+v", inv.Cases)
	}
}
