// Package protocol décrit les messages échangés entre le serveur et les
// joueurs (humains ou bots) sur le WebSocket de jeu. Un message est un objet
// JSON dont le champ « type » indique la nature. La description lisible est
// dans docs/PROTOCOLE.md ; ce fichier fait foi.
package protocol

import "encoding/json"

// Version est incrémentée à chaque changement incompatible.
const Version = 8

// Types de messages du client vers le serveur.
const (
	TypeConnexion         = "connexion"
	TypeChoisirPersonnage = "choisir_personnage"
	TypeCreerPersonnage   = "creer_personnage"
	TypeChangerPersonnage = "changer_personnage"
	TypeAction            = "action"
	TypeDialogueSuite     = "dialogue_suite"
	TypeObjet             = "objet"
	TypeDeplacer          = "deplacer"
	TypeMarcher           = "marcher"
	TypePing              = "ping"
	TypeFabriquer         = "fabriquer"
	TypeLancer            = "lancer"
	TypeCibler            = "cibler"  // cible : « entite:N », vide pour aucune
	TypeEchange           = "echange" // aussi serveur → client
	TypeDire              = "dire"
	TypeGroupe            = "groupe"   // aussi serveur → client
	TypeGuilde            = "guilde"   // aussi serveur → client
	TypeBoutique          = "boutique" // aussi serveur → client
	TypeCreateur          = "createur" // aussi serveur → client
)

// Types de messages du serveur vers le client.
const (
	TypeCompte         = "compte"
	TypeBienvenue      = "bienvenue"
	TypeCarte          = "carte"
	TypeEtat           = "etat"
	TypeErreur         = "erreur"
	TypeActions        = "actions"
	TypeDialogue       = "dialogue"
	TypeFinDialogue    = "fin_dialogue"
	TypeNotification   = "notification"
	TypeObjets         = "objets"
	TypeInventaire     = "inventaire"
	TypeConteneur      = "conteneur"
	TypeConteneurFerme = "conteneur_ferme"
	TypePong           = "pong"
	TypeRecettes       = "recettes"
	TypePersonnage     = "personnage"
	TypeRessources     = "ressources"
	TypeCombat         = "combat"
	TypeSortLance      = "sort_lance"
	TypeBoutiqueFermee = "boutique_fermee"
	TypeParole         = "parole"
	TypeInvitation     = "invitation"
	TypeEnLigne        = "en_ligne"
	TypeCarteModifiee  = "carte_modifiee"
	TypeTuiles         = "tuiles"
	TypeScript         = "script"
	TypeCible          = "cible"
	TypeNiveau         = "niveau"
)

// ClientMessage regroupe tous les champs possibles d'un message client ;
// seuls ceux du type concerné sont lus.
type ClientMessage struct {
	Type string `json:"type"`
	// connexion
	Compte     string `json:"compte,omitempty"`
	MotDePasse string `json:"mot_de_passe,omitempty"`
	// choisir_personnage
	ID uint64 `json:"id,omitempty"`
	// creer_personnage
	Nom string `json:"nom,omitempty"`
	// deplacer : case de destination
	X int `json:"x,omitempty"`
	Y int `json:"y,omitempty"`
	// marcher : direction, composantes -1, 0 ou 1 ; (0, 0) = arrêt
	DX int `json:"dx,omitempty"`
	DY int `json:"dy,omitempty"`
	// ping
	N int `json:"n,omitempty"`
	// action : identifiant de l'action et cible, tels que reçus dans « actions »
	Action string `json:"action,omitempty"`
	Cible  string `json:"cible,omitempty"`
	// dialogue_suite : numéro de l'option choisie (à partir de 0) ; ignoré
	// pour un simple message
	Choix int `json:"choix,omitempty"`
	// objet : opération sur les objets (utiliser, equiper, desequiper,
	// jeter, ranger, prendre, deposer, poser, fermer_conteneur), case
	// concernée, case de destination (ranger), emplacement (desequiper),
	// quantité (jeter) ; poser utilise aussi x et y (case de la carte)
	Operation   string `json:"operation,omitempty"`
	Case        int    `json:"case,omitempty"`
	Vers        int    `json:"vers,omitempty"`
	Emplacement string `json:"emplacement,omitempty"`
	Quantite    int    `json:"quantite,omitempty"`
	// fabriquer : identifiant de la recette (« module.recette »)
	Recette string `json:"recette,omitempty"`
	// lancer : identifiant du sort (« module.sort »)
	Sort string `json:"sort,omitempty"`
	// echange (operation : proposer, accepter, refuser, offrir, retirer,
	// argent, valider, annuler) et boutique (operation : ajouter, retirer,
	// prix, acheter, fermer) : cible (« entite:N »), case du sac, quantite,
	// montant, prix, numéro d'article
	Montant int `json:"montant,omitempty"`
	// dire : canal (local, monde, groupe, guilde, prive), texte, destinataire
	// (nom du personnage, pour prive)
	Canal   string `json:"canal,omitempty"`
	Texte   string `json:"texte,omitempty"`
	A       string `json:"a,omitempty"`
	Prix    int    `json:"prix,omitempty"`
	Article int    `json:"article,omitempty"`
	// createur : opération du mode créateur (administrateurs)
	Createur *Createur `json:"createur,omitempty"`
}

