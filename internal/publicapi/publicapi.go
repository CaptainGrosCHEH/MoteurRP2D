// Package publicapi publie, en lecture seule, l'état du monde pour un site :
// statut du serveur, personnages en ligne, guildes, classements. Les données
// sont calculées dans la boucle de simulation toutes les N secondes et
// servies depuis cette copie : une requête ne touche jamais au monde.
package publicapi

import (
	"cmp"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/accounts"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/config"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/core"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/economy"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/ecs"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/sim"
)

// Version de l'API (dans le chemin : /api/v1/).
const Version = "v1"

// Status : /api/v1/statut.
type Status struct {
	Nom            string    `json:"nom"`
	Version        string    `json:"version"`
	EnLigne        bool      `json:"en_ligne"`
	DemarreLe      time.Time `json:"demarre_le"`
	MisAJourLe     time.Time `json:"mis_a_jour_le"`
	JoueursEnLigne int       `json:"joueurs_en_ligne"`
	Personnages    int       `json:"personnages"`
	Guildes        int       `json:"guildes"`
	Jour           int64     `json:"jour"`
	Heure          string    `json:"heure"`
	Periode        string    `json:"periode"`
	Saison         string    `json:"saison,omitempty"`
	Meteo          string    `json:"meteo,omitempty"`
	Modules        []string  `json:"modules"`
}

// Player : un personnage en ligne.
type Player struct {
	Nom    string `json:"nom"`
	Guilde string `json:"guilde,omitempty"`
}

// Member : un membre de guilde.
type Member struct {
	Nom     string `json:"nom"`
	Rang    string `json:"rang"`
	EnLigne bool   `json:"en_ligne"`
}

// Guild : une guilde.
type Guild struct {
	Nom      string   `json:"nom"`
	FondeeLe int64    `json:"fondee_jour"`
	Chef     string   `json:"chef"`
	Nombre   int      `json:"nombre"`
	EnLigne  int      `json:"en_ligne"`
	Membres  []Member `json:"membres"`
}

// Entry : une ligne de classement.
type Entry struct {
	Rang   int    `json:"rang"`
	Nom    string `json:"nom"`
	Guilde string `json:"guilde,omitempty"`
	Valeur int    `json:"valeur"`
}

// Ranking : un classement.
type Ranking struct {
	ID      string  `json:"id"`
	Libelle string  `json:"libelle"`
	Unite   string  `json:"unite"`
	Entrees []Entry `json:"entrees"`
}

// rankings : classements des personnages (dans l'ordre d'affichage).
var rankings = []struct {
	id, label, unit string
	value           func(w *ecs.World, id ecs.EntityID, owned map[ecs.EntityID]int) int
}{
	{"niveaux", "Les plus aguerris", "niveau", func(w *ecs.World, id ecs.EntityID, _ map[ecs.EntityID]int) int {
		if n := ecs.Get[core.Niveau](w, id); n != nil {
			return n.Valeur
		}
		return 0
	}},
	{"fortune", "Les plus riches", "pièces", func(w *ecs.World, id ecs.EntityID, _ map[ecs.EntityID]int) int { return economy.Balance(w, id) }},
	{"proprietaires", "Les plus grands propriétaires", "biens", func(_ *ecs.World, id ecs.EntityID, owned map[ecs.EntityID]int) int { return owned[id] }},
	{"chasseurs", "Les meilleurs chasseurs", "monstres", stat(func(x *core.Exploits) int { return x.MonstresTues })},
	{"artisans", "Les artisans", "objets fabriqués", stat(func(x *core.Exploits) int { return x.ObjetsFabriques })},
	{"recolteurs", "Les récolteurs", "ressources", stat(func(x *core.Exploits) int { return x.Recoltes })},
	{"mages", "Les mages", "sorts lancés", stat(func(x *core.Exploits) int { return x.SortsLances })},
}

func stat(f func(*core.Exploits) int) func(*ecs.World, ecs.EntityID, map[ecs.EntityID]int) int {
	return func(w *ecs.World, id ecs.EntityID, _ map[ecs.EntityID]int) int {
		if x := ecs.Get[core.Exploits](w, id); x != nil {
			return f(x)
		}
		return 0
	}
}

