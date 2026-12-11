package gameplay

import (
	"errors"
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/accounts"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/bus"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/core"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/ecs"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/events"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/items"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/protocol"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/sim"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/tilemap"
)

// Mode créateur : un administrateur pose, déplace, modifie et supprime les
// objets des cartes (coffres, ressources, événements, PNJ nommés, postes,
// points, zones, obstacles, zones de monstres) depuis le jeu. Le fichier
// .tmj est réécrit (ancienne version archivée) et la carte rechargée à
// chaud ; Tiled reste l'outil des tuiles, des portes et des propriétés.

// EventMapEdited : une carte a été modifiée {carte, op, objet, classe, par}.
const EventMapEdited = "carte_modifiee"

// suggestions : liste de valeurs proposées pour une propriété.
var creatorSuggestions = map[string]string{
	"ressource.produit":          "objets",
	"ressource.outil":            "outils",
	"coffre.cle":                 "cles",
	"zone_monstres.monstre":      "monstres",
	"apparition_pnj.pnj":         "pnj",
	"evenement.script":           "evenements",
	"poste.tag":                  "postes",
	"porte.carte_cible":          "cartes",
	"porte.point_cible":          "points",
	"porte.permis":               "permis",
	"ressource.permis":           "permis",
	"propriete.carte_interieure": "cartes",
}

// SetCreatorHistory : dossier où archiver les cartes avant modification.
func (e *Engine) SetCreatorHistory(dir string) { e.creatorHistory = dir }

// CreatorOp traite une opération du mode créateur.
func (e *Engine) CreatorOp(ctx *sim.Context, id ecs.EntityID, msg protocol.ClientMessage) {
	p := e.players[id]
	op := msg.Createur
	if p == nil || op == nil {
		return
	}
	if !accounts.CanCreate(p.role) {
		e.notify(id, "Le mode créateur est réservé aux créateurs et aux administrateurs.")
		return
	}
	w := ctx.World
	pos := ecs.Get[core.Position](w, id)
	if pos == nil {
		return
	}
	switch op.Op {
	case "ouvrir":
		p.creator = true
		p.creatorMap = ""
		e.sendCreator(w, id, true, 0, "", "")
		return
	case "fermer":
		p.creator = false
		p.out.Send(protocol.CreateurEtat{Type: protocol.TypeCreateur, Actif: false, Objets: []protocol.ObjetCarte{}})
		return
	}
	if !p.creator {
		return
	}
	m, ok := e.atlas.Get(pos.Carte)
	if !ok {
		return
	}
	switch op.Op {
	case "peindre":
		e.creatorPaint(ctx, id, m, op)
		return
	case "script_lire", "script_ecrire", "script_tester":
		e.creatorScript(ctx, id, op)
		return
	}
	edit := tilemap.Edit{Op: op.Op, ID: op.Objet, Class: op.Classe, Name: strings.TrimSpace(op.Nom),
		X: op.X, Y: op.Y, W: op.W, H: op.H, Move: op.Deplacer, Props: op.Proprietes}
	class := op.Classe
	if o := m.ObjectByID(op.Objet); o != nil && op.Op != "ajouter" {
		class = o.Class
		var err error
		switch {
		case op.Op == "supprimer":
			err = e.canDelete(w, m, o)
		case o.Class == tilemap.ClassPoint && strings.TrimSpace(op.Nom) != o.Name:
			err = e.pointInUse(m, o)
		}
		if err != nil {
			e.sendCreator(w, id, false, 0, "", err.Error())
			return
		}
	}
	nm, oid, err := tilemap.ApplyEdit(m, edit, e.creatorHistory, func(nm *tilemap.Map, oid int) error {
		if op.Op == "supprimer" {
			return nil
		}
		return e.checkObject(nm, nm.ObjectByID(oid))
	})
	if err != nil {
		e.sendCreator(w, id, false, 0, "", err.Error())
		return
	}
	e.atlas.Replace(nm)
	e.syncMap(ctx, nm)
	name := core.NameOf(w, id)
	e.log.Info("mode créateur : carte modifiée", "par", name, "carte", nm.Name, "op", op.Op, "objet", oid, "classe", class)
	e.publish(ctx, EventMapEdited, bus.Data{"carte": nm.Name, "op": op.Op, "objet": oid, "classe": class, "par": name})

	// Tous les joueurs de la carte la rechargent ; les créateurs reçoivent
	// la nouvelle liste.
	verb := map[string]string{"ajouter": "ajouté", "modifier": "modifié", "supprimer": "supprimé"}[op.Op]
	for _, o := range sortedPlayers(e.players) {
		op2 := ecs.Get[core.Position](w, o)
		if op2 == nil || op2.Carte != nm.Name {
			continue
		}
		q := e.players[o]
		q.lastResources = ""
		q.out.Send(protocol.CarteModifiee{Type: protocol.TypeCarteModifiee, Carte: nm.Name})
		if q.creator {
			sel, msgText := 0, ""
			if o == id {
				msgText = fmt.Sprintf("Objet #%d %s.", oid, verb)
				if op.Op != "supprimer" {
					sel = oid
				}
			}
			e.sendCreator(w, o, false, sel, msgText, "")
		}
	}
}