// Createur : opération du mode créateur. op : ouvrir, fermer, ajouter,
// modifier, supprimer. Positions et tailles en cases.
type Createur struct {
	Op         string         `json:"op"`
	Objet      int            `json:"objet,omitempty"`  // modifier, supprimer
	Classe     string         `json:"classe,omitempty"` // ajouter
	Nom        string         `json:"nom,omitempty"`
	X          int            `json:"x,omitempty"`
	Y          int            `json:"y,omitempty"`
	W          int            `json:"w,omitempty"`
	H          int            `json:"h,omitempty"`
	Deplacer   bool           `json:"deplacer,omitempty"` // modifier : nouvelle position (et taille)
	Proprietes map[string]any `json:"proprietes,omitempty"`
	// peindre : calque, sorte (cases, rectangle, remplissage), cases
	// [[x, y, tuile]] (cases) ou x, y, w, h et tuile (rectangle,
	// remplissage) ; tuile = GID Tiled, 0 : effacer
	Couche string      `json:"couche,omitempty"`
	Sorte  string      `json:"sorte,omitempty"`
	Tuiles [][3]uint32 `json:"tuiles,omitempty"`
	Tuile  uint32      `json:"tuile,omitempty"`
	// script_lire, script_ecrire, script_tester : nom de l'événement et
	// son contenu ({"commandes": [...]}).
	Script  string          `json:"script,omitempty"`
	Contenu json.RawMessage `json:"contenu,omitempty"`
}

// Script : un événement ouvert dans l'éditeur du mode créateur.
type Script struct {
	Type           string          `json:"type"`
	Nom            string          `json:"nom"`
	Existe         bool            `json:"existe"`
	Contenu        json.RawMessage `json:"contenu,omitempty"`
	Utilisations   []string        `json:"utilisations"`
	Avertissements []string        `json:"avertissements,omitempty"`
	Message        string          `json:"message,omitempty"`
	Erreur         string          `json:"erreur,omitempty"`
}

// Tuiles : des tuiles d'une carte ont été repeintes (mode créateur).
// avant : état précédent, pour annuler (envoyé au peintre seulement).
type Tuiles struct {
	Type   string      `json:"type"`
	Carte  string      `json:"carte"`
	Couche string      `json:"couche"`
	Cases  [][3]uint32 `json:"cases"`
	Avant  [][3]uint32 `json:"avant,omitempty"`
}

// ObjetCarte : un objet de la carte, vu par le mode créateur (en cases).
type ObjetCarte struct {
	ID         int            `json:"id"`
	Classe     string         `json:"classe"`
	Nom        string         `json:"nom"`
	Forme      string         `json:"forme"` // point, rectangle, ellipse, polygone
	X          int            `json:"x"`
	Y          int            `json:"y"`
	W          int            `json:"w"`
	H          int            `json:"h"`
	Proprietes map[string]any `json:"proprietes"`
	Modifiable bool           `json:"modifiable"`
}

// MembreClasse : une propriété d'une classe d'objet.
type MembreClasse struct {
	Nom         string   `json:"nom"`
	Type        string   `json:"type"` // string, int, float, bool
	Valeurs     []string `json:"valeurs,omitempty"`
	Defaut      any      `json:"defaut"`
	Obligatoire bool     `json:"obligatoire,omitempty"`
	Aide        string   `json:"aide,omitempty"`
	Suggestions string   `json:"suggestions,omitempty"` // clé de CreateurEtat.Suggestions
}

