package publicapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/clock"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/config"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/core"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/economy"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/ecs"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/sim"
)

func TestPublicAPI(t *testing.T) {
	w := ecs.NewWorld()
	core.Register(w)
	c, _ := clock.New(clock.Config{TicksPerSecond: 10, TimeScale: 60, DawnHour: 6, DuskHour: 20, TransitionMinutes: 60},
		clock.State{GameTimeMs: 2*clock.MsPerDay + 14*clock.MsPerHour + 5*clock.MsPerMinute})
	ctx := &sim.Context{World: w, Clock: c}
	ledger := economy.NewLedger(1)

	guild := w.NewEntity()
	ecs.Add(w, guild, core.Nom{Valeur: "Table Ronde"})
	ecs.Add(w, guild, core.Guilde{Nom: "Table Ronde", Jour: 2})
	person := func(name, account string, money int, online bool, rank string) ecs.EntityID {
		id := w.NewEntity()
		ecs.Add(w, id, core.Nom{Valeur: name})
		ecs.Add(w, id, core.Joueur{Compte: account})
		if online {
			ecs.Add(w, id, core.Connecte{})
		}
		if rank != "" {
			ecs.Add(w, id, core.Membre{Guilde: guild, Rang: rank})
		}
		if money > 0 {
			ledger.Mint(ctx, id, money, "test")
		}
		return id
	}
	arthur := person("Arthur", "arthur", 500, true, core.RankLeader)
	person("Gauvain", "gauvain", 300, false, core.RankMember)
	person("Lancelot", "lancelot", 300, true, core.RankOfficer)
	person("Merlin", "Merlin", 9999, true, "") // équipe : exclu
	ecs.Add(w, arthur, core.Exploits{MonstresTues: 7})
	prop := w.NewEntity()
	ecs.Add(w, prop, core.Titre{Proprietaire: arthur})

	cfg := config.Default().API
	cfg.ExclureComptes = []string{"merlin"}
	cfg.TailleClassements = 2
	s := New(Options{Config: cfg, Version: "test", Started: time.Now(), Modules: func() []string { return []string{"base"} }})
	srv := httptest.NewServer(http.StripPrefix("", s.Handler()))
	defer srv.Close()
	get := func(path string, v any) int {
		t.Helper()
		resp, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.Header.Get("Access-Control-Allow-Origin") != "*" {
			t.Errorf("CORS absent sur %s", path)
		}
		json.NewDecoder(resp.Body).Decode(v)
		return resp.StatusCode
	}
	var e map[string]string
	if code := get("/api/v1/statut", &e); code != 503 {
		t.Fatalf("avant la première mise à jour : %d", code)
	}

	// Mise à jour par le système (immédiate au premier tick).
	s.System().Update(&sim.Context{World: w, Clock: c, Step: clock.Step{RealSeconds: 0.1}})

	var st Status
	if get("/api/v1/statut", &st); st.JoueursEnLigne != 2 || st.Personnages != 3 || st.Guildes != 1 || st.Jour != 3 || st.Heure != "14:05" || st.Nom != "MoteurRP2D" {
		t.Fatalf("%+v", st)
	}
	var players []Player
	if get("/api/v1/joueurs", &players); len(players) != 2 || players[0].Nom != "Arthur" || players[0].Guilde != "Table Ronde" {
		t.Fatalf("%+v", players)
	}
	var g Guild
	if code := get("/api/v1/guildes/table%20ronde", &g); code != 200 || g.Chef != "Arthur" || g.Nombre != 3 || g.EnLigne != 2 ||
		g.Membres[0].Nom != "Arthur" || g.Membres[1].Nom != "Lancelot" {
		t.Fatalf("%d %+v", code, g)
	}
	var r Ranking
	get("/api/v1/classements/fortune", &r)
	if len(r.Entrees) != 2 || r.Entrees[0].Nom != "Arthur" || r.Entrees[0].Valeur != 500 || r.Entrees[1].Rang != 2 {
		t.Fatalf("Merlin exclu, deux entrées : %+v", r)
	}
	var all []Ranking
	get("/api/v1/classements", &all)
	for _, x := range all {
		switch x.ID {
		case "chasseurs":
			if len(x.Entrees) != 1 || x.Entrees[0].Valeur != 7 {
				t.Errorf("%+v", x)
			}
		case "proprietaires":
			if len(x.Entrees) != 1 || x.Entrees[0].Nom != "Arthur" {
				t.Errorf("%+v", x)
			}
		}
	}
	if code := get("/api/v1/guildes/inconnue", &e); code != 404 {
		t.Fatalf("%d", code)
	}
	// Ex æquo : Gauvain et Lancelot ont 300 pièces.
	cfg.TailleClassements = 5
	s2 := New(Options{Config: cfg})
	s2.Refresh(ctx)
	var r2 Ranking
	json.Unmarshal(s2.pages["classements/fortune"], &r2)
	if r2.Entrees[1].Rang != 2 || r2.Entrees[2].Rang != 2 {
		t.Fatalf("ex æquo : %+v", r2)
	}
	// Lecture seule ; liste des joueurs masquable.
	resp, _ := http.Post(srv.URL+"/api/v1/statut", "application/json", nil)
	if resp.StatusCode != 405 {
		t.Fatalf("POST : %d", resp.StatusCode)
	}
	cfg.ListeJoueurs = false
	s3 := New(Options{Config: cfg})
	s3.Refresh(ctx)
	if _, ok := s3.pages["joueurs"]; ok {
		t.Fatal("liste des joueurs publiée malgré liste_joueurs = false")
	}
}
