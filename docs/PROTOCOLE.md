# Protocole de jeu — version 1

Un seul protocole pour tous les joueurs, humains (client web) ou bots : le serveur ne
fait pas la différence. Le code qui fait foi est `internal/protocol/protocol.go`.

## Transport

- WebSocket sur **`/ws`** (le même port que le client web).
- Un message = un objet JSON (message texte), avec un champ **`type`**.
- Taille maximale d'un message client : 4 Kio. Au-delà de 40 messages par seconde, le
  client est déconnecté.
- Le navigateur doit venir du même site (contrôle de l'origine).
- Un client qui ne lit pas assez vite (64 messages en attente) est déconnecté.

## Déroulement

1. Le client ouvre le WebSocket et envoie **`connexion`** dans les 20 secondes.
2. Le serveur répond **`bienvenue`** ou **`erreur`** (fatale, puis fermeture).
3. Le serveur envoie **`carte`** (puis à chaque changement de carte) et **`etat`** à
   chaque tick (10 fois par seconde par défaut).
4. Le client envoie **`deplacer`**, **`marcher`**, **`ping`** quand il veut.

Une seconde connexion au même compte remplace la première (qui reçoit une erreur
fatale). Quand le joueur se déconnecte, son personnage reste dans le monde mais devient
invisible ; il le retrouve à la connexion suivante.

## Client → serveur

| type | champs | effet |
|---|---|---|
| `connexion` | `nom`, `mot_de_passe` | Ouvre la session. Un nom libre crée le compte si l'inscription est libre. Nom : 3 à 20 caractères (lettres, chiffres, espace, `-`, `'`) ; mot de passe : 6 caractères au moins. |
| `deplacer` | `x`, `y` (case) | Aller à cette case par le plus court chemin. Ignoré si inaccessible. |
| `marcher` | `dx`, `dy` (-1, 0 ou 1) | Marcher dans cette direction, case par case ; `0, 0` = s'arrêter (au centre de la case). |
| `ping` | `n` | Le serveur répond `pong` avec le même `n`. |

## Serveur → client

| type | champs |
|---|---|
| `bienvenue` | `version_protocole`, `entite` (mon personnage), `nom`, `nouveau` (compte créé à l'instant) |
| `carte` | `nom`, `url` (carte au format Tiled JSON, tilesets intégrés, images sous `/monde/…`) |
| `etat` | `tick`, `heure` {`jour`, `heure`, `minute`, `periode`, `lumiere` 0→1}, `entites` [{`id`, `nom`, `sprite`, `variante`, `x`, `y`, `joueur`}] |
| `erreur` | `message`, `fatale` (le serveur ferme ensuite la connexion) |
| `pong` | `n` |

Les positions `x`, `y` sont en cases (le centre de la case 3 est 3,5). `etat` contient
toutes les entités visibles de la carte du joueur (pas des différences).

## Exemple

```
→ {"type":"connexion","nom":"Perceval","mot_de_passe":"graal123"}
← {"type":"bienvenue","version_protocole":1,"entite":6,"nom":"Perceval","nouveau":true}
← {"type":"carte","nom":"village","url":"/api/cartes/village"}
← {"type":"etat","tick":812,"heure":{"jour":1,"heure":8,"minute":2,"periode":"jour","lumiere":1},
   "entites":[{"id":6,"nom":"Perceval","sprite":"joueur","x":20.5,"y":15.5,"joueur":true}, …]}
→ {"type":"deplacer","x":24,"y":15}
```

## Routes HTTP

| Route | Contenu |
|---|---|
| `/` | Client web |
| `/ws` | WebSocket de jeu |
| `/api/cartes/{nom}` | Carte prête pour le client |
| `/monde/…` | Images des tilesets (dossier `cartes.ressources`) |
