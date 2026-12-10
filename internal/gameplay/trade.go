package gameplay

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strconv"

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/bus"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/core"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/economy"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/ecs"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/items"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/protocol"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/sim"
)

// ActionTrade : proposer un échange à un joueur proche.
const ActionTrade = "echanger"

// EventTraded : échange conclu {a, b}.
const EventTraded = "echange_conclu"

// docRefusal : un acte ne change pas de mains (le registre fait foi).
const docRefusal = "un document officiel ne s'échange ni ne se vend : le registre du notaire fait foi"

const (
	tradeRange   = 3.0  // cases entre les deux joueurs
	tradeTimeout = 30.0 // secondes pour répondre à une demande
)

// trade : un échange entre deux joueurs. a l'a proposé à b.
type trade struct {
	a, b     ecs.EntityID
	open     bool    // b a accepté
	wait     float64 // secondes restantes pour répondre
	offers   map[ecs.EntityID]*offer
	closedBy string // raison de fermeture (envoyée puis l'échange disparaît)
}

type offer struct {
	piles []core.Pile
	money int
	ok    bool
}

func (t *trade) other(id ecs.EntityID) ecs.EntityID {
	if id == t.a {
		return t.b
	}
	return t.a
}

func (e *Engine) tradeOf(id ecs.EntityID) *trade {
	for _, t := range e.trades {
		if t.a == id || t.b == id {
			return t
		}
	}
	return nil
}

// tradeActions : « Échanger avec » les joueurs proches.
func (e *Engine) tradeActions(w *ecs.World, id ecs.EntityID, pos *core.Position) []protocol.Action {
	var list []protocol.Action
	for _, other := range sortedPlayers(e.players) {
		op := ecs.Get[core.Position](w, other)
		if other == id || op == nil || op.Carte != pos.Carte || math.Hypot(op.X-pos.X, op.Y-pos.Y) > entityRange {
			continue
		}
		list = append(list, protocol.Action{ID: ActionTrade, Libelle: "Échanger avec " + core.NameOf(w, other),
			Cible: "entite:" + strconv.FormatUint(uint64(other), 10)})
	}
	return list
}

func (e *Engine) closeTrade(t *trade, reason string) {
	t.closedBy = reason
	e.trades = slices.DeleteFunc(e.trades, func(x *trade) bool { return x == t })
	for _, id := range []ecs.EntityID{t.a, t.b} {
		if p := e.players[id]; p != nil {
			p.lastTrade = ""
			p.out.Send(protocol.Echange{Type: protocol.TypeEchange, Etat: "ferme", Raison: reason,
				Mien: protocol.Offre{Objets: []protocol.Pile{}}, Sien: protocol.Offre{Objets: []protocol.Pile{}}})
		}
	}
}

func near3(w *ecs.World, a, b ecs.EntityID) bool {
	pa, pb := ecs.Get[core.Position](w, a), ecs.Get[core.Position](w, b)
	return pa != nil && pb != nil && pa.Carte == pb.Carte && math.Hypot(pa.X-pb.X, pa.Y-pb.Y) <= tradeRange
}

// countPile : exemplaires de l'objet (et de la référence) dans le sac.
func countPile(inv *core.Inventaire, objet string, ref uint64) int {
	n := 0
	for _, p := range inv.Cases {
		if p.Objet == objet && p.Ref == ref && !p.Vide() {
			n += p.Quantite
		}
	}
	return n
}

// removePile retire des exemplaires (tout ou rien), référence comprise.
func removePile(inv *core.Inventaire, objet string, ref uint64, qty int) bool {
	if ref == 0 {
		if countPile(inv, objet, 0) < qty {
			return false
		}
		for i := len(inv.Cases) - 1; i >= 0 && qty > 0; i-- {
			p := &inv.Cases[i]
			if p.Objet != objet || p.Ref != 0 {
				continue
			}
			k := min(qty, p.Quantite)
			p.Quantite -= k
			qty -= k
			if p.Quantite == 0 {
				*p = core.Pile{}
			}
		}
		return true
	}
	for i := range inv.Cases {
		if inv.Cases[i].Objet == objet && inv.Cases[i].Ref == ref {
			inv.Cases[i] = core.Pile{}
			return true
		}
	}
	return false
}

