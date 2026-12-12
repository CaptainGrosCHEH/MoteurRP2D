// Package config lit le fichier de configuration du serveur (JSON).
package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/clock"
)

// Config est la configuration complète du serveur.
type Config struct {
	Monde       Monde       `json:"monde"`
	Cartes      Cartes      `json:"cartes"`
	Reseau      Reseau      `json:"reseau"`
	Comptes     Comptes     `json:"comptes"`
	Modules     Modules     `json:"modules"`
	Inventaires Inventaires `json:"inventaires"`
	Economie    Economie    `json:"economie"`
	Personnages Personnages `json:"personnages"`
	Combat      Combat      `json:"combat"`
	Societe     Societe     `json:"societe"`
	Admin       Admin       `json:"administration"`
	API         API         `json:"api_publique"`
	Meteo       Meteo       `json:"meteo"`
	Progression Progression `json:"progression"`
	Proprietes  Proprietes  `json:"proprietes"`
	Persistance Persistance `json:"persistance"`
	Journal     Journal     `json:"journal"`
	// source : fichier lu (vide pour les valeurs par défaut).
	source string

	// MondeDeTest : peuple un monde neuf avec quelques entités de
	// démonstration et active leurs systèmes.
	MondeDeTest bool `json:"monde_de_test"`
}

// Monde règle l'horloge.
type Monde struct {
	TicksParSeconde        int     `json:"ticks_par_seconde"`
	EchelleTemps           float64 `json:"echelle_temps"`
	HeureAube              float64 `json:"heure_aube"`
	HeureCrepuscule        float64 `json:"heure_crepuscule"`
	DureeTransitionMinutes int     `json:"duree_transition_minutes"`
	// HeureDepart : heure de jeu au démarrage d'un monde neuf (jour 1).
	HeureDepart float64 `json:"heure_depart"`
}

// Cartes indique où trouver les cartes Tiled.
type Cartes struct {
	// Dossier contenant les cartes .tmj (sous-dossiers compris).
	Dossier string `json:"dossier"`
	// Evenements : dossier des événements (.json).
	Evenements string `json:"evenements"`
	// Ressources : dossier servi aux navigateurs sous /monde/ (images des
	// tilesets). Les images des cartes doivent s'y trouver.
	Ressources string `json:"ressources"`
	// CarteDepart et PointDepart : où apparaissent les nouveaux personnages.
	CarteDepart string `json:"carte_depart"`
	PointDepart string `json:"point_depart"`
}

// Modules : modules de gameplay (activation par la configuration en
// attendant l'administration, étape 8).
type Modules struct {
	// Dossier des modules (un sous-dossier par module).
	Dossier string `json:"dossier"`
	// Actifs : identifiants des modules à charger.
	Actifs []string `json:"actifs"`
	// Reglages : réglages par module, par exemple {"cloches": {"heure_debut": 7}}.
	Reglages map[string]map[string]any `json:"reglages"`
}

var statRe = regexp.MustCompile(`^[a-z][a-z_]*$`)

// Personnages : caractéristiques de base de tout personnage, avant
// équipement et effets (vie_max, vitesse, force, defense, recolte…).
// Une clé absente du fichier garde sa valeur par défaut.
type Personnages struct {
	Caracteristiques map[string]float64 `json:"caracteristiques"`
}

// Admin : interface d'administration (port privé).
type Admin struct {
	// Adresse d'écoute ; vide : pas d'administration web. Par défaut
	// 127.0.0.1:8081 (la machine seulement) : pour le réseau local, mettre
	// par exemple « 192.168.1.10:8081 », jamais une adresse publique.
	Adresse string `json:"adresse"`
}

