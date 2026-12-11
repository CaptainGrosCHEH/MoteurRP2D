package gameplay

import (
	"fmt"
	"math"
	"slices"
	"strconv"

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/bus"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/clock"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/core"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/ecs"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/items"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/protocol"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/sim"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/tilemap"
)

// Actions sur les cultures et les animaux (réservées au propriétaire ou au
// locataire du terrain).
const (
	ActionReap     = "cueillir"  // culture mûre
	ActionWater    = "arroser"   // culture qui a soif
	ActionUproot   = "arracher"  // culture en pousse
	ActionFeed     = "nourrir"   // animal
	ActionCollect  = "collecter" // production d'un animal
	ActionTakeBack = "reprendre" // l'animal revient dans le sac
)

// Événements publiés sur le bus.
const (
	EventSown         = "culture_semee"        // {entite, culture, propriete}
	EventReaped       = "culture_recoltee"     // {entite, culture, objet, quantite}
	EventAnimalPlaced = "animal_installe"      // {entite, animal, propriete}
	EventFed          = "animal_nourri"        // {entite, animal, objet}
	EventCollected    = "production_collectee" // {entite, animal, objet, quantite}
)

const (
	waterEvery  = 24 * clock.MsPerHour // une culture arrosée pousse pendant un jour
	thirstyFrom = 12 * clock.MsPerHour // on peut l'arroser de nouveau après 12 h
	feedEvery   = 24 * clock.MsPerHour // un animal nourri produit pendant un jour
	hungryFrom  = 12 * clock.MsPerHour
	animalSpeed = 1.2 // cases par seconde
)

func (e *Engine) cropBySeed(item string) *items.CropDef {
	if e.mods == nil {
		return nil
	}
	for _, c := range e.mods.Crops() {
		if c.Graine == item {
			return c
		}
	}
	return nil
}

func (e *Engine) cropDef(id string) *items.CropDef {
	if e.mods == nil {
		return nil
	}
	for _, c := range e.mods.Crops() {
		if c.ID == id {
			return c
		}
	}
	return nil
}

func (e *Engine) animalByItem(item string) *items.AnimalDef {
	if e.mods == nil {
		return nil
	}
	for _, a := range e.mods.Animals() {
		if a.Objet == item {
			return a
		}
	}
	return nil
}

func (e *Engine) animalDef(id string) *items.AnimalDef {
	if e.mods == nil {
		return nil
	}
	for _, a := range e.mods.Animals() {
		if a.ID == id {
			return a
		}
	}
	return nil
}

// cellTaken : un objet posé ou une culture occupe déjà la case.
func cellTaken(w *ecs.World, carte string, c tilemap.Cell) bool {
	taken := false
	check := func(p *core.Position) {
		if p.Carte == carte && p.Cell() == c {
			taken = true
		}
	}
	ecs.Each2(w, func(_ ecs.EntityID, _ *core.ObjetPose, p *core.Position) { check(p) })
	ecs.Each2(w, func(_ ecs.EntityID, _ *core.Culture, p *core.Position) { check(p) })
	return taken
}

