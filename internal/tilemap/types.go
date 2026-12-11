package tilemap

import (
	"encoding/json"
	"fmt"
	"slices"
)

// Ce fichier est la source unique des types personnalisés Tiled. Le fichier
// projet Tiled (monde/moteurrp2d.tiled-project) en est généré par
// « moteurrp2d -projet-tiled » ; un test vérifie qu'ils restent identiques.

// Classes d'objets reconnues.
const (
	ClassDoor     = "porte"
	ClassPoint    = "point"
	ClassZone     = "zone"
	ClassObstacle = "obstacle"
	ClassChest    = "coffre"
	ClassNPCSpawn = "apparition_pnj"
	ClassEvent    = "evenement"
	ClassProperty = "propriete"
	ClassResource = "ressource"
	ClassStation  = "poste"
	ClassMonsters = "zone_monstres"
	ClassPvP      = "zone_jcj"
	ClassBank     = "banque"
)

// Classe de calque de tuiles : toute tuile posée sur un tel calque bloque.
const LayerClassCollisions = "collisions"

// Propriété booléenne d'une tuile de tileset : la tuile bloque le passage.
const TilePropBlocking = "bloquant"

// Member est un champ d'une classe personnalisée.
type Member struct {
	Name     string
	Type     string // string, int, float, bool
	Enum     string // nom d'un type énuméré (Type vaut alors "string")
	Default  any
	Required bool // une valeur non vide est obligatoire
	Help     string
}

// ClassDef décrit une classe d'objet Tiled.
type ClassDef struct {
	Name string
	// NameRequired : le nom de l'objet (champ « Nom » de Tiled) est
	// obligatoire et unique dans la carte pour cette classe.
	NameRequired bool
	Color        string // couleur d'affichage dans Tiled (#AARRGGBB)
	Members      []Member
	Help         string
}

// EnumDef décrit un type énuméré.
type EnumDef struct {
	Name   string
	Values []string
}

// Enums : types énumérés.
var Enums = []EnumDef{
	{Name: "declencheur", Values: []string{"action", "contact", "automatique"}},
	{Name: "type_propriete", Values: []string{"maison", "terrain_agricole", "terrain_constructible"}},
}

