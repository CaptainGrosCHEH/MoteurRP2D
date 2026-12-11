package gameplay

import (
	"fmt"
	"strings"

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/bus"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/core"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/economy"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/ecs"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/events"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/items"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/sim"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/tilemap"
)

// Rôle du PNJ notaire (objet Tiled « apparition_pnj » avec pnj = notaire).
const RoleNotary = "notaire"

// Dialogue spécial : parler à une entité dont core.dialogue vaut ceci ouvre
// le menu du notaire.
const notaryDialogue = "@notaire"

// Événement publié quand un acte est établi.
const EventDocumentIssued = "acte_etabli" // {numero, type, propriete}

// Frais d'une copie d'acte.
const copyFee = 5

// SetNotary : achats et locations passent par le notaire (sinon, boutons
// directement sur le bien, comme à l'étape 5c).
func (e *Engine) SetNotary(on bool) { e.viaNotary = on }

// InitServices crée les PNJ de service (notaire) des objets
// « apparition_pnj » des cartes, s'ils n'existent pas encore.
func (e *Engine) InitServices(w *ecs.World) {
	known := map[string]bool{}
	ecs.Each(w, func(_ ecs.EntityID, s *core.PNJService) { known[fmt.Sprintf("%s#%d", s.Carte, s.Objet)] = true })
	for _, name := range e.atlas.Names() {
		m, _ := e.atlas.Get(name)
		for _, o := range m.ObjectsOf(tilemap.ClassNPCSpawn) {
			if o.Str("pnj") != RoleNotary || known[fmt.Sprintf("%s#%d", m.Name, o.ID)] {
				continue
			}
			nom := o.Name
			if nom == "" {
				nom = "Notaire"
			}
			id := w.NewEntity()
			ecs.Add(w, id, core.PNJService{Role: RoleNotary, Carte: m.Name, Objet: o.ID})
			ecs.Add(w, id, core.Nom{Valeur: nom})
			ecs.Add(w, id, core.Apparence{Sprite: "notaire"})
			ecs.Add(w, id, core.At(m.Name, o.Cell()))
			ecs.Add(w, id, core.Dialogue{Evenement: notaryDialogue})
		}
	}
}

// notaryName : nom du premier notaire (pour l'émetteur des actes).
func notaryName(w *ecs.World) string {
	name := "Registre de la commune"
	found := false
	ecs.Each2(w, func(id ecs.EntityID, s *core.PNJService, _ *core.Nom) {
		if !found && s.Role == RoleNotary {
			name, found = core.NameOf(w, id), true
		}
	})
	return name
}

// --- Registre ---

// issue inscrit un acte au registre et remet une copie à chaque
// destinataire (s'il a la place ; sinon il pourra la demander au notaire).
func (e *Engine) issue(ctx *sim.Context, d core.Document, recipients ...ecs.EntityID) ecs.EntityID {
	w := ctx.World
	if d.Type == core.DocDeed {
		// Un nouvel acte de propriété remplace les précédents.
		ecs.Each(w, func(_ ecs.EntityID, old *core.Document) {
			if old.Type == core.DocDeed && old.Propriete == d.Propriete && old.Statut == core.DocInForce {
				old.Statut, old.FinJour, old.Motif = core.DocReplaced, ctx.Clock.Day(), "nouvel acte"
			}
		})
	}
	d.Statut = core.DocInForce
	if d.Jour == 0 {
		d.Jour = ctx.Clock.Day()
	}
	id := w.NewEntity()
	ecs.Add(w, id, d)
	item := paperItem(d.Type)
	for _, r := range recipients {
		if r == 0 || !w.Alive(r) {
			continue
		}
		e.ensureInventory(w, r)
		if items.AddRef(ecs.Get[core.Inventaire](w, r), item, uint64(id)) {
			e.notify(r, fmt.Sprintf("Vous recevez une copie de l'acte n° %d.", id))
		} else {
			e.notify(r, fmt.Sprintf("Sac plein : demandez une copie de l'acte n° %d au notaire.", id))
		}
	}
	ctx.RequestSave()
	e.publish(ctx, EventDocumentIssued, bus.Data{"numero": uint64(id), "type": d.Type, "propriete": d.ProprieteNom})
	return id
}

