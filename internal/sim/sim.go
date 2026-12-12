// Package sim contient la boucle de simulation : à chaque tick, l'horloge
// avance puis les systèmes s'exécutent dans l'ordre où ils ont été ajoutés.
// La boucle sauvegarde aussi le monde périodiquement et à l'arrêt.
package sim

import (
	"context"
	"fmt"
	"log/slog"
	"runtime/debug"
	"sync"
	"time"

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/clock"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/ecs"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/persistence"
)

// Context est passé aux systèmes à chaque tick.
type Context struct {
	World *ecs.World
	Clock *clock.Clock
	Step  clock.Step
	Log   *slog.Logger
	loop  *Loop
}

// RequestSave demande une sauvegarde à la fin du tick (à utiliser après un
// événement important : transaction, mort, achat…).
// Sans boucle (contexte de test), elle ne fait rien.
func (c *Context) RequestSave() {
	if c.loop != nil {
		c.loop.saveRequested = true
	}
}

// System est une règle du monde exécutée à chaque tick.
type System interface {
	Name() string
	Update(ctx *Context)
}

// SystemFunc permet d'écrire un système sous forme de simple fonction.
type SystemFunc struct {
	SystemName string
	Fn         func(ctx *Context)
}

func (s SystemFunc) Name() string        { return s.SystemName }
func (s SystemFunc) Update(ctx *Context) { s.Fn(ctx) }

// Options règle la boucle.
type Options struct {
	// SaveEvery : intervalle réel entre deux sauvegardes automatiques
	// (0 = pas de sauvegarde périodique, seulement à l'arrêt et sur demande).
	SaveEvery time.Duration
	// MaxLag : retard au-delà duquel la boucle renonce à rattraper les ticks
	// manqués (le temps de jeu ralentit au lieu d'accélérer brutalement).
	MaxLag time.Duration
	Log    *slog.Logger
	// Journal : transactions à sauvegarder avec le monde (facultatif).
	Journal Journal
}

// Journal fournit les transactions en attente de sauvegarde (voir
// economy.Ledger).
type Journal interface {
	Pending() ([]persistence.Transaction, uint64)
	Ack(upTo uint64)
}

// Loop fait vivre le monde.
type Loop struct {
	clock   *clock.Clock
	world   *ecs.World
	store   persistence.Store
	systems []System
	opts    Options
	log     *slog.Logger

	saveRequested bool
	lastSave      time.Time
}

// New crée une boucle. store peut être nil (aucune sauvegarde : tests).
func New(c *clock.Clock, w *ecs.World, store persistence.Store, opts Options) *Loop {
	if opts.Log == nil {
		opts.Log = slog.Default()
	}
	if opts.MaxLag <= 0 {
		opts.MaxLag = time.Second
	}
	return &Loop{clock: c, world: w, store: store, opts: opts, log: opts.Log}
}

// AddSystem ajoute un système, exécuté après ceux déjà présents.
func (l *Loop) AddSystem(s System) { l.systems = append(l.systems, s) }

// Clock renvoie l'horloge du monde.
func (l *Loop) Clock() *clock.Clock { return l.clock }

// World renvoie le monde.
func (l *Loop) World() *ecs.World { return l.world }

// Step exécute un tick : l'horloge avance, puis chaque système s'exécute.
// Un système qui panique est journalisé et n'arrête pas le serveur.
func (l *Loop) Step() clock.Step {
	step := l.clock.Advance()
	if step.NewDay {
		l.log.Info("nouveau jour", "jour", l.clock.Day())
	}
	if step.PeriodChanged {
		l.log.Info("changement de période", "période", step.Period.String(), "heure", l.clock.String())
	}
	ctx := &Context{World: l.world, Clock: l.clock, Step: step, Log: l.log, loop: l}
	for _, s := range l.systems {
		l.runSystem(s, ctx)
	}
	return step
}

func (l *Loop) runSystem(s System, ctx *Context) {
	defer func() {
		if r := recover(); r != nil {
			l.log.Error("panique dans un système", "système", s.Name(), "tick", ctx.Step.Tick,
				"erreur", fmt.Sprint(r), "pile", string(debug.Stack()))
		}
	}()
	s.Update(ctx)
}