// Societe : discussion, groupes et guildes.
type Societe struct {
	RayonLocal   float64 `json:"rayon_local"`   // cases du canal « local »
	CanalMonde   bool    `json:"canal_monde"`   // canal « monde » (tout le serveur) ouvert
	TailleGroupe int     `json:"taille_groupe"` // membres au plus dans un groupe
	CoutGuilde   int     `json:"cout_guilde"`   // prix de fondation d'une guilde
	// PartageButin : « hasard » (chaque objet du butin va à un membre du
	// groupe proche, tiré au sort) ou « vainqueur » (tout à celui qui abat).
	PartageButin string `json:"partage_butin"`
	// RetraitCoffreGuilde : rang minimal pour retirer du coffre de guilde
	// (« officier » ou « membre ») ; tous les membres peuvent déposer.
	RetraitCoffreGuilde string  `json:"retrait_coffre_guilde"`
	RayonPartage        float64 `json:"rayon_partage"` // cases : membres du groupe qui partagent
}

// API : API publique en lecture seule (statut, joueurs, guildes,
// classements) servie sous /api/v1/ sur le port du jeu, pour un site.
type API struct {
	Active bool `json:"active"`
	// NomServeur : nom affiché par le site.
	NomServeur string `json:"nom_serveur"`
	// RafraichirS : secondes entre deux mises à jour des données publiées.
	RafraichirS int `json:"rafraichir_s"`
	// ListeJoueurs : publier les noms des personnages en ligne.
	ListeJoueurs bool `json:"liste_joueurs"`
	// TailleClassements : entrées par classement.
	TailleClassements int `json:"taille_classements"`
	// Origines : valeur de l'en-tête CORS Access-Control-Allow-Origin
	// (« * » : tout site ; vide : aucun en-tête).
	Origines string `json:"origines"`
	// ExclureComptes : comptes absents des listes et classements (équipe).
	ExclureComptes []string `json:"exclure_comptes"`
}

// Meteo : saisons et temps qu'il fait.
type Meteo struct {
	// JoursParSaison : jours de jeu par saison (printemps, été, automne,
	// hiver, puis on recommence).
	JoursParSaison int `json:"jours_par_saison"`
	// DureeMinHeures, DureeMaxHeures : heures de jeu entre deux changements
	// de temps.
	DureeMinHeures int `json:"duree_min_heures"`
	DureeMaxHeures int `json:"duree_max_heures"`
	// Active : sans météo, il fait toujours clair.
	Active bool `json:"active"`
}

// Progression : expérience et niveaux des personnages.
type Progression struct {
	// XPBase : expérience pour passer du niveau 1 au 2 ; chaque niveau
	// demande Facteur fois plus que le précédent.
	XPBase    int     `json:"xp_base"`
	Facteur   float64 `json:"facteur"`
	NiveauMax int     `json:"niveau_max"`
	// BonusNiveau : caractéristiques gagnées à chaque niveau au-delà du 1er.
	BonusNiveau map[string]float64 `json:"bonus_niveau"`
}

// Combat : règles du combat contre les monstres.
type Combat struct {
	// RechargeAttaqueS : secondes entre deux coups d'un personnage.
	RechargeAttaqueS float64 `json:"recharge_attaque_s"`
	// DegatsBase : dégâts d'un coup à mains nues (plus la force).
	DegatsBase int `json:"degats_base"`
	// PerteArgentPct : part de son argent perdue quand on tombe (0 à 100).
	PerteArgentPct int `json:"perte_argent_pct"`
	// Carte et point où l'on se réveille (vides : point de départ).
	CarteReapparition string `json:"carte_reapparition"`
	PointReapparition string `json:"point_reapparition"`
	// JcJ : combat entre joueurs — « zones » (dans les zones_jcj des
	// cartes), « partout » ou « jamais ».
	JcJ string `json:"jcj"`
	// JcJNiveauMin : niveau en dessous duquel on ne peut ni attaquer ni
	// être attaqué par un joueur.
	JcJNiveauMin int `json:"jcj_niveau_min"`
	// JcJGuilde : les membres d'une même guilde peuvent se battre.
	JcJGuilde bool `json:"jcj_guilde"`
}

