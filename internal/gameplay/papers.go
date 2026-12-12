package gameplay

import (
	"fmt"
	"strings"

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/bus"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/clock"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/core"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/economy"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/ecs"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/events"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/items"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/sim"
)

// Événements publiés quand un papier est délivré ou retiré.
const (
	EventPermitIssued = "permis_delivre" // {entite, permis, numero} (permis = identite pour la pièce d'identité)
)

// today : jour de jeu courant (d'après le dernier tick).
func (e *Engine) today() int64 { return e.now/clock.MsPerDay + 1 }

// permitName : nom lisible d'un permis.
func (e *Engine) permitName(permit string) string {
	if permit == core.DocIdentity {
		return "pièce d'identité"
	}
	if e.mods != nil {
		if p := e.mods.Permit(permit); p != nil {
			return p.Nom
		}
	}
	return permit
}

// needPermit : vide si le personnage a le permis demandé (ou si rien n'est
// demandé), sinon la raison du refus.
func (e *Engine) needPermit(w *ecs.World, id ecs.EntityID, permit string) string {
	if permit == "" || core.HasPermit(w, id, permit, e.today()) {
		return ""
	}
	if permit == core.DocIdentity {
		return "Il vous faut une pièce d'identité (à faire établir chez le notaire)."
	}
	return fmt.Sprintf("Il vous faut un permis en règle : %s (à demander au notaire).", e.permitName(permit))
}

// paperItem : l'objet copie papier d'un document du registre.
func paperItem(typ string) string {
	switch typ {
	case core.DocLease:
		return items.ItemLease
	case core.DocIdentity:
		return items.ItemIdentity
	case core.DocPermit:
		return items.ItemPermit
	}
	return items.ItemDeed
}

// handCopy remet une copie d'un papier à son titulaire (s'il a la place).
func (e *Engine) handCopy(w *ecs.World, id, num ecs.EntityID, typ string) {
	e.ensureInventory(w, id)
	if items.AddRef(ecs.Get[core.Inventaire](w, id), paperItem(typ), uint64(num)) {
		e.notify(id, fmt.Sprintf("Vous recevez une copie du document n° %d.", num))
	} else {
		e.notify(id, fmt.Sprintf("Sac plein : demandez une copie du document n° %d au notaire.", num))
	}
}

// issueIdentity établit la pièce d'identité d'un personnage.
func (e *Engine) issueIdentity(ctx *sim.Context, id ecs.EntityID) string {
	w := ctx.World
	if n := core.IdentityOf(w, id); n != 0 {
		return fmt.Sprintf("Vous avez déjà une pièce d'identité (n° %d). Je peux vous en faire une copie.", n)
	}
	num := core.IssuePaper(w, core.Document{Type: core.DocIdentity, Titulaire: id, TitulaireNom: core.NameOf(w, id),
		Emetteur: notaryName(w)}, ctx.Clock.Day())
	e.handCopy(w, id, num, core.DocIdentity)
	ctx.RequestSave()
	e.publish(ctx, EventPermitIssued, bus.Data{"entite": uint64(id), "permis": core.DocIdentity, "numero": uint64(num)})
	return fmt.Sprintf("Voilà : vous êtes inscrit au registre de la commune. Pièce d'identité n° %d.", num)
}

// issuePermit délivre un permis contre son prix.
func (e *Engine) issuePermit(ctx *sim.Context, id ecs.EntityID, permit string) string {
	w := ctx.World
	def := e.mods.Permit(permit)
	if def == nil {
		return "Je ne délivre pas ce permis."
	}
	if core.IdentityOf(w, id) == 0 {
		return "Il me faut d'abord votre pièce d'identité : je peux l'établir tout de suite."
	}
	if Level(w, id) < def.NiveauMin {
		return fmt.Sprintf("Ce permis demande le niveau %d (vous êtes niveau %d).", def.NiveauMin, Level(w, id))
	}
	day := ctx.Clock.Day()
	if old := core.PermitOf(w, id, permit, day); old != 0 && def.DureeJours == 0 {
		return fmt.Sprintf("Vous avez déjà ce permis (n° %d), sans limite de durée.", old)
	}
	if def.Prix > 0 {
		if e.ledger == nil {
			return "La monnaie n'est pas active sur ce serveur."
		}
		if err := e.ledger.Burn(ctx, id, def.Prix, "permis : "+def.Nom); err != nil {
			return fmt.Sprintf("Ce permis coûte %d pièces ; vous en avez %d.", def.Prix, economy.Balance(w, id))
		}
	}
	d := core.Document{Type: core.DocPermit, Titulaire: id, TitulaireNom: core.NameOf(w, id),
		Permis: def.ID, PermisNom: def.Nom, Emetteur: notaryName(w), Prix: def.Prix}
	if def.DureeJours > 0 {
		d.Expire = day + int64(def.DureeJours) - 1
	}
	num := core.IssuePaper(w, d, day)
	e.handCopy(w, id, num, core.DocPermit)
	ctx.RequestSave()
	e.publish(ctx, EventPermitIssued, bus.Data{"entite": uint64(id), "permis": def.ID, "numero": uint64(num)})
	msg := fmt.Sprintf("Voici votre %s, n° %d", strings.ToLower(def.Nom[:1])+def.Nom[1:], num)
	if d.Expire > 0 {
		msg += fmt.Sprintf(", valable jusqu'au jour %d inclus", d.Expire)
	}
	return msg + "."
}

