// Commande moteurrp2d : le serveur du monde.
//
//	moteurrp2d                       démarre avec config.json (ou les valeurs par défaut)
//	moteurrp2d -config chemin.json   démarre avec un autre fichier
//	moteurrp2d -etat                 affiche le monde sauvegardé et quitte
//	moteurrp2d -verifier-cartes      vérifie les cartes Tiled et quitte
//	moteurrp2d -projet-tiled chemin  écrit le fichier projet Tiled (types personnalisés)
//	moteurrp2d -version              affiche la version et quitte
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	adminui "github.com/CaptainGrosCHEH/MoteurRP2D/admin"
	"github.com/CaptainGrosCHEH/MoteurRP2D/client"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/accounts"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/admin"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/bus"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/clock"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/config"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/core"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/economy"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/ecs"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/events"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/gameplay"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/logging"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/modules"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/netserver"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/persistence/sqlitestore"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/publicapi"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/sim"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/testworld"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/tilemap"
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
	checkMaps := fs.Bool("verifier-cartes", false, "vérifier les cartes Tiled, les événements et les modules, puis quitter")
	listModules := fs.Bool("modules", false, "lister les modules disponibles et quitter")
	listTx := fs.Int("transactions", 0, "afficher les N dernières transactions monétaires et quitter")
	projectPath := fs.String("projet-tiled", "", "écrire le fichier projet Tiled à ce chemin et quitter")
	showVersion := fs.Bool("version", false, "afficher la version et quitter")
	setRole := fs.String("role", "", "donner un rôle à un compte existant, par exemple -role \"Aldric=admin\" (joueur, createur, moderateur, admin), et quitter")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *showVersion {
		fmt.Fprintln(out, "moteurrp2d", Version)
		return nil
	}
	if *projectPath != "" {
		b, err := tilemap.ProjectFile()
		if err != nil {
			return err
		}
		if err := os.WriteFile(*projectPath, b, 0o644); err != nil {
			return err
		}
		fmt.Fprintln(out, "Fichier projet Tiled écrit :", *projectPath)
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

	if *checkMaps {
		return printMaps(cfg, out)
	}
	if *listModules {
		return printModules(cfg, out)
	}
	if *listTx > 0 {
		return printTransactions(cfg, *listTx, out)
	}
	if *showState {
		return printState(cfg, out)
	}
	if *setRole != "" {
		return applyRole(cfg, *setRole, out)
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
	if err := core.Register(w); err != nil {
		return nil, err
	}
	if cfg.MondeDeTest {
		if err := testworld.Register(w); err != nil {
			return nil, err
		}
	}
	return w, nil
}

func loadMaps(cfg config.Config, log *slog.Logger) (*tilemap.Atlas, error) {
	atlas, warnings, err := tilemap.LoadDir(cfg.Cartes.Dossier)
	for _, w := range warnings {
		log.Warn("cartes : " + w)
	}
	if err != nil {
		return nil, fmt.Errorf("cartes invalides (détail avec -verifier-cartes) :\n%w", err)
	}
	log.Info("cartes chargées", "dossier", cfg.Cartes.Dossier, "cartes", atlas.Names())
	return atlas, nil
}

// loadModules charge les modules actifs de la configuration.
func loadModules(cfg config.Config, mgr *modules.Manager, log *slog.Logger) error {
	if err := mgr.Load(cfg.Modules.Actifs, cfg.Modules.Reglages); err != nil {
		return fmt.Errorf("modules :\n%w", err)
	}
	var ids []string
	for _, m := range mgr.Modules() {
		ids = append(ids, m.ID+" "+m.Version)
	}
	log.Info("modules chargés", "dossier", cfg.Modules.Dossier, "modules", ids, "recettes", len(mgr.Recipes()), "cultures", len(mgr.Crops()), "animaux", len(mgr.Animals()))
	return nil
}

func loadEvents(cfg config.Config, atlas *tilemap.Atlas, reg events.LuaRegistry, log *slog.Logger) (*events.Library, error) {
	lib, err := events.LoadDir(cfg.Cartes.Evenements, atlas, reg)
	if err != nil {
		return nil, fmt.Errorf("événements invalides (détail avec -verifier-cartes) :\n%w", err)
	}
	for _, w := range lib.Warnings {
		log.Warn(w)
	}
	if reg, ok := reg.(*modules.Manager); ok {
		warnings, err := gameplay.ValidateChests(atlas, reg.Catalog())
		if err != nil {
			return nil, err
		}
		rw, err := gameplay.ValidateResources(atlas, reg.Catalog())
		if err != nil {
			return nil, err
		}
		mw, err := gameplay.ValidateMonsters(atlas, func(id string) bool { return reg.Monster(id) != nil })
		if err != nil {
			return nil, err
		}
		rw = append(append(rw, mw...), gameplay.ValidateNPCs(atlas, reg.NPCs(), func(n string) bool { _, ok := lib.Get(n); return ok })...)
		warnings = append(append(warnings, rw...), reg.Warnings()...)
		for _, w := range warnings {
			log.Warn(w)
		}
	}
	log.Info("événements chargés", "dossier", cfg.Cartes.Evenements, "nombre", lib.Len())
	return lib, nil
}

func serve(cfg config.Config, log *slog.Logger) error {
	// Arrêt propre sur Ctrl+C ou sur « systemctl stop » / « pct stop ».
	sigCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	// ctx est aussi annulé si l'entrée publique tombe (port déjà pris…).
	ctx, cancel := context.WithCancelCause(sigCtx)
	defer cancel(nil)

	atlas, err := loadMaps(cfg, log)
	if err != nil {
		return err
	}
	eventBus := bus.New(log)
	mods := modules.NewManager(cfg.Modules.Dossier, eventBus, log)
	defer mods.Close()
	if err := loadModules(cfg, mods, log); err != nil {
		return err
	}
	lib, err := loadEvents(cfg, atlas, mods, log)
	if err != nil {
		return err
	}
	game := gameplay.New(atlas, lib, log)
	game.SetBus(eventBus)
	game.SetModules(mods)
	game.SetInventorySizes(cfg.Inventaires.TailleSac, cfg.Inventaires.TailleCoffre)
	game.SetGroundMinutes(cfg.Inventaires.DureeAuSolMinutes)
	game.SetWeather(gameplay.WeatherRules{DaysPerSeason: cfg.Meteo.JoursParSaison, MinHours: cfg.Meteo.DureeMinHeures,
		MaxHours: cfg.Meteo.DureeMaxHeures, Active: cfg.Meteo.Active})
	game.SetBank(gameplay.BankRules{Size: cfg.Inventaires.TailleBanque, GuildSize: cfg.Inventaires.TailleCoffreGuilde,
		GuildTake: cfg.Societe.RetraitCoffreGuilde})
	game.SetPlacementRules(cfg.Proprietes.TagsAutorises)
	game.SetNotary(cfg.Proprietes.ViaNotaire)

	// SIGHUP (« systemctl reload ») : rechargement à chaud des modules et
	// des événements, au début du tick suivant.
	var reload atomic.Bool
	hup := make(chan os.Signal, 1)
	signal.Notify(hup, syscall.SIGHUP)
	defer signal.Stop(hup)
	go func() {
		for range hup {
			reload.Store(true)
		}
	}()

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
	ledger := economy.NewLedger(1)
	if !fresh {
		ledger = economy.NewLedger(saved.NextTransaction)
	}
	game.SetEconomy(ledger, cfg.Economie.ArgentDepart)
	game.SetCharacters(cfg.Personnages.Caracteristiques, cfg.Reseau.VitesseJoueur)
	respawn := events.Destination{Carte: cfg.Combat.CarteReapparition, Point: cfg.Combat.PointReapparition}
	if respawn.Carte == "" {
		respawn = events.Destination{Carte: cfg.Cartes.CarteDepart, Point: cfg.Cartes.PointDepart}
	}
	game.SetSociety(gameplay.SocietyRules{LocalRange: cfg.Societe.RayonLocal, World: cfg.Societe.CanalMonde,
		GroupMax: cfg.Societe.TailleGroupe, GuildCost: cfg.Societe.CoutGuilde,
		LootShare: cfg.Societe.PartageButin, ShareRange: cfg.Societe.RayonPartage})
	if m, ok := atlas.Get(respawn.Carte); !ok {
		return fmt.Errorf("combat : carte de réapparition %q introuvable", respawn.Carte)
	} else if _, ok := m.Point(respawn.Point); !ok {
		return fmt.Errorf("combat : point de réapparition %q introuvable dans %s", respawn.Point, respawn.Carte)
	}
	game.SetProgression(gameplay.Progression{Base: cfg.Progression.XPBase, Factor: cfg.Progression.Facteur,
		Max: cfg.Progression.NiveauMax, Bonus: cfg.Progression.BonusNiveau})
	game.SetCombat(gameplay.CombatRules{Cooldown: cfg.Combat.RechargeAttaqueS, BaseDmg: cfg.Combat.DegatsBase,
		LossPct: cfg.Combat.PerteArgentPct, Respawn: respawn,
		PvP: cfg.Combat.JcJ, PvPMinLevel: cfg.Combat.JcJNiveauMin, PvPGuild: cfg.Combat.JcJGuilde})
	mods.SetLedger(ledger)
	if fresh {
		clockState.GameTimeMs = int64(cfg.Monde.HeureDepart * float64(clock.MsPerHour))
		if cfg.MondeDeTest {
			if n := testworld.Populate(world, atlas); n == 0 {
				log.Warn("monde de test : aucun objet apparition_pnj « villageois » dans les cartes, aucun villageois créé")
			}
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
	for _, w := range core.CheckPositions(world, atlas) {
		log.Warn("position douteuse : " + w)
	}
	game.InitProperties(world, clk.Day())
	game.InitServices(world)
	game.InitNPCs(world)
	game.SetEventsDir(cfg.Cartes.Evenements)
	game.SetCreatorHistory(filepath.Join(filepath.Dir(cfg.Persistance.Chemin), "historique-cartes"))

	acctSvc := accounts.New(store, cfg.Comptes.InscriptionLibre)
	started := time.Now()
	// API publique (lecture seule, pour un site) : sur le port du jeu.
	var pub *publicapi.Server
	var pubHandler http.Handler
	if cfg.API.Active && cfg.Reseau.Adresse != "" {
		pub = publicapi.New(publicapi.Options{Config: cfg.API, Version: Version, Started: started, Modules: func() []string {
			var ids []string
			for _, m := range mods.Modules() {
				ids = append(ids, m.ID)
			}
			return ids
		}})
		pubHandler = pub.Handler()
	}
	var net *netserver.Server
	if cfg.Reseau.Adresse != "" {
		var clientFS fs.FS = client.Files
		if cfg.Reseau.DossierClient != "" {
			clientFS = os.DirFS(cfg.Reseau.DossierClient)
			log.Info("client servi depuis un dossier", "dossier", cfg.Reseau.DossierClient)
		}
		net, err = netserver.New(netserver.Config{
			Addr:          cfg.Reseau.Adresse,
			StartMap:      cfg.Cartes.CarteDepart,
			StartPoint:    cfg.Cartes.PointDepart,
			ResourcesDir:  cfg.Cartes.Ressources,
			Client:        clientFS,
			SendEvery:     cfg.Reseau.EnvoiTousLesTicks,
			PlayerSpeed:   cfg.Reseau.VitesseJoueur,
			MaxCharacters: cfg.Comptes.PersonnagesMax,
			Game:          game,
			Public:        pubHandler,
			TLS:           httpsOptions(cfg.Reseau.HTTPS),
		}, atlas, acctSvc, log)
		if err != nil {
			return err
		}
		if _, err := net.Listen(); err != nil {
			return fmt.Errorf("entrée publique : %w", err)
		}
		netserver.ResetConnections(world)
		mods.SetNotifier(net)
		game.SetKicker(net.Kick)
	}

	// Administration (port privé) : seulement avec le jeu en réseau.
	var adm *admin.Server
	if cfg.Admin.Adresse != "" && net != nil {
		adm = admin.New(admin.Options{Addr: cfg.Admin.Adresse, Accounts: acctSvc, Store: store, Game: game, Net: net,
			Modules: mods, Config: cfg, Reload: func() { reload.Store(true) }, Started: started, Version: Version,
			Log: log, UI: adminui.Files, Atlas: atlas})
		addr, err := adm.Listen()
		if err != nil {
			return fmt.Errorf("administration : %w", err)
		}
		log.Info("administration ouverte", "adresse", addr.String())
	}

	loop := sim.New(clk, world, store, sim.Options{SaveEvery: cfg.SaveEvery(), Log: log, Journal: ledger})
	loop.AddSystem(sim.SystemFunc{SystemName: "modules.rechargement", Fn: func(sctx *sim.Context) {
		if !reload.CompareAndSwap(true, false) {
			return
		}
		reloadAll(cfg, mods, atlas, game, log)
	}})
	if adm != nil {
		loop.AddSystem(adm.System())
	}
	if net != nil {
		loop.AddSystem(net.InputSystem())
	}
	loop.AddSystem(bus.ClockSystem(eventBus))
	loop.AddSystem(game.RentSystem())
	loop.AddSystem(game.FarmSystem())
	loop.AddSystem(game.EffectsSystem())
	loop.AddSystem(game.MonsterSystem())
	loop.AddSystem(game.NPCSystem())
	loop.AddSystem(game.WorldSystem())
	loop.AddSystem(game.SkySystem())
	if cfg.MondeDeTest {
		for _, s := range testworld.Systems(atlas) {
			loop.AddSystem(s)
		}
	}
	loop.AddSystem(core.MovementSystem(atlas))
	if net != nil {
		loop.AddSystem(game.System())
		loop.AddSystem(net.OutputSystem())
		if pub != nil {
			loop.AddSystem(pub.System())
			log.Info("API publique ouverte", "chemin", "/api/v1/", "rafraichir_s", cfg.API.RafraichirS)
		}
	}
	if fresh {
		if err := loop.SaveNow(ctx); err != nil {
			return fmt.Errorf("première sauvegarde : %w", err)
		}
	}

	netDone := make(chan error, 1)
	if net != nil {
		go func() {
			err := net.Serve(ctx)
			if err != nil && ctx.Err() == nil {
				cancel(fmt.Errorf("entrée publique : %w", err))
			}
			netDone <- err
		}()
	} else {
		netDone <- nil
	}
	if adm != nil {
		go func() {
			if err := adm.Serve(ctx); err != nil {
				log.Error("administration", "erreur", err)
			}
		}()
	}
	runErr := loop.Run(ctx)
	<-netDone
	if runErr != nil {
		return runErr
	}
	if cause := context.Cause(ctx); cause != nil && sigCtx.Err() == nil {
		return cause
	}
	return nil
}

// reloadAll recharge les modules (et la liste des modules actifs du fichier
// de configuration) puis les événements. En cas d'erreur, l'ancienne
// version reste en place.
func reloadAll(cfg config.Config, mods *modules.Manager, atlas *tilemap.Atlas, game *gameplay.Engine, log *slog.Logger) {
	log.Info("rechargement à chaud des modules et des événements…")
	if path := cfg.SourcePath(); path != "" {
		if fresh, err := config.Load(path); err != nil {
			log.Error("rechargement : configuration illisible, modules inchangés", "erreur", err)
			return
		} else {
			cfg.Modules = fresh.Modules
		}
	}
	if err := loadModules(cfg, mods, log); err != nil {
		log.Error("rechargement des modules refusé, anciens modules conservés", "erreur", err)
		return
	}
	lib, err := loadEvents(cfg, atlas, mods, log)
	if err != nil {
		log.Error("rechargement des événements refusé, anciens événements conservés", "erreur", err)
		return
	}
	game.SetLibrary(lib)
	log.Info("rechargement terminé")
}

// printMaps vérifie les cartes et en affiche un résumé.
func printMaps(cfg config.Config, out io.Writer) error {
	atlas, warnings, err := tilemap.LoadDir(cfg.Cartes.Dossier)
	for _, w := range warnings {
		fmt.Fprintln(out, "Attention :", w)
	}
	if err != nil {
		fmt.Fprintln(out, "ERREURS :")
		fmt.Fprintln(out, err)
		return errors.New("cartes invalides")
	}
	mods := modules.NewManager(cfg.Modules.Dossier, bus.New(slog.New(slog.NewTextHandler(io.Discard, nil))), slog.New(slog.NewTextHandler(io.Discard, nil)))
	defer mods.Close()
	if err := mods.Load(cfg.Modules.Actifs, cfg.Modules.Reglages); err != nil {
		fmt.Fprintln(out, "ERREURS dans les modules :")
		fmt.Fprintln(out, err)
		return errors.New("modules invalides")
	}
	lib, err := events.LoadDir(cfg.Cartes.Evenements, atlas, mods)
	if err != nil {
		fmt.Fprintln(out, "ERREURS dans les événements :")
		fmt.Fprintln(out, err)
		return errors.New("événements invalides")
	}
	for _, w := range lib.Warnings {
		fmt.Fprintln(out, "Attention :", w)
	}
	chestWarnings, err := gameplay.ValidateChests(atlas, mods.Catalog())
	if err != nil {
		fmt.Fprintln(out, "ERREUR :", err)
		return errors.New("coffres invalides")
	}
	resWarnings, err := gameplay.ValidateResources(atlas, mods.Catalog())
	if err != nil {
		fmt.Fprintln(out, "ERREUR :", err)
		return errors.New("ressources invalides")
	}
	monWarnings, err := gameplay.ValidateMonsters(atlas, func(id string) bool { return mods.Monster(id) != nil })
	if err != nil {
		fmt.Fprintln(out, "ERREUR :", err)
		return errors.New("zones de monstres invalides")
	}
	resWarnings = append(append(resWarnings, monWarnings...), gameplay.ValidateNPCs(atlas, mods.NPCs(), func(n string) bool { _, ok := lib.Get(n); return ok })...)
	for _, w := range append(append(chestWarnings, resWarnings...), mods.Warnings()...) {
		fmt.Fprintln(out, "Attention :", w)
	}
	fmt.Fprintf(out, "Dossier : %s — %d carte(s) ; %s — %d événement(s) : %s\n",
		cfg.Cartes.Dossier, atlas.Len(), cfg.Cartes.Evenements, lib.Len(), strings.Join(lib.Names(), ", "))
	var ids []string
	for _, m := range mods.Modules() {
		ids = append(ids, m.ID)
	}
	fmt.Fprintf(out, "Modules actifs : %s ; %d objet(s), %d recette(s), %d culture(s), %d animal(aux), %d monstre(s), %d sort(s)\n", strings.Join(ids, ", "),
		len(mods.Catalog().All()), len(mods.Recipes()), len(mods.Crops()), len(mods.Animals()), len(mods.Monsters()), len(mods.Spells()))
	for _, name := range atlas.Names() {
		m, _ := atlas.Get(name)
		fmt.Fprintf(out, "\n%s — %d×%d cases de %d×%d px, %d cases bloquées\n",
			name, m.Width, m.Height, m.TileWidth, m.TileHeight, m.BlockedCount())
		for _, c := range tilemap.Classes {
			objs := m.ObjectsOf(c.Name)
			if len(objs) == 0 {
				continue
			}
			fmt.Fprintf(out, "  %-15s", c.Name)
			for i, o := range objs {
				if i > 0 {
					fmt.Fprint(out, ", ")
				}
				label := o.Name
				if label == "" {
					label = fmt.Sprintf("#%d", o.ID)
				}
				switch c.Name {
				case tilemap.ClassDoor:
					label += fmt.Sprintf(" → %s/%s", o.Str("carte_cible"), o.Str("point_cible"))
				case tilemap.ClassNPCSpawn:
					label += fmt.Sprintf(" (%d × %s)", o.Int("nombre"), o.Str("pnj"))
				}
				fmt.Fprintf(out, "%s %s", label, o.Cell())
			}
			fmt.Fprintln(out)
		}
	}
	fmt.Fprintln(out, "\nAucune erreur.")
	return nil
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
	fmt.Fprintf(out, "Masse monétaire : %d pièces ; prochaine transaction n° %d\n", economy.MoneySupply(world), saved.NextTransaction)
	ecs.Each2(world, func(_ ecs.EntityID, p *core.Propriete, t *core.Titre) {
		owner, tenant := "la commune", "—"
		if t.Proprietaire != 0 {
			owner = core.NameOf(world, t.Proprietaire)
		}
		if t.Locataire != 0 {
			tenant = core.NameOf(world, t.Locataire)
		}
		fmt.Fprintf(out, "   Bien « %s » (%s) : propriétaire %s, locataire %s\n", p.Nom, p.Type, owner, tenant)
	})
	if d := world.DormantNames(); len(d) > 0 {
		fmt.Fprintf(out, "En sommeil    : %v\n", d)
	}
	return nil
}

// printModules liste les modules disponibles et leur état.
func printModules(cfg config.Config, out io.Writer) error {
	all, err := modules.Discover(cfg.Modules.Dossier)
	if err != nil {
		fmt.Fprintln(out, "Attention :", err)
	}
	ids := make([]string, 0, len(all))
	for id := range all {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	fmt.Fprintf(out, "Dossier : %s — %d module(s)\n", cfg.Modules.Dossier, len(ids))
	for _, id := range ids {
		m := all[id]
		state := "inactif"
		if slices.Contains(cfg.Modules.Actifs, id) {
			state = "ACTIF"
		}
		fmt.Fprintf(out, "\n%-8s %s %s — %s\n", state, m.ID, m.Version, m.Nom)
		if m.Description != "" {
			fmt.Fprintf(out, "         %s\n", m.Description)
		}
		if len(m.Requires) > 0 {
			fmt.Fprintf(out, "         exige : %s\n", strings.Join(m.Requires, ", "))
		}
		if len(m.Optional) > 0 {
			fmt.Fprintf(out, "         utilise si présent : %s\n", strings.Join(m.Optional, ", "))
		}
		keys := make([]string, 0, len(m.Reglages))
		for k := range m.Reglages {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			r := m.Reglages[k]
			v := r.Defaut
			if over, ok := cfg.Modules.Reglages[id][k]; ok {
				v = over
			}
			fmt.Fprintf(out, "         réglage %s = %v (%s) %s\n", k, v, r.Type, r.Description)
		}
	}
	if _, err := modules.Resolve(all, cfg.Modules.Actifs); err != nil {
		fmt.Fprintln(out, "\nERREUR :", err)
		return errors.New("modules actifs incohérents")
	}
	return nil
}

// printTransactions affiche les dernières transactions du journal.
func printTransactions(cfg config.Config, n int, out io.Writer) error {
	store, err := sqlitestore.OpenReadOnly(cfg.Persistance.Chemin)
	if err != nil {
		return err
	}
	defer store.Close()
	list, err := store.RecentTransactions(context.Background(), n)
	if err != nil {
		return err
	}
	if len(list) == 0 {
		fmt.Fprintln(out, "Aucune transaction.")
		return nil
	}
	for _, t := range list {
		fmt.Fprintf(out, "n° %-6d %s  %-22s → %-22s %6d pièces  %s\n", t.ID, t.Le.Local().Format(time.DateTime),
			t.DeNom, t.VersNom, t.Montant, t.Motif)
	}
	return nil
}

// applyRole donne un rôle à un compte (« Nom=role »). Utilisable serveur
// arrêté ou en marche (le rôle s'applique à la prochaine connexion).
func applyRole(cfg config.Config, arg string, out io.Writer) error {
	name, role, ok := strings.Cut(arg, "=")
	name, role = strings.TrimSpace(name), strings.TrimSpace(role)
	if !ok || !accounts.ValidRole(role) {
		return errors.New(`-role attend « Nom=role », avec role parmi joueur, createur, moderateur, admin`)
	}
	store, err := sqlitestore.Open(cfg.Persistance.Chemin)
	if err != nil {
		return err
	}
	defer store.Close()
	if err := store.SetRole(context.Background(), accounts.Key(name), role); err != nil {
		if errors.Is(err, accounts.ErrUnknown) {
			return fmt.Errorf("compte %q inconnu : il faut d'abord s'être connecté une fois au jeu", name)
		}
		return err
	}
	fmt.Fprintf(out, "Le compte « %s » a maintenant le rôle %s.\n", name, role)
	return nil
}

// httpsOptions : réglages HTTPS de l'entrée publique (nil : HTTP).
func httpsOptions(h config.HTTPS) *netserver.TLSOptions {
	if !h.Active() {
		return nil
	}
	return &netserver.TLSOptions{CertFile: h.Certificat, KeyFile: h.Cle, Domains: h.Domaines, Email: h.Email,
		CacheDir: h.DossierCache, RedirectAddr: h.Redirection}
}