// pointInUse : un point d'arrivée de porte (de n'importe quelle carte) ne
// se supprime ni ne se renomme : la porte ne mènerait plus nulle part.
func (e *Engine) pointInUse(m *tilemap.Map, o *tilemap.Object) error {
	for _, name := range e.atlas.Names() {
		other, _ := e.atlas.Get(name)
		for _, d := range other.ObjectsOf(tilemap.ClassDoor) {
			if d.Str("carte_cible") == m.Name && d.Str("point_cible") == o.Name {
				return fmt.Errorf("le point « %s » est l'arrivée de la porte « %s » (carte %s) : modifiez d'abord la porte", o.Name, d.Name, name)
			}
		}
	}
	return nil
}

// canDelete refuse de supprimer un coffre qui contient encore des objets,
// ou un bien qui appartient à un joueur ou est loué.
func (e *Engine) canDelete(w *ecs.World, m *tilemap.Map, o *tilemap.Object) error {
	if o.Class == tilemap.ClassPoint {
		return e.pointInUse(m, o)
	}
	if o.Class == tilemap.ClassProperty {
		var err error
		ecs.Each2(w, func(_ ecs.EntityID, p *core.Propriete, t *core.Titre) {
			if p.Carte == m.Name && p.Objet == o.ID && (t.Proprietaire != 0 || t.Locataire != 0) {
				who := t.Proprietaire
				if who == 0 {
					who = t.Locataire
				}
				err = fmt.Errorf("« %s » appartient à %s ou est loué : il ne peut pas être supprimé", o.Name, core.NameOf(w, who))
			}
		})
		return err
	}
	if o.Class != tilemap.ClassChest {
		return nil
	}
	var err error
	ecs.Each(w, func(cid ecs.EntityID, c *core.Conteneur) {
		if c.Carte == m.Name && c.Objet == o.ID {
			if inv := ecs.Get[core.Inventaire](w, cid); inv != nil {
				for _, s := range inv.Cases {
					if s.Quantite > 0 {
						err = fmt.Errorf("le coffre « %s » contient encore des objets : videz-le d'abord", o.Name)
					}
				}
			}
		}
	})
	return err
}

