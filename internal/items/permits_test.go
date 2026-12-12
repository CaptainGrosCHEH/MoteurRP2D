package items

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadPermits(t *testing.T) {
	dir := t.TempDir()
	if p, err := LoadPermits("m", dir); p != nil || err != nil {
		t.Fatal("fichier absent : rien attendu")
	}
	os.WriteFile(filepath.Join(dir, "permis.json"), []byte(`{"permis": [
		{"id": "chasse", "nom": "Permis de chasse", "prix": 10, "duree_jours": 7},
		{"id": "chasse", "nom": "Doublon"},
		{"id": "identite", "nom": "Réservé"},
		{"id": "sans_nom"},
		{"id": "negatif", "nom": "N", "prix": -1}]}`), 0o644)
	p, err := LoadPermits("m", dir)
	if len(p) != 1 || p[0].ID != "m.chasse" || p[0].Icone != "📃" || p[0].DureeJours != 7 {
		t.Fatalf("%+v", p)
	}
	if err == nil || strings.Count(err.Error(), "permis.json") != 4 {
		t.Fatalf("%v", err)
	}
}
