package events

import (
	"errors"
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
	lib, err := LoadDir("../../monde/evenements", atlas(t), nil)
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
	_, err := LoadDir(dir, atlas(t), nil)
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
	season, weather string
	perso, monde    core.Memoire
	period          string
	teleports       []Destination
	bag             map[string]int
	money           int
	permits         map[string]bool
	needs           map[string]float64
}

func (f *fakeEnv) Memory(scope string) *core.Memoire {
	if scope == ScopeWorld {
		return &f.monde
	}
	return &f.perso
}
func (f *fakeEnv) Sky() (string, string)   { return f.season, f.weather }
func (f *fakeEnv) HasPermit(p string) bool { return f.permits[p] }
func (f *fakeEnv) NPCNeed(n string) (float64, bool) {
	v, ok := f.needs[n]
	return v, ok
}
func (f *fakeEnv) Period() string               { return f.period }
func (f *fakeEnv) Text(s string) string         { return strings.ReplaceAll(s, "{joueur}", "Perceval") }
func (f *fakeEnv) Teleport(d Destination) error { f.teleports = append(f.teleports, d); return nil }
func (f *fakeEnv) LuaCommand(name string, args map[string]any) (string, error) {
	return "lua:" + name, nil
}
func (f *fakeEnv) LuaCondition(name string, args map[string]any) (bool, error) {
	return name == "vrai", nil
}
func (f *fakeEnv) Give(item string, qty int) (int, error) {
	if f.bag == nil {
		f.bag = map[string]int{}
	}
	f.bag[item] += qty
	return 0, nil
}
func (f *fakeEnv) Take(item string, qty int) bool {
	if f.bag[item] < qty {
		return false
	}
	f.bag[item] -= qty
	return true
}
func (f *fakeEnv) Count(item string) int  { return f.bag[item] }
func (f *fakeEnv) HasTag(tag string) bool { return tag == "cle:maison" && f.bag["base.cle"] > 0 }
func (f *fakeEnv) Money() int             { return f.money }
func (f *fakeEnv) Pay(n int, motif string) error {
	if f.money < n {
		return errors.New("pas assez")
	}
	f.money -= n
	return nil
}
func (f *fakeEnv) Receive(n int, motif string) error { f.money += n; return nil }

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

func TestLuaCommandsInEvents(t *testing.T) {
	ev := &Event{Name: "l", Commandes: []Command{
		{Lua: "banque.solde", Args: map[string]any{"x": 1.0}},
		{Si: &Condition{Lua: "vrai"}, Alors: []Command{{Message: "condition vraie"}}},
		{Si: &Condition{Lua: "faux"}, Alors: []Command{{Message: "jamais"}}},
	}}
	env := &fakeEnv{}
	r, out, _ := Start(ev, env)
	if out.Text != "lua:banque.solde" {
		t.Fatalf("%+v", out)
	}
	out, _ = r.Continue(env, 0)
	if out.Text != "condition vraie" {
		t.Fatalf("%+v", out)
	}
	if out, _ = r.Continue(env, 0); out != nil {
		t.Fatalf("%+v", out)
	}

	// Une commande Lua inconnue n'empêche pas le chargement : simple avertissement.
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "panneau_place.json"), []byte(`{"commandes": [{"lua": "absent.truc"}, {"si": {"lua": "absent.cond"}, "alors": [{"message": "x"}]}]}`), 0o644)
	for _, n := range []string{"dalle_gravee", "maison_accueil", "registre", "etal_marche", "etal_fermiere", "echoppe_mage", "plaque_crypte"} {
		os.WriteFile(filepath.Join(dir, n+".json"), []byte(`{"commandes": [{"message": "x"}]}`), 0o644)
	}
	lib, err := LoadDir(dir, atlas(t), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(lib.Warnings) != 2 {
		t.Fatalf("avertissements : %v", lib.Warnings)
	}
}

func TestInput(t *testing.T) {
	ev := &Event{Name: "s", Commandes: []Command{
		{Saisie: &Input{Texte: "Combien ?", Variable: "n", Min: 1, Max: 10}},
		{Si: &Condition{Variable: "n", Min: ptr(5)}, Alors: []Command{{Message: "beaucoup"}}, Sinon: []Command{{Message: "peu"}}},
	}}
	env := &fakeEnv{}
	r, out, _ := Start(ev, env)
	if out.Input == nil || out.Input.Max != 10 || out.Text != "Combien ?" {
		t.Fatalf("%+v", out)
	}
	if _, err := r.Continue(env, 11); err != ErrBadChoice {
		t.Fatal("valeur hors limites acceptée")
	}
	out, _ = r.Continue(env, 7)
	if out.Text != "beaucoup" || env.perso.Var("n") != 7 {
		t.Fatalf("%+v", out)
	}
}

func TestSkyConditions(t *testing.T) {
	env := &fakeEnv{season: "hiver", weather: "neige"}
	for _, x := range []struct {
		c    Condition
		want bool
	}{{Condition{Saison: "hiver"}, true}, {Condition{Saison: "ete"}, false}, {Condition{Meteo: "neige"}, true}, {Condition{Meteo: "pluie"}, false}} {
		if got := (&Run{}).test(&x.c, env); got != x.want {
			t.Errorf("%+v : %v", x.c, got)
		}
	}
	for _, bad := range []Condition{{Saison: "mousson"}, {Meteo: "grêle"}, {Saison: "ete", Meteo: "clair"}} {
		if err := validateCondition(&bad, nil); err == nil {
			t.Errorf("accepté : %+v", bad)
		}
	}
}

func TestPermitCondition(t *testing.T) {
	env := &fakeEnv{permits: map[string]bool{"identite": true, "equipement.armurier": true}}
	for _, x := range []struct {
		c    Condition
		want bool
	}{{Condition{Permis: "identite"}, true}, {Condition{Permis: "equipement.armurier"}, true}, {Condition{Permis: "bestiaire.chasse"}, false}} {
		if got := (&Run{}).test(&x.c, env); got != x.want {
			t.Errorf("%+v : %v", x.c, got)
		}
	}
	if err := validateCondition(&Condition{Permis: "identite", Argent: new(int)}, nil); err == nil {
		t.Error("deux critères acceptés")
	}
	if err := validateCondition(&Condition{Permis: "identite"}, nil); err != nil {
		t.Error(err)
	}
}

func TestNeedCondition(t *testing.T) {
	env := &fakeEnv{needs: map[string]float64{"faim": 80}}
	sixty, ninety := 60, 90
	for _, x := range []struct {
		c    Condition
		want bool
	}{{Condition{Besoin: "faim", Min: &sixty}, true}, {Condition{Besoin: "faim", Min: &ninety}, false},
		{Condition{Besoin: "faim", Max: &sixty}, false}, {Condition{Besoin: "soif", Min: &sixty}, false}} {
		if got := (&Run{}).test(&x.c, env); got != x.want {
			t.Errorf("%+v : %v", x.c, got)
		}
	}
	if err := validateCondition(&Condition{Besoin: "faim"}, nil); err == nil {
		t.Error("besoin sans borne accepté")
	}
}
