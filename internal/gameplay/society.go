package gameplay

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/bus"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/core"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/economy"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/ecs"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/items"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/protocol"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/sim"
)

// Canaux de discussion.
const (
	ChanLocal  = "local"  // joueurs proches (rayon réglable)
	ChanWorld  = "monde"  // tout le serveur (désactivable)
	ChanGroup  = "groupe" // membres du groupe
	ChanGuild  = "guilde" // membres de la guilde en jeu
	ChanWhisp  = "prive"  // un joueur, par son nom
	ChanSystem = "systeme"
)

// Événements publiés sur le bus.
const (
	EventSpoke       = "parole"          // {entite, canal, texte}
	EventGuildFound  = "guilde_fondee"   // {entite, guilde}
	EventGuildJoined = "guilde_rejointe" // {entite, guilde}
)

// Action d'invitation près d'un joueur.
const ActionInviteGroup = "inviter_groupe"

const (
	maxChat     = 200 // caractères par message
	chatBurst   = 5   // messages d'affilée…
	chatRefill  = 2.0 // … puis un toutes les 2 secondes
	inviteDelay = 60.0
)

// SocietyRules : réglages de la discussion, des groupes et des guildes.
type SocietyRules struct {
	LocalRange float64 // cases
	World      bool    // canal monde ouvert
	GroupMax   int
	GuildCost  int     // prix de fondation d'une guilde (pièces retirées de l'économie)
	LootShare  string  // hasard ou vainqueur
	ShareRange float64 // cases
}

// SetSociety règle la discussion, les groupes et les guildes.
func (e *Engine) SetSociety(r SocietyRules) { e.society = r }

// group : un groupe de joueurs (le temps de la session : il n'est pas
// sauvegardé).
type group struct {
	leader  ecs.EntityID
	members []ecs.EntityID
}

type invite struct {
	kind  string // groupe ou guilde
	from  ecs.EntityID
	guild ecs.EntityID
	wait  float64
}

func (e *Engine) groupOf(id ecs.EntityID) *group {
	for _, g := range e.groups {
		if slices.Contains(g.members, id) {
			return g
		}
	}
	return nil
}

// --- Discussion ---

// cleanText : sans caractères de contrôle, espaces resserrés, tronqué.
func cleanText(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) > maxChat {
		s = string([]rune(s)[:maxChat])
	}
	return s
}

func (e *Engine) system(id ecs.EntityID, text string) {
	if p := e.players[id]; p != nil {
		p.out.Send(protocol.Parole{Type: protocol.TypeParole, Canal: ChanSystem, Texte: text})
	}
}

// playerByName : personnage en jeu de ce nom (sans tenir compte de la casse).
func (e *Engine) playerByName(w *ecs.World, name string) ecs.EntityID {
	for _, id := range sortedPlayers(e.players) {
		if strings.EqualFold(core.NameOf(w, id), strings.TrimSpace(name)) {
			return id
		}
	}
	return 0
}

