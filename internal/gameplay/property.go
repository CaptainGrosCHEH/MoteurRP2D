package gameplay

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/bus"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/core"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/economy"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/ecs"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/events"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/items"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/protocol"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/sim"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/tilemap"
)

// Actions sur les propriétés et les objets posés.
const (
	ActionConsult = "consulter"
	ActionBuy     = "acheter"
	ActionRent    = "louer"
	ActionLeave   = "rendre"
	ActionPickUp  = "ramasser"
)

// Événements publiés sur le bus.
const (
	EventPropertyBought = "propriete_achetee" // {entite, propriete, prix}
	EventPropertyRented = "propriete_louee"   // {entite, propriete, loyer}
	EventLeaseEnded     = "location_terminee" // {entite, propriete, raison}
	EventItemPlaced     = "objet_pose"        // {entite, objet, propriete}
	EventItemPickedUp   = "objet_ramasse"     // {entite, objet, propriete}
)

// DefaultPlacementRules : tags d'objets que l'on peut poser sur chaque type
// de propriété (« * » : tout objet posable).
var DefaultPlacementRules = map[string][]string{
	core.PropHouse:    {"meuble", "decoration"},
	core.PropFarmland: {"agricole", "cloture", "decoration"},
	core.PropBuilding: {"construction", "cloture", "decoration", "meuble"},
}

var propertyLabels = map[string]string{
	core.PropHouse:    "maison",
	core.PropFarmland: "terrain agricole",
	core.PropBuilding: "terrain constructible",
}

// SetEconomy relie le moteur au grand livre ; startMoney : argent donné à
// chaque nouveau personnage.
func (e *Engine) SetEconomy(l *economy.Ledger, startMoney int) {
	e.ledger, e.startMoney = l, startMoney
}

// SetPlacementRules remplace les règles de pose par type de propriété.
func (e *Engine) SetPlacementRules(rules map[string][]string) {
	if len(rules) > 0 {
		e.placement = rules
	}
}

// ensureMoney donne l'argent de départ une seule fois par personnage.
func (e *Engine) ensureMoney(ctx *sim.Context, id ecs.EntityID) {
	if e.ledger == nil || e.startMoney <= 0 {
		return
	}
	mem := core.MemoryOf(ctx.World, id)
	if mem.Switch("_argent_depart") {
		return
	}
	if err := e.ledger.Mint(ctx, id, e.startMoney, "argent de départ"); err == nil {
		mem.SetSwitch("_argent_depart", true)
	}
}

// InitProperties crée une entité par objet « propriete » des cartes (au
// démarrage). Un bien déjà connu garde son propriétaire et son locataire ;
// son nom, son type et sa carte intérieure suivent la carte.
func (e *Engine) InitProperties(w *ecs.World, day int64) {
	defer e.regularize(w, day)
	known := map[string]ecs.EntityID{}
	ecs.Each(w, func(id ecs.EntityID, p *core.Propriete) { known[fmt.Sprintf("%s#%d", p.Carte, p.Objet)] = id })
	for _, name := range e.atlas.Names() {
		m, _ := e.atlas.Get(name)
		for _, o := range m.ObjectsOf(tilemap.ClassProperty) {
			key := fmt.Sprintf("%s#%d", m.Name, o.ID)
			desc := core.Propriete{Carte: m.Name, Objet: o.ID, Nom: o.Name, Type: o.Str("type"), Interieur: o.Str("carte_interieure")}
			if id, ok := known[key]; ok {
				*ecs.Get[core.Propriete](w, id) = desc
				delete(known, key)
				continue
			}
			id := w.NewEntity()
			ecs.Add(w, id, desc)
			ecs.Add(w, id, core.Nom{Valeur: o.Name})
			ecs.Add(w, id, core.Titre{Prix: o.Int("prix"), Loyer: o.Int("loyer")})
		}
	}
	for key := range known {
		e.log.Warn("propriété absente des cartes (conservée)", "propriete", key)
	}
}

