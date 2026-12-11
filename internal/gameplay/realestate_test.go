package gameplay

import (
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/clock"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/core"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/economy"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/ecs"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/events"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/sim"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/tilemap"
)

type estate struct {
	t      *testing.T
	e      *Engine
	w      *ecs.World
	loop   *sim.Loop
	ctx    *sim.Context
	ledger *economy.Ledger
	pid    ecs.EntityID // Parcelle du nord
}

func newEstate(t *testing.T) *estate {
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
	e.InitServices(w)
	c, _ := clock.New(clock.Config{TicksPerSecond: 10, TimeScale: 600, DawnHour: 6, DuskHour: 20, TransitionMinutes: 60},
		clock.State{GameTimeMs: 12 * clock.MsPerHour})
	loop := sim.New(c, w, nil, sim.Options{Log: log, Journal: ledger})
	loop.AddSystem(e.RentSystem())
	s := &estate{t: t, e: e, w: w, loop: loop, ctx: &sim.Context{World: w, Clock: c}, ledger: ledger}
	ecs.Each(w, func(id ecs.EntityID, p *core.Propriete) {
		if p.Nom == "Parcelle du nord" {
			s.pid = id
		}
	})
	return s
}

func (s *estate) person(name string, money int) ecs.EntityID {
	id := s.w.NewEntity()
	ecs.Add(s.w, id, core.Nom{Valeur: name})
	ecs.Add(s.w, id, core.Inventaire{Cases: make([]core.Pile, 8)})
	if money > 0 {
		s.ledger.Mint(s.ctx, id, money, "départ")
	}
	s.e.players[id] = &player{out: &fakePlayer{}}
	return id
}

func (s *estate) run(id ecs.EntityID, command string, vars map[string]int, args map[string]any) string {
	s.t.Helper()
	for k, v := range vars {
		core.MemoryOf(s.w, id).SetVar(k, v)
	}
	if args == nil {
		args = map[string]any{}
	}
	args["propriete"] = float64(s.pid)
	text, err := s.e.coreCommand(s.ctx, id, command, args)
	if err != nil {
		s.t.Fatal(err)
	}
	return text
}

func (s *estate) days(n int) {
	for range n * 24 * 60 {
		s.loop.Step()
	}
}

func bal(w *ecs.World, id ecs.EntityID) int { return economy.Balance(w, id) }

func TestFixedTermLeaseWithDeposit(t *testing.T) {
	s := newEstate(t)
	owner, tenant := s.person("Bailleur", 0), s.person("Locataire", 100)
	ecs.Get[core.Titre](s.w, s.pid).Proprietaire = owner
	notary := escrow(s.w)

	s.run(owner, "core.offre_location", map[string]int{"_loyer_offre": 10, "_duree_bail": 2, "_caution_bail": 30}, nil)
	if msg := s.run(tenant, "core.louer", nil, nil); !strings.Contains(msg, "Caution de 30") {
		t.Fatal(msg)
	}
	title := ecs.Get[core.Titre](s.w, s.pid)
	if bal(s.w, tenant) != 60 || bal(s.w, owner) != 10 || bal(s.w, notary) != 30 || title.FinBail != 2 {
		t.Fatalf("signature : %d %d %d, fin %d", bal(s.w, tenant), bal(s.w, owner), bal(s.w, notary), title.FinBail)
	}
	// Le bailleur ne peut pas résilier avant le terme.
	lease := leaseInForce(s.w, s.pid)
	if msg := s.run(owner, "core.resilier", nil, map[string]any{"document": float64(lease)}); !strings.Contains(msg, "avant son terme") {
		t.Fatal(msg)
	}
	s.days(1) // jour 2 : loyer payé
	if bal(s.w, tenant) != 50 || title.Locataire != tenant {
		t.Fatalf("jour 2 : %d", bal(s.w, tenant))
	}
	s.days(1) // jour 3 : terme dépassé, caution rendue
	if title.Locataire != 0 || bal(s.w, tenant) != 80 || bal(s.w, notary) != 0 || bal(s.w, owner) != 20 {
		t.Fatalf("terme : locataire %v, soldes %d %d %d", title.Locataire, bal(s.w, tenant), bal(s.w, notary), bal(s.w, owner))
	}
	if d := ecs.Get[core.Document](s.w, lease); d.Statut != core.DocCancelled || d.Motif != reasonTerm || d.FinPrevue != 2 || d.Caution != 30 {
		t.Fatalf("bail : %+v", d)
	}
}