// Say : le joueur parle sur un canal.
func (e *Engine) Say(ctx *sim.Context, id ecs.EntityID, m protocol.ClientMessage) {
	w := ctx.World
	p := e.players[id]
	if p == nil {
		return
	}
	text := cleanText(m.Texte)
	if text == "" || e.modCommand(ctx, id, text) || e.muted(w, id) {
		return
	}
	// Anti-flood : jeton par message, regagnés avec le temps.
	if p.chatTokens < 1 {
		e.system(id, "Doucement : attendez un peu avant de reparler.")
		return
	}
	p.chatTokens--
	name := core.NameOf(w, id)
	msg := protocol.Parole{Type: protocol.TypeParole, Canal: m.Canal, De: name, DeID: uint64(id), Texte: text}
	var to []ecs.EntityID
	switch m.Canal {
	case ChanLocal:
		pos := ecs.Get[core.Position](w, id)
		for _, o := range sortedPlayers(e.players) {
			if op := ecs.Get[core.Position](w, o); pos != nil && op != nil && op.Carte == pos.Carte &&
				math.Hypot(op.X-pos.X, op.Y-pos.Y) <= e.society.LocalRange {
				to = append(to, o)
			}
		}
	case ChanWorld:
		if !e.society.World {
			e.system(id, "Le canal « monde » est fermé sur ce serveur.")
			return
		}
		to = sortedPlayers(e.players)
	case ChanGroup:
		g := e.groupOf(id)
		if g == nil {
			e.system(id, "Vous n'êtes pas dans un groupe.")
			return
		}
		to = g.members
	case ChanGuild:
		mb := ecs.Get[core.Membre](w, id)
		if mb == nil {
			e.system(id, "Vous n'êtes pas dans une guilde.")
			return
		}
		for _, o := range sortedPlayers(e.players) {
			if om := ecs.Get[core.Membre](w, o); om != nil && om.Guilde == mb.Guilde {
				to = append(to, o)
			}
		}
	case ChanWhisp:
		target := e.playerByName(w, m.A)
		if target == 0 {
			e.system(id, fmt.Sprintf("Personne du nom de « %s » n'est en jeu.", cleanText(m.A)))
			return
		}
		msg.A = core.NameOf(w, target)
		to = []ecs.EntityID{id}
		if target != id {
			to = append(to, target)
		}
	default:
		e.system(id, "Canal inconnu.")
		return
	}
	for _, o := range to {
		if op := e.players[o]; op != nil {
			op.out.Send(msg)
		}
	}
	e.log.Info("discussion", "canal", m.Canal, "de", name, "a", msg.A, "texte", text)
	e.logChat(ChatLine{Le: time.Now(), Canal: m.Canal, De: name, A: msg.A, Texte: text})
	e.publish(ctx, EventSpoke, bus.Data{"entite": uint64(id), "canal": m.Canal, "texte": text})
}

// --- Groupes ---

func (e *Engine) leaveGroup(id ecs.EntityID, why string) {
	g := e.groupOf(id)
	if g == nil {
		return
	}
	g.members = slices.DeleteFunc(g.members, func(x ecs.EntityID) bool { return x == id })
	if p := e.players[id]; p != nil {
		p.lastGroup = ""
		p.out.Send(protocol.EtatGroupe{Type: protocol.TypeGroupe, Membres: []protocol.MembreGroupe{}})
	}
	if len(g.members) <= 1 {
		for _, m := range g.members {
			e.system(m, "Le groupe est dissous.")
			if p := e.players[m]; p != nil {
				p.lastGroup = ""
				p.out.Send(protocol.EtatGroupe{Type: protocol.TypeGroupe, Membres: []protocol.MembreGroupe{}})
			}
		}
		e.groups = slices.DeleteFunc(e.groups, func(x *group) bool { return x == g })
		return
	}
	if g.leader == id {
		g.leader = g.members[0]
	}
	for _, m := range g.members {
		e.system(m, why)
	}
}

