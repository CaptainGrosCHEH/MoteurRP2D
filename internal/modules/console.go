package modules

import (
	"context"
	"fmt"
	"strings"
	"time"

	lua "github.com/yuin/gopher-lua"

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/ecs"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/sim"
)

// ConsoleModule : identifiant du bac à sable de la console (aucun module).
const ConsoleModule = "console"

// consoleTimeout : durée maximale d'un extrait lancé depuis la console.
const consoleTimeout = time.Second

// ConsoleResult : résultat d'un extrait Lua lancé depuis l'administration.
type ConsoleResult struct {
	Sortie   []string `json:"sortie"`           // lignes écrites par print
	Resultat string   `json:"resultat"`         // valeurs renvoyées
	Erreur   string   `json:"erreur,omitempty"` // erreur de compilation ou d'exécution
	Duree    string   `json:"duree"`
}

// RunConsole exécute un extrait Lua avec l'API « jeu », dans l'interpréteur
// d'un module (ses fonctions globales sont alors appelables) ou, avec
// module = « console », dans un bac à sable neuf. La variable « moi » vaut
// l'entité donnée (0 : aucune). print est capturé. À appeler dans la boucle
// de simulation : l'extrait agit sur le monde réel.
func (m *Manager) RunConsole(ctx *sim.Context, module, code string, me ecs.EntityID) (res ConsoleResult) {
	start := time.Now()
	defer func() { res.Duree = time.Since(start).Round(time.Microsecond).String() }()

	var mod *Module
	if module == ConsoleModule || module == "" {
		mod = &Module{Manifest: &Manifest{ID: ConsoleModule}, settings: map[string]any{}, mgr: m}
		mod.L = newSandbox()
		defer mod.L.Close()
		var subs []pendingSub
		installAPI(mod, &subs)
		// Ce que l'extrait déclarerait (commandes, conditions) disparaît avec lui.
		defer func() {
			for k := range m.commands {
				if strings.HasPrefix(k, ConsoleModule+".") {
					delete(m.commands, k)
				}
			}
			for k := range m.conditions {
				if strings.HasPrefix(k, ConsoleModule+".") {
					delete(m.conditions, k)
				}
			}
		}()
	} else {
		for _, x := range m.modules {
			if x.ID == module {
				mod = x
			}
		}
		if mod == nil {
			res.Erreur = fmt.Sprintf("module %q inconnu ou inactif", module)
			return res
		}
	}
	L := mod.L
	oldPrint, oldMe := L.GetGlobal("print"), L.GetGlobal("moi")
	L.SetGlobal("print", L.NewFunction(func(L *lua.LState) int {
		var parts []string
		for i := 1; i <= L.GetTop(); i++ {
			parts = append(parts, L.ToStringMeta(L.Get(i)).String())
		}
		if len(res.Sortie) < 200 {
			res.Sortie = append(res.Sortie, strings.Join(parts, "\t"))
		}
		return 0
	}))
	L.SetGlobal("moi", lua.LNumber(me))
	defer func() { L.SetGlobal("print", oldPrint); L.SetGlobal("moi", oldMe) }()

	// « 1 + 1 » s'évalue comme « return 1 + 1 ».
	fn, err := L.Load(strings.NewReader("return "+code), "console")
	if err != nil {
		fn, err = L.Load(strings.NewReader(code), "console")
	}
	if err != nil {
		res.Erreur = err.Error()
		return res
	}
	prev := mod.ctx
	mod.ctx = ctx
	defer func() { mod.ctx = prev }()
	c, cancel := context.WithTimeout(context.Background(), consoleTimeout)
	defer cancel()
	L.SetContext(c)
	defer L.RemoveContext()
	top := L.GetTop()
	L.Push(fn)
	if err := L.PCall(0, lua.MultRet, nil); err != nil {
		res.Erreur, _, _ = strings.Cut(err.Error(), "\nstack traceback")
		L.SetTop(top)
		return res
	}
	var vals []string
	for i := top + 1; i <= L.GetTop(); i++ {
		vals = append(vals, show(L.Get(i), 0))
	}
	L.SetTop(top)
	res.Resultat = strings.Join(vals, ", ")
	return res
}

// show : représentation lisible d'une valeur Lua (tables comprises).
func show(v lua.LValue, depth int) string {
	switch x := v.(type) {
	case lua.LString:
		return fmt.Sprintf("%q", string(x))
	case *lua.LTable:
		if depth > 3 {
			return "{…}"
		}
		var parts []string
		x.ForEach(func(k, val lua.LValue) {
			if len(parts) < 50 {
				parts = append(parts, fmt.Sprintf("%s = %s", k.String(), show(val, depth+1)))
			}
		})
		return "{" + strings.Join(parts, ", ") + "}"
	}
	return v.String()
}
