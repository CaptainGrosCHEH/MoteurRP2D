package gameplay

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/bus"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/clock"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/core"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/ecs"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/items"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/protocol"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/sim"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/tilemap"
)

// Actions sur les objets Tiled « ressource » et « poste ».
const (
	ActionHarvest = "recolter"
	// ActionWork : le client ouvre le panneau Artisanat (rien à faire côté
	// serveur, la proximité du poste est vérifiée à la fabrication).
	ActionWork = "travailler"
)

// Événements publiés sur le bus.
const (
	EventHarvested = "ressource_recoltee" // {entite, objet, quantite, ressource}
	EventCrafted   = "objet_fabrique"     // {entite, recette, objet, quantite}
)

// --- Ressources ---

// resourceState renvoie l'état de la ressource (créé au premier usage) et
// le remet à neuf si elle a repoussé.
func (e *Engine) resourceState(w *ecs.World, m *tilemap.Map, o *tilemap.Object, now int64, create bool) *core.Ressource {
	var found *core.Ressource
	ecs.Each(w, func(_ ecs.EntityID, r *core.Ressource) {
		if r.Carte == m.Name && r.Objet == o.ID {
			found = r
		}
	})
	if found == nil {
		if !create {
			return nil
		}
		id := w.NewEntity()
		ecs.Add(w, id, core.Ressource{Carte: m.Name, Objet: o.ID, Stock: max(o.Int("stock"), 1)})
		found = ecs.Get[core.Ressource](w, id)
	}
	if found.Stock <= 0 && found.RepousseA <= now {
		found.Stock, found.RepousseA = max(o.Int("stock"), 1), 0
	}
	return found
}

// exhausted indique si la ressource est épuisée (sans créer son état).
func (e *Engine) exhausted(w *ecs.World, m *tilemap.Map, o *tilemap.Object) bool {
	r := e.resourceState(w, m, o, e.now, false)
	return r != nil && r.Stock <= 0
}

func resourceLabel(o *tilemap.Object) string {
	verb := o.Str("action")
	if verb == "" {
		verb = "Récolter"
	}
	return verb + " « " + o.Name + " »"
}

// sendResources envoie les ressources épuisées de la carte du joueur quand
// la liste change.
func (e *Engine) sendResources(w *ecs.World, p *player, carte string) {
	msg := protocol.Ressources{Type: protocol.TypeRessources, Carte: carte, Epuisees: []int{}}
	if m, ok := e.atlas.Get(carte); ok {
		for _, o := range m.ObjectsOf(tilemap.ClassResource) {
			if e.exhausted(w, m, o) {
				msg.Epuisees = append(msg.Epuisees, o.ID)
			}
		}
	}
	if b, _ := json.Marshal(msg); string(b) != p.lastResources {
		p.lastResources = string(b)
		p.out.Send(msg)
	}
}

// stationTag : tag de poste porté par un objet (« poste:etabli »), ou vide.
func stationTag(d *items.Def) string {
	for _, t := range d.Tags {
		if strings.HasPrefix(t, "poste:") {
			return t
		}
	}
	return ""
}

// placedStations : « Travailler » près d'un poste posé par un joueur.
func (e *Engine) placedStations(w *ecs.World, id ecs.EntityID, pos *core.Position) []protocol.Action {
	var list []protocol.Action
	here, cat := pos.Cell(), e.catalog()
	ecs.Each2(w, func(oid ecs.EntityID, op *core.ObjetPose, opos *core.Position) {
		c := opos.Cell()
		if opos.Carte != pos.Carte || max(abs(c.X-here.X), abs(c.Y-here.Y)) > 1 {
			return
		}
		if d, ok := cat.Get(op.Objet); ok {
			if tag := stationTag(d); tag != "" {
				list = append(list, protocol.Action{ID: ActionWork, Libelle: "Travailler à « " + d.Nom + " »",
					Cible: "entite:" + strconv.FormatUint(uint64(oid), 10), Poste: tag})
			}
		}
	})
	return list
}

