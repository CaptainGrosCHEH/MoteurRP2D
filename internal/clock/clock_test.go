package clock

import (
	"testing"
	"time"
)

func testConfig() Config {
	return Config{TicksPerSecond: 10, TimeScale: 12, DawnHour: 6, DuskHour: 20, TransitionMinutes: 60}
}

func at(h, m int) State {
	return State{GameTimeMs: int64(h)*MsPerHour + int64(m)*MsPerMinute}
}

func TestAdvanceIsExact(t *testing.T) {
	c, err := New(testConfig(), State{})
	if err != nil {
		t.Fatal(err)
	}
	if c.MsPerTick() != 1200 {
		t.Fatalf("ms par tick = %d, attendu 1200", c.MsPerTick())
	}
	if c.TickInterval() != 100*time.Millisecond {
		t.Fatalf("intervalle = %v", c.TickInterval())
	}
	// 10 ticks/s × 12 : 1 heure réelle = 12 heures de jeu.
	for range 36_000 {
		c.Advance()
	}
	if c.GameTimeMs() != 12*MsPerHour || c.Tick() != 36_000 {
		t.Fatalf("après 1 h réelle : %d ms, tick %d", c.GameTimeMs(), c.Tick())
	}
}

func TestPeriods(t *testing.T) {
	cases := []struct {
		h, m  int
		want  Period
		light float64
	}{
		{0, 0, Night, 0},
		{5, 59, Night, 0},
		{6, 0, Dawn, 0},
		{6, 30, Dawn, 0.5},
		{7, 0, Day, 1},
		{19, 59, Day, 1},
		{20, 0, Dusk, 1},
		{20, 15, Dusk, 0.75},
		{21, 0, Night, 0},
		{23, 59, Night, 0},
	}
	for _, tc := range cases {
		c, err := New(testConfig(), at(tc.h, tc.m))
		if err != nil {
			t.Fatal(err)
		}
		if c.Period() != tc.want || c.Light() != tc.light {
			t.Errorf("%02d:%02d : %s lumière %v, attendu %s %v", tc.h, tc.m, c.Period(), c.Light(), tc.want, tc.light)
		}
	}
}

func TestTransitionsAndNewDay(t *testing.T) {
	cfg := testConfig()
	cfg.TimeScale = 600 // 1 tick = 1 minute de jeu
	c, err := New(cfg, at(5, 58))
	if err != nil {
		t.Fatal(err)
	}
	if s := c.Advance(); s.PeriodChanged {
		t.Fatal("changement trop tôt")
	}
	s := c.Advance() // 06:00
	if !s.PeriodChanged || s.Period != Dawn {
		t.Fatalf("aube attendue à 06:00, obtenu %+v", s)
	}

	c, _ = New(cfg, at(23, 59))
	s = c.Advance()
	if !s.NewDay || c.Day() != 2 {
		t.Fatalf("minuit non détecté : %+v, jour %d", s, c.Day())
	}
	if h, m := c.TimeOfDay(); h != 0 || m != 0 {
		t.Fatalf("heure %02d:%02d", h, m)
	}
	if got := c.String(); got != "jour 2, 00:00 (nuit)" {
		t.Fatalf("String() = %q", got)
	}
}

func TestSetTimeScale(t *testing.T) {
	c, _ := New(testConfig(), State{})
	if err := c.SetTimeScale(0); err != nil {
		t.Fatal(err)
	}
	c.Advance()
	if c.GameTimeMs() != 0 || c.Tick() != 1 {
		t.Fatal("le temps doit être figé à l'échelle 0, mais les ticks continuent")
	}
	if err := c.SetTimeScale(-1); err == nil {
		t.Fatal("échelle négative acceptée")
	}
	if err := c.SetTimeScale(60); err != nil || c.MsPerTick() != 6000 {
		t.Fatalf("échelle 60 : %v, %d ms", err, c.MsPerTick())
	}
}

func TestValidate(t *testing.T) {
	bad := []func(*Config){
		func(c *Config) { c.TicksPerSecond = 0 },
		func(c *Config) { c.TimeScale = -2 },
		func(c *Config) { c.DawnHour = 21 },
		func(c *Config) { c.DuskHour = 23.5 },
		func(c *Config) { c.TransitionMinutes = -1 },
	}
	for i, mod := range bad {
		cfg := testConfig()
		mod(&cfg)
		if cfg.Validate() == nil {
			t.Errorf("cas %d : configuration invalide acceptée", i)
		}
	}
	if err := testConfig().Validate(); err != nil {
		t.Fatal(err)
	}
}
