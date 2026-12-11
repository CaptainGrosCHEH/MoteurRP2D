package tilemap

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// Atlas est l'ensemble des cartes du monde, indexées par nom.
type Atlas struct {
	Dir  string
	mu   sync.RWMutex // une carte peut être remplacée (mode créateur)
	maps map[string]*Map
}

// Get renvoie une carte par son nom.
func (a *Atlas) Get(name string) (*Map, bool) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	m, ok := a.maps[name]
	return m, ok
}

// Replace remplace une carte déjà connue (rechargée après modification).
func (a *Atlas) Replace(m *Map) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if old := a.maps[m.Name]; old != nil {
		m.dyn = old.Dynamic() // collisions dynamiques gardées
	}
	a.maps[m.Name] = m
}

// Names renvoie les noms des cartes, triés.
func (a *Atlas) Names() []string {
	a.mu.RLock()
	defer a.mu.RUnlock()
	names := make([]string, 0, len(a.maps))
	for n := range a.maps {
		names = append(names, n)
	}
	slices.Sort(names)
	return names
}

// Len renvoie le nombre de cartes.
func (a *Atlas) Len() int {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return len(a.maps)
}

func timestamp() string { return time.Now().Format("20060102-150405.000") }

// LoadDir charge toutes les cartes .tmj d'un dossier (sous-dossiers
// compris) et vérifie les liens entre elles (portes). Le nom d'une carte
// est celui de son fichier sans extension ; il doit être unique.
// Un dossier absent donne un atlas vide.
func LoadDir(dir string) (*Atlas, []string, error) {
	a := &Atlas{Dir: dir, maps: map[string]*Map{}}
	var warnings []string
	var errs []error
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		switch strings.ToLower(filepath.Ext(path)) {
		case ".tmj":
		case ".tmx":
			warnings = append(warnings, fmt.Sprintf("%s : format XML ignoré, enregistrer la carte en JSON (.tmj)", path))
			return nil
		default:
			return nil
		}
		m, w, err := Load(path)
		for _, s := range w {
			warnings = append(warnings, fmt.Sprintf("carte %s : %s", path, s))
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("carte %s :\n  %s", path, strings.ReplaceAll(err.Error(), "\n", "\n  ")))
			return nil
		}
		if prev, dup := a.maps[m.Name]; dup {
			errs = append(errs, fmt.Errorf("deux cartes portent le nom %q : %s et %s", m.Name, prev.Path, path))
			return nil
		}
		m.dyn = &Overlay{}
		a.maps[m.Name] = m
		return nil
	})
	if errors.Is(err, os.ErrNotExist) {
		return a, []string{fmt.Sprintf("dossier de cartes %s absent", dir)}, nil
	}
	if err != nil {
		return nil, warnings, err
	}

	// Les maisons doivent désigner une carte intérieure existante.
	for _, name := range a.Names() {
		for _, o := range a.maps[name].ObjectsOf(ClassProperty) {
			in := o.Str("carte_interieure")
			if o.Str("type") == "maison" && in == "" {
				errs = append(errs, fmt.Errorf("carte %s, %s (propriete maison) : propriété carte_interieure obligatoire", name, o.label()))
			} else if in != "" {
				if _, ok := a.maps[in]; !ok {
					errs = append(errs, fmt.Errorf("carte %s, %s (propriete) : carte intérieure %q introuvable", name, o.label(), in))
				}
			}
			if o.Int("prix") < 0 || o.Int("loyer") < 0 {
				errs = append(errs, fmt.Errorf("carte %s, %s (propriete) : prix et loyer ne peuvent pas être négatifs", name, o.label()))
			}
		}
	}

	// Les portes doivent mener à un point existant.
	for _, name := range a.Names() {
		m := a.maps[name]
		for _, d := range m.ObjectsOf(ClassDoor) {
			target, ok := a.maps[d.Str("carte_cible")]
			if !ok {
				errs = append(errs, fmt.Errorf("carte %s, %s (porte) : carte cible %q introuvable", name, d.label(), d.Str("carte_cible")))
				continue
			}
			p, ok := target.Point(d.Str("point_cible"))
			if !ok {
				errs = append(errs, fmt.Errorf("carte %s, %s (porte) : point %q introuvable dans la carte %s",
					name, d.label(), d.Str("point_cible"), target.Name))
				continue
			}
			if _, loop := target.DoorAt(p.Cell()); loop {
				warnings = append(warnings, fmt.Sprintf("carte %s, %s (porte) : le point d'arrivée %q est lui-même sur une porte (aller-retour sans fin)",
					name, d.label(), p.Name))
			}
		}
	}
	if len(errs) > 0 {
		return nil, warnings, errors.Join(errs...)
	}
	return a, warnings, nil
}
