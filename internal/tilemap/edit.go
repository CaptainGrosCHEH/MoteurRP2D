package tilemap

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Modification des objets d'une carte depuis le jeu (mode créateur). Le
// fichier .tmj est relu tel quel (ordre des clés et champs inconnus
// conservés), l'objet modifié est réécrit, puis la carte est rechargée et
// vérifiée avant de remplacer le fichier.

// EditableClasses : classes que le mode créateur sait poser et modifier.
// Les portes et les propriétés (liées à d'autres cartes et aux actes) se
// modifient encore dans Tiled.
var EditableClasses = []string{ClassChest, ClassResource, ClassEvent, ClassNPCSpawn, ClassStation, ClassPoint, ClassZone, ClassObstacle, ClassMonsters, ClassPvP, ClassBank, ClassDoor, ClassProperty}

// pointClasses : classes posées comme un point (une case).
var pointClasses = []string{ClassPoint, ClassNPCSpawn}

// Edit : une modification d'objet, en cases.
type Edit struct {
	Op    string         // ajouter, modifier, supprimer
	ID    int            // objet visé (modifier, supprimer)
	Class string         // ajouter
	Name  string         // ajouter, modifier
	X, Y  int            // case (coin haut-gauche)
	W, H  int            // taille en cases (rectangles ; 0 : inchangée / 1)
	Move  bool           // modifier : déplacer en X, Y (et redimensionner si W, H)
	Props map[string]any // ajouter, modifier : valeurs des propriétés de la classe
}

// ApplyEdit modifie le fichier de la carte m et renvoie la carte rechargée
// (et l'identifiant de l'objet concerné). En cas d'erreur, le fichier n'est
// pas touché. backupDir : dossier où archiver l'ancienne version (vide :
// pas d'archive).
// check (facultatif) vérifie la carte rechargée avant l'écriture.
func ApplyEdit(m *Map, e Edit, backupDir string, check func(nm *Map, id int) error) (*Map, int, error) {
	raw, err := os.ReadFile(m.Path)
	if err != nil {
		return nil, 0, err
	}
	doc, err := decodeOrdered(raw)
	if err != nil {
		return nil, 0, err
	}
	root, ok := doc.(*omap)
	if !ok {
		return nil, 0, errors.New("carte : objet JSON attendu")
	}
	id, err := applyEdit(m, root, e)
	if err != nil {
		return nil, 0, err
	}
	var c func(*Map) error
	if check != nil {
		c = func(nm *Map) error { return check(nm, id) }
	}
	nm, err := rewrite(m, root, raw, backupDir, c)
	return nm, id, err
}

// rewrite écrit le document modifié dans un fichier d'essai, le charge, le
// vérifie, archive l'ancienne version puis remplace le fichier.
func rewrite(m *Map, root *omap, raw []byte, backupDir string, check func(*Map) error) (*Map, error) {
	var buf bytes.Buffer
	if err := writeOrdered(&buf, root); err != nil {
		return nil, err
	}
	var out bytes.Buffer
	if err := json.Indent(&out, buf.Bytes(), "", " "); err != nil {
		return nil, err
	}
	out.WriteByte('\n')
	tmp := m.Path + ".essai"
	if err := os.WriteFile(tmp, out.Bytes(), 0o644); err != nil {
		return nil, err
	}
	defer os.Remove(tmp)
	nm, _, err := Load(tmp)
	if err != nil {
		return nil, err
	}
	nm.Name, nm.Path = m.Name, m.Path
	if check != nil {
		if err := check(nm); err != nil {
			return nil, err
		}
	}
	if backupDir != "" {
		if err := backup(m.Path, raw, backupDir); err != nil {
			return nil, err
		}
	}
	if err := os.Rename(tmp, m.Path); err != nil {
		return nil, err
	}
	return nm, nil
}

func backup(path string, raw []byte, dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	name := fmt.Sprintf("%s.%s", filepath.Base(path), timestamp())
	return os.WriteFile(filepath.Join(dir, name), raw, 0o644)
}

