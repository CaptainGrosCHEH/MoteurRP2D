// Package economy gère la monnaie : le solde de chaque entité (bourse) et
// toutes les transactions, qui passent obligatoirement par le grand livre.
//
// Garanties :
//   - un solde ne change que par une transaction du grand livre ;
//   - une transaction est atomique (débit et crédit ensemble, ou rien) et
//     refusée si le payeur n'a pas assez ;
//   - chaque transaction a un numéro unique et est écrite dans le journal
//     de la base dans la même transaction SQLite que le monde : après un
//     arrêt brutal, monde et journal reviennent ensemble à la dernière
//     sauvegarde (aucune pièce créée ni perdue, aucune ligne en double).
//
// La monnaie entre dans le monde par « creation » (argent de départ,
// récompenses) et en sort par le « puits » (achats et loyers payés à la
// commune, marchands) : les puits empêchent l'inflation.
package economy

import (
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/core"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/ecs"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/persistence"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/sim"
)

// Contreparties spéciales.
const (
	Creation = "creation" // la monnaie apparaît (source)
	Sink     = "puits"    // la monnaie disparaît (puits)
)

// Erreurs.
var (
	ErrFunds  = errors.New("pas assez d'argent")
	ErrAmount = errors.New("montant invalide")
)

// Ledger : le grand livre. Utilisé depuis la boucle ; Pending et Ack sont
// aussi appelés par la sauvegarde (d'où le verrou).
type Ledger struct {
	mu      sync.Mutex
	next    uint64
	pending []persistence.Transaction
}

// NewLedger crée le grand livre ; next est le prochain numéro (1 pour un
// monde neuf, celui de la sauvegarde sinon).
func NewLedger(next uint64) *Ledger { return &Ledger{next: max(next, 1)} }

// Pending renvoie (copie) les transactions pas encore sauvegardées et le
// prochain numéro, pour la sauvegarde (persistence.State).
func (l *Ledger) Pending() ([]persistence.Transaction, uint64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]persistence.Transaction(nil), l.pending...), l.next
}

// Ack : les transactions jusqu'au numéro upTo sont sauvegardées.
func (l *Ledger) Ack(upTo uint64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	i := 0
	for i < len(l.pending) && l.pending[i].ID <= upTo {
		i++
	}
	l.pending = l.pending[i:]
}

// Balance renvoie le solde d'une entité.
func Balance(w *ecs.World, id ecs.EntityID) int {
	if b := ecs.Get[core.Bourse](w, id); b != nil {
		return b.Solde
	}
	return 0
}

func purse(w *ecs.World, id ecs.EntityID) *core.Bourse {
	if b := ecs.Get[core.Bourse](w, id); b != nil {
		return b
	}
	ecs.Add(w, id, core.Bourse{})
	return ecs.Get[core.Bourse](w, id)
}

func party(w *ecs.World, id ecs.EntityID) (string, string) {
	return fmt.Sprintf("entite:%d", id), core.NameOf(w, id)
}

// Mint crée de la monnaie pour une entité (source).
func (l *Ledger) Mint(ctx *sim.Context, to ecs.EntityID, amount int, motif string) error {
	return l.move(ctx, 0, to, amount, motif)
}

// Burn retire de la monnaie à une entité au profit du puits.
func (l *Ledger) Burn(ctx *sim.Context, from ecs.EntityID, amount int, motif string) error {
	return l.move(ctx, from, 0, amount, motif)
}

// Transfer : de from vers to. 0 désigne la création (comme payeur) ou le
// puits (comme bénéficiaire).
func (l *Ledger) Transfer(ctx *sim.Context, from, to ecs.EntityID, amount int, motif string) error {
	if from == to && from != 0 {
		return errors.New("transfert vers soi-même")
	}
	return l.move(ctx, from, to, amount, motif)
}

func (l *Ledger) move(ctx *sim.Context, from, to ecs.EntityID, amount int, motif string) error {
	if amount <= 0 {
		return ErrAmount
	}
	if from == 0 && to == 0 {
		return errors.New("transaction sans entité")
	}
	w := ctx.World
	tx := persistence.Transaction{Tick: ctx.Step.Tick, TempsJeu: ctx.Clock.GameTimeMs(), Le: time.Now(),
		Montant: amount, Motif: motif, De: Creation, DeNom: "création", Vers: Sink, VersNom: "puits"}
	if from != 0 {
		if !w.Alive(from) {
			return errors.New("payeur inexistant")
		}
		if Balance(w, from) < amount {
			return ErrFunds
		}
		tx.De, tx.DeNom = party(w, from)
	}
	if to != 0 {
		if !w.Alive(to) {
			return errors.New("bénéficiaire inexistant")
		}
		tx.Vers, tx.VersNom = party(w, to)
	}
	// Tout est vérifié : on applique les deux mouvements, puis on note.
	if from != 0 {
		purse(w, from).Solde -= amount
	}
	if to != 0 {
		purse(w, to).Solde += amount
	}
	l.mu.Lock()
	tx.ID = l.next
	l.next++
	l.pending = append(l.pending, tx)
	l.mu.Unlock()
	return nil
}

// MoneySupply renvoie la masse monétaire (somme des soldes) : utile pour
// vérifier qu'aucune pièce n'apparaît hors du grand livre.
func MoneySupply(w *ecs.World) int {
	n := 0
	ecs.Each(w, func(_ ecs.EntityID, b *core.Bourse) { n += b.Solde })
	return n
}
