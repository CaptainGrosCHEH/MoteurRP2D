package netserver_test

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/core"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/ecs"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/gameplay"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/protocol"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/tilemap"
)

// copyMonde copie cartes, tilesets et événements du dépôt.
func copyMonde(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for _, d := range []string{"cartes", "tilesets", "evenements"} {
		src := filepath.Join("../../monde", d)
		filepath.WalkDir(src, func(p string, e os.DirEntry, err error) error {
			if err != nil || e.IsDir() {
				return err
			}
			rel, _ := filepath.Rel(src, p)
			dst := filepath.Join(root, d, rel)
			os.MkdirAll(filepath.Dir(dst), 0o755)
			b, _ := os.ReadFile(p)
			return os.WriteFile(dst, b, 0o644)
		})
	}
	return root
}

// creator envoie une opération du mode créateur et attend la réponse.
func (c *client) creator(op protocol.Createur) map[string]any {
	c.t.Helper()
	c.send(protocol.ClientMessage{Type: protocol.TypeCreateur, Createur: &op})
	return c.next(protocol.TypeCreateur)
}

func objectNamed(st map[string]any, name string) map[string]any {
	for _, o := range st["objets"].([]any) {
		if om := o.(map[string]any); om["nom"] == name {
			return om
		}
	}
	return nil
}

