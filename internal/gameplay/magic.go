package gameplay

import (
	"fmt"
	"math"
	"slices"

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/bus"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/core"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/ecs"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/items"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/protocol"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/sim"
)

// Événements publiés sur le bus.
const (
	EventSpellLearned = "sort_appris" // {entite, sort}
	EventSpellCast    = "sort_lance"  // {entite, sort, cible}
)

func (e *Engine) spell(id string) *items.SpellDef {
	if e.mods == nil {
		return nil
	}
	return e.mods.Spell(id)
}

// learn : le personnage apprend un sort (objet « apprend »).
func (e *Engine) learn(ctx *sim.Context, id ecs.EntityID, spellID string) (string, error) {
	s := e.spell(spellID)
	if s == nil {
		return "", fmt.Errorf("ce savoir vous est incompréhensible")
	}
	g := ecs.Get[core.Grimoire](ctx.World, id)
	if g == nil {
		return "", fmt.Errorf("pas de grimoire")
	}
	if slices.Contains(g.Sorts, s.ID) {
		return "", fmt.Errorf("vous connaissez déjà « %s »", s.Nom)
	}
	if lvl := Level(ctx.World, id); s.Niveau > lvl {
		return "", fmt.Errorf("il faut être niveau %d pour apprendre « %s » (vous êtes niveau %d)", s.Niveau, s.Nom, lvl)
	}
	g.Sorts = append(g.Sorts, s.ID)
	e.publish(ctx, EventSpellLearned, bus.Data{"entite": uint64(id), "sort": s.ID})
	return fmt.Sprintf("nouveau sort : %s %s", s.Icone, s.Nom), nil
}

// restoreMana rend du mana (borné au maximum).
func (e *Engine) restoreMana(w *ecs.World, id ecs.EntityID, amount float64) {
	if m := ecs.Get[core.Mana](w, id); m != nil {
		m.Points = math.Min(math.Max(m.Points+amount, 0), e.Stats(w, id)[items.StatManaMax])
	}
}

// Cast : le joueur lance un sort qu'il connaît.
func (e *Engine) Cast(ctx *sim.Context, id ecs.EntityID, spellID string) {
	w := ctx.World
	p := e.players[id]
	if p == nil || p.run != nil {
		return
	}
	s := e.spell(spellID)
	g := ecs.Get[core.Grimoire](w, id)
	mana := ecs.Get[core.Mana](w, id)
	pos := ecs.Get[core.Position](w, id)
	if s == nil || g == nil || mana == nil || pos == nil || !slices.Contains(g.Sorts, s.ID) {
		p.out.Send(protocol.Erreur{Type: protocol.TypeErreur, Message: "sort inconnu"})
		return
	}
	if p.spellWait[s.ID] > 0 {
		return // encore en recharge (le client l'affiche)
	}
	if mana.Points < float64(s.Mana) {
		e.notify(id, fmt.Sprintf("Pas assez de mana pour « %s » (%d).", s.Nom, s.Mana))
		return
	}
	var target ecs.EntityID
	if s.Cible == items.TargetMonster && p.target != 0 && ecs.Has[core.Monstre](w, p.target) {
		// La cible choisie, si elle est à portée.
		tp := ecs.Get[core.Position](w, p.target)
		if tp == nil || tp.Carte != pos.Carte || math.Hypot(tp.X-pos.X, tp.Y-pos.Y) > s.Range() {
			e.notify(id, fmt.Sprintf("%s est hors de portée de « %s ».", core.NameOf(w, p.target), s.Nom))
			return
		}
		target = p.target
	} else if s.Cible == items.TargetMonster {
		best := s.Range()
		ecs.Each2(w, func(mid ecs.EntityID, _ *core.Monstre, mp *core.Position) {
			if mp.Carte != pos.Carte {
				return
			}
			if d := math.Hypot(mp.X-pos.X, mp.Y-pos.Y); d <= best {
				best, target = d, mid
			}
		})
		if target == 0 {
			e.notify(id, fmt.Sprintf("Aucune cible à portée de « %s ».", s.Nom))
			return
		}
	}
	mana.Points -= float64(s.Mana)
	if p.spellWait == nil {
		p.spellWait = map[string]float64{}
	}
	p.spellWait[s.ID] = s.Cooldown()
	p.out.Send(protocol.SortLance{Type: protocol.TypeSortLance, Sort: s.ID, Recharge: s.Cooldown()})

	if target != 0 {
		m := ecs.Get[core.Monstre](w, target)
		def := e.monsterDef(m.Espece)
		defense := 0.0
		if def != nil {
			defense = float64(def.Defense)
			if def.Attaque > 0 {
				m.Cible = id
			}
		}
		dmg := roll(float64(s.Degats)+e.Stats(w, id)[items.StatMagic], defense)
		life := ecs.Get[core.Vie](w, target)
		life.Points -= float64(dmg)
		dead := life.Points <= 0
		e.broadcast(w, pos.Carte, protocol.Combat{Type: protocol.TypeCombat, Source: uint64(id), Cible: uint64(target),
			Degats: dmg, Mort: dead, Icone: s.Icone})
		if dead {
			e.killMonster(ctx, id, target, m, def)
		}
	} else {
		healed := 0
		if s.Soin > 0 {
			if v := ecs.Get[core.Vie](w, id); v != nil {
				before := v.Points
				v.Points = math.Min(v.Points+float64(s.Soin), e.Stats(w, id)[items.StatLifeMax])
				healed = int(math.Round(v.Points - before))
			}
		}
		if len(s.Guerit) > 0 {
			for _, n := range e.cure(ctx, id, s.Guerit) {
				e.notify(id, "Fin de « "+n+" ».")
			}
		}
		if s.Effet != "" {
			if fx := e.effect(s.Effet); fx != nil {
				e.applyEffect(ctx, id, fx)
			}
		}
		e.broadcast(w, pos.Carte, protocol.Combat{Type: protocol.TypeCombat, Source: uint64(id), Cible: uint64(id),
			Soin: healed, Icone: s.Icone})
	}
	exploit(ctx.World, id, func(x *core.Exploits) { x.SortsLances++ })
	e.publish(ctx, EventSpellCast, bus.Data{"entite": uint64(id), "sort": s.ID, "cible": uint64(target)})
}