// checkObject vérifie un objet posé ou modifié avec les données du jeu
// (objets, monstres, PNJ, événements connus).
func (e *Engine) checkObject(m *tilemap.Map, o *tilemap.Object) error {
	if o == nil {
		return fmt.Errorf("objet introuvable après modification")
	}
	cat := e.catalog()
	switch o.Class {
	case tilemap.ClassResource:
		if o.Int("quantite") < 1 || o.Int("stock") < 1 || o.Int("repousse_heures") < 0 {
			return fmt.Errorf("quantite et stock doivent valoir au moins 1, repousse_heures ne peut être négatif")
		}
		if !cat.Has(o.Str("produit")) {
			return fmt.Errorf("objet %q inconnu", o.Str("produit"))
		}
	case tilemap.ClassChest:
		list, err := items.ParseList(o.Str("contenu"))
		if err != nil {
			return fmt.Errorf("contenu : %w", err)
		}
		for _, pl := range list {
			if !cat.Has(pl.Objet) {
				return fmt.Errorf("contenu : objet %q inconnu", pl.Objet)
			}
		}
		if o.Bool("verrouille") && o.Str("cle") == "" {
			return fmt.Errorf("un coffre verrouillé demande une clé (tag, par exemple cle:maison)")
		}
	case tilemap.ClassMonsters:
		if o.Shape != tilemap.ShapeRect {
			return fmt.Errorf("une zone de monstres doit être un rectangle")
		}
		if o.Int("nombre") < 1 || o.Int("reapparition_minutes") < 0 {
			return fmt.Errorf("nombre doit valoir au moins 1, reapparition_minutes ne peut être négatif")
		}
		if e.monsterDef(o.Str("monstre")) == nil {
			return fmt.Errorf("monstre %q inconnu", o.Str("monstre"))
		}
	case tilemap.ClassEvent:
		if _, ok := e.lib.Get(o.Str("script")); !ok {
			return fmt.Errorf("événement %q introuvable (à créer dans l'administration, onglet Données)", o.Str("script"))
		}
	case tilemap.ClassNPCSpawn:
		if e.npcDef(o.Str("pnj")) == nil {
			return fmt.Errorf("PNJ %q inconnu : en jeu, seuls les PNJ nommés des modules (« module.id ») se posent", o.Str("pnj"))
		}
	case tilemap.ClassStation:
		if !strings.HasPrefix(o.Str("tag"), "poste:") {
			return fmt.Errorf("le tag d'un poste commence par « poste: »")
		}
	case tilemap.ClassDoor:
		target := m
		if name := o.Str("carte_cible"); name != m.Name {
			var ok bool
			if target, ok = e.atlas.Get(name); !ok {
				return fmt.Errorf("carte cible %q introuvable", name)
			}
		}
		p, ok := target.Point(o.Str("point_cible"))
		if !ok {
			return fmt.Errorf("point %q introuvable dans la carte %s", o.Str("point_cible"), target.Name)
		}
		if target.Name == m.Name && slices.Contains(o.Cells, p.Cell()) {
			return fmt.Errorf("le point d'arrivée est sur la porte elle-même")
		}
		if o.Int("niveau_min") < 0 {
			return fmt.Errorf("niveau_min ne peut être négatif")
		}
	case tilemap.ClassProperty:
		if !slices.Contains(tilemap.EnumValues("type_propriete"), o.Str("type")) {
			return fmt.Errorf("type %q inconnu (%s)", o.Str("type"), strings.Join(tilemap.EnumValues("type_propriete"), ", "))
		}
		in := o.Str("carte_interieure")
		if o.Str("type") == "maison" && in == "" {
			return fmt.Errorf("une maison demande sa carte_interieure")
		}
		if _, ok := e.atlas.Get(in); in != "" && !ok {
			return fmt.Errorf("carte intérieure %q introuvable", in)
		}
		if in == m.Name {
			return fmt.Errorf("la carte intérieure ne peut être la carte du bien elle-même")
		}
		if o.Int("prix") < 0 || o.Int("loyer") < 0 {
			return fmt.Errorf("prix et loyer ne peuvent être négatifs")
		}
	}
	if pm := o.Str("permis"); pm != "" && (o.Class == tilemap.ClassDoor || o.Class == tilemap.ClassResource) &&
		pm != core.DocIdentity && (e.mods == nil || e.mods.Permit(pm) == nil) {
		return fmt.Errorf("permis %q inconnu (« module.id », ou identite)", pm)
	}
	return nil
}