// ClasseCarte : une classe d'objet que le créateur peut poser.
type ClasseCarte struct {
	Nom            string         `json:"nom"`
	Aide           string         `json:"aide"`
	Couleur        string         `json:"couleur"` // #RRGGBB
	NomObligatoire bool           `json:"nom_obligatoire"`
	Point          bool           `json:"point"` // posée comme un point
	Membres        []MembreClasse `json:"membres"`
}

// CreateurEtat : objets de la carte pour le mode créateur ; classes et
// suggestions à l'ouverture ; message ou erreur après une opération.
type CreateurEtat struct {
	Type        string              `json:"type"`
	Actif       bool                `json:"actif"`
	Carte       string              `json:"carte"`
	Objets      []ObjetCarte        `json:"objets"`
	Classes     []ClasseCarte       `json:"classes,omitempty"`
	Suggestions map[string][]string `json:"suggestions,omitempty"`
	Selection   int                 `json:"selection,omitempty"`
	Message     string              `json:"message,omitempty"`
	Erreur      string              `json:"erreur,omitempty"`
}

// CarteModifiee : la carte a été modifiée (mode créateur) ; le client la
// recharge.
type CarteModifiee struct {
	Type  string `json:"type"`
	Carte string `json:"carte"`
}

// Personnage : un personnage du compte (écran de choix).
type Personnage struct {
	ID    uint64 `json:"id"`
	Nom   string `json:"nom"`
	Carte string `json:"carte"`
}

// Compte : connexion acceptée ; liste des personnages du compte. Envoyé
// aussi après « changer_personnage » et après une création refusée.
type Compte struct {
	Type             string       `json:"type"`
	VersionProtocole int          `json:"version_protocole"`
	Compte           string       `json:"compte"`
	Nouveau          bool         `json:"nouveau"` // compte créé à l'instant
	Personnages      []Personnage `json:"personnages"`
	Max              int          `json:"max"` // nombre maximal de personnages
}

// Bienvenue : le personnage choisi entre dans le monde.
type Bienvenue struct {
	Type   string `json:"type"`
	Entite uint64 `json:"entite"` // identifiant du personnage
	Nom    string `json:"nom"`
	Role   string `json:"role,omitempty"` // rôle du compte : joueur, moderateur, admin
}

// Carte : le joueur est (ou vient d'arriver) sur cette carte.
type Carte struct {
	Type string `json:"type"`
	Nom  string `json:"nom"`
	URL  string `json:"url"` // carte au format Tiled JSON, prête pour le client
}

// Heure de jeu.
type Heure struct {
	Jour    int64   `json:"jour"`
	Heure   int     `json:"heure"`
	Minute  int     `json:"minute"`
	Periode string  `json:"periode"`
	Lumiere float64 `json:"lumiere"`          // 0 (nuit) à 1 (jour)
	Saison  string  `json:"saison,omitempty"` // printemps, ete, automne, hiver
	Meteo   string  `json:"meteo,omitempty"`  // clair, nuageux, pluie, orage, neige, brouillard
}

// Entite : une entité visible.
type Entite struct {
	ID       uint64  `json:"id"`
	Nom      string  `json:"nom,omitempty"`
	Sprite   string  `json:"sprite"`
	Variante int     `json:"variante,omitempty"`
	X        float64 `json:"x"` // en cases ; centre d'une case = n + 0,5
	Y        float64 `json:"y"`
	Joueur   bool    `json:"joueur,omitempty"`
	Guilde   string  `json:"guilde,omitempty"` // personnage membre d'une guilde
	Niveau   int     `json:"niveau,omitempty"` // personnage, ou monstre au niveau connu
	// Vie : en % (1 à 99) quand l'entité est blessée ; absente sinon.
	Vie int `json:"vie,omitempty"`
}

// Etat : ce que le joueur voit, envoyé régulièrement (état complet de sa
// carte, pas des différences).
type Etat struct {
	Type    string   `json:"type"`
	Tick    uint64   `json:"tick"`
	Heure   Heure    `json:"heure"`
	Entites []Entite `json:"entites"`
}

// Erreur : message à afficher ; si Fatale, le serveur ferme la connexion.
type Erreur struct {
	Type    string `json:"type"`
	Message string `json:"message"`
	Fatale  bool   `json:"fatale,omitempty"`
}

// Pong répond à un ping.
type Pong struct {
	Type string `json:"type"`
	N    int    `json:"n"`
}

