package gameplay

import (
	"io"
	"log/slog"
	"testing"

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/bus"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/clock"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/core"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/ecs"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/events"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/modules"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/sim"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/tilemap"
)

func TestNamedNPCSchedule(t *testing.T) {
	atlas, _, err := tilemap.LoadDir("../../monde/cartes")
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	b := bus.New(log)
	mods := modules.NewManager("../../modules", b, log)
	if err := mods.Load([]string{"habitants"}, nil); err != nil {
		t.Fatal(err)
	}
	defer mods.Close()
	e := New(atlas, events.NewLibrary(), log)
	e.SetBus(b)
	e.SetModules(mods)
	var activities []string
	b.Subscribe("test", EventNPCActivity, func(_ *sim.Context, _ string, d bus.Data) {
		activities = append(activities, d["nom"].(string)+":"+d["activite"].(string))
	})
	w := ecs.NewWorld()
	core.Register(w)
	if warn := e.InitNPCs(w); len(warn) != 0 {
		t.Fatal(warn)
	}
	if warn := e.InitNPCs(w); len(warn) != 0 { // pas de doublon
		t.Fatal(warn)
	}
	// 1 tick = 3 minutes de jeu, 0,1 s réelle.
	c, _ := clock.New(clock.Config{TicksPerSecond: 10, TimeScale: 1800, DawnHour: 6, DuskHour: 20, TransitionMinutes: 60},
		clock.State{GameTimeMs: 8 * clock.MsPerHour})
	loop := sim.New(c, w, nil, sim.Options{Log: log})
	loop.AddSystem(e.NPCSystem())
	loop.AddSystem(core.MovementSystem(atlas))

	byName := map[string]ecs.EntityID{}
	ecs.Each(w, func(id ecs.EntityID, p *core.PNJ) { byName[core.NameOf(w, id)] = id })
	if len(byName) != 3 {
		t.Fatalf("PNJ créés : %v", byName)
	}
	bertrand, odon := byName["Bertrand"], byName["Odon"]
	cell := func(id ecs.EntityID) tilemap.Cell { return ecs.Get[core.Position](w, id).Cell() }

	for range 40 { // 8 h → 10 h
		loop.Step()
	}
	if got := cell(bertrand); got != (tilemap.Cell{X: 12, Y: 10}) {
		t.Fatalf("Bertrand devrait être devant la forge à 10 h : %v", got)
	}
	if ecs.Get[core.Dialogue](w, bertrand).Evenement != "bertrand" {
		t.Fatal("on doit pouvoir parler à Bertrand éveillé")
	}
	if got := cell(odon); got == (tilemap.Cell{X: 20, Y: 3}) {
		t.Fatal("Odon devrait patrouiller")
	}

	for range 340 { // → 3 h du matin (Odon n'a pas soif : il garde la place)
		loop.Step()
		if p := ecs.Get[core.PNJ](w, odon); p.Besoins != nil {
			p.Besoins["soif"] = 0
		}
	}
	if h, _ := c.TimeOfDay(); h != 3 {
		t.Fatalf("heure %d", h)
	}
	if got := cell(bertrand); got != (tilemap.Cell{X: 10, Y: 10}) {
		t.Fatalf("Bertrand devrait dormir devant chez lui : %v %+v %+v %+v", got, *ecs.Get[core.Position](w, bertrand), *ecs.Get[core.Trajet](w, bertrand), *ecs.Get[core.PNJ](w, bertrand))
	}
	if ecs.Get[core.Dialogue](w, bertrand).Evenement != sleepDialogue {
		t.Fatal("Bertrand dort")
	}
	m, _ := atlas.Get("village")
	if z := zoneNamed(m, "place du village"); !containsCell(z.Cells, cell(odon)) {
		t.Fatalf("Odon devrait garder la place la nuit : %v", cell(odon))
	}
	want := map[string]bool{"Bertrand:rester": false, "Bertrand:flaner": false, "Bertrand:dormir": false, "Odon:patrouiller": false, "Odon:rester": false}
	for _, a := range activities {
		if _, ok := want[a]; ok {
			want[a] = true
		}
	}
	for k, ok := range want {
		if !ok {
			t.Errorf("activité %s jamais annoncée (%v)", k, activities)
		}
	}

	// Vue de l'administration, réinitialisation.
	list := e.NPCs(&sim.Context{World: w, Clock: c})
	if len(list) != 3 {
		t.Fatalf("liste : %+v", list)
	}
	if err := e.ResetNPC(&sim.Context{World: w, Clock: c}, bertrand); err != nil || cell(bertrand) != (tilemap.Cell{X: 12, Y: 11}) {
		t.Fatalf("réinitialisation : %v %v", err, cell(bertrand))
	}
	if warn := ValidateNPCs(atlas, mods.NPCs(), func(string) bool { return false }); len(warn) != 2 {
		t.Fatalf("dialogues absents de la bibliothèque : %v", warn)
	}
}

func containsCell(cells []tilemap.Cell, c tilemap.Cell) bool {
	for _, x := range cells {
		if x == c {
			return true
		}
	}
	return false
}
