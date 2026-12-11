package gameplay

import (
	"io"
	"log/slog"
	"testing"

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/clock"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/core"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/ecs"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/events"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/items"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/sim"
)

func TestLevels(t *testing.T) {
	e := New(nil, events.NewLibrary(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if e.XPFor(1) != 20 || e.XPFor(2) != 28 || e.XPFor(30) != 0 {
		t.Fatalf("%d %d %d", e.XPFor(1), e.XPFor(2), e.XPFor(30))
	}
	w := ecs.NewWorld()
	core.Register(w)
	c, _ := clock.New(clock.Config{TicksPerSecond: 10, TimeScale: 60, DawnHour: 6, DuskHour: 20, TransitionMinutes: 60}, clock.State{})
	ctx := &sim.Context{World: w, Clock: c}
	id := w.NewEntity()
	ecs.Add(w, id, core.Joueur{Compte: "a"})
	e.ensureCharacter(w, id)
	base := e.Stats(w, id)
	ecs.Get[core.Vie](w, id).Points = 10

	// 50 XP : niveau 1 → 2 (20), 2 → 3 (28), reste 2.
	e.gainXP(ctx, id, 50, "test")
	n := ecs.Get[core.Niveau](w, id)
	if n.Valeur != 3 || n.XP != 2 {
		t.Fatalf("%+v", n)
	}
	st := e.Stats(w, id)
	if st[items.StatLifeMax] != base[items.StatLifeMax]+10 || st["force"] != base["force"]+2 {
		t.Fatalf("bonus de niveau : %v / %v", st, base)
	}
	if v := ecs.Get[core.Vie](w, id); v.Points != st[items.StatLifeMax] {
		t.Fatal("vie pleine au nouveau niveau")
	}
	// Expérience d'un monstre selon l'écart de niveau.
	wolf := &items.MonsterDef{Vie: 30, Attaque: 5, Defense: 1, Niveau: 3}
	if e.monsterXP(w, id, wolf) != 13 {
		t.Fatalf("même niveau : %d", e.monsterXP(w, id, wolf))
	}
	n.Valeur = 13
	if got := e.monsterXP(w, id, wolf); got != 1 {
		t.Fatalf("monstre bien plus faible : %d", got)
	}
	n.Valeur = 30
	e.gainXP(ctx, id, 1000, "test")
	if n.Valeur != 30 || n.XP != 0 {
		t.Fatalf("niveau maximal : %+v", n)
	}
	// Les non-joueurs ne gagnent rien.
	npc := w.NewEntity()
	e.gainXP(ctx, npc, 100, "test")
	if ecs.Has[core.Niveau](w, npc) {
		t.Fatal("un PNJ a gagné de l'expérience")
	}
}
