package gameplay

import (
	"io"
	"log/slog"
	"math/rand/v2"
	"testing"

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/clock"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/core"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/ecs"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/events"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/sim"
)

func TestSeasonsAndWeather(t *testing.T) {
	e := New(nil, events.NewLibrary(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	for day, want := range map[int64]string{1: "printemps", 7: "printemps", 8: "ete", 15: "automne", 22: "hiver", 29: "printemps"} {
		if got := e.SeasonOf(day); got != want {
			t.Errorf("jour %d : %s, attendu %s", day, got, want)
		}
	}
	// Tirages : jamais de neige en été, jamais d'orage en hiver.
	r := rand.New(rand.NewPCG(1, 2))
	seen := map[string]int{}
	for range 2000 {
		seen["ete:"+pickWeather("ete", r)]++
		seen["hiver:"+pickWeather("hiver", r)]++
	}
	if seen["ete:neige"] > 0 || seen["hiver:orage"] > 0 || seen["hiver:neige"] < 500 || seen["ete:clair"] < 1000 {
		t.Fatalf("%v", seen)
	}

	// Le système : saison du jour, temps tiré, puis gardé jusqu'à l'échéance.
	w := ecs.NewWorld()
	core.Register(w)
	c, _ := clock.New(clock.Config{TicksPerSecond: 10, TimeScale: 60, DawnHour: 6, DuskHour: 20, TransitionMinutes: 60},
		clock.State{GameTimeMs: 21 * clock.MsPerDay})
	sys := e.SkySystem()
	ctx := &sim.Context{World: w, Clock: c}
	sys.Update(ctx)
	season, wx := SkyNow(w)
	if season != "hiver" || wx == "" || wx == "orage" {
		t.Fatalf("%s %s", season, wx)
	}
	sky := core.Sky(w)
	until := sky.Jusqua
	sys.Update(ctx)
	if core.Sky(w).Jusqua != until {
		t.Fatal("le temps a changé avant l'échéance")
	}
	// Sans météo : toujours clair.
	e.SetWeather(WeatherRules{DaysPerSeason: 7, MinHours: 2, MaxHours: 8})
	sky.Jusqua = 0
	sys.Update(ctx)
	if _, wx := SkyNow(w); wx != "clair" {
		t.Fatal(wx)
	}
}