// plantOrInstall : l'objet posé est une graine ou un animal ; crée la
// culture ou l'animal. Renvoie faux pour un objet ordinaire.
func (e *Engine) plantOrInstall(ctx *sim.Context, id, pid ecs.EntityID, d *items.Def, carte string, c tilemap.Cell) bool {
	w := ctx.World
	prop := core.NameOf(w, pid)
	if crop := e.cropBySeed(d.ID); crop != nil {
		if season, _ := SkyNow(w); len(crop.Saisons) > 0 && season != "" && !slices.Contains(crop.Saisons, season) {
			e.notify(id, fmt.Sprintf("Ce n'est pas la saison pour semer « %s » (%s).", crop.Nom, seasonList(crop.Saisons)))
			if bag := ecs.Get[core.Inventaire](w, id); bag != nil {
				e.catalog().Add(bag, d.ID, 1) // la graine est rendue
			}
			return true
		}
		oid := w.NewEntity()
		ecs.Add(w, oid, core.At(carte, c))
		ecs.Add(w, oid, core.Nom{Valeur: crop.Nom})
		ecs.Add(w, oid, core.Apparence{Sprite: "icone:" + crop.Etapes[0]})
		ecs.Add(w, oid, core.Culture{Plante: crop.ID, Propriete: pid, SemePar: id})
		e.publish(ctx, EventSown, bus.Data{"entite": uint64(id), "culture": crop.ID, "propriete": prop})
		return true
	}
	if a := e.animalByItem(d.ID); a != nil {
		oid := w.NewEntity()
		ecs.Add(w, oid, core.At(carte, c))
		ecs.Add(w, oid, core.Nom{Valeur: a.Nom})
		ecs.Add(w, oid, core.Apparence{Sprite: "icone:" + a.Icone})
		ecs.Add(w, oid, core.Trajet{Vitesse: animalSpeed})
		ecs.Add(w, oid, core.Animal{Espece: a.ID, Propriete: pid, InstallePar: id, Hasard: uint64(oid)*0x9E3779B97F4A7C15 + 1, Pause: 2})
		e.publish(ctx, EventAnimalPlaced, bus.Data{"entite": uint64(id), "animal": a.ID, "propriete": prop})
		return true
	}
	return false
}

// --- Croissance, production, promenade ---

// FarmSystem fait pousser les cultures, produire les animaux nourris et
// promener les animaux sur leur terrain. À placer avant le déplacement.
func (e *Engine) FarmSystem() sim.System {
	return sim.SystemFunc{SystemName: "jeu.ferme", Fn: func(ctx *sim.Context) {
		w := ctx.World
		now := ctx.Clock.GameTimeMs()
		dh := ctx.Step.DeltaHours()
		season, wx := SkyNow(w)
		growth := 1.0
		if g, ok := cropGrowth[season]; ok {
			growth = g
		}
		raining := wx == "pluie" || wx == "orage"
		ecs.Each2(w, func(cid ecs.EntityID, c *core.Culture, ap *core.Apparence) {
			def := e.cropDef(c.Plante)
			if def == nil {
				return // module désactivé : la culture attend
			}
			if raining && e.outdoors(w, cid) {
				c.ArroseeA = now // la pluie arrose
			}
			if !def.Mature(c.Croissance) && (!def.Arrosage || (c.ArroseeA > 0 && now-c.ArroseeA < waterEvery)) {
				c.Croissance = math.Min(c.Croissance+dh*growth, float64(def.Heures))
			}
			if s := "icone:" + def.Stage(c.Croissance); ap.Sprite != s {
				ap.Sprite = s
			}
		})
		ecs.Each(w, func(id ecs.EntityID, a *core.Animal) {
			def := e.animalDef(a.Espece)
			if def == nil {
				return
			}
			if a.NourriA > 0 && now-a.NourriA < feedEvery && a.Pret < def.Max() {
				a.Progression += dh
				if a.Progression >= float64(def.Heures) {
					a.Progression -= float64(def.Heures)
					a.Pret = min(a.Pret+def.Qty(), def.Max())
				}
			}
			e.wander(ctx, id, a)
		})
	}}
}

// rnd : générateur splitmix64 de l'animal (déterministe, sauvegardé).
func rnd(a *core.Animal, n int) int {
	a.Hasard += 0x9E3779B97F4A7C15
	z := a.Hasard
	z = (z ^ (z >> 30)) * 0xBF58476D1CE4E5B9
	z = (z ^ (z >> 27)) * 0x94D049BB133111EB
	return int((z ^ (z >> 31)) % uint64(n))
}

// wander : de temps en temps, l'animal fait un pas vers une case voisine
// libre de son terrain.
func (e *Engine) wander(ctx *sim.Context, id ecs.EntityID, a *core.Animal) {
	w := ctx.World
	t, p := ecs.Get[core.Trajet](w, id), ecs.Get[core.Position](w, id)
	if t == nil || p == nil || len(t.Chemin) > 0 {
		return
	}
	if a.Pause > 0 {
		a.Pause -= ctx.Step.RealSeconds
		return
	}
	a.Pause = 3 + float64(rnd(a, 50))/10 // 3 à 8 secondes
	m, ok := e.atlas.Get(p.Carte)
	if !ok {
		return
	}
	here := p.Cell()
	dirs := []tilemap.Cell{{X: 1}, {X: -1}, {Y: 1}, {Y: -1}}
	d := dirs[rnd(a, len(dirs))]
	next := tilemap.Cell{X: here.X + d.X, Y: here.Y + d.Y}
	if m.Walkable(next) && e.PropertyAt(w, p.Carte, next) == a.Propriete && !cellTaken(w, p.Carte, next) {
		t.Chemin = []tilemap.Cell{next}
	}
}

