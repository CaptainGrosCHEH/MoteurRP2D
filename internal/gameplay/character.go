package gameplay

import (
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"slices"

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/bus"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/clock"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/core"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/ecs"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/items"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/protocol"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/sim"
)

// Événements publiés sur le bus.
const (
	EventEffectStarted = "effet_debut" // {entite, effet}
	EventEffectEnded   = "effet_fin"   // {entite, effet, raison : fin, gueri}
)

// DefaultBaseStats : caractéristiques de base si la configuration n'en
// donne pas.
var DefaultBaseStats = map[string]float64{
	items.StatLifeMax: 100, items.StatSpeed: 1, "force": 0, "defense": 0, items.StatHarvest: 0,
	items.StatManaMax: 50, items.StatManaRegen: 60, items.StatMagic: 0,
}

// SetCharacters règle les caractéristiques de base et la vitesse de marche
// (cases par seconde, multipliée par la caractéristique vitesse).
func (e *Engine) SetCharacters(base map[string]float64, walkSpeed float64) {
	e.baseStats = maps.Clone(base)
	e.walkSpeed = walkSpeed
}

func (e *Engine) effect(id string) *items.EffectDef {
	if e.mods == nil {
		return nil
	}
	return e.mods.Effect(id)
}

// Stats renvoie les caractéristiques du personnage : base, plus objets
// équipés, plus effets actifs.
func (e *Engine) Stats(w *ecs.World, id ecs.EntityID) map[string]float64 {
	base := e.baseStats
	if base == nil {
		base = DefaultBaseStats
	}
	s := maps.Clone(base)
	if eq := ecs.Get[core.Equipement](w, id); eq != nil {
		cat := e.catalog()
		for _, p := range eq.Emplacements {
			if d, ok := cat.Get(p.Objet); ok && !p.Vide() {
				for k, v := range d.Bonus {
					s[k] += v
				}
			}
		}
	}
	if fx := ecs.Get[core.Effets](w, id); fx != nil {
		for _, a := range fx.Actifs {
			if def := e.effect(a.ID); def != nil {
				for k, v := range def.Bonus {
					s[k] += v
				}
			}
		}
	}
	if lvl := Level(w, id); lvl > 1 {
		for k, v := range e.progression.Bonus {
			s[k] += v * float64(lvl-1)
		}
	}
	if _, wx := SkyNow(w); weatherSpeed[wx] > 0 && e.outdoors(w, id) {
		s[items.StatSpeed] *= weatherSpeed[wx]
	}
	s[items.StatLifeMax] = math.Max(s[items.StatLifeMax], 1)
	s[items.StatSpeed] = math.Max(s[items.StatSpeed], 0.2)
	return s
}

// ensureCharacter : vie (pleine) et effets d'un nouveau personnage.
func (e *Engine) ensureCharacter(w *ecs.World, id ecs.EntityID) {
	if !ecs.Has[core.Vie](w, id) {
		ecs.Add(w, id, core.Vie{Points: e.Stats(w, id)[items.StatLifeMax]})
	}
	if !ecs.Has[core.Effets](w, id) {
		ecs.Add(w, id, core.Effets{})
	}
	if !ecs.Has[core.Niveau](w, id) {
		ecs.Add(w, id, core.Niveau{Valeur: 1})
	}
	if !ecs.Has[core.Mana](w, id) {
		ecs.Add(w, id, core.Mana{Points: e.Stats(w, id)[items.StatManaMax]})
	}
	if !ecs.Has[core.Grimoire](w, id) {
		ecs.Add(w, id, core.Grimoire{})
	}
}

// heal change la vie (soin positif, dégâts négatifs), entre 1 et le
// maximum : personne ne meurt avant l'étape du combat.
func (e *Engine) heal(w *ecs.World, id ecs.EntityID, amount float64) {
	v := ecs.Get[core.Vie](w, id)
	if v == nil {
		return
	}
	v.Points = math.Min(math.Max(v.Points+amount, 1), e.Stats(w, id)[items.StatLifeMax])
}

