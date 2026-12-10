package gameplay

import (
	"io"
	"log/slog"
	"testing"

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/clock"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/core"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/economy"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/ecs"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/events"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/sim"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/tilemap"
)

type fakePlayer struct{ sent []any }

func (f *fakePlayer) Send(v any) { f.sent = append(f.sent, v) }

func TestRentIsCollectedDaily(t *testing.T) {
	atlas, _, err := tilemap.LoadDir("../../monde/cartes")
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	e := New(atlas, events.NewLibrary(), log)
	ledger := economy.NewLedger(1)
	e.SetEconomy(ledger, 0)
	w := ecs.NewWorld()
	core.Register(w)
	e.InitProperties(w, 1)

	// Une minute avant minuit, 1 tick = 1 minute de jeu.
	c, _ := clock.New(clock.Config{TicksPerSecond: 10, TimeScale: 600, DawnHour: 6, DuskHour: 20, TransitionMinutes: 60},
		clock.State{GameTimeMs: 24*clock.MsPerHour - clock.MsPerMinute})
	loop := sim.New(c, w, nil, sim.Options{Log: log, Journal: ledger})
	loop.AddSystem(e.RentSystem())

	owner, tenant := w.NewEntity(), w.NewEntity()
	ecs.Add(w, owner, core.Nom{Valeur: "Propriétaire"})
	ecs.Add(w, tenant, core.Nom{Valeur: "Locataire"})
	ecs.Add(w, tenant, core.Inventaire{Cases: make([]core.Pile, 4)})
	ctx := &sim.Context{World: w, Clock: c}
	ledger.Mint(ctx, tenant, 15, "départ")
	var parcelle ecs.EntityID
	ecs.Each(w, func(id ecs.EntityID, p *core.Propriete) {
		if p.Nom == "Parcelle du nord" {
			parcelle = id
		}
	})
	t1 := ecs.Get[core.Titre](w, parcelle)
	t1.Proprietaire, t1.Locataire, t1.Loyer, t1.PayeJusquau = owner, tenant, 10, c.Day()
	// Un objet posé par le locataire.
	obj := w.NewEntity()
	ecs.Add(w, obj, core.ObjetPose{Objet: "base.cabane", PosePar: tenant, Propriete: parcelle})
	p := &fakePlayer{}
	e.players[tenant] = &player{out: p}

	loop.Step() // minuit : jour 2, loyer payé au propriétaire
	if economy.Balance(w, tenant) != 5 || economy.Balance(w, owner) != 10 || t1.PayeJusquau != 2 {
		t.Fatalf("jour 2 : locataire %d, propriétaire %d, payé jusqu'au %d", economy.Balance(w, tenant), economy.Balance(w, owner), t1.PayeJusquau)
	}
	for range 24 * 60 { // une journée plus tard : plus assez d'argent
		loop.Step()
	}
	if t1.Locataire != 0 || economy.Balance(w, tenant) != 5 {
		t.Fatalf("la location devait prendre fin : %+v, solde %d", t1, economy.Balance(w, tenant))
	}
	// La cabane (objet inconnu sans module : 1 par case) est revenue dans le sac.
	if w.Alive(obj) || ecs.Get[core.Inventaire](w, tenant).Cases[0].Objet != "base.cabane" {
		t.Fatal("les objets du locataire devaient revenir dans son sac")
	}
	if len(p.sent) != 2 {
		t.Fatalf("notifications : %v", p.sent)
	}
	if pending, _ := ledger.Pending(); len(pending) != 2 {
		t.Fatalf("journal : %+v", pending)
	}
}
