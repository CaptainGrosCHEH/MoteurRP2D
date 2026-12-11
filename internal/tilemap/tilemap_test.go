package tilemap

import (
	"bytes"
	"compress/zlib"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// --- Aides pour fabriquer des cartes de test ---

type testMap struct {
	w, h    int
	ground  []uint32
	layers  []map[string]any
	objects []map[string]any
	tiles   []map[string]any // tuiles du tileset intégré
	extra   map[string]any
}

func newTestMap(w, h int) *testMap {
	g := make([]uint32, w*h)
	for i := range g {
		g[i] = 1
	}
	return &testMap{w: w, h: h, ground: g, extra: map[string]any{}}
}

// wall pose la tuile 2 (bloquante) sur les cases données.
func (t *testMap) wall(cells ...Cell) {
	for _, c := range cells {
		t.ground[c.Y*t.w+c.X] = 2
	}
}

func (t *testMap) obj(o map[string]any) { t.objects = append(t.objects, o) }

func rect(id int, name, class string, cx, cy, cw, ch int, props ...map[string]any) map[string]any {
	o := map[string]any{"id": id, "name": name, "type": class,
		"x": cx * 32, "y": cy * 32, "width": cw * 32, "height": ch * 32}
	if len(props) > 0 {
		o["properties"] = props
	}
	return o
}

func point(id int, name string, cx, cy int) map[string]any {
	return map[string]any{"id": id, "name": name, "type": "point", "point": true,
		"x": cx*32 + 16, "y": cy*32 + 16}
}

func prop(name, typ string, v any) map[string]any {
	return map[string]any{"name": name, "type": typ, "value": v}
}

func (t *testMap) write(tb testing.TB, dir, name string) string {
	tb.Helper()
	tiles := t.tiles
	if tiles == nil {
		tiles = []map[string]any{{"id": 1, "properties": []any{prop("bloquant", "bool", true)}}}
	}
	layers := []map[string]any{{"type": "tilelayer", "name": "sol", "width": t.w, "height": t.h, "data": t.ground}}
	layers = append(layers, t.layers...)
	layers = append(layers, map[string]any{"type": "objectgroup", "name": "objets", "objects": t.objects})
	m := map[string]any{
		"type": "map", "orientation": "orthogonal", "infinite": false,
		"width": t.w, "height": t.h, "tilewidth": 32, "tileheight": 32,
		"layers":   layers,
		"tilesets": []any{map[string]any{"firstgid": 1, "name": "t", "tilecount": 4, "tiles": tiles}},
	}
	for k, v := range t.extra {
		m[k] = v
	}
	b, err := json.Marshal(m)
	if err != nil {
		tb.Fatal(err)
	}
	p := filepath.Join(dir, name+".tmj")
	if err := os.WriteFile(p, b, 0o644); err != nil {
		tb.Fatal(err)
	}
	return p
}

func mustLoad(t *testing.T, path string) *Map {
	t.Helper()
	m, _, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// --- Cartes livrées dans le dépôt ---

func TestRepositoryMaps(t *testing.T) {
	a, warnings, err := LoadDir("../../monde/cartes")
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) > 0 {
		t.Errorf("avertissements : %v", warnings)
	}
	if got := strings.Join(a.Names(), ","); got != "crypte,maison,village" {
		t.Fatalf("cartes : %s", got)
	}
	v, _ := a.Get("village")
	door, ok := v.DoorAt(Cell{10, 9})
	if !ok || door.Str("carte_cible") != "maison" || door.Str("point_cible") != "entree" {
		t.Fatalf("porte du village : %+v", door)
	}
	if !v.Walkable(Cell{10, 9}) || v.Walkable(Cell{8, 9}) || v.Walkable(Cell{0, 0}) {
		t.Fatal("collisions de la maison du village incorrectes")
	}
	if v.Walkable(Cell{21, 17}) {
		t.Fatal("le puits (obstacle) doit bloquer")
	}
	if zs := v.ZonesAt(Cell{20, 15}); len(zs) != 1 || zs[0].Name != "place du village" {
		t.Fatalf("zones en (20 ; 15) : %v", zs)
	}
	ev := v.ObjectsOf(ClassEvent)[0]
	if ev.Str("declencheur") != "action" || ev.Bool("une_fois") {
		t.Fatal("valeurs par défaut de l'événement non appliquées")
	}
	m, _ := a.Get("maison")
	if z := m.ObjectsOf(ClassZone)[0]; len(z.Cells) != 10*8 {
		t.Fatalf("zone polygone : %d cases, attendu 80", len(z.Cells))
	}
	if !m.ObjectsOf(ClassChest)[0].Bool("verrouille") {
		t.Fatal("coffre de la maison non verrouillé")
	}
	// Aller du village jusqu'à la porte de la maison.
	dep, _ := v.Point("depart")
	path, ok := v.FindPath(dep.Cell(), door.Cell(), 0)
	if !ok || path[len(path)-1] != door.Cell() {
		t.Fatal("pas de chemin du départ à la porte")
	}
}

// --- Fichier projet Tiled ---

func TestProjectFileIsUpToDate(t *testing.T) {
	want, err := ProjectFile()
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile("../../monde/moteurrp2d.tiled-project")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatal("monde/moteurrp2d.tiled-project n'est plus à jour : lancer « moteurrp2d -projet-tiled monde/moteurrp2d.tiled-project »")
	}
	var parsed map[string]any
	if err := json.Unmarshal(got, &parsed); err != nil {
		t.Fatal(err)
	}
}