// propertyObject retrouve l'objet Tiled d'un bien.
func (e *Engine) propertyObject(p *core.Propriete) *tilemap.Object {
	m, ok := e.atlas.Get(p.Carte)
	if !ok {
		return nil
	}
	for _, o := range m.ObjectsOf(tilemap.ClassProperty) {
		if o.ID == p.Objet {
			return o
		}
	}
	return nil
}

// PropertyAt renvoie le bien qui contient la case (0 s'il n'y en a pas) :
// zone du bien, ou n'importe quelle case de sa carte intérieure.
func (e *Engine) PropertyAt(w *ecs.World, carte string, c tilemap.Cell) ecs.EntityID {
	var found ecs.EntityID
	ecs.Each(w, func(id ecs.EntityID, p *core.Propriete) {
		if found != 0 {
			return
		}
		if p.Interieur == carte {
			found = id
			return
		}
		if p.Carte == carte {
			if o := e.propertyObject(p); o != nil && slices.Contains(o.Cells, c) {
				found = id
			}
		}
	})
	return found
}

// hasRights : le personnage est propriétaire ou locataire du bien.
func hasRights(w *ecs.World, player, prop ecs.EntityID) bool {
	t := ecs.Get[core.Titre](w, prop)
	return t != nil && player != 0 && (t.Proprietaire == player || t.Locataire == player)
}

// propertyActions : actions sur les biens où se trouve le personnage (ou
// qu'il touche), et sur les objets posés à portée.
func (e *Engine) propertyActions(w *ecs.World, id ecs.EntityID, pos *core.Position) []protocol.Action {
	var list []protocol.Action
	here := pos.Cell()
	ecs.Each2(w, func(pid ecs.EntityID, p *core.Propriete, t *core.Titre) {
		inside := p.Interieur == pos.Carte
		if !inside && p.Carte == pos.Carte {
			if o := e.propertyObject(p); o != nil && near(o, here) {
				inside = true
			}
		}
		if !inside {
			return
		}
		target := "propriete:" + strconv.FormatUint(uint64(pid), 10)
		list = append(list, protocol.Action{ID: ActionConsult, Libelle: "Consulter « " + p.Nom + " »", Cible: target})
		if e.viaNotary {
			return // achat, location et résiliation chez le notaire
		}
		if t.Proprietaire == 0 && t.Locataire == 0 {
			if t.Prix > 0 {
				list = append(list, protocol.Action{ID: ActionBuy, Libelle: fmt.Sprintf("Acheter « %s » (%d pièces)", p.Nom, t.Prix), Cible: target})
			}
			if t.Loyer > 0 {
				list = append(list, protocol.Action{ID: ActionRent, Libelle: fmt.Sprintf("Louer « %s » (%d pièces/jour)", p.Nom, t.Loyer), Cible: target})
			}
		}
		if t.Locataire == id {
			list = append(list, protocol.Action{ID: ActionLeave, Libelle: "Rendre « " + p.Nom + " »", Cible: target})
		}
	})
	ecs.Each2(w, func(oid ecs.EntityID, op *core.ObjetPose, opos *core.Position) {
		c := opos.Cell()
		if opos.Carte != pos.Carte || max(abs(c.X-here.X), abs(c.Y-here.Y)) > 1 {
			return
		}
		if op.PosePar != id && !hasRights(w, id, op.Propriete) {
			return
		}
		list = append(list, protocol.Action{ID: ActionPickUp, Libelle: "Ramasser « " + core.NameOf(w, oid) + " »",
			Cible: "entite:" + strconv.FormatUint(uint64(oid), 10)})
	})
	return list
}

func parseEntity(target, prefix string) ecs.EntityID {
	n, _ := strconv.ParseUint(strings.TrimPrefix(target, prefix), 10, 64)
	return ecs.EntityID(n)
}

