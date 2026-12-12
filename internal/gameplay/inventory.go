package gameplay

import (
	"encoding/json"
	"fmt"
	"slices"

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/bus"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/clock"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/core"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/economy"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/ecs"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/events"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/items"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/protocol"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/sim"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/tilemap"
)

// Événements publiés sur le bus par les inventaires.
const (
	EventItemUsed   = "objet_utilise" // {entite, objet, tags}
	EventChestOpen  = "coffre_ouvert" // {entite, carte, coffre}
	EventItemThrown = "objet_jete"    // {entite, objet, quantite}
)

// Tailles par défaut.
const (
	DefaultBagSize   = 24
	DefaultChestSize = 12
)

// SetInventorySizes règle la taille des sacs et des coffres.
func (e *Engine) SetInventorySizes(bag, chest int) {
	if bag > 0 {
		e.bagSize = bag
	}
	if chest > 0 {
		e.chestSize = chest
	}
}

// catalog renvoie le catalogue des objets des modules actifs.
func (e *Engine) catalog() *items.Catalog {
	if e.mods == nil {
		if e.noItems == nil {
			e.noItems = items.NewCatalog()
		}
		return e.noItems
	}
	return e.mods.Catalog()
}

// ensureInventory donne un sac et un équipement au personnage s'il n'en a
// pas (personnages créés avant les inventaires) et agrandit un sac trop
// petit si la taille réglée a augmenté.
func (e *Engine) ensureInventory(w *ecs.World, id ecs.EntityID) {
	inv := ecs.Get[core.Inventaire](w, id)
	if inv == nil {
		ecs.Add(w, id, items.NewInventory(e.bagSize))
	} else if len(inv.Cases) < e.bagSize {
		inv.Cases = append(inv.Cases, make([]core.Pile, e.bagSize-len(inv.Cases))...)
	}
	if !ecs.Has[core.Equipement](w, id) {
		ecs.Add(w, id, core.Equipement{})
	}
}

// catalogMessage : le catalogue, pour le client.
func (e *Engine) catalogMessage() protocol.Objets {
	msg := protocol.Objets{Type: protocol.TypeObjets, Liste: []protocol.DefObjet{}, Effets: []protocol.DefEffet{}, Sorts: []protocol.DefSort{}}
	for _, d := range e.catalog().All() {
		msg.Liste = append(msg.Liste, protocol.DefObjet{ID: d.ID, Nom: d.Nom, Description: d.Description,
			Icone: d.Icone, Tags: d.Tags, PileMax: d.PileMax, Emplacement: d.Emplacement, Utilisable: d.Utilisable,
			Posable: d.Posable, Bonus: d.Bonus, Soin: d.Soin, Effet: d.Effet, Guerit: d.Guerit, Recharge: d.Recharge,
			Mana: d.Mana, Apprend: d.Apprend})
	}
	if e.mods != nil {
		for _, s := range e.mods.Spells() {
			msg.Sorts = append(msg.Sorts, protocol.DefSort{ID: s.ID, Nom: s.Nom, Icone: s.Icone, Description: s.Description,
				Mana: s.Mana, Recharge: s.Cooldown(), Cible: s.Cible, Portee: s.Range(), Degats: s.Degats, Soin: s.Soin,
				Effet: s.Effet, Guerit: s.Guerit})
		}
		for _, x := range e.mods.Effects() {
			msg.Effets = append(msg.Effets, protocol.DefEffet{ID: x.ID, Nom: x.Nom, Icone: x.Icone,
				Description: x.Description, Minutes: x.Minutes, Bonus: x.Bonus, ParHeure: x.ParHeure})
		}
	}
	return msg
}

func piles(cases []core.Pile) []protocol.Pile {
	out := make([]protocol.Pile, len(cases))
	for i, p := range cases {
		if !p.Vide() {
			out[i] = protocol.Pile{Objet: p.Objet, Quantite: p.Quantite, Ref: p.Ref}
		}
	}
	return out
}

