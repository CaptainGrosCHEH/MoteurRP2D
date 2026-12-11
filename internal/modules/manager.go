package modules

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	lua "github.com/yuin/gopher-lua"

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/bus"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/economy"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/ecs"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/items"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/sim"
)

// Temps maximal d'un appel Lua (un script qui boucle est interrompu).
const (
	callTimeout = 200 * time.Millisecond
	loadTimeout = 2 * time.Second
)

// Notifier envoie de courts messages aux joueurs (implémenté par le
// serveur réseau).
type Notifier interface {
	Notify(entity ecs.EntityID, text string)
	Broadcast(text string)
}

// Module est un module chargé.
type Module struct {
	*Manifest
	settings map[string]any
	L        *lua.LState
	mgr      *Manager
	ctx      *sim.Context // contexte du tick en cours, pendant un appel
}

type luaFn struct {
	mod *Module
	fn  *lua.LFunction
}

// Manager charge les modules actifs et les relie au bus.
type Manager struct {
	dir      string
	bus      *bus.Bus
	log      *slog.Logger
	notifier Notifier

	modules    []*Module
	commands   map[string]luaFn // « module.nom »
	conditions map[string]luaFn
	catalog    *items.Catalog // objets déclarés par les modules actifs
	recipes    []*items.Recipe
	effects    []*items.EffectDef
	monsters   []*items.MonsterDef
	spells     []*items.SpellDef
	permits    []*items.PermitDef
	npcs       []*items.NPCDef
	crops      []*items.CropDef
	animals    []*items.AnimalDef
	warnings   []string // avertissements du dernier chargement
	ledger     *economy.Ledger
}

// NewManager crée le gestionnaire (aucun module chargé).
func NewManager(dir string, b *bus.Bus, log *slog.Logger) *Manager {
	return &Manager{dir: dir, bus: b, log: log, commands: map[string]luaFn{}, conditions: map[string]luaFn{},
		catalog: items.NewCatalog()}
}

// Catalog renvoie le catalogue des objets des modules actifs.
func (m *Manager) Catalog() *items.Catalog { return m.catalog }

// Recipes renvoie les recettes des modules actifs.
func (m *Manager) Recipes() []*items.Recipe { return m.recipes }

// Effects renvoie les effets temporaires des modules actifs.
func (m *Manager) Effects() []*items.EffectDef { return m.effects }

// Effect renvoie un effet par identifiant (nil s'il est inconnu).
func (m *Manager) Effect(id string) *items.EffectDef {
	for _, e := range m.effects {
		if e.ID == id {
			return e
		}
	}
	return nil
}

// NPCs renvoie les PNJ nommés des modules actifs.
func (m *Manager) NPCs() []*items.NPCDef { return m.npcs }

// NPC renvoie un PNJ par identifiant (nil s'il est inconnu).
func (m *Manager) NPC(id string) *items.NPCDef {
	for _, n := range m.npcs {
		if n.ID == id {
			return n
		}
	}
	return nil
}

// Spells renvoie les sorts des modules actifs.
func (m *Manager) Spells() []*items.SpellDef { return m.spells }

// Spell renvoie un sort par identifiant (nil s'il est inconnu).
func (m *Manager) Spell(id string) *items.SpellDef {
	for _, s := range m.spells {
		if s.ID == id {
			return s
		}
	}
	return nil
}

// Permits renvoie les permis des modules actifs.
func (m *Manager) Permits() []*items.PermitDef { return m.permits }

// Permit renvoie un permis par identifiant (nil s'il est inconnu).
func (m *Manager) Permit(id string) *items.PermitDef {
	for _, p := range m.permits {
		if p.ID == id {
			return p
		}
	}
	return nil
}

// Monsters renvoie les monstres des modules actifs.
func (m *Manager) Monsters() []*items.MonsterDef { return m.monsters }

// Monster renvoie un monstre par identifiant (nil s'il est inconnu).
func (m *Manager) Monster(id string) *items.MonsterDef {
	for _, x := range m.monsters {
		if x.ID == id {
			return x
		}
	}
	return nil
}

// Crops renvoie les cultures des modules actifs.
func (m *Manager) Crops() []*items.CropDef { return m.crops }

// Animals renvoie les animaux d'élevage des modules actifs.
func (m *Manager) Animals() []*items.AnimalDef { return m.animals }

// Warnings renvoie les avertissements du dernier chargement (recettes
// écartées…).
func (m *Manager) Warnings() []string { return m.warnings }

