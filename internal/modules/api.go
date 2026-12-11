package modules

import (
	"fmt"
	"math"
	"slices"

	lua "github.com/yuin/gopher-lua"

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/bus"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/clock"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/core"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/economy"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/ecs"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/items"
)

// installAPI crée la table globale « jeu » du module. Les fonctions qui
// touchent au monde ne sont utilisables que pendant un appel venu de la
// boucle (abonnement, commande, condition), pas au chargement du script.
func installAPI(mod *Module, subs *[]pendingSub) {
	L := mod.L
	jeu := L.NewTable()
	set := func(name string, fn lua.LGFunction) { L.SetField(jeu, name, L.NewFunction(fn)) }

	world := func() *ecs.World {
		if mod.ctx == nil {
			L.RaiseError("le monde n'est accessible que pendant un événement (pas au chargement du script)")
		}
		return mod.ctx.World
	}
	entity := func(n int) ecs.EntityID {
		v := L.CheckNumber(n)
		if v < 0 || v != lua.LNumber(math.Trunc(float64(v))) {
			L.ArgError(n, "identifiant d'entité attendu")
		}
		return ecs.EntityID(v)
	}

	// jeu.on(nom, fonction(donnees)) : s'abonner à un événement du bus.
	set("on", func(L *lua.LState) int {
		*subs = append(*subs, pendingSub{mod: mod, name: L.CheckString(1), fn: L.CheckFunction(2)})
		return 0
	})
	// jeu.emettre(nom, table) : publier un événement sur le bus.
	set("emettre", func(L *lua.LState) int {
		name := L.CheckString(1)
		data := bus.Data{}
		if t, ok := L.Get(2).(*lua.LTable); ok {
			if m, ok := fromLua(t).(map[string]any); ok {
				data = m
			}
		}
		if mod.ctx == nil {
			L.RaiseError("jeu.emettre n'est utilisable que pendant un événement")
		}
		data["source"] = mod.ID
		mod.mgr.bus.Publish(mod.ctx, name, data)
		return 0
	})
	// jeu.commande(nom, fonction(entite, args)) : commande utilisable dans
	// les événements sous le nom « module.nom ». Si elle renvoie un texte,
	// il est affiché.
	set("commande", func(L *lua.LState) int {
		name := mod.ID + "." + L.CheckString(1)
		mod.mgr.commands[name] = luaFn{mod, L.CheckFunction(2)}
		return 0
	})
	// jeu.condition(nom, fonction(entite, args) -> booléen).
	set("condition", func(L *lua.LState) int {
		name := mod.ID + "." + L.CheckString(1)
		mod.mgr.conditions[name] = luaFn{mod, L.CheckFunction(2)}
		return 0
	})
	// jeu.journal(texte) ; print écrit aussi dans le journal.
	logFn := func(L *lua.LState) int {
		var parts []any
		for i := 1; i <= L.GetTop(); i++ {
			parts = append(parts, L.Get(i).String())
		}
		mod.mgr.log.Info("module : "+fmt.Sprint(parts...), "module", mod.ID)
		return 0
	}
	set("journal", logFn)
	L.SetGlobal("print", L.NewFunction(logFn))
	// jeu.reglage(cle).
	set("reglage", func(L *lua.LState) int {
		k := L.CheckString(1)
		v, ok := mod.settings[k]
		if !ok {
			L.ArgError(1, fmt.Sprintf("réglage %q inconnu", k))
		}
		L.Push(toLua(L, v))
		return 1
	})
	// jeu.heure() -> {jour, heure, minute, periode, lumiere}.
	set("heure", func(L *lua.LState) int {
		world()
		c := mod.ctx.Clock
		h, mn := c.TimeOfDay()
		sky := map[string]any{"jour": float64(c.Day()), "heure": float64(h), "minute": float64(mn),
			"periode": c.Period().String(), "lumiere": c.Light()}
		if s := core.Sky(world()); s != nil {
			sky["saison"], sky["meteo"] = s.Saison, s.Meteo
		}
		L.Push(toLua(L, sky))
		return 1
	})
	// jeu.meteo([temps[, heures]]) -> temps actuel ; avec un temps (clair,
	// nuageux, pluie, orage, neige, brouillard), le fixe pour quelques heures
	// de jeu (2 par défaut).
	set("meteo", func(L *lua.LState) int {
		w := world()
		sky := core.SkyOf(w)
		if L.GetTop() >= 1 {
			kind := L.CheckString(1)
			if !slices.Contains([]string{"clair", "nuageux", "pluie", "orage", "neige", "brouillard"}, kind) {
				L.ArgError(1, "temps inconnu : clair, nuageux, pluie, orage, neige ou brouillard")
			}
			hours := L.OptNumber(2, 2)
			sky.Meteo = kind
			sky.Jusqua = mod.ctx.Clock.GameTimeMs() + int64(float64(hours)*float64(clock.MsPerHour))
		}
		L.Push(lua.LString(sky.Meteo))
		return 1
	})
	// jeu.besoin(pnj, besoin[, valeur]) -> niveau (0 à 100) d'un besoin d'un
	// PNJ nommé, nil s'il ne l'a pas ; avec une valeur, le fixe d'abord.
	set("besoin", func(L *lua.LState) int {
		p := ecs.Get[core.PNJ](world(), entity(1))
		need := L.CheckString(2)
		if p == nil || p.Besoins == nil {
			L.Push(lua.LNil)
			return 1
		}
		v, ok := p.Besoins[need]
		if !ok {
			L.Push(lua.LNil)
			return 1
		}
		if L.GetTop() >= 3 {
			v = min(max(float64(L.CheckNumber(3)), 0), 100)
			p.Besoins[need] = v
			mod.ctx.RequestSave()
		}
		L.Push(lua.LNumber(v))
		return 1
	})
	// jeu.permis(entite, permis) -> vrai si le personnage a ce permis en
	// vigueur au registre (« identite » : sa pièce d'identité).
	set("permis", func(L *lua.LState) int {
		L.Push(lua.LBool(core.HasPermit(world(), entity(1), L.CheckString(2), mod.ctx.Clock.Day())))
		return 1
	})
	// jeu.donner_permis(entite, permis[, jours]) -> numéro au registre.
	// Délivré gratuitement (récompense, quête), sans pièce d'identité exigée ;
	// jours : durée (celle du permis par défaut, 0 : sans limite).
	set("donner_permis", func(L *lua.LState) int {
		w, id, pid := world(), entity(1), L.CheckString(2)
		def := mod.mgr.Permit(pid)
		if def == nil {
			L.ArgError(2, fmt.Sprintf("permis %q inconnu", pid))
		}
		if !w.Alive(id) || !ecs.Has[core.Nom](w, id) {
			L.ArgError(1, "personnage inconnu")
		}
		days := int(L.OptNumber(3, lua.LNumber(def.DureeJours)))
		day := mod.ctx.Clock.Day()
		d := core.Document{Type: core.DocPermit, Titulaire: id, TitulaireNom: core.NameOf(w, id),
			Permis: def.ID, PermisNom: def.Nom, Emetteur: "Registre de la commune (" + mod.ID + ")"}
		if days > 0 {
			d.Expire = day + int64(days) - 1
		}
		num := core.IssuePaper(w, d, day)
		if inv := ecs.Get[core.Inventaire](w, id); inv != nil {
			items.AddRef(inv, items.ItemPermit, uint64(num))
		}
		mod.ctx.RequestSave()
		L.Push(lua.LNumber(num))
		return 1
	})
	// jeu.retirer_permis(entite, permis[, motif]) -> nombre de permis retirés.
	set("retirer_permis", func(L *lua.LState) int {
		n := core.RevokePermit(world(), entity(1), L.CheckString(2), L.OptString(3, "retiré par l'autorité"), mod.ctx.Clock.Day())
		if n > 0 {
			mod.ctx.RequestSave()
		}
		L.Push(lua.LNumber(n))
		return 1
	})
	// jeu.nom(entite).
	set("nom", func(L *lua.LState) int {
		L.Push(lua.LString(core.NameOf(world(), entity(1))))
		return 1
	})
	// jeu.position(entite) -> {carte, x, y} ou nil.
	set("position", func(L *lua.LState) int {
		p := ecs.Get[core.Position](world(), entity(1))
		if p == nil {
			L.Push(lua.LNil)
			return 1
		}
		L.Push(toLua(L, map[string]any{"carte": p.Carte, "x": p.X, "y": p.Y}))
		return 1
	})
	// jeu.joueurs() -> liste des personnages en jeu.
	set("joueurs", func(L *lua.LState) int {
		w := world()
		t := L.NewTable()
		ecs.Each2(w, func(id ecs.EntityID, _ *core.Joueur, _ *core.Connecte) { t.Append(lua.LNumber(id)) })
		L.Push(t)
		return 1
	})
	// jeu.notifier(entite, texte) ; jeu.annoncer(texte) à tous les joueurs.
	set("notifier", func(L *lua.LState) int {
		world()
		if n := mod.mgr.notifier; n != nil {
			n.Notify(entity(1), L.CheckString(2))
		}
		return 0
	})
	set("annoncer", func(L *lua.LState) int {
		world()
		if n := mod.mgr.notifier; n != nil {
			n.Broadcast(L.CheckString(1))
		}
		return 0
	})
	// jeu.interrupteur(entite, nom [, valeur]) ; entite = 0 pour le monde.
	memory := func(id ecs.EntityID) *core.Memoire {
		w := world()
		if id == 0 {
			return core.WorldMemory(w)
		}
		if !w.Alive(id) {
			L.ArgError(1, "entité inexistante")
		}
		return core.MemoryOf(w, id)
	}
	set("interrupteur", func(L *lua.LState) int {
		m := memory(entity(1))
		name := L.CheckString(2)
		if L.GetTop() >= 3 {
			m.SetSwitch(name, lua.LVAsBool(L.Get(3)))
			return 0
		}
		L.Push(lua.LBool(m.Switch(name)))
		return 1
	})
	// jeu.variable(entite, nom [, valeur]) ; entite = 0 pour le monde.
	set("variable", func(L *lua.LState) int {
		m := memory(entity(1))
		name := L.CheckString(2)
		if L.GetTop() >= 3 {
			m.SetVar(name, int(L.CheckNumber(3)))
			return 0
		}
		L.Push(lua.LNumber(m.Var(name)))
		return 1
	})
	// jeu.donnee(entite, cle [, valeur]) : donnée propre à ce module,
	// sauvegardée avec le monde (nombre, texte, booléen ou table simple ;
	// nil efface). entite = 0 pour une donnée globale du module.
	set("donnee", func(L *lua.LState) int {
		w := world()
		id := entity(1)
		key := L.CheckString(2)
		if id == 0 {
			var g ecs.EntityID
			ecs.Each(w, func(e ecs.EntityID, _ *core.MondeGlobal) {
				if g == 0 {
					g = e
				}
			})
			if g == 0 {
				core.WorldMemory(w) // crée l'entité du monde
				ecs.Each(w, func(e ecs.EntityID, _ *core.MondeGlobal) { g = e })
			}
			id = g
		}
		if !w.Alive(id) {
			L.ArgError(1, "entité inexistante")
		}
		d := ecs.Get[core.DonneesModules](w, id)
		if L.GetTop() < 3 {
			if d == nil || (*d)[mod.ID] == nil {
				L.Push(lua.LNil)
			} else {
				L.Push(toLua(L, (*d)[mod.ID][key]))
			}
			return 1
		}
		if d == nil {
			ecs.Add(w, id, core.DonneesModules{})
			d = ecs.Get[core.DonneesModules](w, id)
		}
		v := L.Get(3)
		if v == lua.LNil {
			if (*d)[mod.ID] != nil {
				delete((*d)[mod.ID], key)
				if len((*d)[mod.ID]) == 0 {
					delete(*d, mod.ID)
				}
			}
			return 0
		}
		if (*d)[mod.ID] == nil {
			(*d)[mod.ID] = map[string]any{}
		}
		(*d)[mod.ID][key] = fromLua(v)
		return 0
	})
	// --- Objets ---
	bag := func(n int) *core.Inventaire {
		w := world()
		inv := ecs.Get[core.Inventaire](w, entity(n))
		if inv == nil {
			L.ArgError(n, "cette entité n'a pas d'inventaire")
		}
		return inv
	}
	// jeu.objet(id) -> {id, nom, description, icone, tags, pile_max, emplacement} ou nil.
	set("objet", func(L *lua.LState) int {
		d, ok := mod.mgr.catalog.Get(L.CheckString(1))
		if !ok {
			L.Push(lua.LNil)
			return 1
		}
		tags := make([]any, 0, len(d.Tags))
		for _, t := range d.Tags {
			tags = append(tags, t)
		}
		L.Push(toLua(L, map[string]any{"id": d.ID, "nom": d.Nom, "description": d.Description, "icone": d.Icone,
			"tags": tags, "pile_max": float64(d.PileMax), "emplacement": d.Emplacement}))
		return 1
	})
	// jeu.donner(entite, objet, quantite) -> nombre qui n'a pas tenu dans le sac.
	set("donner", func(L *lua.LState) int {
		inv := bag(1)
		id := L.CheckString(2)
		if !mod.mgr.catalog.Has(id) {
			L.ArgError(2, fmt.Sprintf("objet %q inconnu", id))
		}
		n := int(L.OptNumber(3, 1))
		if n < 1 {
			L.ArgError(3, "quantité positive attendue")
		}
		L.Push(lua.LNumber(mod.mgr.catalog.Add(inv, id, n)))
		return 1
	})
	// jeu.retirer(entite, objet, quantite) -> vrai si tout a été retiré.
	set("retirer", func(L *lua.LState) int {
		inv := bag(1)
		L.Push(lua.LBool(items.Remove(inv, L.CheckString(2), int(L.OptNumber(3, 1)))))
		return 1
	})
	// jeu.compter(entite, objet) -> nombre d'exemplaires dans le sac.
	set("compter", func(L *lua.LState) int {
		inv := bag(1)
		L.Push(lua.LNumber(items.Count(inv, L.CheckString(2))))
		return 1
	})
	// jeu.a_tag(entite, tag) -> vrai si le sac ou l'équipement contient un objet portant ce tag.
	set("a_tag", func(L *lua.LState) int {
		w := world()
		e := entity(1)
		L.Push(lua.LBool(mod.mgr.catalog.HasTag(ecs.Get[core.Inventaire](w, e), ecs.Get[core.Equipement](w, e), L.CheckString(2))))
		return 1
	})

	// --- Monnaie (toutes les opérations passent par le grand livre) ---
	ledger := func() *economy.Ledger {
		world()
		if mod.mgr.ledger == nil {
			L.RaiseError("la monnaie n'est pas active")
		}
		return mod.mgr.ledger
	}
	motif := func(n int) string {
		return "module " + mod.ID + " : " + L.OptString(n, "sans motif")
	}
	// jeu.solde(entite).
	set("solde", func(L *lua.LState) int {
		L.Push(lua.LNumber(economy.Balance(world(), entity(1))))
		return 1
	})
	// jeu.crediter(entite, montant, motif) : crée de la monnaie (récompense).
	set("crediter", func(L *lua.LState) int {
		err := ledger().Mint(mod.ctx, entity(1), int(L.CheckNumber(2)), motif(3))
		L.Push(lua.LBool(err == nil))
		return 1
	})
	// jeu.debiter(entite, montant, motif) -> vrai si payé (l'argent va au puits).
	set("debiter", func(L *lua.LState) int {
		err := ledger().Burn(mod.ctx, entity(1), int(L.CheckNumber(2)), motif(3))
		L.Push(lua.LBool(err == nil))
		return 1
	})
	// jeu.transferer(de, vers, montant, motif) -> vrai si fait.
	set("transferer", func(L *lua.LState) int {
		err := ledger().Transfer(mod.ctx, entity(1), entity(2), int(L.CheckNumber(3)), motif(4))
		L.Push(lua.LBool(err == nil))
		return 1
	})

	// jeu.module : identifiant du module ; jeu.actif(id) : un autre module
	// est-il actif ? (pour les dépendances optionnelles).
	L.SetField(jeu, "module", lua.LString(mod.ID))
	set("actif", func(L *lua.LState) int {
		id := L.CheckString(1)
		on := slices.ContainsFunc(mod.mgr.modules, func(m *Module) bool { return m.ID == id })
		L.Push(lua.LBool(on || id == mod.ID))
		return 1
	})
	L.SetGlobal("jeu", jeu)
}

