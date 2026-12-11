# Dessiner les cartes avec Tiled

## Mise en place

1. Ouvrir **`monde/moteurrp2d.tiled-project`** dans Tiled (Fichier → Ouvrir un fichier ou un
   projet). Les types personnalisés (porte, point, zone…) apparaissent alors dans la liste
   « Classe » des objets.
2. Les cartes vont dans **`monde/cartes/`** (sous-dossiers permis), les tilesets dans
   **`monde/tilesets/`**.
3. Le **nom du fichier** est le nom de la carte (`village.tmj` → carte `village`). Il doit
   être unique.

## Réglages obligatoires d'une carte

- Format **JSON** : enregistrer en `.tmj` (les `.tmx` sont ignorés avec un avertissement).
- Orientation **orthogonale**, carte **non infinie**.
- Encodage des calques : CSV, ou Base64 sans compression, zlib ou gzip (pas zstd).
- Tilesets intégrés ou externes en `.tsj` ou `.tsx`.
- Pas d'objets tournés, pas de modèles d'objets (templates) pour l'instant.
- Propriété de carte facultative `interieur` (booléen, Carte → Propriétés de la carte) :
  la météo (pluie, neige, ralentissement) ne s'y applique pas et n'y est pas dessinée.

## Collisions

Trois moyens, cumulables :

- **Tuile bloquante** : dans le tileset, propriété booléenne **`bloquant`** cochée sur la
  tuile (eau, mur, arbre…). Elle bloque partout où elle est posée, sur n'importe quel
  calque.
- **Calque de collisions** : un calque de tuiles nommé **`collisions`** (ou de classe
  `collisions`). Toute tuile posée dessus bloque. On peut le masquer.
- **Objet `obstacle`** : un rectangle, une ellipse ou un polygone qui bloque les cases
  qu'il couvre.

Une case est couverte par un objet si **son centre** est dans la forme. Un point, ou un
objet plus petit qu'une case, couvre la case qui le contient.

## Types d'objets

Choisir la classe dans le champ **Classe** de l'objet. Les propriétés apparaissent
automatiquement ; celles qu'on ne modifie pas gardent leur valeur par défaut.

| Classe | Nom de l'objet | Propriétés | Rôle |
|---|---|---|---|
| `porte` | libre | `carte_cible`*, `point_cible`*, `niveau_min`, `permis` | Mène au point nommé de la carte cible, dès qu'on marche dessus. `niveau_min` : niveau du personnage requis pour passer (entrée de donjon). `permis` : permis exigé (`module.id`, ou `identite` pour la pièce d'identité), contrôlé par un garde. |
| `point` | **obligatoire, unique** | — | Arrivée d'une porte, point de départ… |
| `zone` | **obligatoire, unique** | — | Zone nommée (place, quartier…) |
| `obstacle` | libre | — | Cases infranchissables |
| `coffre` | **obligatoire, unique** (identifiant) | `verrouille`, `cle`, `contenu`, `personnel`, `reappro_heures` | Coffre que l'on ouvre pour prendre ou déposer des objets. `contenu` : contenu de départ, par exemple `base.pomme:3, base.pain`. Verrouillé : s'ouvre si le joueur a un objet portant le tag `cle` (par exemple `cle:maison`). `personnel` : chaque personnage a son propre exemplaire, rempli de `contenu`, et de nouveau toutes les `reappro_heures` heures de jeu (trésor de donjon). |
| `apparition_pnj` | libre (nom du PNJ pour un notaire) | `pnj`*, `nombre`, `rayon` | Fait apparaître des PNJ. `pnj` = `notaire` : le notaire de la commune (un seul, au point exact), qui gère les actes de propriété et les baux. `pnj` = `module.id` (par exemple `habitants.bertrand`) : un **PNJ nommé** déclaré dans le `pnj.json` d'un module (un seul, au point exact ; son emploi du temps l'emmène vers des `point` et des `zone` de la même carte). |
| `evenement` | libre (sert de libellé : « Examiner « panneau » ») | `declencheur` (action, contact, automatique), `script`*, `une_fois` | Lance l'événement `script` (voir [EVENEMENTS.md](EVENEMENTS.md)) |