// applyEffect lance (ou relance pour toute sa durée) un effet.
func (e *Engine) applyEffect(ctx *sim.Context, id ecs.EntityID, def *items.EffectDef) {
	fx := ecs.Get[core.Effets](ctx.World, id)
	if fx == nil {
		return
	}
	end := ctx.Clock.GameTimeMs() + int64(def.Minutes)*clock.MsPerMinute
	if i := slices.IndexFunc(fx.Actifs, func(a core.EffetActif) bool { return a.ID == def.ID }); i >= 0 {
		fx.Actifs[i].Fin = end
	} else {
		fx.Actifs = append(fx.Actifs, core.EffetActif{ID: def.ID, Fin: end})
	}
	e.publish(ctx, EventEffectStarted, bus.Data{"entite": uint64(id), "effet": def.ID})
}

// cure retire les effets portant un des tags ; renvoie leurs noms.
func (e *Engine) cure(ctx *sim.Context, id ecs.EntityID, tags []string) []string {
	fx := ecs.Get[core.Effets](ctx.World, id)
	if fx == nil {
		return nil
	}
	var names []string
	fx.Actifs = slices.DeleteFunc(fx.Actifs, func(a core.EffetActif) bool {
		def := e.effect(a.ID)
		if def == nil || !slices.ContainsFunc(tags, def.HasTag) {
			return false
		}
		names = append(names, def.Nom)
		e.publish(ctx, EventEffectEnded, bus.Data{"entite": uint64(id), "effet": a.ID, "raison": "gueri"})
		return true
	})
	return names
}

// useEffects : soin, guérison et effet d'un objet utilisé. Renvoie le
// message à afficher, ou une erreur si l'objet est en recharge.
func (e *Engine) useEffects(ctx *sim.Context, id ecs.EntityID, d *items.Def) (string, error) {
	w := ctx.World
	now := ctx.Clock.GameTimeMs()
	if d.Recharge > 0 {
		r := ecs.Get[core.Recharges](w, id)
		if r == nil {
			ecs.Add(w, id, core.Recharges{Fin: map[string]int64{}})
			r = ecs.Get[core.Recharges](w, id)
		}
		if r.Fin == nil {
			r.Fin = map[string]int64{}
		}
		if end := r.Fin[d.ID]; end > now {
			return "", fmt.Errorf("pas encore : « %s » sera de nouveau utilisable dans %d min", d.Nom, (end-now+clock.MsPerMinute-1)/clock.MsPerMinute)
		}
		for k, end := range r.Fin { // ménage
			if end <= now {
				delete(r.Fin, k)
			}
		}
		r.Fin[d.ID] = now + int64(d.Recharge)*clock.MsPerMinute
	}
	var parts []string
	if d.Apprend != "" {
		msg, err := e.learn(ctx, id, d.Apprend)
		if err != nil {
			return "", err
		}
		parts = append(parts, msg)
	}
	if d.Mana > 0 {
		e.restoreMana(w, id, float64(d.Mana))
		parts = append(parts, fmt.Sprintf("+%d mana", d.Mana))
	}
	if d.Soin != 0 {
		e.heal(w, id, float64(d.Soin))
		if d.Soin > 0 {
			parts = append(parts, fmt.Sprintf("+%d vie", d.Soin))
		} else {
			parts = append(parts, fmt.Sprintf("%d vie", d.Soin))
		}
	}
	if len(d.Guerit) > 0 {
		if names := e.cure(ctx, id, d.Guerit); len(names) > 0 {
			for _, n := range names {
				parts = append(parts, "fin de « "+n+" »")
			}
		}
	}
	if d.Effet != "" {
		if def := e.effect(d.Effet); def != nil {
			e.applyEffect(ctx, id, def)
			parts = append(parts, fmt.Sprintf("%s %s (%s)", def.Icone, def.Nom, duration(def.Minutes)))
		}
	}
	if len(parts) == 0 {
		return "", nil
	}
	msg := d.Nom + " : "
	for i, p := range parts {
		if i > 0 {
			msg += ", "
		}
		msg += p
	}
	return msg, nil
}

