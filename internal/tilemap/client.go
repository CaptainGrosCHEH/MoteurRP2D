package tilemap

import (
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// ClientJSON prépare une carte pour le client (Phaser) :
//   - les tilesets externes (.tsj, .tsx) sont intégrés à la carte ;
//   - les chemins d'images deviennent des URL sous urlPrefix, relatives à
//     resourcesDir (le dossier servi par HTTP) ;
//   - les données de tuiles encodées (base64, zlib, gzip) deviennent des
//     tableaux simples ;
//   - les propriétés des objets sont retirées (le client n'en a pas
//     besoin : le serveur seul applique les règles), sauf le type des
//     propriétés immobilières (couleur de leur contour) et l'icône des
//     ressources.
func ClientJSON(m *Map, resourcesDir, urlPrefix string) ([]byte, error) {
	b, err := os.ReadFile(m.Path)
	if err != nil {
		return nil, err
	}
	var doc map[string]any
	if err := json.Unmarshal(b, &doc); err != nil {
		return nil, err
	}
	mapDir := filepath.Dir(m.Path)
	toURL := func(baseDir, image string) (string, error) {
		abs, err := filepath.Abs(filepath.Join(baseDir, filepath.FromSlash(image)))
		if err != nil {
			return "", err
		}
		root, err := filepath.Abs(resourcesDir)
		if err != nil {
			return "", err
		}
		rel, err := filepath.Rel(root, abs)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return "", fmt.Errorf("image %s hors du dossier des ressources %s", image, resourcesDir)
		}
		return strings.TrimSuffix(urlPrefix, "/") + "/" + filepath.ToSlash(rel), nil
	}

	tilesets, _ := doc["tilesets"].([]any)
	for i, t := range tilesets {
		ts, _ := t.(map[string]any)
		if ts == nil {
			continue
		}
		baseDir := mapDir
		if src, ok := ts["source"].(string); ok && src != "" {
			p := filepath.Join(mapDir, filepath.FromSlash(src))
			full, err := loadTilesetDoc(p)
			if err != nil {
				return nil, fmt.Errorf("tileset %s : %w", src, err)
			}
			full["firstgid"] = ts["firstgid"]
			ts = full
			baseDir = filepath.Dir(p)
		}
		if img, ok := ts["image"].(string); ok && img != "" {
			u, err := toURL(baseDir, img)
			if err != nil {
				return nil, err
			}
			ts["image"] = u
		} else {
			return nil, fmt.Errorf("tileset %v : les tilesets « collection d'images » ne sont pas gérés par le client", ts["name"])
		}
		tilesets[i] = ts
	}

	var fixLayers func(layers []any) error
	fixLayers = func(layers []any) error {
		for _, l := range layers {
			layer, _ := l.(map[string]any)
			if layer == nil {
				continue
			}
			switch layer["type"] {
			case "group":
				sub, _ := layer["layers"].([]any)
				if err := fixLayers(sub); err != nil {
					return err
				}
			case "tilelayer":
				if enc, _ := layer["encoding"].(string); enc == "base64" {
					raw, _ := json.Marshal(layer)
					var rl rawLayer
					if err := json.Unmarshal(raw, &rl); err != nil {
						return err
					}
					gids, err := decodeTileData(rl)
					if err != nil {
						return err
					}
					layer["data"] = gids
					delete(layer, "encoding")
					delete(layer, "compression")
				}
			case "objectgroup":
				objs, _ := layer["objects"].([]any)
				for _, o := range objs {
					obj, ok := o.(map[string]any)
					if !ok {
						continue
					}
					// Seul le type d'une propriété est utile à l'affichage (couleur
					// du contour) ; le reste n'est connu que du serveur.
					var keep []any
					shown := map[string][]string{
						ClassProperty: {"type"},
						ClassResource: {"icone", "icone_epuisee", "masquer_epuisee"},
						ClassStation:  {"icone"},
					}
					if names, ok := shown[fmt.Sprint(obj["type"])]; ok {
						props, _ := obj["properties"].([]any)
						for _, p := range props {
							if pm, ok := p.(map[string]any); ok && slices.Contains(names, fmt.Sprint(pm["name"])) {
								keep = append(keep, pm)
							}
						}
					}
					if keep != nil {
						obj["properties"] = keep
					} else {
						delete(obj, "properties")
					}
				}
			case "imagelayer":
				if img, ok := layer["image"].(string); ok && img != "" {
					u, err := toURL(mapDir, img)
					if err != nil {
						return err
					}
					layer["image"] = u
				}
			}
		}
		return nil
	}
	layers, _ := doc["layers"].([]any)
	if err := fixLayers(layers); err != nil {
		return nil, err
	}
	return json.Marshal(doc)
}

// loadTilesetDoc lit un tileset externe sous forme de document JSON
// générique (les .tsx sont convertis pour les champs utiles à l'affichage).
func loadTilesetDoc(path string) (map[string]any, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".tsj", ".json":
		var doc map[string]any
		if err := json.Unmarshal(b, &doc); err != nil {
			return nil, err
		}
		return doc, nil
	case ".tsx":
		var x struct {
			Name       string `xml:"name,attr"`
			TileWidth  int    `xml:"tilewidth,attr"`
			TileHeight int    `xml:"tileheight,attr"`
			TileCount  int    `xml:"tilecount,attr"`
			Columns    int    `xml:"columns,attr"`
			Margin     int    `xml:"margin,attr"`
			Spacing    int    `xml:"spacing,attr"`
			Image      struct {
				Source string `xml:"source,attr"`
				Width  int    `xml:"width,attr"`
				Height int    `xml:"height,attr"`
			} `xml:"image"`
		}
		if err := xml.Unmarshal(b, &x); err != nil {
			return nil, err
		}
		return map[string]any{
			"name": x.Name, "tilewidth": x.TileWidth, "tileheight": x.TileHeight,
			"tilecount": x.TileCount, "columns": x.Columns, "margin": x.Margin, "spacing": x.Spacing,
			"image": x.Image.Source, "imagewidth": x.Image.Width, "imageheight": x.Image.Height,
		}, nil
	}
	return nil, errors.New("format de tileset non géré")
}
