package core

import "github.com/CaptainGrosCHEH/MoteurRP2D/internal/ecs"

// Types de propriété.
const (
	PropHouse    = "maison"
	PropFarmland = "terrain_agricole"
	PropBuilding = "terrain_constructible"
)

// PropertyTypes : types de propriété reconnus.
var PropertyTypes = []string{PropHouse, PropFarmland, PropBuilding}

// Propriete : un bien immobilier dessiné dans Tiled (objet « propriete »).
// Une entité par bien, créée au démarrage.
type Propriete struct {
	Carte     string `json:"carte"`
	Objet     int    `json:"objet"` // numéro de l'objet Tiled (la zone)
	Nom       string `json:"nom"`
	Type      string `json:"type"`
	Interieur string `json:"interieur,omitempty"` // carte intérieure (maison)
}

// Titre : qui possède et qui loue le bien. 0 = la commune (le monde).
type Titre struct {
	Proprietaire ecs.EntityID `json:"proprietaire"`
	Locataire    ecs.EntityID `json:"locataire"`
	Prix         int          `json:"prix"`                   // prix de vente (0 : pas à vendre)
	Loyer        int          `json:"loyer"`                  // par jour de jeu (0 : pas à louer)
	PayeJusquau  int64        `json:"paye_jusquau,omitempty"` // dernier jour de jeu payé par le locataire
	// OffreLocation : le propriétaire (joueur) propose le bien à la location,
	// au loyer Loyer, chez le notaire.
	OffreLocation bool `json:"offre_location,omitempty"`
	// Conditions d'une offre de location d'un joueur : durée en jours (0 :
	// sans durée) et caution versée à la signature.
	DureeBail int `json:"duree_bail,omitempty"`
	Caution   int `json:"caution,omitempty"`
	// Bail en cours : dernier jour inclus (0 : sans durée) et caution
	// déposée chez le notaire.
	FinBail       int64 `json:"fin_bail,omitempty"`
	CautionVersee int   `json:"caution_versee,omitempty"`
	// OffreVente : prix demandé par le propriétaire (joueur) chez le
	// notaire ; AcheteurReserve : seul ce joueur peut acheter (0 : tous).
	OffreVente      int          `json:"offre_vente,omitempty"`
	AcheteurReserve ecs.EntityID `json:"acheteur_reserve,omitempty"`
}

// Types d'actes.
const (
	DocDeed     = "acte_propriete"
	DocLease    = "bail"
	DocIdentity = "identite"
	DocPermit   = "permis"
)

// Statuts d'un acte au registre.
const (
	DocInForce   = "en vigueur"
	DocReplaced  = "remplacé"
	DocCancelled = "résilié"
)

// Document : un acte officiel au registre. Son numéro est l'identifiant de
// l'entité (unique, jamais réutilisé). C'est le registre qui fait foi : la
// copie papier (objet du sac) n'en est qu'une référence.
type Document struct {
	Type            string       `json:"type"` // acte_propriete ou bail
	Propriete       ecs.EntityID `json:"propriete"`
	ProprieteNom    string       `json:"propriete_nom"`
	Proprietaire    ecs.EntityID `json:"proprietaire"` // 0 = la commune
	ProprietaireNom string       `json:"proprietaire_nom"`
	Locataire       ecs.EntityID `json:"locataire,omitempty"`
	LocataireNom    string       `json:"locataire_nom,omitempty"`
	Prix            int          `json:"prix,omitempty"`
	Loyer           int          `json:"loyer,omitempty"`
	Emetteur        string       `json:"emetteur"` // notaire qui l'a établi
	Jour            int64        `json:"jour"`     // jour de jeu de l'établissement
	Statut          string       `json:"statut"`
	FinJour         int64        `json:"fin_jour,omitempty"`
	VendeurNom      string       `json:"vendeur_nom,omitempty"` // vente entre joueurs
	FinPrevue       int64        `json:"fin_prevue,omitempty"`  // bail : dernier jour inclus (0 : sans durée)
	Caution         int          `json:"caution,omitempty"`
	Motif           string       `json:"motif,omitempty"` // raison de la fin
	// Papiers (pièce d'identité, permis) : titulaire, permis délivré
	// (« module.id ») et dernier jour de validité (0 : sans limite).
	Titulaire    ecs.EntityID `json:"titulaire,omitempty"`
	TitulaireNom string       `json:"titulaire_nom,omitempty"`
	Permis       string       `json:"permis,omitempty"`
	PermisNom    string       `json:"permis_nom,omitempty"`
	Expire       int64        `json:"expire,omitempty"`
}

// ValidOn indique si un papier (ou un acte) est en vigueur ce jour-là.
func (d *Document) ValidOn(day int64) bool {
	return d.Statut == DocInForce && (d.Expire == 0 || day <= d.Expire)
}

// PNJService : PNJ qui rend un service (notaire…), créé depuis un objet
// « apparition_pnj » des cartes.
type PNJService struct {
	Role  string `json:"role"` // notaire
	Carte string `json:"carte"`
	Objet int    `json:"objet"` // numéro de l'objet Tiled d'apparition
}

// ObjetPose : un objet posé dans le monde, sur une propriété (meuble,
// clôture, cabane…). Il a aussi une position, un nom et une apparence.
type ObjetPose struct {
	Objet     string       `json:"objet"`     // identifiant de l'objet
	PosePar   ecs.EntityID `json:"pose_par"`  // personnage qui l'a posé
	Propriete ecs.EntityID `json:"propriete"` // bien où il est posé
}

