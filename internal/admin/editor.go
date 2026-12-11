package admin

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/bus"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/config"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/events"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/gameplay"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/modules"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/sim"
)

// Éditeur de données : lecture et écriture des fichiers JSON des modules
// et des événements. Toute écriture est d'abord essayée sur une copie (les
// modules actifs et les événements sont rechargés à blanc) ; si c'est
// valide, l'ancien fichier part dans l'historique, le nouveau est écrit et
// le serveur recharge à chaud.

// dataFiles : fichiers de données d'un module que l'éditeur connaît.
var dataFiles = []string{"module", "objets", "recettes", "effets", "sorts", "monstres", "ferme", "pnj"}

var (
	idRe        = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	eventNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)
)

// historyDir : où vont les anciennes versions (à côté de la base, hors des
// dossiers chargés par le serveur).
func (s *Server) historyDir(cfg config.Config) string {
	return filepath.Join(filepath.Dir(cfg.Persistance.Chemin), "historique-editeur")
}

func (s *Server) dataIndex(_ http.ResponseWriter, _ *http.Request, _ *session) (any, error) {
	cfg, err := s.currentConfig()
	if err != nil {
		return nil, err
	}
	all, _ := modules.Discover(cfg.Modules.Dossier)
	type mod struct {
		ID       string   `json:"id"`
		Nom      string   `json:"nom"`
		Actif    bool     `json:"actif"`
		Fichiers []string `json:"fichiers"`
	}
	mods := []mod{}
	for id, m := range all {
		v := mod{ID: id, Nom: m.Nom, Actif: slices.Contains(cfg.Modules.Actifs, id), Fichiers: []string{}}
		for _, f := range dataFiles {
			if _, err := os.Stat(filepath.Join(m.Dir, f+".json")); err == nil {
				v.Fichiers = append(v.Fichiers, f)
			}
		}
		mods = append(mods, v)
	}
	slices.SortFunc(mods, func(a, b mod) int { return strings.Compare(a.ID, b.ID) })
	evs := []string{}
	filepath.WalkDir(cfg.Cartes.Evenements, func(path string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && filepath.Ext(path) == ".json" {
			evs = append(evs, strings.TrimSuffix(filepath.Base(path), ".json"))
		}
		return nil
	})
	slices.Sort(evs)
	return map[string]any{"modules": mods, "evenements": evs, "types": dataFiles[1:]}, nil
}

// modulePath : fichier <fichier>.json du module (le module doit exister).
func (s *Server) modulePath(cfg config.Config, id, file string) (string, error) {
	if !slices.Contains(dataFiles, file) {
		return "", bad("fichier %q inconnu", file)
	}
	all, _ := modules.Discover(cfg.Modules.Dossier)
	m := all[id]
	if m == nil {
		return "", bad("module %q inconnu", id)
	}
	return filepath.Join(m.Dir, file+".json"), nil
}

// eventPath : fichier d'un événement (existant, ou nouveau à la racine).
func eventPath(cfg config.Config, name string) (string, error) {
	if !eventNameRe.MatchString(name) {
		return "", bad("nom d'événement invalide (minuscules, chiffres, - et _)")
	}
	found := ""
	filepath.WalkDir(cfg.Cartes.Evenements, func(path string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && filepath.Base(path) == name+".json" {
			found = path
		}
		return nil
	})
	if found == "" {
		found = filepath.Join(cfg.Cartes.Evenements, name+".json")
	}
	return found, nil
}

// readJSON lit un fichier JSON tel quel (l'ordre des clés est gardé pour
// la page). nil : fichier absent.
func readJSON(path string) (json.RawMessage, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !json.Valid(b) {
		var v any
		return nil, fmt.Errorf("%s : JSON invalide : %v", path, json.Unmarshal(b, &v))
	}
	return json.RawMessage(b), nil
}

func (s *Server) dataGet(_ http.ResponseWriter, r *http.Request, _ *session) (any, error) {
	cfg, err := s.currentConfig()
	if err != nil {
		return nil, err
	}
	var path string
	if r.PathValue("module") == "evenements" {
		path, err = eventPath(cfg, r.PathValue("fichier"))
	} else {
		path, err = s.modulePath(cfg, r.PathValue("module"), r.PathValue("fichier"))
	}
	if err != nil {
		return nil, err
	}
	v, err := readJSON(path)
	if err != nil {
		return nil, err
	}
	return map[string]any{"contenu": v, "existe": v != nil}, nil
}

