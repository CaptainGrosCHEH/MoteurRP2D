package events

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/tilemap"
)

// Écriture d'un événement depuis le jeu (mode créateur).

// validName : nom d'événement (= nom du fichier, sans .json).
var validName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,47}$`)

// ValidName dit si un nom d'événement est acceptable pour un nouveau fichier.
func ValidName(name string) bool { return validName.MatchString(name) }

// Decode lit un événement (JSON strict : champ inconnu refusé).
func Decode(name string, raw []byte) (*Event, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var ev Event
	if err := dec.Decode(&ev); err != nil {
		return nil, fmt.Errorf("JSON invalide : %w", err)
	}
	if len(ev.Commandes) == 0 {
		return nil, errors.New("un événement a au moins une commande")
	}
	ev.Name = name
	return &ev, nil
}

// Check vérifie un événement : erreurs bloquantes et avertissements.
func Check(ev *Event, atlas *tilemap.Atlas, reg LuaRegistry) (errs []error, warnings []string) {
	for _, e := range validate(ev.Commandes, atlas, reg, "") {
		if w, ok := e.(warning); ok {
			warnings = append(warnings, w.Error())
			continue
		}
		errs = append(errs, e)
	}
	return errs, warnings
}

// With renvoie une copie de la bibliothèque où ev remplace (ou ajoute)
// l'événement de même nom.
func (l *Library) With(ev *Event) *Library {
	n := &Library{events: maps.Clone(l.events), Warnings: l.Warnings}
	n.events[ev.Name] = ev
	return n
}

// Save écrit l'événement : dans son fichier s'il existe déjà (ev.Path),
// sinon dans dir/<nom>.json. raw est le JSON reçu, remis en forme (l'ordre
// des clés est gardé). L'ancienne version est archivée dans historyDir.
func Save(ev *Event, raw []byte, dir, historyDir string) error {
	if ev.Path == "" {
		ev.Path = filepath.Join(dir, ev.Name+".json")
	}
	var out bytes.Buffer
	if err := json.Indent(&out, raw, "", "  "); err != nil {
		return err
	}
	out.WriteByte('\n')
	if old, err := os.ReadFile(ev.Path); err == nil && historyDir != "" {
		if err := os.MkdirAll(historyDir, 0o755); err != nil {
			return err
		}
		name := fmt.Sprintf("%s.%s", filepath.Base(ev.Path), time.Now().Format("20060102-150405.000"))
		if err := os.WriteFile(filepath.Join(historyDir, name), old, 0o644); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(filepath.Dir(ev.Path), 0o755); err != nil {
		return err
	}
	tmp := ev.Path + ".essai"
	if err := os.WriteFile(tmp, out.Bytes(), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, ev.Path)
}
