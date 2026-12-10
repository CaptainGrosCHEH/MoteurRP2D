package items

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadFarm(t *testing.T) {
	cat := NewCatalog()
	cat.Define(&Def{ID: "m.graine", Nom: "Graine", PileMax: 50, Posable: true})
	cat.Define(&Def{ID: "m.carotte", Nom: "Carotte", PileMax: 50})
	cat.Define(&Def{ID: "m.poule", Nom: "Poule", PileMax: 5, Posable: true})
	cat.Define(&Def{ID: "m.oeuf", Nom: "Œuf", PileMax: 30})
	write := func(body string) string {
		dir := t.TempDir()
		os.WriteFile(filepath.Join(dir, "ferme.json"), []byte(body), 0o644)
		return dir
	}
	crops, animals, w, err := LoadFarm("m", write(`{
		"cultures": [
			{"id": "carotte", "nom": "Carottes", "graine": "m.graine", "produit": "m.carotte", "quantite": 3, "croissance_heures": 12, "etapes": ["a", "b", "c"]},
			{"id": "ble", "nom": "Blé", "graine": "x.graine", "produit": "m.carotte", "croissance_heures": 12, "etapes": ["a", "b"]}
		],
		"animaux": [
			{"id": "poule", "nom": "Poule", "objet": "m.poule", "icone": "🐔", "nourriture": "aliment:volaille", "produit": "m.oeuf", "production_heures": 8}
		]}`), cat)
	if err != nil || len(crops) != 1 || len(animals) != 1 || len(w) != 1 || !strings.Contains(w[0], "x.graine") {
		t.Fatalf("%v %v %v %v", crops, animals, w, err)
	}
	c := crops[0]
	if c.ID != "m.carotte" || c.Stage(0) != "a" || c.Stage(6) != "b" || c.Stage(12) != "c" || c.Mature(11.9) || !c.Mature(12) {
		t.Fatalf("stades : %+v", c)
	}
	if a := animals[0]; a.ID != "m.poule" || a.Qty() != 1 || a.Max() != 3 {
		t.Fatalf("animal : %+v", a)
	}
	for _, bad := range []string{
		`{"cultures": [{"id": "x", "nom": "X", "graine": "m.carotte", "produit": "m.carotte", "croissance_heures": 1, "etapes": ["a", "b"]}]}`,
		`{"cultures": [{"id": "x", "nom": "X", "graine": "m.graine", "produit": "m.carotte", "croissance_heures": 0, "etapes": ["a", "b"]}]}`,
		`{"cultures": [{"id": "x", "nom": "X", "graine": "m.graine", "produit": "m.carotte", "croissance_heures": 1, "etapes": ["a"]}]}`,
		`{"animaux": [{"id": "x", "nom": "X", "objet": "m.oeuf", "icone": "e", "produit": "m.oeuf", "production_heures": 1}]}`,
	} {
		if _, _, _, err := LoadFarm("m", write(bad), cat); err == nil {
			t.Errorf("accepté à tort : %s", bad)
		}
	}
}
