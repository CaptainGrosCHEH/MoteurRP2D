package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Test de bout en bout : compile l'exécutable, le démarre, l'arrête avec
// SIGINT puis SIGTERM, et vérifie que le monde est repris là où il s'était
// arrêté.
func TestExecutableSurvivesRestart(t *testing.T) {
	if testing.Short() {
		t.Skip("test long")
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "moteurrp2d")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("compilation : %v\n%s", err, out)
	}
	monde, _ := filepath.Abs("../../monde")
	cfg := fmt.Sprintf(`{"monde":{"ticks_par_seconde":50,"echelle_temps":3600},
	         "persistance":{"chemin":"data/monde.db","intervalle_sauvegarde_s":1},
	         "cartes":{"dossier":%q,"evenements":%q,"ressources":%q},
	         "reseau":{"adresse":"127.0.0.1:0"},
	         "modules":{"dossier":%q}}`, filepath.Join(monde, "cartes"), filepath.Join(monde, "evenements"), monde, filepath.Join(monde, "..", "modules"))
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}

	runFor := func(sig syscall.Signal) string {
		cmd := exec.Command(bin)
		cmd.Dir = dir
		var out bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &out
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		time.Sleep(1500 * time.Millisecond)
		cmd.Process.Signal(sig)
		if err := cmd.Wait(); err != nil {
			t.Fatalf("sortie en erreur : %v\n%s", err, out.String())
		}
		if !strings.Contains(out.String(), "serveur arrêté proprement") {
			t.Fatalf("arrêt non propre :\n%s", out.String())
		}
		return out.String()
	}
	tickRe := regexp.MustCompile(`Tick\s+: (\d+)`)
	savedTick := func() int {
		cmd := exec.Command(bin, "-etat")
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("-etat : %v\n%s", err, out)
		}
		m := tickRe.FindSubmatch(out)
		if m == nil {
			t.Fatalf("tick introuvable :\n%s", out)
		}
		n, _ := strconv.Atoi(string(m[1]))
		return n
	}

	log1 := runFor(syscall.SIGINT)
	if !strings.Contains(log1, "nouveau monde créé") {
		t.Fatalf("premier démarrage :\n%s", log1)
	}
	t1 := savedTick()
	if t1 < 20 {
		t.Fatalf("tick %d : le monde n'a presque pas tourné", t1)
	}

	log2 := runFor(syscall.SIGTERM)
	if !strings.Contains(log2, "monde repris") || !strings.Contains(log2, "tick="+strconv.Itoa(t1)) {
		t.Fatalf("le second démarrage n'a pas repris au tick %d :\n%s", t1, log2)
	}
	if t2 := savedTick(); t2 <= t1 {
		t.Fatalf("tick %d après redémarrage, attendu plus que %d", t2, t1)
	}
}

func TestVersionFlag(t *testing.T) {
	var out bytes.Buffer
	if err := run([]string{"-version"}, &out); err != nil || !strings.Contains(out.String(), "moteurrp2d") {
		t.Fatalf("%v %q", err, out.String())
	}
}

func TestExplicitMissingConfigIsAnError(t *testing.T) {
	if err := run([]string{"-config", filepath.Join(t.TempDir(), "absent.json")}, &bytes.Buffer{}); err == nil {
		t.Fatal("fichier de configuration absent accepté")
	}
}
