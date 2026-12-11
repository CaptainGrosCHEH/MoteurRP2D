package modules_test

import (
	"bytes"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/bus"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/clock"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/core"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/ecs"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/events"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/modules"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/sim"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/tilemap"
)

// writeModule crée un module de test.
func writeModule(t *testing.T, dir, id, manifest, lua string) {
	t.Helper()
	d := filepath.Join(dir, id)
	os.MkdirAll(d, 0o755)
	if manifest == "" {
		manifest = `{"id": "` + id + `", "version": "1.0.0"}`
	}
	os.WriteFile(filepath.Join(d, "module.json"), []byte(manifest), 0o644)
	if lua != "" {
		os.WriteFile(filepath.Join(d, "hooks.lua"), []byte(lua), 0o644)
	}
}

type fakeNotifier struct{ sent []string }

func (f *fakeNotifier) Notify(e ecs.EntityID, text string) {
	f.sent = append(f.sent, "->"+text)
}
func (f *fakeNotifier) Broadcast(text string) { f.sent = append(f.sent, "*"+text) }

type env struct {
	mgr  *modules.Manager
	bus  *bus.Bus
	ctx  *sim.Context
	log  *bytes.Buffer
	note *fakeNotifier
}

func newEnv(t *testing.T, dir string) *env {
	t.Helper()
	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, nil))
	b := bus.New(log)
	m := modules.NewManager(dir, b, log)
	n := &fakeNotifier{}
	m.SetNotifier(n)
	t.Cleanup(m.Close)
	w := ecs.NewWorld()
	core.Register(w)
	c, _ := clock.New(clock.Config{TicksPerSecond: 10, TimeScale: 60, DawnHour: 6, DuskHour: 20, TransitionMinutes: 60},
		clock.State{GameTimeMs: 9 * clock.MsPerHour})
	ctx := &sim.Context{World: w, Clock: c, Log: log}
	return &env{mgr: m, bus: b, ctx: ctx, log: &buf, note: n}
}

func TestResolve(t *testing.T) {
	all := map[string]*modules.Manifest{
		"a": {ID: "a"},
		"b": {ID: "b", Requires: []string{"a"}},
		"c": {ID: "c", Optional: []string{"b", "z"}},
		"x": {ID: "x", Requires: []string{"y"}},
		"y": {ID: "y", Requires: []string{"x"}},
	}
	order, err := modules.Resolve(all, []string{"c", "b", "a"})
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, m := range order {
		ids = append(ids, m.ID)
	}
	if strings.Join(ids, ",") != "a,b,c" {
		t.Fatalf("ordre : %v", ids)
	}
	if _, err := modules.Resolve(all, []string{"b"}); err == nil || !strings.Contains(err.Error(), `exige le module "a"`) {
		t.Fatalf("dépendance manquante : %v", err)
	}
	if _, err := modules.Resolve(all, []string{"inconnu"}); err == nil {
		t.Fatal("module inconnu accepté")
	}
	if _, err := modules.Resolve(all, []string{"x", "y"}); err == nil || !strings.Contains(err.Error(), "circulaires") {
		t.Fatalf("cycle : %v", err)
	}
	// Une dépendance optionnelle absente ne gêne pas.
	if _, err := modules.Resolve(all, []string{"c"}); err != nil {
		t.Fatal(err)
	}
}

func TestManifestErrors(t *testing.T) {
	dir := t.TempDir()
	writeModule(t, dir, "Majuscule", `{"id": "Majuscule"}`, "")
	writeModule(t, dir, "autre_nom", `{"id": "pas_pareil"}`, "")
	writeModule(t, dir, "reglage", `{"id": "reglage", "reglages": {"x": {"type": "nombre", "defaut": "trois"}}}`, "")
	writeModule(t, dir, "champ", `{"id": "champ", "dependances": []}`, "")
	_, err := modules.Discover(dir)
	for _, want := range []string{"Majuscule", "pas_pareil", "nombre attendu", "dependances"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("erreur sans %q : %v", want, err)
		}
	}
}