// GroupOp : opération de groupe.
func (e *Engine) GroupOp(ctx *sim.Context, id ecs.EntityID, m protocol.ClientMessage) {
	w := ctx.World
	p := e.players[id]
	if p == nil {
		return
	}
	target := parseEntity(m.Cible, "entite:")
	g := e.groupOf(id)
	name := core.NameOf(w, id)
	switch m.Operation {
	case "inviter":
		tp := e.players[target]
		switch {
		case tp == nil || target == id:
			e.system(id, "Ce joueur n'est pas en jeu.")
		case e.groupOf(target) != nil:
			e.system(id, core.NameOf(w, target)+" est déjà dans un groupe.")
		case g != nil && g.leader != id:
			e.system(id, "Seul le chef du groupe peut inviter.")
		case g != nil && len(g.members) >= e.society.GroupMax:
			e.system(id, fmt.Sprintf("Le groupe est complet (%d).", e.society.GroupMax))
		default:
			tp.invites["groupe"] = &invite{kind: "groupe", from: id, wait: inviteDelay}
			tp.out.Send(protocol.Invitation{Type: protocol.TypeInvitation, Genre: "groupe", De: name})
			e.system(id, "Invitation envoyée à "+core.NameOf(w, target)+".")
		}
	case "accepter", "refuser":
		inv := p.invites["groupe"]
		if inv == nil {
			return
		}
		delete(p.invites, "groupe")
		if m.Operation == "refuser" {
			e.system(inv.from, name+" décline votre invitation.")
			return
		}
		if e.players[inv.from] == nil || g != nil {
			e.system(id, "Cette invitation n'est plus valable.")
			return
		}
		ig := e.groupOf(inv.from)
		if ig == nil {
			ig = &group{leader: inv.from, members: []ecs.EntityID{inv.from}}
			e.groups = append(e.groups, ig)
		}
		if ig.leader != inv.from || len(ig.members) >= e.society.GroupMax {
			e.system(id, "Cette invitation n'est plus valable.")
			return
		}
		ig.members = append(ig.members, id)
		for _, mm := range ig.members {
			e.system(mm, name+" rejoint le groupe.")
		}
	case "quitter":
		if g != nil {
			e.leaveGroup(id, name+" quitte le groupe.")
		}
	case "exclure":
		if g == nil || g.leader != id || target == id || !slices.Contains(g.members, target) {
			return
		}
		e.system(target, "Vous êtes exclu du groupe.")
		e.leaveGroup(target, core.NameOf(w, target)+" est exclu du groupe.")
	case "chef":
		if g == nil || g.leader != id || !slices.Contains(g.members, target) {
			return
		}
		g.leader = target
		for _, mm := range g.members {
			e.system(mm, core.NameOf(w, target)+" mène désormais le groupe.")
		}
	}
}

func (e *Engine) sendGroup(w *ecs.World, id ecs.EntityID, p *player) {
	msg := protocol.EtatGroupe{Type: protocol.TypeGroupe, Membres: []protocol.MembreGroupe{}}
	if g := e.groupOf(id); g != nil {
		msg.Chef = uint64(g.leader)
		for _, m := range g.members {
			mg := protocol.MembreGroupe{ID: uint64(m), Nom: core.NameOf(w, m)}
			if v := ecs.Get[core.Vie](w, m); v != nil {
				mg.Vie, mg.VieMax = int(math.Ceil(v.Points)), int(math.Round(e.Stats(w, m)[items.StatLifeMax]))
			}
			if pos := ecs.Get[core.Position](w, m); pos != nil {
				mg.Carte = pos.Carte
			}
			msg.Membres = append(msg.Membres, mg)
		}
	}
	if b, _ := json.Marshal(msg); string(b) != p.lastGroup {
		p.lastGroup = string(b)
		p.out.Send(msg)
	}
}

// --- Guildes ---

func guildMembers(w *ecs.World, gid ecs.EntityID) []ecs.EntityID {
	var list []ecs.EntityID
	ecs.Each(w, func(id ecs.EntityID, m *core.Membre) {
		if m.Guilde == gid {
			list = append(list, id)
		}
	})
	slices.Sort(list)
	return list
}

func (e *Engine) guildNotice(w *ecs.World, gid ecs.EntityID, text string) {
	for _, id := range guildMembers(w, gid) {
		e.system(id, text)
	}
}

var rankOrder = map[string]int{core.RankLeader: 3, core.RankOfficer: 2, core.RankMember: 1}

