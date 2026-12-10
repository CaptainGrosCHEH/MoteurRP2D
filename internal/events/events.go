// Package events gère les événements façon RPG Maker : des listes de
// commandes écrites en JSON dans monde/evenements/<nom>.json.
//
//	{
//	  "commandes": [
//	    {"message": "Bienvenue au village, {joueur} !", "nom": "Panneau"},
//	    {"si": {"interrupteur": "deja_venu"},
//	     "alors": [{"message": "Encore vous ?"}],
//	     "sinon": [{"interrupteur": "deja_venu", "valeur": true}]},
//	    {"choix": "Entrer dans la maison ?", "options": [
//	      {"texte": "Oui", "commandes": [{"teleporter": {"carte": "maison", "point": "entree"}}]},
//	      {"texte": "Non"}
//	    ]},
//	    {"variable": "visites", "ajouter": 1}
//	  ]
//	}
//
// Interrupteurs et variables sont propres au personnage par défaut, ou
// communs à tout le monde avec "portee": "monde".
package events

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/tilemap"
)

// Portées des interrupteurs et variables.
const (
	ScopeCharacter = "personnage"
	ScopeWorld     = "monde"
)

// Event est un événement chargé.
type Event struct {
	Name      string    `json:"-"`
	Path      string    `json:"-"`
	Commandes []Command `json:"commandes"`
}

// Command est une commande. Exactement un des champs « principaux »
// (message, choix, si, interrupteur, variable, teleporter) doit être rempli.
type Command struct {
	// message : texte affiché ; Nom : qui parle (facultatif).
	Message string `json:"message,omitempty"`
	Nom     string `json:"nom,omitempty"`

	// choix : question et options.
	Choix   string   `json:"choix,omitempty"`
	Options []Option `json:"options,omitempty"`

	// si / alors / sinon.
	Si    *Condition `json:"si,omitempty"`
	Alors []Command  `json:"alors,omitempty"`
	Sinon []Command  `json:"sinon,omitempty"`

	// interrupteur : Valeur (vrai par défaut).
	Interrupteur string `json:"interrupteur,omitempty"`
	Valeur       *bool  `json:"valeur,omitempty"`

	// variable : Fixer ou Ajouter.
	Variable string `json:"variable,omitempty"`
	Fixer    *int   `json:"fixer,omitempty"`
	Ajouter  *int   `json:"ajouter,omitempty"`

	// Portee des interrupteurs et variables (personnage par défaut).
	Portee string `json:"portee,omitempty"`

	// teleporter : vers un point d'une carte.
	Teleporter *Destination `json:"teleporter,omitempty"`
}

// Option d'un choix.
type Option struct {
	Texte     string    `json:"texte"`
	Commandes []Command `json:"commandes,omitempty"`
}

// Condition d'un « si ». Un seul critère par condition.
type Condition struct {
	// Interrupteur : vrai si l'interrupteur vaut Vaut (vrai par défaut).
	Interrupteur string `json:"interrupteur,omitempty"`
	Vaut         *bool  `json:"vaut,omitempty"`
	// Variable : comparée à Egal, Min et Max (bornes comprises).
	Variable string `json:"variable,omitempty"`
	Egal     *int   `json:"egal,omitempty"`
	Min      *int   `json:"min,omitempty"`
	Max      *int   `json:"max,omitempty"`
	Portee   string `json:"portee,omitempty"`
	// Periode : "nuit", "aube", "jour" ou "crépuscule".
	Periode string `json:"periode,omitempty"`
}

// Destination d'une téléportation.
type Destination struct {
	Carte string `json:"carte"`
	Point string `json:"point"`
}

// Kind renvoie la nature de la commande.
func (c *Command) Kind() string {
	var kinds []string
	if c.Message != "" {
		kinds = append(kinds, "message")
	}
	if c.Choix != "" {
		kinds = append(kinds, "choix")
	}
	if c.Si != nil {
		kinds = append(kinds, "si")
	}
	if c.Interrupteur != "" {
		kinds = append(kinds, "interrupteur")
	}
	if c.Variable != "" {
		kinds = append(kinds, "variable")
	}
	if c.Teleporter != nil {
		kinds = append(kinds, "teleporter")
	}
	if len(kinds) != 1 {
		return ""
	}
	return kinds[0]
}

// Library est l'ensemble des événements, par nom.
type Library struct {
	events map[string]*Event
}

// Get renvoie un événement.
func (l *Library) Get(name string) (*Event, bool) {
	e, ok := l.events[name]
	return e, ok
}

// Names renvoie les noms des événements, triés.
func (l *Library) Names() []string {
	names := make([]string, 0, len(l.events))
	for n := range l.events {
		names = append(names, n)
	}
	slices.Sort(names)
	return names
}

// Len renvoie le nombre d'événements.
func (l *Library) Len() int { return len(l.events) }

// NewLibrary crée une bibliothèque à partir d'événements déjà construits
// (tests, événements internes).
func NewLibrary(evs ...*Event) *Library {
	l := &Library{events: map[string]*Event{}}
	for _, e := range evs {
		l.events[e.Name] = e
	}
	return l
}