func TestBusSettingsAndData(t *testing.T) {
	dir := t.TempDir()
	writeModule(t, dir, "compteur", `{"id": "compteur", "reglages": {"pas": {"type": "nombre", "defaut": 1}}}`, `
		jeu.on("joueur_entre", function(d)
			local n = (jeu.donnee(d.entite, "n") or 0) + jeu.reglage("pas")
			jeu.donnee(d.entite, "n", n)
			jeu.variable(0, "total", jeu.variable(0, "total") + 1)
			jeu.notifier(d.entite, "n=" .. n)
			jeu.emettre("compte", {valeur = n})
		end)
	`)
	writeModule(t, dir, "ecoute", "", `
		jeu.on("compte", function(d) jeu.annoncer("vu " .. d.valeur .. " de " .. d.source) end)
	`)
	e := newEnv(t, dir)
	if err := e.mgr.Load([]string{"compteur", "ecoute"}, map[string]map[string]any{"compteur": {"pas": 5.0}}); err != nil {
		t.Fatal(err)
	}
	p := e.ctx.World.NewEntity()
	e.bus.Publish(e.ctx, bus.PlayerEnter, bus.Data{"entite": uint64(p), "nom": "Perceval"})
	e.bus.Publish(e.ctx, bus.PlayerEnter, bus.Data{"entite": uint64(p), "nom": "Perceval"})
	if got := strings.Join(e.note.sent, " | "); got != "->n=5 | *vu 5 de compteur | ->n=10 | *vu 10 de compteur" {
		t.Fatalf("messages : %s", got)
	}
	d := ecs.Get[core.DonneesModules](e.ctx.World, p)
	if d == nil || (*d)["compteur"]["n"] != 10.0 {
		t.Fatalf("données : %v", d)
	}
	if core.WorldMemory(e.ctx.World).Var("total") != 2 {
		t.Fatal("variable du monde")
	}

	// Rechargement sans « ecoute » : ses abonnements disparaissent, les
	// données de « compteur » restent.
	if err := e.mgr.Load([]string{"compteur"}, nil); err != nil {
		t.Fatal(err)
	}
	e.note.sent = nil
	e.bus.Publish(e.ctx, bus.PlayerEnter, bus.Data{"entite": uint64(p), "nom": "Perceval"})
	if got := strings.Join(e.note.sent, " | "); got != "->n=11" {
		t.Fatalf("après rechargement : %s", got)
	}

	// Réglage invalide : refusé, les modules en place restent actifs.
	if err := e.mgr.Load([]string{"compteur"}, map[string]map[string]any{"compteur": {"pas": "beaucoup"}}); err == nil {
		t.Fatal("réglage invalide accepté")
	}
	if len(e.mgr.Modules()) != 1 {
		t.Fatal("un échec de chargement ne doit rien changer")
	}
}

func TestSandboxAndLimits(t *testing.T) {
	dir := t.TempDir()
	writeModule(t, dir, "curieux", "", `
		assert(os == nil, "os accessible")
		assert(io == nil, "io accessible")
		assert(dofile == nil and loadfile == nil and require == nil and load == nil, "chargement de fichiers accessible")
		jeu.on("boucle", function() while true do end end)
		jeu.on("erreur", function() error("aïe") end)
		jeu.on("ok", function() jeu.annoncer("toujours là") end)
	`)
	e := newEnv(t, dir)
	if err := e.mgr.Load([]string{"curieux"}, nil); err != nil {
		t.Fatal(err)
	}
	e.bus.Publish(e.ctx, "boucle", nil) // interrompue au bout du délai
	e.bus.Publish(e.ctx, "erreur", nil)
	e.bus.Publish(e.ctx, "ok", nil)
	if len(e.note.sent) != 1 || e.note.sent[0] != "*toujours là" {
		t.Fatalf("le module doit survivre aux erreurs : %v", e.note.sent)
	}
	if !strings.Contains(e.log.String(), "aïe") {
		t.Fatal("erreur Lua non journalisée")
	}

	// Accès au monde pendant le chargement : refusé proprement.
	dir2 := t.TempDir()
	writeModule(t, dir2, "presse", "", `jeu.heure()`)
	if err := newEnv(t, dir2).mgr.Load([]string{"presse"}, nil); err == nil || !strings.Contains(err.Error(), "pendant un événement") {
		t.Fatalf("%v", err)
	}
}

func TestCommandsAndConditions(t *testing.T) {
	dir := t.TempDir()
	writeModule(t, dir, "banque", "", `
		jeu.commande("solde", function(e, args) return jeu.nom(e) .. " a " .. (args.or_ or 0) .. " pièces" end)
		jeu.condition("riche", function(e, args) return (args.or_ or 0) > 100 end)
	`)
	e := newEnv(t, dir)
	if err := e.mgr.Load([]string{"banque"}, nil); err != nil {
		t.Fatal(err)
	}
	p := e.ctx.World.NewEntity()
	ecs.Add(e.ctx.World, p, core.Nom{Valeur: "Gauvain"})
	text, err := e.mgr.CallCommand(e.ctx, p, "banque.solde", map[string]any{"or_": 42.0})
	if err != nil || text != "Gauvain a 42 pièces" {
		t.Fatalf("%q %v", text, err)
	}
	if ok, _ := e.mgr.TestCondition(e.ctx, p, "banque.riche", map[string]any{"or_": 500.0}); !ok {
		t.Fatal("condition")
	}
	if !e.mgr.HasCommand("banque.solde") || e.mgr.HasCommand("solde") {
		t.Fatal("les commandes doivent être préfixées par le module")
	}
}

