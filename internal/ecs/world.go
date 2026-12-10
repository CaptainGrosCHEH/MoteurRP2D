// Package ecs fournit un ECS minimal : des entités (simples identifiants),
// des composants (structures Go enregistrées sous un nom) et le parcours des
// entités qui possèdent un ou plusieurs composants.
//
// Les systèmes eux-mêmes sont dans le package sim : l'ECS ne connaît ni
// l'horloge ni la boucle.
//
// Le monde n'est pas protégé contre les accès concurrents : seule la boucle
// de simulation le manipule.
//
// Les erreurs de programmation (composant non enregistré, entité inexistante)
// provoquent une panique : elles doivent être corrigées dans le code, pas
// gérées à l'exécution.
package ecs

import (
	"fmt"
	"reflect"
	"slices"
)

// EntityID identifie une entité. 0 n'est jamais attribué.
type EntityID uint64

// World contient toutes les entités et leurs composants.
type World struct {
	nextID EntityID
	alive  map[EntityID]struct{}
	byName map[string]*store
	byType map[reflect.Type]*store
	// dormant garde, telles quelles, les données de composants dont le type
	// n'est pas enregistré (module désactivé). Elles sont resauvegardées sans
	// modification et réveillées si le type est enregistré plus tard.
	dormant map[string]map[EntityID][]byte
}

type store struct {
	name string
	typ  reflect.Type
	data map[EntityID]any // valeurs de type *T
}

// NewWorld crée un monde vide.
func NewWorld() *World {
	return &World{
		nextID:  1,
		alive:   map[EntityID]struct{}{},
		byName:  map[string]*store{},
		byType:  map[reflect.Type]*store{},
		dormant: map[string]map[EntityID][]byte{},
	}
}

// Register enregistre le type de composant T sous un nom unique et stable
// (c'est ce nom qui est écrit dans la base). Si des données dormantes de ce
// nom existent, elles sont décodées et rattachées à leurs entités.
func Register[T any](w *World, name string) error {
	t := reflect.TypeFor[T]()
	if name == "" {
		return fmt.Errorf("ecs: nom de composant vide pour %v", t)
	}
	if _, ok := w.byName[name]; ok {
		return fmt.Errorf("ecs: composant %q déjà enregistré", name)
	}
	if _, ok := w.byType[t]; ok {
		return fmt.Errorf("ecs: type %v déjà enregistré", t)
	}
	s := &store{name: name, typ: t, data: map[EntityID]any{}}
	if raw, ok := w.dormant[name]; ok {
		for id, b := range raw {
			v, err := decode[T](b)
			if err != nil {
				return fmt.Errorf("ecs: réveil du composant %q de l'entité %d : %w", name, id, err)
			}
			s.data[id] = v
		}
		delete(w.dormant, name)
	}
	w.byName[name] = s
	w.byType[t] = s
	return nil
}

// MustRegister est comme Register mais panique en cas d'erreur.
func MustRegister[T any](w *World, name string) {
	if err := Register[T](w, name); err != nil {
		panic(err)
	}
}

// NewEntity crée une entité vide.
func (w *World) NewEntity() EntityID {
	id := w.nextID
	w.nextID++
	w.alive[id] = struct{}{}
	return id
}

// Destroy supprime une entité et tous ses composants (y compris dormants).
// Sans effet si l'entité n'existe pas.
func (w *World) Destroy(id EntityID) {
	if _, ok := w.alive[id]; !ok {
		return
	}
	delete(w.alive, id)
	for _, s := range w.byName {
		delete(s.data, id)
	}
	for _, raw := range w.dormant {
		delete(raw, id)
	}
}

// Alive indique si l'entité existe.
func (w *World) Alive(id EntityID) bool {
	_, ok := w.alive[id]
	return ok
}

// Count renvoie le nombre d'entités.
func (w *World) Count() int { return len(w.alive) }

// Entities renvoie toutes les entités, triées par identifiant.
func (w *World) Entities() []EntityID {
	ids := make([]EntityID, 0, len(w.alive))
	for id := range w.alive {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids
}

// ComponentNames renvoie les noms des composants enregistrés, triés.
func (w *World) ComponentNames() []string {
	names := make([]string, 0, len(w.byName))
	for n := range w.byName {
		names = append(names, n)
	}
	slices.Sort(names)
	return names
}

// DormantNames renvoie les noms des composants dormants, triés.
func (w *World) DormantNames() []string {
	names := make([]string, 0, len(w.dormant))
	for n := range w.dormant {
		names = append(names, n)
	}
	slices.Sort(names)
	return names
}

func storeFor[T any](w *World) *store {
	t := reflect.TypeFor[T]()
	s, ok := w.byType[t]
	if !ok {
		panic(fmt.Sprintf("ecs: composant %v non enregistré", t))
	}
	return s
}

// Add ajoute (ou remplace) le composant T de l'entité.
func Add[T any](w *World, id EntityID, c T) {
	if !w.Alive(id) {
		panic(fmt.Sprintf("ecs: entité %d inexistante", id))
	}
	s := storeFor[T](w)
	v := c
	s.data[id] = &v
}

// Get renvoie le composant T de l'entité, ou nil si elle ne l'a pas.
// Le pointeur permet de modifier le composant sur place.
func Get[T any](w *World, id EntityID) *T {
	v, ok := storeFor[T](w).data[id]
	if !ok {
		return nil
	}
	return v.(*T)
}

// Has indique si l'entité possède le composant T.
func Has[T any](w *World, id EntityID) bool {
	_, ok := storeFor[T](w).data[id]
	return ok
}

// Remove retire le composant T de l'entité.
func Remove[T any](w *World, id EntityID) {
	delete(storeFor[T](w).data, id)
}

func sortedIDs(m map[EntityID]any) []EntityID {
	ids := make([]EntityID, 0, len(m))
	for id := range m {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids
}

// Each appelle fn pour chaque entité possédant T, par identifiant croissant
// (ordre stable : la simulation reste reproductible). fn peut détruire des
// entités ou retirer des composants : celles qui disparaissent en cours de
// parcours sont sautées.
func Each[T any](w *World, fn func(EntityID, *T)) {
	s := storeFor[T](w)
	for _, id := range sortedIDs(s.data) {
		v, ok := s.data[id]
		if !ok {
			continue
		}
		fn(id, v.(*T))
	}
}

// Each2 appelle fn pour chaque entité possédant à la fois A et B.
func Each2[A, B any](w *World, fn func(EntityID, *A, *B)) {
	sa, sb := storeFor[A](w), storeFor[B](w)
	// On parcourt le plus petit des deux ensembles.
	small := sa
	if len(sb.data) < len(sa.data) {
		small = sb
	}
	for _, id := range sortedIDs(small.data) {
		a, okA := sa.data[id]
		b, okB := sb.data[id]
		if !okA || !okB {
			continue
		}
		fn(id, a.(*A), b.(*B))
	}
}