func TestCreatorMode(t *testing.T) {
	dir := copyMonde(t)
	h := newHarnessIn(t, dir, "base", "artisanat", "bestiaire", "habitants")
	c, me := h.play("Arthur", "excalibur", "Arthur")

	// Réservé aux créateurs (et aux administrateurs).
	c.send(protocol.ClientMessage{Type: protocol.TypeCreateur, Createur: &protocol.Createur{Op: "ouvrir"}})
	c.notification("réservé aux créateurs")
	h.mu.Lock()
	h.net.SetAccountRole("arthur", "createur")
	h.mu.Unlock()

	st := c.creator(protocol.Createur{Op: "ouvrir"})
	if st["actif"] != true || st["carte"] != "village" || len(st["classes"].([]any)) != 13 || objectNamed(st, "coffre_place") == nil {
		t.Fatalf("%v", st["classes"])
	}
	if sug := st["suggestions"].(map[string]any); len(sug["monstres"].([]any)) == 0 || len(sug["evenements"].([]any)) == 0 {
		t.Fatalf("%v", sug)
	}
	porte := objectNamed(st, "porte maison")
	if porte["modifiable"] != true {
		t.Fatalf("les portes se modifient en jeu : %v", porte)
	}

	// Poser un pommier (ressource) : la carte est rechargée, on peut récolter.
	st = c.creator(protocol.Createur{Op: "ajouter", Classe: "ressource", Nom: "Pommier", X: 22, Y: 21,
		Proprietes: map[string]any{"produit": "base.pomme", "icone": "🌳", "stock": 2.0, "action": "Cueillir"}})
	if st["erreur"] != nil {
		t.Fatal(st["erreur"])
	}
	tree := objectNamed(st, "Pommier")
	if tree == nil || st["selection"] != tree["id"] {
		t.Fatalf("%v", st)
	}
	if m := c.latest[protocol.TypeCarteModifiee]; m == nil || m["carte"] != "village" {
		t.Fatal("carte_modifiee non reçue avant la réponse du créateur")
	}
	resp, _ := http.Get(h.srv.URL + "/api/cartes/village")
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(body), "Pommier") {
		t.Fatal("la carte servie au client n'a pas le pommier")
	}
	c.walkTo(me, 22, 20)
	c.send(protocol.ClientMessage{Type: protocol.TypeAction, Action: gameplay.ActionHarvest, Cible: c.actionsWith(gameplay.ActionHarvest, "Cueillir « Pommier »")})
	c.notification("+1 Pomme")

	// Refus : données inconnues ; le fichier ne change pas.
	file := filepath.Join(dir, "cartes", "village.tmj")
	before, _ := os.ReadFile(file)
	for _, bad := range []protocol.Createur{
		{Op: "ajouter", Classe: "evenement", Nom: "x", X: 2, Y: 2, Proprietes: map[string]any{"script": "inexistant"}},
		{Op: "ajouter", Classe: "apparition_pnj", Nom: "x", X: 2, Y: 2, Proprietes: map[string]any{"pnj": "villageois"}},
		{Op: "ajouter", Classe: "ressource", Nom: "x", X: 2, Y: 2, Proprietes: map[string]any{"produit": "base.licorne"}},
		{Op: "ajouter", Classe: "coffre", Nom: "x", X: 2, Y: 2, Proprietes: map[string]any{"verrouille": true}},
		{Op: "ajouter", Classe: "porte", Nom: "x", X: 2, Y: 2, Proprietes: map[string]any{"carte_cible": "nulle_part", "point_cible": "x"}},
		{Op: "ajouter", Classe: "porte", Nom: "x", X: 2, Y: 2, Proprietes: map[string]any{"carte_cible": "crypte", "point_cible": "inexistant"}},
		{Op: "ajouter", Classe: "porte", Nom: "x", X: 2, Y: 2, Proprietes: map[string]any{"carte_cible": "crypte", "point_cible": "entree", "permis": "x.y"}},
		{Op: "ajouter", Classe: "propriete", Nom: "x", X: 2, Y: 2, Proprietes: map[string]any{"type": "maison"}},
		{Op: "ajouter", Classe: "propriete", Nom: "x", X: 2, Y: 2, Proprietes: map[string]any{"type": "chateau"}},
		{Op: "ajouter", Classe: "propriete", Nom: "x", X: 2, Y: 2, Proprietes: map[string]any{"prix": -5.0}},
		{Op: "supprimer", Objet: int(objectNamed(st, "sortie_maison")["id"].(float64))}, // arrivée de la porte de la maison
	} {
		if st := c.creator(bad); st["erreur"] == nil {
			t.Errorf("accepté à tort : %+v", bad)
		}
	}
	if after, _ := os.ReadFile(file); string(after) != string(before) {
		t.Fatal("un refus a modifié la carte")
	}

	// Une porte posée en jeu mène à la crypte.
	st = c.creator(protocol.Createur{Op: "ajouter", Classe: "porte", Nom: "Soupirail", X: 24, Y: 22,
		Proprietes: map[string]any{"carte_cible": "crypte", "point_cible": "entree"}})
	if st["erreur"] != nil {
		t.Fatal(st["erreur"])
	}
	// Un bien posé en jeu est à vendre aussitôt ; son prix suit la carte.
	titre := func(name string) *core.Titre {
		h.mu.Lock()
		defer h.mu.Unlock()
		var t *core.Titre
		ecs.Each2(h.world, func(_ ecs.EntityID, p *core.Propriete, ti *core.Titre) {
			if p.Nom == name {
				t = ti
			}
		})
		return t
	}
	st = c.creator(protocol.Createur{Op: "ajouter", Classe: "propriete", Nom: "Lopin du créateur", X: 30, Y: 22, W: 2, H: 2,
		Proprietes: map[string]any{"type": "terrain_constructible", "prix": 50.0}})
	if st["erreur"] != nil {
		t.Fatal(st["erreur"])
	}
	lopin := objectNamed(st, "Lopin du créateur")
	if ti := titre("Lopin du créateur"); ti == nil || ti.Prix != 50 {
		t.Fatalf("%+v", ti)
	}
	st = c.creator(protocol.Createur{Op: "modifier", Objet: int(lopin["id"].(float64)), Nom: "Lopin du créateur", X: 30, Y: 22, W: 2, H: 2,
		Proprietes: map[string]any{"type": "terrain_constructible", "prix": 60.0, "loyer": 3.0}})
	if ti := titre("Lopin du créateur"); st["erreur"] != nil || ti.Prix != 60 || ti.Loyer != 3 {
		t.Fatalf("%v %+v", st["erreur"], ti)
	}
	// Un bien vendu ne se supprime pas ; un bien de la commune, si.
	h.mu.Lock()
	var champ *tilemap.Object
	m, _ := h.atlasMap("village")
	for _, o := range m.Objects {
		if o.Name == "Champ de l'est" {
			champ = o
		}
	}
	ecs.Each2(h.world, func(_ ecs.EntityID, p *core.Propriete, ti *core.Titre) {
		if p.Nom == "Champ de l'est" {
			ti.Proprietaire = ecs.EntityID(me)
		}
	})
	h.mu.Unlock()
	if st := c.creator(protocol.Createur{Op: "supprimer", Objet: champ.ID}); st["erreur"] == nil || !strings.Contains(st["erreur"].(string), "Arthur") {
		t.Fatalf("%v", st["erreur"])
	}
	st = c.creator(protocol.Createur{Op: "supprimer", Objet: int(lopin["id"].(float64))})
	if st["erreur"] != nil || titre("Lopin du créateur") != nil {
		t.Fatalf("%v", st["erreur"])
	}

	// Zone de monstres : les lapins apparaissent ; zone supprimée : ils partent.
	st = c.creator(protocol.Createur{Op: "ajouter", Classe: "zone_monstres", Nom: "Clairière", X: 30, Y: 8, W: 3, H: 3,
		Proprietes: map[string]any{"monstre": "bestiaire.lapin", "nombre": 2.0}})
	zone := int(objectNamed(st, "Clairière")["id"].(float64))
	count := func() int {
		h.mu.Lock()
		defer h.mu.Unlock()
		n := 0
		ecs.Each(h.world, func(_ ecs.EntityID, m *core.Monstre) {
			if m.Zone == zone {
				n++
			}
		})
		return n
	}
	waitFor(t, func() bool { return count() == 2 }, "lapins de la clairière")
	st = c.creator(protocol.Createur{Op: "supprimer", Objet: zone})
	if st["erreur"] != nil || objectNamed(st, "Clairière") != nil {
		t.Fatalf("%v", st)
	}
	if count() != 0 {
		t.Fatal("monstres d'une zone supprimée restés")
	}

	// PNJ nommé posé en jeu : il apparaît ; déplacé, puis supprimé.
	st = c.creator(protocol.Createur{Op: "ajouter", Classe: "apparition_pnj", Nom: "Minou bis", X: 25, Y: 20,
		Proprietes: map[string]any{"pnj": "habitants.minou"}})
	spawn := int(objectNamed(st, "Minou bis")["id"].(float64))
	npcs := func() int {
		h.mu.Lock()
		defer h.mu.Unlock()
		n := 0
		ecs.Each(h.world, func(_ ecs.EntityID, p *core.PNJ) {
			if p.Objet == spawn {
				n++
			}
		})
		return n
	}
	if npcs() != 1 {
		t.Fatal("PNJ non apparu")
	}
	st = c.creator(protocol.Createur{Op: "modifier", Objet: spawn, Nom: "Minou bis", Deplacer: true, X: 26, Y: 21})
	if o := objectNamed(st, "Minou bis"); o["x"] != 26.0 || o["y"] != 21.0 {
		t.Fatalf("%v", o)
	}
	c.creator(protocol.Createur{Op: "supprimer", Objet: spawn})
	if npcs() != 0 {
		t.Fatal("PNJ d'une apparition supprimée resté")
	}

	// Coffre posé, rempli à l'ouverture : on ne peut pas le supprimer plein.
	st = c.creator(protocol.Createur{Op: "ajouter", Classe: "coffre", Nom: "coffre_test", X: 23, Y: 20,
		Proprietes: map[string]any{"contenu": "base.pomme:2"}})
	chest := int(objectNamed(st, "coffre_test")["id"].(float64))
	c.send(protocol.ClientMessage{Type: protocol.TypeAction, Action: gameplay.ActionOpen, Cible: c.actionsWith(gameplay.ActionOpen, "coffre_test")})
	c.next(protocol.TypeConteneur)
	if st := c.creator(protocol.Createur{Op: "supprimer", Objet: chest}); !strings.Contains(st["erreur"].(string), "videz-le") {
		t.Fatalf("%v", st)
	}

	// Peindre un rocher (tuile bloquante) sur le décor, puis annuler.
	c.send(protocol.ClientMessage{Type: protocol.TypeCreateur, Createur: &protocol.Createur{Op: "peindre", Couche: "decor", Sorte: "cases",
		Tuiles: [][3]uint32{{30, 20, 3}, {31, 20, 3}}}})
	tu := c.next(protocol.TypeTuiles)
	if tu["couche"] != "decor" || len(tu["cases"].([]any)) != 2 || len(tu["avant"].([]any)) != 2 {
		t.Fatalf("%v", tu)
	}
	h.mu.Lock()
	m, _ = h.atlasMap("village")
	blocked := !m.Walkable(tilemap.Cell{X: 30, Y: 20})
	h.mu.Unlock()
	if !blocked {
		t.Fatal("le rocher peint ne bloque pas")
	}
	var undo [][3]uint32
	for _, v := range tu["avant"].([]any) {
		a := v.([]any)
		undo = append(undo, [3]uint32{uint32(a[0].(float64)), uint32(a[1].(float64)), uint32(a[2].(float64))})
	}
	c.send(protocol.ClientMessage{Type: protocol.TypeCreateur, Createur: &protocol.Createur{Op: "peindre", Couche: "decor", Sorte: "cases", Tuiles: undo}})
	c.next(protocol.TypeTuiles)
	h.mu.Lock()
	m, _ = h.atlasMap("village")
	free := m.Walkable(tilemap.Cell{X: 30, Y: 20})
	h.mu.Unlock()
	if !free {
		t.Fatal("annulation sans effet")
	}
	if st := c.creator(protocol.Createur{Op: "peindre", Couche: "decor", Sorte: "rectangle", X: 1, Y: 1, W: 2, H: 2, Tuile: 99}); st["erreur"] == nil {
		t.Fatal("tuile inconnue acceptée")
	}

	// Écrire un événement en jeu, le poser, l'essayer.
	script := func(op, name, content string) map[string]any {
		c.send(protocol.ClientMessage{Type: protocol.TypeCreateur, Createur: &protocol.Createur{Op: op, Script: name, Contenu: []byte(content)}})
		r := c.next(protocol.TypeScript)
		if op == "script_ecrire" && r["erreur"] == nil {
			// Liste des événements à jour pour le créateur.
			if st := c.next(protocol.TypeCreateur); !strings.Contains(fmt.Sprint(st["suggestions"]), name) {
				t.Fatalf("suggestions sans %s", name)
			}
		}
		return r
	}
	if r := script("script_lire", "puits_essai", ""); r["existe"] != false || r["erreur"] != nil {
		t.Fatalf("%v", r)
	}
	if r := script("script_ecrire", "Puits!", `{"commandes":[{"message":"x"}]}`); r["erreur"] == nil {
		t.Fatal("nom invalide accepté")
	}
	if r := script("script_ecrire", "puits_essai", `{"commandes":[{"teleporter":{"carte":"village","point":"nulle_part"}}]}`); r["erreur"] == nil {
		t.Fatal("point inconnu accepté")
	}
	long := strings.Repeat(`{"message":"Le puits est profond, très profond."},`, 120)
	src := `{"commandes":[` + long + `{"message":"Une pièce brille au fond.","nom":"Puits"},{"recevoir":{"montant":1,"motif":"puits"}}]}`
	if len(src) < 5000 {
		t.Fatal("le script de test doit dépasser 4 Kio")
	}
	if r := script("script_ecrire", "puits_essai", src); r["erreur"] != nil || r["existe"] != true {
		t.Fatalf("%v", r)
	}
	if _, err := os.Stat(filepath.Join(dir, "evenements", "puits_essai.json")); err != nil {
		t.Fatal(err)
	}
	if st := c.creator(protocol.Createur{Op: "ajouter", Classe: "evenement", Nom: "Puits", X: 2, Y: 20,
		Proprietes: map[string]any{"script": "puits_essai"}}); st["erreur"] != nil {
		t.Fatalf("%v", st["erreur"])
	}
	if r := script("script_lire", "puits_essai", ""); r["existe"] != true || !strings.Contains(fmt.Sprint(r["utilisations"]), "Puits") {
		t.Fatalf("%v", r)
	}
	r := script("script_tester", "bertrand", `{"commandes":[{"message":"Essai !","nom":"Bertrand"}]}`)
	if r["erreur"] != nil {
		t.Fatalf("%v", r)
	}
	if d := c.next(protocol.TypeDialogue); d["texte"] != "Essai !" {
		t.Fatalf("%v", d)
	}
	c.answer(0)
	c.next(protocol.TypeFinDialogue)
	// Modifier un événement existant : archivé, à jour dans le jeu.
	if r := script("script_ecrire", "odon", `{"commandes":[{"message":"Halte-là !","nom":"{pnj}"}]}`); r["erreur"] != nil {
		t.Fatalf("%v", r)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "evenements", "odon.json")); !strings.Contains(string(b), "Halte-là") {
		t.Fatal("odon.json non réécrit")
	}

	// Fermer.
	if st := c.creator(protocol.Createur{Op: "fermer"}); st["actif"] != false {
		t.Fatalf("%v", st)
	}
}

func waitFor(t *testing.T, cond func() bool, what string) {
	t.Helper()
	for range 100 {
		if cond() {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("%s : jamais", what)
}