func applyEdit(m *Map, root *omap, e Edit) (int, error) {
	layers := objectLayers(root)
	find := func(id int) (*omap, *omap, int) {
		for _, l := range layers {
			objs, _ := l.get("objects").([]any)
			for i, o := range objs {
				if om, ok := o.(*omap); ok && num(om.get("id")) == float64(id) {
					return l, om, i
				}
			}
		}
		return nil, nil, -1
	}
	tw, th := float64(m.TileWidth), float64(m.TileHeight)
	inside := func(x, y, w, h int) error {
		if x < 0 || y < 0 || w < 1 || h < 1 || x+w > m.Width || y+h > m.Height {
			return fmt.Errorf("hors de la carte")
		}
		return nil
	}

	switch e.Op {
	case "ajouter":
		if !slices.Contains(EditableClasses, e.Class) {
			return 0, fmt.Errorf("classe %q non modifiable en jeu", e.Class)
		}
		def, _ := ClassByName(e.Class)
		w, h := max(e.W, 1), max(e.H, 1)
		if err := inside(e.X, e.Y, w, h); err != nil {
			return 0, err
		}
		id := int(num(root.get("nextobjectid")))
		if id < 1 {
			id = 1
			for _, o := range m.Objects {
				id = max(id, o.ID+1)
			}
		}
		o := &omap{}
		o.set("id", json.Number(fmt.Sprint(id)))
		o.set("name", e.Name)
		o.set("type", e.Class)
		if slices.Contains(pointClasses, e.Class) {
			o.set("point", true)
			o.set("x", jnum((float64(e.X)+0.5)*tw))
			o.set("y", jnum((float64(e.Y)+0.5)*th))
			o.set("width", json.Number("0"))
			o.set("height", json.Number("0"))
		} else {
			o.set("x", jnum(float64(e.X)*tw))
			o.set("y", jnum(float64(e.Y)*th))
			o.set("width", jnum(float64(w)*tw))
			o.set("height", jnum(float64(h)*th))
		}
		o.set("rotation", json.Number("0"))
		o.set("visible", true)
		if err := setProps(o, def, e.Props); err != nil {
			return 0, err
		}
		layer := targetLayer(root, layers)
		objs, _ := layer.get("objects").([]any)
		layer.set("objects", append(objs, o))
		root.set("nextobjectid", json.Number(fmt.Sprint(id+1)))
		return id, nil

	case "modifier":
		cur := objectByID(m, e.ID)
		_, o, _ := find(e.ID)
		if cur == nil || o == nil {
			return 0, fmt.Errorf("objet #%d introuvable", e.ID)
		}
		if !slices.Contains(EditableClasses, cur.Class) {
			return 0, fmt.Errorf("les objets « %s » se modifient dans Tiled", cur.Class)
		}
		def, _ := ClassByName(cur.Class)
		o.set("name", e.Name)
		if e.Move {
			switch cur.Shape {
			case ShapePoint:
				if err := inside(e.X, e.Y, 1, 1); err != nil {
					return 0, err
				}
				o.set("x", jnum((float64(e.X)+0.5)*tw))
				o.set("y", jnum((float64(e.Y)+0.5)*th))
			case ShapeRect:
				w, h := e.W, e.H
				if w < 1 || h < 1 {
					w, h = max(1, int(math.Round(cur.W/tw))), max(1, int(math.Round(cur.H/th)))
				}
				if err := inside(e.X, e.Y, w, h); err != nil {
					return 0, err
				}
				o.set("x", jnum(float64(e.X)*tw))
				o.set("y", jnum(float64(e.Y)*th))
				o.set("width", jnum(float64(w)*tw))
				o.set("height", jnum(float64(h)*th))
			default: // ellipse, polygone : translation seulement
				first := cur.Cells[0]
				for _, c := range cur.Cells {
					if c.Y < first.Y || (c.Y == first.Y && c.X < first.X) {
						first = c
					}
				}
				o.set("x", jnum(cur.X+float64(e.X-first.X)*tw))
				o.set("y", jnum(cur.Y+float64(e.Y-first.Y)*th))
			}
		}
		if e.Props != nil {
			if err := setProps(o, def, e.Props); err != nil {
				return 0, err
			}
		}
		return e.ID, nil

	case "supprimer":
		cur := objectByID(m, e.ID)
		l, _, i := find(e.ID)
		if cur == nil || l == nil {
			return 0, fmt.Errorf("objet #%d introuvable", e.ID)
		}
		if !slices.Contains(EditableClasses, cur.Class) {
			return 0, fmt.Errorf("les objets « %s » se suppriment dans Tiled", cur.Class)
		}
		objs := l.get("objects").([]any)
		l.set("objects", slices.Delete(slices.Clone(objs), i, i+1))
		return e.ID, nil
	}
	return 0, fmt.Errorf("opération %q inconnue", e.Op)
}

