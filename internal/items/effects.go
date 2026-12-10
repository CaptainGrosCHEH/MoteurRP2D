package items

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
)

// StatRe : nom d'une caractéristique (vie_max, vitesse, force…).
var StatRe = regexp.MustCompile(`^[a-z][a-z_]*$`)

// Caractéristiques reconnues par le cœur. Les autres (force, defense,
// magie…) sont affichées et serviront au combat.
const (
	StatLifeMax = "vie_max" // points de vie maximum
	StatSpeed   = "vitesse" // multiplicateur de la vitesse de marche (1 = normal)
	StatHarvest = "recolte" // objets en plus à chaque récolte de ressource
	StatLife    = "vie"     // seule clé admise dans par_heure
)

// EffectDef : un effet temporaire (potion, poison, repas…), déclaré par un
// module dans effets.json.
type EffectDef struct {
	ID          string             `json:"id"`
	Nom         string             `json:"nom"`
	Icone       string             `json:"icone,omitempty"`
	Description string             `json:"description,omitempty"`
	Minutes     int                `json:"duree_minutes"`       // durée en minutes de jeu
	Bonus       map[string]float64 `json:"bonus,omitempty"`     // caractéristiques ajoutées
	ParHeure    map[string]float64 `json:"par_heure,omitempty"` // {"vie": -10} : poison
	Tags        []string           `json:"tags,omitempty"`      // poison, maladie… (pour guerit)
	Module      string             `json:"-"`
}

// HasTag indique si l'effet porte le tag.
func (e *EffectDef) HasTag(tag string) bool {
	for _, t := range e.Tags {
		if t == tag {
			return true
		}
	}
	return false
}

// LoadEffects lit modules/<module>/effets.json s'il existe.
func LoadEffects(module, dir string) ([]*EffectDef, error) {
	b, err := os.ReadFile(filepath.Join(dir, "effets.json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var file struct {
		Effets []EffectDef `json:"effets"`
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&file); err != nil {
		return nil, fmt.Errorf("effets.json invalide : %w", err)
	}
	var out []*EffectDef
	var errs []error
	seen := map[string]bool{}
	for i := range file.Effets {
		e := file.Effets[i]
		where := fmt.Sprintf("effets.json, effet %q", e.ID)
		if !itemID.MatchString(e.ID) || seen[e.ID] {
			errs = append(errs, fmt.Errorf("%s : identifiant invalide ou en double", where))
			continue
		}
		seen[e.ID] = true
		if e.Nom == "" || e.Minutes < 1 {
			errs = append(errs, fmt.Errorf("%s : nom et duree_minutes (au moins 1) sont obligatoires", where))
			continue
		}
		bad := false
		for k := range e.Bonus {
			if !StatRe.MatchString(k) {
				errs = append(errs, fmt.Errorf("%s : caractéristique %q invalide", where, k))
				bad = true
			}
		}
		for k := range e.ParHeure {
			if k != StatLife {
				errs = append(errs, fmt.Errorf("%s : par_heure ne connaît que « vie » (pas %q)", where, k))
				bad = true
			}
		}
		for _, t := range e.Tags {
			if !tagRe.MatchString(t) {
				errs = append(errs, fmt.Errorf("%s : tag %q invalide", where, t))
				bad = true
			}
		}
		if bad {
			continue
		}
		e.Module, e.ID = module, module+"."+e.ID
		out = append(out, &e)
	}
	return out, errors.Join(errs...)
}
