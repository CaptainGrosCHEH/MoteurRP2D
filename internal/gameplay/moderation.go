package gameplay

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/accounts"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/bus"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/core"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/economy"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/ecs"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/events"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/items"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/protocol"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/sim"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/tilemap"
)

// EventModeration : action de modération {par, action, cible, motif}.
const EventModeration = "moderation"

const chatLogSize = 300

// ChatLine : une ligne du journal de discussion (pour l'administration).
type ChatLine struct {
	Le    time.Time `json:"le"`
	Canal string    `json:"canal"`
	De    string    `json:"de"`
	A     string    `json:"a,omitempty"`
	Texte string    `json:"texte"`
}

// SetRole donne au personnage le rôle de son compte (joueur, moderateur,
// admin).
func (e *Engine) SetRole(id ecs.EntityID, role string) {
	if p := e.players[id]; p != nil {
		p.role = role
	}
}

// SetKicker : fonction qui expulse un personnage (fournie par le réseau).
func (e *Engine) SetKicker(f func(ctx *sim.Context, id ecs.EntityID, reason string) bool) {
	e.kicker = f
}

func (e *Engine) logChat(l ChatLine) {
	e.chatLog = append(e.chatLog, l)
	if len(e.chatLog) > chatLogSize {
		e.chatLog = slices.Delete(e.chatLog, 0, len(e.chatLog)-chatLogSize)
	}
}

// ChatLog renvoie les dernières lignes de discussion (à appeler dans la
// boucle).
func (e *Engine) ChatLog() []ChatLine { return slices.Clone(e.chatLog) }

// Announce envoie une annonce à tous les joueurs.
func (e *Engine) Announce(ctx *sim.Context, from, text string) {
	text = cleanText(text)
	if text == "" {
		return
	}
	for _, id := range sortedPlayers(e.players) {
		p := e.players[id]
		p.out.Send(protocol.Parole{Type: protocol.TypeParole, Canal: ChanSystem, Texte: "📢 " + text})
		p.out.Send(protocol.Notification{Type: protocol.TypeNotification, Texte: "📢 " + text})
	}
	e.logChat(ChatLine{Le: time.Now(), Canal: "annonce", De: from, Texte: text})
	e.log.Info("annonce", "par", from, "texte", text)
}

// Mute rend le personnage muet pendant minutes (0 : rend la parole).
func (e *Engine) Mute(ctx *sim.Context, id ecs.EntityID, minutes int, reason, by string) error {
	w := ctx.World
	if !ecs.Has[core.Joueur](w, id) {
		return fmt.Errorf("personnage inconnu")
	}
	name := core.NameOf(w, id)
	if minutes <= 0 {
		ecs.Remove[core.Muet](w, id)
		e.system(id, "Vous pouvez de nouveau parler.")
		e.log.Info("modération : parole rendue", "par", by, "personnage", name)
	} else {
		until := time.Now().Add(time.Duration(minutes) * time.Minute)
		ecs.Add(w, id, core.Muet{Jusqua: until.Unix(), Motif: reason, Par: by})
		msg := fmt.Sprintf("Vous ne pouvez plus parler pendant %d minute(s)", minutes)
		if reason != "" {
			msg += " : " + reason
		}
		e.system(id, msg+".")
		e.log.Info("modération : muet", "par", by, "personnage", name, "minutes", minutes, "motif", reason)
	}
	ctx.RequestSave()
	e.publish(ctx, EventModeration, bus.Data{"par": by, "action": "muet", "cible": name, "motif": reason})
	return nil
}

// muted indique si le personnage est muet (et lui dit jusqu'à quand).
func (e *Engine) muted(w *ecs.World, id ecs.EntityID) bool {
	m := ecs.Get[core.Muet](w, id)
	if m == nil {
		return false
	}
	left := time.Until(time.Unix(m.Jusqua, 0))
	if left <= 0 {
		ecs.Remove[core.Muet](w, id)
		return false
	}
	e.system(id, fmt.Sprintf("Vous êtes muet encore %d minute(s).", int(math.Ceil(left.Minutes()))))
	return true
}

