package economy_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/clock"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/core"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/economy"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/ecs"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/persistence/sqlitestore"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/sim"
)

func setup(t *testing.T) (*sim.Context, ecs.EntityID, ecs.EntityID) {
	t.Helper()
	w := ecs.NewWorld()
	core.Register(w)
	c, _ := clock.New(clock.Config{TicksPerSecond: 10, TimeScale: 12, DawnHour: 6, DuskHour: 20, TransitionMinutes: 60}, clock.State{})
	a, b := w.NewEntity(), w.NewEntity()
	ecs.Add(w, a, core.Nom{Valeur: "Arthur"})
	ecs.Add(w, b, core.Nom{Valeur: "Merlin"})
	return &sim.Context{World: w, Clock: c}, a, b
}

func TestLedger(t *testing.T) {
	ctx, a, b := setup(t)
	l := economy.NewLedger(1)
	if err := l.Mint(ctx, a, 100, "départ"); err != nil {
		t.Fatal(err)
	}
	if err := l.Transfer(ctx, a, b, 30, "pain"); err != nil {
		t.Fatal(err)
	}
	if err := l.Transfer(ctx, a, b, 71, "trop cher"); err != economy.ErrFunds {
		t.Fatalf("découvert accepté : %v", err)
	}
	if err := l.Burn(ctx, b, 10, "taxe"); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []int{0, -5} {
		if l.Mint(ctx, a, bad, "x") == nil {
			t.Fatalf("montant %d accepté", bad)
		}
	}
	if l.Transfer(ctx, a, a, 1, "soi") == nil {
		t.Fatal("transfert vers soi accepté")
	}
	w := ctx.World
	if economy.Balance(w, a) != 70 || economy.Balance(w, b) != 20 || economy.MoneySupply(w) != 90 {
		t.Fatalf("soldes %d %d", economy.Balance(w, a), economy.Balance(w, b))
	}
	pending, next := l.Pending()
	if len(pending) != 3 || next != 4 || pending[0].De != economy.Creation || pending[2].Vers != economy.Sink ||
		pending[1].DeNom != "Arthur" || pending[1].VersNom != "Merlin" {
		t.Fatalf("journal : %+v", pending)
	}
	// Création − puits = masse monétaire.
	l.Ack(2)
	if p, _ := l.Pending(); len(p) != 1 || p[0].ID != 3 {
		t.Fatalf("après Ack : %+v", p)
	}
}

// Le journal est écrit avec le monde, peut être rejoué sans doublon, et le
// numérotage reprend après un redémarrage.
func TestJournalPersistence(t *testing.T) {
	ctx, a, _ := setup(t)
	l := economy.NewLedger(1)
	l.Mint(ctx, a, 50, "départ")
	l.Burn(ctx, a, 20, "loyer")

	path := filepath.Join(t.TempDir(), "monde.db")
	store, err := sqlitestore.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	snap, _ := ctx.World.Snapshot()
	journal, next := l.Pending()
	st := &statePkg{World: snap, Journal: journal, NextTransaction: next}
	for range 2 { // deux sauvegardes du même journal : pas de doublon
		if err := store.Save(context.Background(), st.toState()); err != nil {
			t.Fatal(err)
		}
	}
	list, err := store.RecentTransactions(context.Background(), 10)
	if err != nil || len(list) != 2 || list[0].ID != 2 || list[0].Motif != "loyer" || list[1].Montant != 50 {
		t.Fatalf("journal relu : %+v %v", list, err)
	}
	store.Close()

	store, _ = sqlitestore.Open(path)
	defer store.Close()
	saved, err := store.Load(context.Background())
	if err != nil || saved.NextTransaction != 3 {
		t.Fatalf("prochain numéro : %+v %v", saved, err)
	}
	l2 := economy.NewLedger(saved.NextTransaction)
	l2.Mint(ctx, a, 1, "suite")
	if p, _ := l2.Pending(); p[0].ID != 3 {
		t.Fatalf("numérotation : %d", p[0].ID)
	}
}