// leaseInForce renvoie le bail en vigueur d'un bien (0 s'il n'y en a pas).
func leaseInForce(w *ecs.World, prop ecs.EntityID) ecs.EntityID {
	var found ecs.EntityID
	ecs.Each(w, func(id ecs.EntityID, d *core.Document) {
		if found == 0 && d.Type == core.DocLease && d.Propriete == prop && d.Statut == core.DocInForce {
			found = id
		}
	})
	return found
}

func ownerName(w *ecs.World, id ecs.EntityID) string {
	if id == 0 {
		return "la commune"
	}
	return core.NameOf(w, id)
}

// regularize : les biens possédés ou loués sans acte au registre (achetés
// avant l'arrivée du notaire) reçoivent un acte de régularisation.
func (e *Engine) regularize(w *ecs.World, day int64) {
	deeds, leases := map[ecs.EntityID]bool{}, map[ecs.EntityID]bool{}
	ecs.Each(w, func(_ ecs.EntityID, d *core.Document) {
		if d.Statut == core.DocInForce {
			switch d.Type {
			case core.DocDeed:
				deeds[d.Propriete] = true
			case core.DocLease:
				leases[d.Propriete] = true
			}
		}
	})
	ecs.Each2(w, func(pid ecs.EntityID, p *core.Propriete, t *core.Titre) {
		base := core.Document{Propriete: pid, ProprieteNom: p.Nom, Proprietaire: t.Proprietaire,
			ProprietaireNom: ownerName(w, t.Proprietaire), Emetteur: "Registre de la commune (régularisation)",
			Jour: max(day, 1), Statut: core.DocInForce}
		if t.Proprietaire != 0 && !deeds[pid] {
			d := base
			d.Type = core.DocDeed
			id := w.NewEntity()
			ecs.Add(w, id, d)
		}
		if t.Locataire != 0 && !leases[pid] {
			d := base
			d.Type, d.Locataire, d.LocataireNom, d.Loyer = core.DocLease, t.Locataire, core.NameOf(w, t.Locataire), t.Loyer
			id := w.NewEntity()
			ecs.Add(w, id, d)
		}
	})
}

// documentText : le texte d'un acte, tel que lu au registre.
func (e *Engine) documentText(w *ecs.World, num ecs.EntityID) string {
	d := ecs.Get[core.Document](w, num)
	if d == nil {
		return fmt.Sprintf("Aucun acte n° %d au registre : ce document est un faux.", num)
	}
	if d.Type == core.DocIdentity || d.Type == core.DocPermit {
		return e.paperText(w, num, d)
	}
	var b strings.Builder
	typ := "propriété"
	if p := ecs.Get[core.Propriete](w, d.Propriete); p != nil {
		typ = propertyLabels[p.Type]
	}
	switch d.Type {
	case core.DocDeed:
		fmt.Fprintf(&b, "ACTE DE PROPRIÉTÉ n° %d\n", num)
		fmt.Fprintf(&b, "Bien : « %s » (%s)\nPropriétaire : %s\n", d.ProprieteNom, typ, d.ProprietaireNom)
		if d.Prix > 0 && d.VendeurNom != "" {
			fmt.Fprintf(&b, "Acquis de %s pour %d pièces.\n", d.VendeurNom, d.Prix)
		} else if d.Prix > 0 {
			fmt.Fprintf(&b, "Acquis de la commune pour %d pièces.\n", d.Prix)
		}
	case core.DocLease:
		fmt.Fprintf(&b, "BAIL n° %d\n", num)
		fmt.Fprintf(&b, "Bien : « %s » (%s)\nBailleur : %s\nLocataire : %s\nLoyer : %d pièces par jour, prélevé chaque nuit à minuit.\n",
			d.ProprieteNom, typ, d.ProprietaireNom, d.LocataireNom, d.Loyer)
		if d.FinPrevue > 0 {
			fmt.Fprintf(&b, "Durée : jusqu'au jour %d inclus.\n", d.FinPrevue)
		} else {
			b.WriteString("Durée : sans terme fixé.\n")
		}
		if d.Caution > 0 {
			fmt.Fprintf(&b, "Caution : %d pièces, déposée chez le notaire.\n", d.Caution)
		}
	}
	fmt.Fprintf(&b, "Établi le jour %d par %s.\n", d.Jour, d.Emetteur)
	fmt.Fprintf(&b, "Statut au registre : %s", d.Statut)
	if d.Statut != core.DocInForce {
		fmt.Fprintf(&b, " (jour %d : %s)", d.FinJour, d.Motif)
	}
	b.WriteString(".")
	return b.String()
}