// Economie : monnaie.
type Economie struct {
	// ArgentDepart : pièces données à chaque nouveau personnage.
	ArgentDepart int `json:"argent_depart"`
}

// Proprietes : règles des biens immobiliers.
type Proprietes struct {
	// TagsAutorises : tags des objets que l'on peut poser sur chaque type
	// de propriété (maison, terrain_agricole, terrain_constructible) ;
	// ["*"] : tout objet posable.
	TagsAutorises map[string][]string `json:"tags_autorises"`
	// ViaNotaire : l'achat et la location passent par le PNJ notaire, qui
	// établit les actes (sinon : boutons directement sur le bien).
	ViaNotaire bool `json:"via_notaire"`
}

// Inventaires : tailles des sacs et des coffres (en cases).
type Inventaires struct {
	TailleSac int `json:"taille_sac"`
	// Banque : cases du compte de chaque personnage et du coffre de chaque
	// guilde.
	TailleBanque       int `json:"taille_banque"`
	TailleCoffreGuilde int `json:"taille_coffre_guilde"`
	// DureeAuSolMinutes : minutes de jeu avant qu'un objet au sol disparaisse.
	DureeAuSolMinutes int `json:"duree_au_sol_minutes"`
	TailleCoffre      int `json:"taille_coffre"`
}

// Comptes règle les comptes des joueurs (sera modifiable depuis
// l'administration à l'étape 8).
type Comptes struct {
	// InscriptionLibre : un nom de compte inconnu crée le compte à la
	// première connexion.
	InscriptionLibre bool `json:"inscription_libre"`
	// PersonnagesMax : nombre de personnages par compte.
	PersonnagesMax int `json:"personnages_max"`
}

// Reseau règle l'entrée publique (client web et WebSocket de jeu).
type Reseau struct {
	// Adresse d'écoute ; vide = pas d'entrée publique.
	Adresse string `json:"adresse"`
	// DossierClient : servir le client depuis ce dossier plutôt que la copie
	// intégrée à l'exécutable (pratique pour modifier le client sans recompiler).
	DossierClient string `json:"dossier_client"`
	// EnvoiTousLesTicks : fréquence d'envoi de l'état aux joueurs.
	EnvoiTousLesTicks int `json:"envoi_tous_les_ticks"`
	// VitesseJoueur : en cases par seconde.
	VitesseJoueur float64 `json:"vitesse_joueur"`
	// HTTPS : servir le jeu en HTTPS directement (sans relais devant).
	HTTPS HTTPS `json:"https"`
}

// HTTPS : un certificat existant (fichiers PEM) ou un certificat
// Let's Encrypt automatique pour des domaines. Tout vide : HTTP simple.
type HTTPS struct {
	Certificat   string   `json:"certificat"`    // fichier PEM (chaîne complète)
	Cle          string   `json:"cle"`           // clé privée PEM
	Domaines     []string `json:"domaines"`      // Let's Encrypt automatique
	Email        string   `json:"email"`         // contact Let's Encrypt (facultatif)
	DossierCache string   `json:"dossier_cache"` // certificats automatiques
	Redirection  string   `json:"redirection"`   // adresse HTTP qui redirige vers HTTPS (« :80 »)
}

// Active indique si HTTPS est demandé.
func (h HTTPS) Active() bool { return h.Certificat != "" || len(h.Domaines) > 0 }

// Persistance règle la sauvegarde.
type Persistance struct {
	Chemin                string `json:"chemin"`
	IntervalleSauvegardeS int    `json:"intervalle_sauvegarde_s"`
}

// Journal règle les journaux.
type Journal struct {
	// Niveau : debug, info, warn ou error.
	Niveau string `json:"niveau"`
	// Format : texte ou json.
	Format string `json:"format"`
	// Fichier : chemin d'un fichier où écrire en plus de la sortie standard
	// (vide = sortie standard seulement).
	Fichier string `json:"fichier"`
}