// GuildOp : opération de guilde.
func (e *Engine) GuildOp(ctx *sim.Context, id ecs.EntityID, m protocol.ClientMessage) {
	w := ctx.World
	p := e.players[id]
	if p == nil {
		return
	}
	name := core.NameOf(w, id)
	mine := ecs.Get[core.Membre](w, id)
	target := parseEntity(m.Cible, "entite:")
	other := ecs.Get[core.Membre](w, target)
	sameGuild := mine != nil && other != nil && other.Guilde == mine.Guilde && target != id
	switch m.Operation {
	case "fonder":
		gname := cleanText(m.Nom)
		taken := false
		ecs.Each(w, func(_ ecs.EntityID, g *core.Guilde) { taken = taken || strings.EqualFold(g.Nom, gname) })
		switch {
		case mine != nil:
			e.system(id, "Quittez d'abord votre guilde.")
		case utf8.RuneCountInString(gname) < 3 || utf8.RuneCountInString(gname) > 30:
			e.system(id, "Le nom d'une guilde fait de 3 à 30 caractères.")
		case taken:
			e.system(id, "Une guilde porte déjà ce nom.")
		case e.society.GuildCost > 0 && (e.ledger == nil || economy.Balance(w, id) < e.society.GuildCost):
			e.system(id, fmt.Sprintf("Fonder une guilde coûte %d pièces.", e.society.GuildCost))
		default:
			if e.society.GuildCost > 0 {
				if err := e.ledger.Burn(ctx, id, e.society.GuildCost, "fondation de la guilde « "+gname+" »"); err != nil {
					e.system(id, err.Error())
					return
				}
			}
			gid := w.NewEntity()
			ecs.Add(w, gid, core.Guilde{Nom: gname, Jour: ctx.Clock.Day()})
			ecs.Add(w, gid, core.Nom{Valeur: gname})
			ecs.Add(w, id, core.Membre{Guilde: gid, Rang: core.RankLeader})
			ctx.RequestSave()
			e.system(id, fmt.Sprintf("Vous fondez la guilde « %s ».", gname))
			e.publish(ctx, EventGuildFound, bus.Data{"entite": uint64(id), "guilde": gname})
		}
	case "inviter":
		tp := e.players[target]
		switch {
		case mine == nil || rankOrder[mine.Rang] < 2:
			e.system(id, "Seuls le chef et les officiers d'une guilde peuvent inviter.")
		case tp == nil || target == id:
			e.system(id, "Ce joueur n'est pas en jeu.")
		case other != nil:
			e.system(id, core.NameOf(w, target)+" est déjà dans une guilde.")
		default:
			gname := core.NameOf(w, mine.Guilde)
			tp.invites["guilde"] = &invite{kind: "guilde", from: id, guild: mine.Guilde, wait: inviteDelay}
			tp.out.Send(protocol.Invitation{Type: protocol.TypeInvitation, Genre: "guilde", De: name, Guilde: gname})
			e.system(id, "Invitation envoyée à "+core.NameOf(w, target)+".")
		}
	case "accepter", "refuser":
		inv := p.invites["guilde"]
		if inv == nil {
			return
		}
		delete(p.invites, "guilde")
		if m.Operation == "refuser" {
			e.system(inv.from, name+" décline votre invitation.")
			return
		}
		if mine != nil || !ecs.Has[core.Guilde](w, inv.guild) {
			e.system(id, "Cette invitation n'est plus valable.")
			return
		}
		ecs.Add(w, id, core.Membre{Guilde: inv.guild, Rang: core.RankMember})
		ctx.RequestSave()
		gname := core.NameOf(w, inv.guild)
		e.guildNotice(w, inv.guild, name+" rejoint la guilde.")
		e.publish(ctx, EventGuildJoined, bus.Data{"entite": uint64(id), "guilde": gname})
	case "quitter":
		if mine == nil {
			return
		}
		gid := mine.Guilde
		wasLeader := mine.Rang == core.RankLeader
		ecs.Remove[core.Membre](w, id)
		rest := guildMembers(w, gid)
		e.system(id, "Vous quittez la guilde.")
		if len(rest) == 0 {
			w.Destroy(gid) // plus personne : la guilde disparaît
		} else if wasLeader {
			// Le plus gradé (puis le plus ancien) devient chef.
			best := rest[0]
			for _, r := range rest {
				if rankOrder[ecs.Get[core.Membre](w, r).Rang] > rankOrder[ecs.Get[core.Membre](w, best).Rang] {
					best = r
				}
			}
			ecs.Get[core.Membre](w, best).Rang = core.RankLeader
			e.guildNotice(w, gid, fmt.Sprintf("%s quitte la guilde ; %s en devient le chef.", name, core.NameOf(w, best)))
		} else {
			e.guildNotice(w, gid, name+" quitte la guilde.")
		}
		ctx.RequestSave()
	case "exclure":
		if !sameGuild || rankOrder[mine.Rang] <= rankOrder[other.Rang] {
			e.system(id, "Vous ne pouvez pas exclure ce membre.")
			return
		}
		gid := mine.Guilde
		ecs.Remove[core.Membre](w, target)
		e.system(target, "Vous êtes exclu de la guilde.")
		e.guildNotice(w, gid, core.NameOf(w, target)+" est exclu de la guilde.")
		ctx.RequestSave()
	case "promouvoir", "retrograder":
		if !sameGuild || mine.Rang != core.RankLeader {
			e.system(id, "Seul le chef change les rangs.")
			return
		}
		switch {
		case m.Operation == "promouvoir" && other.Rang == core.RankMember:
			other.Rang = core.RankOfficer
		case m.Operation == "promouvoir" && other.Rang == core.RankOfficer:
			other.Rang, mine.Rang = core.RankLeader, core.RankOfficer // passation
		case m.Operation == "retrograder" && other.Rang == core.RankOfficer:
			other.Rang = core.RankMember
		default:
			return
		}
		e.guildNotice(w, mine.Guilde, fmt.Sprintf("%s est désormais %s.", core.NameOf(w, target), other.Rang))
		ctx.RequestSave()
	}
}

