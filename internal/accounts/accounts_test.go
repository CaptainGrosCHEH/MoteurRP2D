package accounts_test

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/accounts"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/persistence/sqlitestore"
)

func service(t *testing.T, open bool) *accounts.Service {
	t.Helper()
	s, err := sqlitestore.Open(filepath.Join(t.TempDir(), "monde.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return accounts.New(s, open).WithIterations(1000)
}

func TestLoginFlow(t *testing.T) {
	ctx := context.Background()
	svc := service(t, true)

	name, created, err := svc.Login(ctx, "  Aldric  ", "secret123")
	if err != nil || !created || name != "Aldric" {
		t.Fatalf("création : %q %v %v", name, created, err)
	}
	// Même compte, casse différente, bon mot de passe.
	name, created, err = svc.Login(ctx, "aldric", "secret123")
	if err != nil || created || name != "Aldric" {
		t.Fatalf("reconnexion : %q %v %v", name, created, err)
	}
	if _, _, err := svc.Login(ctx, "Aldric", "mauvais!"); !errors.Is(err, accounts.ErrBadPassword) {
		t.Fatalf("mauvais mot de passe : %v", err)
	}
	if _, _, err := svc.Login(ctx, "Bob", "123"); !errors.Is(err, accounts.ErrShortPassword) {
		t.Fatalf("mot de passe court : %v", err)
	}
	for _, bad := range []string{"ab", "un nom beaucoup trop long", "a<script>", "deux  espaces"} {
		if _, _, err := svc.Login(ctx, bad, "secret123"); !errors.Is(err, accounts.ErrInvalidName) {
			t.Errorf("nom %q : %v", bad, err)
		}
	}
	if !accounts.IsUserError(accounts.ErrBadPassword) || accounts.IsUserError(errors.New("disque plein")) {
		t.Fatal("IsUserError")
	}
}

func TestClosedRegistration(t *testing.T) {
	if _, _, err := service(t, false).Login(context.Background(), "Inconnu", "secret123"); !errors.Is(err, accounts.ErrUnknown) {
		t.Fatalf("%v", err)
	}
}

func TestConcurrentCreation(t *testing.T) {
	svc := service(t, true)
	var wg sync.WaitGroup
	results := make(chan error, 8)
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _, err := svc.Login(context.Background(), "Brunehilde", "motdepasse")
			results <- err
		}()
	}
	wg.Wait()
	close(results)
	for err := range results {
		// Soit créé, soit reconnecté, soit « déjà pris » pour un perdant de la course.
		if err != nil && !errors.Is(err, accounts.ErrNameTaken) {
			t.Fatal(err)
		}
	}
	if _, _, err := svc.Login(context.Background(), "Brunehilde", "motdepasse"); err != nil {
		t.Fatal(err)
	}
}

func TestCreatorRole(t *testing.T) {
	if !accounts.ValidRole(accounts.RoleCreator) || accounts.RoleLevel(accounts.RoleCreator) != 0 {
		t.Fatal("créateur : rôle valide, sans pouvoir de modération")
	}
	for role, want := range map[string]bool{accounts.RolePlayer: false, accounts.RoleModerator: false, accounts.RoleCreator: true, accounts.RoleAdmin: true} {
		if accounts.CanCreate(role) != want {
			t.Errorf("%s : %v", role, !want)
		}
	}
}
