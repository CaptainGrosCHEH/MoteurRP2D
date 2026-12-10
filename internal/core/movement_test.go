package core

import (
	"io"
	"log/slog"
	"math"
	"testing"

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/clock"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/ecs"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/sim"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/tilemap"
)

func setup(t *testing.T, scale float64) (*sim.Loop, *ecs.World, *tilemap.Map) {
	t.Helper()
	atlas, _, err := tilemap.LoadDir("../../monde/cartes")
	if err != nil {
		t.Fatal(err)
	}
	m, _ := atlas.Get("village")
	w := ecs.NewWorld()
	if err := Register(w); err != nil {
		t.Fatal(err)
	}
	c, _ := clock.New(clock.Config{TicksPerSecond: 10, TimeScale: scale, DawnHour: 6, DuskHour: 20, TransitionMinutes: 60}, clock.State{})
	l := sim.New(c, w, nil, sim.Options{Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	l.AddSystem(MovementSystem(atlas))
	return l, w, m
}

func TestMovementFollowsPathInRealTime(t *testing.T) {
	for _, scale := range []float64{1, 3600} { // la vitesse ne dépend pas du temps de jeu
		l, w, m := setup(t, scale)
		from, to := tilemap.Cell{X: 20, Y: 15}, tilemap.Cell{X: 10, Y: 10} // départ → devant la maison
		path, ok := m.FindPath(from, to, 0)
		if !ok {
			t.Fatal("pas de chemin")
		}
		e := w.NewEntity()
		ecs.Add(w, e, At("village", from))
		ecs.Add(w, e, Trajet{Chemin: path, Vitesse: 4})

		ticks := 0
		for ecs.Get[Trajet](w, e).Chemin != nil {
			l.Step()
			ticks++
			if !m.Walkable(ecs.Get[Position](w, e).Cell()) {
				t.Fatalf("entité sur une case bloquée %v", ecs.Get[Position](w, e))
			}
			if ticks > 1000 {
				t.Fatal("n'arrive jamais")
			}
		}
		p := ecs.Get[Position](w, e)
		if p.Cell() != to || p.X != 10.5 || p.Y != 10.5 {
			t.Fatalf("arrivée en %+v", p)
		}
		// Longueur du chemin / 4 cases par seconde × 10 ticks par seconde.
		length := 0.0
		prev := from
		for _, c := range path {
			length += math.Hypot(float64(c.X-prev.X), float64(c.Y-prev.Y))
			prev = c
		}
		want := int(math.Ceil(length / 4 * 10))
		if ticks != want {
			t.Fatalf("échelle %v : %d ticks, attendu %d", scale, ticks, want)
		}
	}
}

func TestMovementStopsOnBlockedCell(t *testing.T) {
	l, w, _ := setup(t, 1)
	e := w.NewEntity()
	ecs.Add(w, e, At("village", tilemap.Cell{X: 20, Y: 17}))
	// Chemin (périmé) qui traverse le puits en (21,17).
	ecs.Add(w, e, Trajet{Chemin: []tilemap.Cell{{X: 21, Y: 17}, {X: 22, Y: 17}}, Vitesse: 4})
	l.Step()
	if ecs.Get[Trajet](w, e).Chemin != nil || ecs.Get[Position](w, e).Cell() != (tilemap.Cell{X: 20, Y: 17}) {
		t.Fatal("le trajet bloqué aurait dû être abandonné sur place")
	}
}

func TestCheckPositions(t *testing.T) {
	atlas, _, _ := tilemap.LoadDir("../../monde/cartes")
	w := ecs.NewWorld()
	Register(w)
	ecs.Add(w, w.NewEntity(), Position{Carte: "village", X: 1.5, Y: 1.5})
	ecs.Add(w, w.NewEntity(), Position{Carte: "disparue", X: 1, Y: 1})
	ecs.Add(w, w.NewEntity(), Position{Carte: "maison", X: 99, Y: 1})
	if got := CheckPositions(w, atlas); len(got) != 2 {
		t.Fatalf("%v", got)
	}
}
