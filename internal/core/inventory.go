package core

import "github.com/CaptainGrosCHEH/MoteurRP2D/internal/ecs"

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
	// Banque : compte d'un personnage (Titulaire) ou coffre d'une guilde
	// (Guilde), ouvert à n'importe quelle banque ; il garde aussi de
	// l'argent (core.Bourse).
	Banque    bool         `json:"banque,omitempty"`
	Titulaire ecs.EntityID `json:"titulaire,omitempty"`
	Guilde    ecs.EntityID `json:"guilde,omitempty"`
	// Rempli : temps de jeu (ms) du dernier remplissage (coffre personnel).
	Rempli int64 `json:"rempli,omitempty"`
}

// Emplacements d'équipement reconnus.
var EquipmentSlots = []string{"tete", "cou", "torse", "mains", "jambes", "pieds", "main_droite", "main_gauche", "anneau"}

// Bourse : argent d'une entité (en pièces). Ne se modifie que par le grand
// livre (package economy).
type Bourse struct {
	Solde int `json:"solde"`
}

// Vie : points de vie d'un personnage (le maximum vient de la
// caractéristique vie_max).
type Vie struct {
	Points float64 `json:"points"`
	Max    float64 `json:"max,omitempty"` // maximum actuel (recalculé), pour l'affichage
}

// Mana : énergie magique d'un personnage (maximum : caractéristique
// mana_max).
type Mana struct {
	Points float64 `json:"points"`
	Max    float64 `json:"max,omitempty"`
}

// Grimoire : sorts connus, dans l'ordre où ils ont été appris (ordre de la
// barre de sorts).
type Grimoire struct {
	Sorts []string `json:"sorts,omitempty"`
}

// Effets : effets temporaires actifs (potion, poison…).
type Effets struct {
	Actifs []EffetActif `json:"actifs,omitempty"`
}

// EffetActif : un effet et le temps de jeu (ms) où il prend fin.
type EffetActif struct {
	ID  string `json:"id"`
	Fin int64  `json:"fin"`
}

// Recharges : objets qu'on ne peut pas encore réutiliser, par identifiant,
// avec le temps de jeu (ms) où ils redeviennent utilisables.
type Recharges struct {
	Fin map[string]int64 `json:"fin,omitempty"`
}

// Boutique : un étal posé par un joueur, avec ses articles en vente. Le
// vendeur est celui qui l'a posé (core.ObjetPose.PosePar).
type Boutique struct {
	Articles []Article `json:"articles,omitempty"`
}

// Article : objets en vente et prix à l'unité.
type Article struct {
	Objet    string `json:"objet"`
	Quantite int    `json:"quantite"`
	Prix     int    `json:"prix"`
	Ref      uint64 `json:"ref,omitempty"`
}
