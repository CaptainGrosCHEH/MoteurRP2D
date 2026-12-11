package gameplay

import (
	"math"
	"strconv"
	"strings"

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/bus"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/clock"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/core"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/ecs"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/items"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/protocol"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/sim"
)

// Besoins des PNJ nommés (faim, fatigue…).

// ActionOffer : offrir à un PNJ un objet qui comble un de ses besoins.
const ActionOffer = "offrir"

// EventNPCNeed : un besoin devient urgent ou est comblé.
const EventNPCNeed = "pnj_besoin" // {pnj, nom, besoin, etat (urgent, comble), par (joueur, 0)}

// needsTick fait monter les besoins d'un PNJ et décide s'il part en
// combler un. Renvoie l'activité et le lieu qui remplacent ceux de
// l'emploi du temps (ok faux : l'emploi du temps s'applique).
func (e *Engine) needsTick(ctx *sim.Context, id ecs.EntityID, p *core.PNJ, def *items.NPCDef, activity string, t *core.Trajet) (string, string, bool) {
	if len(def.Besoins) == 0 {
		p.Besoins, p.Besoin, p.BesoinFin = nil, "", 0
		return "", "", false
	}
	if p.Besoins == nil {
		p.Besoins = map[string]float64{}
	}
	dh := ctx.Step.DeltaHours()
	for i := range def.Besoins {
		n := &def.Besoins[i]
		v := p.Besoins[n.ID] + n.Hausse*dh
		if n.SatisfaitPar != "" && activity == n.SatisfaitPar {
			v = p.Besoins[n.ID] - 100*dh/n.Hours()
		}
		p.Besoins[n.ID] = min(max(v, 0), 100)
	}
	for k := range p.Besoins {
		if def.Need(k) == nil {
			delete(p.Besoins, k)
		}
	}
	if p.Besoin != "" {
		n := def.Need(p.Besoin)
		switch {
		case n == nil || activity == items.ActSleep:
			// Le sommeil passe avant : il y reviendra.
			p.Besoin, p.BesoinFin = "", 0
			t.Chemin = nil
			return "", "", false
		case p.BesoinFin > 0 && ctx.Clock.GameTimeMs() >= p.BesoinFin:
			e.satisfyNeed(ctx, id, p, def, n, 0)
			return "", "", false
		}
		return n.Activity(), n.Lieu, true
	}
	if activity == items.ActSleep {
		return "", "", false
	}
	var best *items.Need
	for i := range def.Besoins {
		n := &def.Besoins[i]
		if p.Besoins[n.ID] >= n.Threshold() && n.SatisfaitPar != activity && (best == nil || p.Besoins[n.ID] > p.Besoins[best.ID]) {
			best = n
		}
	}
	if best == nil {
		return "", "", false
	}
	p.Besoin, p.BesoinFin, p.Pause = best.ID, 0, 0
	t.Chemin = nil
	e.npcSay(ctx.World, id, best.Replique)
	e.publish(ctx, EventNPCNeed, bus.Data{"pnj": def.ID, "nom": def.Nom, "besoin": best.ID, "etat": "urgent", "par": uint64(0)})
	return best.Activity(), best.Lieu, true
}

// arrivedForNeed : le PNJ est arrivé là où il comble son besoin.
func arrivedForNeed(now int64, p *core.PNJ, def *items.NPCDef) {
	if p.Besoin == "" || p.BesoinFin > 0 {
		return
	}
	if n := def.Need(p.Besoin); n != nil {
		p.BesoinFin = now + int64(n.Hours()*float64(clock.MsPerHour))
	}
}

// satisfyNeed comble un besoin (by : joueur qui l'a comblé, 0 : lui-même).
func (e *Engine) satisfyNeed(ctx *sim.Context, id ecs.EntityID, p *core.PNJ, def *items.NPCDef, n *items.Need, by ecs.EntityID) {
	if p.Besoins != nil {
		p.Besoins[n.ID] = 0
	}
	if p.Besoin == n.ID {
		p.Besoin, p.BesoinFin, p.Pause = "", 0, 0
		if t := ecs.Get[core.Trajet](ctx.World, id); t != nil {
			t.Chemin = nil
		}
	}
	if by != 0 {
		merci := n.Merci
		if merci == "" {
			merci = "Merci bien !"
		}
		e.npcSay(ctx.World, id, merci)
	}
	ctx.RequestSave()
	e.publish(ctx, EventNPCNeed, bus.Data{"pnj": def.ID, "nom": def.Nom, "besoin": n.ID, "etat": "comble", "par": uint64(by)})
}

