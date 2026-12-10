// Commande moteurrp2d : le serveur du monde.
//
//	moteurrp2d                     démarre avec config.json (ou les valeurs par défaut)
//	moteurrp2d -config chemin.json démarre avec un autre fichier
//	moteurrp2d -etat               affiche le monde sauvegardé et quitte
//	moteurrp2d -version            affiche la version et quitte
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/clock"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/config"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/ecs"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/logging"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/persistence/sqlitestore"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/sim"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/testworld"
)

// Version est fixée à la compilation : go build -ldflags "-X main.Version=0.1.0".
var Version = "dev"

const defaultConfigPath = "config.json"

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "erreur :", err)
		os.Exit(1)
	}
}

func run(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("moteurrp2d", flag.ContinueOnError)
	cfgPath := fs.String("config", defaultConfigPath, "fichier de configuration")
	showState := fs.Bool("etat", false, "afficher le monde sauvegardé et quitter")
	showVersion := fs.Bool("version", false, "afficher la version et quitter")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *showVersion {
		fmt.Fprintln(out, "moteurrp2d", Version)
		return nil
	}

	cfg, err := config.Load(*cfgPath)
	usingDefaults := false
	if err != nil {
		// Sans fichier config.json, on démarre avec les valeurs par défaut.
		// Un fichier nommé explicitement doit, lui, exister.
		if !config.IsNotExist(err) || *cfgPath != defaultConfigPath {
			return fmt.Errorf("configuration : %w", err)
		}
		cfg = config.Default()
		usingDefaults = true
	}

	if *showState {
		return printState(cfg, out)
	}

	log, closeLog, err := logging.New(cfg.Journal)
	if err != nil {
		return err
	}
	defer closeLog()
	slog.SetDefault(log)
	if usingDefaults {
		log.Warn("config.json absent : valeurs par défaut utilisées")
	}
	log.Info("démarrage de MoteurRP2D", "version", Version, "base", cfg.Persistance.Chemin)

	if err := serve(cfg, log); err != nil {
		log.Error("arrêt sur erreur", "erreur", err)
		return err
	}
	log.Info("serveur arrêté proprement")
	return nil
}

// newWorld crée un monde vide avec les composants connus.
func newWorld(cfg config.Config) (*ecs.World, error) {
	w := ecs.NewWorld()
	if cfg.MondeDeTest {
		if err := testworld.Register(w); err != nil {
			return nil, err
		}
	}
	return w, nil
}

func serve(cfg config.Config, log *slog.Logger) error {
	// Arrêt propre sur Ctrl+C ou sur « systemctl stop » / « pct stop ».
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	store, err := sqlitestore.Open(cfg.Persistance.Chemin)
	if err != nil {
		return fmt.Errorf("ouverture de la base : %w", err)
	}
	defer store.Close()

	saved, err := store.Load(ctx)
	if err != nil {
		return fmt.Errorf("lecture de la sauvegarde : %w", err)
	}

	world, err := newWorld(cfg)
	if err != nil {
		return err
	}
	var clockState clock.State
	fresh := saved == nil
	if fresh {
		clockState.GameTimeMs = int64(cfg.Monde.HeureDepart * float64(clock.MsPerHour))
		if cfg.MondeDeTest {
			testworld.Populate(world)
		}
	} else {
		clockState = saved.Clock
		if err := world.Restore(saved.World); err != nil {
			return fmt.Errorf("restauration du monde : %w", err)
		}
	}
	clk, err := clock.New(cfg.Clock(), clockState)
	if err != nil {
		return err
	}

	if fresh {
		log.Info("nouveau monde créé", "heure", clk.String(), "entités", world.Count())
	} else {
		log.Info("monde repris", "heure", clk.String(), "tick", clk.Tick(), "entités", world.Count(),
			"sauvegardé_le", saved.SavedAt.Local().Format(time.DateTime))
	}
	if d := world.DormantNames(); len(d) > 0 {
		log.Warn("composants en sommeil (module absent ou désactivé), conservés tels quels", "composants", d)
	}

	loop := sim.New(clk, world, store, sim.Options{SaveEvery: cfg.SaveEvery(), Log: log})
	if cfg.MondeDeTest {
		for _, s := range testworld.Systems() {
			loop.AddSystem(s)
		}
	}
	if fresh {
		if err := loop.SaveNow(ctx); err != nil {
			return fmt.Errorf("première sauvegarde : %w", err)
		}
	}
	return loop.Run(ctx)
}

// printState affiche le contenu de la sauvegarde sans la modifier.
func printState(cfg config.Config, out io.Writer) error {
	store, err := sqlitestore.OpenReadOnly(cfg.Persistance.Chemin)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			fmt.Fprintln(out, "Aucune sauvegarde :", cfg.Persistance.Chemin)
			return nil
		}
		return err
	}
	defer store.Close()
	saved, err := store.Load(context.Background())
	if err != nil {
		return err
	}
	if saved == nil {
		fmt.Fprintln(out, "Base vide :", cfg.Persistance.Chemin)
		return nil
	}
	world, err := newWorld(cfg)
	if err != nil {
		return err
	}
	if err := world.Restore(saved.World); err != nil {
		return err
	}
	clk, err := clock.New(cfg.Clock(), saved.Clock)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "Base          : %s\n", cfg.Persistance.Chemin)
	fmt.Fprintf(out, "Sauvegardé le : %s\n", saved.SavedAt.Local().Format(time.DateTime))
	fmt.Fprintf(out, "Tick          : %d\n", clk.Tick())
	fmt.Fprintf(out, "Heure de jeu  : %s, luminosité %.0f %%\n", clk.String(), clk.Light()*100)
	fmt.Fprintf(out, "Entités       : %d\n", world.Count())
	if cfg.MondeDeTest {
		for _, l := range testworld.Describe(world) {
			fmt.Fprintln(out, "  ", l)
		}
	}
	if d := world.DormantNames(); len(d) > 0 {
		fmt.Fprintf(out, "En sommeil    : %v\n", d)
	}
	return nil
}
