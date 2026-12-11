package sqlitestore

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/accounts"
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

func TestAccountRolesAndBans(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "monde.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	svc := accounts.New(s, true).WithIterations(1000)
	if _, _, err := svc.Login(ctx, "Aldric", "secret123"); err != nil {
		t.Fatal(err)
	}
	if a, _ := svc.Account(ctx, "aldric"); a == nil || a.Role != accounts.RolePlayer {
		t.Fatalf("rôle par défaut : %+v", a)
	}
	if err := s.SetRole(ctx, "aldric", accounts.RoleAdmin); err != nil {
		t.Fatal(err)
	}
	if err := s.SetRole(ctx, "inconnu", accounts.RoleAdmin); !errors.Is(err, accounts.ErrUnknown) {
		t.Fatalf("compte inconnu : %v", err)
	}
	until := time.Now().Add(time.Hour)
	s.SetBan(ctx, "aldric", until, "triche")
	_, _, err = svc.Login(ctx, "Aldric", "secret123")
	var ban *accounts.BanError
	if !errors.As(err, &ban) || !accounts.IsUserError(err) || ban.Reason != "triche" {
		t.Fatalf("connexion d'un banni : %v", err)
	}
	if _, _, err := svc.Login(ctx, "Aldric", "mauvais1"); !errors.Is(err, accounts.ErrBadPassword) {
		t.Fatalf("le mot de passe doit être vérifié d'abord : %v", err)
	}
	list, err := s.ListAccounts(ctx, "ald", 10)
	if err != nil || len(list) != 1 || list[0].Role != accounts.RoleAdmin || !list[0].Banned(time.Now()) {
		t.Fatalf("%+v %v", list, err)
	}
	s.SetBan(ctx, "aldric", time.Time{}, "")
	if _, _, err := svc.Login(ctx, "Aldric", "secret123"); err != nil {
		t.Fatalf("après levée : %v", err)
	}
}

func TestIncrementalSave(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "monde.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	st := sampleState(100)
	if err := s.Save(ctx, st); err != nil {
		t.Fatal(err)
	}
	if got := s.LastSaveStats(); !got.Full || got.Written != 300 {
		t.Fatalf("première sauvegarde : %+v", got)
	}
	// Rien n'a changé : rien n'est écrit.
	if err := s.Save(ctx, st); err != nil {
		t.Fatal(err)
	}
	if got := s.LastSaveStats(); got != (persistence.SaveStats{}) {
		t.Fatalf("sans changement : %+v", got)
	}
	// Un composant modifié, un retiré, un ajouté, une entité disparue, une nouvelle.
	st.World.Entities[0].Components["pos"] = json.RawMessage(`{"x":9,"y":9}`)
	delete(st.World.Entities[1].Components, "nom")
	st.World.Entities[2].Components["vie"] = json.RawMessage(`{"points":5}`)
	st.World.Entities = append(st.World.Entities[:3], st.World.Entities[4:]...)
	st.World.Entities = append(st.World.Entities, ecs.EntitySnapshot{ID: 500, Components: map[string]json.RawMessage{"nom": json.RawMessage(`{"valeur":"neuf"}`)}})
	if err := s.Save(ctx, st); err != nil {
		t.Fatal(err)
	}
	if got := s.LastSaveStats(); got.Full || got.Written != 4 || got.Deleted != 2 {
		t.Fatalf("incrémentale : %+v", got)
	}
	s.Close()

	// Relue, la base est identique à l'état ; la sauvegarde suivante reste
	// incrémentale (référence prise au chargement).
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	got, err := s.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.World.Entities) != len(st.World.Entities) {
		t.Fatalf("relu : %d entités, attendu %d", len(got.World.Entities), len(st.World.Entities))
	}
	byID := map[ecs.EntityID]ecs.EntitySnapshot{}
	for _, e := range got.World.Entities {
		byID[e.ID] = e
	}
	for _, e := range st.World.Entities {
		if !reflect.DeepEqual(byID[e.ID].Components, e.Components) {
			t.Fatalf("entité %d : %v / %v", e.ID, byID[e.ID].Components, e.Components)
		}
	}
	if _, gone := byID[4]; gone {
		t.Fatal("l'entité 4 devrait avoir disparu")
	}
	st.World.Entities[0].Components["pos"] = json.RawMessage(`{"x":1,"y":1}`)
	if err := s.Save(ctx, st); err != nil {
		t.Fatal(err)
	}
	if got := s.LastSaveStats(); got.Full || got.Written != 1 {
		t.Fatalf("après chargement : %+v", got)
	}
}

func TestSaveWithoutLoadReplacesAll(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "monde.db")
	s, _ := Open(path)
	s.Save(ctx, sampleState(5))
	s.Close()
	// Une nouvelle connexion qui sauvegarde sans avoir chargé remplace tout.
	s, _ = Open(path)
	defer s.Close()
	if err := s.Save(ctx, sampleState(2)); err != nil {
		t.Fatal(err)
	}
	if got := s.LastSaveStats(); !got.Full {
		t.Fatalf("%+v", got)
	}
	st, _ := s.Load(ctx)
	if len(st.World.Entities) != 2 {
		t.Fatalf("%d entités", len(st.World.Entities))
	}
}