func duration(minutes int) string {
	if minutes < 60 {
		return fmt.Sprintf("%d min", minutes)
	}
	if minutes%60 == 0 {
		return fmt.Sprintf("%d h", minutes/60)
	}
	return fmt.Sprintf("%d h %02d", minutes/60, minutes%60)
}

// EffectsSystem fait passer le temps sur les effets (fin, vie par heure),
// borne la vie au maximum et règle la vitesse de marche des personnages.
// À placer avant le déplacement.
func (e *Engine) EffectsSystem() sim.System {
	return sim.SystemFunc{SystemName: "jeu.effets", Fn: func(ctx *sim.Context) {
		w := ctx.World
		now := ctx.Clock.GameTimeMs()
		dh := ctx.Step.DeltaHours()
		ecs.Each(w, func(id ecs.EntityID, fx *core.Effets) {
			perHour := 0.0
			fx.Actifs = slices.DeleteFunc(fx.Actifs, func(a core.EffetActif) bool {
				def := e.effect(a.ID)
				if a.Fin <= now {
					if def != nil {
						e.notify(id, fmt.Sprintf("%s « %s » se dissipe.", def.Icone, def.Nom))
					}
					e.publish(ctx, EventEffectEnded, bus.Data{"entite": uint64(id), "effet": a.ID, "raison": "fin"})
					return true
				}
				if def != nil {
					perHour += def.ParHeure[items.StatLife]
				}
				return false
			})
			if perHour != 0 {
				e.heal(w, id, perHour*dh)
			}
		})
		ecs.Each2(w, func(id ecs.EntityID, _ *core.Joueur, t *core.Trajet) {
			st := e.Stats(w, id)
			if e.walkSpeed > 0 {
				t.Vitesse = e.walkSpeed * st[items.StatSpeed]
			}
			if v := ecs.Get[core.Vie](w, id); v != nil {
				v.Max = st[items.StatLifeMax]
				v.Points = math.Min(v.Points, v.Max)
			}
			if m := ecs.Get[core.Mana](w, id); m != nil {
				m.Max = st[items.StatManaMax]
				m.Points = math.Min(m.Points+st[items.StatManaRegen]*dh, m.Max)
			}
		})
	}}
}

// characterMessage : vie, caractéristiques et effets actifs.
func (e *Engine) characterMessage(w *ecs.World, id ecs.EntityID) protocol.EtatPersonnage {
	st := e.Stats(w, id)
	msg := protocol.EtatPersonnage{Type: protocol.TypePersonnage, VieMax: int(math.Round(st[items.StatLifeMax])),
		Caracteristiques: st, Effets: []protocol.EffetActif{}}
	if v := ecs.Get[core.Vie](w, id); v != nil {
		msg.Vie = int(math.Ceil(v.Points))
	}
	msg.ManaMax = int(math.Round(st[items.StatManaMax]))
	msg.Sorts = []string{}
	if m := ecs.Get[core.Mana](w, id); m != nil {
		msg.Mana = int(math.Floor(m.Points))
	}
	if g := ecs.Get[core.Grimoire](w, id); g != nil {
		msg.Sorts = append(msg.Sorts, g.Sorts...)
	}
	msg.Niveau = Level(w, id)
	if n := ecs.Get[core.Niveau](w, id); n != nil {
		msg.XP = n.XP
	}
	msg.XPSuivant = e.XPFor(msg.Niveau)
	if fx := ecs.Get[core.Effets](w, id); fx != nil {
		for _, a := range fx.Actifs {
			msg.Effets = append(msg.Effets, protocol.EffetActif{ID: a.ID,
				ResteMinutes: int((a.Fin - e.now + clock.MsPerMinute - 1) / clock.MsPerMinute)})
		}
	}
	return msg
}

func (e *Engine) sendCharacter(w *ecs.World, id ecs.EntityID, p *player) {
	msg := e.characterMessage(w, id)
	if b, _ := json.Marshal(msg); string(b) != p.lastCharacter {
		p.lastCharacter = string(b)
		p.out.Send(msg)
	}
}
