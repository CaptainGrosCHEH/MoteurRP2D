package items

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// MonsterDef : une créature hostile ou de gibier, déclarée par un module
// dans monstres.json et placée sur les cartes par des objets Tiled
// « zone_monstres ».
type MonsterDef struct {
	ID       string  `json:"id"`
	Nom      string  `json:"nom"`
	Icone    string  `json:"icone"`
	Vie      int     `json:"vie"`
	Attaque  int     `json:"attaque,omitempty"`  // dégâts par coup (0 : ne se défend pas)
	Defense  int     `json:"defense,omitempty"`  // retirée des dégâts reçus
	Vitesse  float64 `json:"vitesse,omitempty"`  // cases par seconde (2 par défaut)
	Aggro    int     `json:"aggro,omitempty"`    // rayon (cases) où il attaque de lui-même ; 0 : seulement s'il est attaqué
	Recharge float64 `json:"recharge,omitempty"` // secondes entre deux coups (1,5 par défaut)
	Argent   int     `json:"argent,omitempty"`   // pièces gagnées par celui qui l'abat
	Butin    []Drop  `json:"butin,omitempty"`
	// Niveau : affiché et utilisé pour l'expérience (0 : non précisé).
	Niveau int `json:"niveau,omitempty"`
	// Experience : gagnée en l'abattant (0 : calculée depuis vie, attaque
	// et défense).
	Experience int `json:"experience,omitempty"`
	// Boss : sa chute est annoncée à toute la carte ; il est plus grand.
	Boss bool `json:"boss,omitempty"`
	// Permis : permis exigé pour l'attaquer (gros gibier) ; se défendre
	// quand il attaque reste permis.
	Permis string `json:"permis,omitempty"`
	Module string `json:"-"`
}

// XP : expérience de base du monstre.
func (m *MonsterDef) XP() int {
	if m.Experience > 0 {
		return m.Experience
	}
	return max(1, m.Vie/4+m.Attaque+m.Defense)
}

// Drop : un objet du butin, entre Min et Max exemplaires, avec une chance
// (en %, 100 par défaut).
type Drop struct {
	Objet  string `json:"objet"`
	Min    int    `json:"min,omitempty"`
	Max    int    `json:"max,omitempty"`
	Chance int    `json:"chance,omitempty"`
}

// Speed : vitesse de déplacement.
func (m *MonsterDef) Speed() float64 {
	if m.Vitesse > 0 {
		return m.Vitesse
	}
	return 2
}

// Cooldown : secondes entre deux coups.
func (m *MonsterDef) Cooldown() float64 {
	if m.Recharge > 0 {
		return m.Recharge
	}
	return 1.5
}

// LoadMonsters lit modules/<module>/monstres.json s'il existe. Un objet de
// butin inconnu (module absent) est retiré du butin avec un avertissement.
func LoadMonsters(module, dir string, cat *Catalog) (out []*MonsterDef, warnings []string, err error) {
	b, err := os.ReadFile(filepath.Join(dir, "monstres.json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	var file struct {
		Monstres []MonsterDef `json:"monstres"`
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&file); err != nil {
		return nil, nil, fmt.Errorf("monstres.json invalide : %w", err)
	}
	var errs []error
	seen := map[string]bool{}
	for i := range file.Monstres {
		m := file.Monstres[i]
		where := fmt.Sprintf("monstres.json, monstre %q", m.ID)
		switch {
		case !itemID.MatchString(m.ID) || seen[m.ID]:
			errs = append(errs, fmt.Errorf("%s : identifiant invalide ou en double", where))
			continue
		case m.Nom == "" || m.Icone == "" || m.Vie < 1:
			errs = append(errs, fmt.Errorf("%s : nom, icone et vie (au moins 1) sont obligatoires", where))
			continue
		case m.Attaque < 0 || m.Defense < 0 || m.Vitesse < 0 || m.Aggro < 0 || m.Recharge < 0 || m.Argent < 0:
			errs = append(errs, fmt.Errorf("%s : les valeurs ne peuvent être négatives", where))
			continue
		}
		seen[m.ID] = true
		var loot []Drop
		bad := false
		for _, d := range m.Butin {
			if d.Min == 0 {
				d.Min = 1
			}
			if d.Max < d.Min {
				d.Max = d.Min
			}
			if d.Chance == 0 {
				d.Chance = 100
			}
			if d.Chance < 0 || d.Chance > 100 || d.Min < 0 {
				errs = append(errs, fmt.Errorf("%s : butin %q : chance entre 1 et 100, quantités positives", where, d.Objet))
				bad = true
				continue
			}
			if !cat.Has(d.Objet) {
				warnings = append(warnings, fmt.Sprintf("module %s, %s : objet de butin %q inconnu (module absent ou désactivé), retiré du butin", module, where, d.Objet))
				continue
			}
			loot = append(loot, d)
		}
		if bad {
			continue
		}
		m.Butin = loot
		m.Module, m.ID = module, module+"."+m.ID
		out = append(out, &m)
	}
	return out, warnings, errors.Join(errs...)
}
