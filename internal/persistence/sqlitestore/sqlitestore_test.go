package sqlitestore

import (
	"context"
	"encoding/json"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/clock"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/ecs"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/persistence"
)

func sampleState(n int) *persistence.State {
	st := &persistence.State{
		Clock:           clock.State{Tick: 123456789, GameTimeMs: 987654321012},
		SavedAt:         time.Date(2026, 12, 10, 15, 0, 0, 123, time.UTC),
		World:           ecs.Snapshot{NextID: ecs.EntityID(n + 10)},
		NextTransaction: 1,
	}
	for i := 1; i <= n; i++ {
		st.World.Entities = append(st.World.Entities, ecs.EntitySnapshot{
			ID: ecs.EntityID(i),
			Components: map[string]json.RawMessage{
				"pos": json.RawMessage(`{"x":1.5,"y":-2}`),
				"nom": json.RawMessage(`{"valeur":"entité ` + string(rune('A'+i)) + `"}`),
			},
		})
	}
	return st
}

func TestEmptyThenRoundTrip(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "sous", "dossier", "monde.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if mode, _ := s.JournalMode(ctx); mode != "wal" {
		t.Fatalf("journal_mode = %q, attendu wal", mode)
	}
	if v, _ := s.SchemaVersion(ctx); v != len(migrations) {
		t.Fatalf("version de schéma %d", v)
	}
	got, err := s.Load(ctx)
	if err != nil || got != nil {
		t.Fatalf("base neuve : %v, %v", got, err)
	}

	want := sampleState(3)
	if err := s.Save(ctx, want); err != nil {
		t.Fatal(err)
	}
	// Une sauvegarde plus petite doit effacer les entités disparues.
	want = sampleState(2)
	if err := s.Save(ctx, want); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	// Réouverture : comme après un redémarrage.
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	got, err = s.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !got.SavedAt.Equal(want.SavedAt) {
		t.Fatalf("date : %v / %v", got.SavedAt, want.SavedAt)
	}
	got.SavedAt = want.SavedAt
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("état relu différent :\n%+v\n%+v", got, want)
	}
}

func TestReadOnly(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "monde.db")
	if _, err := OpenReadOnly(path); err == nil {
		t.Fatal("base absente acceptée")
	}
	w, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	if err := w.Save(ctx, sampleState(1)); err != nil {
		t.Fatal(err)
	}
	// Lecture pendant que l'écrivain garde la base ouverte.
	r, err := OpenReadOnly(path)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	got, err := r.Load(ctx)
	if err != nil || got == nil || len(got.World.Entities) != 1 {
		t.Fatalf("lecture seule : %+v, %v", got, err)
	}
	if err := r.Save(ctx, sampleState(1)); err == nil {
		t.Fatal("écriture acceptée en lecture seule")
	}
}

func TestRefusesNewerSchema(t *testing.T) {
	path := filepath.Join(t.TempDir(), "monde.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec("PRAGMA user_version = 99"); err != nil {
		t.Fatal(err)
	}
	s.Close()
	if _, err := Open(path); err == nil {
		t.Fatal("schéma plus récent accepté")
	}
}