// syncMap met l'état du monde en accord avec la carte modifiée : objets
// disparus (monstres, PNJ, états de ressources, coffres vides), nouveaux PNJ.
func (e *Engine) syncMap(ctx *sim.Context, m *tilemap.Map) {
	w := ctx.World
	has := func(id int, class string) bool {
		o := m.ObjectByID(id)
		return o != nil && o.Class == class
	}
	var gone []ecs.EntityID
	ecs.Each(w, func(id ecs.EntityID, mo *core.Monstre) {
		if mo.Carte == m.Name && !has(mo.Zone, tilemap.ClassMonsters) {
			gone = append(gone, id)
		}
	})
	ecs.Each(w, func(id ecs.EntityID, p *core.PNJ) {
		if p.Carte == m.Name && !has(p.Objet, tilemap.ClassNPCSpawn) {
			gone = append(gone, id)
		}
	})
	ecs.Each(w, func(id ecs.EntityID, r *core.Ressource) {
		if r.Carte == m.Name && !has(r.Objet, tilemap.ClassResource) {
			gone = append(gone, id)
		}
	})
	ecs.Each(w, func(id ecs.EntityID, c *core.Conteneur) {
		if c.Carte == m.Name && !has(c.Objet, tilemap.ClassChest) {
			gone = append(gone, id)
		}
	})
	for _, id := range gone {
		w.Destroy(id)
	}
	for k := range e.respawns {
		if k.carte == m.Name && !has(k.zone, tilemap.ClassMonsters) {
			delete(e.respawns, k)
		}
	}
	for _, warn := range e.InitNPCs(w) {
		e.log.Warn(warn)
	}
	e.syncProperties(w, m)
}

// syncProperties : biens ajoutés, modifiés ou supprimés en mode créateur.
// Le prix et le loyer d'un bien de la commune suivent la carte (le loyer
// seulement s'il n'est pas loué).
func (e *Engine) syncProperties(w *ecs.World, m *tilemap.Map) {
	known := map[int]ecs.EntityID{}
	var gone []ecs.EntityID
	ecs.Each(w, func(id ecs.EntityID, p *core.Propriete) {
		if p.Carte != m.Name {
			return
		}
		if o := m.ObjectByID(p.Objet); o == nil || o.Class != tilemap.ClassProperty {
			if t := ecs.Get[core.Titre](w, id); t == nil || (t.Proprietaire == 0 && t.Locataire == 0) {
				gone = append(gone, id)
			}
			return
		}
		known[p.Objet] = id
	})
	for _, id := range gone {
		w.Destroy(id)
	}
	for _, o := range m.ObjectsOf(tilemap.ClassProperty) {
		desc := core.Propriete{Carte: m.Name, Objet: o.ID, Nom: o.Name, Type: o.Str("type"), Interieur: o.Str("carte_interieure")}
		id, ok := known[o.ID]
		if !ok {
			id = w.NewEntity()
			ecs.Add(w, id, desc)
			ecs.Add(w, id, core.Nom{Valeur: o.Name})
			ecs.Add(w, id, core.Titre{Prix: o.Int("prix"), Loyer: o.Int("loyer")})
			continue
		}
		*ecs.Get[core.Propriete](w, id) = desc
		if n := ecs.Get[core.Nom](w, id); n != nil {
			n.Valeur = o.Name
		}
		if t := ecs.Get[core.Titre](w, id); t != nil && t.Proprietaire == 0 {
			t.Prix = o.Int("prix")
			if t.Locataire == 0 {
				t.Loyer = o.Int("loyer")
			}
		}
	}
}

