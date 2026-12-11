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

// CropDef : une culture, déclarée par un module dans ferme.json. On la
// sème en posant sa graine sur un terrain agricole.
type CropDef struct {
	ID       string   `json:"id"`
	Nom      string   `json:"nom"`
	Graine   string   `json:"graine"`  // objet semé (doit être posable)
	Produit  string   `json:"produit"` // objet récolté
	Quantite int      `json:"quantite,omitempty"`
	Graines  int      `json:"graines_rendues,omitempty"` // graines rendues à la récolte
	Heures   int      `json:"croissance_heures"`         // heures de jeu jusqu'à maturité
	Etapes   []string `json:"etapes"`                    // icônes, de la pousse à la maturité
	Arrosage bool     `json:"arrosage,omitempty"`        // ne pousse que si arrosée depuis moins d'un jour
	Saisons  []string `json:"saisons,omitempty"`         // saisons où l'on peut semer (vide : toutes)
	Module   string   `json:"-"`
}

// AnimalDef : un animal d'élevage. On l'installe en posant son objet sur un
// terrain agricole ; nourri, il produit.
type AnimalDef struct {
	ID         string `json:"id"`
	Nom        string `json:"nom"`
	Objet      string `json:"objet"` // objet posé (doit être posable), rendu quand on reprend l'animal
	Icone      string `json:"icone"`
	Nourriture string `json:"nourriture"` // tag de ce qu'il mange
	Produit    string `json:"produit"`
	Quantite   int    `json:"quantite,omitempty"`
	Heures     int    `json:"production_heures"` // heures de jeu (nourri) par production
	StockMax   int    `json:"stock_max,omitempty"`
	Module     string `json:"-"`
}

// Qty : quantité récoltée (1 par défaut).
func (c *CropDef) Qty() int { return max(c.Quantite, 1) }

// Stage renvoie l'icône du stade atteint après h heures de croissance.
func (c *CropDef) Stage(h float64) string {
	n := len(c.Etapes)
	i := min(n-1, int(h/float64(c.Heures)*float64(n-1)))
	return c.Etapes[max(i, 0)]
}

// Mature : la culture a fini de pousser.
func (c *CropDef) Mature(h float64) bool { return h >= float64(c.Heures) }

// Qty : quantité produite (1 par défaut).
func (a *AnimalDef) Qty() int { return max(a.Quantite, 1) }

// Max : production qui peut s'accumuler avant d'être collectée.
func (a *AnimalDef) Max() int {
	if a.StockMax > 0 {
		return a.StockMax
	}
	return 3 * a.Qty()
}

// LoadFarm lit modules/<module>/ferme.json s'il existe. Une culture ou un
// animal dont un objet manque (module absent) est écarté avec un
// avertissement ; une déclaration mal écrite est une erreur.
func LoadFarm(module, dir string, cat *Catalog) (crops []*CropDef, animals []*AnimalDef, warnings []string, err error) {
	b, err := os.ReadFile(filepath.Join(dir, "ferme.json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil, nil, nil
	}
	if err != nil {
		return nil, nil, nil, err
	}
	var file struct {
		Cultures []CropDef   `json:"cultures"`
		Animaux  []AnimalDef `json:"animaux"`
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&file); err != nil {
		return nil, nil, nil, fmt.Errorf("ferme.json invalide : %w", err)
	}
	var errs []error
	seen := map[string]bool{}
	missing := func(ids ...string) []string {
		var m []string
		for _, id := range ids {
			if !cat.Has(id) {
				m = append(m, id)
			}
		}
		return m
	}
	notPosable := func(id string) bool { d, ok := cat.Get(id); return ok && !d.Posable }
	for i := range file.Cultures {
		c := file.Cultures[i]
		where := fmt.Sprintf("ferme.json, culture %q", c.ID)
		switch {
		case !itemID.MatchString(c.ID) || seen["c"+c.ID]:
			errs = append(errs, fmt.Errorf("%s : identifiant invalide ou en double", where))
			continue
		case c.Nom == "" || c.Graine == "" || c.Produit == "" || len(c.Etapes) < 2:
			errs = append(errs, fmt.Errorf("%s : nom, graine, produit et au moins deux etapes sont obligatoires", where))
			continue
		case c.Heures < 1 || c.Quantite < 0 || c.Graines < 0:
			errs = append(errs, fmt.Errorf("%s : croissance_heures doit valoir au moins 1, les quantités ne peuvent être négatives", where))
			continue
		}
		seen["c"+c.ID] = true
		if m := missing(c.Graine, c.Produit); len(m) > 0 {
			warnings = append(warnings, fmt.Sprintf("module %s, %s : objet(s) %s inconnu(s) (module absent ou désactivé) : culture écartée", module, where, strings.Join(m, ", ")))
			continue
		}
		if notPosable(c.Graine) {
			errs = append(errs, fmt.Errorf("%s : la graine %s doit être « posable »", where, c.Graine))
			continue
		}
		c.Module, c.ID = module, module+"."+c.ID
		crops = append(crops, &c)
	}
	for i := range file.Animaux {
		a := file.Animaux[i]
		where := fmt.Sprintf("ferme.json, animal %q", a.ID)
		switch {
		case !itemID.MatchString(a.ID) || seen["a"+a.ID]:
			errs = append(errs, fmt.Errorf("%s : identifiant invalide ou en double", where))
			continue
		case a.Nom == "" || a.Objet == "" || a.Produit == "" || a.Icone == "":
			errs = append(errs, fmt.Errorf("%s : nom, objet, icone et produit sont obligatoires", where))
			continue
		case a.Nourriture != "" && !tagRe.MatchString(a.Nourriture):
			errs = append(errs, fmt.Errorf("%s : tag de nourriture %q invalide", where, a.Nourriture))
			continue
		case a.Heures < 1 || a.Quantite < 0 || a.StockMax < 0:
			errs = append(errs, fmt.Errorf("%s : production_heures doit valoir au moins 1, les quantités ne peuvent être négatives", where))
			continue
		}
		seen["a"+a.ID] = true
		if m := missing(a.Objet, a.Produit); len(m) > 0 {
			warnings = append(warnings, fmt.Sprintf("module %s, %s : objet(s) %s inconnu(s) (module absent ou désactivé) : animal écarté", module, where, strings.Join(m, ", ")))
			continue
		}
		if notPosable(a.Objet) {
			errs = append(errs, fmt.Errorf("%s : l'objet %s doit être « posable »", where, a.Objet))
			continue
		}
		a.Module, a.ID = module, module+"."+a.ID
		animals = append(animals, &a)
	}
	return crops, animals, warnings, errors.Join(errs...)
}
