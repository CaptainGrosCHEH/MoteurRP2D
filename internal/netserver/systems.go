package netserver

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/accounts"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/core"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/ecs"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/protocol"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/sim"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/tilemap"
)

// ResetConnections retire l'état « connecté » laissé par une exécution
// précédente (à appeler au démarrage, avant la boucle) et arrête les
// personnages des joueurs.
func ResetConnections(w *ecs.World) {
	var ids []ecs.EntityID
	ecs.Each(w, func(id ecs.EntityID, _ *core.Connecte) { ids = append(ids, id) })
	for _, id := range ids {
		ecs.Remove[core.Connecte](w, id)
	}
	ecs.Each2(w, func(_ ecs.EntityID, _ *core.Joueur, t *core.Trajet) {
		t.Chemin, t.Direction = nil, tilemap.Cell{}
	})
}

// InputSystem applique les commandes reçues des joueurs. À placer en
// premier dans la boucle.
func (s *Server) InputSystem() sim.System {
	return sim.SystemFunc{SystemName: "reseau.entrees", Fn: func(ctx *sim.Context) {
		for range commandQueue {
			select {
			case c := <-s.cmds:
				s.apply(ctx, c)
			default:
				return
			}
		}
	}}
}

func (s *Server) apply(ctx *sim.Context, c command) {
	sess := c.s
	switch c.kind {
	case cmdLogin:
		s.authenticated(ctx, sess)
		return
	case cmdLogout:
		s.leave(ctx, sess)
		if s.byAccount[sess.key] == sess {
			delete(s.byAccount, sess.key)
		}
		return
	}
	if s.byAccount[sess.key] != sess {
		return // session remplacée ou déjà partie
	}
	switch c.kind {
	case cmdChoose:
		if sess.entity != 0 {
			return
		}
		j := ecs.Get[core.Joueur](ctx.World, c.id)
		if j == nil || accounts.Key(j.Compte) != sess.key {
			sess.send(protocol.Erreur{Type: protocol.TypeErreur, Message: "personnage inconnu"})
			return
		}
		s.enter(ctx, sess, c.id)
		return
	case cmdCreate:
		if sess.entity != 0 {
			return
		}
		if e, err := s.createCharacter(ctx, sess, c.name); err != nil {
			sess.send(protocol.Erreur{Type: protocol.TypeErreur, Message: err.Error()})
		} else {
			s.enter(ctx, sess, e)
		}
		return
	case cmdSwitch:
		s.leave(ctx, sess)
		s.sendAccount(ctx.World, sess)
		return
	}

	// Commandes de jeu : uniquement pour un personnage en jeu.
	if sess.entity == 0 || s.online[sess.entity] != sess {
		return
	}
	game := s.cfg.Game
	switch c.kind {
	case cmdAct:
		if game != nil {
			game.Act(ctx, sess.entity, c.action, c.target)
		}
		return
	case cmdAnswer:
		if game != nil {
			game.Answer(ctx, sess.entity, c.x)
		}
		return
	case cmdTrade:
		if game != nil {
			switch c.msg.Type {
			case protocol.TypeEchange:
				game.TradeOp(ctx, sess.entity, c.msg)
			case protocol.TypeBoutique:
				game.ShopOp(ctx, sess.entity, c.msg)
			case protocol.TypeDire:
				game.Say(ctx, sess.entity, c.msg)
			case protocol.TypeGroupe:
				game.GroupOp(ctx, sess.entity, c.msg)
			case protocol.TypeGuilde:
				game.GuildOp(ctx, sess.entity, c.msg)
			case protocol.TypeCreateur:
				game.CreatorOp(ctx, sess.entity, c.msg)
			}
		}
		return
	case cmdTarget:
		if game != nil {
			game.SetTarget(ctx, sess.entity, c.target)
		}
	case cmdCast:
		if game != nil {
			game.Cast(ctx, sess.entity, c.target)
		}
		return
	case cmdCraft:
		if game != nil {
			game.Craft(ctx, sess.entity, c.target)
		}
		return
	case cmdItem:
		if game != nil {
			game.ItemOp(ctx, sess.entity, c.action, c.x, c.y, c.px, c.py, c.target, int(c.id))
		}
		return
	}
	if game != nil && game.Busy(sess.entity) {
		return // pas de déplacement pendant un dialogue
	}
	w := ctx.World
	p := ecs.Get[core.Position](w, sess.entity)
	t := ecs.Get[core.Trajet](w, sess.entity)
	if p == nil || t == nil {
		return
	}
	switch c.kind {
	case cmdMoveTo:
		m, ok := s.atlas.Get(p.Carte)
		if !ok {
			return
		}
		path, ok := m.FindPath(p.Cell(), tilemap.Cell{X: c.x, Y: c.y}, maxPathNodes)
		if !ok {
			return // destination inaccessible : on reste sur place
		}
		// Si l'entité est entre deux cases, elle rejoint d'abord le centre
		// de la sienne (pour ne jamais couper un coin de mur).
		if center := core.At(p.Carte, p.Cell()); center.X != p.X || center.Y != p.Y {
			path = append([]tilemap.Cell{p.Cell()}, path...)
		}
		if len(path) == 0 {
			path = nil
		}
		t.Chemin, t.Direction = path, tilemap.Cell{}
	case cmdWalk:
		t.Direction = tilemap.Cell{X: c.x, Y: c.y}
		if len(t.Chemin) > 1 {
			t.Chemin = t.Chemin[:1] // finir le pas en cours, puis suivre la direction
		}
	}
}