// sendInventory envoie le sac, l'équipement et le coffre ouvert quand ils
// ont changé (et le catalogue s'il a changé : rechargement des modules).
func (e *Engine) sendInventory(w *ecs.World, id ecs.EntityID, p *player) {
	if cat := e.catalog(); cat != p.lastCatalog {
		p.lastCatalog = cat
		p.out.Send(e.catalogMessage())
	}
	msg := protocol.Inventaire{Type: protocol.TypeInventaire, Sac: []protocol.Pile{},
		Equipement: map[string]protocol.Pile{}, Emplacements: core.EquipmentSlots,
		Solde: economy.Balance(w, id), Proprietes: ownedProperties(w, id)}
	if inv := ecs.Get[core.Inventaire](w, id); inv != nil {
		msg.Sac = piles(inv.Cases)
	}
	if eq := ecs.Get[core.Equipement](w, id); eq != nil {
		for slot, pl := range eq.Emplacements {
			if !pl.Vide() {
				msg.Equipement[slot] = protocol.Pile{Objet: pl.Objet, Quantite: pl.Quantite}
			}
		}
	}
	if b, _ := json.Marshal(msg); string(b) != p.lastInventory {
		p.lastInventory = string(b)
		p.out.Send(msg)
	}

	if p.container == 0 {
		return
	}
	c := ecs.Get[core.Conteneur](w, p.container)
	inv := ecs.Get[core.Inventaire](w, p.container)
	if c == nil || inv == nil || !e.chestInReach(w, id, c) {
		e.closeContainer(p)
		return
	}
	cm := protocol.Conteneur{Type: protocol.TypeConteneur, Cible: fmt.Sprintf("objet:%s:%d", c.Carte, c.Objet),
		Nom: c.Nom, Cases: piles(inv.Cases)}
	if c.Banque {
		cm.Cible, cm.Banque, cm.Argent, cm.Retrait = fmt.Sprintf("entite:%d", p.container), true, economy.Balance(w, p.container), e.canTake(w, id, c)
	}
	if b, _ := json.Marshal(cm); string(b) != p.lastContainer {
		p.lastContainer = string(b)
		p.out.Send(cm)
	}
}

func (e *Engine) closeContainer(p *player) {
	if p.container == 0 {
		return
	}
	p.container, p.lastContainer = 0, ""
	p.out.Send(protocol.ConteneurFerme{Type: protocol.TypeConteneurFerme})
}

// chestInReach : le personnage est toujours à portée du coffre.
func (e *Engine) chestInReach(w *ecs.World, id ecs.EntityID, c *core.Conteneur) bool {
	if c.Banque {
		return e.nearBank(w, id) && e.vaultAllowed(w, id, c)
	}
	pos := ecs.Get[core.Position](w, id)
	if pos == nil || pos.Carte != c.Carte {
		return false
	}
	m, ok := e.atlas.Get(c.Carte)
	if !ok {
		return false
	}
	for _, o := range m.ObjectsOf(tilemap.ClassChest) {
		if o.ID == c.Objet {
			return near(o, pos.Cell())
		}
	}
	return false
}