// propertyAct exécute une action sur un bien ou un objet posé (déjà
// vérifiée comme disponible). Renvoie faux si l'action ne la concerne pas.
func (e *Engine) propertyAct(ctx *sim.Context, id ecs.EntityID, action, target string) bool {
	w := ctx.World
	switch action {
	case ActionConsult:
		pid := parseEntity(target, "propriete:")
		e.say(ctx, id, e.describeProperty(w, pid))
	case ActionBuy:
		pid := parseEntity(target, "propriete:")
		p, t := ecs.Get[core.Propriete](w, pid), ecs.Get[core.Titre](w, pid)
		e.confirm(ctx, id, fmt.Sprintf("Acheter « %s » à la commune pour %d pièces ? Vous avez %d pièces.",
			p.Nom, t.Prix, economy.Balance(w, id)), "core.acheter", pid)
	case ActionRent:
		pid := parseEntity(target, "propriete:")
		p, t := ecs.Get[core.Propriete](w, pid), ecs.Get[core.Titre](w, pid)
		e.confirm(ctx, id, fmt.Sprintf("Louer « %s » pour %d pièces par jour ? Le premier jour est payé maintenant, puis le loyer est prélevé chaque matin à minuit. Vous avez %d pièces.",
			p.Nom, t.Loyer, economy.Balance(w, id)), "core.louer", pid)
	case ActionLeave:
		pid := parseEntity(target, "propriete:")
		p := ecs.Get[core.Propriete](w, pid)
		e.confirm(ctx, id, fmt.Sprintf("Rendre « %s » ? Vos objets posés reviendront dans votre sac (s'il y a la place).", p.Nom), "core.rendre", pid)
	case ActionPickUp:
		e.pickUp(ctx, id, parseEntity(target, "entite:"))
	default:
		return false
	}
	return true
}

// say affiche un message au joueur (sous forme de dialogue).
func (e *Engine) say(ctx *sim.Context, id ecs.EntityID, text string) {
	e.start(ctx, id, &events.Event{Name: "message", Commandes: []events.Command{{Message: text}}}, 0)
}

// confirm pose une question Oui / Non ; Oui exécute la commande interne.
func (e *Engine) confirm(ctx *sim.Context, id ecs.EntityID, question, command string, prop ecs.EntityID) {
	e.start(ctx, id, &events.Event{Name: command, Commandes: []events.Command{{
		Choix: question,
		Options: []events.Option{
			{Texte: "Oui", Commandes: []events.Command{{Lua: command, Args: map[string]any{"propriete": float64(prop)}}}},
			{Texte: "Non"},
		},
	}}}, 0)
}

func (e *Engine) describeProperty(w *ecs.World, pid ecs.EntityID) string {
	p, t := ecs.Get[core.Propriete](w, pid), ecs.Get[core.Titre](w, pid)
	if p == nil || t == nil {
		return "Ce bien n'existe plus."
	}
	owner := "la commune"
	if t.Proprietaire != 0 {
		owner = core.NameOf(w, t.Proprietaire)
	}
	s := fmt.Sprintf("« %s » : %s. Propriétaire : %s.", p.Nom, propertyLabels[p.Type], owner)
	if t.Locataire != 0 {
		s += fmt.Sprintf(" Loué à %s (%d pièces/jour).", core.NameOf(w, t.Locataire), t.Loyer)
	} else if t.Proprietaire == 0 {
		if t.Prix > 0 {
			s += fmt.Sprintf(" À vendre : %d pièces.", t.Prix)
		}
		if t.Loyer > 0 {
			s += fmt.Sprintf(" À louer : %d pièces par jour.", t.Loyer)
		}
	}
	if t.Proprietaire != 0 && t.Locataire == 0 && t.OffreLocation {
		s += fmt.Sprintf(" Proposé à la location : %d pièces par jour.", t.Loyer)
	}
	if e.viaNotary {
		s += " Pour acheter, louer ou mettre en location, adressez-vous au notaire."
	}
	tags := e.placement[p.Type]
	if slices.Contains(tags, "*") {
		s += " On peut y poser tout objet posable."
	} else if len(tags) > 0 {
		s += " On peut y poser : " + strings.Join(tags, ", ") + "."
	}
	return s
}