// --- Validation ---

func TestValidationErrors(t *testing.T) {
	tm := newTestMap(5, 5)
	tm.obj(rect(1, "", ClassDoor, 1, 1, 1, 1))                                            // propriétés obligatoires absentes
	tm.obj(point(2, "a", 2, 2))                                                           //
	tm.obj(point(3, "a", 3, 3))                                                           // nom en double
	tm.obj(rect(4, "", ClassChest, 0, 0, 1, 1))                                           // nom obligatoire
	tm.obj(rect(5, "z", ClassEvent, 0, 0, 1, 1, prop("declencheur", "string", "jamais"))) // valeur d'énumération
	tm.obj(rect(6, "", ClassNPCSpawn, 0, 0, 1, 1, prop("pnj", "string", "x"), prop("nombre", "string", "trois")))
	tm.obj(rect(7, "", "inconnue", 0, 0, 1, 1))
	_, warnings, err := Load(tm.write(t, t.TempDir(), "carte"))
	if err == nil {
		t.Fatal("erreurs non détectées")
	}
	msg := err.Error()
	for _, want := range []string{"#1", "carte_cible", "#3", "déjà utilisé", "#4", "nom est obligatoire", "#5", "jamais", "#6", "entier"} {
		if !strings.Contains(msg, want) {
			t.Errorf("message sans %q :\n%s", want, msg)
		}
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], "inconnue") {
		t.Errorf("avertissements : %v", warnings)
	}
}

func TestRejectedMaps(t *testing.T) {
	dir := t.TempDir()
	tm := newTestMap(3, 3)
	tm.extra["infinite"] = true
	if _, _, err := Load(tm.write(t, dir, "infinie")); err == nil || !strings.Contains(err.Error(), "infinie") {
		t.Fatalf("carte infinie : %v", err)
	}
	tm = newTestMap(3, 3)
	tm.obj(map[string]any{"id": 1, "type": "zone", "name": "z", "x": 0, "y": 0, "width": 32, "height": 32, "rotation": 45})
	if _, _, err := Load(tm.write(t, dir, "rotation")); err == nil {
		t.Fatal("objet tourné accepté")
	}
}

func TestDoorLinks(t *testing.T) {
	dir := t.TempDir()
	a := newTestMap(4, 4)
	a.obj(rect(1, "", ClassDoor, 0, 0, 1, 1, prop("carte_cible", "string", "b"), prop("point_cible", "string", "arrivee")))
	a.obj(rect(2, "", ClassDoor, 1, 0, 1, 1, prop("carte_cible", "string", "absente"), prop("point_cible", "string", "x")))
	a.write(t, dir, "a")
	b := newTestMap(4, 4)
	b.obj(point(1, "autre", 1, 1))
	b.write(t, dir, "b")
	_, _, err := LoadDir(dir)
	if err == nil || !strings.Contains(err.Error(), `point "arrivee" introuvable`) ||
		!strings.Contains(err.Error(), `carte cible "absente"`) {
		t.Fatalf("liens de portes : %v", err)
	}
}

// --- Collisions et formats ---

