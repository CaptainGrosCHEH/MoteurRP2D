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
                                      # puis ouvrir http://<adresse-du-serveur>:8080
./moteurrp2d -etat                    # affiche le monde sauvegardé, même serveur lancé
./moteurrp2d -verifier-cartes         # vérifie cartes, événements et modules
./moteurrp2d -modules                 # liste les modules et leurs réglages
./moteurrp2d -transactions 30         # les 30 dernières transactions monétaires
kill -HUP <pid>                       # recharge modules et événements à chaud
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
| `cartes.evenements` | `monde/evenements` | Événements (.json) |
| `cartes.ressources` | `monde` | Dossier servi aux navigateurs (images des tilesets) |
| `cartes.carte_depart` / `point_depart` | `village` / `depart` | Apparition des nouveaux personnages |
| `reseau.adresse` | `:8080` | Port du client web et du WebSocket de jeu (vide : désactivé) |
| `comptes.inscription_libre` | `true` | Un nom de compte libre crée le compte à la première connexion |
| `comptes.personnages_max` | 3 | Nombre de personnages par compte |
| `modules.dossier` | `modules` | Dossier des modules |
| `modules.actifs` | `["base", "accueil", "cloches", "artisanat", "ferme", "alchimie", "equipement", "bestiaire", "magie", "commerce", "habitants"]` | Modules chargés |
| `modules.reglages` | vide | Réglages par module |
| `inventaires.taille_sac` / `taille_coffre` | 24 / 12 | Nombre de cases |
| `economie.argent_depart` | 200 | Pièces données à chaque nouveau personnage |
| `personnages.caracteristiques` | `vie_max` 100, `vitesse` 1, `force` 0, `defense` 0, `recolte` 0, `mana_max` 50, `mana_regen` 60 (par heure de jeu), `magie` 0 | Caractéristiques de base, avant équipement et effets |
| `administration.adresse` | `127.0.0.1:8081` | Administration web (port privé) ; vide : désactivée |
| `api_publique.active` | `true` | API publique en lecture seule sous `/api/v1/` (voir [docs/API.md](docs/API.md)) |
| `societe.rayon_local` | 12 | Cases du canal de discussion « local » |
| `societe.canal_monde` | true | Canal « monde » (tout le serveur) ouvert |
| `societe.taille_groupe` | 6 | Membres au plus dans un groupe |
| `societe.cout_guilde` | 100 | Prix de fondation d'une guilde (pièces retirées de l'économie) |
| `combat.recharge_attaque_s` | 1 | Secondes entre deux coups d'un personnage |
| `combat.degats_base` | 3 | Dégâts à mains nues (plus la force) |
| `combat.perte_argent_pct` | 10 | Part de son argent perdue quand on tombe au combat |
| `inventaires.taille_banque`, `taille_coffre_guilde` | 48, 60 | Cases du compte en banque de chaque personnage et du coffre de chaque guilde |
| `societe.retrait_coffre_guilde` | `officier` | Qui retire du coffre de guilde : `officier` (chef et officiers) ou `membre` (tous) |
| `inventaires.duree_au_sol_minutes` | 120 | Minutes de jeu avant qu'un objet jeté au sol (ou un butin qui ne tenait pas dans le sac) disparaisse |
| `meteo.active` | `true` | Saisons et météo ; faux : toujours printemps, temps clair |
| `meteo.jours_par_saison` | 7 | Jours de jeu par saison (printemps, été, automne, hiver) |
| `meteo.duree_min_heures`, `duree_max_heures` | 2, 8 | Durée d'un temps (pluie, neige…) en heures de jeu |
| `combat.jcj` | `zones` | Combat entre joueurs : `zones` (dans les `zone_jcj` des cartes), `partout` ou `jamais` |
| `combat.jcj_niveau_min`, `combat.jcj_guilde` | 3, `false` | Niveau minimal pour attaquer ou être attaqué ; combat permis entre membres d'une même guilde |
| `societe.partage_butin`, `societe.rayon_partage` | `hasard`, 20 | Butin d'un groupe : chaque objet à un membre tiré au sort (`hasard`) ou tout à celui qui abat (`vainqueur`) ; distance de partage (cases) |
| `progression.xp_base`, `facteur`, `niveau_max` | 20, 1,4, 30 | Expérience du niveau 1 au 2, multiplicateur d'un niveau au suivant, niveau maximal |
| `progression.bonus_niveau` | vie_max 5, force 1, mana_max 3, magie 0,5, defense 0,3 | Caractéristiques gagnées à chaque niveau |
| `combat.carte_reapparition` / `point_reapparition` | vides | Où l'on se réveille après une défaite (vides : point de départ) |
| `proprietes.tags_autorises` | voir `config.exemple.json` | Objets posables par type de bien (`["*"]` : tous) |
| `proprietes.via_notaire` | `true` | Achat et location chez le PNJ notaire, avec actes (sinon : boutons sur le bien) |
| `reseau.dossier_client` | vide | Servir le client depuis ce dossier au lieu de la copie intégrée |
| `reseau.envoi_tous_les_ticks` | 1 | Fréquence d'envoi de l'état aux joueurs |
| `reseau.vitesse_joueur` | 4 | Cases par seconde (multipliées par la caractéristique `vitesse`) |
| `reseau.https.certificat`, `cle` | vide | HTTPS avec un certificat existant (PEM, chaîne complète) ; relu tout seul quand le fichier change (renouvellement certbot) |
| `reseau.https.domaines`, `email`, `dossier_cache` | vide | HTTPS avec un certificat Let's Encrypt obtenu et renouvelé automatiquement (port public 443 joignable depuis Internet) |
| `reseau.https.redirection` | vide | Adresse HTTP (`:80`) qui renvoie vers HTTPS (et sert les défis Let's Encrypt) |
| `persistance.chemin` | `data/monde.db` | Fichier SQLite |
| `persistance.intervalle_sauvegarde_s` | 30 | Sauvegarde automatique (0 : seulement à l'arrêt) |
| `journal.niveau` | `info` | `debug`, `info`, `warn`, `error` |
| `journal.format` | `texte` | `texte` ou `json` |
| `journal.fichier` | vide | Fichier journal en plus de la sortie standard |
| `monde_de_test` | `true` | Peuple un monde neuf avec des villageois et des arbres de démonstration |

Une clé inconnue (faute de frappe) empêche le démarrage, avec un message clair.

### HTTPS

Trois possibilités pour servir le jeu en HTTPS (le client passe tout seul en `wss://`) :

1. **Let's Encrypt automatique** : `"adresse": ":443"` et
   `"https": {"domaines": ["jeu.exemple.fr"], "email": "vous@exemple.fr", "redirection": ":80"}`.
   Le domaine doit pointer sur la machine et les ports 443 et 80 être ouverts. Les
   certificats sont gardés dans `dossier_cache` (`certificats` par défaut).
2. **Certificat existant** (certbot, autorité interne…) :
   `"https": {"certificat": "/etc/letsencrypt/live/jeu.exemple.fr/fullchain.pem", "cle": "…/privkey.pem"}` ;
   un renouvellement est pris sans redémarrer (contrôle une fois par minute).
3. **Relais** (Caddy, nginx) devant le serveur, qui reste en HTTP sur le réseau
   interne : rien à régler ici.

L'administration reste en HTTP sur son port privé : elle ne doit jamais être exposée.

## Administration

Une page web d'administration est servie sur un **port privé**
(`administration.adresse`, par défaut `127.0.0.1:8081` : la machine seulement). Ne
l'ouvrez jamais sur Internet. Pour y accéder depuis votre poste, au choix :

- mettre l'adresse du conteneur sur le réseau local, par exemple
  `"adresse": "192.168.1.20:8081"`, puis ouvrir `http://192.168.1.20:8081/` ;
- ou garder `127.0.0.1:8081` et passer par un tunnel SSH :
  `ssh -L 8081:127.0.0.1:8081 root@TESTRP`, puis ouvrir `http://localhost:8081/`.

On s'y connecte avec un **compte du jeu** de rôle `moderateur` ou `admin`. Le premier
administrateur se nomme en ligne de commande (le compte doit s'être connecté une fois au
jeu ; le rôle s'applique à sa prochaine connexion) :

```sh
moteurrp2d -config config.json -role "Aldric=admin"
```

| Rôle | Peut |
|---|---|
| `createur` | en jeu seulement : le **mode créateur** (🏗️, touche K) — objets des cartes, portes, propriétés, tuiles, scripts d'événements ; pas d'accès à cette interface ni de modération |
| `moderateur` | voir l'état du serveur, les joueurs en jeu et la discussion ; expulser, rendre muet, bannir (sauf modérateurs et administrateurs) ; annoncer |
| `admin` | tout cela (créateur compris), plus : donner objets et pièces, téléporter, changer les rôles, voir les transactions et le journal, activer les modules et leurs réglages (enregistrés dans `config.json`, rechargés à chaud), sauvegarder, **éditer les données**, piloter les PNJ, **console Lua** |

L'onglet **Données** (administrateurs) édite les fichiers des modules (objets, recettes,
effets, sorts, monstres, ferme, PNJ, `module.json`) avec des formulaires, et les événements
et dialogues en JSON avec un aperçu lisible ; il crée aussi des modules et des
événements. Chaque enregistrement est d'abord essayé à blanc (tous les modules actifs et
tous les événements rechargés) : s'il y a une erreur, rien n'est écrit. Sinon l'ancienne
version part dans `historique-editeur/` (à côté de la base) et le serveur recharge à
chaud. Les fichiers modifiés sont ceux du dépôt : pensez à les committer (ou à les
sauvegarder) si vous voulez les garder lors d'une mise à jour.

L'onglet **PNJ & Lua** (administrateurs) montre les PNJ nommés du monde (position,
activité de l'emploi du temps), les fait parler ou les ramène à leur lieu d'apparition.
Sa **console Lua** exécute un extrait avec l'API `jeu` **sur le monde réel** (1 seconde
au plus ; la boucle du monde attend pendant ce temps), soit dans un bac à sable neuf,
soit dans l'interpréteur d'un module (ses fonctions globales sont alors appelables) ;
`moi` vaut le personnage choisi. Pratique pour essayer une commande d'un module avant
de l'écrire dans un événement, mais tout ce qu'elle fait est réel (objets donnés,
argent…) et journalisé.

