package tilemap

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// copyWorld copie les cartes et tilesets du dépôt (chemins relatifs gardés).
func copyWorld(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for _, d := range []string{"cartes", "tilesets"} {
		src := filepath.Join("../../monde", d)
		filepath.WalkDir(src, func(p string, e os.DirEntry, err error) error {
			if err != nil || e.IsDir() {
				return err
			}
			rel, _ := filepath.Rel(src, p)
			dst := filepath.Join(root, d, rel)
			os.MkdirAll(filepath.Dir(dst), 0o755)
			b, _ := os.ReadFile(p)
			return os.WriteFile(dst, b, 0o644)
		})
	}
	return root
}

func TestApplyEdit(t *testing.T) {
	root := copyWorld(t)
	path := filepath.Join(root, "cartes", "village.tmj")
	before, _ := os.ReadFile(path)
	m := mustLoad(t, path)
	backups := filepath.Join(root, "historique")

	// Ajouter un coffre (rectangle d'une case) avec un contenu.
	nm, id, err := ApplyEdit(m, Edit{Op: "ajouter", Class: ClassChest, Name: "coffre_test", X: 5, Y: 12,
		Props: map[string]any{"contenu": "base.pomme:2", "verrouille": false}}, backups, nil)
	if err != nil {
		t.Fatal(err)
	}
	o := nm.ObjectByID(id)
	if o == nil || o.Class != ClassChest || o.Cell() != (Cell{5, 12}) || o.Str("contenu") != "base.pomme:2" {
		t.Fatalf("%+v", o)
	}
	after, _ := os.ReadFile(path)
	// Le reste du fichier est intact : même début (ordre des clés gardé).
	if !strings.HasPrefix(string(after), string(before[:200])) {
		t.Fatalf("début du fichier changé :\n%s", after[:200])
	}
	if strings.Contains(string(after), `"verrouille"`) {
		t.Fatal("une valeur égale au défaut ne doit pas être écrite")
	}
	if h, _ := os.ReadDir(backups); len(h) != 1 {
		t.Fatalf("archive : %v", h)
	}

	// Point nommé : un point au centre de la case.
	nm2, pid, err := ApplyEdit(nm, Edit{Op: "ajouter", Class: ClassPoint, Name: "puits_nord", X: 3, Y: 4}, "", nil)
	if err != nil || nm2.ObjectByID(pid).Shape != ShapePoint || nm2.ObjectByID(pid).Cell() != (Cell{3, 4}) {
		t.Fatalf("%v", err)
	}
	if _, ok := nm2.Point("puits_nord"); !ok {
		t.Fatal("point non indexé")
	}

	// Déplacer, agrandir, modifier une propriété ; les autres sont gardées.
	nm3, _, err := ApplyEdit(nm2, Edit{Op: "modifier", ID: id, Name: "coffre_test", Move: true, X: 6, Y: 13, W: 2, H: 1,
		Props: map[string]any{"verrouille": true, "cle": "cle:test"}}, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	o = nm3.ObjectByID(id)
	if len(o.Cells) != 2 || o.Cell() != (Cell{6, 13}) || !o.Bool("verrouille") || o.Str("contenu") != "base.pomme:2" {
		t.Fatalf("%+v %v", o, o.Props)
	}

	stable, _ := os.ReadFile(path)
	// Refus : nom obligatoire, hors carte, classe non modifiable, type faux.
	for _, bad := range []Edit{
		{Op: "ajouter", Class: ClassChest, X: 1, Y: 1},
		{Op: "ajouter", Class: ClassObstacle, X: 39, Y: 1, W: 3, H: 1},
		{Op: "ajouter", Class: ClassDoor, Name: "x", X: 1, Y: 1},
		{Op: "ajouter", Class: ClassResource, Name: "x", X: 1, Y: 1, Props: map[string]any{"produit": "a.b", "stock": "beaucoup"}},
		{Op: "ajouter", Class: ClassResource, Name: "x", X: 1, Y: 1}, // produit obligatoire
		{Op: "supprimer", ID: 1}, // la porte de la maison
		{Op: "modifier", ID: 9999},
	} {
		if _, _, err := ApplyEdit(nm3, bad, "", nil); err == nil {
			t.Errorf("accepté à tort : %+v", bad)
		}
	}
	if unchanged, _ := os.ReadFile(path); string(unchanged) != string(stable) {
		t.Fatal("un refus a modifié le fichier")
	}

	// Suppression.
	nm4, _, err := ApplyEdit(nm3, Edit{Op: "supprimer", ID: pid}, "", nil)
	if err != nil || nm4.ObjectByID(pid) != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path + ".essai"); !os.IsNotExist(err) {
		t.Fatal("fichier d'essai laissé")
	}
}

func TestAtlasReplace(t *testing.T) {
	a, _, err := LoadDir("../../monde/cartes")
	if err != nil {
		t.Fatal(err)
	}
	m, _ := a.Get("maison")
	cp := *m
	cp.Width = 99
	a.Replace(&cp)
	if got, _ := a.Get("maison"); got.Width != 99 {
		t.Fatal("carte non remplacée")
	}
}