func TestUnpaidRentKeepsDeposit(t *testing.T) {
	s := newEstate(t)
	owner, tenant := s.person("Bailleur", 0), s.person("Locataire", 40)
	ecs.Get[core.Titre](s.w, s.pid).Proprietaire = owner
	s.run(owner, "core.offre_location", map[string]int{"_loyer_offre": 10, "_caution_bail": 30}, nil)
	s.run(tenant, "core.louer", nil, nil) // 10 + 30 : il ne reste rien
	s.days(1)
	if ecs.Get[core.Titre](s.w, s.pid).Locataire != 0 || bal(s.w, owner) != 40 || bal(s.w, tenant) != 0 {
		t.Fatalf("impayé : propriétaire %d, locataire %d", bal(s.w, owner), bal(s.w, tenant))
	}
}

func TestSaleBetweenPlayers(t *testing.T) {
	s := newEstate(t)
	seller, buyer, other, tenant := s.person("Vendeur", 0), s.person("Acheteur", 150), s.person("Autre", 500), s.person("Locataire", 100)
	title := ecs.Get[core.Titre](s.w, s.pid)
	title.Proprietaire = seller
	// Un locataire en place, et un objet posé par le vendeur.
	s.run(seller, "core.offre_location", map[string]int{"_loyer_offre": 5}, nil)
	s.run(tenant, "core.louer", nil, nil)
	obj := s.w.NewEntity()
	ecs.Add(s.w, obj, core.ObjetPose{Objet: "base.chaise", PosePar: seller, Propriete: s.pid})

	// Vente réservée à l'acheteur.
	s.run(seller, "core.offre_vente", map[string]int{"_prix_vente": 120}, map[string]any{"acheteur": float64(buyer)})
	if msg := s.run(other, "core.acheter_particulier", nil, nil); !strings.Contains(msg, "réservée") {
		t.Fatal(msg)
	}
	msg := s.run(buyer, "core.acheter_particulier", nil, nil)
	if !strings.Contains(msg, "propriétaire") || title.Proprietaire != buyer || title.OffreVente != 0 {
		t.Fatalf("%s / %+v", msg, title)
	}
	if bal(s.w, buyer) != 30 || bal(s.w, seller) != 125 {
		t.Fatalf("soldes : acheteur %d, vendeur %d", bal(s.w, buyer), bal(s.w, seller))
	}
	if s.w.Alive(obj) || countPile(ecs.Get[core.Inventaire](s.w, seller), "base.chaise", 0) != 1 {
		t.Fatal("l'objet du vendeur devait lui revenir")
	}
	// Le bail continue avec le nouveau bailleur.
	lease := ecs.Get[core.Document](s.w, leaseInForce(s.w, s.pid))
	if title.Locataire != tenant || lease.Proprietaire != buyer {
		t.Fatalf("bail : %+v", lease)
	}
	s.days(1)
	if bal(s.w, buyer) != 35 {
		t.Fatalf("le loyer devait aller au nouveau propriétaire : %d", bal(s.w, buyer))
	}
	var deed *core.Document
	ecs.Each(s.w, func(_ ecs.EntityID, d *core.Document) {
		if d.Type == core.DocDeed && d.Statut == core.DocInForce && d.Propriete == s.pid {
			deed = d
		}
	})
	if deed == nil || deed.VendeurNom != "Vendeur" || deed.Prix != 120 {
		t.Fatalf("acte : %+v", deed)
	}
}
