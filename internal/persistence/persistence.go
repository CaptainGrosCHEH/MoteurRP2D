// Package persistence définit ce qui est sauvegardé et l'interface que doit
// offrir une base de données. L'implémentation SQLite est dans le
// sous-package sqlitestore ; une implémentation MariaDB pourra s'ajouter
// sans toucher au reste du serveur.
package persistence

import (
	"context"
	"time"

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/clock"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/ecs"
)

// State est l'état complet du monde à un instant donné.
type State struct {
	Clock   clock.State
	World   ecs.Snapshot
	SavedAt time.Time // heure réelle de la sauvegarde (information seulement)

	// Journal : transactions monétaires faites depuis la dernière sauvegarde
	// réussie, écrites dans la même transaction que le monde (jamais l'un
	// sans l'autre). NextTransaction : prochain numéro à attribuer.
	Journal         []Transaction
	NextTransaction uint64
}

// Transaction : une ligne du journal de la monnaie.
type Transaction struct {
	ID       uint64    `json:"id"`
	Tick     uint64    `json:"tick"`
	TempsJeu int64     `json:"temps_jeu_ms"`
	Le       time.Time `json:"le"`       // heure réelle
	De       string    `json:"de"`       // « entite:12 », « creation »
	Vers     string    `json:"vers"`     // « entite:7 », « puits »
	DeNom    string    `json:"de_nom"`   // nom au moment de la transaction
	VersNom  string    `json:"vers_nom"` //
	Montant  int       `json:"montant"`
	Motif    string    `json:"motif"`
}

// Store sauvegarde et recharge le monde.
type Store interface {
	// Load renvoie le dernier état sauvegardé, ou nil si la base est vide.
	Load(ctx context.Context) (*State, error)
	// Save remplace l'état sauvegardé, de façon atomique.
	Save(ctx context.Context, st *State) error
	Close() error
}

// SaveStats : ce que la dernière sauvegarde a réellement écrit en base
// (sauvegarde incrémentale : seuls les composants modifiés sont réécrits).
type SaveStats struct {
	Written int  // entités et composants ajoutés ou réécrits
	Deleted int  // entités et composants supprimés
	Full    bool // sauvegarde complète (première de la session)
}

// SaveReporter : base qui sait dire ce que sa dernière sauvegarde a écrit.
type SaveReporter interface {
	LastSaveStats() SaveStats
}

// TransactionLog permet de relire le journal (administration, -transactions).
type TransactionLog interface {
	RecentTransactions(ctx context.Context, limit int) ([]Transaction, error)
}
