// Package tilemap charge les cartes dessinées dans Tiled (export JSON .tmj),
// en extrait ce qui compte pour le serveur (collisions, objets typés, zones,
// portes) et calcule des chemins.
//
// Coordonnées : une case est repérée par (X, Y) entiers, (0, 0) en haut à
// gauche. Une position continue (float64) a pour case sa partie entière.
package tilemap

import (
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strings"
)

// Cell est une case de la carte.
type Cell struct {
	X int `json:"x"`
	Y int `json:"y"`
}

func (c Cell) String() string { return fmt.Sprintf("(%d ; %d)", c.X, c.Y) }

// Shape est la forme d'un objet Tiled.
type Shape int

const (
	ShapeRect Shape = iota
	ShapePoint
	ShapeEllipse
	ShapePolygon
)

// Object est un objet d'un calque d'objets, avec ses propriétés (valeurs
// par défaut de sa classe incluses).
type Object struct {
	ID    int
	Name  string
	Class string
	Shape Shape
	// Rectangle englobant, en pixels.
	X, Y, W, H float64
	Polygon    []rawPoint // relatif à (X, Y)
	Props      map[string]any
	// Cells : cases couvertes (centre de la case dans la forme). Un point
	// ou un objet trop petit couvre au moins la case qui le contient.
	Cells []Cell
}

// Str renvoie une propriété texte.
func (o *Object) Str(name string) string { s, _ := o.Props[name].(string); return s }

// Int renvoie une propriété entière.
func (o *Object) Int(name string) int { n, _ := o.Props[name].(int); return n }

// Bool renvoie une propriété booléenne.
func (o *Object) Bool(name string) bool { b, _ := o.Props[name].(bool); return b }

// Cell renvoie la case principale de l'objet (la première couverte).
func (o *Object) Cell() Cell { return o.Cells[0] }

func (o *Object) label() string {
	if o.Name != "" {
		return fmt.Sprintf("objet #%d « %s »", o.ID, o.Name)
	}
	return fmt.Sprintf("objet #%d", o.ID)
}

// Map est une carte chargée.
type Map struct {
	Name                  string
	Path                  string
	Width, Height         int
	TileWidth, TileHeight int
	blocked               []bool
	dyn                   *Overlay
	Objects               []*Object
	// TileLayers : calques de tuiles (« groupe/calque » dans un groupe).
	TileLayers []string
	// GIDMax : plus grand identifiant de tuile des tilesets de la carte.
	GIDMax uint32
	// Interieur : propriété de carte « interieur » (maison, crypte) : pas de
	// météo.
	Interieur bool
	// Index par classe, dans l'ordre des identifiants d'objets.
	byClass map[string][]*Object
	points  map[string]*Object
	doorAt  map[Cell]*Object
}

// Index renvoie l'indice d'une case dans les tableaux à plat.
func (m *Map) index(c Cell) int { return c.Y*m.Width + c.X }

// InBounds indique si la case est dans la carte.
func (m *Map) InBounds(c Cell) bool {
	return c.X >= 0 && c.Y >= 0 && c.X < m.Width && c.Y < m.Height
}

// Walkable indique si la case est dans la carte et franchissable.
func (m *Map) Walkable(c Cell) bool {
	if !m.InBounds(c) {
		return false
	}
	blocked, freed := m.dyn.state(c)
	return !blocked && (!m.blocked[m.index(c)] || freed)
}

// StaticWalkable : franchissable d'après la carte seule (tuiles, obstacles).
func (m *Map) StaticWalkable(c Cell) bool { return m.InBounds(c) && !m.blocked[m.index(c)] }

// BlockedCount renvoie le nombre de cases infranchissables.
func (m *Map) BlockedCount() int {
	n := 0
	for _, b := range m.blocked {
		if b {
			n++
		}
	}
	return n
}

// ObjectsOf renvoie les objets d'une classe.
func (m *Map) ObjectsOf(class string) []*Object { return m.byClass[class] }

// Point renvoie l'objet « point » portant ce nom.
func (m *Map) Point(name string) (*Object, bool) {
	p, ok := m.points[name]
	return p, ok
}

// DoorAt renvoie la porte qui couvre la case, s'il y en a une.
func (m *Map) DoorAt(c Cell) (*Object, bool) {
	d, ok := m.doorAt[c]
	return d, ok
}

// ZonesAt renvoie les zones qui couvrent la case.
func (m *Map) ZonesAt(c Cell) []*Object {
	var out []*Object
	for _, z := range m.byClass[ClassZone] {
		if slices.Contains(z.Cells, c) {
			out = append(out, z)
		}
	}
	return out
}