// LoadDir charge tous les .json d'un dossier (sous-dossiers compris) et
// vérifie chaque événement ainsi que les liens avec les cartes : objets
// « evenement » vers un événement existant, téléportations vers un point
// existant. Toutes les erreurs sont rassemblées. Un dossier absent donne
// une bibliothèque vide.
func LoadDir(dir string, atlas *tilemap.Atlas) (*Library, error) {
	l := &Library{events: map[string]*Event{}}
	var errs []error
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || strings.ToLower(filepath.Ext(path)) != ".json" {
			return nil
		}
		ev, err := loadFile(path)
		if err != nil {
			errs = append(errs, fmt.Errorf("événement %s : %w", path, err))
			return nil
		}
		if prev, dup := l.events[ev.Name]; dup {
			errs = append(errs, fmt.Errorf("deux événements s'appellent %q : %s et %s", ev.Name, prev.Path, path))
			return nil
		}
		l.events[ev.Name] = ev
		return nil
	})
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	for _, name := range l.Names() {
		ev := l.events[name]
		for _, e := range validate(ev.Commandes, atlas, "") {
			errs = append(errs, fmt.Errorf("événement %s, %w", ev.Path, e))
		}
	}
	// Objets « evenement » des cartes.
	for _, mname := range atlas.Names() {
		m, _ := atlas.Get(mname)
		for _, o := range m.ObjectsOf(tilemap.ClassEvent) {
			s := o.Str("script")
			if s == "" {
				errs = append(errs, fmt.Errorf("carte %s, objet #%d « %s » (evenement) : propriété « script » vide (nom d'un fichier de %s, sans .json)", mname, o.ID, o.Name, dir))
				continue
			}
			if _, ok := l.events[s]; !ok {
				errs = append(errs, fmt.Errorf("carte %s, objet #%d « %s » (evenement) : événement %q introuvable dans %s", mname, o.ID, o.Name, s, dir))
			}
		}
	}
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	return l, nil
}

func loadFile(path string) (*Event, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	var ev Event
	if err := dec.Decode(&ev); err != nil {
		return nil, fmt.Errorf("JSON invalide : %w", err)
	}
	ev.Name = strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	ev.Path = path
	return &ev, nil
}

// validate vérifie une liste de commandes ; where situe la commande dans
// les messages (« commande 2 > alors > commande 1 »).
func validate(cmds []Command, atlas *tilemap.Atlas, where string) []error {
	var errs []error
	for i := range cmds {
		c := &cmds[i]
		loc := fmt.Sprintf("%scommande %d", where, i+1)
		fail := func(format string, a ...any) {
			errs = append(errs, fmt.Errorf("%s : "+format, append([]any{loc}, a...)...))
		}
		kind := c.Kind()
		if kind == "" {
			fail("une commande doit avoir exactement un de : message, choix, si, interrupteur, variable, teleporter")
			continue
		}
		if c.Portee != "" && c.Portee != ScopeCharacter && c.Portee != ScopeWorld {
			fail("portee %q inconnue (personnage ou monde)", c.Portee)
		}
		switch kind {
		case "choix":
			if len(c.Options) < 1 || len(c.Options) > 9 {
				fail("un choix a de 1 à 9 options")
			}
			for j, o := range c.Options {
				if o.Texte == "" {
					fail("option %d sans texte", j+1)
				}
				errs = append(errs, validate(o.Commandes, atlas, fmt.Sprintf("%s > option %d > ", loc, j+1))...)
			}
		case "si":
			if err := validateCondition(c.Si); err != nil {
				fail("%v", err)
			}
			errs = append(errs, validate(c.Alors, atlas, loc+" > alors > ")...)
			errs = append(errs, validate(c.Sinon, atlas, loc+" > sinon > ")...)
		case "variable":
			if (c.Fixer == nil) == (c.Ajouter == nil) {
				fail("une variable demande « fixer » ou « ajouter » (un seul)")
			}
		case "teleporter":
			m, ok := atlas.Get(c.Teleporter.Carte)
			if !ok {
				fail("carte %q introuvable", c.Teleporter.Carte)
			} else if _, ok := m.Point(c.Teleporter.Point); !ok {
				fail("point %q introuvable dans la carte %s", c.Teleporter.Point, c.Teleporter.Carte)
			}
		}
		if kind != "choix" && len(c.Options) > 0 {
			fail("« options » sans « choix »")
		}
		if kind != "si" && (len(c.Alors) > 0 || len(c.Sinon) > 0) {
			fail("« alors » ou « sinon » sans « si »")
		}
	}
	return errs
}

func validateCondition(c *Condition) error {
	n := 0
	if c.Interrupteur != "" {
		n++
	}
	if c.Variable != "" {
		n++
		if c.Egal == nil && c.Min == nil && c.Max == nil {
			return errors.New("condition sur variable sans « egal », « min » ni « max »")
		}
	}
	if c.Periode != "" {
		n++
		if !slices.Contains([]string{"nuit", "aube", "jour", "crépuscule"}, c.Periode) {
			return fmt.Errorf("période %q inconnue (nuit, aube, jour, crépuscule)", c.Periode)
		}
	}
	if n != 1 {
		return errors.New("une condition porte sur exactement un critère : interrupteur, variable ou periode")
	}
	if c.Portee != "" && c.Portee != ScopeCharacter && c.Portee != ScopeWorld {
		return fmt.Errorf("portee %q inconnue", c.Portee)
	}
	return nil
}