// authenticated : la session vient de s'authentifier. Une seule session
// par compte : la plus récente remplace l'ancienne.
func (s *Server) authenticated(ctx *sim.Context, sess *session) {
	select {
	case <-sess.done:
		return // déjà partie
	default:
	}
	if old := s.byAccount[sess.key]; old != nil && old != sess {
		old.log.Info("connexion remplacée par une nouvelle")
		s.leave(ctx, old)
		old.send(protocol.Erreur{Type: protocol.TypeErreur, Message: "compte connecté depuis un autre endroit", Fatale: true})
		old.closeAfterFlush()
	}
	s.byAccount[sess.key] = sess
	s.sendAccount(ctx.World, sess)
}

// characters renvoie les personnages d'un compte, par identifiant croissant.
func characters(w *ecs.World, key string) []protocol.Personnage {
	list := []protocol.Personnage{}
	ecs.Each(w, func(id ecs.EntityID, j *core.Joueur) {
		if accounts.Key(j.Compte) != key {
			return
		}
		p := protocol.Personnage{ID: uint64(id), Nom: core.NameOf(w, id)}
		if pos := ecs.Get[core.Position](w, id); pos != nil {
			p.Carte = pos.Carte
		}
		list = append(list, p)
	})
	return list
}

func (s *Server) sendAccount(w *ecs.World, sess *session) {
	sess.send(protocol.Compte{Type: protocol.TypeCompte, VersionProtocole: protocol.Version,
		Compte: sess.account, Nouveau: sess.created,
		Personnages: characters(w, sess.key), Max: s.cfg.MaxCharacters})
}

// createCharacter crée un personnage au point de départ.
func (s *Server) createCharacter(ctx *sim.Context, sess *session, name string) (ecs.EntityID, error) {
	w := ctx.World
	name = strings.TrimSpace(name)
	if err := accounts.ValidateName(name); err != nil {
		return 0, fmt.Errorf("nom de personnage invalide : 3 à 20 caractères, lettres, chiffres, espaces, tirets ou apostrophes")
	}
	if n := len(characters(w, sess.key)); n >= s.cfg.MaxCharacters {
		return 0, fmt.Errorf("nombre maximal de personnages atteint (%d)", s.cfg.MaxCharacters)
	}
	taken := false
	ecs.Each(w, func(id ecs.EntityID, _ *core.Joueur) {
		if accounts.Key(core.NameOf(w, id)) == accounts.Key(name) {
			taken = true
		}
	})
	if taken {
		return 0, fmt.Errorf("le nom « %s » est déjà pris", name)
	}
	start, _ := s.atlas.Get(s.cfg.StartMap)
	pt, _ := start.Point(s.cfg.StartPoint)
	e := w.NewEntity()
	ecs.Add(w, e, core.Joueur{Compte: sess.account})
	ecs.Add(w, e, core.Nom{Valeur: name})
	ecs.Add(w, e, core.Apparence{Sprite: "joueur"})
	ecs.Add(w, e, core.At(start.Name, pt.Cell()))
	ecs.Add(w, e, core.Trajet{Vitesse: s.cfg.PlayerSpeed})
	ctx.RequestSave()
	sess.log.Info("nouveau personnage", "entité", e, "nom", name)
	return e, nil
}