// addPile ajoute des exemplaires (tout ou rien), référence comprise.
func (e *Engine) addPile(inv *core.Inventaire, p core.Pile) bool {
	if p.Ref != 0 {
		return items.AddRef(inv, p.Objet, p.Ref)
	}
	if e.catalog().Room(inv, p.Objet) < p.Quantite {
		return false
	}
	e.catalog().Add(inv, p.Objet, p.Quantite)
	return true
}

// TradeOp : une opération d'échange demandée par le joueur.
func (e *Engine) TradeOp(ctx *sim.Context, id ecs.EntityID, m protocol.ClientMessage) {
	w := ctx.World
	p := e.players[id]
	if p == nil {
		return
	}
	refuse := func(msg string) { p.out.Send(protocol.Erreur{Type: protocol.TypeErreur, Message: msg}) }
	t := e.tradeOf(id)
	if m.Operation == "proposer" {
		other := parseEntity(m.Cible, "entite:")
		switch {
		case t != nil:
			refuse("vous avez déjà un échange en cours")
		case other == id || e.players[other] == nil || !near3(w, id, other):
			refuse("ce joueur n'est pas à côté de vous")
		case e.tradeOf(other) != nil:
			refuse(core.NameOf(w, other) + " est déjà en train d'échanger")
		default:
			e.trades = append(e.trades, &trade{a: id, b: other, wait: tradeTimeout,
				offers: map[ecs.EntityID]*offer{id: {}, other: {}}})
		}
		return
	}
	if t == nil {
		refuse("aucun échange en cours")
		return
	}
	mine := t.offers[id]
	bag := ecs.Get[core.Inventaire](w, id)
	unvalidate := func() {
		for _, o := range t.offers {
			o.ok = false
		}
	}
	switch m.Operation {
	case "accepter":
		if id == t.b && !t.open {
			t.open = true
		}
	case "refuser", "annuler":
		e.closeTrade(t, core.NameOf(w, id)+" a annulé l'échange")
	case "offrir":
		if !t.open || bag == nil || m.Case < 0 || m.Case >= len(bag.Cases) || bag.Cases[m.Case].Vide() {
			refuse("case vide")
			return
		}
		src := bag.Cases[m.Case]
		if src.Ref != 0 {
			refuse(docRefusal)
			return
		}
		qty := m.Quantite
		if qty <= 0 || src.Ref != 0 {
			qty = src.Quantite
		}
		offered := 0
		for _, o := range mine.piles {
			if o.Objet == src.Objet && o.Ref == src.Ref {
				offered += o.Quantite
			}
		}
		if src.Ref != 0 && offered > 0 {
			return // ce document est déjà proposé
		}
		qty = min(qty, countPile(bag, src.Objet, src.Ref)-offered)
		if qty <= 0 {
			return
		}
		if i := slices.IndexFunc(mine.piles, func(o core.Pile) bool { return o.Objet == src.Objet && o.Ref == src.Ref }); i >= 0 {
			mine.piles[i].Quantite += qty
		} else {
			mine.piles = append(mine.piles, core.Pile{Objet: src.Objet, Quantite: qty, Ref: src.Ref})
		}
		unvalidate()
	case "retirer":
		if m.Article >= 0 && m.Article < len(mine.piles) {
			mine.piles = slices.Delete(mine.piles, m.Article, m.Article+1)
			unvalidate()
		}
	case "argent":
		if m.Montant < 0 || m.Montant > economy.Balance(w, id) {
			refuse("montant impossible")
			return
		}
		mine.money = m.Montant
		unvalidate()
	case "valider":
		if !t.open {
			return
		}
		mine.ok = true
		if t.offers[t.other(id)].ok {
			e.conclude(ctx, t)
		}
	default:
		refuse("opération inconnue")
	}
}

