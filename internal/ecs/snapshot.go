package ecs

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
)

// Snapshot est une copie sérialisée du monde, indépendante de la base de
// données utilisée.
type Snapshot struct {
	NextID   EntityID
	Entities []EntitySnapshot // triées par identifiant
}

// EntitySnapshot contient les composants d'une entité, en JSON, par nom.
type EntitySnapshot struct {
	ID         EntityID
	Components map[string]json.RawMessage
}

// Snapshot sérialise tout le monde (composants dormants compris).
func (w *World) Snapshot() (Snapshot, error) {
	snap := Snapshot{NextID: w.nextID, Entities: make([]EntitySnapshot, 0, len(w.alive))}
	for _, id := range w.Entities() {
		comps := map[string]json.RawMessage{}
		for name, s := range w.byName {
			v, ok := s.data[id]
			if !ok {
				continue
			}
			b, err := json.Marshal(v)
			if err != nil {
				return Snapshot{}, fmt.Errorf("ecs: sérialisation du composant %q de l'entité %d : %w", name, id, err)
			}
			comps[name] = b
		}
		for name, raw := range w.dormant {
			if b, ok := raw[id]; ok {
				comps[name] = slices.Clone(b)
			}
		}
		snap.Entities = append(snap.Entities, EntitySnapshot{ID: id, Components: comps})
	}
	return snap, nil
}

// Restore recharge un monde depuis un instantané. Le monde doit être vide
// (aucune entité) et les types de composants déjà enregistrés. Les
// composants de type inconnu sont conservés comme dormants.
func (w *World) Restore(snap Snapshot) error {
	if len(w.alive) != 0 {
		return fmt.Errorf("ecs: Restore sur un monde non vide (%d entités)", len(w.alive))
	}
	var maxID EntityID
	for _, e := range snap.Entities {
		if e.ID == 0 {
			return fmt.Errorf("ecs: identifiant d'entité 0 invalide")
		}
		if _, dup := w.alive[e.ID]; dup {
			return fmt.Errorf("ecs: entité %d présente deux fois", e.ID)
		}
		w.alive[e.ID] = struct{}{}
		maxID = max(maxID, e.ID)
		for name, b := range e.Components {
			s, ok := w.byName[name]
			if !ok {
				if w.dormant[name] == nil {
					w.dormant[name] = map[EntityID][]byte{}
				}
				w.dormant[name][e.ID] = slices.Clone([]byte(b))
				continue
			}
			v, err := decodeAs(s.typ, b)
			if err != nil {
				return fmt.Errorf("ecs: lecture du composant %q de l'entité %d : %w", name, e.ID, err)
			}
			s.data[e.ID] = v
		}
	}
	w.nextID = max(snap.NextID, maxID+1, 1)
	return nil
}

func decode[T any](b []byte) (*T, error) {
	v, err := decodeAs(reflect.TypeFor[T](), b)
	if err != nil {
		return nil, err
	}
	return v.(*T), nil
}

// decodeAs décode b dans une nouvelle valeur de type t et renvoie un *t.
// Les champs inconnus sont refusés : une donnée qui ne correspond plus au
// composant doit se voir, pas disparaître en silence.
func decodeAs(t reflect.Type, b []byte) (any, error) {
	p := reflect.New(t)
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(p.Interface()); err != nil {
		return nil, err
	}
	return p.Interface(), nil
}