// State capture l'état complet du monde.
func (l *Loop) State() (*persistence.State, error) {
	snap, err := l.world.Snapshot()
	if err != nil {
		return nil, err
	}
	st := &persistence.State{Clock: l.clock.State(), World: snap, SavedAt: time.Now()}
	if l.opts.Journal != nil {
		st.Journal, st.NextTransaction = l.opts.Journal.Pending()
	}
	return st, nil
}

// saved : la sauvegarde de st a réussi, ses transactions sont écrites.
func (l *Loop) saved(st *persistence.State) {
	if l.opts.Journal != nil && len(st.Journal) > 0 {
		l.opts.Journal.Ack(st.Journal[len(st.Journal)-1].ID)
	}
}

// saveStats : lignes écrites et supprimées par la dernière sauvegarde, si
// la base sait le dire (sauvegarde incrémentale).
func (l *Loop) saveStats() []any {
	r, ok := l.store.(persistence.SaveReporter)
	if !ok {
		return nil
	}
	st := r.LastSaveStats()
	return []any{"écrits", st.Written, "supprimés", st.Deleted, "complète", st.Full}
}

// SaveNow sauvegarde immédiatement (appel bloquant, hors boucle).
func (l *Loop) SaveNow(ctx context.Context) error {
	if l.store == nil {
		return nil
	}
	st, err := l.State()
	if err != nil {
		return err
	}
	start := time.Now()
	if err := l.store.Save(ctx, st); err != nil {
		return err
	}
	l.saved(st)
	l.lastSave = time.Now()
	l.log.Info("monde sauvegardé", append([]any{"tick", st.Clock.Tick, "heure", l.clock.String(),
		"entités", len(st.World.Entities), "durée", time.Since(start).Round(time.Microsecond)}, l.saveStats()...)...)
	return nil
}

// Run fait tourner la boucle jusqu'à l'annulation de ctx, puis effectue une
// dernière sauvegarde. L'état est capturé dans la boucle (cohérent, entre
// deux ticks) et écrit en base par une goroutine à part pour ne pas
// ralentir la simulation.
func (l *Loop) Run(ctx context.Context) error {
	interval := l.clock.TickInterval()
	l.log.Info("boucle démarrée", "ticks_par_seconde", int64(time.Second/interval),
		"échelle_temps", l.clock.TimeScale(), "heure", l.clock.String())

	saves := make(chan *persistence.State, 1)
	var wg sync.WaitGroup
	if l.store != nil {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for st := range saves {
				start := time.Now()
				// Contexte détaché : une sauvegarde commencée va au bout.
				if err := l.store.Save(context.WithoutCancel(ctx), st); err != nil {
					l.log.Error("échec de la sauvegarde", "tick", st.Clock.Tick, "erreur", err)
					continue
				}
				l.saved(st)
				l.log.Info("monde sauvegardé", append([]any{"tick", st.Clock.Tick,
					"entités", len(st.World.Entities), "durée", time.Since(start).Round(time.Microsecond)}, l.saveStats()...)...)
			}
		}()
	}

	l.lastSave = time.Now()
	next := time.Now()
	timer := time.NewTimer(0)
	defer timer.Stop()

loop:
	for {
		next = next.Add(interval)
		if d := time.Until(next); d > 0 {
			timer.Reset(d)
			select {
			case <-ctx.Done():
				break loop
			case <-timer.C:
			}
		} else if ctx.Err() != nil {
			break loop
		}

		l.Step()

		if lag := time.Since(next); lag > l.opts.MaxLag {
			l.log.Warn("la simulation prend du retard, ticks abandonnés",
				"retard", lag.Round(time.Millisecond), "ticks", int64(lag/interval))
			next = time.Now()
		}

		due := l.opts.SaveEvery > 0 && time.Since(l.lastSave) >= l.opts.SaveEvery
		if l.store != nil && (due || l.saveRequested) {
			l.saveRequested = false
			l.lastSave = time.Now()
			st, err := l.State()
			if err != nil {
				l.log.Error("capture de l'état impossible", "erreur", err)
				continue
			}
			// Si une sauvegarde est encore en attente, la plus récente la remplace.
			select {
			case <-saves:
			default:
			}
			saves <- st
		}
	}

	l.log.Info("arrêt demandé, dernière sauvegarde…", "heure", l.clock.String())
	close(saves)
	wg.Wait()
	if err := l.SaveNow(context.Background()); err != nil {
		return fmt.Errorf("sauvegarde finale : %w", err)
	}
	l.log.Info("boucle arrêtée", "tick", l.clock.Tick())
	return nil
}
