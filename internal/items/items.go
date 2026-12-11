// Package items gère les objets : leurs définitions (déclarées par les
// modules dans objets.json) et les opérations sur les inventaires.
//
// Un objet est désigné par « module.objet » (par exemple « base.pomme »).
// Les règles de jeu s'appuient sur les tags plutôt que sur les
// identifiants : une recette demande « un objet avec le tag outil:hache »,
// pas « la hache du module Forgeron ».
package items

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

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/core"
)

// Def est la définition d'un objet.
type Def struct {
	ID          string   `json:"id"` // court dans objets.json, complet (« module.id ») dans le catalogue
	Nom         string   `json:"nom"`
	Description string   `json:"description,omitempty"`
	Icone       string   `json:"icone,omitempty"` // emoji (en attendant les graphismes)
	Tags        []string `json:"tags,omitempty"`
	PileMax     int      `json:"pile_max,omitempty"`    // 1 = non empilable (défaut)
	Emplacement string   `json:"emplacement,omitempty"` // emplacement d'équipement, ou vide
	Consommable bool     `json:"consommable,omitempty"` // disparaît quand on l'utilise
	Utilisable  bool     `json:"utilisable,omitempty"`  // propose « Utiliser »
	Posable     bool     `json:"posable,omitempty"`     // peut être posé sur une propriété
	Bloquant    bool     `json:"bloquant,omitempty"`    // posé, il bloque le passage
	// Bonus : caractéristiques ajoutées tant que l'objet est équipé.
	Bonus map[string]float64 `json:"bonus,omitempty"`
	// Quand on l'utilise : soin immédiat (négatif : dégâts), effet
	// temporaire (« module.effet »), effets retirés (par tag), recharge en
	// minutes de jeu avant de pouvoir réutiliser un objet du même type.
	Soin     int      `json:"soin,omitempty"`
	Effet    string   `json:"effet,omitempty"`
	Guerit   []string `json:"guerit,omitempty"`
	Recharge int      `json:"recharge_minutes,omitempty"`
	// Mana : mana rendu ; Apprend : sort appris (« module.sort »).
	Mana    int    `json:"mana,omitempty"`
	Apprend string `json:"apprend,omitempty"`
	// Niveau : niveau du personnage requis pour équiper ou utiliser l'objet.
	Niveau int    `json:"niveau,omitempty"`
	Module string `json:"module,omitempty"`
}

// HasTag indique si l'objet porte le tag.
func (d *Def) HasTag(tag string) bool { return slices.Contains(d.Tags, tag) }

// Catalog : toutes les définitions des modules actifs.
type Catalog struct {
	defs map[string]*Def
}

// NewCatalog crée un catalogue qui ne contient que les objets du cœur.
func NewCatalog() *Catalog {
	c := &Catalog{defs: map[string]*Def{}}
	for _, d := range CoreDefs() {
		c.defs[d.ID] = d
	}
	return c
}

// Get renvoie une définition.
func (c *Catalog) Get(id string) (*Def, bool) {
	if c == nil {
		return nil, false
	}
	d, ok := c.defs[id]
	return d, ok
}

// Has indique si l'objet existe.
func (c *Catalog) Has(id string) bool { _, ok := c.Get(id); return ok }

// All renvoie les définitions, triées par identifiant.
func (c *Catalog) All() []*Def {
	list := make([]*Def, 0, len(c.defs))
	for _, d := range c.defs {
		list = append(list, d)
	}
	slices.SortFunc(list, func(a, b *Def) int { return strings.Compare(a.ID, b.ID) })
	return list
}

// Objets du cœur : copies papier des actes officiels.
const (
	ItemDeed     = "core.acte_propriete"
	ItemLease    = "core.bail"
	ItemIdentity = "core.piece_identite"
	ItemPermit   = "core.permis"
)

// CoreDefs : objets fournis par le cœur (toujours présents).
func CoreDefs() []*Def {
	return []*Def{
		{ID: ItemDeed, Nom: "Acte de propriété", Icone: "📜", Module: "core", PileMax: 1, Utilisable: true,
			Description: "Copie d'un acte du registre de la commune.", Tags: []string{"document", "document:acte_propriete"}},
		{ID: ItemLease, Nom: "Bail", Icone: "📄", Module: "core", PileMax: 1, Utilisable: true,
			Description: "Copie d'un contrat de location du registre de la commune.", Tags: []string{"document", "document:bail"}},
		{ID: ItemIdentity, Nom: "Pièce d'identité", Icone: "🪪", Module: "core", PileMax: 1, Utilisable: true,
			Description: "Copie d'une pièce d'identité du registre de la commune.", Tags: []string{"document", "document:identite"}},
		{ID: ItemPermit, Nom: "Permis", Icone: "📃", Module: "core", PileMax: 1, Utilisable: true,
			Description: "Copie d'un permis du registre de la commune.", Tags: []string{"document", "document:permis"}},
	}
}