// chestEntity retrouve (ou crée, avec son contenu de départ) l'entité d'un
// coffre de carte.
// Un coffre « personnel » existe en un exemplaire par personnage (who),
// rempli de son contenu, et de nouveau tous les « reappro_heures ».
func (e *Engine) chestEntity(w *ecs.World, m *tilemap.Map, o *tilemap.Object, who ecs.EntityID) ecs.EntityID {
	owner := ecs.EntityID(0)
	if o.Bool("personnel") {
		owner = who
	}
	var found ecs.EntityID
	ecs.Each(w, func(id ecs.EntityID, c *core.Conteneur) {
		if found == 0 && !c.Banque && c.Carte == m.Name && c.Objet == o.ID && c.Titulaire == owner {
			found = id
		}
	})
	start, _ := items.ParseList(o.Str("contenu")) // validé au chargement
	if found != 0 {
		c := ecs.Get[core.Conteneur](w, found)
		if h := o.Int("reappro_heures"); owner != 0 && h > 0 && e.now-c.Rempli >= int64(h)*clock.MsPerHour {
			e.fillChest(m, o, ecs.Get[core.Inventaire](w, found), start)
			c.Rempli = e.now
		}
		return found
	}
	inv := items.NewInventory(max(e.chestSize, len(start)))
	e.fillChest(m, o, &inv, start)
	id := w.NewEntity()
	ecs.Add(w, id, core.Conteneur{Carte: m.Name, Objet: o.ID, Nom: o.Name, Titulaire: owner, Rempli: e.now})
	ecs.Add(w, id, inv)
	return id
}

// fillChest ajoute le contenu de départ (ce qui tient).
func (e *Engine) fillChest(m *tilemap.Map, o *tilemap.Object, inv *core.Inventaire, start []core.Pile) {
	cat := e.catalog()
	for _, pl := range start {
		if !cat.Has(pl.Objet) {
			e.log.Warn("coffre : objet inconnu ignoré", "carte", m.Name, "coffre", o.Name, "objet", pl.Objet)
			continue
		}
		cat.Add(inv, pl.Objet, pl.Quantite)
	}
}

// openChest ouvre un coffre (si le personnage a la clé quand il est
// verrouillé).
func (e *Engine) openChest(ctx *sim.Context, id ecs.EntityID, m *tilemap.Map, o *tilemap.Object) {
	p := e.players[id]
	if p == nil {
		return
	}
	w := ctx.World
	if o.Bool("verrouille") {
		key := o.Str("cle")
		if key == "" || !e.catalog().HasTag(ecs.Get[core.Inventaire](w, id), ecs.Get[core.Equipement](w, id), key) {
			e.start(ctx, id, &events.Event{Name: "coffre", Commandes: []events.Command{{Message: "Ce coffre est verrouillé."}}}, 0)
			return
		}
	}
	e.now = ctx.Clock.GameTimeMs()
	p.container, p.lastContainer = e.chestEntity(w, m, o, id), ""
	e.publish(ctx, EventChestOpen, bus.Data{"entite": uint64(id), "carte": m.Name, "coffre": o.Name})
}

// --- Opérations demandées par le joueur ---

