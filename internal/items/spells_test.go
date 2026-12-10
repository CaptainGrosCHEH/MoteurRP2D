package items

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadSpells(t *testing.T) {
	write := func(body string) string {
		dir := t.TempDir()
		os.WriteFile(filepath.Join(dir, "sorts.json"), []byte(body), 0o644)
		return dir
	}
	sp, err := LoadSpells("m", write(`{"sorts": [
		{"id": "feu", "nom": "Feu", "icone": "🔥", "mana": 10, "cible": "monstre", "degats": 8},
		{"id": "soin", "nom": "Soin", "icone": "💚", "mana": 5, "recharge_s": 4, "cible": "soi", "soin": 20}
	]}`))
	if err != nil || len(sp) != 2 || sp[0].ID != "m.feu" || sp[0].Range() != 5 || sp[0].Cooldown() != 1 || sp[1].Cooldown() != 4 {
		t.Fatalf("%+v %v", sp, err)
	}
	for _, bad := range []string{
		`{"sorts": [{"id": "x", "nom": "X", "icone": "x", "cible": "ailleurs", "degats": 1}]}`,
		`{"sorts": [{"id": "x", "nom": "X", "icone": "x", "cible": "monstre"}]}`,
		`{"sorts": [{"id": "x", "nom": "X", "icone": "x", "cible": "soi"}]}`,
		`{"sorts": [{"id": "x", "nom": "X", "icone": "x", "cible": "soi", "soin": 1, "mana": -2}]}`,
	} {
		if _, err := LoadSpells("m", write(bad)); err == nil {
			t.Errorf("accepté à tort : %s", bad)
		}
	}
}
