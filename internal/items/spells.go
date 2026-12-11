package items

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// Cibles d'un sort.
const (
	TargetSelf    = "soi"     // le lanceur
	TargetMonster = "monstre" // le monstre le plus proche à portée
)

// Caractéristiques de la magie.
const (
	StatManaMax   = "mana_max"   // mana maximum
	StatManaRegen = "mana_regen" // mana regagné par heure de jeu
	StatMagic     = "magie"      // dégâts en plus des sorts offensifs
)

// SpellDef : un sort, déclaré par un module dans sorts.json. On l'apprend
// en utilisant un objet dont le champ « apprend » le désigne.
type SpellDef struct {
	ID          string   `json:"id"`
	Nom         string   `json:"nom"`
	Icone       string   `json:"icone"`
	Description string   `json:"description,omitempty"`
	Mana        int      `json:"mana"`                 // coût
	Recharge    float64  `json:"recharge_s,omitempty"` // secondes avant de le relancer (1 par défaut)
	Cible       string   `json:"cible"`                // soi ou monstre
	Portee      float64  `json:"portee,omitempty"`     // cases (5 par défaut), pour un monstre
	Degats      int      `json:"degats,omitempty"`     // plus la caractéristique magie
	Soin        int      `json:"soin,omitempty"`
	Effet       string   `json:"effet,omitempty"`  // effet temporaire sur le lanceur
	Guerit      []string `json:"guerit,omitempty"` // tags d'effets retirés au lanceur
	Niveau      int      `json:"niveau,omitempty"` // niveau requis pour l'apprendre
	Module      string   `json:"-"`
}

// Cooldown : secondes avant de relancer.
func (s *SpellDef) Cooldown() float64 {
	if s.Recharge > 0 {
		return s.Recharge
	}
	return 1
}

// Range : portée en cases.
func (s *SpellDef) Range() float64 {
	if s.Portee > 0 {
		return s.Portee
	}
	return 5
}

// LoadSpells lit modules/<module>/sorts.json s'il existe.
func LoadSpells(module, dir string) ([]*SpellDef, error) {
	b, err := os.ReadFile(filepath.Join(dir, "sorts.json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var file struct {
		Sorts []SpellDef `json:"sorts"`
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&file); err != nil {
		return nil, fmt.Errorf("sorts.json invalide : %w", err)
	}
	var out []*SpellDef
	var errs []error
	seen := map[string]bool{}
	for i := range file.Sorts {
		s := file.Sorts[i]
		where := fmt.Sprintf("sorts.json, sort %q", s.ID)
		switch {
		case !itemID.MatchString(s.ID) || seen[s.ID]:
			errs = append(errs, fmt.Errorf("%s : identifiant invalide ou en double", where))
			continue
		case s.Nom == "" || s.Icone == "":
			errs = append(errs, fmt.Errorf("%s : nom et icone sont obligatoires", where))
			continue
		case s.Cible != TargetSelf && s.Cible != TargetMonster:
			errs = append(errs, fmt.Errorf("%s : cible %q inconnue (soi ou monstre)", where, s.Cible))
			continue
		case s.Mana < 0 || s.Recharge < 0 || s.Portee < 0 || s.Degats < 0 || s.Soin < 0:
			errs = append(errs, fmt.Errorf("%s : les valeurs ne peuvent être négatives", where))
			continue
		case s.Cible == TargetMonster && s.Degats == 0:
			errs = append(errs, fmt.Errorf("%s : un sort sur un monstre doit faire des dégâts", where))
			continue
		case s.Cible == TargetSelf && s.Soin == 0 && s.Effet == "" && len(s.Guerit) == 0:
			errs = append(errs, fmt.Errorf("%s : un sort sur soi doit soigner, guérir ou donner un effet", where))
			continue
		}
		bad := false
		for _, t := range s.Guerit {
			if !tagRe.MatchString(t) {
				errs = append(errs, fmt.Errorf("%s : tag %q invalide", where, t))
				bad = true
			}
		}
		if bad {
			continue
		}
		seen[s.ID] = true
		s.Module, s.ID = module, module+"."+s.ID
		out = append(out, &s)
	}
	return out, errors.Join(errs...)
}
