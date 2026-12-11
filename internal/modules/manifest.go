// Package modules charge les modules de gameplay : un dossier par module
// avec un manifeste (module.json) et des scripts Lua.
//
//	modules/<id>/
//	  module.json   identifiant, nom, version, dépendances, réglages
//	  *.lua         scripts (hooks.lua, actions.lua…), chargés par ordre alphabétique
//
// Chaque module actif reçoit son propre interpréteur Lua, isolé des autres :
// les modules ne s'appellent jamais directement, ils communiquent par le bus
// d'événements (jeu.on / jeu.emettre) et par les données du monde.
package modules

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// Manifest est le contenu de module.json.
type Manifest struct {
	ID          string             `json:"id"`
	Nom         string             `json:"nom"`
	Version     string             `json:"version"`
	Description string             `json:"description"`
	Requires    []string           `json:"requires"` // modules obligatoires (à éviter)
	Optional    []string           `json:"optional"` // « si présent et actif, je l'utilise »
	Reglages    map[string]Setting `json:"reglages"`

	Dir string `json:"-"`
}

// Setting décrit un réglage du module (modifiable dans la configuration,
// puis dans l'administration).
type Setting struct {
	Type        string `json:"type"` // nombre, texte, booleen
	Defaut      any    `json:"defaut"`
	Description string `json:"description"`
}

var idPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{1,31}$`)

func readManifest(dir string) (*Manifest, error) {
	b, err := os.ReadFile(filepath.Join(dir, "module.json"))
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	var m Manifest
	if err := dec.Decode(&m); err != nil {
		return nil, fmt.Errorf("module.json invalide : %w", err)
	}
	m.Dir = dir
	if !idPattern.MatchString(m.ID) {
		return nil, fmt.Errorf("identifiant %q invalide (minuscules, chiffres et _, 2 à 32 caractères, commence par une lettre)", m.ID)
	}
	if base := filepath.Base(dir); base != m.ID {
		return nil, fmt.Errorf("le dossier %q doit porter le nom de l'identifiant %q", base, m.ID)
	}
	if m.Nom == "" {
		m.Nom = m.ID
	}
	for k, s := range m.Reglages {
		if err := checkValue(s.Type, s.Defaut); err != nil {
			return nil, fmt.Errorf("réglage %q : valeur par défaut : %w", k, err)
		}
	}
	return &m, nil
}

// CheckValue vérifie qu'une valeur convient au type d'un réglage.
func CheckValue(typ string, v any) error { return checkValue(typ, v) }

func checkValue(typ string, v any) error {
	switch typ {
	case "nombre":
		if _, ok := v.(float64); !ok {
			return errors.New("nombre attendu")
		}
	case "texte":
		if _, ok := v.(string); !ok {
			return errors.New("texte attendu")
		}
	case "booleen":
		if _, ok := v.(bool); !ok {
			return errors.New("vrai ou faux attendu")
		}
	default:
		return fmt.Errorf("type %q inconnu (nombre, texte, booleen)", typ)
	}
	return nil
}

// Discover lit les manifestes de tous les modules d'un dossier. Un dossier
// absent ne contient aucun module.
func Discover(dir string) (map[string]*Manifest, error) {
	found := map[string]*Manifest{}
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return found, nil
	}
	if err != nil {
		return nil, err
	}
	var errs []error
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		m, err := readManifest(filepath.Join(dir, e.Name()))
		if err != nil {
			errs = append(errs, fmt.Errorf("module %s : %w", e.Name(), err))
			continue
		}
		found[m.ID] = m
	}
	return found, errors.Join(errs...)
}

// Resolve vérifie que les modules actifs existent et que leurs dépendances
// obligatoires sont actives, et renvoie l'ordre de chargement (dépendances
// d'abord, y compris les optionnelles présentes ; sinon ordre alphabétique).
func Resolve(all map[string]*Manifest, active []string) ([]*Manifest, error) {
	on := map[string]bool{}
	var errs []error
	for _, id := range active {
		if _, ok := all[id]; !ok {
			errs = append(errs, fmt.Errorf("module actif %q introuvable", id))
			continue
		}
		on[id] = true
	}
	ids := make([]string, 0, len(on))
	for id := range on {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		for _, r := range all[id].Requires {
			if !on[r] {
				errs = append(errs, fmt.Errorf("le module %q exige le module %q, qui n'est pas actif", id, r))
			}
		}
	}
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	// Tri topologique (profondeur d'abord), détection des cycles.
	var order []*Manifest
	state := map[string]int{} // 0 : à voir, 1 : en cours, 2 : fait
	var visit func(id string, path []string) error
	visit = func(id string, path []string) error {
		switch state[id] {
		case 1:
			return fmt.Errorf("dépendances circulaires : %s", strings.Join(append(path, id), " → "))
		case 2:
			return nil
		}
		state[id] = 1
		deps := append(slices.Clone(all[id].Requires), all[id].Optional...)
		slices.Sort(deps)
		for _, d := range deps {
			if on[d] {
				if err := visit(d, append(path, id)); err != nil {
					return err
				}
			}
		}
		state[id] = 2
		order = append(order, all[id])
		return nil
	}
	for _, id := range ids {
		if err := visit(id, nil); err != nil {
			return nil, err
		}
	}
	return order, nil
}