// Default renvoie la configuration par défaut.
func Default() Config {
	return Config{
		Monde: Monde{
			TicksParSeconde:        10,
			EchelleTemps:           12, // une journée de jeu = 2 heures réelles
			HeureAube:              6,
			HeureCrepuscule:        20,
			DureeTransitionMinutes: 60,
			HeureDepart:            8,
		},
		Cartes:      Cartes{Dossier: "monde/cartes", Evenements: "monde/evenements", Ressources: "monde", CarteDepart: "village", PointDepart: "depart"},
		Reseau:      Reseau{Adresse: ":8080", EnvoiTousLesTicks: 1, VitesseJoueur: 4},
		Comptes:     Comptes{InscriptionLibre: true, PersonnagesMax: 3},
		Modules:     Modules{Dossier: "modules", Actifs: []string{"base", "accueil", "cloches", "artisanat", "ferme", "alchimie", "equipement", "bestiaire", "magie", "commerce", "habitants", "donjon"}},
		Inventaires: Inventaires{TailleSac: 24, TailleCoffre: 12, DureeAuSolMinutes: 120, TailleBanque: 48, TailleCoffreGuilde: 60},
		Economie:    Economie{ArgentDepart: 200},
		Admin:       Admin{Adresse: "127.0.0.1:8081"},
		Meteo:       Meteo{JoursParSaison: 7, DureeMinHeures: 2, DureeMaxHeures: 8, Active: true},
		Progression: Progression{XPBase: 20, Facteur: 1.4, NiveauMax: 30, BonusNiveau: map[string]float64{"vie_max": 5, "force": 1, "mana_max": 3, "magie": 0.5, "defense": 0.3}},
		API:         API{Active: true, NomServeur: "MoteurRP2D", RafraichirS: 10, ListeJoueurs: true, TailleClassements: 10, Origines: "*"},
		Societe:     Societe{RayonLocal: 12, CanalMonde: true, TailleGroupe: 6, CoutGuilde: 100, PartageButin: "hasard", RayonPartage: 20, RetraitCoffreGuilde: "officier"},
		Combat:      Combat{RechargeAttaqueS: 1, DegatsBase: 3, PerteArgentPct: 10, JcJ: "zones", JcJNiveauMin: 3},
		Personnages: Personnages{Caracteristiques: map[string]float64{
			"vie_max": 100, "vitesse": 1, "force": 0, "defense": 0, "recolte": 0,
			"mana_max": 50, "mana_regen": 60, "magie": 0,
		}},
		Proprietes: Proprietes{TagsAutorises: map[string][]string{
			"maison":                {"meuble", "decoration"},
			"terrain_agricole":      {"agricole", "cloture", "decoration"},
			"terrain_constructible": {"construction", "cloture", "decoration", "meuble"},
		}, ViaNotaire: true},
		Persistance: Persistance{
			Chemin:                "data/monde.db",
			IntervalleSauvegardeS: 30,
		},
		Journal:     Journal{Niveau: "info", Format: "texte"},
		MondeDeTest: true,
	}
}

// Load lit un fichier de configuration. Les valeurs absentes gardent leur
// valeur par défaut ; une clé inconnue (faute de frappe) est une erreur.
func Load(path string) (Config, error) {
	cfg := Default()
	b, err := os.ReadFile(path)
	if err != nil {
		return cfg, err
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&cfg); err != nil {
		return cfg, fmt.Errorf("%s : %w", path, err)
	}
	if err := cfg.Validate(); err != nil {
		return cfg, fmt.Errorf("%s : %w", path, err)
	}
	cfg.source = path
	return cfg, nil
}

