package items

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadNPCs(t *testing.T) {
	write := func(body string) string {
		dir := t.TempDir()
		os.WriteFile(filepath.Join(dir, "pnj.json"), []byte(body), 0o644)
		return dir
	}
	if n, err := LoadNPCs("m", t.TempDir()); n != nil || err != nil {
		t.Fatal("pnj.json est facultatif")
	}
	ns, err := LoadNPCs("m", write(`{"pnj": [
		{"id": "veilleur", "nom": "Veilleur", "apparence": "🧙", "emploi_du_temps": [
			{"de": 8, "a": 20, "activite": "patrouiller", "lieux": ["a", "b"]},
			{"de": 22, "a": 6, "activite": "dormir"}
		]}
	]}`))
	if err != nil || len(ns) != 1 {
		t.Fatalf("%v %v", ns, err)
	}
	n := ns[0]
	if n.ID != "m.veilleur" || n.Speed() != 2.5 {
		t.Fatalf("%+v", n)
	}
	for h, want := range map[int]int{8: 0, 19: 0, 20: -1, 21: -1, 22: 1, 23: 1, 0: 1, 5: 1, 6: -1} {
		if i, _ := n.SlotAt(h); i != want {
			t.Errorf("à %d h : plage %d, attendu %d", h, i, want)
		}
	}
	for _, bad := range []string{
		`{"pnj": [{"id": "x", "nom": "", "apparence": "🧙"}]}`,
		`{"pnj": [{"id": "X!", "nom": "X", "apparence": "🧙"}]}`,
		`{"pnj": [{"id": "x", "nom": "X", "apparence": "🧙", "emploi_du_temps": [{"de": 8, "a": 8, "activite": "rester"}]}]}`,
		`{"pnj": [{"id": "x", "nom": "X", "apparence": "🧙", "emploi_du_temps": [{"de": 8, "a": 9, "activite": "danser"}]}]}`,
		`{"pnj": [{"id": "x", "nom": "X", "apparence": "🧙", "emploi_du_temps": [{"de": 8, "a": 9, "activite": "patrouiller", "lieux": ["a"]}]}]}`,
		`{"pnj": [{"id": "x", "nom": "X", "apparence": "🧙", "inconnu": 1}]}`,
	} {
		if _, err := LoadNPCs("m", write(bad)); err == nil {
			t.Errorf("accepté à tort : %s", bad)
		}
	}
}

func TestNPCNeedsValidation(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "pnj.json"), []byte(`{"pnj": [
		{"id": "ok", "nom": "Ok", "apparence": "🙂", "besoins": [{"id": "faim", "nom": "Faim", "hausse_par_heure": 5, "objet_tag": "nourriture"}]},
		{"id": "sans_hausse", "nom": "A", "apparence": "🙂", "besoins": [{"id": "faim", "nom": "Faim"}]},
		{"id": "patrouille", "nom": "B", "apparence": "🙂", "besoins": [{"id": "x", "nom": "X", "hausse_par_heure": 1, "activite": "patrouiller"}]},
		{"id": "seuil", "nom": "C", "apparence": "🙂", "besoins": [{"id": "x", "nom": "X", "hausse_par_heure": 1, "seuil": 150}]},
		{"id": "doublon", "nom": "D", "apparence": "🙂", "besoins": [{"id": "x", "nom": "X", "hausse_par_heure": 1}, {"id": "x", "nom": "X", "hausse_par_heure": 1}]}]}`), 0o644)
	n, err := LoadNPCs("m", dir)
	if len(n) != 1 || n[0].Need("faim").Threshold() != 70 || n[0].Need("faim").Hours() != 1 || n[0].Need("faim").Activity() != ActStay {
		t.Fatalf("%+v", n)
	}
	if err == nil || strings.Count(err.Error(), "besoin") != 4 {
		t.Fatalf("%v", err)
	}
}