// ItemOp exécute une opération sur les objets du personnage. Les erreurs
// sont signalées au joueur ; rien n'est modifié en cas de refus.
func (e *Engine) ItemOp(ctx *sim.Context, id ecs.EntityID, op string, slot, to, x, y int, equipSlot string, qty int) {
	p := e.players[id]
	if p == nil {
		return
	}
	w := ctx.World
	e.ensureInventory(w, id)
	bag := ecs.Get[core.Inventaire](w, id)
	eq := ecs.Get[core.Equipement](w, id)
	cat := e.catalog()
	refuse := func(text string) {
		p.out.Send(protocol.Erreur{Type: protocol.TypeErreur, Message: text})
	}
	inBag := func(i int) bool { return i >= 0 && i < len(bag.Cases) && !bag.Cases[i].Vide() }

	switch op {
	case "utiliser":
		if !inBag(slot) {
			refuse("case vide")
			return
		}
		pl := bag.Cases[slot]
		d, ok := cat.Get(pl.Objet)
		if !ok || !d.Utilisable {
			refuse("cet objet ne s'utilise pas")
			return
		}
		if lvl := Level(w, id); d.Niveau > lvl {
			refuse(fmt.Sprintf("il faut être niveau %d pour utiliser « %s »", d.Niveau, d.Nom))
			return
		}
		if pl.Ref != 0 { // document : on le lit
			e.say(ctx, id, e.documentText(w, ecs.EntityID(pl.Ref)))
			return
		}
		msg, err := e.useEffects(ctx, id, d)
		if err != nil {
			e.notify(id, err.Error())
			return
		}
		if d.Consommable {
			bag.Cases[slot].Quantite--
			if bag.Cases[slot].Quantite == 0 {
				bag.Cases[slot] = core.Pile{}
			}
		}
		if msg != "" {
			e.notify(id, msg)
			ctx.RequestSave()
		}
		tags := make([]any, 0, len(d.Tags))
		for _, t := range d.Tags {
			tags = append(tags, t)
		}
		e.publish(ctx, EventItemUsed, bus.Data{"entite": uint64(id), "objet": d.ID, "tags": tags})

	case "equiper":
		if !inBag(slot) {
			refuse("case vide")
			return
		}
		d, ok := cat.Get(bag.Cases[slot].Objet)
		if !ok || d.Emplacement == "" {
			refuse("cet objet ne s'équipe pas")
			return
		}
		if lvl := Level(w, id); d.Niveau > lvl {
			refuse(fmt.Sprintf("il faut être niveau %d pour équiper « %s »", d.Niveau, d.Nom))
			return
		}
		if eq.Emplacements == nil {
			eq.Emplacements = map[string]core.Pile{}
		}
		// Échange avec l'objet déjà porté à cet emplacement.
		worn := eq.Emplacements[d.Emplacement]
		eq.Emplacements[d.Emplacement] = bag.Cases[slot]
		bag.Cases[slot] = worn

	case "desequiper":
		worn, ok := eq.Emplacements[equipSlot]
		if !ok || worn.Vide() {
			refuse("rien à cet emplacement")
			return
		}
		if cat.Add(bag, worn.Objet, worn.Quantite) > 0 {
			// Add a pu poser une partie : impossible pour un objet non
			// empilable, mais on reste prudent.
			items.Remove(bag, worn.Objet, items.Count(bag, worn.Objet))
			refuse("sac plein")
			return
		}
		delete(eq.Emplacements, equipSlot)

	case "deposer_argent", "retirer_argent":
		amount := qty
		if op == "retirer_argent" {
			amount = -qty
		}
		if qty <= 0 {
			refuse("montant invalide")
			return
		}
		if err := e.bankMoney(ctx, id, amount); err != nil {
			refuse(err.Error())
			return
		}

	case "jeter":
		if !inBag(slot) {
			refuse("case vide")
			return
		}
		pl := bag.Cases[slot]
		if pl.Ref != 0 {
			refuse("un document ne se jette pas : rendez-le au notaire")
			return
		}
		n := qty
		if n <= 0 || n > pl.Quantite {
			n = pl.Quantite
		}
		bag.Cases[slot].Quantite -= n
		if bag.Cases[slot].Quantite == 0 {
			bag.Cases[slot] = core.Pile{}
		}
		// Posé au sol, à ses pieds : on peut le ramasser (lui ou un autre).
		if pos := ecs.Get[core.Position](w, id); pos != nil {
			e.dropOnGround(ctx, pos.Carte, pos.Cell(), pl.Objet, n)
		}
		e.publish(ctx, EventItemThrown, bus.Data{"entite": uint64(id), "objet": pl.Objet, "quantite": n})

	case "ranger": // déplacer dans le sac : fusion si même objet, sinon échange
		if !inBag(slot) || to < 0 || to >= len(bag.Cases) || to == slot {
			refuse("déplacement impossible")
			return
		}
		moveOrSwap(cat, bag, slot, bag, to)

	case "prendre", "deposer":
		if p.container == 0 {
			refuse("aucun coffre ouvert")
			return
		}
		c := ecs.Get[core.Conteneur](w, p.container)
		chest := ecs.Get[core.Inventaire](w, p.container)
		if c == nil || chest == nil || !e.chestInReach(w, id, c) {
			e.closeContainer(p)
			refuse("le coffre est trop loin")
			return
		}
		from, dest := chest, bag
		if op == "deposer" {
			from, dest = bag, chest
		} else if !e.canTake(w, id, c) {
			refuse("seuls le chef et les officiers retirent du coffre de guilde")
			return
		}
		if slot < 0 || slot >= len(from.Cases) || from.Cases[slot].Vide() {
			refuse("case vide")
			return
		}
		pl := from.Cases[slot]
		if pl.Ref != 0 { // document : déplacé tel quel
			if !items.AddRef(dest, pl.Objet, pl.Ref) {
				refuse("plus de place")
				return
			}
			from.Cases[slot] = core.Pile{}
			return
		}
		left := cat.Add(dest, pl.Objet, pl.Quantite)
		if left == pl.Quantite {
			refuse("plus de place")
			return
		}
		from.Cases[slot].Quantite = left
		if left == 0 {
			from.Cases[slot] = core.Pile{}
		}

	case "poser":
		if err := e.place(ctx, id, slot, x, y); err != nil {
			refuse(err.Error())
		}

	case "fermer_conteneur":
		e.closeContainer(p)

	default:
		refuse(fmt.Sprintf("opération %q inconnue", op))
	}
}