// HasItem indique si un objet est déclaré par un module actif.
func (m *Manager) HasItem(id string) bool { return m.catalog.Has(id) }

// SetLedger donne aux modules l'accès à la monnaie (jeu.solde…).
func (m *Manager) SetLedger(l *economy.Ledger) { m.ledger = l }

// SetNotifier relie les modules aux joueurs (jeu.notifier, jeu.annoncer).
func (m *Manager) SetNotifier(n Notifier) { m.notifier = n }

// Modules renvoie les modules chargés, dans l'ordre de chargement.
func (m *Manager) Modules() []*Module { return m.modules }

// Load charge les modules actifs. settings : réglages par module (ceux de
// la configuration ; les autres gardent leur valeur par défaut). Tout ou
// rien : en cas d'erreur, les modules déjà chargés restent en place. Peut
// être rappelé pour recharger les modules à chaud (depuis la boucle).
func (m *Manager) Load(active []string, settings map[string]map[string]any) error {
	all, err := Discover(m.dir)
	if err != nil {
		return err
	}
	order, err := Resolve(all, active)
	if err != nil {
		return err
	}
	next := &Manager{dir: m.dir, bus: m.bus, log: m.log, notifier: m.notifier, ledger: m.ledger,
		commands: map[string]luaFn{}, conditions: map[string]luaFn{}, catalog: items.NewCatalog()}
	// Abonnements faits pendant le chargement : mis de côté, puis installés
	// seulement si tout a réussi.
	var subs []pendingSub
	var errs []error
	for _, man := range order {
		if err := next.catalog.LoadModule(man.ID, man.Dir); err != nil {
			errs = append(errs, fmt.Errorf("module %s : %w", man.ID, err))
			continue
		}
		mod, s, err := next.start(man, settings[man.ID])
		if err != nil {
			errs = append(errs, fmt.Errorf("module %s : %w", man.ID, err))
			continue
		}
		next.modules = append(next.modules, mod)
		subs = append(subs, s...)
	}
	// Recettes : une fois tous les objets connus (une recette peut utiliser
	// les objets d'un autre module actif).
	for _, man := range order {
		r, w, err := items.LoadRecipes(man.ID, man.Dir, next.catalog)
		if err != nil {
			errs = append(errs, fmt.Errorf("module %s : %w", man.ID, err))
		}
		next.recipes = append(next.recipes, r...)
		next.warnings = append(next.warnings, w...)
		fx, err := items.LoadEffects(man.ID, man.Dir)
		if err != nil {
			errs = append(errs, fmt.Errorf("module %s : %w", man.ID, err))
		}
		next.effects = append(next.effects, fx...)
		np, err := items.LoadNPCs(man.ID, man.Dir)
		if err != nil {
			errs = append(errs, fmt.Errorf("module %s : %w", man.ID, err))
		}
		next.npcs = append(next.npcs, np...)
		sp, err := items.LoadSpells(man.ID, man.Dir)
		if err != nil {
			errs = append(errs, fmt.Errorf("module %s : %w", man.ID, err))
		}
		next.spells = append(next.spells, sp...)
		pe, err := items.LoadPermits(man.ID, man.Dir)
		if err != nil {
			errs = append(errs, fmt.Errorf("module %s : %w", man.ID, err))
		}
		next.permits = append(next.permits, pe...)
		mo, w, err := items.LoadMonsters(man.ID, man.Dir, next.catalog)
		if err != nil {
			errs = append(errs, fmt.Errorf("module %s : %w", man.ID, err))
		}
		next.monsters = append(next.monsters, mo...)
		next.warnings = append(next.warnings, w...)
		c, a, w, err := items.LoadFarm(man.ID, man.Dir, next.catalog)
		if err != nil {
			errs = append(errs, fmt.Errorf("module %s : %w", man.ID, err))
		}
		next.crops = append(next.crops, c...)
		next.animals = append(next.animals, a...)
		next.warnings = append(next.warnings, w...)
	}
	// Objets qui apprennent un sort inconnu, sorts dont l'effet est inconnu.
	for _, d := range next.catalog.All() {
		if d.Apprend != "" && !slices.ContainsFunc(next.spells, func(s *items.SpellDef) bool { return s.ID == d.Apprend }) {
			next.warnings = append(next.warnings, fmt.Sprintf("objet %s : sort %q inconnu (module absent ou désactivé)", d.ID, d.Apprend))
		}
	}
	for _, s := range next.spells {
		if s.Effet != "" && !slices.ContainsFunc(next.effects, func(e *items.EffectDef) bool { return e.ID == s.Effet }) {
			next.warnings = append(next.warnings, fmt.Sprintf("sort %s : effet %q inconnu (module absent ou désactivé), il sera ignoré", s.ID, s.Effet))
		}
	}
	// Recettes qui exigent un permis inconnu : elles restent impossibles.
	for _, r := range next.recipes {
		if r.Permis != "" && !slices.ContainsFunc(next.permits, func(p *items.PermitDef) bool { return p.ID == r.Permis }) {
			next.warnings = append(next.warnings, fmt.Sprintf("recette %s : permis %q inconnu (module absent ou désactivé), elle est impossible", r.ID, r.Permis))
		}
	}
	for _, x := range next.monsters {
		if x.Permis != "" && !slices.ContainsFunc(next.permits, func(p *items.PermitDef) bool { return p.ID == x.Permis }) {
			next.warnings = append(next.warnings, fmt.Sprintf("monstre %s : permis %q inconnu (module absent ou désactivé), personne ne pourra l'attaquer", x.ID, x.Permis))
		}
	}
	// Objets dont l'effet vient d'un module absent : l'effet est ignoré.
	for _, d := range next.catalog.All() {
		if d.Effet != "" && !slices.ContainsFunc(next.effects, func(e *items.EffectDef) bool { return e.ID == d.Effet }) {
			next.warnings = append(next.warnings, fmt.Sprintf("objet %s : effet %q inconnu (module absent ou désactivé), il sera ignoré", d.ID, d.Effet))
		}
	}
	for id := range settings {
		if !slices.Contains(active, id) {
			if _, ok := all[id]; !ok {
				errs = append(errs, fmt.Errorf("réglages pour un module inconnu %q", id))
			}
		}
	}
	if len(errs) > 0 {
		next.closeStates()
		return errors.Join(errs...)
	}
	// Remplacement : on retire l'ancien jeu de modules, on installe le nouveau.
	for _, old := range m.modules {
		m.bus.Unsubscribe(old.ID)
	}
	m.closeStates()
	m.modules, m.commands, m.conditions, m.catalog = next.modules, next.commands, next.conditions, next.catalog
	m.recipes, m.warnings = next.recipes, next.warnings
	m.crops, m.animals, m.effects, m.monsters, m.spells = next.crops, next.animals, next.effects, next.monsters, next.spells
	m.permits = next.permits
	m.npcs = next.npcs
	for _, mod := range m.modules {
		mod.mgr = m
	}
	for _, s := range subs {
		mod, fn := s.mod, s.fn
		m.bus.Subscribe(mod.ID, s.name, func(ctx *sim.Context, name string, data bus.Data) {
			mod.call(ctx, fn, "abonnement "+name, toLua(mod.L, map[string]any(data)))
		})
	}
	return nil
}