// sendCreator envoie au créateur les objets de sa carte (et, à
// l'ouverture, les classes et les suggestions).
func (e *Engine) sendCreator(w *ecs.World, id ecs.EntityID, full bool, sel int, message, failure string) {
	p := e.players[id]
	pos := ecs.Get[core.Position](w, id)
	if p == nil || pos == nil {
		return
	}
	m, ok := e.atlas.Get(pos.Carte)
	if !ok {
		return
	}
	p.creatorMap = m.Name
	msg := protocol.CreateurEtat{Type: protocol.TypeCreateur, Actif: true, Carte: m.Name, Objets: creatorObjects(m),
		Selection: sel, Message: message, Erreur: failure}
	if full {
		msg.Classes = creatorClasses()
		msg.Suggestions = e.creatorSuggestionLists()
	}
	p.out.Send(msg)
}

func creatorObjects(m *tilemap.Map) []protocol.ObjetCarte {
	tw, th := float64(m.TileWidth), float64(m.TileHeight)
	out := []protocol.ObjetCarte{}
	for _, o := range m.Objects {
		v := protocol.ObjetCarte{ID: o.ID, Classe: o.Class, Nom: o.Name, Proprietes: o.Props,
			Modifiable: slices.Contains(tilemap.EditableClasses, o.Class)}
		if v.Proprietes == nil {
			v.Proprietes = map[string]any{}
		}
		minX, minY, maxX, maxY := math.MaxInt, math.MaxInt, -1, -1
		for _, c := range o.Cells {
			minX, minY, maxX, maxY = min(minX, c.X), min(minY, c.Y), max(maxX, c.X), max(maxY, c.Y)
		}
		v.X, v.Y, v.W, v.H = minX, minY, maxX-minX+1, maxY-minY+1
		switch o.Shape {
		case tilemap.ShapePoint:
			v.Forme = "point"
		case tilemap.ShapeEllipse:
			v.Forme = "ellipse"
		case tilemap.ShapePolygon:
			v.Forme = "polygone"
		default:
			v.Forme = "rectangle"
			// Taille réelle du rectangle (un objet aligné sur la grille).
			v.W, v.H = max(1, int(math.Round(o.W/tw))), max(1, int(math.Round(o.H/th)))
		}
		out = append(out, v)
	}
	return out
}

func creatorClasses() []protocol.ClasseCarte {
	var out []protocol.ClasseCarte
	for _, name := range tilemap.EditableClasses {
		def, _ := tilemap.ClassByName(name)
		c := protocol.ClasseCarte{Nom: def.Name, Aide: def.Help, NomObligatoire: def.NameRequired,
			Point: name == tilemap.ClassPoint || name == tilemap.ClassNPCSpawn, Membres: []protocol.MembreClasse{}}
		if len(def.Color) == 9 { // #AARRGGBB
			c.Couleur = "#" + def.Color[3:]
		}
		for _, mb := range def.Members {
			if name == tilemap.ClassNPCSpawn && mb.Name != "pnj" {
				continue // nombre et rayon : pour les villageois (Tiled)
			}
			v := protocol.MembreClasse{Nom: mb.Name, Type: mb.Type, Defaut: mb.Default, Obligatoire: mb.Required, Aide: mb.Help,
				Suggestions: creatorSuggestions[name+"."+mb.Name]}
			if mb.Enum != "" {
				v.Valeurs = tilemap.EnumValues(mb.Enum)
			}
			c.Membres = append(c.Membres, v)
		}
		out = append(out, c)
	}
	return out
}

