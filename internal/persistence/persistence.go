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
}

// Store sauvegarde et recharge le monde.
type Store interface {
	// Load renvoie le dernier état sauvegardé, ou nil si la base est vide.
	Load(ctx context.Context) (*State, error)
	// Save remplace l'état sauvegardé, de façon atomique.
	Save(ctx context.Context, st *State) error
	Close() error
}
