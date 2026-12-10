// Package bus est le bus d'événements du monde : le cœur et les modules y
// publient des événements nommés, et s'abonnent à ceux des autres, sans
// jamais s'appeler directement (règle d'indépendance des modules).
//
// Tout se passe dans la boucle de simulation : la diffusion est synchrone,
// dans l'ordre des abonnements, donc reproductible.
package bus

import (
	"fmt"
	"log/slog"
	"runtime/debug"

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/sim"
)

// Événements publiés par le cœur.
const (
	NewDay       = "nouveau_jour"   // {jour}
	NewHour      = "nouvelle_heure" // {jour, heure}
	PeriodChange = "periode"        // {periode} : nuit, aube, jour, crépuscule
	PlayerEnter  = "joueur_entre"   // {entite, nom, compte}
	PlayerLeave  = "joueur_sort"    // {entite, nom}
	ActionDone   = "action"         // {entite, action, cible}
)

// Data : contenu d'un événement (valeurs simples : nombres, textes,
// booléens, et tables imbriquées de ces valeurs).
type Data map[string]any

// Handler reçoit un événement.
type Handler func(ctx *sim.Context, name string, data Data)

type sub struct {
	owner   string // « cœur » ou identifiant du module
	handler Handler
}

// Bus : abonnements par nom d'événement.
type Bus struct {
	subs  map[string][]sub
	log   *slog.Logger
	depth int
}

// New crée un bus.
func New(log *slog.Logger) *Bus { return &Bus{subs: map[string][]sub{}, log: log} }

// Subscribe abonne handler aux événements name. owner sert à désabonner
// d'un coup tout un module (Unsubscribe) et aux journaux.
func (b *Bus) Subscribe(owner, name string, h Handler) {
	b.subs[name] = append(b.subs[name], sub{owner, h})
}

// Unsubscribe retire tous les abonnements d'un propriétaire.
func (b *Bus) Unsubscribe(owner string) {
	for name, list := range b.subs {
		kept := list[:0]
		for _, s := range list {
			if s.owner != owner {
				kept = append(kept, s)
			}
		}
		b.subs[name] = kept
	}
}

// maxDepth limite les publications en cascade (un abonné qui publie, etc.).
const maxDepth = 8

// Publish diffuse un événement à ses abonnés. Un abonné qui plante est
// journalisé ; les autres sont servis quand même.
func (b *Bus) Publish(ctx *sim.Context, name string, data Data) {
	if b.depth >= maxDepth {
		b.log.Error("bus : trop de publications en cascade, événement ignoré", "événement", name)
		return
	}
	b.depth++
	defer func() { b.depth-- }()
	for _, s := range b.subs[name] {
		b.call(ctx, s, name, data)
	}
}

func (b *Bus) call(ctx *sim.Context, s sub, name string, data Data) {
	defer func() {
		if r := recover(); r != nil {
			b.log.Error("bus : un abonné a planté", "événement", name, "abonné", s.owner,
				"erreur", fmt.Sprint(r), "pile", string(debug.Stack()))
		}
	}()
	s.handler(ctx, name, data)
}

// ClockSystem publie les événements de l'horloge (nouveau jour, nouvelle
// heure, changement de période).
func ClockSystem(b *Bus) sim.System {
	return sim.SystemFunc{SystemName: "bus.horloge", Fn: func(ctx *sim.Context) {
		st := ctx.Step
		h, _ := ctx.Clock.TimeOfDay()
		prevHour := (st.GameTimeMs - st.DeltaMs) / 3_600_000
		if st.NewDay {
			b.Publish(ctx, NewDay, Data{"jour": ctx.Clock.Day()})
		}
		if st.GameTimeMs/3_600_000 != prevHour {
			b.Publish(ctx, NewHour, Data{"jour": ctx.Clock.Day(), "heure": h})
		}
		if st.PeriodChanged {
			b.Publish(ctx, PeriodChange, Data{"periode": st.Period.String()})
		}
	}}
}