func TestCollisionSources(t *testing.T) {
	tm := newTestMap(4, 3)
	tm.wall(Cell{0, 0})
	// Tuile bloquante retournée horizontalement : toujours bloquante.
	tm.ground[1] = 2 | flipH
	// Calque nommé « collisions » : toute tuile bloque, même non bloquante.
	coll := make([]uint32, 12)
	coll[2] = 1
	tm.layers = append(tm.layers, map[string]any{"type": "tilelayer", "name": "Collisions", "width": 4, "height": 3, "data": coll})
	// Groupe de calques contenant un obstacle.
	tm.layers = append(tm.layers, map[string]any{"type": "group", "name": "g", "layers": []any{
		map[string]any{"type": "objectgroup", "name": "o", "objects": []any{rect(9, "", ClassObstacle, 3, 0, 1, 1)}},
	}})
	m := mustLoad(t, tm.write(t, t.TempDir(), "c"))
	for x := range 4 {
		if m.Walkable(Cell{x, 0}) {
			t.Errorf("case (%d ; 0) franchissable", x)
		}
	}
	if !m.Walkable(Cell{0, 1}) || m.BlockedCount() != 4 {
		t.Fatalf("%d cases bloquées", m.BlockedCount())
	}
}

func TestBase64ZlibData(t *testing.T) {
	tm := newTestMap(3, 2)
	gids := []uint32{1, 2, 1, 1, 1, 2}
	var raw bytes.Buffer
	binary.Write(&raw, binary.LittleEndian, gids)
	var z bytes.Buffer
	zw := zlib.NewWriter(&z)
	zw.Write(raw.Bytes())
	zw.Close()
	tm.layers = nil
	tm.ground = nil
	dir := t.TempDir()
	p := tm.write(t, dir, "b64")
	// Remplace le calque sol par une version encodée.
	var m map[string]any
	b, _ := os.ReadFile(p)
	json.Unmarshal(b, &m)
	layer := m["layers"].([]any)[0].(map[string]any)
	layer["encoding"], layer["compression"] = "base64", "zlib"
	layer["data"] = base64.StdEncoding.EncodeToString(z.Bytes())
	b, _ = json.Marshal(m)
	os.WriteFile(p, b, 0o644)

	mp := mustLoad(t, p)
	if mp.Walkable(Cell{1, 0}) || mp.Walkable(Cell{2, 1}) || !mp.Walkable(Cell{0, 0}) {
		t.Fatal("données base64+zlib mal lues")
	}
}

func TestExternalTSX(t *testing.T) {
	dir := t.TempDir()
	tsx := `<?xml version="1.0" encoding="UTF-8"?>
<tileset version="1.10" name="ext" tilewidth="32" tileheight="32" tilecount="4" columns="4">
 <image source="x.png" width="128" height="32"/>
 <tile id="3"><properties><property name="bloquant" type="bool" value="true"/></properties></tile>
</tileset>`
	os.WriteFile(filepath.Join(dir, "ext.tsx"), []byte(tsx), 0o644)
	m := map[string]any{"type": "map", "orientation": "orthogonal", "width": 2, "height": 1,
		"tilewidth": 32, "tileheight": 32,
		"layers":   []any{map[string]any{"type": "tilelayer", "name": "sol", "width": 2, "height": 1, "data": []int{1, 4}}},
		"tilesets": []any{map[string]any{"firstgid": 1, "source": "ext.tsx"}}}
	b, _ := json.Marshal(m)
	p := filepath.Join(dir, "ext.tmj")
	os.WriteFile(p, b, 0o644)
	mp := mustLoad(t, p)
	if !mp.Walkable(Cell{0, 0}) || mp.Walkable(Cell{1, 0}) {
		t.Fatal("tileset .tsx mal lu")
	}
}

func TestObjectShapes(t *testing.T) {
	tm := newTestMap(10, 10)
	tm.obj(map[string]any{"id": 1, "name": "e", "type": "zone", "ellipse": true, "x": 0, "y": 0, "width": 160, "height": 160})
	// Tuile-objet : ancrée en bas à gauche.
	tm.obj(map[string]any{"id": 2, "name": "t", "type": "zone", "gid": 1, "x": 160, "y": 192, "width": 32, "height": 32})
	// Rectangle minuscule : la case qui contient son coin.
	tm.obj(map[string]any{"id": 3, "name": "m", "type": "zone", "x": 230, "y": 230, "width": 4, "height": 4})
	m := mustLoad(t, tm.write(t, t.TempDir(), "formes"))
	zs := m.ObjectsOf(ClassZone)
	if len(zs[0].Cells) != 25-4 { // cercle de 5×5 cases : les 4 coins sont dehors
		t.Errorf("ellipse : %v", zs[0].Cells)
	}
	if len(zs[1].Cells) != 1 || zs[1].Cell() != (Cell{5, 5}) {
		t.Errorf("tuile-objet : %v", zs[1].Cells)
	}
	if len(zs[2].Cells) != 1 || zs[2].Cell() != (Cell{7, 7}) {
		t.Errorf("petit rectangle : %v", zs[2].Cells)
	}
}

