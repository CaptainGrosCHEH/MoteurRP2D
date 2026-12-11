package items

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// Activités d'un PNJ dans son emploi du temps.
const (
	ActStay   = "rester"      // se tient au lieu
	ActWander = "flaner"      // se promène autour du lieu
	ActPatrol = "patrouiller" // va d'un lieu à l'autre (lieux)
	ActSleep  = "dormir"      // dort au lieu (on ne lui parle pas)
)

// NPCDef : un PNJ nommé, déclaré par un module dans pnj.json et placé sur
// une carte par un objet Tiled « apparition_pnj » (pnj = « module.id »).
type NPCDef struct {
	ID        string   `json:"id"`
	Nom       string   `json:"nom"`
	Apparence string   `json:"apparence"`           // villageois, notaire, ou un emoji
	Variante  int      `json:"variante,omitempty"`  // teinte (villageois)
	Dialogue  string   `json:"dialogue,omitempty"`  // événement lancé quand on lui parle
	Repliques []string `json:"repliques,omitempty"` // dites quand un joueur passe près de lui
	Vitesse   float64  `json:"vitesse,omitempty"`   // cases par seconde (2,5 par défaut)
	Emploi    []Slot   `json:"emploi_du_temps,omitempty"`
	Besoins   []Need   `json:"besoins,omitempty"`
	Module    string   `json:"-"`
}

// Need : un besoin d'un PNJ (faim, fatigue, soif…). Son niveau monte de 0 à
// 100 avec le temps de jeu ; au seuil, le PNJ quitte son emploi du temps pour
// aller le combler (au lieu, avec l'activité, pendant la durée indiquée).
// Une activité de l'emploi du temps (dormir…) peut aussi le combler, et un
// joueur peut le combler en lui offrant un objet portant un tag.
type Need struct {
	ID           string  `json:"id"`
	Nom          string  `json:"nom"`
	Hausse       float64 `json:"hausse_par_heure"`        // points par heure de jeu
	Seuil        float64 `json:"seuil,omitempty"`         // 70 par défaut
	Activite     string  `json:"activite,omitempty"`      // rester (défaut) ou flaner
	Lieu         string  `json:"lieu,omitempty"`          // point ou zone (vide : lieu d'apparition)
	DureeHeures  float64 `json:"duree_heures,omitempty"`  // 1 par défaut
	Replique     string  `json:"replique,omitempty"`      // dite en partant le combler
	SatisfaitPar string  `json:"satisfait_par,omitempty"` // activité de l'emploi du temps qui le comble
	Objet        string  `json:"objet_tag,omitempty"`     // tag d'un objet qu'on peut lui offrir
	Merci        string  `json:"merci,omitempty"`         // dite quand un joueur le comble
}

// Threshold : seuil d'urgence.
func (n *Need) Threshold() float64 {
	if n.Seuil > 0 {
		return n.Seuil
	}
	return 70
}

// Hours : durée pour le combler.
func (n *Need) Hours() float64 {
	if n.DureeHeures > 0 {
		return n.DureeHeures
	}
	return 1
}

// Activity : activité pendant qu'il le comble.
func (n *Need) Activity() string {
	if n.Activite != "" {
		return n.Activite
	}
	return ActStay
}

// Need renvoie un besoin par identifiant (nil s'il est inconnu).
func (n *NPCDef) Need(id string) *Need {
	for i := range n.Besoins {
		if n.Besoins[i].ID == id {
			return &n.Besoins[i]
		}
	}
	return nil
}

// Slot : une plage de l'emploi du temps (heures de jeu, de « de » inclus à
// « a » exclu ; de 22 à 6 passe minuit).
type Slot struct {
	De       int      `json:"de"`
	A        int      `json:"a"`
	Activite string   `json:"activite"`
	Lieu     string   `json:"lieu,omitempty"`     // point ou zone de la carte (vide : lieu d'apparition)
	Lieux    []string `json:"lieux,omitempty"`    // patrouille
	Replique string   `json:"replique,omitempty"` // dite en commençant la plage
}