// --- Actions ---

func pct(v, total float64) int { return int(math.Round(100 * v / total)) }

// farmActions : actions sur les cultures (case voisine) et les animaux
// (à portée) du joueur ou de son terrain.
func (e *Engine) farmActions(w *ecs.World, id ecs.EntityID, pos *core.Position) []protocol.Action {
	var list []protocol.Action
	here := pos.Cell()
	ecs.Each2(w, func(oid ecs.EntityID, c *core.Culture, cp *core.Position) {
		cc := cp.Cell()
		if cp.Carte != pos.Carte || max(abs(cc.X-here.X), abs(cc.Y-here.Y)) > 1 || !hasRights(w, id, c.Propriete) {
			return
		}
		def := e.cropDef(c.Plante)
		if def == nil {
			return
		}
		target := "entite:" + strconv.FormatUint(uint64(oid), 10)
		if def.Mature(c.Croissance) {
			list = append(list, protocol.Action{ID: ActionReap, Libelle: "Récolter « " + def.Nom + " »", Cible: target})
			return
		}
		if def.Arrosage && (c.ArroseeA == 0 || e.now-c.ArroseeA >= thirstyFrom) {
			list = append(list, protocol.Action{ID: ActionWater, Libelle: "Arroser « " + def.Nom + " »", Cible: target})
		}
		list = append(list, protocol.Action{ID: ActionUproot,
			Libelle: fmt.Sprintf("Arracher « %s » (%d %%)", def.Nom, pct(c.Croissance, float64(def.Heures))), Cible: target})
	})
	ecs.Each2(w, func(oid ecs.EntityID, a *core.Animal, ap *core.Position) {
		if ap.Carte != pos.Carte || math.Hypot(ap.X-pos.X, ap.Y-pos.Y) > entityRange || !hasRights(w, id, a.Propriete) {
			return
		}
		def := e.animalDef(a.Espece)
		if def == nil {
			return
		}
		target := "entite:" + strconv.FormatUint(uint64(oid), 10)
		if a.Pret > 0 {
			name := def.Produit
			if d, ok := e.catalog().Get(def.Produit); ok {
				name = d.Nom
			}
			list = append(list, protocol.Action{ID: ActionCollect,
				Libelle: fmt.Sprintf("Collecter : %s × %d (%s)", name, a.Pret, def.Nom), Cible: target})
		}
		if def.Nourriture != "" && (a.NourriA == 0 || e.now-a.NourriA >= hungryFrom) {
			list = append(list, protocol.Action{ID: ActionFeed, Libelle: "Nourrir « " + def.Nom + " »", Cible: target})
		}
		list = append(list, protocol.Action{ID: ActionTakeBack, Libelle: "Reprendre « " + def.Nom + " »", Cible: target})
	})
	return list
}