// coreCommand : commandes internes lancées par les confirmations.
func (e *Engine) coreCommand(ctx *sim.Context, id ecs.EntityID, name string, args map[string]any) (string, error) {
	if text, ok := e.notaryCommand(ctx, id, name, args); ok {
		return text, nil
	}
	w := ctx.World
	n, _ := args["propriete"].(float64)
	pid := ecs.EntityID(n)
	p, t := ecs.Get[core.Propriete](w, pid), ecs.Get[core.Titre](w, pid)
	if p == nil || t == nil {
		return "", errors.New("propriété inconnue")
	}
	if e.ledger == nil {
		return "La monnaie n'est pas active sur ce serveur.", nil
	}
	switch name {
	case "core.acheter":
		if t.Proprietaire != 0 || t.Locataire != 0 || t.Prix <= 0 {
			return "Ce bien n'est plus à vendre.", nil
		}
		if err := e.ledger.Burn(ctx, id, t.Prix, "achat de « "+p.Nom+" » à la commune"); err != nil {
			return fmt.Sprintf("Vous n'avez pas assez d'argent : il faut %d pièces, vous en avez %d.", t.Prix, economy.Balance(w, id)), nil
		}
		price := t.Prix
		t.Proprietaire, t.Prix, t.Loyer, t.OffreLocation = id, 0, 0, false
		num := e.issue(ctx, core.Document{Type: core.DocDeed, Propriete: pid, ProprieteNom: p.Nom,
			Proprietaire: id, ProprietaireNom: core.NameOf(w, id), Prix: price, Emetteur: notaryName(w)}, id)
		e.publish(ctx, EventPropertyBought, bus.Data{"entite": uint64(id), "propriete": p.Nom, "prix": price})
		return fmt.Sprintf("Vous êtes maintenant propriétaire de « %s » (acte n° %d). Vous pouvez y poser vos objets.", p.Nom, num), nil
	case "core.louer":
		// À louer : bien de la commune avec un loyer, ou bien d'un joueur
		// qui l'a proposé (pas à lui-même).
		available := t.Locataire == 0 && t.Loyer > 0 &&
			(t.Proprietaire == 0 || (t.OffreLocation && t.Proprietaire != id))
		if !available {
			return "Ce bien n'est plus à louer.", nil
		}
		owner := t.Proprietaire
		deposit, days := 0, 0
		if owner != 0 { // conditions fixées par un bailleur joueur
			deposit, days = t.Caution, t.DureeBail
		}
		if economy.Balance(w, id) < t.Loyer+deposit {
			return fmt.Sprintf("Vous n'avez pas assez d'argent : il faut %d pièces (premier loyer et caution), vous en avez %d.", t.Loyer+deposit, economy.Balance(w, id)), nil
		}
		if err := e.ledger.Transfer(ctx, id, owner, t.Loyer, fmt.Sprintf("loyer de « %s », jour %d", p.Nom, ctx.Clock.Day())); err != nil {
			return fmt.Sprintf("Vous n'avez pas assez d'argent : il faut %d pièces, vous en avez %d.", t.Loyer, economy.Balance(w, id)), nil
		}
		if err := e.takeDeposit(ctx, id, deposit, p.Nom); err != nil {
			e.log.Error("caution non prélevée", "propriete", p.Nom, "erreur", err)
			deposit = 0
		}
		t.Locataire, t.PayeJusquau, t.OffreLocation, t.CautionVersee = id, ctx.Clock.Day(), false, deposit
		t.FinBail = 0
		if days > 0 {
			t.FinBail = ctx.Clock.Day() + int64(days) - 1
		}
		num := e.issue(ctx, core.Document{Type: core.DocLease, Propriete: pid, ProprieteNom: p.Nom,
			Proprietaire: owner, ProprietaireNom: ownerName(w, owner), Locataire: id, LocataireNom: core.NameOf(w, id),
			Loyer: t.Loyer, FinPrevue: t.FinBail, Caution: deposit, Emetteur: notaryName(w)}, id, owner)
		if owner != 0 {
			e.notify(owner, fmt.Sprintf("%s loue « %s » : %d pièces reçues.", core.NameOf(w, id), p.Nom, t.Loyer))
		}
		e.publish(ctx, EventPropertyRented, bus.Data{"entite": uint64(id), "propriete": p.Nom, "loyer": t.Loyer})
		msg := fmt.Sprintf("Bail n° %d signé : vous louez « %s » à %s. Le loyer de %d pièces sera prélevé chaque jour à minuit.",
			num, p.Nom, ownerName(w, owner), t.Loyer)
		if t.FinBail > 0 {
			msg += fmt.Sprintf(" Le bail prend fin après le jour %d.", t.FinBail)
		}
		if deposit > 0 {
			msg += fmt.Sprintf(" Caution de %d pièces déposée chez le notaire, rendue à la fin du bail.", deposit)
		}
		return msg, nil
	case "core.rendre":
		if t.Locataire != id {
			return "Vous ne louez pas ce bien.", nil
		}
		back, left := e.endLease(ctx, pid, "rendu")
		msg := fmt.Sprintf("Vous avez rendu « %s ».", p.Nom)
		if back > 0 {
			msg += fmt.Sprintf(" %d objet(s) sont revenus dans votre sac.", back)
		}
		if left > 0 {
			msg += fmt.Sprintf(" %d objet(s) sont restés sur place (sac plein).", left)
		}
		return msg, nil
	}
	return "", fmt.Errorf("commande interne %q inconnue", name)
}