// dataPut valide puis écrit un fichier.
func (s *Server) dataPut(_ http.ResponseWriter, r *http.Request, who *session) (any, error) {
	var req struct {
		Contenu json.RawMessage `json:"contenu"`
	}
	if err := decode(r, &req); err != nil {
		return nil, err
	}
	var check any
	if err := json.Unmarshal(req.Contenu, &check); err != nil || check == nil {
		return nil, bad("contenu JSON invalide")
	}
	// Mise en forme qui garde l'ordre des clés envoyé par la page.
	var buf bytes.Buffer
	if err := json.Indent(&buf, req.Contenu, "", "  "); err != nil {
		return nil, bad("contenu JSON invalide")
	}
	pretty := append(buf.Bytes(), '\n')
	cfg, err := s.currentConfig()
	if err != nil {
		return nil, err
	}
	module, file := r.PathValue("module"), r.PathValue("fichier")
	var path string
	if module == "evenements" {
		path, err = eventPath(cfg, file)
	} else {
		path, err = s.modulePath(cfg, module, file)
	}
	if err != nil {
		return nil, err
	}
	warnings, err := s.tryWrite(cfg, map[string][]byte{path: pretty}, module)
	if err != nil {
		return nil, bad("refusé, rien n'a été écrit : %v", err)
	}
	if err := s.commit(cfg, path, pretty); err != nil {
		return nil, err
	}
	s.opt.Log.Info("éditeur : fichier enregistré", "par", who.account, "fichier", path)
	s.opt.Reload()
	return map[string]any{"message": "Enregistré et rechargé.", "avertissements": warnings}, nil
}

// dataDelete supprime un événement (vers l'historique).
func (s *Server) eventDelete(_ http.ResponseWriter, r *http.Request, who *session) (any, error) {
	cfg, err := s.currentConfig()
	if err != nil {
		return nil, err
	}
	path, err := eventPath(cfg, r.PathValue("nom"))
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(path); err != nil {
		return nil, bad("événement inconnu")
	}
	if _, err := s.tryWrite(cfg, map[string][]byte{path: nil}, "evenements"); err != nil {
		return nil, bad("refusé : %v", err)
	}
	if err := s.archive(cfg, path); err != nil {
		return nil, err
	}
	if err := os.Remove(path); err != nil {
		return nil, err
	}
	s.opt.Log.Info("éditeur : événement supprimé", "par", who.account, "fichier", path)
	s.opt.Reload()
	return map[string]any{"message": "Événement supprimé (copie gardée dans l'historique)."}, nil
}

