package events

import (
	"errors"
	"fmt"

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/core"
)

// Env relie l'interpréteur au monde, le temps d'un appel.
type Env interface {
	// Memory renvoie la mémoire de la portée demandée.
	Memory(scope string) *core.Memoire
	// Period renvoie la période de la journée ("jour", "nuit"…).
	Period() string
	// Sky renvoie la saison et le temps qu'il fait.
	Sky() (season, weather string)
	// HasPermit : le personnage a ce permis en vigueur (faux pour le monde).
	HasPermit(permit string) bool
	// NPCNeed : niveau d'un besoin du PNJ de l'événement (ok faux : pas de
	// PNJ ou pas ce besoin).
	NPCNeed(need string) (float64, bool)
	// Text remplace les champs {joueur}, {pnj}, {var:nom}… d'un texte.
	Text(s string) string
	// Teleport déplace le personnage vers une destination.
	Teleport(d Destination) error
	// LuaCommand exécute une commande de module ; un texte renvoyé est
	// affiché comme un message.
	LuaCommand(name string, args map[string]any) (string, error)
	// LuaCondition évalue une condition de module.
	LuaCondition(name string, args map[string]any) (bool, error)
	// Give ajoute des objets au sac et renvoie ce qui n'a pas tenu ; Take
	// les retire (tout ou rien) ; Count compte ; HasTag cherche un tag.
	Give(item string, qty int) (left int, err error)
	Take(item string, qty int) bool
	Count(item string) int
	HasTag(tag string) bool
	// Money renvoie l'argent du personnage ; Pay le débite (vers le puits) ;
	// Receive le crédite (création).
	Money() int
	Pay(amount int, motif string) error
	Receive(amount int, motif string) error
}

// Output est ce que le joueur doit voir : un message ou un choix.
type Output struct {
	Speaker string
	Text    string
	Choices []string // vide pour un simple message
	Input   *Input   // saisie d'un nombre (Min, Max)
}

type frame struct {
	cmds []Command
	pc   int
}

// Run est une exécution d'événement en cours pour un personnage. Elle
// s'arrête à chaque message ou choix, en attendant la réponse du joueur.
type Run struct {
	Event   string
	frames  []frame
	pending *Command // message ou choix affiché, en attente de réponse
}

// Limite de commandes exécutées sans attendre le joueur (protection).
const maxSteps = 10_000

// ErrBadChoice : réponse invalide à un choix.
var ErrBadChoice = errors.New("choix invalide")

// Start lance un événement. Renvoie ce qu'il faut afficher, ou nil si
// l'événement s'est terminé sans rien afficher.
func Start(ev *Event, env Env) (*Run, *Output, error) {
	r := &Run{Event: ev.Name, frames: []frame{{cmds: ev.Commandes}}}
	out, err := r.advance(env)
	return r, out, err
}

// Continue reprend après un message (choice ignoré) ou un choix (choice =
// numéro de l'option, à partir de 0). Renvoie nil quand l'événement est
// terminé.
func (r *Run) Continue(env Env, choice int) (*Output, error) {
	if r.pending == nil {
		return nil, nil
	}
	c := r.pending
	if c.Saisie != nil {
		if choice < c.Saisie.Min || choice > c.Saisie.Max {
			return r.output(env), ErrBadChoice
		}
		r.pending = nil
		env.Memory(ScopeCharacter).SetVar(c.Saisie.Variable, choice)
		return r.advance(env)
	}
	if c.Choix != "" {
		if choice < 0 || choice >= len(c.Options) {
			return r.output(env), ErrBadChoice
		}
		r.pending = nil
		if cmds := c.Options[choice].Commandes; len(cmds) > 0 {
			r.frames = append(r.frames, frame{cmds: cmds})
		}
	} else {
		r.pending = nil
	}
	return r.advance(env)
}

// Done indique si l'événement est terminé.
func (r *Run) Done() bool { return r.pending == nil && len(r.frames) == 0 }

func (r *Run) output(env Env) *Output {
	c := r.pending
	if c == nil {
		return nil
	}
	if c.Saisie != nil {
		return &Output{Speaker: env.Text(c.Nom), Text: env.Text(c.Saisie.Texte), Input: c.Saisie}
	}
	if c.Choix != "" {
		o := &Output{Speaker: env.Text(c.Nom), Text: env.Text(c.Choix)}
		for _, opt := range c.Options {
			o.Choices = append(o.Choices, env.Text(opt.Texte))
		}
		return o
	}
	return &Output{Speaker: env.Text(c.Nom), Text: env.Text(c.Message)}
}