// endLease termine une location : les objets posés par le locataire
// reviennent dans son sac s'il y a la place. Renvoie combien sont revenus
// et combien sont restés.
func (e *Engine) endLease(ctx *sim.Context, pid ecs.EntityID, reason string) (back, left int) {
	w := ctx.World
	t, p := ecs.Get[core.Titre](w, pid), ecs.Get[core.Propriete](w, pid)
	tenant := t.Locataire
	t.Locataire, t.PayeJusquau, t.FinBail = 0, 0, 0
	if t.Proprietaire != 0 {
		// Bien d'un joueur : il devra refaire une offre (un bien de la
		// commune reste à louer au même prix).
		t.OffreLocation = false
	}
	if doc := leaseInForce(w, pid); doc != 0 {
		d := ecs.Get[core.Document](w, doc)
		d.Statut, d.FinJour, d.Motif = core.DocCancelled, ctx.Clock.Day(), reason
	}
	back, left = e.evict(ctx, pid, tenant)
	e.settleDeposit(ctx, pid, t, tenant, reason)
	ctx.RequestSave()
	e.publish(ctx, EventLeaseEnded, bus.Data{"entite": uint64(tenant), "propriete": p.Nom, "raison": reason})
	return back, left
}

// evict : les objets posés, cultures et animaux de « who » sur le bien lui
// reviennent s'il y a la place (fin de location, vente).
func (e *Engine) evict(ctx *sim.Context, pid, who ecs.EntityID) (back, left int) {
	w := ctx.World
	var placed []ecs.EntityID
	ecs.Each(w, func(oid ecs.EntityID, op *core.ObjetPose) {
		if op.Propriete == pid && op.PosePar == who {
			placed = append(placed, oid)
		}
	})
	bag := ecs.Get[core.Inventaire](w, who)
	for _, oid := range placed {
		op := ecs.Get[core.ObjetPose](w, oid)
		if b := ecs.Get[core.Boutique](w, oid); b != nil && len(b.Articles) > 0 {
			// Étal garni : tout revient (articles compris) ou rien.
			gifts := []core.Pile{{Objet: op.Objet, Quantite: 1}}
			for _, a := range b.Articles {
				gifts = append(gifts, core.Pile{Objet: a.Objet, Quantite: a.Quantite, Ref: a.Ref})
			}
			trial := core.Inventaire{}
			if bag != nil {
				trial.Cases = slices.Clone(bag.Cases)
			}
			ok := bag != nil
			for _, g := range gifts {
				ok = ok && e.addPile(&trial, g)
			}
			if ok {
				bag.Cases = trial.Cases
				w.Destroy(oid)
				back++
			} else {
				left++
			}
			continue
		}
		if bag != nil && e.catalog().Add(bag, op.Objet, 1) == 0 {
			w.Destroy(oid)
			back++
		} else {
			left++
		}
	}
	b, l := e.releaseFarm(w, pid, who, bag)
	return back + b, left + l
}

