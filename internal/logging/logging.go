// Package logging prépare le journal du serveur (log/slog).
package logging

import (
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/config"
)

// New crée le journal décrit par la configuration. La fonction close
// renvoyée ferme le fichier éventuel.
func New(cfg config.Journal) (log *slog.Logger, close func() error, err error) {
	var level slog.Level
	if err := level.UnmarshalText([]byte(cfg.Niveau)); err != nil {
		return nil, nil, fmt.Errorf("niveau de journal %q : %w", cfg.Niveau, err)
	}
	var w io.Writer = os.Stdout
	close = func() error { return nil }
	if cfg.Fichier != "" {
		if err := os.MkdirAll(filepath.Dir(cfg.Fichier), 0o755); err != nil {
			return nil, nil, err
		}
		f, err := os.OpenFile(cfg.Fichier, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
		if err != nil {
			return nil, nil, fmt.Errorf("ouverture du fichier journal : %w", err)
		}
		w = io.MultiWriter(os.Stdout, f)
		close = f.Close
	}
	opts := &slog.HandlerOptions{Level: level}
	var h slog.Handler
	if cfg.Format == "json" {
		h = slog.NewJSONHandler(w, opts)
	} else {
		h = slog.NewTextHandler(w, opts)
	}
	return slog.New(h), close, nil
}
