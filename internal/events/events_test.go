package events

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/core"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/tilemap"
)

func atlas(t *testing.T) *tilemap.Atlas {
	t.Helper()
	a, _, err := tilemap.LoadDir("../../monde/cartes")
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestRepositoryEvents(t *testing.T) {
	lib, err := LoadDir("../../monde/evenements", atlas(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"panneau_place", "villageois", "dalle_gravee", "maison_accueil"} {
		if _, ok := lib.Get(n); !ok {
			t.Errorf("événement %s absent", n)
		}
	}
}

func TestValidation(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) {
		os.WriteFile(filepath.Join(dir, name+".json"), []byte(body), 0o644)
	}
	write("vide", `{"commandes": [{}]}`)
	write("double", `{"commandes": [{"message": "a", "choix": "b"}]}`)
	write("teleport", `{"commandes": [{"teleporter": {"carte": "village", "point": "nulle_part"}}]}`)
	write("variable", `{"commandes": [{"variable": "x"}]}`)
	write("condition", `{"commandes": [{"si": {"variable": "x"}, "alors": [{"message": "a"}]}]}`)
	write("imbrique", `{"commandes": [{"choix": "?", "options": [{"texte": "a", "commandes": [{"portee": "galaxie", "interrupteur": "x"}]}]}]}`)
	write("inconnu", `{"commandes": [{"mesage": "faute de frappe"}]}`)
	write("panneau_place", `{"commandes": [{"message": "ok"}]}`)
	_, err := LoadDir(dir, atlas(t))
	if err == nil {
		t.Fatal("erreurs non détectées")
	}
	msg := err.Error()
	for _, want := range []string{
		"vide.json, commande 1", "double.json, commande 1", `point "nulle_part"`,
		"fixer", "egal", "option 1 > commande 1", "galaxie", "mesage",
		// les cartes du dépôt utilisent des événements absents de ce dossier
		`événement "dalle_gravee" introuvable`,
	} {
		if !strings.Contains(msg, want) {
			t.Errorf("message sans %q :\n%s", want, msg)
		}
	}
}

// fakeEnv : mémoires en clair, téléportations notées.
type fakeEnv struct {
	perso, monde core.Memoire
	period       string
	teleports    []Destination
}

func (f *fakeEnv) Memory(scope string) *core.Memoire {
	if scope == ScopeWorld {
		return &f.monde
	}
	return &f.perso
}
func (f *fakeEnv) Period() string               { return f.period }
func (f *fakeEnv) Text(s string) string         { return strings.ReplaceAll(s, "{joueur}", "Perceval") }
func (f *fakeEnv) Teleport(d Destination) error { f.teleports = append(f.teleports, d); return nil }

func ptr[T any](v T) *T { return &v }

func TestRun(t *testing.T) {
	ev := &Event{Name: "test", Commandes: []Command{
		{Message: "Bonjour {joueur}", Nom: "Garde"},
		{Si: &Condition{Interrupteur: "venu"},
			Alors: []Command{{Message: "Encore vous"}},
			Sinon: []Command{{Interrupteur: "venu"}}},
		{Variable: "visites", Ajouter: ptr(1)},
		{Variable: "total", Ajouter: ptr(2), Portee: ScopeWorld},
		{Si: &Condition{Periode: "nuit"}, Alors: []Command{{Message: "Il fait nuit"}}},
		{Choix: "Entrer ?", Options: []Option{
			{Texte: "Oui", Commandes: []Command{{Teleporter: &Destination{"maison", "entree"}}, {Message: "Vous êtes entré"}}},
			{Texte: "Non"},
		}},
		{Message: "Fin"},
	}}
	env := &fakeEnv{period: "jour"}

	r, out, err := Start(ev, env)
	if err != nil || out.Text != "Bonjour Perceval" || out.Speaker != "Garde" || len(out.Choices) != 0 {
		t.Fatalf("premier message : %+v %v", out, err)
	}
	out, _ = r.Continue(env, 0)
	// Première visite : pas de « Encore vous », interrupteur posé ; jour : pas de message de nuit.
	if out.Text != "Entrer ?" || len(out.Choices) != 2 {
		t.Fatalf("choix : %+v", out)
	}
	if _, err := r.Continue(env, 5); err != ErrBadChoice {
		t.Fatal("choix hors limites accepté")
	}
	out, _ = r.Continue(env, 0)
	if out.Text != "Vous êtes entré" || len(env.teleports) != 1 || env.teleports[0].Carte != "maison" {
		t.Fatalf("option Oui : %+v %v", out, env.teleports)
	}
	out, _ = r.Continue(env, 0)
	if out.Text != "Fin" {
		t.Fatalf("%+v", out)
	}
	if out, _ = r.Continue(env, 0); out != nil || !r.Done() {
		t.Fatal("l'événement devait être terminé")
	}
	if !env.perso.Switch("venu") || env.perso.Var("visites") != 1 || env.monde.Var("total") != 2 {
		t.Fatalf("mémoire : %+v %+v", env.perso, env.monde)
	}

	// Seconde fois, de nuit, on refuse d'entrer.
	env.period = "nuit"
	r, out, _ = Start(ev, env)
	texts := []string{out.Text}
	for out != nil {
		choice := 1
		out, _ = r.Continue(env, choice)
		if out != nil {
			texts = append(texts, out.Text)
		}
	}
	got := strings.Join(texts, " | ")
	if got != "Bonjour Perceval | Encore vous | Il fait nuit | Entrer ? | Fin" {
		t.Fatalf("deuxième passage : %s", got)
	}
	if env.perso.Var("visites") != 2 || env.monde.Var("total") != 4 || len(env.teleports) != 1 {
		t.Fatal("compteurs")
	}
}

func TestVariableConditions(t *testing.T) {
	env := &fakeEnv{}
	env.perso.SetVar("or", 5)
	cases := []struct {
		c    Condition
		want bool
	}{
		{Condition{Variable: "or", Egal: ptr(5)}, true},
		{Condition{Variable: "or", Min: ptr(6)}, false},
		{Condition{Variable: "or", Min: ptr(1), Max: ptr(5)}, true},
		{Condition{Variable: "absente", Egal: ptr(0)}, true},
		{Condition{Interrupteur: "x", Vaut: ptr(false)}, true},
	}
	for i, c := range cases {
		if got := (&Run{}).test(&c.c, env); got != c.want {
			t.Errorf("cas %d : %v", i, got)
		}
	}
}

func TestMemoryStaysCompact(t *testing.T) {
	var m core.Memoire
	m.SetSwitch("a", true)
	m.SetSwitch("a", false)
	m.SetVar("v", 3)
	m.SetVar("v", 0)
	if len(m.Interrupteurs) != 0 || len(m.Variables) != 0 {
		t.Fatalf("%+v", m)
	}
}
