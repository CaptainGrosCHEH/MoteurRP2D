package gameplay

import (
	"math/rand/v2"
	"slices"

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/bus"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/clock"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/core"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/ecs"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/sim"
)

// Saisons et météo.

// Saisons, dans l'ordre.
var Seasons = []string{"printemps", "ete", "automne", "hiver"}

// SeasonNames : noms affichés.
var SeasonNames = map[string]string{"printemps": "printemps", "ete": "été", "automne": "automne", "hiver": "hiver"}

// Temps possibles.
var WeatherKinds = []string{"clair", "nuageux", "pluie", "orage", "neige", "brouillard"}

// weatherOdds : chances (poids) de chaque temps selon la saison.
var weatherOdds = map[string]map[string]int{
	"printemps": {"clair": 45, "nuageux": 25, "pluie": 25, "orage": 5},
	"ete":       {"clair": 60, "nuageux": 20, "pluie": 10, "orage": 10},
	"automne":   {"clair": 25, "nuageux": 30, "pluie": 30, "brouillard": 15},
	"hiver":     {"clair": 30, "nuageux": 25, "neige": 35, "brouillard": 10},
}

// cropGrowth : vitesse de pousse des cultures selon la saison.
var cropGrowth = map[string]float64{"printemps": 1.2, "ete": 1, "automne": 0.8, "hiver": 0.25}

// weatherSpeed : vitesse de marche dehors selon le temps.
var weatherSpeed = map[string]float64{"orage": 0.9, "neige": 0.85}

// Événements publiés sur le bus.
const (
	EventSeason  = "saison" // {saison}
	EventWeather = "meteo"  // {meteo, saison}
)

// WeatherRules : réglages (configuration).
type WeatherRules struct {
	DaysPerSeason      int
	MinHours, MaxHours int
	Active             bool
}

// SetWeather règle les saisons et la météo.
func (e *Engine) SetWeather(r WeatherRules) { e.weather = r }

// SeasonOf : saison d'un jour de jeu (1 = premier jour).
func (e *Engine) SeasonOf(day int64) string {
	d := int64(max(e.weather.DaysPerSeason, 1))
	return Seasons[((day-1)/d)%int64(len(Seasons))]
}

// SkyNow : saison et temps (clair sans météo).
func SkyNow(w *ecs.World) (season, weather string) {
	if c := core.Sky(w); c != nil {
		return c.Saison, c.Meteo
	}
	return "", ""
}

// pickWeather tire le temps de la saison.
func pickWeather(season string, r *rand.Rand) string {
	odds := weatherOdds[season]
	total := 0
	for _, k := range WeatherKinds {
		total += odds[k]
	}
	n := r.IntN(max(total, 1))
	for _, k := range WeatherKinds {
		if n < odds[k] {
			return k
		}
		n -= odds[k]
	}
	return "clair"
}

// SkySystem fait tourner les saisons et change le temps.
func (e *Engine) SkySystem() sim.System {
	r := rand.New(rand.NewPCG(rand.Uint64(), rand.Uint64()))
	return sim.SystemFunc{SystemName: "jeu.ciel", Fn: func(ctx *sim.Context) {
		w := ctx.World
		sky := core.SkyOf(w)
		now := ctx.Clock.GameTimeMs()
		season := e.SeasonOf(ctx.Clock.Day())
		if sky.Saison != season {
			first := sky.Saison == ""
			sky.Saison = season
			if !first {
				sky.Jusqua = 0 // le temps change avec la saison
				e.publish(ctx, EventSeason, bus.Data{"saison": season})
				for id := range e.players {
					e.notify(id, "Le temps passe : voici venir "+seasonArticle(season)+".")
				}
			}
		}
		if !e.weather.Active {
			sky.Meteo, sky.Jusqua = "clair", now+clock.MsPerDay
			return
		}
		if now < sky.Jusqua && slices.Contains(WeatherKinds, sky.Meteo) {
			return
		}
		lo, hi := max(e.weather.MinHours, 1), max(e.weather.MaxHours, e.weather.MinHours, 1)
		sky.Meteo = pickWeather(season, r)
		sky.Jusqua = now + int64(lo+r.IntN(hi-lo+1))*clock.MsPerHour
		e.publish(ctx, EventWeather, bus.Data{"meteo": sky.Meteo, "saison": season})
	}}
}

func seasonArticle(s string) string {
	switch s {
	case "printemps":
		return "le printemps"
	case "ete":
		return "l'été"
	case "automne":
		return "l'automne"
	}
	return "l'hiver"
}

// outdoors : le personnage est dehors (carte sans « interieur »).
func (e *Engine) outdoors(w *ecs.World, id ecs.EntityID) bool {
	pos := ecs.Get[core.Position](w, id)
	if pos == nil {
		return false
	}
	m, ok := e.atlas.Get(pos.Carte)
	return ok && !m.Interieur
}

func seasonList(list []string) string {
	var names []string
	for _, s := range list {
		names = append(names, SeasonNames[s])
	}
	return joinFr(names)
}