// Speed : vitesse de marche.
func (n *NPCDef) Speed() float64 {
	if n.Vitesse > 0 {
		return n.Vitesse
	}
	return 2.5
}

// SlotAt renvoie la plage de l'heure h (nil : aucune, le PNJ flâne au lieu
// d'apparition).
func (n *NPCDef) SlotAt(h int) (int, *Slot) {
	for i := range n.Emploi {
		s := &n.Emploi[i]
		if (s.De <= s.A && h >= s.De && h < s.A) || (s.De > s.A && (h >= s.De || h < s.A)) {
			return i, s
		}
	}
	return -1, nil
}

var activities = map[string]bool{ActStay: true, ActWander: true, ActPatrol: true, ActSleep: true}

// LoadNPCs lit modules/<module>/pnj.json s'il existe.
func LoadNPCs(module, dir string) ([]*NPCDef, error) {
	b, err := os.ReadFile(filepath.Join(dir, "pnj.json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var file struct {
		PNJ []NPCDef `json:"pnj"`
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&file); err != nil {
		return nil, fmt.Errorf("pnj.json invalide : %w", err)
	}
	var out []*NPCDef
	var errs []error
	seen := map[string]bool{}
	for i := range file.PNJ {
		n := file.PNJ[i]
		where := fmt.Sprintf("pnj.json, PNJ %q", n.ID)
		if !itemID.MatchString(n.ID) || seen[n.ID] {
			errs = append(errs, fmt.Errorf("%s : identifiant invalide ou en double", where))
			continue
		}
		seen[n.ID] = true
		if n.Nom == "" || n.Apparence == "" || n.Vitesse < 0 {
			errs = append(errs, fmt.Errorf("%s : nom et apparence sont obligatoires, vitesse positive", where))
			continue
		}
		bad := false
		for j, s := range n.Emploi {
			switch {
			case s.De < 0 || s.De > 23 || s.A < 0 || s.A > 24 || s.De == s.A:
				errs = append(errs, fmt.Errorf("%s, plage %d : heures de 0 à 24, « de » différent de « a »", where, j+1))
				bad = true
			case !activities[s.Activite]:
				errs = append(errs, fmt.Errorf("%s, plage %d : activité %q inconnue (rester, flaner, patrouiller, dormir)", where, j+1, s.Activite))
				bad = true
			case s.Activite == ActPatrol && len(s.Lieux) < 2:
				errs = append(errs, fmt.Errorf("%s, plage %d : une patrouille demande au moins deux lieux", where, j+1))
				bad = true
			}
		}
		needs := map[string]bool{}
		for _, b := range n.Besoins {
			switch {
			case !itemID.MatchString(b.ID) || needs[b.ID]:
				errs = append(errs, fmt.Errorf("%s, besoin %q : identifiant invalide ou en double", where, b.ID))
				bad = true
			case b.Nom == "" || b.Hausse <= 0:
				errs = append(errs, fmt.Errorf("%s, besoin %q : nom et hausse_par_heure (positive) sont obligatoires", where, b.ID))
				bad = true
			case b.Seuil < 0 || b.Seuil > 100 || b.DureeHeures < 0:
				errs = append(errs, fmt.Errorf("%s, besoin %q : seuil de 0 à 100, durée positive", where, b.ID))
				bad = true
			case b.Activite != "" && b.Activite != ActStay && b.Activite != ActWander:
				errs = append(errs, fmt.Errorf("%s, besoin %q : activité rester ou flaner", where, b.ID))
				bad = true
			case b.SatisfaitPar != "" && !activities[b.SatisfaitPar]:
				errs = append(errs, fmt.Errorf("%s, besoin %q : satisfait_par %q n'est pas une activité", where, b.ID, b.SatisfaitPar))
				bad = true
			case b.Objet != "" && !tagRe.MatchString(b.Objet):
				errs = append(errs, fmt.Errorf("%s, besoin %q : tag %q invalide", where, b.ID, b.Objet))
				bad = true
			}
			needs[b.ID] = true
		}
		if bad {
			continue
		}
		n.Module, n.ID = module, module+"."+n.ID
		out = append(out, &n)
	}
	return out, errors.Join(errs...)
}