// ObjectByID renvoie un objet de la carte par son identifiant.
func (m *Map) ObjectByID(id int) *Object { return objectByID(m, id) }

func objectByID(m *Map, id int) *Object {
	for _, o := range m.Objects {
		if o.ID == id {
			return o
		}
	}
	return nil
}

// setProps écrit les propriétés de la classe : les valeurs égales au défaut
// sont omises (Tiled les affiche quand même) ; les autres propriétés de
// l'objet sont gardées.
func setProps(o *omap, def ClassDef, values map[string]any) error {
	var kept []any
	old, _ := o.get("properties").([]any)
	byName := map[string]*omap{}
	for _, p := range old {
		if pm, ok := p.(*omap); ok {
			name, _ := pm.get("name").(string)
			byName[name] = pm
			if !slices.ContainsFunc(def.Members, func(m Member) bool { return m.Name == name }) {
				kept = append(kept, pm) // propriété hors classe : conservée
			}
		}
	}
	var out []any
	for _, m := range def.Members {
		v, given := values[m.Name]
		if !given {
			if prev := byName[m.Name]; prev != nil {
				out = append(out, prev)
			}
			continue
		}
		v, err := coerce(m, v)
		if err != nil {
			return err
		}
		if v == m.Default {
			continue
		}
		p := &omap{}
		p.set("name", m.Name)
		if m.Enum != "" {
			p.set("propertytype", m.Enum)
		}
		p.set("type", m.Type)
		p.set("value", v)
		out = append(out, p)
	}
	out = append(out, kept...)
	if len(out) == 0 {
		o.del("properties")
	} else {
		o.set("properties", out)
	}
	return nil
}

// coerce convertit une valeur reçue (JSON) dans le type du membre.
func coerce(m Member, v any) (any, error) {
	switch m.Type {
	case "string":
		s, ok := v.(string)
		if !ok {
			return nil, fmt.Errorf("propriété %q : texte attendu", m.Name)
		}
		return strings.TrimSpace(s), nil
	case "bool":
		b, ok := v.(bool)
		if !ok {
			return nil, fmt.Errorf("propriété %q : vrai ou faux attendu", m.Name)
		}
		return b, nil
	case "int":
		f, ok := v.(float64)
		if n, isInt := v.(int); isInt {
			f, ok = float64(n), true
		}
		if !ok || f != math.Trunc(f) {
			return nil, fmt.Errorf("propriété %q : entier attendu", m.Name)
		}
		return int(f), nil
	case "float":
		f, ok := v.(float64)
		if !ok {
			return nil, fmt.Errorf("propriété %q : nombre attendu", m.Name)
		}
		return f, nil
	}
	return v, nil
}

// objectLayers : calques d'objets (groupes compris), dans l'ordre.
func objectLayers(root *omap) []*omap {
	var out []*omap
	var walk func(layers []any)
	walk = func(layers []any) {
		for _, l := range layers {
			lm, ok := l.(*omap)
			if !ok {
				continue
			}
			switch lm.get("type") {
			case "objectgroup":
				out = append(out, lm)
			case "group":
				sub, _ := lm.get("layers").([]any)
				walk(sub)
			}
		}
	}
	layers, _ := root.get("layers").([]any)
	walk(layers)
	return out
}

