// Package config lit le fichier de configuration du serveur (JSON).
package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"time"

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/clock"
)

// Config est la configuration complète du serveur.
type Config struct {
	Monde       Monde       `json:"monde"`
	Cartes      Cartes      `json:"cartes"`
	Persistance Persistance `json:"persistance"`
	Journal     Journal     `json:"journal"`
	// MondeDeTest : peuple un monde neuf avec quelques entités de
	// démonstration et active leurs systèmes.
	MondeDeTest bool `json:"monde_de_test"`
}

// Monde règle l'horloge.
type Monde struct {
	TicksParSeconde        int     `json:"ticks_par_seconde"`
	EchelleTemps           float64 `json:"echelle_temps"`
	HeureAube              float64 `json:"heure_aube"`
	HeureCrepuscule        float64 `json:"heure_crepuscule"`
	DureeTransitionMinutes int     `json:"duree_transition_minutes"`
	// HeureDepart : heure de jeu au démarrage d'un monde neuf (jour 1).
	HeureDepart float64 `json:"heure_depart"`
}

// Cartes indique où trouver les cartes Tiled.
type Cartes struct {
	// Dossier contenant les cartes .tmj (sous-dossiers compris).
	Dossier string `json:"dossier"`
}

// Persistance règle la sauvegarde.
type Persistance struct {
	Chemin                string `json:"chemin"`
	IntervalleSauvegardeS int    `json:"intervalle_sauvegarde_s"`
}

// Journal règle les journaux.
type Journal struct {
	// Niveau : debug, info, warn ou error.
	Niveau string `json:"niveau"`
	// Format : texte ou json.
	Format string `json:"format"`
	// Fichier : chemin d'un fichier où écrire en plus de la sortie standard
	// (vide = sortie standard seulement).
	Fichier string `json:"fichier"`
}

// Default renvoie la configuration par défaut.
func Default() Config {
	return Config{
		Monde: Monde{
			TicksParSeconde:        10,
			EchelleTemps:           12, // une journée de jeu = 2 heures réelles
			HeureAube:              6,
			HeureCrepuscule:        20,
			DureeTransitionMinutes: 60,
			HeureDepart:            8,
		},
		Cartes: Cartes{Dossier: "monde/cartes"},
		Persistance: Persistance{
			Chemin:                "data/monde.db",
			IntervalleSauvegardeS: 30,
		},
		Journal:     Journal{Niveau: "info", Format: "texte"},
		MondeDeTest: true,
	}
}

// Load lit un fichier de configuration. Les valeurs absentes gardent leur
// valeur par défaut ; une clé inconnue (faute de frappe) est une erreur.
func Load(path string) (Config, error) {
	cfg := Default()
	b, err := os.ReadFile(path)
	if err != nil {
		return cfg, err
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&cfg); err != nil {
		return cfg, fmt.Errorf("%s : %w", path, err)
	}
	if err := cfg.Validate(); err != nil {
		return cfg, fmt.Errorf("%s : %w", path, err)
	}
	return cfg, nil
}

// IsNotExist indique si l'erreur vient d'un fichier absent.
func IsNotExist(err error) bool { return errors.Is(err, fs.ErrNotExist) }

// Clock convertit les réglages du monde pour l'horloge.
func (c Config) Clock() clock.Config {
	return clock.Config{
		TicksPerSecond:    c.Monde.TicksParSeconde,
		TimeScale:         c.Monde.EchelleTemps,
		DawnHour:          c.Monde.HeureAube,
		DuskHour:          c.Monde.HeureCrepuscule,
		TransitionMinutes: c.Monde.DureeTransitionMinutes,
	}
}

// SaveEvery renvoie l'intervalle de sauvegarde.
func (c Config) SaveEvery() time.Duration {
	return time.Duration(c.Persistance.IntervalleSauvegardeS) * time.Second
}

// Validate vérifie la configuration.
func (c Config) Validate() error {
	if err := c.Clock().Validate(); err != nil {
		return fmt.Errorf("monde : %w", err)
	}
	if c.Monde.HeureDepart < 0 || c.Monde.HeureDepart >= 24 {
		return errors.New("monde.heure_depart doit être entre 0 et 24")
	}
	if strings.TrimSpace(c.Cartes.Dossier) == "" {
		return errors.New("cartes.dossier est vide")
	}
	if strings.TrimSpace(c.Persistance.Chemin) == "" {
		return errors.New("persistance.chemin est vide")
	}
	if c.Persistance.IntervalleSauvegardeS < 0 {
		return errors.New("persistance.intervalle_sauvegarde_s est négatif")
	}
	switch c.Journal.Niveau {
	case "debug", "info", "warn", "error":
	default:
		return fmt.Errorf("journal.niveau inconnu %q (debug, info, warn ou error)", c.Journal.Niveau)
	}
	switch c.Journal.Format {
	case "texte", "json":
	default:
		return fmt.Errorf("journal.format inconnu %q (texte ou json)", c.Journal.Format)
	}
	return nil
}
