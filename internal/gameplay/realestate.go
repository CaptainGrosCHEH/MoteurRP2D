package gameplay

import (
	"fmt"

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/bus"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/core"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/economy"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/ecs"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/sim"
)

// Raisons de fin de bail qui décident du sort de la caution.
const (
	reasonUnpaid = "loyer impayé"   // la caution revient au bailleur
	reasonTerm   = "arrivé à terme" // la caution revient au locataire
)

// EventPropertySold : vente d'un bien entre joueurs {vendeur, acheteur,
// propriete, prix}.
const EventPropertySold = "bien_vendu"

// escrow : le notaire, qui garde les cautions (0 s'il n'y en a pas).
func escrow(w *ecs.World) ecs.EntityID {
	var found ecs.EntityID
	ecs.Each(w, func(id ecs.EntityID, s *core.PNJService) {
		if found == 0 && s.Role == RoleNotary {
			found = id
		}
	})
	return found
}

// takeDeposit : le locataire dépose la caution chez le notaire.
func (e *Engine) takeDeposit(ctx *sim.Context, tenant ecs.EntityID, amount int, prop string) error {
	if amount <= 0 {
		return nil
	}
	return e.ledger.Transfer(ctx, tenant, escrow(ctx.World), amount, fmt.Sprintf("caution du bail de « %s »", prop))
}

// settleDeposit : fin de bail, la caution revient au locataire (ou au
// bailleur si le loyer n'a pas été payé).
func (e *Engine) settleDeposit(ctx *sim.Context, pid ecs.EntityID, t *core.Titre, tenant ecs.EntityID, reason string) {
	amount := t.CautionVersee
	t.CautionVersee = 0
	if amount <= 0 || e.ledger == nil {
		return
	}
	w := ctx.World
	p := ecs.Get[core.Propriete](w, pid)
	to, who := tenant, "vous est rendue"
	if reason == reasonUnpaid && t.Proprietaire != 0 {
		to, who = t.Proprietaire, "revient au bailleur"
	}
	if !w.Alive(to) {
		to = 0
	}
	if err := e.ledger.Transfer(ctx, escrow(w), to, amount, fmt.Sprintf("caution du bail de « %s »", p.Nom)); err != nil {
		e.log.Error("caution non restituée", "propriete", p.Nom, "erreur", err)
		return
	}
	e.notify(tenant, fmt.Sprintf("La caution de « %s » (%d pièces) %s.", p.Nom, amount, who))
	if to != tenant {
		e.notify(to, fmt.Sprintf("Loyer impayé : la caution de « %s » (%d pièces) vous revient.", p.Nom, amount))
	}
}

// sellToPlayer : l'acheteur paie le vendeur, le bien change de mains, un
// nouvel acte est établi. Un bail en cours continue avec le nouveau
// bailleur ; les objets du vendeur lui reviennent.
func (e *Engine) sellToPlayer(ctx *sim.Context, buyer, pid ecs.EntityID) string {
	w := ctx.World
	p, t := ecs.Get[core.Propriete](w, pid), ecs.Get[core.Titre](w, pid)
	seller, price := t.Proprietaire, t.OffreVente
	switch {
	case seller == 0 || price <= 0:
		return "Ce bien n'est plus à vendre."
	case seller == buyer:
		return "Vous ne pouvez pas acheter votre propre bien."
	case t.AcheteurReserve != 0 && t.AcheteurReserve != buyer:
		return "Cette vente est réservée à un autre acheteur."
	case t.Locataire == buyer:
		return "Rendez d'abord votre location avant d'acheter ce bien."
	}
	if err := e.ledger.Transfer(ctx, buyer, seller, price, fmt.Sprintf("achat de « %s » à %s", p.Nom, core.NameOf(w, seller))); err != nil {
		return fmt.Sprintf("Vous n'avez pas assez d'argent : il faut %d pièces, vous en avez %d.", price, economy.Balance(w, buyer))
	}
	back, left := e.evict(ctx, pid, seller)
	sellerName := core.NameOf(w, seller)
	t.Proprietaire, t.OffreVente, t.AcheteurReserve = buyer, 0, 0
	if t.Locataire == 0 {
		t.OffreLocation = false
	}
	deed := e.issue(ctx, core.Document{Type: core.DocDeed, Propriete: pid, ProprieteNom: p.Nom,
		Proprietaire: buyer, ProprietaireNom: core.NameOf(w, buyer), Prix: price, VendeurNom: sellerName,
		Emetteur: notaryName(w)}, buyer)
	// Bail en cours : il est repris par le nouveau propriétaire.
	if old := leaseInForce(w, pid); old != 0 {
		d := ecs.Get[core.Document](w, old)
		d.Statut, d.FinJour, d.Motif = core.DocReplaced, ctx.Clock.Day(), "bien vendu, bail repris par "+core.NameOf(w, buyer)
		nd := *d
		nd.Proprietaire, nd.ProprietaireNom, nd.Jour, nd.FinJour, nd.Motif = buyer, core.NameOf(w, buyer), 0, 0, ""
		e.issue(ctx, nd, t.Locataire, buyer)
		e.notify(t.Locataire, fmt.Sprintf("« %s » a été vendu : votre bail continue avec %s.", p.Nom, core.NameOf(w, buyer)))
	}
	msg := fmt.Sprintf("%s vous a acheté « %s » pour %d pièces.", core.NameOf(w, buyer), p.Nom, price)
	if back+left > 0 {
		msg += fmt.Sprintf(" Vos objets sur place : %d rendus, %d restés (sac plein).", back, left)
	}
	e.notify(seller, msg)
	e.publish(ctx, EventPropertySold, bus.Data{"vendeur": uint64(seller), "acheteur": uint64(buyer), "propriete": p.Nom, "prix": price})
	return fmt.Sprintf("Vous êtes maintenant propriétaire de « %s » (acte n° %d), acheté %d pièces à %s.", p.Nom, deed, price, sellerName)
}
