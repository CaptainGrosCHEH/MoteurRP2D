package admin

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/ecs"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/items"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/modules"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/sim"
)

// npcList : PNJ nommés vivants et définitions chargées.
func (s *Server) npcList(_ http.ResponseWriter, r *http.Request, _ *session) (any, error) {
	return s.inLoop(r.Context(), func(ctx *sim.Context) (any, error) {
		defs := s.opt.Modules.NPCs()
		if defs == nil {
			defs = []*items.NPCDef{}
		}
		hour, minute := ctx.Clock.TimeOfDay()
		return map[string]any{"vivants": s.opt.Game.NPCs(ctx), "definitions": defs, "heure": hour, "minute": minute}, nil
	})
}

// npcAction : reinitialiser (ramener au lieu d'apparition) ou dire.
func (s *Server) npcAction(_ http.ResponseWriter, r *http.Request, who *session) (any, error) {
	n, err := strconv.ParseUint(r.PathValue("id"), 10, 64)
	if err != nil {
		return nil, bad("PNJ invalide")
	}
	var req struct {
		Texte string `json:"texte"`
	}
	if err := decode(r, &req); err != nil {
		return nil, err
	}
	action := r.PathValue("action")
	return s.inLoop(r.Context(), func(ctx *sim.Context) (any, error) {
		switch action {
		case "reinitialiser":
			return nil, s.opt.Game.ResetNPC(ctx, ecs.EntityID(n))
		case "dire":
			if strings.TrimSpace(req.Texte) == "" {
				return nil, bad("texte vide")
			}
			s.opt.Log.Info("administration : réplique de PNJ", "par", who.account, "pnj", n)
			return nil, s.opt.Game.NPCSay(ctx, ecs.EntityID(n), req.Texte)
		}
		return nil, bad("action inconnue")
	})
}

// luaRun : console Lua, exécutée dans la boucle sur le monde réel.
func (s *Server) luaRun(_ http.ResponseWriter, r *http.Request, who *session) (any, error) {
	var req struct {
		Module string `json:"module"`
		Code   string `json:"code"`
		Entite uint64 `json:"entite"`
	}
	if err := decode(r, &req); err != nil {
		return nil, err
	}
	if strings.TrimSpace(req.Code) == "" {
		return nil, bad("extrait vide")
	}
	if len(req.Code) > 20000 {
		return nil, bad("extrait trop long")
	}
	if req.Module == "" {
		req.Module = modules.ConsoleModule
	}
	s.opt.Log.Info("administration : console Lua", "par", who.account, "module", req.Module, "taille", len(req.Code))
	return s.inLoop(r.Context(), func(ctx *sim.Context) (any, error) {
		return s.opt.Modules.RunConsole(ctx, req.Module, req.Code, ecs.EntityID(req.Entite)), nil
	})
}