// offerItem : premier objet du sac qui porte ce tag.
func (e *Engine) offerItem(inv *core.Inventaire, tag string) *items.Def {
	if inv == nil {
		return nil
	}
	cat := e.catalog()
	for _, pl := range inv.Cases {
		if pl.Vide() || pl.Ref != 0 {
			continue
		}
		if d, ok := cat.Get(pl.Objet); ok && d.HasTag(tag) {
			return d
		}
	}
	return nil
}

// offerActions : « Offrir … à … » pour les PNJ proches dont un besoin est
// à moitié du seuil au moins, si le joueur a de quoi le combler.
func (e *Engine) offerActions(w *ecs.World, id ecs.EntityID, pos *core.Position) []protocol.Action {
	var list []protocol.Action
	inv := ecs.Get[core.Inventaire](w, id)
	ecs.Each2(w, func(other ecs.EntityID, p *core.PNJ, op *core.Position) {
		if op.Carte != pos.Carte || math.Hypot(op.X-pos.X, op.Y-pos.Y) > entityRange {
			return
		}
		def := e.npcDef(p.Def)
		if def == nil {
			return
		}
		for i := range def.Besoins {
			n := &def.Besoins[i]
			if n.Objet == "" || p.Besoins[n.ID] < n.Threshold()/2 {
				continue
			}
			if d := e.offerItem(inv, n.Objet); d != nil {
				list = append(list, protocol.Action{ID: ActionOffer, Libelle: d.Icone + " Offrir " + d.Nom + " à " + core.NameOf(w, other),
					Cible: "entite:" + strconv.FormatUint(uint64(other), 10) + ":" + n.ID})
			}
		}
	})
	return list
}

// offer : le joueur offre un objet à un PNJ (vérifié : à portée).
func (e *Engine) offer(ctx *sim.Context, id ecs.EntityID, target string) {
	w := ctx.World
	rest, need, ok := strings.Cut(strings.TrimPrefix(target, "entite:"), ":")
	n, err := strconv.ParseUint(rest, 10, 64)
	if !ok || err != nil {
		return
	}
	other := ecs.EntityID(n)
	p, op, pos := ecs.Get[core.PNJ](w, other), ecs.Get[core.Position](w, other), ecs.Get[core.Position](w, id)
	if p == nil || op == nil || pos == nil || op.Carte != pos.Carte || math.Hypot(op.X-pos.X, op.Y-pos.Y) > entityRange {
		return
	}
	def := e.npcDef(p.Def)
	if def == nil {
		return
	}
	nd := def.Need(need)
	if nd == nil || nd.Objet == "" {
		return
	}
	if p.Besoins[nd.ID] < nd.Threshold()/2 {
		e.notify(id, core.NameOf(w, other)+" n'en a pas besoin pour l'instant.")
		return
	}
	inv := ecs.Get[core.Inventaire](w, id)
	d := e.offerItem(inv, nd.Objet)
	if d == nil || !items.Remove(inv, d.ID, 1) {
		e.notify(id, "Vous n'avez rien à lui offrir.")
		return
	}
	e.notify(id, "Vous offrez "+d.Nom+" à "+core.NameOf(w, other)+".")
	e.satisfyNeed(ctx, other, p, def, nd, id)
}

// NPCNeed : niveau d'un besoin d'un PNJ (-1 : pas ce besoin).
func NPCNeed(w *ecs.World, npc ecs.EntityID, need string) float64 {
	p := ecs.Get[core.PNJ](w, npc)
	if p == nil || p.Besoins == nil {
		return -1
	}
	v, ok := p.Besoins[need]
	if !ok {
		return -1
	}
	return v
}
