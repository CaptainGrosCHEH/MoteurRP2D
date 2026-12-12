package items

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// PermitDef : un permis, déclaré par un module dans permis.json. Il se
// demande au notaire (pièce d'identité exigée) et peut être exigé par une
// recette, une porte, une ressource ou un événement.
type PermitDef struct {
	ID          string `json:"id"` // court dans le fichier, « module.id » ensuite
	Nom         string `json:"nom"`
	Icone       string `json:"icone,omitempty"`
	Description string `json:"description,omitempty"`
	Prix        int    `json:"prix,omitempty"`        // payé à la commune
	DureeJours  int    `json:"duree_jours,omitempty"` // 0 : sans limite
	NiveauMin   int    `json:"niveau_min,omitempty"`
	Module      string `json:"-"`
}

// LoadPermits lit modules/<module>/permis.json s'il existe.
func LoadPermits(module, dir string) ([]*PermitDef, error) {
	b, err := os.ReadFile(filepath.Join(dir, "permis.json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var file struct {
		Permis []PermitDef `json:"permis"`
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&file); err != nil {
		return nil, fmt.Errorf("permis.json invalide : %w", err)
	}
	var out []*PermitDef
	var errs []error
	seen := map[string]bool{}
	for i := range file.Permis {
		p := file.Permis[i]
		where := fmt.Sprintf("permis.json, permis %q", p.ID)
		switch {
		case !itemID.MatchString(p.ID) || seen[p.ID] || p.ID == "identite":
			errs = append(errs, fmt.Errorf("%s : identifiant invalide ou en double", where))
			continue
		case p.Nom == "":
			errs = append(errs, fmt.Errorf("%s : nom obligatoire", where))
			continue
		case p.Prix < 0 || p.DureeJours < 0 || p.NiveauMin < 0:
			errs = append(errs, fmt.Errorf("%s : les valeurs ne peuvent être négatives", where))
			continue
		}
		seen[p.ID] = true
		if p.Icone == "" {
			p.Icone = "📃"
		}
		p.Module = module
		p.ID = module + "." + p.ID
		out = append(out, &p)
	}
	return out, errors.Join(errs...)
}