// conclude réalise l'échange, tout ou rien.
func (e *Engine) conclude(ctx *sim.Context, t *trade) {
	w := ctx.World
	ia, ib := ecs.Get[core.Inventaire](w, t.a), ecs.Get[core.Inventaire](w, t.b)
	oa, ob := t.offers[t.a], t.offers[t.b]
	fail := func(msg string) {
		oa.ok, ob.ok = false, false
		e.notify(t.a, msg)
		e.notify(t.b, msg)
	}
	if ia == nil || ib == nil {
		e.closeTrade(t, "échange impossible")
		return
	}
	if economy.Balance(w, t.a) < oa.money || economy.Balance(w, t.b) < ob.money {
		fail("Échange refusé : il manque de l'argent.")
		return
	}
	na := &core.Inventaire{Cases: slices.Clone(ia.Cases)}
	nb := &core.Inventaire{Cases: slices.Clone(ib.Cases)}
	for _, x := range []struct {
		from *core.Inventaire
		o    *offer
	}{{na, oa}, {nb, ob}} {
		for _, pl := range x.o.piles {
			if !removePile(x.from, pl.Objet, pl.Ref, pl.Quantite) {
				fail("Échange refusé : un objet proposé n'est plus dans le sac.")
				return
			}
		}
	}
	for _, pl := range oa.piles {
		if !e.addPile(nb, pl) {
			fail("Échange refusé : le sac de " + core.NameOf(w, t.b) + " est trop plein.")
			return
		}
	}
	for _, pl := range ob.piles {
		if !e.addPile(na, pl) {
			fail("Échange refusé : le sac de " + core.NameOf(w, t.a) + " est trop plein.")
			return
		}
	}
	ia.Cases, ib.Cases = na.Cases, nb.Cases
	if e.ledger != nil {
		if oa.money > 0 {
			_ = e.ledger.Transfer(ctx, t.a, t.b, oa.money, "échange avec "+core.NameOf(w, t.b))
		}
		if ob.money > 0 {
			_ = e.ledger.Transfer(ctx, t.b, t.a, ob.money, "échange avec "+core.NameOf(w, t.a))
		}
	}
	ctx.RequestSave()
	e.publish(ctx, EventTraded, bus.Data{"a": uint64(t.a), "b": uint64(t.b)})
	e.closeTrade(t, "Échange conclu.")
}

// tradeTick : demandes expirées, joueurs partis ou éloignés, état envoyé.
func (e *Engine) tradeTick(ctx *sim.Context) {
	w := ctx.World
	for _, t := range slices.Clone(e.trades) {
		switch {
		case e.players[t.a] == nil || e.players[t.b] == nil:
			e.closeTrade(t, "l'autre joueur est parti")
			continue
		case !near3(w, t.a, t.b):
			e.closeTrade(t, "vous êtes trop loin l'un de l'autre")
			continue
		case !t.open:
			if t.wait -= ctx.Step.RealSeconds; t.wait <= 0 {
				e.closeTrade(t, core.NameOf(w, t.b)+" n'a pas répondu")
				continue
			}
		}
		for _, id := range []ecs.EntityID{t.a, t.b} {
			e.sendTrade(w, id, t)
		}
	}
}

func offerMsg(o *offer) protocol.Offre {
	m := protocol.Offre{Objets: []protocol.Pile{}, Argent: o.money, Valide: o.ok}
	for _, p := range o.piles {
		m.Objets = append(m.Objets, protocol.Pile{Objet: p.Objet, Quantite: p.Quantite, Ref: p.Ref})
	}
	return m
}

func (e *Engine) sendTrade(w *ecs.World, id ecs.EntityID, t *trade) {
	p := e.players[id]
	other := t.other(id)
	etat := "ouvert"
	if !t.open {
		etat = "attente"
		if id == t.b {
			etat = "demande"
		}
	}
	msg := protocol.Echange{Type: protocol.TypeEchange, Etat: etat,
		Autre: protocol.Partie{ID: uint64(other), Nom: core.NameOf(w, other)},
		Mien:  offerMsg(t.offers[id]), Sien: offerMsg(t.offers[other])}
	if b, _ := json.Marshal(msg); string(b) != p.lastTrade {
		p.lastTrade = string(b)
		p.out.Send(msg)
	}
}