// Classes : classes d'objets, dans l'ordre du fichier projet.
var Classes = []ClassDef{
	{
		Name: ClassDoor, Color: "#ffd08020",
		Help: "Passage vers un point d'une autre carte (ou de la même).",
		Members: []Member{
			{Name: "carte_cible", Type: "string", Default: "", Required: true, Help: "nom du fichier de la carte, sans .tmj"},
			{Name: "point_cible", Type: "string", Default: "", Required: true, Help: "nom d'un objet « point » de la carte cible"},
			{Name: "niveau_min", Type: "int", Default: 0, Help: "niveau du personnage requis pour passer (entrée de donjon)"},
			{Name: "permis", Type: "string", Default: "", Help: "permis exigé pour passer (« module.id », ou identite pour la pièce d'identité) ; vide : aucun"},
		},
	},
	{
		Name: ClassPoint, NameRequired: true, Color: "#ff2080ff",
		Help: "Point nommé : arrivée d'une porte, point de départ…",
	},
	{
		Name: ClassZone, NameRequired: true, Color: "#4000a000",
		Help: "Zone nommée (rectangle, ellipse ou polygone).",
	},
	{
		Name: ClassObstacle, Color: "#80ff0000",
		Help: "Cases infranchissables, en plus des tuiles « bloquant ».",
	},
	{
		Name: ClassChest, NameRequired: true, Color: "#ffa06000",
		Help: "Coffre ; son nom sert d'identifiant.",
		Members: []Member{
			{Name: "personnel", Type: "bool", Default: false, Help: "chaque personnage a son propre exemplaire du coffre, rempli de « contenu » (trésor de donjon)"},
			{Name: "reappro_heures", Type: "int", Default: 0, Help: "coffre personnel : heures de jeu avant qu'il se remplisse de nouveau (0 : une seule fois)"},
			{Name: "verrouille", Type: "bool", Default: false},
			{Name: "cle", Type: "string", Default: "", Help: "tag d'objet qui ouvre le coffre verrouillé, par exemple cle:maison"},
			{Name: "contenu", Type: "string", Default: "", Help: "contenu de départ, par exemple base.pomme:3, base.pain"},
		},
	},
	{
		Name: ClassNPCSpawn, Color: "#ffff00ff",
		Help: "Apparition de PNJ.",
		Members: []Member{
			{Name: "pnj", Type: "string", Default: "", Required: true, Help: "villageois, notaire, ou PNJ nommé d'un module (« module.id », pnj.json)"},
			{Name: "nombre", Type: "int", Default: 1},
			{Name: "rayon", Type: "int", Default: 0, Help: "rayon d'apparition, en cases"},
		},
	},
	{
		Name: ClassEvent, Color: "#ff00c0c0",
		Help: "Lance un événement de monde/evenements (voir docs/EVENEMENTS.md).",
		Members: []Member{
			{Name: "declencheur", Type: "string", Enum: "declencheur", Default: "action"},
			{Name: "script", Type: "string", Default: "", Required: true, Help: "nom d'un fichier de monde/evenements, sans .json"},
			{Name: "une_fois", Type: "bool", Default: false},
		},
	},
	{
		Name: ClassProperty, NameRequired: true, Color: "#40ffd700",
		Help: "Bien immobilier : maison, terrain agricole ou terrain constructible.",
		Members: []Member{
			{Name: "type", Type: "string", Enum: "type_propriete", Default: "terrain_constructible"},
			{Name: "prix", Type: "int", Default: 0, Help: "prix d'achat à la commune (0 : pas à vendre)"},
			{Name: "loyer", Type: "int", Default: 0, Help: "loyer par jour de jeu (0 : pas à louer)"},
			{Name: "carte_interieure", Type: "string", Default: "", Help: "maison : carte de l'intérieur (toute la carte fait partie du bien)"},
		},
	},
	{
		Name: ClassResource, NameRequired: true, Color: "#ff8b5a2b",
		Help: "Ressource à récolter : arbre, filon, coin de pêche…",
		Members: []Member{
			{Name: "produit", Type: "string", Default: "", Required: true, Help: "objet obtenu, par exemple artisanat.bois"},
			{Name: "quantite", Type: "int", Default: 1, Help: "nombre obtenu à chaque récolte"},
			{Name: "outil", Type: "string", Default: "", Help: "tag de l'outil nécessaire (sac ou équipement), par exemple outil:hache ; vide : à la main"},
			{Name: "permis", Type: "string", Default: "", Help: "permis exigé pour récolter (« module.id ») ; vide : aucun"},
			{Name: "stock", Type: "int", Default: 3, Help: "récoltes possibles avant épuisement"},
			{Name: "repousse_heures", Type: "int", Default: 24, Help: "heures de jeu pour se reconstituer une fois épuisée"},
			{Name: "action", Type: "string", Default: "Récolter", Help: "verbe du bouton : Couper, Miner, Pêcher…"},
			{Name: "icone", Type: "string", Default: "", Help: "emoji affiché sur la carte (facultatif)"},
			{Name: "icone_epuisee", Type: "string", Default: "", Help: "emoji affiché quand la ressource est épuisée (souche, pierre brisée…), facultatif"},
			{Name: "bloquant", Type: "bool", Default: false, Help: "la ressource bloque le passage ; épuisée et masquée, la case devient franchissable (arbre abattu)"},
			{Name: "masquer_epuisee", Type: "bool", Default: true, Help: "épuisée : cacher l'icône et le décor sous l'objet (l'arbre disparaît) ; avec « bloquant », la case devient franchissable"},
		},
	},
	{
		Name: ClassMonsters, NameRequired: true, Color: "#ffc0392b",
		Help: "Zone où vivent des monstres (rectangle) : ils y apparaissent, s'y promènent et ne s'en éloignent guère",
		Members: []Member{
			{Name: "monstre", Type: "string", Default: "", Required: true, Help: "identifiant du monstre, par exemple bestiaire.loup"},
			{Name: "nombre", Type: "int", Default: 3, Help: "nombre de monstres vivants dans la zone"},
			{Name: "reapparition_minutes", Type: "int", Default: 30, Help: "minutes de jeu avant qu'un monstre abattu soit remplacé"},
		},
	},
	{
		Name: ClassBank, NameRequired: true, Color: "#ffd4a017",
		Help: "Guichet de banque : compte personnel et coffres de guilde, les mêmes à toutes les banques",
		Members: []Member{
			{Name: "icone", Type: "string", Default: "🏦", Help: "emoji affiché sur la carte"},
		},
	},
	{
		Name: ClassPvP, Color: "#ffe0115f",
		Help:    "Zone de combat entre joueurs (rectangle), quand combat.jcj vaut « zones » : arène, terres sauvages…",
		Members: []Member{},
	},
	{
		Name: ClassStation, NameRequired: true, Color: "#ff6a5acd",
		Help: "Poste de travail public (établi communal, four…) pour les recettes qui en demandent un",
		Members: []Member{
			{Name: "tag", Type: "string", Default: "", Required: true, Help: "tag de poste fourni, par exemple poste:etabli"},
			{Name: "icone", Type: "string", Default: "", Help: "emoji affiché sur la carte (facultatif)"},
		},
	},
}

