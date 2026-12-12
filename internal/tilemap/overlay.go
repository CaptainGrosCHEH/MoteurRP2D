package tilemap

import "sync"

// Overlay : collisions qui changent en jeu (meubles posés, arbre abattu…),
// superposées à celles de la carte. blocked bloque une case franchissable ;
// freed libère une case bloquée par la carte (une souche à la place de
// l'arbre). Partagé entre les versions successives d'une carte.
type Overlay struct {
	mu      sync.RWMutex
	blocked map[Cell]bool
	freed   map[Cell]bool
}

// Set remplace les cases bloquées et libérées.
func (o *Overlay) Set(blocked, freed map[Cell]bool) {
	o.mu.Lock()
	o.blocked, o.freed = blocked, freed
	o.mu.Unlock()
}

func (o *Overlay) state(c Cell) (blocked, freed bool) {
	if o == nil {
		return false, false
	}
	o.mu.RLock()
	defer o.mu.RUnlock()
	return o.blocked[c], o.freed[c]
}

// Dynamic renvoie la surcouche de collisions de la carte (créée au besoin).
func (m *Map) Dynamic() *Overlay {
	if m.dyn == nil {
		m.dyn = &Overlay{}
	}
	return m.dyn
}