// --- Étals des joueurs ---

// ActionShop : ouvrir un étal (le sien pour le gérer, celui d'un autre
// pour acheter).
const ActionShop = "boutique"

// EventSold : achat sur l'étal d'un joueur {acheteur, vendeur, objet,
// quantite, prix}.
const EventSold = "achat_etal"

func (e *Engine) shopActions(w *ecs.World, id ecs.EntityID, pos *core.Position) []protocol.Action {
	var list []protocol.Action
	here := pos.Cell()
	ecs.Each2(w, func(oid ecs.EntityID, _ *core.Boutique, op *core.Position) {
		c := op.Cell()
		if op.Carte != pos.Carte || max(abs(c.X-here.X), abs(c.Y-here.Y)) > 1 {
			return
		}
		pose := ecs.Get[core.ObjetPose](w, oid)
		if pose == nil {
			return
		}
		label := "Gérer « " + core.NameOf(w, oid) + " »"
		if pose.PosePar != id {
			label = "Voir l'étal de " + core.NameOf(w, pose.PosePar)
		}
		list = append(list, protocol.Action{ID: ActionShop, Libelle: label, Cible: "entite:" + strconv.FormatUint(uint64(oid), 10)})
	})
	return list
}

func (e *Engine) shopInReach(w *ecs.World, id, oid ecs.EntityID) bool {
	pos, op := ecs.Get[core.Position](w, id), ecs.Get[core.Position](w, oid)
	if pos == nil || op == nil || pos.Carte != op.Carte || !ecs.Has[core.Boutique](w, oid) {
		return false
	}
	a, b := pos.Cell(), op.Cell()
	return max(abs(a.X-b.X), abs(a.Y-b.Y)) <= 1
}

func (e *Engine) closeShop(p *player) {
	if p.shop != 0 {
		p.shop, p.lastShop = 0, ""
		p.out.Send(protocol.BoutiqueFermee{Type: protocol.TypeBoutiqueFermee})
	}
}

func (e *Engine) sendShop(w *ecs.World, id ecs.EntityID, p *player) {
	if p.shop == 0 {
		return
	}
	if !e.shopInReach(w, id, p.shop) {
		e.closeShop(p)
		return
	}
	b := ecs.Get[core.Boutique](w, p.shop)
	pose := ecs.Get[core.ObjetPose](w, p.shop)
	msg := protocol.Boutique{Type: protocol.TypeBoutique, Cible: "entite:" + strconv.FormatUint(uint64(p.shop), 10),
		Nom: core.NameOf(w, p.shop), Vendeur: core.NameOf(w, pose.PosePar), Gerant: pose.PosePar == id,
		Articles: []protocol.Article{}}
	for _, a := range b.Articles {
		msg.Articles = append(msg.Articles, protocol.Article{Objet: a.Objet, Quantite: a.Quantite, Prix: a.Prix, Ref: a.Ref})
	}
	if s, _ := json.Marshal(msg); string(s) != p.lastShop {
		p.lastShop = string(s)
		p.out.Send(msg)
	}
}