// Load charge une carte Tiled (.tmj). Les erreurs de contenu sont toutes
// rassemblées pour que l'auteur puisse les corriger d'un coup ; warnings
// liste ce qui est suspect sans être bloquant.
func Load(path string) (m *Map, warnings []string, err error) {
	name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	raw, err := readRawMap(path)
	if err != nil {
		return nil, nil, err
	}
	var errs []error
	fail := func(format string, a ...any) { errs = append(errs, fmt.Errorf(format, a...)) }

	switch {
	case raw.Infinite:
		return nil, nil, errors.New("carte infinie non gérée : décocher « Infinie » dans les propriétés de la carte")
	case raw.Orientation != "orthogonal":
		return nil, nil, fmt.Errorf("orientation %q non gérée (orthogonale seulement)", raw.Orientation)
	case raw.Width <= 0 || raw.Height <= 0 || raw.TileWidth <= 0 || raw.TileHeight <= 0:
		return nil, nil, errors.New("dimensions de carte invalides")
	}
	if err := resolveTilesets(raw, filepath.Dir(path)); err != nil {
		return nil, nil, err
	}

	m = &Map{
		Name: name, Path: path,
		Width: raw.Width, Height: raw.Height, TileWidth: raw.TileWidth, TileHeight: raw.TileHeight,
		blocked: make([]bool, raw.Width*raw.Height),
		byClass: map[string][]*Object{},
		points:  map[string]*Object{},
		doorAt:  map[Cell]*Object{},
	}

	if mp, err := decodeProperties(raw.Properties); err == nil {
		m.Interieur, _ = mp["interieur"].(bool)
	}
	for _, ts := range raw.Tilesets {
		if last := ts.FirstGID + uint32(max(ts.TileCount, 1)) - 1; last > m.GIDMax {
			m.GIDMax = last
		}
	}
	blockingGIDs, err := blockingTiles(raw.Tilesets)
	if err != nil {
		return nil, nil, err
	}

	// Parcours des calques (groupes compris).
	var walk func(layers []rawLayer, prefix string)
	walk = func(layers []rawLayer, prefix string) {
		for _, l := range layers {
			lname := prefix + l.Name
			switch l.Type {
			case "group":
				walk(l.Layers, lname+"/")
			case "tilelayer":
				m.TileLayers = append(m.TileLayers, lname)
				if l.Width != m.Width || l.Height != m.Height {
					fail("calque %q : taille %d×%d différente de la carte", lname, l.Width, l.Height)
					continue
				}
				gids, err := decodeTileData(l)
				if err != nil {
					fail("calque %q : %w", lname, err)
					continue
				}
				collisionLayer := isCollisionLayer(l)
				for i, g := range gids {
					g &^= gidFlags
					if g == 0 {
						continue
					}
					if collisionLayer || blockingGIDs[g] {
						m.blocked[i] = true
					}
				}
			case "objectgroup":
				for _, ro := range l.Objects {
					o, err := m.buildObject(ro)
					if err != nil {
						fail("calque %q, objet #%d %q : %w", lname, ro.ID, ro.Name, err)
						continue
					}
					m.Objects = append(m.Objects, o)
				}
			case "imagelayer":
				// Décor pur : rien à faire côté serveur.
			default:
				warnings = append(warnings, fmt.Sprintf("calque %q : type %q ignoré", lname, l.Type))
			}
		}
	}
	walk(raw.Layers, "")

	slices.SortFunc(m.Objects, func(a, b *Object) int { return a.ID - b.ID })
	for _, o := range m.Objects {
		if o.Class == "" {
			continue
		}
		def, known := ClassByName(o.Class)
		if !known {
			warnings = append(warnings, fmt.Sprintf("%s : classe %q inconnue, ignorée", o.label(), o.Class))
			continue
		}
		if err := applyClass(def, o.Props); err != nil {
			fail("%s (%s) : %w", o.label(), o.Class, err)
			continue
		}
		if def.NameRequired {
			if o.Name == "" {
				fail("%s (%s) : le nom est obligatoire", o.label(), o.Class)
				continue
			}
			for _, other := range m.byClass[o.Class] {
				if other.Name == o.Name {
					fail("%s (%s) : nom déjà utilisé par l'objet #%d", o.label(), o.Class, other.ID)
				}
			}
		}
		m.byClass[o.Class] = append(m.byClass[o.Class], o)
		switch o.Class {
		case ClassPoint:
			m.points[o.Name] = o
		case ClassObstacle:
			for _, c := range o.Cells {
				m.blocked[m.index(c)] = true
			}
		case ClassDoor:
			for _, c := range o.Cells {
				if prev, dup := m.doorAt[c]; dup {
					fail("%s : chevauche la porte #%d en %s", o.label(), prev.ID, c)
				}
				m.doorAt[c] = o
			}
		}
	}
	for _, p := range m.byClass[ClassPoint] {
		if !m.Walkable(p.Cell()) {
			warnings = append(warnings, fmt.Sprintf("%s (point) : case %s infranchissable", p.label(), p.Cell()))
		}
	}
	if len(errs) > 0 {
		return nil, warnings, errors.Join(errs...)
	}
	return m, warnings, nil
}

// isCollisionLayer : calque de classe « collisions », ou simplement nommé
// ainsi.
func isCollisionLayer(l rawLayer) bool {
	return l.Class == LayerClassCollisions || strings.EqualFold(l.Name, LayerClassCollisions)
}

