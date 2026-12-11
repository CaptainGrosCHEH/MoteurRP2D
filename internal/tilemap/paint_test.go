package tilemap

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPaintTiles(t *testing.T) {
	root := copyWorld(t)
	path := filepath.Join(root, "cartes", "village.tmj")
	m := mustLoad(t, path)
	if len(m.TileLayers) != 2 || m.TileLayers[1] != "decor" || m.GIDMax != 8 {
		t.Fatalf("%v %d", m.TileLayers, m.GIDMax)
	}
	c := Cell{5, 12}
	if !m.Walkable(c) {
		t.Fatal("case de départ bloquée")
	}
	// Tuile bloquante (rocher, gid 3) sur le décor : la case se bloque.
	nm, changed, before, err := PaintTiles(m, Paint{Layer: "decor", Kind: "cases", Cells: []TileCell{{5, 12, 3}, {6, 12, 3}}}, "")
	if err != nil || len(changed) != 2 || before[0].GID != 0 {
		t.Fatalf("%v %v %v", err, changed, before)
	}
	if nm.Walkable(c) {
		t.Fatal("case toujours franchissable")
	}
	// Annuler : on repeint l'état précédent.
	nm2, _, _, err := PaintTiles(nm, Paint{Layer: "decor", Kind: "cases", Cells: before}, "")
	if err != nil || !nm2.Walkable(c) {
		t.Fatalf("annulation : %v", err)
	}
	// Sans changement : rien n'est écrit.
	same, ch, _, err := PaintTiles(nm2, Paint{Layer: "decor", Kind: "cases", Cells: before}, "")
	if err != nil || ch != nil || same != nm2 {
		t.Fatal("peinture identique : la carte doit rester la même")
	}
	// Rectangle sur le sol, puis remplissage de la zone obtenue.
	nm3, ch, _, err := PaintTiles(nm2, Paint{Layer: "sol", Kind: "rectangle", X: 2, Y: 10, W: 3, H: 2, GID: 4}, filepath.Join(root, "h"))
	if err != nil || len(ch) != 6 {
		t.Fatalf("%v %d", err, len(ch))
	}
	g, _ := nm3.GIDs("sol")
	if g[11*40+4] != 4 {
		t.Fatal("rectangle non peint")
	}
	nm4, ch, _, err := PaintTiles(nm3, Paint{Layer: "sol", Kind: "remplissage", X: 3, Y: 11, GID: 6}, "")
	if err != nil || len(ch) != 6 {
		t.Fatalf("remplissage : %v %d", err, len(ch))
	}
	if h, _ := os.ReadDir(filepath.Join(root, "h")); len(h) != 1 {
		t.Fatal("archive absente")
	}
	// Refus.
	for _, bad := range []Paint{
		{Layer: "decor", Kind: "cases", Cells: []TileCell{{5, 12, 99}}},
		{Layer: "decor", Kind: "cases", Cells: []TileCell{{40, 12, 1}}},
		{Layer: "plafond", Kind: "cases", Cells: []TileCell{{1, 1, 1}}},
		{Layer: "sol", Kind: "rectangle", X: 0, Y: 0, W: 200, H: 200, GID: 1},
		{Layer: "sol", Kind: "pinceau"},
	} {
		if _, _, _, err := PaintTiles(nm4, bad, ""); err == nil {
			t.Errorf("accepté à tort : %+v", bad)
		}
	}
}

func TestOverlay(t *testing.T) {
	a, _, err := LoadDir("../../monde/cartes")
	if err != nil {
		t.Fatal(err)
	}
	m, _ := a.Get("village")
	free, wall := Cell{5, 12}, Cell{0, 0}
	if !m.Walkable(free) || m.Walkable(wall) {
		t.Fatal("état de départ")
	}
	m.Dynamic().Set(map[Cell]bool{free: true}, map[Cell]bool{wall: true})
	if m.Walkable(free) || !m.Walkable(wall) || m.StaticWalkable(wall) {
		t.Fatal("surcouche ignorée")
	}
	cp := *m
	cp.dyn = nil
	a.Replace(&cp)
	if nm, _ := a.Get("village"); nm.Walkable(free) {
		t.Fatal("surcouche perdue au remplacement")
	}
}