func (e *Engine) creatorSuggestionLists() map[string][]string {
	s := map[string][]string{"objets": {}, "outils": {}, "cles": {}, "postes": {}, "monstres": {}, "pnj": {}, "evenements": {}}
	tags := map[string]map[string]bool{"outils": {}, "cles": {}, "postes": {}}
	for _, d := range e.catalog().All() {
		s["objets"] = append(s["objets"], d.ID)
		for _, t := range d.Tags {
			switch {
			case strings.HasPrefix(t, "outil:"):
				tags["outils"][t] = true
			case strings.HasPrefix(t, "cle:"):
				tags["cles"][t] = true
			case strings.HasPrefix(t, "poste:"):
				tags["postes"][t] = true
			}
		}
	}
	for k, set := range tags {
		for t := range set {
			s[k] = append(s[k], t)
		}
	}
	if e.mods != nil {
		for _, mo := range e.mods.Monsters() {
			s["monstres"] = append(s["monstres"], mo.ID)
		}
		for _, n := range e.mods.NPCs() {
			s["pnj"] = append(s["pnj"], n.ID)
		}
	}
	s["evenements"] = append(s["evenements"], e.lib.Names()...)
	if e.mods != nil {
		s["commandes_lua"] = e.mods.CommandNames()
		s["conditions_lua"] = e.mods.ConditionNames()
	}
	s["cartes"] = e.atlas.Names()
	s["permis"] = []string{core.DocIdentity}
	if e.mods != nil {
		for _, p := range e.mods.Permits() {
			s["permis"] = append(s["permis"], p.ID)
		}
	}
	for _, n := range e.atlas.Names() {
		m, _ := e.atlas.Get(n)
		s["points/"+n] = m.PointNames()
	}
	for k := range s {
		slices.Sort(s[k])
	}
	return s
}

// creatorTick : un créateur qui change de carte reçoit ses objets.
func (e *Engine) creatorTick(w *ecs.World, id ecs.EntityID, p *player, carte string) {
	if p.creator && p.creatorMap != carte {
		e.sendCreator(w, id, false, 0, "", "")
	}
}

// tileBackupEvery : au plus une archive de carte par tranche, pendant
// qu'on peint (chaque coup de pinceau réécrit le fichier).
const tileBackupEvery = 10 * time.Minute

// creatorPaint peint des tuiles sur un calque de la carte du créateur.
func (e *Engine) creatorPaint(ctx *sim.Context, id ecs.EntityID, m *tilemap.Map, op *protocol.Createur) {
	w := ctx.World
	if len(op.Tuiles) > 4096 {
		e.sendCreator(w, id, false, 0, "", "trop de cases à la fois")
		return
	}
	p := tilemap.Paint{Layer: op.Couche, Kind: op.Sorte, X: op.X, Y: op.Y, W: op.W, H: op.H, GID: op.Tuile}
	for _, t := range op.Tuiles {
		p.Cells = append(p.Cells, tilemap.TileCell{X: int(t[0]), Y: int(t[1]), GID: t[2]})
	}
	backup := ""
	if e.tileBackups == nil {
		e.tileBackups = map[string]time.Time{}
	}
	if time.Since(e.tileBackups[m.Name]) > tileBackupEvery {
		backup = e.creatorHistory
	}
	nm, changed, before, err := tilemap.PaintTiles(m, p, backup)
	if err != nil {
		e.sendCreator(w, id, false, 0, "", err.Error())
		return
	}
	if len(changed) == 0 {
		return
	}
	if backup != "" {
		e.tileBackups[m.Name] = time.Now()
	}
	e.atlas.Replace(nm)
	e.log.Info("mode créateur : tuiles peintes", "par", core.NameOf(w, id), "carte", nm.Name, "calque", op.Couche, "cases", len(changed))
	e.publish(ctx, EventMapEdited, bus.Data{"carte": nm.Name, "op": "peindre", "calque": op.Couche, "cases": len(changed), "par": core.NameOf(w, id)})
	pack := func(cs []tilemap.TileCell) [][3]uint32 {
		out := make([][3]uint32, len(cs))
		for i, c := range cs {
			out[i] = [3]uint32{uint32(c.X), uint32(c.Y), c.GID}
		}
		return out
	}
	msg := protocol.Tuiles{Type: protocol.TypeTuiles, Carte: nm.Name, Couche: op.Couche, Cases: pack(changed)}
	for _, o := range sortedPlayers(e.players) {
		if o == id {
			mine := msg
			mine.Avant = pack(before)
			e.players[o].out.Send(mine)
		} else {
			e.players[o].out.Send(msg)
		}
	}
}