// Ressource : état d'une ressource de carte (objet Tiled « ressource »),
// créé à la première récolte.
type Ressource struct {
	Carte     string `json:"carte"`
	Objet     int    `json:"objet"`
	Stock     int    `json:"stock"`                // récoltes restantes
	RepousseA int64  `json:"repousse_a,omitempty"` // temps de jeu (ms) où le stock revient, si épuisée
}

// Culture : une plante semée sur un terrain agricole.
type Culture struct {
	Plante     string       `json:"plante"` // identifiant de la culture (« ferme.carotte »)
	Propriete  ecs.EntityID `json:"propriete"`
	SemePar    ecs.EntityID `json:"seme_par"`
	Croissance float64      `json:"croissance"`          // heures de jeu de croissance
	ArroseeA   int64        `json:"arrosee_a,omitempty"` // temps de jeu (ms) du dernier arrosage
}

// Animal : un animal d'élevage installé sur un terrain agricole.
type Animal struct {
	Espece      string       `json:"espece"` // identifiant de l'animal (« ferme.poule »)
	Propriete   ecs.EntityID `json:"propriete"`
	InstallePar ecs.EntityID `json:"installe_par"`
	NourriA     int64        `json:"nourri_a,omitempty"` // temps de jeu (ms) du dernier repas
	Progression float64      `json:"progression"`        // heures (nourri) vers la prochaine production
	Pret        int          `json:"pret"`               // production à collecter
	Pause       float64      `json:"pause,omitempty"`    // secondes avant le prochain pas
	Hasard      uint64       `json:"hasard"`             // générateur pseudo-aléatoire (promenade)
}

// Monstre : une créature d'une zone_monstres.
type Monstre struct {
	Espece   string       `json:"espece"` // identifiant du monstre (« bestiaire.loup »)
	Carte    string       `json:"carte"`
	Zone     int          `json:"zone"`               // numéro de l'objet Tiled zone_monstres
	Cible    ecs.EntityID `json:"cible,omitempty"`    // personnage poursuivi
	Recharge float64      `json:"recharge,omitempty"` // secondes avant le prochain coup
	Pause    float64      `json:"pause,omitempty"`    // secondes avant le prochain pas (promenade)
	Chemin   float64      `json:"chemin,omitempty"`   // secondes avant de recalculer la poursuite
	Niveau   int          `json:"niveau,omitempty"`   // niveau affiché (définition du monstre)
	Hasard   uint64       `json:"hasard"`
}

// Guilde : une guilde de joueurs (entité à part).
type Guilde struct {
	Nom  string `json:"nom"`
	Jour int64  `json:"jour"` // jour de fondation
}

// Rangs dans une guilde.
const (
	RankLeader  = "chef"
	RankOfficer = "officier"
	RankMember  = "membre"
)

// Membre : appartenance d'un personnage à une guilde.
type Membre struct {
	Guilde ecs.EntityID `json:"guilde"`
	Rang   string       `json:"rang"`
}

// Muet : le personnage ne peut plus parler jusqu'à cette date (temps réel,
// secondes Unix).
type Muet struct {
	Jusqua int64  `json:"jusqua"`
	Motif  string `json:"motif,omitempty"`
	Par    string `json:"par,omitempty"`
}

// PNJ : un personnage non joueur nommé (défini par un module), apparu à un
// objet « apparition_pnj ».
type PNJ struct {
	Def      string  `json:"def"` // identifiant (« village.forgeron »)
	Carte    string  `json:"carte"`
	Objet    int     `json:"objet"`              // objet Tiled d'apparition
	Plage    int     `json:"plage"`              // plage d'emploi du temps en cours (-1 : aucune)
	Etape    int     `json:"etape,omitempty"`    // patrouille : lieu visé
	Pause    float64 `json:"pause,omitempty"`    // secondes avant le prochain déplacement
	Replique float64 `json:"replique,omitempty"` // secondes avant de pouvoir reparler
	// Besoins : niveau (0 à 100) de chaque besoin ; Besoin : celui qu'il
	// est parti combler ; BesoinFin : temps de jeu (ms) où il sera comblé
	// (0 : pas encore arrivé au lieu).
	Besoins   map[string]float64 `json:"besoins,omitempty"`
	Besoin    string             `json:"besoin,omitempty"`
	BesoinFin int64              `json:"besoin_fin,omitempty"`
}

// Exploits : compteurs d'un personnage (classements du site).
type Exploits struct {
	MonstresTues    int `json:"monstres_tues,omitempty"`
	Defaites        int `json:"defaites,omitempty"`
	ObjetsFabriques int `json:"objets_fabriques,omitempty"`
	Recoltes        int `json:"recoltes,omitempty"`
	SortsLances     int `json:"sorts_lances,omitempty"`
	VictoiresJcJ    int `json:"victoires_jcj,omitempty"`
}

// Niveau : niveau d'un personnage et expérience accumulée vers le suivant.
type Niveau struct {
	Valeur int `json:"valeur"`
	XP     int `json:"xp,omitempty"`
}

// AuSol : une pile d'objets posée par terre (jetée, butin qui ne tenait
// pas dans le sac) ; elle disparaît à Expire (temps de jeu, ms).
type AuSol struct {
	Pile   Pile  `json:"pile"`
	Expire int64 `json:"expire"`
}
