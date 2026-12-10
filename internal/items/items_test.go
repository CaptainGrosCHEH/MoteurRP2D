package items

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/core"
)

func catalog() *Catalog {
	c := NewCatalog()
	c.Define(&Def{ID: "t.pomme", Nom: "Pomme", PileMax: 5, Tags: []string{"nourriture"}})
	c.Define(&Def{ID: "t.hache", Nom: "Hache", Tags: []string{"outil:hache"}, Emplacement: "main_droite"})
	return c
}

func TestAddRemoveCount(t *testing.T) {
	c := catalog()
	inv := NewInventory(3)
	if left := c.Add(&inv, "t.pomme", 7); left != 0 {
		t.Fatalf("reste %d", left)
	}
	// 5 + 2 sur deux cases.
	if inv.Cases[0] != (core.Pile{Objet: "t.pomme", Quantite: 5}) || inv.Cases[1].Quantite != 2 {
		t.Fatalf("%+v", inv.Cases)
	}
	if c.Room(&inv, "t.pomme") != 3+5 || c.Room(&inv, "t.hache") != 1 {
		t.Fatalf("place : %d %d", c.Room(&inv, "t.pomme"), c.Room(&inv, "t.hache"))
	}
	// La hache prend la dernière case ; plus de place pour une seconde.
	if c.Add(&inv, "t.hache", 2) != 1 {
		t.Fatal("une hache ne devait pas tenir")
	}
	if Count(&inv, "t.pomme") != 7 || Count(&inv, "t.hache") != 1 {
		t.Fatal("comptes")
	}
	if Remove(&inv, "t.pomme", 8) || Count(&inv, "t.pomme") != 7 {
		t.Fatal("retrait partiel interdit")
	}
	if !Remove(&inv, "t.pomme", 3) || Count(&inv, "t.pomme") != 4 || inv.Cases[1].Quantite != 0 {
		t.Fatalf("retrait : %+v", inv.Cases)
	}
	if !c.HasTag(&inv, nil, "outil:hache") || c.HasTag(&inv, nil, "outil:pioche") {
		t.Fatal("tags")
	}
	eq := &core.Equipement{Emplacements: map[string]core.Pile{"tete": {Objet: "t.hache", Quantite: 1}}}
	if !c.HasTag(nil, eq, "outil:hache") {
		t.Fatal("tag dans l'équipement")
	}
}

func TestAddAllIsAtomic(t *testing.T) {
	c := catalog()
	inv := NewInventory(1)
	if c.AddAll(&inv, []core.Pile{{Objet: "t.pomme", Quantite: 3}, {Objet: "t.hache", Quantite: 1}}) {
		t.Fatal("tout ne pouvait pas tenir")
	}
	if !inv.Cases[0].Vide() {
		t.Fatal("rien ne devait changer")
	}
}

func TestParseList(t *testing.T) {
	l, err := ParseList(" base.pomme:3, base.pain ,,base.cle_maison:1")
	if err != nil || len(l) != 3 || l[0].Quantite != 3 || l[1] != (core.Pile{Objet: "base.pain", Quantite: 1}) {
		t.Fatalf("%v %v", l, err)
	}
	if _, err := ParseList("base.pomme:zéro"); err == nil {
		t.Fatal("quantité invalide acceptée")
	}
}

func TestLoadModule(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "objets.json"), []byte(`{"objets": [
		{"id": "pomme", "nom": "Pomme", "pile_max": 20, "consommable": true},
		{"id": "Mauvais", "nom": "x"},
		{"id": "casque", "nom": "Casque", "emplacement": "chapeau"},
		{"id": "pile", "nom": "x", "emplacement": "tete", "pile_max": 3},
		{"id": "tag", "nom": "x", "tags": ["Outil Hache"]}
	]}`), 0o644)
	c := NewCatalog()
	err := c.LoadModule("m", dir)
	for _, want := range []string{"Mauvais", "chapeau", "empilable", "Outil Hache"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("erreur sans %q : %v", want, err)
		}
	}
	d, ok := c.Get("m.pomme")
	if !ok || !d.Utilisable || d.Module != "m" {
		t.Fatalf("%+v", d)
	}
	// Le module « base » du dépôt est valide.
	if err := NewCatalog().LoadModule("base", "../../modules/base"); err != nil {
		t.Fatal(err)
	}
}