// enter fait entrer un personnage dans le monde.
func (s *Server) enter(ctx *sim.Context, sess *session, e ecs.EntityID) {
	w := ctx.World
	start, _ := s.atlas.Get(s.cfg.StartMap)
	pt, _ := start.Point(s.cfg.StartPoint)
	// Personnage sur une carte disparue : retour au départ.
	if p := ecs.Get[core.Position](w, e); p == nil {
		ecs.Add(w, e, core.At(start.Name, pt.Cell()))
	} else if m, ok := s.atlas.Get(p.Carte); !ok || !m.InBounds(p.Cell()) {
		*p = core.At(start.Name, pt.Cell())
	}
	if !ecs.Has[core.Trajet](w, e) {
		ecs.Add(w, e, core.Trajet{Vitesse: s.cfg.PlayerSpeed})
	}
	ecs.Add(w, e, core.Connecte{})
	s.online[e] = sess
	sess.entity, sess.mapName = e, ""
	sess.send(protocol.Bienvenue{Type: protocol.TypeBienvenue, Entite: uint64(e), Nom: core.NameOf(w, e), Role: sess.role})
	if s.cfg.Game != nil {
		s.cfg.Game.Join(ctx, e, player{sess})
		s.cfg.Game.SetRole(e, sess.role)
	}
	sess.log.Info("personnage entré dans le monde", "entité", e, "nom", core.NameOf(w, e))
}

// leave retire le personnage de la session du monde (il y reste, invisible).
func (s *Server) leave(ctx *sim.Context, sess *session) {
	e := sess.entity
	sess.entity = 0
	if e == 0 || s.online[e] != sess {
		return
	}
	delete(s.online, e)
	if s.cfg.Game != nil {
		s.cfg.Game.Leave(ctx, e)
	}
	w := ctx.World
	if w.Alive(e) {
		ecs.Remove[core.Connecte](w, e)
		if t := ecs.Get[core.Trajet](w, e); t != nil {
			t.Chemin, t.Direction = nil, tilemap.Cell{}
		}
	}
	sess.log.Info("personnage sorti du monde", "entité", e)
}

// OutputSystem envoie à chaque joueur l'état de sa carte. À placer en
// dernier dans la boucle.
func (s *Server) OutputSystem() sim.System {
	return sim.SystemFunc{SystemName: "reseau.sorties", Fn: func(ctx *sim.Context) {
		s.tickCount++
		if s.tickCount%s.cfg.SendEvery != 0 || len(s.online) == 0 {
			return
		}
		w := ctx.World
		h, mn := ctx.Clock.TimeOfDay()
		var saison, meteo string
		if sky := core.Sky(w); sky != nil {
			saison, meteo = sky.Saison, sky.Meteo
		}
		heure := protocol.Heure{Jour: ctx.Clock.Day(), Heure: h, Minute: mn, Saison: saison, Meteo: meteo,
			Periode: ctx.Clock.Period().String(), Lumiere: round2(ctx.Clock.Light())}

		// Entités visibles, par carte. Les joueurs hors ligne sont invisibles.
		byMap := map[string][]protocol.Entite{}
		ecs.Each(w, func(id ecs.EntityID, p *core.Position) {
			joueur := ecs.Has[core.Joueur](w, id)
			if joueur && !ecs.Has[core.Connecte](w, id) {
				return
			}
			v := protocol.Entite{ID: uint64(id), Sprite: "inconnu", X: round2(p.X), Y: round2(p.Y), Joueur: joueur}
			if n := ecs.Get[core.Nom](w, id); n != nil {
				v.Nom = n.Valeur
			}
			if a := ecs.Get[core.Apparence](w, id); a != nil {
				v.Sprite, v.Variante = a.Sprite, a.Variante
			}
			if m := ecs.Get[core.Membre](w, id); m != nil {
				v.Guilde = core.NameOf(w, m.Guilde)
			}
			if n := ecs.Get[core.Niveau](w, id); n != nil {
				v.Niveau = n.Valeur
			} else if m := ecs.Get[core.Monstre](w, id); m != nil {
				v.Niveau = m.Niveau
			}
			if l := ecs.Get[core.Vie](w, id); l != nil && l.Max > 0 && l.Points < l.Max {
				v.Vie = min(max(int(math.Ceil(100*l.Points/l.Max)), 1), 99)
			}
			byMap[p.Carte] = append(byMap[p.Carte], v)
		})

		encoded := map[string][]byte{}
		for e, sess := range s.online {
			p := ecs.Get[core.Position](w, e)
			if p == nil {
				continue
			}
			if sess.mapName != p.Carte {
				sess.mapName = p.Carte
				sess.send(protocol.Carte{Type: protocol.TypeCarte, Nom: p.Carte, URL: "/api/cartes/" + p.Carte})
			}
			b, ok := encoded[p.Carte]
			if !ok {
				list := byMap[p.Carte]
				if list == nil {
					list = []protocol.Entite{}
				}
				b, _ = json.Marshal(protocol.Etat{Type: protocol.TypeEtat, Tick: ctx.Step.Tick, Heure: heure, Entites: list})
				encoded[p.Carte] = b
			}
			sess.sendBytes(b)
		}
	}}
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }

// Notify envoie une notification à un joueur en jeu (modules.Notifier ;
// appelé depuis la boucle).
func (s *Server) Notify(e ecs.EntityID, text string) {
	if sess := s.online[e]; sess != nil {
		sess.send(protocol.Notification{Type: protocol.TypeNotification, Texte: text})
	}
}

// Broadcast envoie une notification à tous les joueurs en jeu.
func (s *Server) Broadcast(text string) {
	b, _ := json.Marshal(protocol.Notification{Type: protocol.TypeNotification, Texte: text})
	for _, sess := range s.online {
		sess.sendBytes(b)
	}
}

// Kick expulse le personnage en jeu (à appeler dans la boucle) : il quitte
// le monde, reçoit le motif, et sa connexion est fermée.
func (s *Server) Kick(ctx *sim.Context, e ecs.EntityID, reason string) bool {
	sess := s.online[e]
	if sess == nil {
		return false
	}
	s.drop(ctx, sess, reason)
	return true
}

// KickAccount expulse toutes les connexions d'un compte (en jeu ou au choix
// du personnage), par exemple après un bannissement.
func (s *Server) KickAccount(ctx *sim.Context, key, reason string) bool {
	sess := s.byAccount[key]
	if sess == nil {
		return false
	}
	s.drop(ctx, sess, reason)
	return true
}

func (s *Server) drop(ctx *sim.Context, sess *session, reason string) {
	s.leave(ctx, sess)
	if s.byAccount[sess.key] == sess {
		delete(s.byAccount, sess.key)
	}
	sess.log.Info("connexion fermée par l'administration", "motif", reason)
	sess.send(protocol.Erreur{Type: protocol.TypeErreur, Message: reason, Fatale: true})
	sess.closeAfterFlush()
}

// Session : une connexion, vue par l'administration.
type Session struct {
	Compte  string
	Role    string
	Entite  ecs.EntityID // 0 : au choix du personnage
	Adresse string
}

// Sessions renvoie les connexions ouvertes (à appeler dans la boucle).
func (s *Server) Sessions() []Session {
	var list []Session
	for _, sess := range s.byAccount {
		list = append(list, Session{Compte: sess.account, Role: sess.role, Entite: sess.entity, Adresse: sess.remote})
	}
	return list
}

// SetAccountRole change le rôle d'une connexion ouverte (à appeler dans la
// boucle) ; le personnage en jeu le reçoit aussitôt.
func (s *Server) SetAccountRole(key, role string) {
	if sess := s.byAccount[key]; sess != nil {
		sess.role = role
		limit := int64(maxMessageSize)
		if role == accounts.RoleAdmin {
			limit = maxAdminMessage
		}
		sess.conn.SetReadLimit(limit)
		if sess.entity != 0 && s.cfg.Game != nil {
			s.cfg.Game.SetRole(sess.entity, role)
		}
	}
}