// myDocuments : actes en vigueur où le personnage est partie.
func myDocuments(w *ecs.World, id ecs.EntityID) []ecs.EntityID {
	var list []ecs.EntityID
	ecs.Each(w, func(did ecs.EntityID, d *core.Document) {
		if d.Statut == core.DocInForce && d.Propriete != 0 && (d.Proprietaire == id || d.Locataire == id) {
			list = append(list, did)
		}
	})
	return list
}

// --- Menu du notaire ---

func cmd(name string, args map[string]any) events.Command {
	return events.Command{Lua: name, Args: args}
}

func num(id ecs.EntityID) float64 { return float64(id) }

// pages découpe une liste de choix en pages : au plus 9 options par
// choix, donc 7 entrées, « Suivants ▸ » et « Retour » tant qu'il en reste.
func pages(list []events.Option, prompt, who string, back events.Option) []events.Option {
	if len(list) <= 8 {
		return append(list, back)
	}
	more := events.Option{Texte: fmt.Sprintf("Suivants ▸ (%d de plus)", len(list)-7),
		Commandes: []events.Command{{Choix: prompt, Nom: who, Options: pages(list[7:], prompt, who, back)}}}
	return append(append(list[:7:7], more), back)
}

// notaryMenu construit le menu du notaire selon la situation du joueur.
func (e *Engine) notaryMenu(ctx *sim.Context, id, npc ecs.EntityID) *events.Event {
	w := ctx.World
	who := core.NameOf(w, npc)
	say := func(text string) events.Command { return events.Command{Message: text, Nom: who} }
	back := events.Option{Texte: "Retour"}

	var forSale, forRent, mineFree, mineOffered, mineUnsold, mineSelling []ecs.EntityID
	ecs.Each2(w, func(pid ecs.EntityID, _ *core.Propriete, t *core.Titre) {
		if t.Proprietaire == id {
			if t.OffreVente > 0 {
				mineSelling = append(mineSelling, pid)
			} else {
				mineUnsold = append(mineUnsold, pid)
			}
		}
		if t.Proprietaire != 0 && t.Proprietaire != id && t.OffreVente > 0 &&
			(t.AcheteurReserve == 0 || t.AcheteurReserve == id) && t.Locataire != id {
			forSale = append(forSale, pid)
		}
		switch {
		case t.Proprietaire == 0 && t.Locataire == 0:
			if t.Prix > 0 {
				forSale = append(forSale, pid)
			}
			if t.Loyer > 0 {
				forRent = append(forRent, pid)
			}
		case t.Proprietaire != 0 && t.Proprietaire != id && t.Locataire == 0 && t.OffreLocation && t.Loyer > 0:
			forRent = append(forRent, pid)
		case t.Proprietaire == id && t.Locataire == 0:
			if t.OffreLocation {
				mineOffered = append(mineOffered, pid)
			} else {
				mineFree = append(mineFree, pid)
			}
		}
	})
	label := func(pid ecs.EntityID) (string, *core.Propriete, *core.Titre) {
		p, t := ecs.Get[core.Propriete](w, pid), ecs.Get[core.Titre](w, pid)
		return fmt.Sprintf("%s (%s)", p.Nom, propertyLabels[p.Type]), p, t
	}

	var options []events.Option

	// Acheter (à la commune ou à un particulier).
	buy := []events.Option{}
	for _, pid := range forSale {
		l, p, t := label(pid)
		if t.Proprietaire == 0 {
			buy = append(buy, events.Option{Texte: fmt.Sprintf("%s — %d pièces, à la commune", l, t.Prix), Commandes: []events.Command{{
				Choix: fmt.Sprintf("Acheter « %s » pour %d pièces ? Vous avez %d pièces.", p.Nom, t.Prix, economy.Balance(w, id)), Nom: who,
				Options: []events.Option{{Texte: "Oui, signer l'acte", Commandes: []events.Command{cmd("core.acheter", map[string]any{"propriete": num(pid)})}}, {Texte: "Non"}},
			}}})
			continue
		}
		seller := core.NameOf(w, t.Proprietaire)
		note := ""
		if t.Locataire != 0 {
			note = fmt.Sprintf(" Il est loué à %s : le bail continuera avec vous.", core.NameOf(w, t.Locataire))
		}
		buy = append(buy, events.Option{Texte: fmt.Sprintf("%s — %d pièces, vendu par %s", l, t.OffreVente, seller), Commandes: []events.Command{{
			Choix: fmt.Sprintf("Acheter « %s » à %s pour %d pièces ?%s Vous avez %d pièces.", p.Nom, seller, t.OffreVente, note, economy.Balance(w, id)), Nom: who,
			Options: []events.Option{{Texte: "Oui, signer l'acte", Commandes: []events.Command{cmd("core.acheter_particulier", map[string]any{"propriete": num(pid)})}}, {Texte: "Non"}},
		}}})
	}
	if len(buy) == 0 {
		options = append(options, events.Option{Texte: "Acheter un bien", Commandes: []events.Command{say("Aucun bien n'est à vendre en ce moment.")}})
	} else {
		options = append(options, events.Option{Texte: "Acheter un bien", Commandes: []events.Command{{Choix: "Quel bien ?", Nom: who, Options: pages(buy, "Quel bien ?", who, back)}}})
	}

	// Louer (à la commune ou à un joueur).
	rent := []events.Option{}
	for _, pid := range forRent {
		l, p, t := label(pid)
		bailleur := ownerName(w, t.Proprietaire)
		terms := ""
		if t.Proprietaire != 0 && t.DureeBail > 0 {
			terms += fmt.Sprintf(" Durée : %d jour(s).", t.DureeBail)
		}
		if t.Proprietaire != 0 && t.Caution > 0 {
			terms += fmt.Sprintf(" Caution : %d pièces, rendue à la fin du bail (gardée par le bailleur en cas d'impayé).", t.Caution)
		}
		rent = append(rent, events.Option{Texte: fmt.Sprintf("%s — %d pièces/jour, chez %s", l, t.Loyer, bailleur), Commandes: []events.Command{{
			Choix: fmt.Sprintf("Louer « %s » à %s pour %d pièces par jour ? Le premier jour se paie à la signature, puis chaque nuit à minuit.%s Vous avez %d pièces.",
				p.Nom, bailleur, t.Loyer, terms, economy.Balance(w, id)), Nom: who,
			Options: []events.Option{{Texte: "Oui, signer le bail", Commandes: []events.Command{cmd("core.louer", map[string]any{"propriete": num(pid)})}}, {Texte: "Non"}},
		}}})
	}
	if len(rent) == 0 {
		options = append(options, events.Option{Texte: "Louer un bien", Commandes: []events.Command{say("Aucun bien n'est à louer en ce moment.")}})
	} else {
		options = append(options, events.Option{Texte: "Louer un bien", Commandes: []events.Command{{Choix: "Quel bien ?", Nom: who, Options: pages(rent, "Quel bien ?", who, back)}}})
	}

	// Mettre un de mes biens en location.
	if len(mineFree) > 0 {
		offer := []events.Option{}
		for _, pid := range mineFree {
			l, p, _ := label(pid)
			offer = append(offer, events.Option{Texte: l, Commandes: []events.Command{
				{Saisie: &events.Input{Texte: fmt.Sprintf("Quel loyer par jour demandez-vous pour « %s » ?", p.Nom), Variable: "_loyer_offre", Min: 1, Max: 100000}, Nom: who},
				{Saisie: &events.Input{Texte: "Pour combien de jours ? (0 : sans durée, chacun peut y mettre fin)", Variable: "_duree_bail", Min: 0, Max: 365}, Nom: who},
				{Saisie: &events.Input{Texte: "Quelle caution ? (0 : aucune ; elle est gardée par le notaire et vous revient si le loyer n'est pas payé)", Variable: "_caution_bail", Min: 0, Max: 100000}, Nom: who},
				cmd("core.offre_location", map[string]any{"propriete": num(pid)}),
			}})
		}
		options = append(options, events.Option{Texte: "Mettre un de mes biens en location", Commandes: []events.Command{{Choix: "Quel bien ?", Nom: who, Options: pages(offer, "Quel bien ?", who, back)}}})
	}
	if len(mineOffered) > 0 {
		withdraw := []events.Option{}
		for _, pid := range mineOffered {
			l, _, t := label(pid)
			withdraw = append(withdraw, events.Option{Texte: fmt.Sprintf("%s — %d pièces/jour", l, t.Loyer),
				Commandes: []events.Command{cmd("core.retirer_offre", map[string]any{"propriete": num(pid)})}})
		}
		options = append(options, events.Option{Texte: "Retirer une offre de location", Commandes: []events.Command{{Choix: "Quelle offre ?", Nom: who, Options: pages(withdraw, "Quelle offre ?", who, back)}}})
	}

	// Vendre un de mes biens (à tous, ou à un joueur présent).
	if len(mineUnsold) > 0 {
		sell := []events.Option{}
		for _, pid := range mineUnsold {
			l, p, _ := label(pid)
			buyers := []events.Option{{Texte: "À qui le voudra", Commandes: []events.Command{cmd("core.offre_vente", map[string]any{"propriete": num(pid), "acheteur": 0.0})}}}
			for _, other := range sortedPlayers(e.players) {
				if other != id {
					buyers = append(buyers, events.Option{Texte: "Seulement à " + core.NameOf(w, other),
						Commandes: []events.Command{cmd("core.offre_vente", map[string]any{"propriete": num(pid), "acheteur": num(other)})}})
				}
			}
			sell = append(sell, events.Option{Texte: l, Commandes: []events.Command{
				{Saisie: &events.Input{Texte: fmt.Sprintf("À quel prix vendez-vous « %s » ?", p.Nom), Variable: "_prix_vente", Min: 1, Max: 10000000}, Nom: who},
				{Choix: "À qui ?", Nom: who, Options: pages(buyers, "À qui ?", who, back)},
			}})
		}
		options = append(options, events.Option{Texte: "Vendre un de mes biens", Commandes: []events.Command{{Choix: "Quel bien ?", Nom: who, Options: pages(sell, "Quel bien ?", who, back)}}})
	}
	if len(mineSelling) > 0 {
		withdraw := []events.Option{}
		for _, pid := range mineSelling {
			l, _, t := label(pid)
			withdraw = append(withdraw, events.Option{Texte: fmt.Sprintf("%s — %d pièces", l, t.OffreVente),
				Commandes: []events.Command{cmd("core.retirer_vente", map[string]any{"propriete": num(pid)})}})
		}
		options = append(options, events.Option{Texte: "Retirer une offre de vente", Commandes: []events.Command{{Choix: "Quelle offre ?", Nom: who, Options: pages(withdraw, "Quelle offre ?", who, back)}}})
	}

	// Mes actes et contrats.
	docs := myDocuments(w, id)
	if len(docs) > 0 {
		list := []events.Option{}
		for _, did := range docs {
			d := ecs.Get[core.Document](w, did)
			kind := "Acte de propriété"
			if d.Type == core.DocLease {
				kind = "Bail"
			}
			sub := []events.Option{
				{Texte: "Lire", Commandes: []events.Command{cmd("core.lire_acte", map[string]any{"document": num(did)})}},
				{Texte: fmt.Sprintf("Demander une copie (%d pièces)", copyFee), Commandes: []events.Command{cmd("core.copie", map[string]any{"document": num(did)})}},
			}
			if d.Type == core.DocLease {
				sub = append(sub, events.Option{Texte: "Résilier ce bail", Commandes: []events.Command{{
					Choix: "Résilier ce bail ? La location prend fin aujourd'hui ; les objets posés par le locataire lui reviennent.", Nom: who,
					Options: []events.Option{{Texte: "Oui, résilier", Commandes: []events.Command{cmd("core.resilier", map[string]any{"document": num(did)})}}, {Texte: "Non"}},
				}}})
			}
			list = append(list, events.Option{Texte: fmt.Sprintf("%s n° %d — %s", kind, did, d.ProprieteNom),
				Commandes: []events.Command{{Choix: fmt.Sprintf("%s n° %d", kind, did), Nom: who, Options: append(sub, back)}}})
		}
		options = append(options, events.Option{Texte: "Mes actes et contrats", Commandes: []events.Command{{Choix: "Lequel ?", Nom: who, Options: pages(list, "Lequel ?", who, back)}}})
	}

	options = append(options, e.papersMenu(w, id, who, back), events.Option{Texte: "Rien, merci"})
	return &events.Event{Name: "notaire", Commandes: []events.Command{
		say("Bonjour {joueur}. Je tiens le registre de la commune : biens, papiers et permis."),
		{Choix: "Que puis-je faire pour vous ?", Nom: who, Options: options},
	}}
}