// targetLayer : calque où poser un nouvel objet (« objets », sinon le
// premier calque d'objets, sinon un nouveau).
func targetLayer(root *omap, layers []*omap) *omap {
	for _, l := range layers {
		if n, _ := l.get("name").(string); strings.EqualFold(n, "objets") {
			return l
		}
	}
	if len(layers) > 0 {
		return layers[0]
	}
	l := &omap{}
	id := int(num(root.get("nextlayerid")))
	l.set("draworder", "topdown")
	l.set("id", json.Number(fmt.Sprint(max(id, 1))))
	l.set("name", "objets")
	l.set("objects", []any{})
	l.set("opacity", json.Number("1"))
	l.set("type", "objectgroup")
	l.set("visible", true)
	l.set("x", json.Number("0"))
	l.set("y", json.Number("0"))
	root.set("nextlayerid", json.Number(fmt.Sprint(max(id, 1)+1)))
	all, _ := root.get("layers").([]any)
	root.set("layers", append(all, l))
	return l
}

// --- JSON ordonné ---

type omap struct {
	keys []string
	vals map[string]any
}

func (o *omap) get(k string) any { return o.vals[k] }

func (o *omap) set(k string, v any) {
	if o.vals == nil {
		o.vals = map[string]any{}
	}
	if _, ok := o.vals[k]; !ok {
		o.keys = append(o.keys, k)
	}
	o.vals[k] = v
}

func (o *omap) del(k string) {
	if _, ok := o.vals[k]; ok {
		delete(o.vals, k)
		o.keys = slices.DeleteFunc(o.keys, func(x string) bool { return x == k })
	}
}

func num(v any) float64 {
	switch x := v.(type) {
	case json.Number:
		f, _ := x.Float64()
		return f
	case float64:
		return x
	case int:
		return float64(x)
	}
	return 0
}

func jnum(f float64) json.Number {
	if f == math.Trunc(f) {
		return json.Number(fmt.Sprint(int64(f)))
	}
	return json.Number(fmt.Sprint(f))
}

func decodeOrdered(b []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	v, err := decodeValue(dec)
	if err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, errors.New("JSON : données en trop après la carte")
	}
	return v, nil
}

func decodeValue(dec *json.Decoder) (any, error) {
	t, err := dec.Token()
	if err != nil {
		return nil, err
	}
	switch d := t.(type) {
	case json.Delim:
		switch d {
		case '{':
			o := &omap{vals: map[string]any{}}
			for dec.More() {
				kt, err := dec.Token()
				if err != nil {
					return nil, err
				}
				k := kt.(string)
				v, err := decodeValue(dec)
				if err != nil {
					return nil, err
				}
				o.set(k, v)
			}
			_, err := dec.Token() // }
			return o, err
		case '[':
			arr := []any{}
			for dec.More() {
				v, err := decodeValue(dec)
				if err != nil {
					return nil, err
				}
				arr = append(arr, v)
			}
			_, err := dec.Token() // ]
			return arr, err
		}
	}
	return t, nil
}

func writeOrdered(w *bytes.Buffer, v any) error {
	switch x := v.(type) {
	case *omap:
		w.WriteByte('{')
		for i, k := range x.keys {
			if i > 0 {
				w.WriteByte(',')
			}
			kb, _ := json.Marshal(k)
			w.Write(kb)
			w.WriteByte(':')
			if err := writeOrdered(w, x.vals[k]); err != nil {
				return err
			}
		}
		w.WriteByte('}')
	case []any:
		w.WriteByte('[')
		for i, e := range x {
			if i > 0 {
				w.WriteByte(',')
			}
			if err := writeOrdered(w, e); err != nil {
				return err
			}
		}
		w.WriteByte(']')
	default:
		var b bytes.Buffer
		enc := json.NewEncoder(&b)
		enc.SetEscapeHTML(false)
		if err := enc.Encode(x); err != nil {
			return err
		}
		w.Write(bytes.TrimRight(b.Bytes(), "\n"))
	}
	return nil
}
