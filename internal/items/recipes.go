package items

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Recipe : une recette de fabrication, déclarée par un module dans
// recettes.json. Les ingrédients se désignent par objet précis ou par tag
// (« n'importe quel bois »), les outils et le poste de travail par tag.
type Recipe struct {
	ID          string       `json:"id"` // court dans le fichier, « module.id » ensuite
	Nom         string       `json:"nom"`
	Resultat    string       `json:"resultat"` // objet fabriqué
	Quantite    int          `json:"quantite,omitempty"`
	Ingredients []Ingredient `json:"ingredients"`
	Outils      []string     `json:"outils,omitempty"` // tags d'outils (sac ou équipement), non consommés
	Poste       string       `json:"poste,omitempty"`  // tag d'un objet posé à portée (établi…), vide : à la main
	Permis      string       `json:"permis,omitempty"` // permis exigé (« module.id »), vide : aucun
	Module      string       `json:"-"`
}

// Ingredient : un objet précis ou n'importe quel objet portant un tag.
type Ingredient struct {
	Objet    string `json:"objet,omitempty"`
	Tag      string `json:"tag,omitempty"`
	Quantite int    `json:"quantite,omitempty"`
}

// Qty renvoie la quantité (1 par défaut).
func (i Ingredient) Qty() int { return max(i.Quantite, 1) }

// Qty renvoie la quantité fabriquée (1 par défaut).
func (r *Recipe) Qty() int { return max(r.Quantite, 1) }

// LoadRecipes lit modules/<module>/recettes.json s'il existe. Les recettes
// gardent l'ordre du fichier (ordre d'affichage). Une recette
// dont un objet manque au catalogue (module absent) est écartée avec un
// avertissement ; une recette mal écrite est une erreur.
func LoadRecipes(module, dir string, cat *Catalog) (recipes []*Recipe, warnings []string, err error) {
	b, err := os.ReadFile(filepath.Join(dir, "recettes.json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	var file struct {
		Recettes []Recipe `json:"recettes"`
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&file); err != nil {
		return nil, nil, fmt.Errorf("recettes.json invalide : %w", err)
	}
	var errs []error
	seen := map[string]bool{}
	for i := range file.Recettes {
		r := file.Recettes[i]
		where := fmt.Sprintf("recettes.json, recette %q", r.ID)
		if !itemID.MatchString(r.ID) || seen[r.ID] {
			errs = append(errs, fmt.Errorf("%s : identifiant invalide ou en double", where))
			continue
		}
		seen[r.ID] = true
		if r.Nom == "" || r.Resultat == "" || len(r.Ingredients) == 0 {
			errs = append(errs, fmt.Errorf("%s : nom, resultat et ingredients sont obligatoires", where))
			continue
		}
		if r.Quantite < 0 {
			errs = append(errs, fmt.Errorf("%s : quantité négative", where))
			continue
		}
		var missing []string
		if !cat.Has(r.Resultat) {
			missing = append(missing, r.Resultat)
		}
		bad := false
		for _, in := range r.Ingredients {
			if (in.Objet == "") == (in.Tag == "") || in.Quantite < 0 {
				errs = append(errs, fmt.Errorf("%s : chaque ingrédient a soit « objet », soit « tag », et une quantité positive", where))
				bad = true
				break
			}
			if in.Objet != "" && !cat.Has(in.Objet) {
				missing = append(missing, in.Objet)
			}
			if in.Tag != "" && !tagRe.MatchString(in.Tag) {
				errs = append(errs, fmt.Errorf("%s : tag %q invalide", where, in.Tag))
				bad = true
			}
		}
		if bad {
			continue
		}
		if len(missing) > 0 {
			warnings = append(warnings, fmt.Sprintf("module %s, %s : objet(s) %s inconnu(s) (module absent ou désactivé) : recette écartée",
				module, where, strings.Join(missing, ", ")))
			continue
		}
		r.Module = module
		r.ID = module + "." + r.ID
		recipes = append(recipes, &r)
	}
	return recipes, warnings, errors.Join(errs...)
}