| `ressource` | **obligatoire** (affiché dans le bouton) | `produit`*, `quantite`, `outil`, `permis`, `stock`, `repousse_heures`, `action`, `icone` | Ressource à récolter : arbre, filon, coin de pêche… Donne `quantite` × `produit` (par exemple `artisanat.bois`) à chaque récolte. `outil` : tag d'un objet à avoir dans le sac ou équipé (`outil:hache`), vide = à la main. `permis` : permis exigé pour récolter (`module.id`, coupe de bois réglementée…). Après `stock` récoltes, la ressource est épuisée pendant `repousse_heures` heures de jeu. `action` : verbe du bouton (Couper, Miner, Pêcher…). `icone` : emoji affiché sur la carte (facultatif, inutile si le décor montre déjà l'arbre). Une fois épuisée : `masquer_epuisee` (vrai par défaut) cache l'icône **et le décor** sous l'objet (l'arbre disparaît) ; avec `bloquant` (faux par défaut), la ressource bloque le passage tant qu'elle n'est pas épuisée et, épuisée et masquée, libère sa case même si la tuile dessous bloque (souche franchissable), `icone_epuisee` affiche une autre icône à la place (souche 🪵, pierre brisée…). Mettre `masquer_epuisee` à faux pour un étang. Peut couvrir plusieurs cases. |
| `zone_monstres` | **obligatoire** | `monstre`*, `nombre`, `reapparition_minutes` | Zone (rectangle) où vivent des monstres (`bestiaire.loup`…) : ils y apparaissent, s'y promènent, poursuivent les joueurs jusqu'à 4 cases au-delà, puis y reviennent. Un monstre abattu est remplacé après `reapparition_minutes` minutes de jeu. Gardez les zones à l'écart des lieux sûrs (place, notaire). |
| `zone_jcj` | Zone de combat entre joueurs (rectangle), quand `combat.jcj` vaut `zones` : on y est prévenu en entrant et en sortant. |
| `banque` | **obligatoire** | `icone` (🏦) | Guichet de banque : compte personnel (objets et argent) et coffre de la guilde, les mêmes à tous les guichets. |
| `poste` | **obligatoire** | `tag`*, `icone` | Poste de travail public (établi communal, four…) : les recettes qui demandent ce tag (`poste:etabli`) se fabriquent à une case au plus. Propose « Travailler », qui ouvre le panneau Artisanat sur les seules recettes de ce poste. Un établi posé par un joueur propose aussi « Travailler ». |
| `propriete` | **obligatoire, unique** (nom du bien) | `type`, `prix`, `loyer`, `carte_interieure` | Bien immobilier (rectangle, ellipse ou polygone). `type` : `maison`, `terrain_agricole` ou `terrain_constructible`. `prix` : prix d'achat à la commune (0 : pas à vendre) ; `loyer` : par jour de jeu (0 : pas à louer). Maison : `carte_interieure` obligatoire, toute cette carte fait partie du bien. |

\* obligatoire.

Une classe inconnue est ignorée avec un avertissement : on peut donc annoter librement.

## Propriétés

Dans le jeu, le contour et le nom des biens s'affichent sur la carte (doré : maison,
vert : terrain agricole, bleu : terrain constructible). Près d'un bien ou dedans, le
joueur peut le **consulter** ; le propriétaire ou le locataire peut y **poser** et
**ramasser** des objets.

L'**achat** et la **location** se font chez le **notaire** (PNJ placé par un objet
`apparition_pnj` dont `pnj` vaut `notaire`). Il établit les **actes de propriété** et
les **baux**, tenus dans le registre de la commune ; le joueur en reçoit une copie
papier qu'il peut lire. Chez lui, un propriétaire peut aussi **mettre son bien en
location** au loyer de son choix : un autre joueur le loue alors chez le notaire, et le
loyer est versé au propriétaire chaque nuit. Chacune des deux parties peut résilier le
bail chez le notaire. (Réglage `proprietes.via_notaire` à `false` : boutons « Acheter »
et « Louer » directement sur le bien, sans actes.) Ce qu'on peut
poser dépend du type (réglage `proprietes.tags_autorises`) :

| Type | Objets posables (tags, par défaut) |
|---|---|
| maison (sa carte intérieure) | `meuble`, `decoration` |
| terrain agricole | `agricole`, `cloture`, `decoration` |
| terrain constructible | `construction`, `cloture`, `decoration`, `meuble` |

`["*"]` autorise tous les objets posables. Les loyers sont prélevés chaque jour de jeu à
minuit ; un locataire qui ne peut plus payer perd la location, et ses objets posés
reviennent dans son sac.

## Modifier les objets depuis le jeu

Le **mode créateur** (rôle `createur` ou administrateurs, bouton 🏗️ ou touche K en jeu)
pose, déplace, modifie et supprime les objets `coffre`, `ressource`, `evenement`,
`apparition_pnj` (PNJ nommés `module.id`), `poste`, `point`, `zone`, `obstacle`,
`zone_monstres`, `zone_jcj`, `banque`, `porte` et `propriete`. Une porte doit mener à
un point existant (les points de la carte cible sont proposés) ; un point d'arrivée de
porte ne se supprime ni ne se renomme. Un bien posé est aussitôt à vendre ou à louer
(prix et loyer de la commune suivent la carte) ; un bien vendu ou loué ne se supprime
pas. Il
réécrit le fichier `.tmj` comme Tiled le ferait (le reste du fichier est inchangé) et
archive l'ancienne version dans `historique-cartes/`. Le mode **🖌️ Tuiles** peint
aussi les calques de tuiles ; il demande un format de calque **CSV** (celui par défaut)
ou Base64 **non compressé** (Carte → Propriétés de la carte → Format de calque de
tuiles). Fermez la carte dans Tiled
avant de l'éditer en jeu (sinon Tiled écrasera les changements en enregistrant), ou
rechargez-la ensuite dans Tiled.

## Vérifier ses cartes

```sh
./moteurrp2d -verifier-cartes
```

La commande liste toutes les erreurs d'un coup (propriété manquante, porte vers une carte
ou un point inexistant, nom en double…) avec la carte et le numéro de l'objet, puis un
résumé de chaque carte. Le serveur refuse de démarrer si une carte est invalide.

Pour l'instant, les cartes sont lues **au démarrage** : redémarrer le serveur après une
modification.

## Le fichier projet

`monde/moteurrp2d.tiled-project` est **généré** à partir du code (source unique). Ne pas
modifier les types dans Tiled : demander l'évolution dans le code, puis régénérer avec

```sh
./moteurrp2d -projet-tiled monde/moteurrp2d.tiled-project
```

## Tileset provisoire

`monde/tilesets/base.png` contient 8 tuiles très simples (herbe, chemin, eau, mur,
plancher, arbre, porte, toit) pour tester en attendant les graphismes LPC.
