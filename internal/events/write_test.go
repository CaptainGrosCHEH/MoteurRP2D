package events

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/tilemap"
)

func TestDecodeCheckSave(t *testing.T) {
	atlas, _, err := tilemap.LoadDir("../../monde/cartes")
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{`{"commandes": []}`, `{"commandes": [{"message": "a"}], "x": 1}`, `{`} {
		if _, err := Decode("x", []byte(bad)); err == nil {
			t.Errorf("accepté : %s", bad)
		}
	}
	raw := []byte(`{"commandes": [{"message": "Bonjour", "nom": "Puits"}, {"teleporter": {"carte": "village", "point": "nulle_part"}}, {"donner": {"objet": "x.y"}}]}`)
	ev, err := Decode("puits", raw)
	if err != nil {
		t.Fatal(err)
	}
	errs, warns := Check(ev, atlas, nil)
	if len(errs) != 1 || !strings.Contains(errs[0].Error(), "nulle_part") || len(warns) != 1 {
		t.Fatalf("%v %v", errs, warns)
	}
	if !ValidName("puits_nord-2") || ValidName("Puits") || ValidName("../x") || ValidName("") {
		t.Fatal("noms")
	}

	dir, hist := t.TempDir(), t.TempDir()
	ok := []byte(`{"commandes":[{"message":"Bonjour","nom":"Puits"}]}`)
	ev, _ = Decode("puits", ok)
	if err := Save(ev, ok, dir, hist); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "puits.json"))
	if !strings.HasPrefix(string(b), "{\n  \"commandes\": [\n    {\n      \"message\": \"Bonjour\",") {
		t.Fatalf("mise en forme :\n%s", b)
	}
	if h, _ := os.ReadDir(hist); len(h) != 0 {
		t.Fatal("rien à archiver pour un nouveau fichier")
	}
	ev2, _ := Decode("puits", ok)
	ev2.Path = ev.Path
	if err := Save(ev2, ok, dir, hist); err != nil {
		t.Fatal(err)
	}
	if h, _ := os.ReadDir(hist); len(h) != 1 {
		t.Fatal("ancienne version non archivée")
	}

	lib := NewLibrary(&Event{Name: "a"})
	lib2 := lib.With(ev)
	if _, ok := lib.Get("puits"); ok {
		t.Fatal("With ne doit pas modifier l'original")
	}
	if _, ok := lib2.Get("puits"); !ok || lib2.Len() != 2 {
		t.Fatal("With")
	}
}