// Règle d'architecture : le serveur doit démarrer avec chaque module seul,
// et avec tous. On charge les modules du dépôt et les événements du dépôt
// dans chaque configuration.
func TestRepositoryModulesAloneAndTogether(t *testing.T) {
	all, err := modules.Discover("../../modules")
	if err != nil {
		t.Fatal(err)
	}
	atlas, _, err := tilemap.LoadDir("../../monde/cartes")
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for id := range all {
		ids = append(ids, id)
	}
	sets := [][]string{nil, ids}
	for _, id := range ids {
		sets = append(sets, []string{id})
	}
	for _, set := range sets {
		e := newEnv(t, "../../modules")
		if err := e.mgr.Load(set, nil); err != nil {
			t.Fatalf("modules %v : %v", set, err)
		}
		if _, err := events.LoadDir("../../monde/evenements", atlas, e.mgr); err != nil {
			t.Fatalf("événements avec les modules %v : %v", set, err)
		}
		// Un peu de vie : une heure, une arrivée, l'aube.
		p := e.ctx.World.NewEntity()
		ecs.Add(e.ctx.World, p, core.Nom{Valeur: "Testeur"})
		e.bus.Publish(e.ctx, bus.NewHour, bus.Data{"jour": 1, "heure": 9})
		e.bus.Publish(e.ctx, bus.PlayerEnter, bus.Data{"entite": uint64(p), "nom": "Testeur", "compte": "t"})
		e.bus.Publish(e.ctx, bus.PeriodChange, bus.Data{"periode": "aube"})
		if strings.Contains(e.log.String(), "level=ERROR") {
			t.Fatalf("modules %v : erreurs :\n%s", set, e.log.String())
		}
	}
	_ = io.Discard
}

func TestLuaConsole(t *testing.T) {
	dir := t.TempDir()
	writeModule(t, dir, "atelier", "", `
		compteur = 0
		function incrementer() compteur = compteur + 1; return compteur end
	`)
	e := newEnv(t, dir)
	if err := e.mgr.Load([]string{"atelier"}, nil); err != nil {
		t.Fatal(err)
	}
	p := e.ctx.World.NewEntity()
	ecs.Add(e.ctx.World, p, core.Nom{Valeur: "Yvain"})

	// Expression, print capturé, accès au monde, variable « moi ».
	r := e.mgr.RunConsole(e.ctx, modules.ConsoleModule, "1 + 1", 0)
	if r.Erreur != "" || r.Resultat != "2" || r.Duree == "" {
		t.Fatalf("%+v", r)
	}
	r = e.mgr.RunConsole(e.ctx, "", `print("il est", jeu.heure().heure) return jeu.nom(moi), {a = 1}`, p)
	if r.Erreur != "" || len(r.Sortie) != 1 || r.Sortie[0] != "il est\t9" || r.Resultat != `"Yvain", {a = 1}` {
		t.Fatalf("%+v", r)
	}
	if strings.Contains(e.log.String(), "il est") {
		t.Fatal("print de la console ne doit pas aller au journal")
	}
	// Dans l'interpréteur d'un module : ses globales sont là, et l'état reste.
	e.mgr.RunConsole(e.ctx, "atelier", "incrementer()", 0)
	if r := e.mgr.RunConsole(e.ctx, "atelier", "incrementer()", 0); r.Resultat != "2" {
		t.Fatalf("%+v", r)
	}
	if r := e.mgr.RunConsole(e.ctx, "console", "compteur", 0); r.Resultat != "nil" {
		t.Fatalf("le bac à sable ne voit pas les modules : %+v", r)
	}
	// Erreurs : syntaxe, exécution, boucle infinie, module inconnu.
	for code, want := range map[string]string{
		"si alors":          "console",
		`error("zut")`:      "zut",
		"while true do end": "context deadline exceeded",
		"os.execute('ls')":  "non-table",
	} {
		if r := e.mgr.RunConsole(e.ctx, "console", code, 0); !strings.Contains(r.Erreur, want) {
			t.Errorf("%s : %+v", code, r)
		}
	}
	if r := e.mgr.RunConsole(e.ctx, "fantome", "1", 0); r.Erreur == "" {
		t.Fatal("module inconnu")
	}
	// Ce que la console déclare disparaît ; le module reste utilisable.
	e.mgr.RunConsole(e.ctx, "console", `jeu.commande("test", function() return "x" end)`, 0)
	if e.mgr.HasCommand("console.test") {
		t.Fatal("commande de console persistante")
	}
	if r := e.mgr.RunConsole(e.ctx, "atelier", "incrementer()", 0); r.Resultat != "3" {
		t.Fatalf("%+v", r)
	}
	// print du module rétabli après la console.
	e.bus.Publish(e.ctx, "rien", nil)
}