// advance exécute les commandes jusqu'au prochain message ou choix.
func (r *Run) advance(env Env) (*Output, error) {
	for steps := 0; steps < maxSteps; steps++ {
		if len(r.frames) == 0 {
			return nil, nil
		}
		f := &r.frames[len(r.frames)-1]
		if f.pc >= len(f.cmds) {
			r.frames = r.frames[:len(r.frames)-1]
			continue
		}
		c := &f.cmds[f.pc]
		f.pc++
		switch c.Kind() {
		case "message", "choix", "saisie":
			r.pending = c
			return r.output(env), nil
		case "si":
			branch := c.Sinon
			if r.test(c.Si, env) {
				branch = c.Alors
			}
			if len(branch) > 0 {
				r.frames = append(r.frames, frame{cmds: branch})
			}
		case "interrupteur":
			v := true
			if c.Valeur != nil {
				v = *c.Valeur
			}
			env.Memory(c.Portee).SetSwitch(c.Interrupteur, v)
		case "variable":
			m := env.Memory(c.Portee)
			if c.Fixer != nil {
				m.SetVar(c.Variable, *c.Fixer)
			} else {
				m.SetVar(c.Variable, m.Var(c.Variable)+*c.Ajouter)
			}
		case "teleporter":
			if err := env.Teleport(*c.Teleporter); err != nil {
				r.frames = nil
				return nil, err
			}
		case "donner":
			left, err := env.Give(c.Donner.Objet, c.Donner.Qty())
			if err == nil && left > 0 {
				r.pending = &Command{Message: "Votre sac est plein : une partie n'a pas pu être prise."}
				return r.output(env), nil
			}
		case "retirer":
			env.Take(c.Retirer.Objet, c.Retirer.Qty())
		case "payer":
			motif := c.Payer.Motif
			if motif == "" {
				motif = "événement « " + r.Event + " »"
			}
			if err := env.Pay(c.Payer.Montant, motif); err != nil {
				r.frames = nil
				r.pending = &Command{Message: fmt.Sprintf("Il vous faut %d pièces, vous en avez %d.", c.Payer.Montant, env.Money())}
				return r.output(env), nil
			}
		case "recevoir":
			motif := c.Recevoir.Motif
			if motif == "" {
				motif = "événement « " + r.Event + " »"
			}
			env.Receive(c.Recevoir.Montant, motif)
		case "lua":
			// Une commande de module absent ou en erreur est sautée (journalisée
			// par l'environnement) : l'événement continue.
			text, _ := env.LuaCommand(c.Lua, c.Args)
			if text != "" {
				r.pending = &Command{Message: text}
				return r.output(env), nil
			}
		}
	}
	r.frames = nil
	return nil, errors.New("événement trop long (boucle ?)")
}

func (r *Run) test(c *Condition, env Env) bool {
	switch {
	case c.Interrupteur != "":
		want := true
		if c.Vaut != nil {
			want = *c.Vaut
		}
		return env.Memory(c.Portee).Switch(c.Interrupteur) == want
	case c.Variable != "":
		v := env.Memory(c.Portee).Var(c.Variable)
		if c.Egal != nil && v != *c.Egal {
			return false
		}
		if c.Min != nil && v < *c.Min {
			return false
		}
		if c.Max != nil && v > *c.Max {
			return false
		}
		return true
	case c.Periode != "":
		return env.Period() == c.Periode
	case c.Saison != "":
		s, _ := env.Sky()
		return s == c.Saison
	case c.Meteo != "":
		_, m := env.Sky()
		return m == c.Meteo
	case c.Lua != "":
		ok, err := env.LuaCondition(c.Lua, c.Args)
		return err == nil && ok
	case c.Objet != "":
		m := 1
		if c.Min != nil {
			m = *c.Min
		}
		return env.Count(c.Objet) >= m
	case c.Tag != "":
		return env.HasTag(c.Tag)
	case c.Argent != nil:
		return env.Money() >= *c.Argent
	case c.Permis != "":
		return env.HasPermit(c.Permis)
	case c.Besoin != "":
		v, ok := env.NPCNeed(c.Besoin)
		if !ok || (c.Min != nil && v < float64(*c.Min)) || (c.Max != nil && v > float64(*c.Max)) {
			return false
		}
		return true
	}
	return false
}