// toLua convertit une valeur Go simple en valeur Lua.
func toLua(L *lua.LState, v any) lua.LValue {
	switch x := v.(type) {
	case nil:
		return lua.LNil
	case bool:
		return lua.LBool(x)
	case string:
		return lua.LString(x)
	case float64:
		return lua.LNumber(x)
	case int:
		return lua.LNumber(x)
	case int64:
		return lua.LNumber(x)
	case uint64:
		return lua.LNumber(x)
	case ecs.EntityID:
		return lua.LNumber(x)
	case []any:
		t := L.NewTable()
		for _, e := range x {
			t.Append(toLua(L, e))
		}
		return t
	case map[string]any:
		t := L.NewTable()
		for k, e := range x {
			t.RawSetString(k, toLua(L, e))
		}
		return t
	case bus.Data:
		return toLua(L, map[string]any(x))
	}
	return lua.LString(fmt.Sprint(v))
}

// fromLua convertit une valeur Lua en valeur Go simple (les tables à clés
// 1..n deviennent des listes, les autres des objets ; les fonctions sont
// ignorées).
func fromLua(v lua.LValue) any {
	switch x := v.(type) {
	case lua.LBool:
		return bool(x)
	case lua.LString:
		return string(x)
	case lua.LNumber:
		return float64(x)
	case *lua.LTable:
		if n := x.Len(); n > 0 {
			list := make([]any, 0, n)
			for i := 1; i <= n; i++ {
				list = append(list, fromLua(x.RawGetInt(i)))
			}
			return list
		}
		m := map[string]any{}
		x.ForEach(func(k, val lua.LValue) {
			if ks, ok := k.(lua.LString); ok {
				if g := fromLua(val); g != nil {
					m[string(ks)] = g
				}
			}
		})
		return m
	}
	return nil
}
