# MoteurRP2D

Moteur de jeu de rôle 2D multijoueur, jouable dans le navigateur, avec un monde persistant
qui vit en continu (temps, nature, PNJ, économie) et un gameplay entièrement modulaire.

- Serveur : Go
- Modules : JSON + Lua
- Client : Phaser (navigateur)
- Cartes : Tiled

Voir [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) pour l'architecture complète, les règles
de conception et l'avancement.

## Compiler et lancer

Il faut **Go 1.26** ou plus récent (avec un Go plus ancien, `go` télécharge lui-même la
bonne version). Aucun compilateur C n'est nécessaire.

```sh
go build -o moteurrp2d ./cmd/moteurrp2d
cp config.exemple.json config.json   # facultatif : sans fichier, valeurs par défaut
./moteurrp2d                          # Ctrl+C pour arrêter (sauvegarde finale)
./moteurrp2d -etat                    # affiche le monde sauvegardé, même serveur lancé
./moteurrp2d -verifier-cartes         # vérifie les cartes Tiled
./moteurrp2d -config autre.json       # autre fichier de configuration
```

Exécutable statique pour le LXC Proxmox :

```sh
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "-s -w -X main.Version=0.1.0" -o moteurrp2d ./cmd/moteurrp2d
```

Un exemple d'unité systemd est fourni dans [deploy/moteurrp2d.service](deploy/moteurrp2d.service).

## Tests

```sh
go test ./...          # tous les tests (≈ 5 s)
go test -short ./...   # sans le test de bout en bout de l'exécutable
```

## Configuration (`config.json`)

| Clé | Défaut | Rôle |
|---|---|---|
| `monde.ticks_par_seconde` | 10 | Fréquence de la simulation |
| `monde.echelle_temps` | 12 | Secondes de jeu par seconde réelle (12 : une journée = 2 h réelles ; 0 : temps figé) |
| `monde.heure_aube` / `heure_crepuscule` | 6 / 20 | Début de l'aube et du crépuscule |
| `monde.duree_transition_minutes` | 60 | Durée de l'aube et du crépuscule (minutes de jeu) |
| `monde.heure_depart` | 8 | Heure de jeu d'un monde neuf |
| `cartes.dossier` | `monde/cartes` | Cartes Tiled (.tmj) |
| `persistance.chemin` | `data/monde.db` | Fichier SQLite |
| `persistance.intervalle_sauvegarde_s` | 30 | Sauvegarde automatique (0 : seulement à l'arrêt) |
| `journal.niveau` | `info` | `debug`, `info`, `warn`, `error` |
| `journal.format` | `texte` | `texte` ou `json` |
| `journal.fichier` | vide | Fichier journal en plus de la sortie standard |
| `monde_de_test` | `true` | Peuple un monde neuf avec des villageois et des arbres de démonstration |

Une clé inconnue (faute de frappe) empêche le démarrage, avec un message clair.

## Cartes

Voir [docs/CARTES.md](docs/CARTES.md) pour dessiner les cartes dans Tiled.

## Organisation du code

```
cmd/moteurrp2d/          programme principal (démarrage, arrêt propre, -etat)
internal/clock/          horloge : tick fixe, temps accéléré, jour/nuit
internal/ecs/            entités, composants, instantanés
internal/sim/            boucle de simulation, systèmes, sauvegarde périodique
internal/tilemap/        cartes Tiled, types personnalisés, collisions, recherche de chemin
internal/core/           composants du cœur (position, trajet) et déplacement
internal/persistence/    interface de sauvegarde (+ sqlitestore/ pour SQLite)
internal/config/         fichier de configuration
internal/logging/        journaux
internal/testworld/      petit monde de démonstration (provisoire)
monde/                   cartes, tilesets et projet Tiled
deploy/                  exemple d'unité systemd
```