// Action : une action possible pour le joueur, là où il se trouve.
type Action struct {
	ID      string `json:"id"`      // examiner, ouvrir, parler, franchir…
	Libelle string `json:"libelle"` // texte du bouton
	Cible   string `json:"cible"`   // à renvoyer tel quel dans « action »
	// Poste : pour « travailler », tag du poste (le client n'affiche que
	// les recettes de ce poste).
	Poste string `json:"poste,omitempty"`
}

// Actions : liste des actions possibles, envoyée quand elle change.
type Actions struct {
	Type  string   `json:"type"`
	Liste []Action `json:"liste"`
}

// Dialogue : message ou choix à afficher ; le client répond par
// « dialogue_suite ».
type Dialogue struct {
	Type  string   `json:"type"`
	Nom   string   `json:"nom,omitempty"` // qui parle
	Texte string   `json:"texte"`
	Choix []string `json:"choix"` // vide pour un simple message
	// Saisie : le joueur doit taper un nombre entre Min et Max, renvoyé
	// dans « choix » de dialogue_suite.
	Saisie *Saisie `json:"saisie,omitempty"`
}

// Saisie d'un nombre dans un dialogue.
type Saisie struct {
	Min int `json:"min"`
	Max int `json:"max"`
}

// FinDialogue : l'événement est terminé, fermer la boîte de dialogue.
type FinDialogue struct {
	Type string `json:"type"`
}

// Notification : court message affiché quelques secondes (sans bloquer le
// joueur), envoyé par exemple par un module.
type Notification struct {
	Type  string `json:"type"`
	Texte string `json:"texte"`
}

// DefObjet : définition d'un objet (catalogue envoyé au client).
type DefObjet struct {
	ID          string   `json:"id"`
	Nom         string   `json:"nom"`
	Description string   `json:"description,omitempty"`
	Icone       string   `json:"icone,omitempty"`
	Tags        []string `json:"tags,omitempty"`
	PileMax     int      `json:"pile_max"`
	Emplacement string   `json:"emplacement,omitempty"`
	Utilisable  bool     `json:"utilisable,omitempty"`
	Posable     bool     `json:"posable,omitempty"`
	// Équipé : caractéristiques ajoutées. Utilisé : soin, effet
	// (identifiant, voir Objets.Effets), effets retirés (tags), recharge.
	Bonus    map[string]float64 `json:"bonus,omitempty"`
	Soin     int                `json:"soin,omitempty"`
	Effet    string             `json:"effet,omitempty"`
	Guerit   []string           `json:"guerit,omitempty"`
	Recharge int                `json:"recharge_minutes,omitempty"`
	Mana     int                `json:"mana,omitempty"`
	Apprend  string             `json:"apprend,omitempty"`
}

// DefSort : un sort (catalogue envoyé avec les objets).
type DefSort struct {
	ID          string   `json:"id"`
	Nom         string   `json:"nom"`
	Icone       string   `json:"icone"`
	Description string   `json:"description,omitempty"`
	Mana        int      `json:"mana"`
	Recharge    float64  `json:"recharge_s"`
	Cible       string   `json:"cible"`
	Portee      float64  `json:"portee"`
	Degats      int      `json:"degats,omitempty"`
	Soin        int      `json:"soin,omitempty"`
	Effet       string   `json:"effet,omitempty"`
	Guerit      []string `json:"guerit,omitempty"`
}

// DefEffet : un effet temporaire (catalogue envoyé avec les objets).
type DefEffet struct {
	ID          string             `json:"id"`
	Nom         string             `json:"nom"`
	Icone       string             `json:"icone,omitempty"`
	Description string             `json:"description,omitempty"`
	Minutes     int                `json:"duree_minutes"`
	Bonus       map[string]float64 `json:"bonus,omitempty"`
	ParHeure    map[string]float64 `json:"par_heure,omitempty"`
}

// Objets : catalogue des objets (à la connexion et après un rechargement).
type Objets struct {
	Type   string     `json:"type"`
	Liste  []DefObjet `json:"liste"`
	Effets []DefEffet `json:"effets"`
	Sorts  []DefSort  `json:"sorts"`
}

// Pile : contenu d'une case (vide : objet absent).
type Pile struct {
	Objet    string `json:"objet,omitempty"`
	Quantite int    `json:"quantite,omitempty"`
	Ref      uint64 `json:"ref,omitempty"` // document : numéro au registre
}

// Inventaire : sac et équipement du personnage, envoyés quand ils changent.
type Inventaire struct {
	Type         string          `json:"type"`
	Sac          []Pile          `json:"sac"`
	Equipement   map[string]Pile `json:"equipement"`
	Emplacements []string        `json:"emplacements"` // emplacements d'équipement, dans l'ordre d'affichage
	Solde        int             `json:"solde"`        // argent, en pièces
	Proprietes   []Bien          `json:"proprietes"`   // biens possédés ou loués
}