// ClassByName renvoie la définition d'une classe.
func ClassByName(name string) (ClassDef, bool) {
	i := slices.IndexFunc(Classes, func(c ClassDef) bool { return c.Name == name })
	if i < 0 {
		return ClassDef{}, false
	}
	return Classes[i], true
}

func enumByName(name string) (EnumDef, bool) {
	i := slices.IndexFunc(Enums, func(e EnumDef) bool { return e.Name == name })
	if i < 0 {
		return EnumDef{}, false
	}
	return Enums[i], true
}

// ProjectFile génère le contenu du fichier projet Tiled.
func ProjectFile() ([]byte, error) {
	type jsonMember struct {
		Name         string `json:"name"`
		PropertyType string `json:"propertyType,omitempty"`
		Type         string `json:"type"`
		Value        any    `json:"value"`
	}
	type jsonType struct {
		Color         string       `json:"color,omitempty"`
		DrawFill      *bool        `json:"drawFill,omitempty"`
		ID            int          `json:"id"`
		Members       []jsonMember `json:"members,omitempty"`
		Name          string       `json:"name"`
		StorageType   string       `json:"storageType,omitempty"`
		Type          string       `json:"type"`
		UseAs         []string     `json:"useAs,omitempty"`
		Values        []string     `json:"values,omitempty"`
		ValuesAsFlags *bool        `json:"valuesAsFlags,omitempty"`
	}
	var types []jsonType
	id := 1
	no, yes := false, true
	for _, e := range Enums {
		types = append(types, jsonType{ID: id, Name: e.Name, StorageType: "string", Type: "enum",
			Values: e.Values, ValuesAsFlags: &no})
		id++
	}
	for _, c := range Classes {
		members := []jsonMember{}
		for _, m := range c.Members {
			members = append(members, jsonMember{Name: m.Name, PropertyType: m.Enum, Type: m.Type, Value: m.Default})
		}
		types = append(types, jsonType{Color: c.Color, DrawFill: &yes, ID: id, Members: members,
			Name: c.Name, Type: "class", UseAs: []string{"object"}})
		id++
	}
	project := map[string]any{
		"automappingRulesFile": "",
		"commands":             []any{},
		"extensionsPath":       "extensions",
		"folders":              []string{"."},
		"propertyTypes":        types,
	}
	b, err := json.MarshalIndent(project, "", "    ")
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}

// applyClass complète les propriétés d'un objet avec les valeurs par
// défaut de sa classe et vérifie leurs types.
func applyClass(def ClassDef, props map[string]any) error {
	for _, m := range def.Members {
		v, ok := props[m.Name]
		if !ok {
			props[m.Name] = m.Default
			v = m.Default
		}
		switch m.Type {
		case "string":
			s, ok := v.(string)
			if !ok {
				return fmt.Errorf("propriété %q : texte attendu", m.Name)
			}
			if m.Required && s == "" {
				return fmt.Errorf("propriété %q obligatoire", m.Name)
			}
			if m.Enum != "" {
				e, _ := enumByName(m.Enum)
				if !slices.Contains(e.Values, s) {
					return fmt.Errorf("propriété %q : %q n'est pas une valeur permise %v", m.Name, s, e.Values)
				}
			}
		case "int":
			if _, ok := v.(int); !ok {
				return fmt.Errorf("propriété %q : entier attendu", m.Name)
			}
		case "float":
			if _, ok := v.(float64); !ok {
				return fmt.Errorf("propriété %q : nombre attendu", m.Name)
			}
		case "bool":
			if _, ok := v.(bool); !ok {
				return fmt.Errorf("propriété %q : case à cocher attendue", m.Name)
			}
		}
	}
	return nil
}

// EnumValues renvoie les valeurs d'un type énuméré.
func EnumValues(name string) []string {
	e, _ := enumByName(name)
	return e.Values
}