// --- Commandes internes du notaire ---

// notaryCommand exécute les commandes « core.* » liées aux actes. Renvoie
// (texte, vrai) si la commande la concerne.
func (e *Engine) notaryCommand(ctx *sim.Context, id ecs.EntityID, name string, args map[string]any) (string, bool) {
	w := ctx.World
	n, _ := args["document"].(float64)
	did := ecs.EntityID(n)
	switch name {
	case "core.lire_acte":
		return e.documentText(w, did), true
	case "core.copie":
		d := ecs.Get[core.Document](w, did)
		if d == nil || (d.Titulaire != id && (d.Propriete == 0 || (d.Proprietaire != id && d.Locataire != id))) {
			return "Je ne peux pas vous remettre cet acte.", true
		}
		if e.ledger != nil {
			if err := e.ledger.Burn(ctx, id, copyFee, fmt.Sprintf("copie de l'acte n° %d", did)); err != nil {
				return fmt.Sprintf("Une copie coûte %d pièces.", copyFee), true
			}
		}
		e.ensureInventory(w, id)
		if !items.AddRef(ecs.Get[core.Inventaire](w, id), paperItem(d.Type), uint64(did)) {
			if e.ledger != nil {
				e.ledger.Mint(ctx, id, copyFee, fmt.Sprintf("remboursement de la copie de l'acte n° %d (sac plein)", did))
			}
			return "Votre sac est plein. Revenez quand vous aurez de la place.", true
		}
		return fmt.Sprintf("Voici votre copie de l'acte n° %d.", did), true
	case "core.resilier":
		d := ecs.Get[core.Document](w, did)
		if d == nil || d.Type != core.DocLease || d.Statut != core.DocInForce || (d.Proprietaire != id && d.Locataire != id) {
			return "Ce bail n'est plus en vigueur.", true
		}
		t := ecs.Get[core.Titre](w, d.Propriete)
		if t == nil || t.Locataire != d.Locataire {
			return "Ce bail n'est plus en vigueur.", true
		}
		if id == d.Proprietaire && t.FinBail > 0 && ctx.Clock.Day() <= t.FinBail {
			return fmt.Sprintf("Ce bail court jusqu'au jour %d : le bailleur ne peut pas le résilier avant son terme. Le locataire, lui, peut partir quand il veut.", t.FinBail), true
		}
		other := d.Locataire
		if other == id {
			other = d.Proprietaire
		}
		back, left := e.endLease(ctx, d.Propriete, "résilié par "+core.NameOf(w, id))
		e.notify(other, fmt.Sprintf("%s a résilié le bail de « %s ».", core.NameOf(w, id), d.ProprieteNom))
		msg := fmt.Sprintf("Le bail n° %d est résilié.", did)
		if back+left > 0 {
			msg += fmt.Sprintf(" Objets du locataire : %d rendus, %d restés sur place.", back, left)
		}
		return msg, true
	case "core.identite":
		return e.issueIdentity(ctx, id), true
	case "core.permis":
		p, _ := args["permis"].(string)
		return e.issuePermit(ctx, id, p), true
	case "core.offre_location":
		pid := ecs.EntityID(argNum(args, "propriete"))
		p, t := ecs.Get[core.Propriete](w, pid), ecs.Get[core.Titre](w, pid)
		if p == nil || t == nil || t.Proprietaire != id || t.Locataire != 0 {
			return "Vous ne pouvez pas mettre ce bien en location.", true
		}
		mem := core.MemoryOf(w, id)
		loyer, days, deposit := mem.Var("_loyer_offre"), mem.Var("_duree_bail"), mem.Var("_caution_bail")
		for _, v := range []string{"_loyer_offre", "_duree_bail", "_caution_bail"} {
			mem.SetVar(v, 0)
		}
		if loyer <= 0 || days < 0 || deposit < 0 {
			return "Conditions invalides.", true
		}
		t.Loyer, t.OffreLocation, t.DureeBail, t.Caution = loyer, true, days, deposit
		ctx.RequestSave()
		msg := fmt.Sprintf("C'est noté : « %s » est proposé à la location pour %d pièces par jour", p.Nom, loyer)
		if days > 0 {
			msg += fmt.Sprintf(", pour %d jour(s)", days)
		}
		if deposit > 0 {
			msg += fmt.Sprintf(", avec une caution de %d pièces", deposit)
		}
		return msg + ". Le loyer vous sera versé chaque nuit.", true
	case "core.offre_vente":
		pid := ecs.EntityID(argNum(args, "propriete"))
		p, t := ecs.Get[core.Propriete](w, pid), ecs.Get[core.Titre](w, pid)
		mem := core.MemoryOf(w, id)
		price := mem.Var("_prix_vente")
		mem.SetVar("_prix_vente", 0)
		if p == nil || t == nil || t.Proprietaire != id {
			return "Ce bien n'est pas à vous.", true
		}
		if price <= 0 {
			return "Prix invalide.", true
		}
		buyer := ecs.EntityID(argNum(args, "acheteur"))
		t.OffreVente, t.AcheteurReserve = price, buyer
		ctx.RequestSave()
		if buyer != 0 {
			e.notify(buyer, fmt.Sprintf("%s vous propose « %s » pour %d pièces : voyez le notaire.", core.NameOf(w, id), p.Nom, price))
			return fmt.Sprintf("C'est noté : « %s » est proposé à %s pour %d pièces.", p.Nom, core.NameOf(w, buyer), price), true
		}
		return fmt.Sprintf("C'est noté : « %s » est en vente pour %d pièces.", p.Nom, price), true
	case "core.retirer_vente":
		pid := ecs.EntityID(argNum(args, "propriete"))
		t := ecs.Get[core.Titre](w, pid)
		if t == nil || t.Proprietaire != id || t.OffreVente == 0 {
			return "Il n'y a pas d'offre de vente à retirer.", true
		}
		t.OffreVente, t.AcheteurReserve = 0, 0
		ctx.RequestSave()
		return "Votre offre de vente est retirée.", true
	case "core.acheter_particulier":
		if e.ledger == nil {
			return "La monnaie n'est pas active sur ce serveur.", true
		}
		pid := ecs.EntityID(argNum(args, "propriete"))
		if ecs.Get[core.Titre](w, pid) == nil {
			return "Bien inconnu.", true
		}
		return e.sellToPlayer(ctx, id, pid), true
	case "core.retirer_offre":
		pid := ecs.EntityID(argNum(args, "propriete"))
		t := ecs.Get[core.Titre](w, pid)
		if t == nil || t.Proprietaire != id || t.Locataire != 0 {
			return "Il n'y a pas d'offre à retirer.", true
		}
		t.OffreLocation = false
		ctx.RequestSave()
		return "Votre offre de location est retirée.", true
	}
	return "", false
}

func argNum(args map[string]any, key string) float64 {
	v, _ := args[key].(float64)
	return v
}