func (e *Engine) sendGuild(w *ecs.World, id ecs.EntityID, p *player) {
	msg := protocol.EtatGuilde{Type: protocol.TypeGuilde, Membres: []protocol.MembreGuilde{}, Cout: e.society.GuildCost}
	if mb := ecs.Get[core.Membre](w, id); mb != nil {
		if g := ecs.Get[core.Guilde](w, mb.Guilde); g != nil {
			msg.Nom, msg.Rang, msg.Jour = g.Nom, mb.Rang, g.Jour
			for _, o := range guildMembers(w, mb.Guilde) {
				_, online := e.players[o]
				msg.Membres = append(msg.Membres, protocol.MembreGuilde{ID: uint64(o), Nom: core.NameOf(w, o),
					Rang: ecs.Get[core.Membre](w, o).Rang, EnLigne: online})
			}
			slices.SortStableFunc(msg.Membres, func(a, b protocol.MembreGuilde) int { return rankOrder[b.Rang] - rankOrder[a.Rang] })
		}
	}
	if b, _ := json.Marshal(msg); string(b) != p.lastGuild {
		p.lastGuild = string(b)
		p.out.Send(msg)
	}
}

// sendOnline : liste des personnages en jeu, quand elle change.
func (e *Engine) sendOnline(w *ecs.World, p *player) {
	msg := protocol.EnLigne{Type: protocol.TypeEnLigne, Joueurs: []protocol.Partie{}}
	for _, o := range sortedPlayers(e.players) {
		msg.Joueurs = append(msg.Joueurs, protocol.Partie{ID: uint64(o), Nom: core.NameOf(w, o)})
	}
	if b, _ := json.Marshal(msg); string(b) != p.lastOnline {
		p.lastOnline = string(b)
		p.out.Send(msg)
	}
}

// societyTick : jetons de discussion, invitations qui expirent.
func (e *Engine) societyTick(ctx *sim.Context) {
	dt := ctx.Step.RealSeconds
	for _, p := range e.players {
		p.chatTokens = math.Min(chatBurst, p.chatTokens+dt/chatRefill)
		for k, inv := range p.invites {
			if inv.wait -= dt; inv.wait <= 0 {
				delete(p.invites, k)
			}
		}
	}
}

// groupActions : « Inviter dans le groupe » près d'un joueur.
func (e *Engine) groupActions(w *ecs.World, id ecs.EntityID, pos *core.Position) []protocol.Action {
	var list []protocol.Action
	if g := e.groupOf(id); g != nil && (g.leader != id || len(g.members) >= e.society.GroupMax) {
		return nil
	}
	for _, other := range sortedPlayers(e.players) {
		op := ecs.Get[core.Position](w, other)
		if other == id || op == nil || op.Carte != pos.Carte || math.Hypot(op.X-pos.X, op.Y-pos.Y) > entityRange || e.groupOf(other) != nil {
			continue
		}
		list = append(list, protocol.Action{ID: ActionInviteGroup, Libelle: "Inviter " + core.NameOf(w, other) + " dans le groupe",
			Cible: "entite:" + strconv.FormatUint(uint64(other), 10)})
	}
	return list
}
