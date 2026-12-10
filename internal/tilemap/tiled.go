package tilemap

import (
	"bytes"
	"compress/gzip"
	"compress/zlib"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Lecture brute des fichiers Tiled (format JSON .tmj ; tilesets .tsj ou .tsx).

type rawProperty struct {
	Name  string          `json:"name"`
	Type  string          `json:"type"`
	Value json.RawMessage `json:"value"`
}

type rawPoint struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

type rawObject struct {
	ID         int           `json:"id"`
	Name       string        `json:"name"`
	Type       string        `json:"type"`
	Class      string        `json:"class"` // Tiled 1.9
	X          float64       `json:"x"`
	Y          float64       `json:"y"`
	Width      float64       `json:"width"`
	Height     float64       `json:"height"`
	Rotation   float64       `json:"rotation"`
	GID        uint32        `json:"gid"`
	Point      bool          `json:"point"`
	Ellipse    bool          `json:"ellipse"`
	Capsule    bool          `json:"capsule"`
	Polygon    []rawPoint    `json:"polygon"`
	Polyline   []rawPoint    `json:"polyline"`
	Template   string        `json:"template"`
	Properties []rawProperty `json:"properties"`
}

type rawChunk struct{}

type rawLayer struct {
	ID          int             `json:"id"`
	Name        string          `json:"name"`
	Type        string          `json:"type"`
	Class       string          `json:"class"`
	Width       int             `json:"width"`
	Height      int             `json:"height"`
	Data        json.RawMessage `json:"data"`
	Encoding    string          `json:"encoding"`
	Compression string          `json:"compression"`
	Chunks      []rawChunk      `json:"chunks"`
	Objects     []rawObject     `json:"objects"`
	Layers      []rawLayer      `json:"layers"`
	Properties  []rawProperty   `json:"properties"`
}

type rawTile struct {
	ID         int           `json:"id"`
	Type       string        `json:"type"`
	Class      string        `json:"class"`
	Properties []rawProperty `json:"properties"`
}

type rawTileset struct {
	FirstGID  uint32    `json:"firstgid"`
	Source    string    `json:"source"`
	Name      string    `json:"name"`
	TileCount int       `json:"tilecount"`
	Tiles     []rawTile `json:"tiles"`
}

type rawMap struct {
	Type        string        `json:"type"`
	Orientation string        `json:"orientation"`
	Infinite    bool          `json:"infinite"`
	Width       int           `json:"width"`
	Height      int           `json:"height"`
	TileWidth   int           `json:"tilewidth"`
	TileHeight  int           `json:"tileheight"`
	Layers      []rawLayer    `json:"layers"`
	Tilesets    []rawTileset  `json:"tilesets"`
	Properties  []rawProperty `json:"properties"`
}

// Bits de retournement des identifiants de tuiles (GID).
const (
	flipH    = 0x80000000
	flipV    = 0x40000000
	flipD    = 0x20000000
	rotHex   = 0x10000000
	gidFlags = flipH | flipV | flipD | rotHex
)

func readRawMap(path string) (*rawMap, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var m rawMap
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, fmt.Errorf("JSON invalide : %w", err)
	}
	if m.Type != "" && m.Type != "map" {
		return nil, fmt.Errorf("ce fichier n'est pas une carte (type %q)", m.Type)
	}
	return &m, nil
}

// resolveTilesets charge les tilesets externes (chemins relatifs à la carte).
func resolveTilesets(m *rawMap, mapDir string) error {
	for i, ts := range m.Tilesets {
		if ts.Source == "" {
			continue
		}
		p := filepath.Join(mapDir, filepath.FromSlash(ts.Source))
		var ext rawTileset
		var err error
		switch strings.ToLower(filepath.Ext(p)) {
		case ".tsj", ".json":
			ext, err = readTSJ(p)
		case ".tsx":
			ext, err = readTSX(p)
		default:
			err = fmt.Errorf("format de tileset non géré (attendu .tsj ou .tsx)")
		}
		if err != nil {
			return fmt.Errorf("tileset %s : %w", ts.Source, err)
		}
		ext.FirstGID = ts.FirstGID
		ext.Source = ts.Source
		m.Tilesets[i] = ext
	}
	return nil
}

func readTSJ(path string) (rawTileset, error) {
	var ts rawTileset
	b, err := os.ReadFile(path)
	if err != nil {
		return ts, err
	}
	if err := json.Unmarshal(b, &ts); err != nil {
		return ts, fmt.Errorf("JSON invalide : %w", err)
	}
	return ts, nil
}

