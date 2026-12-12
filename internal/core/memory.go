package core

import "github.com/CaptainGrosCHEH/MoteurRP2D/internal/ecs"

// Memoire : interrupteurs (oui / non) et variables (entiers) façon RPG
// Maker. Chaque personnage a la sienne ; le monde a la sienne, portée par
// une entité unique marquée MondeGlobal.
type Memoire struct {
	Interrupteurs map[string]bool `json:"interrupteurs,omitempty"`
	Variables     map[string]int  `json:"variables,omitempty"`
}

// Switch renvoie la valeur d'un interrupteur (faux s'il n'existe pas).
func (m *Memoire) Switch(name string) bool { return m.Interrupteurs[name] }

// SetSwitch fixe un interrupteur (faux = supprimé, pour garder la mémoire
// compacte).
func (m *Memoire) SetSwitch(name string, v bool) {
	if !v {
		delete(m.Interrupteurs, name)
		return
	}
	if m.Interrupteurs == nil {
		m.Interrupteurs = map[string]bool{}
	}
	m.Interrupteurs[name] = true
}

// Var renvoie une variable (0 si elle n'existe pas).
func (m *Memoire) Var(name string) int { return m.Variables[name] }

// SetVar fixe une variable (0 = supprimée).
func (m *Memoire) SetVar(name string, v int) {
	if v == 0 {
		delete(m.Variables, name)
		return
	}
	if m.Variables == nil {
		m.Variables = map[string]int{}
	}
	m.Variables[name] = v
}

// MondeGlobal marque l'entité qui porte la mémoire du monde.
type MondeGlobal struct{}

// Dialogue : parler à cette entité lance l'événement nommé.
type Dialogue struct {
	Evenement string `json:"evenement"`
}

// MemoryOf renvoie la mémoire d'une entité, créée au besoin.
func MemoryOf(w *ecs.World, id ecs.EntityID) *Memoire {
	if m := ecs.Get[Memoire](w, id); m != nil {
		return m
	}
	ecs.Add(w, id, Memoire{})
	return ecs.Get[Memoire](w, id)
}

// WorldMemory renvoie la mémoire du monde, créée au besoin.
func WorldMemory(w *ecs.World) *Memoire {
	var id ecs.EntityID
	ecs.Each(w, func(e ecs.EntityID, _ *MondeGlobal) {
		if id == 0 {
			id = e
		}
	})
	if id == 0 {
		id = w.NewEntity()
		ecs.Add(w, id, MondeGlobal{})
	}
	return MemoryOf(w, id)
}

// DonneesModules : données propres à chaque module, rangées sous
// l'identifiant du module (un module ne voit que les siennes). Elles restent
// en place quand le module est désactivé.
type DonneesModules map[string]map[string]any

// Ciel : saison et météo du monde (sur l'entité du monde).
type Ciel struct {
	Saison string `json:"saison"`
	Meteo  string `json:"meteo"`
	Jusqua int64  `json:"jusqua"` // temps de jeu (ms) du prochain changement de temps
}

// SkyOf renvoie le ciel du monde (créé au besoin).
func SkyOf(w *ecs.World) *Ciel {
	WorldMemory(w)
	var c *Ciel
	ecs.Each(w, func(e ecs.EntityID, _ *MondeGlobal) {
		if c == nil {
			if !ecs.Has[Ciel](w, e) {
				ecs.Add(w, e, Ciel{})
			}
			c = ecs.Get[Ciel](w, e)
		}
	})
	return c
}

// Sky renvoie le ciel du monde s'il existe (sans le créer).
func Sky(w *ecs.World) *Ciel {
	var c *Ciel
	ecs.Each(w, func(_ ecs.EntityID, x *Ciel) {
		if c == nil {
			c = x
		}
	})
	return c
}
