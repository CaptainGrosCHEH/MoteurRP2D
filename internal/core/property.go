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
}

// ObjetPose : un objet posé dans le monde, sur une propriété (meuble,
// clôture, cabane…). Il a aussi une position, un nom et une apparence.
type ObjetPose struct {
	Objet     string       `json:"objet"`     // identifiant de l'objet
	PosePar   ecs.EntityID `json:"pose_par"`  // personnage qui l'a posé
	Propriete ecs.EntityID `json:"propriete"` // bien où il est posé
}