type pendingSub struct {
	mod  *Module
	name string
	fn   *lua.LFunction
}

// Close arrête tous les modules.
func (m *Manager) Close() {
	for _, mod := range m.modules {
		m.bus.Unsubscribe(mod.ID)
	}
	m.closeStates()
	m.modules = nil
}

func (m *Manager) closeStates() {
	for _, mod := range m.modules {
		mod.L.Close()
	}
}

// start crée l'interpréteur d'un module et exécute ses scripts.
func (m *Manager) start(man *Manifest, overrides map[string]any) (*Module, []pendingSub, error) {
	settings := map[string]any{}
	for k, s := range man.Reglages {
		settings[k] = s.Defaut
	}
	for k, v := range overrides {
		s, ok := man.Reglages[k]
		if !ok {
			return nil, nil, fmt.Errorf("réglage %q inconnu", k)
		}
		if err := checkValue(s.Type, v); err != nil {
			return nil, nil, fmt.Errorf("réglage %q : %w", k, err)
		}
		settings[k] = v
	}
	mod := &Module{Manifest: man, settings: settings, mgr: m}
	mod.L = newSandbox()
	var subs []pendingSub
	installAPI(mod, &subs)

	files, _ := filepath.Glob(filepath.Join(man.Dir, "*.lua"))
	slices.Sort(files)
	for _, f := range files {
		src, err := os.ReadFile(f)
		if err != nil {
			mod.L.Close()
			return nil, nil, err
		}
		ctx, cancel := context.WithTimeout(context.Background(), loadTimeout)
		mod.L.SetContext(ctx)
		fn, err := mod.L.Load(strings.NewReader(string(src)), filepath.Base(f))
		if err == nil {
			mod.L.Push(fn)
			err = mod.L.PCall(0, 0, nil)
		}
		mod.L.RemoveContext()
		cancel()
		if err != nil {
			mod.L.Close()
			return nil, nil, fmt.Errorf("%s : %w", filepath.Base(f), err)
		}
	}
	return mod, subs, nil
}

