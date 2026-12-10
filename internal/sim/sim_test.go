package sim_test

import (
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/clock"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/core"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/ecs"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/persistence"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/persistence/sqlitestore"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/sim"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/testworld"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/tilemap"
)

// Cartes livrées dans le dépôt.
func atlas(t *testing.T) *tilemap.Atlas {
	t.Helper()
	a, _, err := tilemap.LoadDir("../../monde/cartes")
	if err != nil || a.Len() == 0 {
		t.Fatalf("cartes : %v", err)
	}
	return a
}

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

func clockCfg() clock.Config {
	// 1 tick = 1 minute de jeu : quelques milliers de ticks couvrent
	// plusieurs jours, nuits comprises.
	return clock.Config{TicksPerSecond: 10, TimeScale: 600, DawnHour: 6, DuskHour: 20, TransitionMinutes: 60}
}

// newLoop crée une boucle sur le monde de test, neuf ou restauré.
func newLoop(t *testing.T, saved *persistence.State, store persistence.Store) *sim.Loop {
	t.Helper()
	w := ecs.NewWorld()
	if err := core.Register(w); err != nil {
		t.Fatal(err)
	}
	if err := testworld.Register(w); err != nil {
		t.Fatal(err)
	}
	a := atlas(t)
	var cs clock.State
	if saved == nil {
		cs.GameTimeMs = 8 * clock.MsPerHour
		if testworld.Populate(w, a) == 0 {
			t.Fatal("aucun villageois")
		}
	} else {
		cs = saved.Clock
		if err := w.Restore(saved.World); err != nil {
			t.Fatal(err)
		}
	}
	c, err := clock.New(clockCfg(), cs)
	if err != nil {
		t.Fatal(err)
	}
	l := sim.New(c, w, store, sim.Options{Log: quiet})
	for _, s := range testworld.Systems(a) {
		l.AddSystem(s)
	}
	l.AddSystem(core.MovementSystem(a))
	return l
}

func state(t *testing.T, l *sim.Loop) *persistence.State {
	t.Helper()
	st, err := l.State()
	if err != nil {
		t.Fatal(err)
	}
	st.SavedAt = time.Time{}
	return st
}

// Un monde sauvegardé en base puis repris doit évoluer exactement comme un
// monde qui n'a jamais été arrêté.
func TestResumeIsExact(t *testing.T) {
	const before, after = 2000, 3000
	ctx := context.Background()

	ref := newLoop(t, nil, nil)
	for range before + after {
		ref.Step()
	}

	path := filepath.Join(t.TempDir(), "monde.db")
	store, err := sqlitestore.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	first := newLoop(t, nil, store)
	for range before {
		first.Step()
	}
	if err := first.SaveNow(ctx); err != nil {
		t.Fatal(err)
	}
	store.Close() // « arrêt du serveur »

	store, err = sqlitestore.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	saved, err := store.Load(ctx)
	if err != nil || saved == nil {
		t.Fatalf("relecture : %v", err)
	}
	resumed := newLoop(t, saved, store)
	for range after {
		resumed.Step()
	}

	got, want := state(t, resumed), state(t, ref)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("le monde repris a divergé :\n%+v\n%+v", got, want)
	}
	// Le monde a réellement vécu : temps écoulé, repas pris, arbres poussés.
	if want.Clock.GameTimeMs != 8*clock.MsPerHour+5000*clock.MsPerMinute {
		t.Fatalf("temps de jeu %d", want.Clock.GameTimeMs)
	}
	w := resumed.World()
	repas, stades, trajets := 0, 0, 0
	ecs.Each(w, func(_ ecs.EntityID, f *testworld.Faim) { repas += f.Repas })
	ecs.Each(w, func(_ ecs.EntityID, c *testworld.Croissance) { stades += c.Stade })
	ecs.Each(w, func(_ ecs.EntityID, f *testworld.Flaneur) { trajets += f.Trajets })
	if repas == 0 || stades == 0 || trajets == 0 {
		t.Fatalf("le monde n'a pas évolué : %d repas, %d stades, %d trajets", repas, stades, trajets)
	}
	// Personne n'a traversé un mur.
	ecs.Each(w, func(id ecs.EntityID, p *core.Position) {
		m, _ := atlas(t).Get(p.Carte)
		if !m.Walkable(p.Cell()) {
			t.Errorf("entité %d sur une case bloquée %s", id, p.Cell())
		}
	})
}

func TestTreesDoNotGrowAtNight(t *testing.T) {
	l := newLoop(t, nil, nil)
	// Avancer jusqu'à 21:00 (nuit).
	for l.Clock().Period() != clock.Night {
		l.Step()
	}
	var prog []float64
	ecs.Each(l.World(), func(_ ecs.EntityID, c *testworld.Croissance) { prog = append(prog, c.Progression) })
	for range 60 { // une heure de nuit
		l.Step()
	}
	i := 0
	ecs.Each(l.World(), func(_ ecs.EntityID, c *testworld.Croissance) {
		if c.Progression != prog[i] {
			t.Errorf("un arbre a poussé la nuit")
		}
		i++
	})
}

func TestPanickingSystemDoesNotStopTheWorld(t *testing.T) {
	l := newLoop(t, nil, nil)
	var calls atomic.Int32
	l.AddSystem(sim.SystemFunc{SystemName: "boum", Fn: func(*sim.Context) { panic("boum") }})
	l.AddSystem(sim.SystemFunc{SystemName: "après", Fn: func(*sim.Context) { calls.Add(1) }})
	l.Step()
	l.Step()
	if calls.Load() != 2 {
		t.Fatal("les systèmes suivants n'ont pas tourné")
	}
}

// memStore compte les sauvegardes.
type memStore struct {
	saves atomic.Int32
	last  atomic.Pointer[persistence.State]
}

func (m *memStore) Load(context.Context) (*persistence.State, error) { return m.last.Load(), nil }
func (m *memStore) Save(_ context.Context, st *persistence.State) error {
	m.saves.Add(1)
	m.last.Store(st)
	return nil
}
func (m *memStore) Close() error { return nil }

func TestRunSavesPeriodicallyAndOnStop(t *testing.T) {
	store := &memStore{}
	w := ecs.NewWorld()
	cfg := clockCfg()
	cfg.TicksPerSecond = 200
	c, _ := clock.New(cfg, clock.State{})
	l := sim.New(c, w, store, sim.Options{SaveEvery: 50 * time.Millisecond, Log: quiet})
	saveAsked := false
	l.AddSystem(sim.SystemFunc{SystemName: "demande", Fn: func(ctx *sim.Context) {
		if ctx.Step.Tick == 3 {
			ctx.RequestSave()
			saveAsked = true
		}
	}})

	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	if err := l.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if !saveAsked {
		t.Fatal("système non exécuté")
	}
	if n := store.saves.Load(); n < 3 {
		t.Fatalf("%d sauvegardes seulement", n)
	}
	// La dernière sauvegarde est celle de l'arrêt : elle contient le dernier tick.
	if last := store.last.Load(); last.Clock.Tick != c.Tick() || c.Tick() < 20 {
		t.Fatalf("dernière sauvegarde au tick %d, horloge au tick %d", last.Clock.Tick, c.Tick())
	}
}