// harvest : le joueur récolte la ressource (à portée, vérifié par Act).
func (e *Engine) harvest(ctx *sim.Context, id ecs.EntityID, m *tilemap.Map, o *tilemap.Object) {
	w := ctx.World
	now := ctx.Clock.GameTimeMs()
	cat := e.catalog()
	product := o.Str("produit")
	d, ok := cat.Get(product)
	if !ok {
		e.notify(id, "Il n'y a rien à tirer d'ici pour l'instant.")
		e.log.Warn("ressource : produit inconnu", "carte", m.Name, "objet", o.Name, "produit", product)
		return
	}
	inv, eq := ecs.Get[core.Inventaire](w, id), ecs.Get[core.Equipement](w, id)
	if inv == nil {
		return
	}
	if tool := o.Str("outil"); tool != "" && !cat.HasTag(inv, eq, tool) {
		e.notify(id, "Il vous faut "+toolName(cat, tool)+".")
		return
	}
	if why := e.needPermit(w, id, o.Str("permis")); why != "" {
		e.notify(id, why)
		return
	}
	r := e.resourceState(w, m, o, now, true)
	if r.Stock <= 0 {
		left := (r.RepousseA - now + clock.MsPerHour - 1) / clock.MsPerHour
		e.notify(id, fmt.Sprintf("« %s » est épuisé. Revenez dans %d h environ.", o.Name, left))
		return
	}
	qty := max(o.Int("quantite"), 1) + max(int(e.Stats(w, id)[items.StatHarvest]), 0)
	if cat.Room(inv, product) < qty {
		e.notify(id, "Votre sac est plein.")
		return
	}
	cat.Add(inv, product, qty)
	r.Stock--
	if r.Stock == 0 {
		r.RepousseA = now + int64(max(o.Int("repousse_heures"), 0))*clock.MsPerHour
	}
	ctx.RequestSave()
	e.notify(id, fmt.Sprintf("+%d %s", qty, d.Nom))
	exploit(ctx.World, id, func(x *core.Exploits) { x.Recoltes += qty })
	e.publish(ctx, EventHarvested, bus.Data{"entite": uint64(id), "objet": product, "quantite": qty, "ressource": o.Name})
}

// toolName : « une hache » à partir d'un tag (premier objet qui le porte).
func toolName(cat *items.Catalog, tag string) string {
	for _, d := range cat.All() {
		if d.HasTag(tag) {
			return "un objet comme « " + d.Nom + " »"
		}
	}
	return "un outil (" + tag + ")"
}

// ValidateResources vérifie les ressources des cartes : produit inconnu
// (avertissement : la ressource ne donnera rien), quantités invalides
// (erreur).
func ValidateResources(atlas *tilemap.Atlas, cat *items.Catalog) (warnings []string, err error) {
	for _, name := range atlas.Names() {
		m, _ := atlas.Get(name)
		for _, o := range m.ObjectsOf(tilemap.ClassResource) {
			if o.Int("quantite") < 1 || o.Int("stock") < 1 || o.Int("repousse_heures") < 0 {
				return warnings, fmt.Errorf("carte %s, ressource « %s » : quantite et stock doivent valoir au moins 1, repousse_heures ne peut être négatif", name, o.Name)
			}
			if p := o.Str("produit"); !cat.Has(p) {
				warnings = append(warnings, fmt.Sprintf("carte %s, ressource « %s » : objet %q inconnu (module absent ou désactivé), elle ne donnera rien", name, o.Name, p))
			}
		}
	}
	slices.Sort(warnings)
	return warnings, nil
}

// --- Artisanat ---

func (e *Engine) recipes() []*items.Recipe {
	if e.mods == nil {
		return nil
	}
	return e.mods.Recipes()
}

// stationNear : un poste de travail portant le tag est à une case au plus :
// objet posé par un joueur, ou poste public de la carte (objet Tiled
// « poste »).
func (e *Engine) stationNear(w *ecs.World, id ecs.EntityID, tag string) bool {
	pos := ecs.Get[core.Position](w, id)
	if pos == nil {
		return false
	}
	here, cat, ok := pos.Cell(), e.catalog(), false
	if m, found := e.atlas.Get(pos.Carte); found {
		for _, o := range m.ObjectsOf(tilemap.ClassStation) {
			if o.Str("tag") == tag && near(o, here) {
				return true
			}
		}
	}
	ecs.Each2(w, func(_ ecs.EntityID, op *core.ObjetPose, opos *core.Position) {
		c := opos.Cell()
		if ok || opos.Carte != pos.Carte || max(abs(c.X-here.X), abs(c.Y-here.Y)) > 1 {
			return
		}
		if d, found := cat.Get(op.Objet); found && d.HasTag(tag) {
			ok = true
		}
	})
	return ok
}