// Bien : une propriété du personnage.
type Bien struct {
	Nom   string `json:"nom"`
	Type  string `json:"type"` // maison, terrain_agricole, terrain_constructible
	Role  string `json:"role"` // propriétaire ou locataire
	Loyer int    `json:"loyer,omitempty"`
}

// Conteneur : contenu du coffre ouvert, envoyé à l'ouverture et quand il
// change.
type Conteneur struct {
	Type  string `json:"type"`
	Cible string `json:"cible"`
	Nom   string `json:"nom"`
	Cases []Pile `json:"cases"`
	// Banque : compte ou coffre de guilde, avec son argent ; Retrait : le
	// personnage peut en retirer (coffre de guilde : selon son rang).
	Banque  bool `json:"banque,omitempty"`
	Argent  int  `json:"argent,omitempty"`
	Retrait bool `json:"retrait,omitempty"`
}

// ConteneurFerme : le coffre n'est plus ouvert (fermé, ou trop loin).
type ConteneurFerme struct {
	Type string `json:"type"`
}

// Recettes : recettes connues et ce qu'il manque pour chacune, envoyées
// quand elles changent (sac, poste de travail à portée…).
type Recettes struct {
	Type  string    `json:"type"`
	Liste []Recette `json:"liste"`
}

// Recette : une recette vue par le joueur.
type Recette struct {
	ID          string        `json:"id"`
	Nom         string        `json:"nom"`
	Resultat    string        `json:"resultat"` // objet fabriqué
	Quantite    int           `json:"quantite"`
	Ingredients []Ingredient  `json:"ingredients"`
	Outils      []BesoinOutil `json:"outils"`
	Poste       string        `json:"poste,omitempty"` // tag du poste de travail nécessaire
	PosteOK     bool          `json:"poste_ok"`
	Permis      string        `json:"permis,omitempty"` // nom du permis exigé
	PermisOK    bool          `json:"permis_ok,omitempty"`
	Possible    bool          `json:"possible"` // tout y est, y compris la place dans le sac
}

// Ingredient : un objet précis, ou n'importe quel objet portant un tag.
type Ingredient struct {
	Objet    string `json:"objet,omitempty"`
	Tag      string `json:"tag,omitempty"`
	Quantite int    `json:"quantite"`
	Possede  int    `json:"possede"`
}

// BesoinOutil : un outil nécessaire (non consommé), désigné par un tag.
type BesoinOutil struct {
	Tag string `json:"tag"`
	OK  bool   `json:"ok"`
}

// EtatPersonnage (« personnage ») : vie, caractéristiques (base + équipement + effets) et
// effets actifs, envoyés quand ils changent.
type EtatPersonnage struct {
	Type             string             `json:"type"`
	Vie              int                `json:"vie"`
	VieMax           int                `json:"vie_max"`
	Caracteristiques map[string]float64 `json:"caracteristiques"`
	Effets           []EffetActif       `json:"effets"`
	Mana             int                `json:"mana"`
	ManaMax          int                `json:"mana_max"`
	Sorts            []string           `json:"sorts"` // sorts connus
	Niveau           int                `json:"niveau"`
	XP               int                `json:"xp"`         // vers le niveau suivant
	XPSuivant        int                `json:"xp_suivant"` // 0 : niveau maximal
}

// Cible : la cible choisie (entite 0 : aucune, par exemple tombée).
type Cible struct {
	Type   string `json:"type"`
	Entite uint64 `json:"entite"`
}

// NiveauAtteint : un personnage passe un niveau (envoyé à sa carte).
type NiveauAtteint struct {
	Type   string `json:"type"`
	Entite uint64 `json:"entite"`
	Niveau int    `json:"niveau"`
}

// EffetActif : un effet en cours et le temps qu'il lui reste.
type EffetActif struct {
	ID           string `json:"id"`
	ResteMinutes int    `json:"reste_minutes"` // minutes de jeu
}

// Ressources : ressources épuisées de la carte du joueur (numéros des objets
// Tiled), envoyées à l'arrivée sur une carte et quand elles changent.
type Ressources struct {
	Type     string `json:"type"`
	Carte    string `json:"carte"`
	Epuisees []int  `json:"epuisees"`
}