// ShopOp : une opération sur l'étal ouvert.
func (e *Engine) ShopOp(ctx *sim.Context, id ecs.EntityID, m protocol.ClientMessage) {
	w := ctx.World
	p := e.players[id]
	if p == nil {
		return
	}
	refuse := func(msg string) { p.out.Send(protocol.Erreur{Type: protocol.TypeErreur, Message: msg}) }
	if m.Operation == "fermer" {
		e.closeShop(p)
		return
	}
	oid := p.shop
	if oid == 0 || !e.shopInReach(w, id, oid) {
		refuse("aucun étal ouvert")
		return
	}
	shop := ecs.Get[core.Boutique](w, oid)
	seller := ecs.Get[core.ObjetPose](w, oid).PosePar
	owner := seller == id
	bag := ecs.Get[core.Inventaire](w, id)
	cat := e.catalog()
	article := func() *core.Article {
		if m.Article < 0 || m.Article >= len(shop.Articles) {
			return nil
		}
		return &shop.Articles[m.Article]
	}
	switch {
	case m.Operation == "ajouter" && owner:
		if bag == nil || m.Case < 0 || m.Case >= len(bag.Cases) || bag.Cases[m.Case].Vide() {
			refuse("case vide")
			return
		}
		if m.Prix < 1 {
			refuse("indiquez un prix (au moins 1 pièce)")
			return
		}
		src := bag.Cases[m.Case]
		if src.Ref != 0 {
			refuse(docRefusal)
			return
		}
		qty := m.Quantite
		if qty <= 0 || qty > src.Quantite || src.Ref != 0 {
			qty = src.Quantite
		}
		if !removePile(bag, src.Objet, src.Ref, qty) {
			return
		}
		if i := slices.IndexFunc(shop.Articles, func(a core.Article) bool {
			return a.Objet == src.Objet && a.Ref == 0 && src.Ref == 0 && a.Prix == m.Prix
		}); i >= 0 {
			shop.Articles[i].Quantite += qty
		} else {
			shop.Articles = append(shop.Articles, core.Article{Objet: src.Objet, Quantite: qty, Prix: m.Prix, Ref: src.Ref})
		}
	case m.Operation == "retirer" && owner:
		a := article()
		if a == nil || bag == nil {
			return
		}
		if !e.addPile(bag, core.Pile{Objet: a.Objet, Quantite: a.Quantite, Ref: a.Ref}) {
			e.notify(id, "Votre sac est plein.")
			return
		}
		shop.Articles = slices.Delete(shop.Articles, m.Article, m.Article+1)
	case m.Operation == "prix" && owner:
		if a := article(); a != nil && m.Prix >= 1 {
			a.Prix = m.Prix
		}
	case m.Operation == "acheter" && !owner:
		a := article()
		if a == nil || bag == nil {
			refuse("article introuvable")
			return
		}
		qty := max(m.Quantite, 1)
		if a.Ref != 0 {
			qty = 1
		}
		if qty > a.Quantite {
			refuse("il n'en reste que " + strconv.Itoa(a.Quantite))
			return
		}
		total := qty * a.Prix
		if economy.Balance(w, id) < total {
			e.notify(id, fmt.Sprintf("Il vous faut %d pièces (vous en avez %d).", total, economy.Balance(w, id)))
			return
		}
		trial := &core.Inventaire{Cases: slices.Clone(bag.Cases)}
		if !e.addPile(trial, core.Pile{Objet: a.Objet, Quantite: qty, Ref: a.Ref}) {
			e.notify(id, "Votre sac est plein.")
			return
		}
		name := itemName(cat, a.Objet)
		if e.ledger == nil || e.ledger.Transfer(ctx, id, seller, total, fmt.Sprintf("achat de %d × %s", qty, name)) != nil {
			e.notify(id, "Paiement impossible.")
			return
		}
		bag.Cases = trial.Cases
		objet := a.Objet
		if a.Quantite -= qty; a.Quantite == 0 {
			shop.Articles = slices.Delete(shop.Articles, m.Article, m.Article+1)
		}
		e.notify(id, fmt.Sprintf("Acheté : %d × %s pour %d pièces.", qty, name, total))
		e.notify(seller, fmt.Sprintf("%s vous a acheté %d × %s (%d pièces).", core.NameOf(w, id), qty, name, total))
		e.publish(ctx, EventSold, bus.Data{"acheteur": uint64(id), "vendeur": uint64(seller), "objet": objet, "quantite": qty, "prix": total})
	default:
		refuse("opération impossible sur cet étal")
		return
	}
	ctx.RequestSave()
}
