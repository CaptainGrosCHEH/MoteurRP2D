package items

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadMonsters(t *testing.T) {
	cat := NewCatalog()
	cat.Define(&Def{ID: "m.viande", Nom: "Viande", PileMax: 20})
	write := func(body string) string {
		dir := t.TempDir()
		os.WriteFile(filepath.Join(dir, "monstres.json"), []byte(body), 0o644)
		return dir
	}
	ms, w, err := LoadMonsters("m", write(`{"monstres": [
		{"id": "loup", "nom": "Loup", "icone": "🐺", "vie": 30, "attaque": 6, "aggro": 4,
		 "butin": [{"objet": "m.viande", "max": 2}, {"objet": "x.fourrure", "chance": 50}]}
	]}`), cat)
	if err != nil || len(ms) != 1 || len(w) != 1 || !strings.Contains(w[0], "x.fourrure") {
		t.Fatalf("%v %v %v", ms, w, err)
	}
	m := ms[0]
	if m.ID != "m.loup" || m.Speed() != 2 || m.Cooldown() != 1.5 || len(m.Butin) != 1 ||
		m.Butin[0].Min != 1 || m.Butin[0].Max != 2 || m.Butin[0].Chance != 100 {
		t.Fatalf("%+v", m)
	}
	for _, bad := range []string{
		`{"monstres": [{"id": "x", "nom": "X", "icone": "x", "vie": 0}]}`,
		`{"monstres": [{"id": "x", "nom": "X", "icone": "x", "vie": 5, "attaque": -1}]}`,
		`{"monstres": [{"id": "x", "nom": "X", "icone": "x", "vie": 5, "butin": [{"objet": "m.viande", "chance": 150}]}]}`,
	} {
		if _, _, err := LoadMonsters("m", write(bad), cat); err == nil {
			t.Errorf("accepté à tort : %s", bad)
		}
	}
}
