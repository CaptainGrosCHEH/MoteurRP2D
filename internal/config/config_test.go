package config

import (
	"os"
	"path/filepath"
	"testing"
)

func write(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestDefaultIsValid(t *testing.T) {
	if err := Default().Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestPartialFileKeepsDefaults(t *testing.T) {
	cfg, err := Load(write(t, `{"monde": {"echelle_temps": 24}, "monde_de_test": false}`))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Monde.EchelleTemps != 24 || cfg.MondeDeTest {
		t.Fatal("valeurs du fichier non prises en compte")
	}
	if cfg.Monde.TicksParSeconde != 10 || cfg.Persistance.Chemin != "data/monde.db" {
		t.Fatal("valeurs par défaut perdues")
	}
}

func TestErrors(t *testing.T) {
	for _, c := range []string{
		`{"monde": {"echelle_tmps": 24}}`,     // faute de frappe
		`{"monde": {"ticks_par_seconde": 0}}`, // invalide
		`{"journal": {"niveau": "bavard"}}`,   // niveau inconnu
		`{"persistance": {"chemin": " "}}`,    // chemin vide
		`{"monde": {"heure_depart": 24}}`,     // hors bornes
		`{"monde": `,                          // JSON cassé
		`{"api_publique": {"rafraichir_s": 0}}`,
		`{"api_publique": {"taille_classements": 500}}`,
	} {
		if _, err := Load(write(t, c)); err == nil {
			t.Errorf("accepté à tort : %s", c)
		}
	}
	_, err := Load(filepath.Join(t.TempDir(), "absent.json"))
	if !IsNotExist(err) {
		t.Fatalf("fichier absent : %v", err)
	}
}

// Le fichier d'exemple livré dans le dépôt doit toujours être valide.
func TestExampleFile(t *testing.T) {
	if _, err := Load("../../config.exemple.json"); err != nil {
		t.Fatal(err)
	}
}

func TestSaveModules(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	os.WriteFile(path, []byte(`{"reseau": {"adresse": ":9000"}, "modules": {"dossier": "mods", "actifs": ["base"]}}`), 0o644)
	if err := SaveModules(path, []string{"base", "magie"}, map[string]map[string]any{"magie": {"x": 1.0}}); err != nil {
		t.Fatal(err)
	}
	c, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if c.Reseau.Adresse != ":9000" || c.Modules.Dossier != "mods" || len(c.Modules.Actifs) != 2 || c.Modules.Reglages["magie"]["x"] != 1.0 {
		t.Fatalf("%+v", c)
	}
}

func TestHTTPSValidation(t *testing.T) {
	for _, x := range []struct {
		h  HTTPS
		ok bool
	}{
		{HTTPS{}, true},
		{HTTPS{Certificat: "c.pem", Cle: "k.pem", Redirection: ":80"}, true},
		{HTTPS{Domaines: []string{"jeu.example.org"}, Email: "a@b.c"}, true},
		{HTTPS{Certificat: "c.pem"}, false},
		{HTTPS{Certificat: "c.pem", Cle: "k.pem", Domaines: []string{"jeu.example.org"}}, false},
		{HTTPS{Redirection: ":80"}, false},
		{HTTPS{Domaines: []string{"https://jeu.example.org"}}, false},
	} {
		c := Default()
		c.Reseau.HTTPS = x.h
		if err := c.Validate(); (err == nil) != x.ok {
			t.Errorf("%+v : %v", x.h, err)
		}
	}
}
