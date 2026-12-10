package items

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadEffects(t *testing.T) {
	write := func(body string) string {
		dir := t.TempDir()
		os.WriteFile(filepath.Join(dir, "effets.json"), []byte(body), 0o644)
		return dir
	}
	fx, err := LoadEffects("m", write(`{"effets": [
		{"id": "poison", "nom": "Poison", "duree_minutes": 60, "par_heure": {"vie": -5}, "tags": ["poison"]},
		{"id": "vite", "nom": "Vite", "duree_minutes": 30, "bonus": {"vitesse": 0.5}}
	]}`))
	if err != nil || len(fx) != 2 || fx[0].ID != "m.poison" || !fx[0].HasTag("poison") || fx[1].Bonus["vitesse"] != 0.5 {
		t.Fatalf("%+v %v", fx, err)
	}
	for _, bad := range []string{
		`{"effets": [{"id": "x", "nom": "X", "duree_minutes": 0}]}`,
		`{"effets": [{"id": "x", "nom": "X", "duree_minutes": 5, "par_heure": {"mana": 1}}]}`,
		`{"effets": [{"id": "x", "nom": "X", "duree_minutes": 5, "bonus": {"Vitesse": 1}}]}`,
	} {
		if _, err := LoadEffects("m", write(bad)); err == nil {
			t.Errorf("accepté à tort : %s", bad)
		}
	}
	if fx, err := LoadEffects("m", t.TempDir()); fx != nil || err != nil {
		t.Fatal("sans fichier")
	}
}

func TestItemBonusNeedsSlot(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "objets.json"), []byte(`{"objets": [
		{"id": "a", "nom": "A", "bonus": {"force": 1}}
	]}`), 0o644)
	if err := NewCatalog().LoadModule("m", dir); err == nil {
		t.Fatal("bonus sans emplacement accepté")
	}
	os.WriteFile(filepath.Join(dir, "objets.json"), []byte(`{"objets": [
		{"id": "a", "nom": "A", "emplacement": "tete", "bonus": {"defense": 1}},
		{"id": "p", "nom": "P", "soin": 10}
	]}`), 0o644)
	c := NewCatalog()
	if err := c.LoadModule("m", dir); err != nil {
		t.Fatal(err)
	}
	if p, _ := c.Get("m.p"); !p.Utilisable {
		t.Fatal("un objet qui soigne doit être utilisable")
	}
}
