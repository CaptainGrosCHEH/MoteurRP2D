// Package protocol décrit les messages échangés entre le serveur et les
// joueurs (humains ou bots) sur le WebSocket de jeu. Un message est un objet
// JSON dont le champ « type » indique la nature. La description lisible est
// dans docs/PROTOCOLE.md ; ce fichier fait foi.
package protocol

// Version est incrémentée à chaque changement incompatible.
const Version = 3

// Types de messages du client vers le serveur.
const (
	TypeConnexion         = "connexion"
	TypeChoisirPersonnage = "choisir_personnage"
	TypeCreerPersonnage   = "creer_personnage"
	TypeChangerPersonnage = "changer_personnage"
	TypeAction            = "action"
	TypeDialogueSuite     = "dialogue_suite"
	TypeDeplacer          = "deplacer"
	TypeMarcher           = "marcher"
	TypePing              = "ping"
)

// Types de messages du serveur vers le client.
const (
	TypeCompte       = "compte"
	TypeBienvenue    = "bienvenue"
	TypeCarte        = "carte"
	TypeEtat         = "etat"
	TypeErreur       = "erreur"
	TypeActions      = "actions"
	TypeDialogue     = "dialogue"
	TypeFinDialogue  = "fin_dialogue"
	TypeNotification = "notification"
	TypePong         = "pong"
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
	Lumiere float64 `json:"lumiere"` // 0 (nuit) à 1 (jour)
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