// newSandbox crée un interpréteur Lua sans accès aux fichiers ni au
// système : base (sans chargement de fichiers), table, string, math.
func newSandbox() *lua.LState {
	L := lua.NewState(lua.Options{SkipOpenLibs: true, CallStackSize: 256, RegistryMaxSize: 1 << 16})
	for _, lib := range []struct {
		name string
		fn   lua.LGFunction
	}{
		{lua.BaseLibName, lua.OpenBase},
		{lua.TabLibName, lua.OpenTable},
		{lua.StringLibName, lua.OpenString},
		{lua.MathLibName, lua.OpenMath},
	} {
		L.Push(L.NewFunction(lib.fn))
		L.Push(lua.LString(lib.name))
		L.Call(1, 0)
	}
	for _, name := range []string{"dofile", "loadfile", "load", "loadstring", "require", "module",
		"getfenv", "setfenv", "collectgarbage", "rawequal", "rawget", "rawset", "newproxy", "_printregs"} {
		L.SetGlobal(name, lua.LNil)
	}
	return L
}

// call exécute une fonction Lua du module avec une limite de temps. Les
// erreurs sont journalisées ; ret est la valeur renvoyée (ou LNil).
func (mod *Module) call(ctx *sim.Context, fn *lua.LFunction, what string, args ...lua.LValue) (lua.LValue, error) {
	prev := mod.ctx
	mod.ctx = ctx
	defer func() { mod.ctx = prev }()
	// Appels imbriqués (un abonné qui émet un événement écouté par le même
	// module) : le délai du premier appel s'applique.
	if prev == nil {
		c, cancel := context.WithTimeout(context.Background(), callTimeout)
		defer cancel()
		mod.L.SetContext(c)
		defer mod.L.RemoveContext()
	}
	err := mod.L.CallByParam(lua.P{Fn: fn, NRet: 1, Protect: true}, args...)
	if err != nil {
		mod.mgr.log.Error("erreur Lua", "module", mod.ID, "appel", what, "erreur", err)
		return lua.LNil, err
	}
	ret := mod.L.Get(-1)
	mod.L.Pop(1)
	return ret, nil
}

// --- Commandes et conditions pour les événements ---

// HasCommand indique si une commande Lua existe (« module.nom »).
func (m *Manager) HasCommand(name string) bool { _, ok := m.commands[name]; return ok }

// HasCondition indique si une condition Lua existe.
func (m *Manager) HasCondition(name string) bool { _, ok := m.conditions[name]; return ok }

// CommandNames : commandes Lua des modules actifs, triées.
func (m *Manager) CommandNames() []string { return slices.Sorted(maps.Keys(m.commands)) }

// ConditionNames : conditions Lua des modules actifs, triées.
func (m *Manager) ConditionNames() []string { return slices.Sorted(maps.Keys(m.conditions)) }

// CallCommand exécute une commande Lua pour un personnage. Si elle renvoie
// un texte, il est affiché comme un message.
func (m *Manager) CallCommand(ctx *sim.Context, entity ecs.EntityID, name string, args map[string]any) (string, error) {
	f, ok := m.commands[name]
	if !ok {
		return "", fmt.Errorf("commande Lua %q inconnue (module désactivé ?)", name)
	}
	ret, err := f.mod.call(ctx, f.fn, "commande "+name, lua.LNumber(entity), toLua(f.mod.L, args))
	if err != nil {
		return "", err
	}
	if s, ok := ret.(lua.LString); ok {
		return string(s), nil
	}
	return "", nil
}

// TestCondition évalue une condition Lua pour un personnage.
func (m *Manager) TestCondition(ctx *sim.Context, entity ecs.EntityID, name string, args map[string]any) (bool, error) {
	f, ok := m.conditions[name]
	if !ok {
		return false, fmt.Errorf("condition Lua %q inconnue (module désactivé ?)", name)
	}
	ret, err := f.mod.call(ctx, f.fn, "condition "+name, lua.LNumber(entity), toLua(f.mod.L, args))
	if err != nil {
		return false, err
	}
	return lua.LVAsBool(ret), nil
}
