package core

// Pile : un ou plusieurs exemplaires d'un même objet dans une case.
// Une case vide a un objet vide et une quantité nulle.
type Pile struct {
	Objet    string `json:"objet,omitempty"` // identifiant « module.objet »
	Quantite int    `json:"quantite,omitempty"`
	// Ref : pour un document (acte, bail), numéro de l'acte au registre.
	// Deux piles de références différentes ne se mélangent jamais.
	Ref uint64 `json:"ref,omitempty"`
}

// Vide indique si la case est vide.
func (p Pile) Vide() bool { return p.Objet == "" || p.Quantite <= 0 }

// Inventaire : cases numérotées (sac d'un personnage, contenu d'un coffre).
type Inventaire struct {
	Cases []Pile `json:"cases"`
}

// Equipement : objets portés, par emplacement (tete, torse, main_droite…).
type Equipement struct {
	Emplacements map[string]Pile `json:"emplacements,omitempty"`
}

// Conteneur : l'entité représente un coffre posé sur une carte (objet
// Tiled « coffre »). Elle est créée à la première ouverture, avec le contenu
// prévu dans Tiled.
type Conteneur struct {
	Carte string `json:"carte"`
	Objet int    `json:"objet"` // numéro de l'objet Tiled
	Nom   string `json:"nom"`
}

// Emplacements d'équipement reconnus.
var EquipmentSlots = []string{"tete", "cou", "torse", "mains", "jambes", "pieds", "main_droite", "main_gauche", "anneau"}

// Bourse : argent d'une entité (en pièces). Ne se modifie que par le grand
// livre (package economy).
type Bourse struct {
	Solde int `json:"solde"`
}