// SaveModules réécrit, dans le fichier de configuration, la liste des
// modules actifs et leurs réglages (le reste du fichier est conservé tel
// quel, à la mise en forme près).
func SaveModules(path string, active []string, settings map[string]map[string]any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var raw map[string]any
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	mods, _ := raw["modules"].(map[string]any)
	if mods == nil {
		mods = map[string]any{}
	}
	mods["actifs"] = active
	if settings != nil {
		mods["reglages"] = settings
	}
	raw["modules"] = mods
	out, err := json.MarshalIndent(raw, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(out, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// SourcePath renvoie le fichier d'où vient la configuration (vide pour les
// valeurs par défaut).
func (c Config) SourcePath() string { return c.source }

// IsNotExist indique si l'erreur vient d'un fichier absent.
func IsNotExist(err error) bool { return errors.Is(err, fs.ErrNotExist) }

// Clock convertit les réglages du monde pour l'horloge.
func (c Config) Clock() clock.Config {
	return clock.Config{
		TicksPerSecond:    c.Monde.TicksParSeconde,
		TimeScale:         c.Monde.EchelleTemps,
		DawnHour:          c.Monde.HeureAube,
		DuskHour:          c.Monde.HeureCrepuscule,
		TransitionMinutes: c.Monde.DureeTransitionMinutes,
	}
}

// SaveEvery renvoie l'intervalle de sauvegarde.
func (c Config) SaveEvery() time.Duration {
	return time.Duration(c.Persistance.IntervalleSauvegardeS) * time.Second
}

// Validate vérifie la configuration.
func (c Config) Validate() error {
	if err := c.Clock().Validate(); err != nil {
		return fmt.Errorf("monde : %w", err)
	}
	if c.Monde.HeureDepart < 0 || c.Monde.HeureDepart >= 24 {
		return errors.New("monde.heure_depart doit être entre 0 et 24")
	}
	if strings.TrimSpace(c.Cartes.Dossier) == "" {
		return errors.New("cartes.dossier est vide")
	}
	if c.Reseau.Adresse != "" {
		if c.Cartes.CarteDepart == "" || c.Cartes.PointDepart == "" || c.Cartes.Ressources == "" {
			return errors.New("cartes.carte_depart, cartes.point_depart et cartes.ressources sont obligatoires quand reseau.adresse est rempli")
		}
		if c.Reseau.EnvoiTousLesTicks < 1 {
			return errors.New("reseau.envoi_tous_les_ticks doit valoir au moins 1")
		}
		if c.Reseau.VitesseJoueur <= 0 || c.Reseau.VitesseJoueur > 50 {
			return errors.New("reseau.vitesse_joueur doit être entre 0 et 50")
		}
		h := c.Reseau.HTTPS
		switch {
		case h.Certificat != "" && len(h.Domaines) > 0:
			return errors.New("reseau.https : soit certificat et cle, soit domaines (Let's Encrypt), pas les deux")
		case (h.Certificat == "") != (h.Cle == ""):
			return errors.New("reseau.https : certificat et cle vont ensemble")
		case h.Redirection != "" && !h.Active():
			return errors.New("reseau.https.redirection demande un certificat ou des domaines")
		}
		for _, d := range h.Domaines {
			if d == "" || strings.ContainsAny(d, " /:") {
				return fmt.Errorf("reseau.https.domaines : %q n'est pas un nom de domaine", d)
			}
		}
	}
	if c.Comptes.PersonnagesMax < 1 || c.Comptes.PersonnagesMax > 20 {
		return errors.New("comptes.personnages_max doit être entre 1 et 20")
	}
	if c.Inventaires.TailleSac < 1 || c.Inventaires.TailleSac > 200 || c.Inventaires.TailleCoffre < 1 || c.Inventaires.TailleCoffre > 200 || c.Inventaires.DureeAuSolMinutes < 1 {
		return errors.New("inventaires.taille_sac et taille_coffre doivent être entre 1 et 200")
	}
	if c.Economie.ArgentDepart < 0 {
		return errors.New("economie.argent_depart ne peut pas être négatif")
	}
	for k := range c.Personnages.Caracteristiques {
		if !statRe.MatchString(k) {
			return fmt.Errorf("personnages.caracteristiques : nom %q invalide (minuscules et _)", k)
		}
	}
	if c.Personnages.Caracteristiques["vie_max"] < 1 || c.Personnages.Caracteristiques["vitesse"] <= 0 {
		return errors.New("personnages.caracteristiques : vie_max doit valoir au moins 1 et vitesse être positive")
	}
	if c.Societe.RayonLocal < 1 || c.Societe.TailleGroupe < 2 || c.Societe.CoutGuilde < 0 {
		return errors.New("societe : rayon_local au moins 1, taille_groupe au moins 2, cout_guilde positif")
	}
	if c.Meteo.JoursParSaison < 1 || c.Meteo.DureeMinHeures < 1 || c.Meteo.DureeMaxHeures < c.Meteo.DureeMinHeures {
		return errors.New("meteo : jours_par_saison et duree_min_heures au moins 1, duree_max_heures au moins duree_min_heures")
	}
	if c.Progression.XPBase < 1 || c.Progression.Facteur < 1 || c.Progression.NiveauMax < 1 || c.Progression.NiveauMax > 200 {
		return errors.New("progression : xp_base au moins 1, facteur au moins 1, niveau_max entre 1 et 200")
	}
	if !slices.Contains([]string{"zones", "partout", "jamais"}, c.Combat.JcJ) {
		return errors.New("combat.jcj : zones, partout ou jamais")
	}
	if !slices.Contains([]string{"officier", "membre"}, c.Societe.RetraitCoffreGuilde) {
		return errors.New("societe.retrait_coffre_guilde : officier ou membre")
	}
	if c.Inventaires.TailleBanque < 1 || c.Inventaires.TailleBanque > 500 || c.Inventaires.TailleCoffreGuilde < 1 || c.Inventaires.TailleCoffreGuilde > 500 {
		return errors.New("inventaires : taille_banque et taille_coffre_guilde entre 1 et 500")
	}
	if !slices.Contains([]string{"hasard", "vainqueur"}, c.Societe.PartageButin) || c.Societe.RayonPartage < 0 {
		return errors.New("societe.partage_butin : hasard ou vainqueur ; rayon_partage positif")
	}
	if c.API.RafraichirS < 1 || c.API.TailleClassements < 1 || c.API.TailleClassements > 100 {
		return errors.New("api_publique : rafraichir_s au moins 1, taille_classements entre 1 et 100")
	}
	if c.Combat.RechargeAttaqueS < 0.2 || c.Combat.DegatsBase < 1 || c.Combat.PerteArgentPct < 0 || c.Combat.PerteArgentPct > 100 {
		return errors.New("combat : recharge_attaque_s au moins 0,2, degats_base au moins 1, perte_argent_pct entre 0 et 100")
	}
	if (c.Combat.CarteReapparition == "") != (c.Combat.PointReapparition == "") {
		return errors.New("combat : carte_reapparition et point_reapparition vont ensemble")
	}
	for t := range c.Proprietes.TagsAutorises {
		if t != "maison" && t != "terrain_agricole" && t != "terrain_constructible" {
			return fmt.Errorf("proprietes.tags_autorises : type %q inconnu (maison, terrain_agricole, terrain_constructible)", t)
		}
	}
	if strings.TrimSpace(c.Modules.Dossier) == "" {
		return errors.New("modules.dossier est vide")
	}
	if strings.TrimSpace(c.Persistance.Chemin) == "" {
		return errors.New("persistance.chemin est vide")
	}
	if c.Persistance.IntervalleSauvegardeS < 0 {
		return errors.New("persistance.intervalle_sauvegarde_s est négatif")
	}
	switch c.Journal.Niveau {
	case "debug", "info", "warn", "error":
	default:
		return fmt.Errorf("journal.niveau inconnu %q (debug, info, warn ou error)", c.Journal.Niveau)
	}
	switch c.Journal.Format {
	case "texte", "json":
	default:
		return fmt.Errorf("journal.format inconnu %q (texte ou json)", c.Journal.Format)
	}
	return nil
}