// RentSystem prélève les loyers à chaque nouveau jour ; un locataire qui ne
// peut plus payer perd la location.
func (e *Engine) RentSystem() sim.System {
	return sim.SystemFunc{SystemName: "jeu.loyers", Fn: func(ctx *sim.Context) {
		if !ctx.Step.NewDay || e.ledger == nil {
			return
		}
		w := ctx.World
		day := ctx.Clock.Day()
		var leases []ecs.EntityID
		ecs.Each(w, func(pid ecs.EntityID, t *core.Titre) {
			if t.Locataire != 0 && t.PayeJusquau < day {
				leases = append(leases, pid)
			}
		})
		for _, pid := range leases {
			t, p := ecs.Get[core.Titre](w, pid), ecs.Get[core.Propriete](w, pid)
			tenant := t.Locataire
			if !w.Alive(tenant) {
				e.endLease(ctx, pid, "locataire disparu")
				continue
			}
			if t.FinBail > 0 && day > t.FinBail {
				owner := t.Proprietaire
				e.endLease(ctx, pid, reasonTerm)
				e.notify(tenant, fmt.Sprintf("Votre bail de « %s » est arrivé à son terme.", p.Nom))
				e.notify(owner, fmt.Sprintf("Le bail de « %s » est arrivé à son terme.", p.Nom))
				continue
			}
			err := e.ledger.Transfer(ctx, tenant, t.Proprietaire, t.Loyer, fmt.Sprintf("loyer de « %s », jour %d", p.Nom, day))
			if err != nil {
				e.endLease(ctx, pid, reasonUnpaid)
				e.notify(tenant, fmt.Sprintf("Loyer impayé : vous perdez la location de « %s ».", p.Nom))
				continue
			}
			t.PayeJusquau = day
			e.notify(tenant, fmt.Sprintf("Loyer de « %s » payé : %d pièces.", p.Nom, t.Loyer))
			if t.Proprietaire != 0 {
				e.notify(t.Proprietaire, fmt.Sprintf("Loyer de « %s » reçu : %d pièces.", p.Nom, t.Loyer))
			}
		}
	}}
}

// notify envoie une notification si le joueur est en jeu.
func (e *Engine) notify(id ecs.EntityID, text string) {
	if p := e.players[id]; p != nil {
		p.out.Send(protocol.Notification{Type: protocol.TypeNotification, Texte: text})
	}
}

// --- Poser et ramasser ---

// allowed : l'objet peut être posé sur ce type de propriété.
func (e *Engine) allowed(d *items.Def, propType string) bool {
	tags := e.placement[propType]
	if slices.Contains(tags, "*") {
		return true
	}
	return slices.ContainsFunc(d.Tags, func(t string) bool { return slices.Contains(tags, t) })
}