// blockingTiles renvoie les GID des tuiles marquées « bloquant ».
func blockingTiles(tilesets []rawTileset) (map[uint32]bool, error) {
	out := map[uint32]bool{}
	for _, ts := range tilesets {
		for _, t := range ts.Tiles {
			props, err := decodeProperties(t.Properties)
			if err != nil {
				return nil, fmt.Errorf("tileset %q, tuile %d : %w", ts.Name, t.ID, err)
			}
			if b, _ := props[TilePropBlocking].(bool); b {
				out[ts.FirstGID+uint32(t.ID)] = true
			}
		}
	}
	return out, nil
}

func (m *Map) buildObject(ro rawObject) (*Object, error) {
	if ro.Template != "" {
		return nil, errors.New("les modèles d'objets (templates) ne sont pas encore gérés")
	}
	if ro.Rotation != 0 {
		return nil, errors.New("objet tourné : la rotation n'est pas gérée")
	}
	props, err := decodeProperties(ro.Properties)
	if err != nil {
		return nil, err
	}
	class := ro.Type
	if class == "" {
		class = ro.Class
	}
	o := &Object{ID: ro.ID, Name: ro.Name, Class: class, X: ro.X, Y: ro.Y, W: ro.Width, H: ro.Height, Props: props}
	switch {
	case ro.Point:
		o.Shape = ShapePoint
	case ro.Ellipse:
		o.Shape = ShapeEllipse
	case len(ro.Polygon) > 0:
		o.Shape = ShapePolygon
		o.Polygon = ro.Polygon
	case len(ro.Polyline) > 0:
		return nil, errors.New("les polylignes ne sont pas gérées (utiliser un polygone)")
	case ro.Capsule:
		o.Shape = ShapeEllipse // approximation suffisante pour des cases
	case ro.GID != 0:
		o.Y -= o.H // une tuile-objet est ancrée en bas à gauche
	}
	o.Cells = m.coveredCells(o)
	if len(o.Cells) == 0 {
		return nil, fmt.Errorf("hors de la carte (x=%.0f, y=%.0f)", ro.X, ro.Y)
	}
	return o, nil
}

// coveredCells renvoie les cases dont le centre est dans la forme. Si aucun
// centre n'y est (forme minuscule ou point), la case qui contient le coin
// haut-gauche (ou le point) est retenue.
func (m *Map) coveredCells(o *Object) []Cell {
	tw, th := float64(m.TileWidth), float64(m.TileHeight)
	var cells []Cell
	if o.Shape != ShapePoint {
		minX, minY, maxX, maxY := o.X, o.Y, o.X+o.W, o.Y+o.H
		if o.Shape == ShapePolygon {
			minX, minY, maxX, maxY = math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
			for _, p := range o.Polygon {
				minX, maxX = min(minX, o.X+p.X), max(maxX, o.X+p.X)
				minY, maxY = min(minY, o.Y+p.Y), max(maxY, o.Y+p.Y)
			}
		}
		x0, x1 := max(0, int(math.Floor(minX/tw))), min(m.Width-1, int(math.Ceil(maxX/tw)))
		y0, y1 := max(0, int(math.Floor(minY/th))), min(m.Height-1, int(math.Ceil(maxY/th)))
		for y := y0; y <= y1; y++ {
			for x := x0; x <= x1; x++ {
				cx, cy := (float64(x)+0.5)*tw, (float64(y)+0.5)*th
				if o.contains(cx, cy) {
					cells = append(cells, Cell{x, y})
				}
			}
		}
	}
	if len(cells) == 0 {
		c := Cell{int(math.Floor(o.X / tw)), int(math.Floor(o.Y / th))}
		if m.InBounds(c) {
			cells = append(cells, c)
		}
	}
	return cells
}

func (o *Object) contains(px, py float64) bool {
	switch o.Shape {
	case ShapeRect:
		return px >= o.X && px < o.X+o.W && py >= o.Y && py < o.Y+o.H
	case ShapeEllipse:
		if o.W == 0 || o.H == 0 {
			return false
		}
		rx, ry := o.W/2, o.H/2
		dx, dy := (px-o.X-rx)/rx, (py-o.Y-ry)/ry
		return dx*dx+dy*dy <= 1
	case ShapePolygon:
		// Algorithme du lancer de rayon.
		in := false
		n := len(o.Polygon)
		for i, j := 0, n-1; i < n; j, i = i, i+1 {
			xi, yi := o.X+o.Polygon[i].X, o.Y+o.Polygon[i].Y
			xj, yj := o.X+o.Polygon[j].X, o.Y+o.Polygon[j].Y
			if (yi > py) != (yj > py) && px < (xj-xi)*(py-yi)/(yj-yi)+xi {
				in = !in
			}
		}
		return in
	}
	return false
}

// PointNames : noms des points de la carte, triés.
func (m *Map) PointNames() []string {
	names := make([]string, 0, len(m.points))
	for n := range m.points {
		names = append(names, n)
	}
	slices.Sort(names)
	return names
}
