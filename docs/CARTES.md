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
| `porte` | libre | `carte_cible`*, `point_cible`* | Mène au point nommé de la carte cible, dès qu'on marche dessus |
| `point` | **obligatoire, unique** | — | Arrivée d'une porte, point de départ… |
| `zone` | **obligatoire, unique** | — | Zone nommée (place, quartier…) |
| `obstacle` | libre | — | Cases infranchissables |
| `coffre` | **obligatoire, unique** (identifiant) | `verrouille`, `cle`, `contenu` | Coffre que l'on ouvre pour prendre ou déposer des objets. `contenu` : contenu de départ, par exemple `base.pomme:3, base.pain`. Verrouillé : s'ouvre si le joueur a un objet portant le tag `cle` (par exemple `cle:maison`). |
| `apparition_pnj` | libre | `pnj`*, `nombre`, `rayon` | Fait apparaître des PNJ |
| `evenement` | libre (sert de libellé : « Examiner « panneau » ») | `declencheur` (action, contact, automatique), `script`*, `une_fois` | Lance l'événement `script` (voir [EVENEMENTS.md](EVENEMENTS.md)) |

\* obligatoire.

Une classe inconnue est ignorée avec un avertissement : on peut donc annoter librement.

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