// moveOrSwap déplace la pile de la case i vers la case j : fusion si c'est
// le même objet (dans la limite de la pile), sinon échange.
func moveOrSwap(cat *items.Catalog, a *core.Inventaire, i int, b *core.Inventaire, j int) {
	src, dst := &a.Cases[i], &b.Cases[j]
	if !dst.Vide() && dst.Objet == src.Objet && dst.Ref == src.Ref {
		max := 1
		if d, ok := cat.Get(src.Objet); ok {
			max = d.PileMax
		}
		k := min(src.Quantite, max-dst.Quantite)
		if k > 0 {
			dst.Quantite += k
			src.Quantite -= k
			if src.Quantite == 0 {
				*src = core.Pile{}
			}
			return
		}
	}
	*src, *dst = *dst, *src
}

// --- Objets dans les événements ---

func (v env) bag() *core.Inventaire {
	v.e.ensureInventory(v.ctx.World, v.id)
	return ecs.Get[core.Inventaire](v.ctx.World, v.id)
}

func (v env) Give(item string, qty int) (int, error) {
	cat := v.e.catalog()
	if !cat.Has(item) {
		v.e.log.Warn("objet inconnu, commande « donner » sautée", "objet", item)
		return 0, fmt.Errorf("objet %q inconnu", item)
	}
	return cat.Add(v.bag(), item, qty), nil
}

func (v env) Take(item string, qty int) bool { return items.Remove(v.bag(), item, qty) }

func (v env) Count(item string) int { return items.Count(v.bag(), item) }

func (v env) HasTag(tag string) bool {
	return v.e.catalog().HasTag(v.bag(), ecs.Get[core.Equipement](v.ctx.World, v.id), tag)
}

// ValidateChests vérifie le contenu des coffres des cartes (objets
// inconnus : avertissements).
func ValidateChests(atlas *tilemap.Atlas, cat *items.Catalog) (warnings []string, err error) {
	for _, name := range atlas.Names() {
		m, _ := atlas.Get(name)
		for _, o := range m.ObjectsOf(tilemap.ClassChest) {
			list, perr := items.ParseList(o.Str("contenu"))
			if perr != nil {
				return warnings, fmt.Errorf("carte %s, coffre « %s » : contenu : %w", name, o.Name, perr)
			}
			for _, pl := range list {
				if !cat.Has(pl.Objet) {
					warnings = append(warnings, fmt.Sprintf("carte %s, coffre « %s » : objet %q inconnu (module absent ou désactivé), il sera ignoré", name, o.Name, pl.Objet))
				}
			}
		}
	}
	slices.Sort(warnings)
	return warnings, nil
}