// place pose l'objet de la case slot du sac sur la case (x, y).
func (e *Engine) place(ctx *sim.Context, id ecs.EntityID, slot, x, y int) error {
	w := ctx.World
	bag := ecs.Get[core.Inventaire](w, id)
	pos := ecs.Get[core.Position](w, id)
	if bag == nil || pos == nil || slot < 0 || slot >= len(bag.Cases) || bag.Cases[slot].Vide() {
		return errors.New("case vide")
	}
	d, ok := e.catalog().Get(bag.Cases[slot].Objet)
	if !ok || !d.Posable {
		return errors.New("cet objet ne se pose pas")
	}
	m, ok := e.atlas.Get(pos.Carte)
	if !ok {
		return errors.New("carte inconnue")
	}
	c := tilemap.Cell{X: x, Y: y}
	here := pos.Cell()
	if max(abs(c.X-here.X), abs(c.Y-here.Y)) > 1 {
		return errors.New("trop loin : posez l'objet sur une case voisine")
	}
	if !m.Walkable(c) {
		return errors.New("on ne peut rien poser ici")
	}
	pid := e.PropertyAt(w, pos.Carte, c)
	if pid == 0 {
		return errors.New("vous ne pouvez poser des objets que sur une propriété")
	}
	if !hasRights(w, id, pid) {
		return errors.New("ce n'est ni votre propriété ni votre location")
	}
	prop := ecs.Get[core.Propriete](w, pid)
	if !e.allowed(d, prop.Type) {
		return fmt.Errorf("« %s » ne se pose pas sur un %s", d.Nom, propertyLabels[prop.Type])
	}
	if cellTaken(w, pos.Carte, c) {
		return errors.New("il y a déjà un objet sur cette case")
	}
	bag.Cases[slot].Quantite--
	if bag.Cases[slot].Quantite == 0 {
		bag.Cases[slot] = core.Pile{}
	}
	if e.plantOrInstall(ctx, id, pid, d, pos.Carte, c) {
		ctx.RequestSave()
		return nil
	}
	oid := w.NewEntity()
	ecs.Add(w, oid, core.At(pos.Carte, c))
	ecs.Add(w, oid, core.ObjetPose{Objet: d.ID, PosePar: id, Propriete: pid})
	ecs.Add(w, oid, core.Nom{Valeur: d.Nom})
	ecs.Add(w, oid, core.Apparence{Sprite: "objet:" + d.ID})
	if d.HasTag("commerce") {
		ecs.Add(w, oid, core.Boutique{}) // étal : on y met des articles en vente
	}
	ctx.RequestSave()
	e.publish(ctx, EventItemPlaced, bus.Data{"entite": uint64(id), "objet": d.ID, "propriete": prop.Nom})
	return nil
}

// pickUp ramasse un objet posé (droits vérifiés par la liste d'actions).
func (e *Engine) pickUp(ctx *sim.Context, id, oid ecs.EntityID) {
	w := ctx.World
	op := ecs.Get[core.ObjetPose](w, oid)
	bag := ecs.Get[core.Inventaire](w, id)
	if op == nil || bag == nil {
		return
	}
	if b := ecs.Get[core.Boutique](w, oid); b != nil && len(b.Articles) > 0 {
		e.notify(id, "Retirez d'abord les articles de l'étal.")
		return
	}
	if e.catalog().Add(bag, op.Objet, 1) > 0 {
		e.notify(id, "Votre sac est plein.")
		return
	}
	objet, prop := op.Objet, core.NameOf(w, op.Propriete)
	w.Destroy(oid)
	ctx.RequestSave()
	e.publish(ctx, EventItemPickedUp, bus.Data{"entite": uint64(id), "objet": objet, "propriete": prop})
}

// ownedProperties : biens dont le personnage est propriétaire ou locataire.
func ownedProperties(w *ecs.World, id ecs.EntityID) []protocol.Bien {
	list := []protocol.Bien{}
	ecs.Each2(w, func(_ ecs.EntityID, p *core.Propriete, t *core.Titre) {
		switch id {
		case t.Proprietaire:
			list = append(list, protocol.Bien{Nom: p.Nom, Type: p.Type, Role: "propriétaire"})
		case t.Locataire:
			list = append(list, protocol.Bien{Nom: p.Nom, Type: p.Type, Role: "locataire", Loyer: t.Loyer})
		}
	})
	return list
}