En jeu, les modérateurs et administrateurs ont aussi des commandes de discussion :
`/annonce texte`, `/expulser Nom [motif]`, `/muet Nom [minutes] [motif]`,
`/parole Nom`.

## Mode créateur (en jeu)

Un compte **administrateur** voit dans le jeu un bouton 🏗️ **Créateur** (touche K).
Il affiche tous les objets de la carte, même invisibles (points, zones, événements),
et permet de **poser, déplacer, modifier et supprimer** coffres, ressources (arbres,
filons…), événements, PNJ nommés, postes de travail, points, zones, obstacles et zones
de monstres, avec un formulaire qui propose les valeurs connues (objets, monstres,
événements…). Le serveur vérifie tout puis **réécrit le fichier Tiled** de la carte
(l'ancienne version part dans `historique-cartes/`, à côté de la base) et la recharge
chez tous les joueurs présents. Les portes et les propriétés se modifient toujours
dans Tiled. Le mode **🖌️ Tuiles** peint les calques de tuiles (sol, décor,
collisions) au pinceau, à la gomme, au rectangle ou par remplissage, avec une pipette et
l'annulation des derniers coups ; les collisions suivent aussitôt. Le mode **📜 Scripts**
écrit les événements (dialogues, choix, conditions, argent, objets, téléportations…)
en blocs, les essaie sur votre personnage et les enregistre. Comme pour l'éditeur
de données, pensez à committer les cartes modifiées.

## API publique (pour un site)

Le port du jeu sert aussi, sous `/api/v1/`, une API en **lecture seule** : statut du
serveur, personnages en ligne, guildes et classements (fortune, propriétaires,
chasseurs, artisans, récolteurs, mages, guildes). Réglages dans `api_publique`
(liste des joueurs publiée ou non, comptes de l'équipe exclus, CORS). Détails dans
[docs/API.md](docs/API.md) ; une page d'exemple prête à héberger est dans
`exemples/site/index.html`.

```sh
curl http://TESTRP:8080/api/v1/statut
```

## Cartes

Voir [docs/CARTES.md](docs/CARTES.md) pour dessiner les cartes dans Tiled, et
[docs/EVENEMENTS.md](docs/EVENEMENTS.md) pour écrire les événements.

## Modules

Voir [docs/MODULES.md](docs/MODULES.md) pour écrire un module (JSON + Lua).

## Protocole

Voir [docs/PROTOCOLE.md](docs/PROTOCOLE.md).

## Organisation du code

```
cmd/moteurrp2d/          programme principal (démarrage, arrêt propre, -etat)
internal/clock/          horloge : tick fixe, temps accéléré, jour/nuit
internal/ecs/            entités, composants, instantanés
internal/sim/            boucle de simulation, systèmes, sauvegarde périodique
internal/tilemap/        cartes Tiled, types personnalisés, collisions, recherche de chemin
internal/core/           composants du cœur (position, trajet, nom, joueur…) et déplacement
internal/accounts/       comptes des joueurs
internal/protocol/       messages du protocole de jeu
internal/events/         événements façon RPG Maker (JSON) et leur interpréteur
internal/gameplay/       actions, déclencheurs, dialogues
internal/bus/            bus d'événements (cœur et modules)
internal/modules/        chargeur de modules JSON + Lua
internal/items/          objets (catalogue des modules) et inventaires
internal/economy/        monnaie : grand livre et journal des transactions
modules/                 modules de gameplay
internal/netserver/      entrée publique : HTTP, WebSocket, échanges avec la boucle
client/                  client web Phaser (intégré à l'exécutable)
internal/persistence/    interface de sauvegarde (+ sqlitestore/ pour SQLite)
internal/config/         fichier de configuration
internal/logging/        journaux
internal/testworld/      petit monde de démonstration (provisoire)
monde/                   cartes, tilesets et projet Tiled
deploy/                  exemple d'unité systemd
```