// moduleCreate crée un module vide (inactif).
func (s *Server) moduleCreate(_ http.ResponseWriter, r *http.Request, who *session) (any, error) {
	var req struct {
		ID          string `json:"id"`
		Nom         string `json:"nom"`
		Description string `json:"description"`
	}
	if err := decode(r, &req); err != nil {
		return nil, err
	}
	if !idRe.MatchString(req.ID) || strings.TrimSpace(req.Nom) == "" {
		return nil, bad("identifiant (minuscules, chiffres, _) et nom obligatoires")
	}
	cfg, err := s.currentConfig()
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(cfg.Modules.Dossier, req.ID)
	if _, err := os.Stat(dir); err == nil {
		return nil, bad("le module %q existe déjà", req.ID)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	man := map[string]any{"id": req.ID, "nom": strings.TrimSpace(req.Nom), "version": "1.0.0",
		"description": strings.TrimSpace(req.Description), "requires": []string{}, "optional": []string{}, "reglages": map[string]any{}}
	b, _ := json.MarshalIndent(man, "", "  ")
	if err := os.WriteFile(filepath.Join(dir, "module.json"), append(b, '\n'), 0o644); err != nil {
		return nil, err
	}
	s.opt.Log.Info("éditeur : module créé", "par", who.account, "module", req.ID)
	return map[string]any{"message": fmt.Sprintf("Module « %s » créé (inactif : activez-le dans l'onglet Modules).", req.ID)}, nil
}

// tryWrite recharge à blanc les modules actifs (et le module modifié) et
// les événements, avec les fichiers changés (contenu nil : supprimé).
func (s *Server) tryWrite(cfg config.Config, files map[string][]byte, module string) ([]string, error) {
	tmp, err := os.MkdirTemp("", "moteurrp2d-essai-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	modsDir, evDir := filepath.Join(tmp, "modules"), filepath.Join(tmp, "evenements")
	for src, dst := range map[string]string{cfg.Modules.Dossier: modsDir, cfg.Cartes.Evenements: evDir} {
		if err := copyTree(src, dst, files); err != nil {
			return nil, err
		}
	}
	for path, b := range files {
		if b == nil {
			continue
		}
		rel, err := relTo(path, cfg.Modules.Dossier, modsDir, cfg.Cartes.Evenements, evDir)
		if err != nil {
			return nil, err
		}
		os.MkdirAll(filepath.Dir(rel), 0o755)
		if err := os.WriteFile(rel, b, 0o644); err != nil {
			return nil, err
		}
	}
	active := slices.Clone(cfg.Modules.Actifs)
	if module != "evenements" && !slices.Contains(active, module) {
		active = append(active, module) // un module inactif est aussi vérifié
	}
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	mgr := modules.NewManager(modsDir, bus.New(quiet), quiet)
	defer mgr.Close()
	if err := mgr.Load(active, cfg.Modules.Reglages); err != nil {
		return nil, err
	}
	warnings := slices.Clone(mgr.Warnings())
	if s.opt.Atlas != nil {
		lib, err := events.LoadDir(evDir, s.opt.Atlas, mgr)
		if err != nil {
			return nil, err
		}
		warnings = append(warnings, lib.Warnings...)
		warnings = append(warnings, gameplay.ValidateNPCs(s.opt.Atlas, mgr.NPCs(), func(n string) bool { _, ok := lib.Get(n); return ok })...)
	}
	return warnings, nil
}

// relTo : chemin d'un fichier réel dans la copie d'essai.
func relTo(path string, pairs ...string) (string, error) {
	for i := 0; i < len(pairs); i += 2 {
		if rel, err := filepath.Rel(pairs[i], path); err == nil && !strings.HasPrefix(rel, "..") {
			return filepath.Join(pairs[i+1], rel), nil
		}
	}
	return "", fmt.Errorf("fichier %s hors des dossiers de données", path)
}

// copyTree copie src dans dst (sauf les fichiers supprimés de skip).
func copyTree(src, dst string, skip map[string][]byte) error {
	return filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			return err
		}
		rel, _ := filepath.Rel(src, path)
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if b, ok := skip[path]; ok && b == nil {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, b, 0o644)
	})
}

// archive copie le fichier actuel dans l'historique.
func (s *Server) archive(cfg config.Config, path string) error {
	old, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	dir := s.historyDir(cfg)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	name := strings.NewReplacer("/", "_", "\\", "_").Replace(filepath.ToSlash(path))
	return os.WriteFile(filepath.Join(dir, time.Now().Format("20060102-150405")+"_"+name), old, 0o644)
}

// commit archive l'ancien fichier puis écrit le nouveau (renommage
// atomique).
func (s *Server) commit(cfg config.Config, path string, b []byte) error {
	if err := s.archive(cfg, path); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// catalog : objets, effets, sorts et monstres connus (pour les listes de
// choix de l'éditeur).
func (s *Server) catalog(_ http.ResponseWriter, r *http.Request, _ *session) (any, error) {
	return s.inLoop(r.Context(), func(ctx *sim.Context) (any, error) {
		type entry struct {
			ID    string   `json:"id"`
			Nom   string   `json:"nom"`
			Icone string   `json:"icone,omitempty"`
			Tags  []string `json:"tags,omitempty"`
		}
		objets, effets, sorts, monstres := []entry{}, []entry{}, []entry{}, []entry{}
		tags := map[string]bool{}
		for _, d := range s.opt.Modules.Catalog().All() {
			objets = append(objets, entry{d.ID, d.Nom, d.Icone, d.Tags})
			for _, t := range d.Tags {
				tags[t] = true
			}
		}
		for _, x := range s.opt.Modules.Effects() {
			effets = append(effets, entry{ID: x.ID, Nom: x.Nom, Icone: x.Icone})
		}
		for _, x := range s.opt.Modules.Spells() {
			sorts = append(sorts, entry{ID: x.ID, Nom: x.Nom, Icone: x.Icone})
		}
		for _, x := range s.opt.Modules.Monsters() {
			monstres = append(monstres, entry{ID: x.ID, Nom: x.Nom, Icone: x.Icone})
		}
		tl := make([]string, 0, len(tags))
		for t := range tags {
			tl = append(tl, t)
		}
		slices.Sort(tl)
		return map[string]any{"objets": objets, "effets": effets, "sorts": sorts, "monstres": monstres, "tags": tl}, nil
	})
}