// paperText : le texte d'une pièce d'identité ou d'un permis, tel que lu
// au registre.
func (e *Engine) paperText(w *ecs.World, num ecs.EntityID, d *core.Document) string {
	var b strings.Builder
	if d.Type == core.DocIdentity {
		fmt.Fprintf(&b, "PIÈCE D'IDENTITÉ n° %d\nNom : %s\n", num, d.TitulaireNom)
		if lv := ecs.Get[core.Niveau](w, d.Titulaire); lv != nil && d.Statut == core.DocInForce {
			fmt.Fprintf(&b, "Niveau : %d\n", max(lv.Valeur, 1))
		}
		if m := ecs.Get[core.Membre](w, d.Titulaire); m != nil && d.Statut == core.DocInForce {
			if g := ecs.Get[core.Guilde](w, m.Guilde); g != nil {
				fmt.Fprintf(&b, "Guilde : %s\n", g.Nom)
			}
		}
	} else {
		fmt.Fprintf(&b, "PERMIS n° %d — %s\nTitulaire : %s\n", num, d.PermisNom, d.TitulaireNom)
		if d.Expire > 0 {
			fmt.Fprintf(&b, "Valable jusqu'au jour %d inclus.\n", d.Expire)
		} else {
			b.WriteString("Valable sans limite de durée.\n")
		}
	}
	fmt.Fprintf(&b, "Établi le jour %d par %s.\n", d.Jour, d.Emetteur)
	status := d.Statut
	if d.Statut == core.DocInForce && !d.ValidOn(e.today()) {
		status = "expiré"
	}
	fmt.Fprintf(&b, "Statut au registre : %s", status)
	if d.Statut != core.DocInForce {
		fmt.Fprintf(&b, " (jour %d : %s)", d.FinJour, d.Motif)
	}
	b.WriteString(".")
	return b.String()
}

// papersMenu : l'entrée « Papiers et permis » du notaire.
func (e *Engine) papersMenu(w *ecs.World, id ecs.EntityID, who string, back events.Option) events.Option {
	say := func(text string) events.Command { return events.Command{Message: text, Nom: who} }
	var sub []events.Option
	if core.IdentityOf(w, id) == 0 {
		sub = append(sub, events.Option{Texte: "Établir ma pièce d'identité (gratuit)", Commandes: []events.Command{cmd("core.identite", nil)}})
	}
	if e.mods != nil && len(e.mods.Permits()) > 0 {
		var list []events.Option
		for _, p := range e.mods.Permits() {
			terms := "sans limite de durée"
			if p.DureeJours > 0 {
				terms = fmt.Sprintf("%d jour(s)", p.DureeJours)
			}
			label := fmt.Sprintf("%s %s — %d pièces, %s", p.Icone, p.Nom, p.Prix, terms)
			if p.NiveauMin > 0 {
				label += fmt.Sprintf(", niveau %d", p.NiveauMin)
			}
			ask := fmt.Sprintf("%s : %s Prix : %d pièces. Vous avez %d pièces.", p.Nom, p.Description, p.Prix, economy.Balance(w, id))
			list = append(list, events.Option{Texte: label, Commandes: []events.Command{{Choix: ask, Nom: who,
				Options: []events.Option{{Texte: "Oui, le demander", Commandes: []events.Command{cmd("core.permis", map[string]any{"permis": p.ID})}}, {Texte: "Non"}}}}})
		}
		sub = append(sub, events.Option{Texte: "Demander ou renouveler un permis", Commandes: []events.Command{{Choix: "Quel permis ?", Nom: who, Options: pages(list, "Quel permis ?", who, back)}}})
	}
	if papers := core.PapersOf(w, id); len(papers) > 0 {
		var list []events.Option
		for _, did := range papers {
			d := ecs.Get[core.Document](w, did)
			name := "Pièce d'identité"
			if d.Type == core.DocPermit {
				name = d.PermisNom
				if !d.ValidOn(e.today()) {
					name += " (expiré)"
				}
			}
			list = append(list, events.Option{Texte: fmt.Sprintf("%s n° %d", name, did), Commandes: []events.Command{{Choix: fmt.Sprintf("%s n° %d", name, did), Nom: who, Options: []events.Option{
				{Texte: "Lire", Commandes: []events.Command{cmd("core.lire_acte", map[string]any{"document": num(did)})}},
				{Texte: fmt.Sprintf("Demander une copie (%d pièces)", copyFee), Commandes: []events.Command{cmd("core.copie", map[string]any{"document": num(did)})}},
				back,
			}}}})
		}
		sub = append(sub, events.Option{Texte: "Mes papiers", Commandes: []events.Command{{Choix: "Lequel ?", Nom: who, Options: pages(list, "Lequel ?", who, back)}}})
	}
	if len(sub) == 0 {
		return events.Option{Texte: "Papiers et permis", Commandes: []events.Command{say("Je n'ai rien à vous délivrer.")}}
	}
	return events.Option{Texte: "Papiers et permis", Commandes: []events.Command{{Choix: "Pièce d'identité et permis :", Nom: who, Options: append(sub, back)}}}
}