// tryCraft applique la recette à une copie du sac ; renvoie le sac obtenu,
// ou une raison d'échec.
func (e *Engine) tryCraft(w *ecs.World, id ecs.EntityID, r *items.Recipe) (*core.Inventaire, string) {
	cat := e.catalog()
	inv, eq := ecs.Get[core.Inventaire](w, id), ecs.Get[core.Equipement](w, id)
	if inv == nil {
		return nil, "pas de sac"
	}
	for _, tag := range r.Outils {
		if !cat.HasTag(inv, eq, tag) {
			return nil, "Il vous faut " + toolName(cat, tag) + "."
		}
	}
	if r.Poste != "" && !e.stationNear(w, id, r.Poste) {
		return nil, "Il faut travailler près d'un poste adapté (" + toolName(cat, r.Poste) + ")."
	}
	if why := e.needPermit(w, id, r.Permis); why != "" {
		return nil, why
	}
	trial := &core.Inventaire{Cases: slices.Clone(inv.Cases)}
	for _, in := range r.Ingredients {
		ok := false
		if in.Objet != "" {
			ok = items.Remove(trial, in.Objet, in.Qty())
		} else {
			ok = cat.RemoveTag(trial, in.Tag, in.Qty())
		}
		if !ok {
			return nil, "Il vous manque des ingrédients."
		}
	}
	if cat.Add(trial, r.Resultat, r.Qty()) > 0 {
		return nil, "Votre sac est plein."
	}
	return trial, ""
}

// Craft fabrique une recette (demande du joueur).
func (e *Engine) Craft(ctx *sim.Context, id ecs.EntityID, recipe string) {
	p := e.players[id]
	if p == nil || p.run != nil {
		return
	}
	i := slices.IndexFunc(e.recipes(), func(r *items.Recipe) bool { return r.ID == recipe })
	if i < 0 {
		p.out.Send(protocol.Erreur{Type: protocol.TypeErreur, Message: "recette inconnue"})
		return
	}
	r := e.recipes()[i]
	trial, why := e.tryCraft(ctx.World, id, r)
	if trial == nil {
		e.notify(id, why)
		return
	}
	ecs.Get[core.Inventaire](ctx.World, id).Cases = trial.Cases
	ctx.RequestSave()
	name := r.Resultat
	if d, ok := e.catalog().Get(r.Resultat); ok {
		name = d.Nom
	}
	e.notify(id, fmt.Sprintf("Fabriqué : %d × %s", r.Qty(), name))
	exploit(ctx.World, id, func(x *core.Exploits) { x.ObjetsFabriques += r.Qty() })
	e.publish(ctx, EventCrafted, bus.Data{"entite": uint64(id), "recette": r.ID, "objet": r.Resultat, "quantite": r.Qty()})
}

// recipesMessage : les recettes et ce qu'il manque au joueur.
func (e *Engine) recipesMessage(w *ecs.World, id ecs.EntityID) protocol.Recettes {
	msg := protocol.Recettes{Type: protocol.TypeRecettes, Liste: []protocol.Recette{}}
	cat := e.catalog()
	inv, eq := ecs.Get[core.Inventaire](w, id), ecs.Get[core.Equipement](w, id)
	if inv == nil {
		return msg
	}
	stations := map[string]bool{}
	for _, r := range e.recipes() {
		pr := protocol.Recette{ID: r.ID, Nom: r.Nom, Resultat: r.Resultat, Quantite: r.Qty(),
			Ingredients: []protocol.Ingredient{}, Outils: []protocol.BesoinOutil{}, Poste: r.Poste, PosteOK: true}
		if r.Permis != "" {
			pr.Permis, pr.PermisOK = e.permitName(r.Permis), e.needPermit(w, id, r.Permis) == ""
		}
		for _, in := range r.Ingredients {
			have := 0
			if in.Objet != "" {
				have = items.Count(inv, in.Objet)
			} else {
				have = cat.CountTag(inv, in.Tag)
			}
			pr.Ingredients = append(pr.Ingredients, protocol.Ingredient{Objet: in.Objet, Tag: in.Tag, Quantite: in.Qty(), Possede: have})
		}
		for _, tag := range r.Outils {
			pr.Outils = append(pr.Outils, protocol.BesoinOutil{Tag: tag, OK: cat.HasTag(inv, eq, tag)})
		}
		if r.Poste != "" {
			ok, seen := stations[r.Poste]
			if !seen {
				ok = e.stationNear(w, id, r.Poste)
				stations[r.Poste] = ok
			}
			pr.PosteOK = ok
		}
		trial, _ := e.tryCraft(w, id, r)
		pr.Possible = trial != nil
		msg.Liste = append(msg.Liste, pr)
	}
	return msg
}

// sendRecipes envoie les recettes quand elles (ou ce qu'il manque) changent.
func (e *Engine) sendRecipes(w *ecs.World, id ecs.EntityID, p *player) {
	msg := e.recipesMessage(w, id)
	if b, _ := json.Marshal(msg); string(b) != p.lastRecipes {
		p.lastRecipes = string(b)
		p.out.Send(msg)
	}
}