// Kick expulse un personnage en jeu.
func (e *Engine) Kick(ctx *sim.Context, id ecs.EntityID, reason, by string) bool {
	if e.kicker == nil {
		return false
	}
	name := core.NameOf(ctx.World, id)
	if reason == "" {
		reason = "expulsé par la modération"
	} else {
		reason = "expulsé : " + reason
	}
	ok := e.kicker(ctx, id, reason)
	if ok {
		e.log.Info("modération : expulsion", "par", by, "personnage", name, "motif", reason)
		e.publish(ctx, EventModeration, bus.Data{"par": by, "action": "expulser", "cible": name, "motif": reason})
	}
	return ok
}

// modCommand : commandes de modération tapées dans la discussion
// (« /annonce », « /expulser Nom motif », « /muet Nom minutes motif »,
// « /parole Nom », « /aide »). Renvoie vrai si le texte était une commande.
func (e *Engine) modCommand(ctx *sim.Context, id ecs.EntityID, text string) bool {
	if !strings.HasPrefix(text, "/") {
		return false
	}
	p := e.players[id]
	w := ctx.World
	fields := strings.Fields(text)
	cmd := strings.ToLower(strings.TrimPrefix(fields[0], "/"))
	args := fields[1:]
	by := core.NameOf(w, id)
	if accounts.RoleLevel(p.role) < 1 {
		e.system(id, "Commande inconnue. Pour un message privé : /m Nom message.")
		return true
	}
	target := func() ecs.EntityID {
		if len(args) == 0 {
			e.system(id, "Précisez le nom du personnage.")
			return 0
		}
		t := e.playerByName(w, args[0])
		if t == 0 {
			e.system(id, fmt.Sprintf("Personne du nom de « %s » n'est en jeu.", args[0]))
		}
		return t
	}
	switch cmd {
	case "annonce":
		e.Announce(ctx, by, strings.Join(args, " "))
	case "expulser":
		if t := target(); t != 0 {
			if !e.Kick(ctx, t, strings.Join(args[1:], " "), by) {
				e.system(id, "Expulsion impossible.")
			}
		}
	case "muet":
		if t := target(); t != 0 {
			minutes := 10
			rest := args[1:]
			if len(rest) > 0 {
				if n, err := strconv.Atoi(rest[0]); err == nil {
					minutes, rest = n, rest[1:]
				}
			}
			if err := e.Mute(ctx, t, max(minutes, 1), strings.Join(rest, " "), by); err == nil {
				e.system(id, fmt.Sprintf("%s est muet pour %d minute(s).", core.NameOf(w, t), max(minutes, 1)))
			}
		}
	case "parole":
		if t := target(); t != 0 {
			if err := e.Mute(ctx, t, 0, "", by); err == nil {
				e.system(id, core.NameOf(w, t)+" peut de nouveau parler.")
			}
		}
	default:
		e.system(id, "Commandes de modération : /annonce texte · /expulser Nom [motif] · /muet Nom [minutes] [motif] · /parole Nom.")
	}
	return true
}

// PlayerInfo : un personnage en jeu, vu par l'administration.
type PlayerInfo struct {
	ID     ecs.EntityID `json:"entite"`
	Nom    string       `json:"nom"`
	Compte string       `json:"compte"`
	Role   string       `json:"role"`
	Carte  string       `json:"carte"`
	X      float64      `json:"x"`
	Y      float64      `json:"y"`
	Vie    int          `json:"vie"`
	VieMax int          `json:"vie_max"`
	Solde  int          `json:"solde"`
	Guilde string       `json:"guilde,omitempty"`
	Muet   int64        `json:"muet_jusqua,omitempty"`
}