// SetEventsDir : dossier des événements (nouveaux scripts écrits en jeu).
func (e *Engine) SetEventsDir(dir string) { e.eventsDir = dir }

// creatorScript lit, écrit ou essaie un événement depuis le jeu.
func (e *Engine) creatorScript(ctx *sim.Context, id ecs.EntityID, op *protocol.Createur) {
	p := e.players[id]
	name := strings.TrimSpace(op.Script)
	old, exists := e.lib.Get(name)
	reply := protocol.Script{Type: protocol.TypeScript, Nom: name, Existe: exists, Utilisations: e.scriptUses(name)}
	fail := func(err string) {
		reply.Erreur = err
		p.out.Send(reply)
	}
	if !exists && !events.ValidName(name) {
		fail("nom d'événement invalide : minuscules, chiffres, - et _ (48 caractères au plus)")
		return
	}
	if op.Op == "script_lire" {
		if exists {
			raw, err := os.ReadFile(old.Path)
			if err != nil {
				fail(err.Error())
				return
			}
			reply.Contenu = raw
		}
		p.out.Send(reply)
		return
	}

	ev, err := events.Decode(name, op.Contenu)
	if err != nil {
		fail(err.Error())
		return
	}
	var reg events.LuaRegistry
	if e.mods != nil {
		reg = e.mods
	}
	errs, warnings := events.Check(ev, e.atlas, reg)
	reply.Avertissements = warnings
	if len(errs) > 0 {
		fail(errors.Join(errs...).Error())
		return
	}
	reply.Contenu = op.Contenu
	if op.Op == "script_tester" {
		if p.run != nil {
			fail("terminez d'abord le dialogue en cours")
			return
		}
		ev.Name = name + " (essai)"
		reply.Message = "Essai lancé (pour de vrai : objets et argent compris)."
		p.out.Send(reply)
		e.start(ctx, id, ev, 0)
		return
	}
	if e.eventsDir == "" {
		fail("dossier des événements inconnu")
		return
	}
	if exists {
		ev.Path = old.Path
	}
	if err := events.Save(ev, op.Contenu, e.eventsDir, e.creatorHistory); err != nil {
		fail(err.Error())
		return
	}
	e.lib = e.lib.With(ev)
	reply.Existe = true
	reply.Message = "Événement enregistré."
	e.log.Info("mode créateur : événement écrit", "par", core.NameOf(ctx.World, id), "evenement", name, "fichier", ev.Path)
	e.publish(ctx, EventMapEdited, bus.Data{"op": "script", "evenement": name, "par": core.NameOf(ctx.World, id)})
	p.out.Send(reply)
	// Les créateurs reçoivent la liste des événements à jour.
	for _, o := range sortedPlayers(e.players) {
		if q := e.players[o]; q.creator {
			e.sendCreator(ctx.World, o, true, 0, "", "")
		}
	}
}

// scriptUses : où un événement est utilisé (objets des cartes, PNJ).
func (e *Engine) scriptUses(name string) []string {
	out := []string{}
	for _, mn := range e.atlas.Names() {
		m, _ := e.atlas.Get(mn)
		for _, o := range m.ObjectsOf(tilemap.ClassEvent) {
			if o.Str("script") == name {
				out = append(out, fmt.Sprintf("carte %s, « %s » (%d ; %d)", mn, o.Name, o.Cell().X, o.Cell().Y))
			}
		}
	}
	if e.mods != nil {
		for _, n := range e.mods.NPCs() {
			if n.Dialogue == name {
				out = append(out, fmt.Sprintf("dialogue de %s (%s)", n.Nom, n.ID))
			}
		}
	}
	return out
}