// --- Recherche de chemin ---

func checkPath(t *testing.T, m *Map, from Cell, path []Cell) {
	t.Helper()
	prev := from
	for _, c := range path {
		dx, dy := c.X-prev.X, c.Y-prev.Y
		if abs(dx) > 1 || abs(dy) > 1 || (dx == 0 && dy == 0) {
			t.Fatalf("saut de %s à %s", prev, c)
		}
		if !m.Walkable(c) {
			t.Fatalf("case bloquée %s dans le chemin", c)
		}
		if dx != 0 && dy != 0 && (!m.Walkable(Cell{prev.X + dx, prev.Y}) || !m.Walkable(Cell{prev.X, prev.Y + dy})) {
			t.Fatalf("coin coupé entre %s et %s", prev, c)
		}
		prev = c
	}
}

func TestFindPath(t *testing.T) {
	// 7×5, mur vertical en x=3 sauf en bas.
	tm := newTestMap(7, 5)
	tm.wall(Cell{3, 0}, Cell{3, 1}, Cell{3, 2}, Cell{3, 3})
	m := mustLoad(t, tm.write(t, t.TempDir(), "chemin"))

	// Ligne droite : 4 pas.
	if p, ok := m.FindPath(Cell{0, 4}, Cell{4, 4}, 0); !ok || len(p) != 4 {
		t.Fatalf("ligne droite : %v %v", p, ok)
	}
	// Contournement du mur.
	from, to := Cell{1, 0}, Cell{5, 0}
	p, ok := m.FindPath(from, to, 0)
	if !ok || p[len(p)-1] != to {
		t.Fatalf("contournement : %v", p)
	}
	checkPath(t, m, from, p)
	cost := 0
	prev := from
	for _, c := range p {
		if c.X != prev.X && c.Y != prev.Y {
			cost += costDiagonal
		} else {
			cost += costStraight
		}
		prev = c
	}
	// Optimal : descendre jusqu'en (2,4) (1 diagonale + 3 pas), passer par
	// (3,4) jusqu'en (4,4) (2 pas), remonter en (5,0) (1 diagonale + 3 pas).
	// Les diagonales qui frôlent le bout du mur (3,3) sont interdites.
	if cost != 2*costDiagonal+8*costStraight {
		t.Fatalf("coût %d : %v", cost, p)
	}
	// Déterminisme.
	p2, _ := m.FindPath(from, to, 0)
	if len(p) != len(p2) {
		t.Fatal("résultat non déterministe")
	}
	for i := range p {
		if p[i] != p2[i] {
			t.Fatal("résultat non déterministe")
		}
	}
	// Cas limites.
	if p, ok := m.FindPath(from, from, 0); !ok || len(p) != 0 {
		t.Fatal("départ = arrivée")
	}
	if _, ok := m.FindPath(from, Cell{3, 0}, 0); ok {
		t.Fatal("arrivée sur un mur acceptée")
	}
	if _, ok := m.FindPath(from, Cell{50, 0}, 0); ok {
		t.Fatal("arrivée hors carte acceptée")
	}
	if _, ok := m.FindPath(from, to, 3); ok {
		t.Fatal("limite de recherche ignorée")
	}
}

func TestNoPathWhenEnclosed(t *testing.T) {
	tm := newTestMap(5, 5)
	tm.wall(Cell{1, 1}, Cell{2, 1}, Cell{3, 1}, Cell{1, 2}, Cell{3, 2}, Cell{1, 3}, Cell{2, 3}, Cell{3, 3})
	m := mustLoad(t, tm.write(t, t.TempDir(), "enclos"))
	if _, ok := m.FindPath(Cell{0, 0}, Cell{2, 2}, 0); ok {
		t.Fatal("chemin vers une case enclose")
	}
}

func BenchmarkFindPath100x100(b *testing.B) {
	tm := newTestMap(100, 100)
	for y := 0; y < 95; y++ { // mur avec un seul passage en bas
		tm.wall(Cell{50, y})
	}
	m, _, err := Load(tm.write(b, b.TempDir(), "grand"))
	if err != nil {
		b.Fatal(err)
	}
	for b.Loop() {
		if _, ok := m.FindPath(Cell{0, 0}, Cell{99, 0}, 0); !ok {
			b.Fatal("pas de chemin")
		}
	}
}