// Options : ce que fournit le serveur principal.
type Options struct {
	Config  config.API
	Version string
	Started time.Time
	Modules func() []string // modules actifs (appelé dans la boucle)
}

// Server : l'API publique.
type Server struct {
	opt     Options
	exclude map[string]bool
	next    float64 // secondes avant la prochaine mise à jour

	mu    sync.RWMutex
	pages map[string][]byte // chemin → JSON prêt à servir
}

// New prépare l'API.
func New(opt Options) *Server {
	s := &Server{opt: opt, exclude: map[string]bool{}, pages: map[string][]byte{}}
	for _, c := range opt.Config.ExclureComptes {
		s.exclude[accounts.Key(c)] = true
	}
	return s
}

// System met à jour les données publiées (dans la boucle).
func (s *Server) System() sim.System {
	return sim.SystemFunc{SystemName: "api.publique", Fn: func(ctx *sim.Context) {
		if s.next -= ctx.Step.RealSeconds; s.next > 0 {
			return
		}
		s.next = float64(s.opt.Config.RafraichirS)
		s.Refresh(ctx)
	}}
}

// Refresh recalcule tout (dans la boucle).
func (s *Server) Refresh(ctx *sim.Context) {
	w := ctx.World
	now := time.Now().UTC().Truncate(time.Second)

	// Personnages publics (comptes exclus retirés), en ligne ou non.
	var chars []ecs.EntityID
	online := map[ecs.EntityID]bool{}
	ecs.Each(w, func(id ecs.EntityID, j *core.Joueur) {
		if s.exclude[accounts.Key(j.Compte)] {
			return
		}
		chars = append(chars, id)
		online[id] = ecs.Has[core.Connecte](w, id)
	})
	guildOf := func(id ecs.EntityID) string {
		if m := ecs.Get[core.Membre](w, id); m != nil {
			return core.NameOf(w, m.Guilde)
		}
		return ""
	}

	players := []Player{}
	for _, id := range chars {
		if online[id] {
			players = append(players, Player{Nom: core.NameOf(w, id), Guilde: guildOf(id)})
		}
	}
	slices.SortFunc(players, func(a, b Player) int { return strings.Compare(a.Nom, b.Nom) })

	// Guildes et leurs membres (les membres exclus ne sont pas listés).
	byGuild := map[ecs.EntityID]*Guild{}
	var guilds []*Guild
	ecs.Each(w, func(id ecs.EntityID, g *core.Guilde) {
		x := &Guild{Nom: g.Nom, FondeeLe: g.Jour, Membres: []Member{}}
		byGuild[id] = x
		guilds = append(guilds, x)
	})
	for _, id := range chars {
		m := ecs.Get[core.Membre](w, id)
		if m == nil || byGuild[m.Guilde] == nil {
			continue
		}
		g := byGuild[m.Guilde]
		name := core.NameOf(w, id)
		g.Membres = append(g.Membres, Member{Nom: name, Rang: m.Rang, EnLigne: online[id]})
		g.Nombre++
		if online[id] {
			g.EnLigne++
		}
		if m.Rang == core.RankLeader {
			g.Chef = name
		}
	}
	rank := map[string]int{core.RankLeader: 0, core.RankOfficer: 1, core.RankMember: 2}
	for _, g := range guilds {
		slices.SortFunc(g.Membres, func(a, b Member) int {
			return cmp.Or(cmp.Compare(rank[a.Rang], rank[b.Rang]), strings.Compare(a.Nom, b.Nom))
		})
	}
	slices.SortFunc(guilds, func(a, b *Guild) int { return cmp.Or(cmp.Compare(b.Nombre, a.Nombre), strings.Compare(a.Nom, b.Nom)) })

	// Classements.
	owned := map[ecs.EntityID]int{}
	ecs.Each(w, func(_ ecs.EntityID, t *core.Titre) {
		if t.Proprietaire != 0 {
			owned[t.Proprietaire]++
		}
	})
	n := s.opt.Config.TailleClassements
	ranks := []Ranking{}
	for _, r := range rankings {
		var list []Entry
		for _, id := range chars {
			if v := r.value(w, id, owned); v > 0 {
				list = append(list, Entry{Nom: core.NameOf(w, id), Guilde: guildOf(id), Valeur: v})
			}
		}
		slices.SortFunc(list, func(a, b Entry) int { return cmp.Or(cmp.Compare(b.Valeur, a.Valeur), strings.Compare(a.Nom, b.Nom)) })
		list = list[:min(len(list), n)]
		for i := range list {
			list[i].Rang = i + 1
			if i > 0 && list[i].Valeur == list[i-1].Valeur {
				list[i].Rang = list[i-1].Rang // ex æquo
			}
		}
		if list == nil {
			list = []Entry{}
		}
		ranks = append(ranks, Ranking{ID: r.id, Libelle: r.label, Unite: r.unit, Entrees: list})
	}
	// Guildes par nombre de membres.
	gl := []Entry{}
	for i, g := range guilds[:min(len(guilds), n)] {
		gl = append(gl, Entry{Rang: i + 1, Nom: g.Nom, Valeur: g.Nombre})
	}
	ranks = append(ranks, Ranking{ID: "guildes", Libelle: "Les plus grandes guildes", Unite: "membres", Entrees: gl})

	h, m := ctx.Clock.TimeOfDay()
	sky := core.Ciel{}
	if c := core.Sky(w); c != nil {
		sky = *c
	}
	st := Status{
		Nom: s.opt.Config.NomServeur, Version: s.opt.Version, EnLigne: true,
		DemarreLe: s.opt.Started.UTC().Truncate(time.Second), MisAJourLe: now,
		JoueursEnLigne: len(players), Personnages: len(chars), Guildes: len(guilds),
		Jour: ctx.Clock.Day(), Heure: fmt.Sprintf("%02d:%02d", h, m), Periode: ctx.Clock.Period().String(),
		Saison: sky.Saison, Meteo: sky.Meteo,
		Modules: []string{},
	}
	if s.opt.Modules != nil {
		st.Modules = s.opt.Modules()
	}
	if !s.opt.Config.ListeJoueurs {
		players = nil
	}
	if guilds == nil {
		guilds = []*Guild{}
	}

	pages := map[string]any{
		"statut":      st,
		"guildes":     guilds,
		"classements": ranks,
		"": map[string]any{"version": Version, "rafraichi_toutes_les_s": s.opt.Config.RafraichirS, "chemins": []string{
			"/api/v1/statut", "/api/v1/joueurs", "/api/v1/guildes", "/api/v1/guildes/{nom}", "/api/v1/classements", "/api/v1/classements/{id}"}},
	}
	if players != nil {
		pages["joueurs"] = players
	}
	for _, g := range guilds {
		pages["guildes/"+strings.ToLower(g.Nom)] = g
	}
	for _, r := range ranks {
		pages["classements/"+r.ID] = r
	}
	out := make(map[string][]byte, len(pages))
	for k, v := range pages {
		b, err := json.Marshal(v)
		if err == nil {
			out[k] = b
		}
	}
	s.mu.Lock()
	s.pages = out
	s.mu.Unlock()
}

