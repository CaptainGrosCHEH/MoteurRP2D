// Package clock gère le temps du monde : tick fixe, temps de jeu accéléré
// et cycle jour/nuit.
//
// Le temps de jeu est compté en millisecondes entières depuis le début du
// monde (jour 1 à 00:00). Chaque tick l'avance d'un nombre entier de
// millisecondes : la simulation est donc parfaitement reproductible et une
// reprise après sauvegarde retombe exactement au même instant.
package clock

import (
	"errors"
	"fmt"
	"math"
	"time"
)

// Durées de jeu, en millisecondes.
const (
	MsPerMinute int64 = 60_000
	MsPerHour   int64 = 60 * MsPerMinute
	MsPerDay    int64 = 24 * MsPerHour
)

// Period est la partie de la journée.
type Period int

const (
	Night Period = iota
	Dawn
	Day
	Dusk
)

func (p Period) String() string {
	switch p {
	case Night:
		return "nuit"
	case Dawn:
		return "aube"
	case Day:
		return "jour"
	case Dusk:
		return "crépuscule"
	}
	return fmt.Sprintf("période(%d)", int(p))
}

// Config règle l'horloge.
type Config struct {
	// TicksPerSecond : nombre de ticks de simulation par seconde réelle.
	TicksPerSecond int
	// TimeScale : secondes de jeu écoulées par seconde réelle
	// (12 = une journée de jeu dure 2 heures réelles ; 0 = temps figé).
	TimeScale float64
	// DawnHour : heure de jeu où commence l'aube (0 à 24, décimales permises).
	DawnHour float64
	// DuskHour : heure de jeu où commence le crépuscule.
	DuskHour float64
	// TransitionMinutes : durée de l'aube et du crépuscule, en minutes de jeu.
	TransitionMinutes int
}

// Validate vérifie la cohérence des réglages.
func (c Config) Validate() error {
	if c.TicksPerSecond < 1 || c.TicksPerSecond > 1000 {
		return fmt.Errorf("ticks par seconde invalide (%d) : attendu entre 1 et 1000", c.TicksPerSecond)
	}
	if err := validateScale(c.TimeScale); err != nil {
		return err
	}
	if c.TransitionMinutes < 0 {
		return errors.New("durée de transition négative")
	}
	dawn := hourToMs(c.DawnHour)
	dusk := hourToMs(c.DuskHour)
	trans := int64(c.TransitionMinutes) * MsPerMinute
	if c.DawnHour < 0 || c.DuskHour > 24 {
		return errors.New("heures d'aube et de crépuscule attendues entre 0 et 24")
	}
	if dawn+trans > dusk {
		return errors.New("l'aube (avec sa transition) doit se terminer avant le crépuscule")
	}
	if dusk+trans > MsPerDay {
		return errors.New("le crépuscule (avec sa transition) doit se terminer avant minuit")
	}
	return nil
}

func validateScale(s float64) error {
	if math.IsNaN(s) || s < 0 || s > 100_000 {
		return fmt.Errorf("échelle de temps invalide (%v) : attendu entre 0 et 100000", s)
	}
	return nil
}

func hourToMs(h float64) int64 { return int64(math.Round(h * float64(MsPerHour))) }

// State est ce qui est sauvegardé pour reprendre exactement.
type State struct {
	Tick       uint64 `json:"tick"`
	GameTimeMs int64  `json:"temps_jeu_ms"`
}

// Step décrit ce qu'un tick vient de faire avancer.
type Step struct {
	Tick       uint64
	GameTimeMs int64
	DeltaMs    int64 // temps de jeu écoulé pendant ce tick
	// RealSeconds : durée réelle d'un tick (1 / ticks par seconde). Sert aux
	// mouvements, qui se font en temps réel quelle que soit l'échelle.
	RealSeconds   float64
	Period        Period
	PeriodChanged bool // la période a changé pendant ce tick
	NewDay        bool // minuit a été franchi pendant ce tick
}

// DeltaHours renvoie le temps de jeu écoulé pendant le tick, en heures.
func (s Step) DeltaHours() float64 { return float64(s.DeltaMs) / float64(MsPerHour) }

// Clock est l'horloge du monde. Elle n'est pas protégée contre les accès
// concurrents : seule la boucle de simulation la manipule.
type Clock struct {
	cfg       Config
	state     State
	msPerTick int64
	period    Period
}

