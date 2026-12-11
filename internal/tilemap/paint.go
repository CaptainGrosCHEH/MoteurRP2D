package tilemap

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"os"
)

// Peinture des tuiles depuis le jeu (mode créateur).

// TileCell : une case et l'identifiant de tuile (GID, 0 : vide).
type TileCell struct {
	X, Y int
	GID  uint32
}

// Paint : une opération de peinture sur un calque.
type Paint struct {
	Layer string // nom du calque (« groupe/calque » dans un groupe)
	Kind  string // cases, rectangle, remplissage
	Cells []TileCell
	// rectangle et remplissage : case, taille (rectangle), tuile
	X, Y, W, H int
	GID        uint32
}

// Limites d'une opération.
const (
	MaxPaintCells = 10000
)

// PaintTiles applique l'opération et renvoie la carte rechargée, les cases
// effectivement changées (nouvelle tuile) et leur état précédent (pour
// annuler). Aucun changement : carte inchangée, listes vides.
func PaintTiles(m *Map, p Paint, backupDir string) (*Map, []TileCell, []TileCell, error) {
	raw, err := os.ReadFile(m.Path)
	if err != nil {
		return nil, nil, nil, err
	}
	doc, err := decodeOrdered(raw)
	if err != nil {
		return nil, nil, nil, err
	}
	root, ok := doc.(*omap)
	if !ok {
		return nil, nil, nil, errors.New("carte : objet JSON attendu")
	}
	layer := tileLayer(root, p.Layer)
	if layer == nil {
		return nil, nil, nil, fmt.Errorf("calque de tuiles %q introuvable", p.Layer)
	}
	gids, enc, err := layerGIDs(layer, m.Width*m.Height)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("calque %q : %w", p.Layer, err)
	}
	valid := func(g uint32) bool { return g == 0 || (g&^gidFlags) <= m.GIDMax }
	in := func(x, y int) bool { return x >= 0 && y >= 0 && x < m.Width && y < m.Height }

	var cells []TileCell
	switch p.Kind {
	case "cases":
		cells = p.Cells
	case "rectangle":
		if p.W < 1 || p.H < 1 || p.W*p.H > MaxPaintCells {
			return nil, nil, nil, fmt.Errorf("rectangle de 1 à %d cases", MaxPaintCells)
		}
		for y := p.Y; y < p.Y+p.H; y++ {
			for x := p.X; x < p.X+p.W; x++ {
				cells = append(cells, TileCell{x, y, p.GID})
			}
		}
	case "remplissage":
		if !in(p.X, p.Y) {
			return nil, nil, nil, errors.New("hors de la carte")
		}
		// Zone contiguë (4 voisins) de la même tuile que la case de départ.
		from := gids[p.Y*m.Width+p.X]
		seen := map[int]bool{}
		stack := []int{p.Y*m.Width + p.X}
		for len(stack) > 0 {
			i := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if seen[i] || gids[i] != from {
				continue
			}
			seen[i] = true
			if len(seen) > MaxPaintCells {
				return nil, nil, nil, fmt.Errorf("zone trop grande (plus de %d cases)", MaxPaintCells)
			}
			x, y := i%m.Width, i/m.Width
			cells = append(cells, TileCell{x, y, p.GID})
			for _, d := range [][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}} {
				if in(x+d[0], y+d[1]) {
					stack = append(stack, (y+d[1])*m.Width+x+d[0])
				}
			}
		}
	default:
		return nil, nil, nil, fmt.Errorf("peinture %q inconnue", p.Kind)
	}
	if len(cells) > MaxPaintCells {
		return nil, nil, nil, fmt.Errorf("au plus %d cases à la fois", MaxPaintCells)
	}

	var changed, before []TileCell
	for _, c := range cells {
		if !in(c.X, c.Y) {
			return nil, nil, nil, fmt.Errorf("case (%d ; %d) hors de la carte", c.X, c.Y)
		}
		if !valid(c.GID) {
			return nil, nil, nil, fmt.Errorf("tuile %d inconnue des tilesets de la carte", c.GID)
		}
		i := c.Y*m.Width + c.X
		if gids[i] == c.GID {
			continue
		}
		before = append(before, TileCell{c.X, c.Y, gids[i]})
		changed = append(changed, c)
		gids[i] = c.GID
	}
	if len(changed) == 0 {
		return m, nil, nil, nil
	}
	setLayerGIDs(layer, gids, enc)
	nm, err := rewrite(m, root, raw, backupDir, nil)
	if err != nil {
		return nil, nil, nil, err
	}
	return nm, changed, before, nil
}

// GIDs renvoie les tuiles d'un calque de la carte (lues dans le fichier).
func (m *Map) GIDs(layer string) ([]uint32, error) {
	raw, err := os.ReadFile(m.Path)
	if err != nil {
		return nil, err
	}
	doc, err := decodeOrdered(raw)
	if err != nil {
		return nil, err
	}
	root, _ := doc.(*omap)
	l := tileLayer(root, layer)
	if root == nil || l == nil {
		return nil, fmt.Errorf("calque %q introuvable", layer)
	}
	g, _, err := layerGIDs(l, m.Width*m.Height)
	return g, err
}

// tileLayer trouve un calque de tuiles par son nom complet.
func tileLayer(root *omap, name string) *omap {
	var found *omap
	var walk func(layers []any, prefix string)
	walk = func(layers []any, prefix string) {
		for _, l := range layers {
			lm, ok := l.(*omap)
			if !ok || found != nil {
				continue
			}
			n, _ := lm.get("name").(string)
			switch lm.get("type") {
			case "tilelayer":
				if prefix+n == name {
					found = lm
				}
			case "group":
				sub, _ := lm.get("layers").([]any)
				walk(sub, prefix+n+"/")
			}
		}
	}
	layers, _ := root.get("layers").([]any)
	walk(layers, "")
	return found
}

// layerGIDs lit les tuiles d'un calque (tableau JSON, ou base64 sans
// compression).
func layerGIDs(l *omap, n int) ([]uint32, string, error) {
	enc, _ := l.get("encoding").(string)
	switch enc {
	case "", "csv":
		arr, ok := l.get("data").([]any)
		if !ok || len(arr) != n {
			return nil, "", errors.New("données de tuiles illisibles")
		}
		out := make([]uint32, n)
		for i, v := range arr {
			out[i] = uint32(num(v))
		}
		return out, enc, nil
	case "base64":
		if c, _ := l.get("compression").(string); c != "" {
			return nil, "", fmt.Errorf("calque compressé (%s) : dans Tiled, choisissez le format de calque CSV ou Base64 non compressé pour peindre en jeu", c)
		}
		s, _ := l.get("data").(string)
		b, err := base64.StdEncoding.DecodeString(s)
		if err != nil || len(b) != 4*n {
			return nil, "", errors.New("données de tuiles illisibles")
		}
		out := make([]uint32, n)
		binary.Read(bytes.NewReader(b), binary.LittleEndian, out)
		return out, enc, nil
	}
	return nil, "", fmt.Errorf("encodage %q non géré", enc)
}

func setLayerGIDs(l *omap, gids []uint32, enc string) {
	if enc == "base64" {
		var b bytes.Buffer
		binary.Write(&b, binary.LittleEndian, gids)
		l.set("data", base64.StdEncoding.EncodeToString(b.Bytes()))
		return
	}
	arr := make([]any, len(gids))
	for i, g := range gids {
		arr[i] = json.Number(fmt.Sprint(g))
	}
	l.set("data", arr)
}
