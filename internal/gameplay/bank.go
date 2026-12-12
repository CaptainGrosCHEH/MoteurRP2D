package gameplay

import (
	"fmt"

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/bus"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/core"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/economy"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/ecs"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/items"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/protocol"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/sim"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/tilemap"
)

// Banque : un compte par personnage et un coffre par guilde, ouverts à
// n'importe quel guichet (objet Tiled « banque »), avec objets et argent.

// Actions.
const (
	ActionBank       = "banque"
	ActionGuildVault = "coffre_guilde"
)

// EventBankMoney : argent déposé ou retiré {entite, compte, montant}
// (montant négatif : retrait).
const EventBankMoney = "banque_argent"

// BankRules : tailles et droits (configuration).
type BankRules struct {
	Size      int    // cases du compte personnel
	GuildSize int    // cases d'un coffre de guilde
	GuildTake string // rang minimal pour retirer du coffre de guilde : officier ou membre
}

// SetBank règle la banque.
func (e *Engine) SetBank(r BankRules) { e.bank = r }

// bankActions : au guichet, son compte et le coffre de sa guilde.
func (e *Engine) bankActions(w *ecs.World, id ecs.EntityID, m *tilemap.Map, o *tilemap.Object) []protocol.Action {
	target := fmt.Sprintf("objet:%s:%d", m.Name, o.ID)
	list := []protocol.Action{{ID: ActionBank, Libelle: "Mon compte à « " + o.Name + " »", Cible: target}}
	if mb := ecs.Get[core.Membre](w, id); mb != nil {
		list = append(list, protocol.Action{ID: ActionGuildVault, Libelle: "Coffre de la guilde " + core.NameOf(w, mb.Guilde), Cible: target})
	}
	return list
}

// vault retrouve (ou crée) le compte d'un personnage ou le coffre d'une
// guilde.
func (e *Engine) vault(w *ecs.World, owner, guild ecs.EntityID) ecs.EntityID {
	var found ecs.EntityID
	ecs.Each(w, func(id ecs.EntityID, c *core.Conteneur) {
		if found == 0 && c.Banque && c.Titulaire == owner && c.Guilde == guild {
			found = id
		}
	})
	if found != 0 {
		return found
	}
	size, name := max(e.bank.Size, 1), "Compte de "+core.NameOf(w, owner)
	if guild != 0 {
		size, name = max(e.bank.GuildSize, 1), "Coffre de la guilde "+core.NameOf(w, guild)
	}
	id := w.NewEntity()
	ecs.Add(w, id, core.Conteneur{Banque: true, Titulaire: owner, Guilde: guild, Nom: name})
	ecs.Add(w, id, items.NewInventory(size))
	ecs.Add(w, id, core.Bourse{})
	return id
}

// openVault ouvre le compte ou le coffre de guilde au guichet.
func (e *Engine) openVault(ctx *sim.Context, id ecs.EntityID, guild bool) {
	p := e.players[id]
	w := ctx.World
	if p == nil {
		return
	}
	var vid ecs.EntityID
	if guild {
		mb := ecs.Get[core.Membre](w, id)
		if mb == nil {
			return
		}
		vid = e.vault(w, 0, mb.Guilde)
	} else {
		vid = e.vault(w, id, 0)
	}
	p.container, p.lastContainer = vid, ""
	e.publish(ctx, EventChestOpen, bus.Data{"entite": uint64(id), "carte": "", "coffre": core.NameOf(w, vid)})
}

// nearBank : le personnage est près d'un guichet.
func (e *Engine) nearBank(w *ecs.World, id ecs.EntityID) bool {
	pos := ecs.Get[core.Position](w, id)
	if pos == nil {
		return false
	}
	m, ok := e.atlas.Get(pos.Carte)
	if !ok {
		return false
	}
	for _, o := range m.ObjectsOf(tilemap.ClassBank) {
		if near(o, pos.Cell()) {
			return true
		}
	}
	return false
}

// canTake : le personnage peut retirer de ce compte ou coffre.
func (e *Engine) canTake(w *ecs.World, id ecs.EntityID, c *core.Conteneur) bool {
	if !c.Banque {
		return true
	}
	if c.Guilde == 0 {
		return c.Titulaire == id
	}
	mb := ecs.Get[core.Membre](w, id)
	if mb == nil || mb.Guilde != c.Guilde {
		return false
	}
	return e.bank.GuildTake == "membre" || mb.Rang == core.RankLeader || mb.Rang == core.RankOfficer
}

// vaultAllowed : le compte ou coffre ouvert est toujours à lui (guilde
// quittée…).
func (e *Engine) vaultAllowed(w *ecs.World, id ecs.EntityID, c *core.Conteneur) bool {
	if c.Guilde != 0 {
		mb := ecs.Get[core.Membre](w, id)
		return mb != nil && mb.Guilde == c.Guilde
	}
	return c.Titulaire == id
}

// bankMoney : déposer (montant > 0) ou retirer (< 0) de l'argent du compte
// ou du coffre ouvert.
func (e *Engine) bankMoney(ctx *sim.Context, id ecs.EntityID, amount int) error {
	p := e.players[id]
	w := ctx.World
	if p == nil || p.container == 0 || e.ledger == nil {
		return fmt.Errorf("aucun compte ouvert")
	}
	c := ecs.Get[core.Conteneur](w, p.container)
	if c == nil || !c.Banque {
		return fmt.Errorf("on ne range de l'argent qu'à la banque")
	}
	if amount == 0 {
		return fmt.Errorf("montant nul")
	}
	if amount > 0 {
		if economy.Balance(w, id) < amount {
			return fmt.Errorf("vous n'avez pas %d pièces", amount)
		}
		if err := e.ledger.Transfer(ctx, id, p.container, amount, "dépôt : "+c.Nom); err != nil {
			return err
		}
	} else {
		if !e.canTake(w, id, c) {
			return fmt.Errorf("seuls le chef et les officiers retirent du coffre de guilde")
		}
		if economy.Balance(w, p.container) < -amount {
			return fmt.Errorf("il n'y a que %d pièces", economy.Balance(w, p.container))
		}
		if err := e.ledger.Transfer(ctx, p.container, id, -amount, "retrait : "+c.Nom); err != nil {
			return err
		}
	}
	ctx.RequestSave()
	e.publish(ctx, EventBankMoney, bus.Data{"entite": uint64(id), "compte": c.Nom, "montant": amount})
	return nil
}
