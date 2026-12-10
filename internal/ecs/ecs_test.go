package ecs

import (
	"encoding/json"
	"reflect"
	"testing"
)

type pos struct {
	X, Y float64
}
type nom struct {
	V string
}

func newTestWorld(t *testing.T) *World {
	t.Helper()
	w := NewWorld()
	MustRegister[pos](w, "pos")
	MustRegister[nom](w, "nom")
	return w
}

func TestEntitiesAndComponents(t *testing.T) {
	w := newTestWorld(t)
	a, b, c := w.NewEntity(), w.NewEntity(), w.NewEntity()
	if a == 0 || a == b || w.Count() != 3 {
		t.Fatal("identifiants incorrects")
	}
	Add(w, a, pos{1, 2})
	Add(w, b, pos{3, 4})
	Add(w, b, nom{"b"})
	Add(w, c, nom{"c"})

	Get[pos](w, a).X = 10 // modification sur place
	if Get[pos](w, a).X != 10 {
		t.Fatal("modification sur place perdue")
	}
	if Get[pos](w, c) != nil || Has[pos](w, c) {
		t.Fatal("c ne doit pas avoir de position")
	}

	var seen []EntityID
	Each(w, func(id EntityID, _ *pos) { seen = append(seen, id) })
	if !reflect.DeepEqual(seen, []EntityID{a, b}) {
		t.Fatalf("Each : %v", seen)
	}
	seen = nil
	Each2(w, func(id EntityID, _ *pos, n *nom) { seen = append(seen, id) })
	if !reflect.DeepEqual(seen, []EntityID{b}) {
		t.Fatalf("Each2 : %v", seen)
	}

	Remove[nom](w, b)
	if Has[nom](w, b) {
		t.Fatal("Remove sans effet")
	}
	w.Destroy(a)
	if w.Alive(a) || Get[pos](w, a) != nil || w.Count() != 2 {
		t.Fatal("Destroy incomplet")
	}
	if d := w.NewEntity(); d <= c {
		t.Fatal("un identifiant a été réutilisé")
	}
}

func TestDestroyDuringEach(t *testing.T) {
	w := newTestWorld(t)
	var ids []EntityID
	for range 5 {
		id := w.NewEntity()
		Add(w, id, pos{})
		ids = append(ids, id)
	}
	n := 0
	Each(w, func(id EntityID, _ *pos) {
		n++
		if id == ids[0] {
			w.Destroy(ids[1])
		}
	})
	if n != 4 {
		t.Fatalf("%d entités parcourues, attendu 4", n)
	}
}

func TestPanics(t *testing.T) {
	w := newTestWorld(t)
	mustPanic(t, "type non enregistré", func() { Get[struct{ Z int }](w, 1) })
	mustPanic(t, "entité inexistante", func() { Add(w, 42, pos{}) })
	if Register[pos](w, "autre") == nil || Register[struct{}](w, "pos") == nil {
		t.Fatal("double enregistrement accepté")
	}
}

func mustPanic(t *testing.T, what string, fn func()) {
	t.Helper()
	defer func() {
		if recover() == nil {
			t.Errorf("%s : panique attendue", what)
		}
	}()
	fn()
}

func TestSnapshotRoundTrip(t *testing.T) {
	w := newTestWorld(t)
	a := w.NewEntity()
	Add(w, a, pos{0.1, 1e-300})
	Add(w, a, nom{"élan"})
	b := w.NewEntity()
	Add(w, b, nom{"b"})
	w.Destroy(w.NewEntity()) // identifiant 3 consommé puis détruit

	snap, err := w.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	w2 := newTestWorld(t)
	if err := w2.Restore(snap); err != nil {
		t.Fatal(err)
	}
	snap2, _ := w2.Snapshot()
	if !reflect.DeepEqual(snap, snap2) {
		t.Fatalf("instantanés différents :\n%+v\n%+v", snap, snap2)
	}
	if *Get[pos](w2, a) != (pos{0.1, 1e-300}) {
		t.Fatal("flottants altérés")
	}
	if id := w2.NewEntity(); id != 4 {
		t.Fatalf("prochain identifiant %d, attendu 4", id)
	}
	if err := w2.Restore(snap); err == nil {
		t.Fatal("Restore sur un monde non vide accepté")
	}
}

func TestDormantComponents(t *testing.T) {
	w := newTestWorld(t)
	a := w.NewEntity()
	Add(w, a, pos{1, 2})
	Add(w, a, nom{"a"})
	snap, _ := w.Snapshot()

	// Le module « nom » est désactivé : ses données dorment mais survivent.
	w2 := NewWorld()
	MustRegister[pos](w2, "pos")
	if err := w2.Restore(snap); err != nil {
		t.Fatal(err)
	}
	if got := w2.DormantNames(); !reflect.DeepEqual(got, []string{"nom"}) {
		t.Fatalf("dormants : %v", got)
	}
	snap2, _ := w2.Snapshot()
	if !reflect.DeepEqual(snap, snap2) {
		t.Fatal("les données dormantes n'ont pas été resauvegardées à l'identique")
	}

	// Réactivation : les données se réveillent.
	MustRegister[nom](w2, "nom")
	if n := Get[nom](w2, a); n == nil || n.V != "a" {
		t.Fatal("composant non réveillé")
	}
	if len(w2.DormantNames()) != 0 {
		t.Fatal("dormants restants")
	}
}

func TestRestoreRejectsUnknownFields(t *testing.T) {
	w := newTestWorld(t)
	snap := Snapshot{NextID: 2, Entities: []EntitySnapshot{{
		ID: 1, Components: map[string]json.RawMessage{"pos": json.RawMessage(`{"X":1,"Inconnu":2}`)},
	}}}
	if err := w.Restore(snap); err == nil {
		t.Fatal("champ inconnu accepté")
	}
}