// Combat : un coup porté (envoyé aux joueurs de la carte, pour afficher les
// dégâts).
type Combat struct {
	Type   string `json:"type"`
	Source uint64 `json:"source"`
	Cible  uint64 `json:"cible"`
	Degats int    `json:"degats"`
	Mort   bool   `json:"mort,omitempty"`  // la cible est tombée
	Soin   int    `json:"soin,omitempty"`  // vie rendue (sort de soin)
	Icone  string `json:"icone,omitempty"` // sort lancé (projectile)
}

// SortLance : le sort a été lancé ; le client affiche la recharge.
type SortLance struct {
	Type     string  `json:"type"`
	Sort     string  `json:"sort"`
	Recharge float64 `json:"recharge_s"`
}

// Echange : état de l'échange en cours (ou d'une demande).
type Echange struct {
	Type   string `json:"type"`
	Etat   string `json:"etat"` // demande (reçue), attente (envoyée), ouvert, ferme
	Autre  Partie `json:"autre"`
	Mien   Offre  `json:"mien"`
	Sien   Offre  `json:"sien"`
	Raison string `json:"raison,omitempty"` // fermé : pourquoi
}

// Partie : l'autre joueur d'un échange.
type Partie struct {
	ID  uint64 `json:"id"`
	Nom string `json:"nom"`
}

// Offre : ce qu'un joueur met dans l'échange.
type Offre struct {
	Objets []Pile `json:"objets"`
	Argent int    `json:"argent"`
	Valide bool   `json:"valide"`
}

// Boutique : étal ouvert par le joueur (le sien ou celui d'un autre).
type Boutique struct {
	Type     string    `json:"type"`
	Cible    string    `json:"cible"`
	Nom      string    `json:"nom"`
	Vendeur  string    `json:"vendeur"`
	Gerant   bool      `json:"gerant"` // c'est le sien : il le gère
	Articles []Article `json:"articles"`
}

// Article : objets en vente sur un étal.
type Article struct {
	Objet    string `json:"objet"`
	Quantite int    `json:"quantite"`
	Prix     int    `json:"prix"` // à l'unité
	Ref      uint64 `json:"ref,omitempty"`
}

// BoutiqueFermee : l'étal n'est plus ouvert (fermé, ou trop loin).
type BoutiqueFermee struct {
	Type string `json:"type"`
}

// Parole : un message de discussion.
type Parole struct {
	Type  string `json:"type"`
	Canal string `json:"canal"` // local, monde, groupe, guilde, prive, systeme
	De    string `json:"de"`
	DeID  uint64 `json:"de_id,omitempty"`
	A     string `json:"a,omitempty"` // privé : destinataire
	Texte string `json:"texte"`
}

// Invitation : invitation reçue (groupe ou guilde), à accepter ou refuser
// par le message « groupe » / « guilde » (operation accepter, refuser).
type Invitation struct {
	Type   string `json:"type"`
	Genre  string `json:"genre"` // groupe ou guilde
	De     string `json:"de"`
	Guilde string `json:"guilde,omitempty"`
}

// EtatGroupe (« groupe ») : le groupe du joueur (Membres vide : aucun).
type EtatGroupe struct {
	Type    string         `json:"type"`
	Chef    uint64         `json:"chef"`
	Membres []MembreGroupe `json:"membres"`
}

// MembreGroupe : un membre du groupe.
type MembreGroupe struct {
	ID     uint64 `json:"id"`
	Nom    string `json:"nom"`
	Vie    int    `json:"vie"`
	VieMax int    `json:"vie_max"`
	Carte  string `json:"carte"`
}

// EtatGuilde (« guilde ») : la guilde du joueur (Nom vide : aucune).
type EtatGuilde struct {
	Type    string         `json:"type"`
	Nom     string         `json:"nom"`
	Rang    string         `json:"rang"`
	Jour    int64          `json:"jour"` // fondation
	Membres []MembreGuilde `json:"membres"`
	Cout    int            `json:"cout"` // prix de fondation (pour l'affichage)
}

// MembreGuilde : un membre de la guilde.
type MembreGuilde struct {
	ID      uint64 `json:"id"`
	Nom     string `json:"nom"`
	Rang    string `json:"rang"` // chef, officier, membre
	EnLigne bool   `json:"en_ligne"`
}

// EnLigne : personnages en jeu (pour inviter ou écrire en privé).
type EnLigne struct {
	Type    string   `json:"type"`
	Joueurs []Partie `json:"joueurs"`
}