// AddRef pose un document (référence au registre) dans une case vide ;
// renvoie faux si le sac est plein.
func AddRef(inv *core.Inventaire, id string, ref uint64) bool {
	for i := range inv.Cases {
		if inv.Cases[i].Vide() {
			inv.Cases[i] = core.Pile{Objet: id, Quantite: 1, Ref: ref}
			return true
		}
	}
	return false
}

// Define ajoute une définition déjà complète (tests, objets internes).
func (c *Catalog) Define(d *Def) {
	if d.PileMax == 0 {
		d.PileMax = 1
	}
	c.defs[d.ID] = d
}

var (
	itemID = regexp.MustCompile(`^[a-z][a-z0-9_]{0,47}$`)
	tagRe  = regexp.MustCompile(`^[a-z0-9_]+(:[a-z0-9_]+)*$`)
)

// LoadModule lit modules/<module>/objets.json s'il existe et ajoute ses
// objets au catalogue (sous « module.id »).
func (c *Catalog) LoadModule(module, dir string) error {
	b, err := os.ReadFile(filepath.Join(dir, "objets.json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var file struct {
		Objets []Def `json:"objets"`
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&file); err != nil {
		return fmt.Errorf("objets.json invalide : %w", err)
	}
	var errs []error
	for i := range file.Objets {
		d := file.Objets[i]
		where := fmt.Sprintf("objets.json, objet %q", d.ID)
		if !itemID.MatchString(d.ID) {
			errs = append(errs, fmt.Errorf("%s : identifiant invalide (minuscules, chiffres, _)", where))
			continue
		}
		if d.Nom == "" {
			errs = append(errs, fmt.Errorf("%s : nom obligatoire", where))
		}
		if d.PileMax == 0 {
			d.PileMax = 1
		}
		if d.PileMax < 1 || d.PileMax > 9999 {
			errs = append(errs, fmt.Errorf("%s : pile_max entre 1 et 9999", where))
		}
		if d.Emplacement != "" && !slices.Contains(core.EquipmentSlots, d.Emplacement) {
			errs = append(errs, fmt.Errorf("%s : emplacement %q inconnu (%s)", where, d.Emplacement, strings.Join(core.EquipmentSlots, ", ")))
		}
		if d.Emplacement != "" && d.PileMax != 1 {
			errs = append(errs, fmt.Errorf("%s : un objet qui s'équipe n'est pas empilable", where))
		}
		for _, t := range d.Tags {
			if !tagRe.MatchString(t) {
				errs = append(errs, fmt.Errorf("%s : tag %q invalide (minuscules, chiffres, _, séparés par « : »)", where, t))
			}
		}
		for k := range d.Bonus {
			if !StatRe.MatchString(k) {
				errs = append(errs, fmt.Errorf("%s : caractéristique %q invalide (minuscules et _)", where, k))
			}
		}
		if len(d.Bonus) > 0 && d.Emplacement == "" {
			errs = append(errs, fmt.Errorf("%s : un bonus n'a de sens que pour un objet qui s'équipe", where))
		}
		for _, t := range d.Guerit {
			if !tagRe.MatchString(t) {
				errs = append(errs, fmt.Errorf("%s : tag %q invalide dans guerit", where, t))
			}
		}
		if d.Recharge < 0 {
			errs = append(errs, fmt.Errorf("%s : recharge_minutes négative", where))
		}
		if d.Mana < 0 {
			errs = append(errs, fmt.Errorf("%s : mana négatif", where))
		}
		if d.Consommable || d.Soin != 0 || d.Effet != "" || len(d.Guerit) > 0 || d.Mana != 0 || d.Apprend != "" {
			d.Utilisable = true
		}
		d.Module = module
		d.ID = module + "." + d.ID
		if _, dup := c.defs[d.ID]; dup {
			errs = append(errs, fmt.Errorf("%s : déclaré deux fois", where))
			continue
		}
		c.defs[d.ID] = &d
	}
	return errors.Join(errs...)
}

// ParseList lit une liste « base.pomme:3, base.pain » (quantité 1 par
// défaut), comme la propriété « contenu » des coffres.
func ParseList(s string) ([]core.Pile, error) {
	var out []core.Pile
	for part := range strings.SplitSeq(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		id, qty := part, 1
		if i := strings.LastIndex(part, ":"); i > 0 {
			if _, err := fmt.Sscanf(part[i+1:], "%d", &qty); err != nil || qty < 1 {
				return nil, fmt.Errorf("quantité invalide dans %q", part)
			}
			id = strings.TrimSpace(part[:i])
		}
		out = append(out, core.Pile{Objet: id, Quantite: qty})
	}
	return out, nil
}

// --- Opérations sur les inventaires ---

// pileMax renvoie la taille maximale d'une pile (1 pour un objet inconnu).
func (c *Catalog) pileMax(id string) int {
	if d, ok := c.Get(id); ok {
		return d.PileMax
	}
	return 1
}

// Room renvoie combien d'exemplaires de l'objet l'inventaire peut encore
// recevoir.
func (c *Catalog) Room(inv *core.Inventaire, id string) int {
	max := c.pileMax(id)
	n := 0
	for _, p := range inv.Cases {
		switch {
		case p.Vide():
			n += max
		case p.Objet == id && p.Ref == 0:
			n += max - p.Quantite
		}
	}
	return n
}

// Add ajoute des exemplaires (d'abord sur les piles existantes, puis dans
// les cases vides) et renvoie le nombre qui n'a pas trouvé de place.
func (c *Catalog) Add(inv *core.Inventaire, id string, qty int) (left int) {
	max := c.pileMax(id)
	for i := range inv.Cases {
		if qty == 0 {
			return 0
		}
		p := &inv.Cases[i]
		if p.Objet == id && p.Ref == 0 && p.Quantite < max {
			k := min(qty, max-p.Quantite)
			p.Quantite += k
			qty -= k
		}
	}
	for i := range inv.Cases {
		if qty == 0 {
			return 0
		}
		p := &inv.Cases[i]
		if p.Vide() {
			k := min(qty, max)
			*p = core.Pile{Objet: id, Quantite: k}
			qty -= k
		}
	}
	return qty
}

// AddAll ajoute toutes les piles ou aucune : renvoie faux (et ne change
// rien) s'il n'y a pas la place pour tout.
func (c *Catalog) AddAll(inv *core.Inventaire, piles []core.Pile) bool {
	trial := core.Inventaire{Cases: slices.Clone(inv.Cases)}
	for _, p := range piles {
		if c.Add(&trial, p.Objet, p.Quantite) > 0 {
			return false
		}
	}
	inv.Cases = trial.Cases
	return true
}

// Count renvoie le nombre d'exemplaires d'un objet.
func Count(inv *core.Inventaire, id string) int {
	n := 0
	for _, p := range inv.Cases {
		if p.Objet == id {
			n += p.Quantite
		}
	}
	return n
}

// Remove retire qty exemplaires si l'inventaire les contient tous (tout ou
// rien), en vidant d'abord les dernières cases.
func Remove(inv *core.Inventaire, id string, qty int) bool {
	if qty <= 0 || Count(inv, id) < qty {
		return false
	}
	for i := len(inv.Cases) - 1; i >= 0 && qty > 0; i-- {
		p := &inv.Cases[i]
		if p.Objet != id {
			continue
		}
		k := min(qty, p.Quantite)
		p.Quantite -= k
		qty -= k
		if p.Quantite == 0 {
			*p = core.Pile{}
		}
	}
	return true
}

// HasTag indique si l'inventaire (ou l'équipement) contient un objet
// portant le tag.
func (c *Catalog) HasTag(inv *core.Inventaire, eq *core.Equipement, tag string) bool {
	check := func(p core.Pile) bool {
		d, ok := c.Get(p.Objet)
		return !p.Vide() && ok && d.HasTag(tag)
	}
	if inv != nil {
		for _, p := range inv.Cases {
			if check(p) {
				return true
			}
		}
	}
	if eq != nil {
		for _, p := range eq.Emplacements {
			if check(p) {
				return true
			}
		}
	}
	return false
}

// NewInventory crée un inventaire vide de n cases.
func NewInventory(n int) core.Inventaire { return core.Inventaire{Cases: make([]core.Pile, n)} }

// CountTag renvoie le nombre d'exemplaires portant le tag (documents
// exclus).
func (c *Catalog) CountTag(inv *core.Inventaire, tag string) int {
	n := 0
	for _, p := range inv.Cases {
		if d, ok := c.Get(p.Objet); ok && !p.Vide() && p.Ref == 0 && d.HasTag(tag) {
			n += p.Quantite
		}
	}
	return n
}

// RemoveTag retire qty exemplaires d'objets portant le tag (tout ou rien),
// en vidant d'abord les dernières cases. Les documents ne sont jamais pris.
func (c *Catalog) RemoveTag(inv *core.Inventaire, tag string, qty int) bool {
	if qty <= 0 || c.CountTag(inv, tag) < qty {
		return false
	}
	for i := len(inv.Cases) - 1; i >= 0 && qty > 0; i-- {
		p := &inv.Cases[i]
		d, ok := c.Get(p.Objet)
		if !ok || p.Vide() || p.Ref != 0 || !d.HasTag(tag) {
			continue
		}
		k := min(qty, p.Quantite)
		p.Quantite -= k
		qty -= k
		if p.Quantite == 0 {
			*p = core.Pile{}
		}
	}
	return true
}