// farmAct exécute une action de ferme (déjà vérifiée comme disponible).
func (e *Engine) farmAct(ctx *sim.Context, id ecs.EntityID, action, target string) bool {
	w := ctx.World
	oid := parseEntity(target, "entite:")
	now := ctx.Clock.GameTimeMs()
	cat := e.catalog()
	bag, eq := ecs.Get[core.Inventaire](w, id), ecs.Get[core.Equipement](w, id)
	switch action {
	case ActionReap:
		c := ecs.Get[core.Culture](w, oid)
		def := e.cropDef(c.Plante)
		gifts := []core.Pile{{Objet: def.Produit, Quantite: def.Qty()}}
		if def.Graines > 0 {
			gifts = append(gifts, core.Pile{Objet: def.Graine, Quantite: def.Graines})
		}
		if bag == nil || !cat.AddAll(bag, gifts) {
			e.notify(id, "Votre sac est plein.")
			return true
		}
		w.Destroy(oid)
		msg := fmt.Sprintf("Récolte : %d × %s", def.Qty(), itemName(cat, def.Produit))
		if def.Graines > 0 {
			msg += fmt.Sprintf(" et %d × %s", def.Graines, itemName(cat, def.Graine))
		}
		e.notify(id, msg)
		e.publish(ctx, EventReaped, bus.Data{"entite": uint64(id), "culture": def.ID, "objet": def.Produit, "quantite": def.Qty()})
	case ActionWater:
		if !cat.HasTag(bag, eq, "outil:arrosoir") {
			e.notify(id, "Il vous faut "+toolName(cat, "outil:arrosoir")+".")
			return true
		}
		ecs.Get[core.Culture](w, oid).ArroseeA = now
		e.notify(id, "Arrosé.")
	case ActionUproot:
		w.Destroy(oid)
		e.notify(id, "Culture arrachée.")
	case ActionFeed:
		a := ecs.Get[core.Animal](w, oid)
		def := e.animalDef(a.Espece)
		food := ""
		if bag != nil {
			for _, p := range bag.Cases {
				if d, ok := cat.Get(p.Objet); ok && !p.Vide() && p.Ref == 0 && d.HasTag(def.Nourriture) {
					food = d.ID
					break
				}
			}
		}
		if food == "" {
			e.notify(id, "Vous n'avez rien qu'il puisse manger ("+toolName(cat, def.Nourriture)+").")
			return true
		}
		items.Remove(bag, food, 1)
		a.NourriA = now
		e.notify(id, fmt.Sprintf("%s mange : %s.", def.Nom, itemName(cat, food)))
		e.publish(ctx, EventFed, bus.Data{"entite": uint64(id), "animal": def.ID, "objet": food})
	case ActionCollect:
		a := ecs.Get[core.Animal](w, oid)
		def := e.animalDef(a.Espece)
		n := min(a.Pret, cat.Room(bag, def.Produit))
		if bag == nil || n == 0 {
			e.notify(id, "Votre sac est plein.")
			return true
		}
		cat.Add(bag, def.Produit, n)
		a.Pret -= n
		e.notify(id, fmt.Sprintf("+%d %s", n, itemName(cat, def.Produit)))
		e.publish(ctx, EventCollected, bus.Data{"entite": uint64(id), "animal": def.ID, "objet": def.Produit, "quantite": n})
	case ActionTakeBack:
		a := ecs.Get[core.Animal](w, oid)
		def := e.animalDef(a.Espece)
		if bag == nil || cat.Add(bag, def.Objet, 1) > 0 {
			e.notify(id, "Votre sac est plein.")
			return true
		}
		w.Destroy(oid)
	default:
		return false
	}
	ctx.RequestSave()
	return true
}

func itemName(cat *items.Catalog, id string) string {
	if d, ok := cat.Get(id); ok {
		return d.Nom
	}
	return id
}

// releaseFarm : fin de location. Les animaux du locataire reviennent dans
// son sac (s'il y a la place), ses cultures sont perdues.
func (e *Engine) releaseFarm(w *ecs.World, pid, tenant ecs.EntityID, bag *core.Inventaire) (back, left int) {
	var crops, animals []ecs.EntityID
	ecs.Each(w, func(oid ecs.EntityID, c *core.Culture) {
		if c.Propriete == pid && c.SemePar == tenant {
			crops = append(crops, oid)
		}
	})
	ecs.Each(w, func(oid ecs.EntityID, a *core.Animal) {
		if a.Propriete == pid && a.InstallePar == tenant {
			animals = append(animals, oid)
		}
	})
	for _, oid := range crops {
		w.Destroy(oid)
	}
	for _, oid := range animals {
		a := ecs.Get[core.Animal](w, oid)
		def := e.animalDef(a.Espece)
		if def != nil && bag != nil && e.catalog().Add(bag, def.Objet, 1) == 0 {
			w.Destroy(oid)
			back++
		} else {
			left++
		}
	}
	return back, left
}