// Handler sert l'API sous /api/v1/.
func (s *Server) Handler() http.Handler {
	maxAge := fmt.Sprintf("public, max-age=%d", s.opt.Config.RafraichirS)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		if o := s.opt.Config.Origines; o != "" {
			h.Set("Access-Control-Allow-Origin", o)
			h.Set("Vary", "Origin")
		}
		h.Set("Content-Type", "application/json; charset=utf-8")
		h.Set("X-Content-Type-Options", "nosniff")
		if r.Method == http.MethodOptions {
			h.Set("Access-Control-Allow-Methods", "GET, OPTIONS")
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			h.Set("Allow", "GET, HEAD, OPTIONS")
			writeError(w, http.StatusMethodNotAllowed, "lecture seule")
			return
		}
		key := strings.ToLower(strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/"+Version), "/"))
		s.mu.RLock()
		b, ok := s.pages[key]
		ready := len(s.pages) > 0
		s.mu.RUnlock()
		switch {
		case !ready:
			h.Set("Retry-After", "2")
			writeError(w, http.StatusServiceUnavailable, "données pas encore prêtes")
		case !ok:
			writeError(w, http.StatusNotFound, "introuvable")
		default:
			h.Set("Cache-Control", maxAge)
			w.Write(b)
		}
	})
}

func writeError(w http.ResponseWriter, code int, msg string) {
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]string{"erreur": msg})
}
