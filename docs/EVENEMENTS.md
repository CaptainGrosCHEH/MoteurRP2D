# Écrire des événements

Un événement est une **liste de commandes** (comme dans RPG Maker), écrite en JSON dans
**`monde/evenements/<nom>.json`**. Le nom du fichier (sans `.json`) est le nom de
l'événement.

## Le déclencher

| Comment | Où |
|---|---|
| Le joueur clique sur « Examiner » (ou appuie sur E) près de l'objet | Objet Tiled `evenement`, `declencheur` = **action** |
| Le joueur entre dans une case de l'objet | Objet Tiled `evenement`, `declencheur` = **contact** |
| Le joueur arrive sur la carte (ou s'y connecte) | Objet Tiled `evenement`, `declencheur` = **automatique** |
| Le joueur parle à un PNJ | Composant `core.dialogue` du PNJ (posé par les modules) |

Dans Tiled, la propriété **`script`** de l'objet donne le nom de l'événement.
**`une_fois`** coché : l'événement ne se déclenche qu'une fois par personnage.

Les portes (`porte`) et les coffres (`coffre`) n'ont pas besoin d'événement : le serveur
sait les franchir et les ouvrir.

## Les commandes

Chaque commande est un objet avec **un seul** des champs suivants :

| Commande | Exemple | Effet |
|---|---|---|
| `message` | `{"message": "Bonjour !", "nom": "Garde"}` | Affiche un texte ; le joueur clique pour continuer. `nom` (facultatif) : qui parle. |
| `choix` | `{"choix": "Entrer ?", "options": [{"texte": "Oui", "commandes": [...]}, {"texte": "Non"}]}` | Pose une question (1 à 9 options) ; exécute les commandes de l'option choisie. |
| `si` | `{"si": {condition}, "alors": [...], "sinon": [...]}` | Exécute `alors` si la condition est vraie, sinon `sinon` (chacun facultatif). |
| `interrupteur` | `{"interrupteur": "porte_ouverte", "valeur": true}` | Fixe un interrupteur (oui / non ; `valeur` vaut vrai par défaut). |
| `variable` | `{"variable": "or", "ajouter": 10}` ou `{"variable": "or", "fixer": 0}` | Change une variable (nombre entier). |
| `saisie` | `{"saisie": {"texte": "Combien ?", "variable": "nombre", "min": 1, "max": 100}}` | Le joueur tape un nombre (entre `min` et `max`), rangé dans une variable du personnage (`{var:nombre}`). |
| `teleporter` | `{"teleporter": {"carte": "maison", "point": "entree"}}` | Envoie le joueur sur un point d'une carte. |
| `donner` | `{"donner": {"objet": "base.pomme", "quantite": 3}}` | Met des objets dans le sac (message si le sac est plein). |
| `retirer` | `{"retirer": {"objet": "base.cle_maison"}}` | Retire des objets du sac (seulement s'il y en a assez). |
| `payer` | `{"payer": {"montant": 15, "motif": "achat d'une chaise"}}` | Le personnage paie (l'argent sort de l'économie : puits). S'il n'a pas assez, un message s'affiche et **l'événement s'arrête** (rien n'est donné). |
| `recevoir` | `{"recevoir": {"montant": 50, "motif": "récompense"}}` | Le personnage reçoit de l'argent (création de monnaie). |
| `lua` | `{"lua": "accueil.visites", "args": {…}}` | Commande fournie par un module (voir [MODULES.md](MODULES.md)). |

## Les conditions

Une condition porte sur **un seul** critère :

```json
{"interrupteur": "porte_ouverte"}                 // vrai si l'interrupteur est oui
{"interrupteur": "porte_ouverte", "vaut": false}  // vrai s'il est non
{"variable": "or", "min": 10}                     // egal, min, max (bornes comprises)
{"periode": "nuit"}                               // nuit, aube, jour, crépuscule
{"saison": "hiver"}                               // printemps, ete, automne, hiver
{"meteo": "pluie"}                                // clair, nuageux, pluie, orage, brouillard, neige
{"objet": "base.pomme", "min": 3}                 // au moins 3 pommes dans le sac (min 1 par défaut)
{"tag": "cle:maison"}                             // un objet avec ce tag (sac ou équipement)
{"argent": 100}                                   // au moins 100 pièces
{"besoin": "faim", "min": 60}                     // besoin du PNJ à qui l'on parle (min, max)
{"permis": "bestiaire.chasse"}                    // permis en vigueur au registre ("identite" : pièce d'identité)
{"lua": "accueil.habitue", "args": {"min": 3}}    // condition fournie par un module
```

## Personnage ou monde

Interrupteurs et variables appartiennent **au personnage** par défaut. Avec
`"portee": "monde"`, ils sont **communs à tout le monde** (un pont réparé, une quête
collective…) :

```json
{"variable": "dons_temple", "ajouter": 1, "portee": "monde"}
{"si": {"interrupteur": "pont_repare", "portee": "monde"}, "alors": [...]}
```

Tout est sauvegardé avec le monde.

## Textes

Dans les messages, les choix et les noms :

| Champ | Remplacé par |
|---|---|
| `{joueur}` | nom du personnage |
| `{pnj}` | nom du PNJ à qui l'on parle |
| `{heure}`, `{jour}` | heure (« 14:05 ») et jour de jeu |
| `{var:nom}` | variable du personnage |
| `{monde:nom}` | variable du monde |

## Exemple complet

`monde/evenements/panneau_place.json` :

```json
{
  "commandes": [
    {"message": "« Bienvenue au village ! »", "nom": "Panneau"},
    {"variable": "lectures_panneau", "ajouter": 1},
    {"si": {"variable": "lectures_panneau", "min": 2},
     "alors": [{"message": "Vous avez lu ce panneau {var:lectures_panneau} fois, {joueur}."}]},
    {"choix": "Une flèche indique la maison du forgeron. Y aller ?", "options": [
      {"texte": "Oui, entrer", "commandes": [
        {"teleporter": {"carte": "maison", "point": "entree"}}
      ]},
      {"texte": "Non, rester sur la place"}
    ]}
  ]
}
```

Toutes les sommes payées et reçues sont inscrites au journal de la monnaie (avec le
motif) : `./moteurrp2d -transactions 30` affiche les 30 dernières.

## Écrire depuis le jeu

En mode créateur (administrateurs, touche K), le bouton **📜 Scripts** ouvre la
liste des événements ; on peut aussi taper un nouveau nom (minuscules, chiffres, `-`
et `_`), ou toucher « 📜 Écrire le script » dans le formulaire d'un objet
« Événement ». L'éditeur présente les commandes en **blocs** : ajouter, monter,
descendre, dupliquer, supprimer ; les choix et les si/alors/sinon s'imbriquent. Un
bouton **JSON** montre le texte du fichier.

- **▶ Essayer** lance l'événement (même non enregistré) sur votre personnage, pour de
  vrai : l'argent payé et les objets donnés le sont réellement.
- **💾 Enregistrer** vérifie l'événement comme au démarrage (une erreur bloque, les
  modules absents donnent des avertissements), écrit le fichier dans le dossier des
  événements (l'ancienne version part dans `historique-cartes/`) et le met en service
  aussitôt.
- En bas : où l'événement est utilisé (objets des cartes, dialogues des PNJ).

## Vérifier

```sh
./moteurrp2d -verifier-cartes
```

vérifie aussi les événements : commandes mal formées, faute de frappe dans un champ,
téléportation vers un point inexistant, objet Tiled dont le `script` n'existe pas…
Toutes les erreurs sont listées d'un coup. Les événements sont lus au démarrage du
serveur.

Plus tard, les modules pourront ajouter leurs propres commandes et conditions en Lua, et
un éditeur visuel écrira ces mêmes fichiers.