// Players : personnages en jeu (à appeler dans la boucle).
func (e *Engine) Players(w *ecs.World) []PlayerInfo {
	var list []PlayerInfo
	for _, id := range sortedPlayers(e.players) {
		info := PlayerInfo{ID: id, Nom: core.NameOf(w, id), Role: e.players[id].role, Solde: economy.Balance(w, id)}
		if j := ecs.Get[core.Joueur](w, id); j != nil {
			info.Compte = j.Compte
		}
		if pos := ecs.Get[core.Position](w, id); pos != nil {
			info.Carte, info.X, info.Y = pos.Carte, math.Round(pos.X*10)/10, math.Round(pos.Y*10)/10
		}
		if v := ecs.Get[core.Vie](w, id); v != nil {
			info.Vie, info.VieMax = int(math.Ceil(v.Points)), int(math.Round(e.Stats(w, id)[items.StatLifeMax]))
		}
		if m := ecs.Get[core.Membre](w, id); m != nil {
			info.Guilde = core.NameOf(w, m.Guilde)
		}
		if m := ecs.Get[core.Muet](w, id); m != nil {
			info.Muet = m.Jusqua
		}
		list = append(list, info)
	}
	return list
}

// AdminGive donne (ou retire, quantité négative) des objets ou de l'argent
// à un personnage, au nom de l'administration.
func (e *Engine) AdminGive(ctx *sim.Context, id ecs.EntityID, item string, qty, money int, by string) error {
	w := ctx.World
	if !ecs.Has[core.Joueur](w, id) {
		return fmt.Errorf("personnage inconnu")
	}
	if item != "" && qty != 0 {
		if !e.catalog().Has(item) {
			return fmt.Errorf("objet %q inconnu", item)
		}
		e.ensureInventory(w, id)
		bag := ecs.Get[core.Inventaire](w, id)
		if qty > 0 {
			if left := e.catalog().Add(bag, item, qty); left > 0 {
				return fmt.Errorf("sac plein : %d donné(s) sur %d", qty-left, qty)
			}
		} else if !items.Remove(bag, item, -qty) {
			return fmt.Errorf("le personnage n'en a pas autant")
		}
	}
	if money != 0 {
		if e.ledger == nil {
			return fmt.Errorf("la monnaie n'est pas active")
		}
		var err error
		if money > 0 {
			err = e.ledger.Mint(ctx, id, money, "administration ("+by+")")
		} else {
			err = e.ledger.Burn(ctx, id, -money, "administration ("+by+")")
		}
		if err != nil {
			return err
		}
	}
	ctx.RequestSave()
	e.log.Info("administration : don", "par", by, "personnage", core.NameOf(w, id), "objet", item, "quantite", qty, "argent", money)
	return nil
}

// AdminTeleport déplace un personnage vers un point (ou une case) d'une
// carte.
func (e *Engine) AdminTeleport(ctx *sim.Context, id ecs.EntityID, carte, point string, x, y int, by string) error {
	w := ctx.World
	if point == "" {
		m, ok := e.atlas.Get(carte)
		if !ok {
			return fmt.Errorf("carte %q inconnue", carte)
		}
		if !m.Walkable(tilemapCell(x, y)) {
			return fmt.Errorf("case (%d ; %d) inaccessible", x, y)
		}
		pos := ecs.Get[core.Position](w, id)
		if pos == nil {
			return fmt.Errorf("personnage inconnu")
		}
		*pos = core.At(carte, tilemapCell(x, y))
		if t := ecs.Get[core.Trajet](w, id); t != nil {
			t.Chemin = nil
		}
	} else if err := e.teleport(w, id, eventsDest(carte, point)); err != nil {
		return err
	}
	e.log.Info("administration : téléportation", "par", by, "personnage", core.NameOf(w, id), "carte", carte, "point", point, "x", x, "y", y)
	return nil
}

func tilemapCell(x, y int) tilemap.Cell { return tilemap.Cell{X: x, Y: y} }

func eventsDest(carte, point string) events.Destination {
	return events.Destination{Carte: carte, Point: point}
}