// readTSX lit un tileset au format XML de Tiled (seuls les éléments utiles
// au serveur : tuiles, classes et propriétés).
func readTSX(path string) (rawTileset, error) {
	type xmlProp struct {
		Name  string `xml:"name,attr"`
		Type  string `xml:"type,attr"`
		Value string `xml:"value,attr"`
	}
	type xmlTile struct {
		ID    int       `xml:"id,attr"`
		Type  string    `xml:"type,attr"`
		Class string    `xml:"class,attr"`
		Props []xmlProp `xml:"properties>property"`
	}
	type xmlTileset struct {
		Name      string    `xml:"name,attr"`
		TileCount int       `xml:"tilecount,attr"`
		Tiles     []xmlTile `xml:"tile"`
	}
	var ts rawTileset
	b, err := os.ReadFile(path)
	if err != nil {
		return ts, err
	}
	var x xmlTileset
	if err := xml.Unmarshal(b, &x); err != nil {
		return ts, fmt.Errorf("XML invalide : %w", err)
	}
	ts.Name, ts.TileCount = x.Name, x.TileCount
	for _, t := range x.Tiles {
		rt := rawTile{ID: t.ID, Type: t.Type, Class: t.Class}
		for _, p := range t.Props {
			var v any = p.Value
			switch p.Type {
			case "bool":
				v = p.Value == "true"
			case "int":
				n, _ := strconv.Atoi(p.Value)
				v = n
			case "float":
				f, _ := strconv.ParseFloat(p.Value, 64)
				v = f
			}
			raw, _ := json.Marshal(v)
			rt.Properties = append(rt.Properties, rawProperty{Name: p.Name, Type: p.Type, Value: raw})
		}
		ts.Tiles = append(ts.Tiles, rt)
	}
	return ts, nil
}

// decodeTileData renvoie les GID d'un calque de tuiles.
func decodeTileData(l rawLayer) ([]uint32, error) {
	n := l.Width * l.Height
	if l.Encoding == "" || l.Encoding == "csv" {
		var gids []uint32
		if err := json.Unmarshal(l.Data, &gids); err != nil {
			return nil, fmt.Errorf("données de tuiles illisibles : %w", err)
		}
		if len(gids) != n {
			return nil, fmt.Errorf("%d tuiles au lieu de %d", len(gids), n)
		}
		return gids, nil
	}
	if l.Encoding != "base64" {
		return nil, fmt.Errorf("encodage %q non géré", l.Encoding)
	}
	var s string
	if err := json.Unmarshal(l.Data, &s); err != nil {
		return nil, err
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(s))
	if err != nil {
		return nil, fmt.Errorf("base64 invalide : %w", err)
	}
	var r io.Reader = bytes.NewReader(raw)
	switch l.Compression {
	case "":
	case "zlib":
		zr, err := zlib.NewReader(r)
		if err != nil {
			return nil, err
		}
		defer zr.Close()
		r = zr
	case "gzip":
		gr, err := gzip.NewReader(r)
		if err != nil {
			return nil, err
		}
		defer gr.Close()
		r = gr
	default:
		return nil, fmt.Errorf("compression %q non gérée (choisir zlib, gzip ou aucune)", l.Compression)
	}
	gids := make([]uint32, n)
	if err := binary.Read(r, binary.LittleEndian, gids); err != nil {
		return nil, fmt.Errorf("données de tuiles tronquées : %w", err)
	}
	return gids, nil
}

// decodeProperties convertit les propriétés Tiled en valeurs Go
// (string, int, float64, bool, map[string]any pour une classe).
func decodeProperties(props []rawProperty) (map[string]any, error) {
	out := make(map[string]any, len(props))
	for _, p := range props {
		var v any
		var err error
		switch p.Type {
		case "", "string", "file", "color":
			var s string
			err = json.Unmarshal(p.Value, &s)
			v = s
		case "int", "object":
			var f float64
			err = json.Unmarshal(p.Value, &f)
			if err == nil && f != math.Trunc(f) {
				err = fmt.Errorf("entier attendu")
			}
			v = int(f)
		case "float":
			var f float64
			err = json.Unmarshal(p.Value, &f)
			v = f
		case "bool":
			var b bool
			err = json.Unmarshal(p.Value, &b)
			v = b
		case "class":
			var m map[string]any
			err = json.Unmarshal(p.Value, &m)
			v = m
		default:
			err = fmt.Errorf("type %q inconnu", p.Type)
		}
		if err != nil {
			return nil, fmt.Errorf("propriété %q : %w", p.Name, err)
		}
		out[p.Name] = v
	}
	return out, nil
}
