package netserver

import (
	"encoding/json"
	"math"

	"github.com/coder/websocket"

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
	switch c.kind {
	case cmdLogin:
		s.enter(ctx, c.s)
		return
	case cmdLogout:
		s.leave(ctx, c.s)
		return
	}
	// Commandes de jeu : uniquement pour une session en jeu.
	if c.s.entity == 0 || s.online[c.s.entity] != c.s {
		return
	}
	w := ctx.World
	p := ecs.Get[core.Position](w, c.s.entity)
	t := ecs.Get[core.Trajet](w, c.s.entity)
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

// enter fait entrer un joueur dans le monde : son personnage est retrouvé
// (ou créé au point de départ) et marqué connecté.
func (s *Server) enter(ctx *sim.Context, sess *session) {
	select {
	case <-sess.done:
		return // déjà parti
	default:
	}
	w := ctx.World
	var e ecs.EntityID
	ecs.Each(w, func(id ecs.EntityID, j *core.Joueur) {
		if e == 0 && j.Compte == sess.account {
			e = id
		}
	})
	start, _ := s.atlas.Get(s.cfg.StartMap)
	pt, _ := start.Point(s.cfg.StartPoint)
	if e == 0 {
		e = w.NewEntity()
		ecs.Add(w, e, core.Joueur{Compte: sess.account})
		ecs.Add(w, e, core.Nom{Valeur: sess.account})
		ecs.Add(w, e, core.Apparence{Sprite: "joueur"})
		ecs.Add(w, e, core.At(start.Name, pt.Cell()))
		ecs.Add(w, e, core.Trajet{Vitesse: s.cfg.PlayerSpeed})
		ctx.RequestSave()
		sess.log.Info("nouveau personnage", "entité", e)
	}
	// Personnage sur une carte disparue : retour au départ.
	if p := ecs.Get[core.Position](w, e); p == nil {
		ecs.Add(w, e, core.At(start.Name, pt.Cell()))
	} else if m, ok := s.atlas.Get(p.Carte); !ok || !m.InBounds(p.Cell()) {
		*p = core.At(start.Name, pt.Cell())
	}
	if !ecs.Has[core.Trajet](w, e) {
		ecs.Add(w, e, core.Trajet{Vitesse: s.cfg.PlayerSpeed})
	}
	// Une seule connexion par compte : la plus récente l'emporte.
	if old := s.online[e]; old != nil {
		old.log.Info("connexion remplacée par une nouvelle")
		old.send(protocol.Erreur{Type: protocol.TypeErreur, Message: "connecté depuis un autre endroit", Fatale: true})
		old.entity = 0
		go func() { // laisser partir le message avant de fermer
			<-afterWrite(old)
			old.close(websocket.StatusPolicyViolation, "connexion remplacée")
		}()
	}
	ecs.Add(w, e, core.Connecte{})
	s.online[e] = sess
	sess.entity, sess.mapName = e, ""
	sess.send(protocol.Bienvenue{Type: protocol.TypeBienvenue, VersionProtocole: protocol.Version,
		Entite: uint64(e), Nom: sess.account, Nouveau: sess.created})
	sess.log.Info("joueur entré dans le monde", "entité", e, "position", ecs.Get[core.Position](w, e))
}

// afterWrite renvoie un canal fermé quand la file d'envoi est vide (ou la
// session fermée), au plus tard après le délai d'écriture.
func afterWrite(sess *session) <-chan struct{} {
	ch := make(chan struct{})
	go func() {
		defer close(ch)
		for i := 0; i < 50 && len(sess.out) > 0; i++ {
			select {
			case <-sess.done:
				return
			default:
			}
			sleepShort()
		}
	}()
	return ch
}

func (s *Server) leave(ctx *sim.Context, sess *session) {
	e := sess.entity
	if e == 0 || s.online[e] != sess {
		return
	}
	delete(s.online, e)
	w := ctx.World
	if w.Alive(e) {
		ecs.Remove[core.Connecte](w, e)
		if t := ecs.Get[core.Trajet](w, e); t != nil {
			t.Chemin, t.Direction = nil, tilemap.Cell{}
		}
	}
	sess.log.Info("joueur sorti du monde", "entité", e)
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
		heure := protocol.Heure{Jour: ctx.Clock.Day(), Heure: h, Minute: mn,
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

// Online renvoie le nombre de joueurs en jeu (lecture depuis la boucle).
func (s *Server) Online() int { return len(s.online) }

func round2(v float64) float64 { return math.Round(v*100) / 100 }