// New crée une horloge à partir d'un état (zéro pour un monde neuf).
func New(cfg Config, st State) (*Clock, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	c := &Clock{cfg: cfg, state: st}
	c.msPerTick = computeMsPerTick(cfg.TimeScale, cfg.TicksPerSecond)
	c.period = c.periodAt(st.GameTimeMs)
	return c, nil
}

func computeMsPerTick(scale float64, tps int) int64 {
	return int64(math.Round(1000 * scale / float64(tps)))
}

// Advance fait avancer l'horloge d'un tick.
func (c *Clock) Advance() Step {
	prevDay := c.state.GameTimeMs / MsPerDay
	prevPeriod := c.period
	c.state.Tick++
	c.state.GameTimeMs += c.msPerTick
	c.period = c.periodAt(c.state.GameTimeMs)
	return Step{
		Tick:          c.state.Tick,
		GameTimeMs:    c.state.GameTimeMs,
		DeltaMs:       c.msPerTick,
		RealSeconds:   1 / float64(c.cfg.TicksPerSecond),
		Period:        c.period,
		PeriodChanged: c.period != prevPeriod,
		NewDay:        c.state.GameTimeMs/MsPerDay != prevDay,
	}
}

// SetTimeScale change la vitesse du temps de jeu en cours de route.
func (c *Clock) SetTimeScale(scale float64) error {
	if err := validateScale(scale); err != nil {
		return err
	}
	c.cfg.TimeScale = scale
	c.msPerTick = computeMsPerTick(scale, c.cfg.TicksPerSecond)
	return nil
}

// TimeScale renvoie l'échelle de temps actuelle.
func (c *Clock) TimeScale() float64 { return c.cfg.TimeScale }

// MsPerTick renvoie le temps de jeu ajouté à chaque tick.
func (c *Clock) MsPerTick() int64 { return c.msPerTick }

// TickInterval renvoie la durée réelle d'un tick.
func (c *Clock) TickInterval() time.Duration {
	return time.Second / time.Duration(c.cfg.TicksPerSecond)
}

// State renvoie l'état à sauvegarder.
func (c *Clock) State() State { return c.state }

// Tick renvoie le numéro du dernier tick effectué.
func (c *Clock) Tick() uint64 { return c.state.Tick }

// GameTimeMs renvoie le temps de jeu écoulé depuis le début du monde.
func (c *Clock) GameTimeMs() int64 { return c.state.GameTimeMs }

// Day renvoie le numéro du jour de jeu (le premier jour vaut 1).
func (c *Clock) Day() int64 { return c.state.GameTimeMs/MsPerDay + 1 }

// TimeOfDay renvoie l'heure et la minute de jeu.
func (c *Clock) TimeOfDay() (hour, minute int) {
	ms := c.state.GameTimeMs % MsPerDay
	return int(ms / MsPerHour), int(ms % MsPerHour / MsPerMinute)
}

// Period renvoie la partie de la journée en cours.
func (c *Clock) Period() Period { return c.period }

// Light renvoie la luminosité : 0 la nuit, 1 le jour, progressive à l'aube
// et au crépuscule.
func (c *Clock) Light() float64 {
	ms := c.state.GameTimeMs % MsPerDay
	dawn, dusk, trans := c.bounds()
	switch c.period {
	case Day:
		return 1
	case Night:
		return 0
	case Dawn:
		return float64(ms-dawn) / float64(trans)
	default: // Dusk
		return 1 - float64(ms-dusk)/float64(trans)
	}
}

// String formate l'instant, par exemple « jour 3, 14:05 (jour) ».
func (c *Clock) String() string {
	h, m := c.TimeOfDay()
	return fmt.Sprintf("jour %d, %02d:%02d (%s)", c.Day(), h, m, c.period)
}

func (c *Clock) bounds() (dawn, dusk, trans int64) {
	return hourToMs(c.cfg.DawnHour), hourToMs(c.cfg.DuskHour), int64(c.cfg.TransitionMinutes) * MsPerMinute
}

func (c *Clock) periodAt(gameMs int64) Period {
	ms := gameMs % MsPerDay
	dawn, dusk, trans := c.bounds()
	switch {
	case ms >= dawn && ms < dawn+trans:
		return Dawn
	case ms >= dawn+trans && ms < dusk:
		return Day
	case ms >= dusk && ms < dusk+trans:
		return Dusk
	default:
		return Night
	}
}
