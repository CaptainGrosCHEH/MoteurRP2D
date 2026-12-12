# MoteurRP2D — Document de référence

> À relire au début de chaque session de travail. Il décrit l'architecture, les règles
> à respecter et l'avancement. Toute décision importante est consignée ici.

## 1. Vision

Jeu de rôle (RP) en 2D, vue de dessus, univers **médiéval-fantastique**, jouable dans le
**navigateur**. Le monde est **persistant et vivant** : il continue de tourner sans joueur
connecté (temps, météo, saisons, nature, PNJ, économie).

Fonctionnalités de type **RPG Maker** (cartes, événements, dialogues, inventaires…), mais
en multijoueur, avec un gameplay entièrement ajouté par **modules activables**.

## 2. Architecture générale

```
  Client web (Phaser)   Site web   Administration (web + CLI)   Bot Ollama (option)
          │                │                  │                        │
          └──── Entrée publique ──────┐   Port privé (LAN)             │
             WebSocket de jeu         │   API d'administration         │
             API HTTP + WS public     │                                │
                                      ▼                                │
                       ┌──────── Serveur Go (24 h/24) ◄────────────────┘
                       │   Cœur  +  Modules (JSON + Lua)
                       └── Persistance SQLite (MariaDB possible plus tard)
```

### Principes non négociables

1. **Le serveur est le monde.** Toute règle de jeu est appliquée par le serveur. Les clients
   ne font qu'afficher et envoyer des actions.
2. **Un seul protocole pour tous les joueurs.** Un humain et un bot Ollama utilisent
   exactement le même protocole et le même type de compte : le serveur ne fait pas la
   différence.
3. **Le monde vit en mémoire**, la base de données ne sert qu'à le sauvegarder
   (périodiquement + à chaque événement important).
4. **Le cœur est minimal**, tout le gameplay est en modules.
5. **Les modules sont indépendants les uns des autres** (voir §5).
6. **Une seule source de vérité** pour le contenu : les fichiers des modules, validés par
   des schémas JSON. Tous les éditeurs écrivent dans ces fichiers.

## 3. Choix techniques

| Élément | Choix |
|---|---|
| Serveur | Go, un seul exécutable, déployé en LXC Proxmox |
| Organisation du cœur | ECS (entités, composants, systèmes) |
| Scripts des modules | Lua (gopher-lua), rechargeables à chaud |
| Données des modules | JSON + schémas JSON |
| Base de données | SQLite (mode WAL), derrière une couche d'accès permettant MariaDB |
| Réseau jeu | WebSocket, messages JSON décrits par un schéma commun |
| Site | API HTTP + WebSocket public en lecture seule |
| Administration | Port privé (LAN), API unique, interface web intégrée + CLI |
| Client | Phaser (JavaScript), dans le navigateur |
| Cartes | Tiled (export JSON), avec types personnalisés |
| Graphismes | LPC (Liberated Pixel Cup), 32×32, personnages en calques. Alternative : Mana Seed |
| Reverse proxy | Caddy ou nginx (HTTPS/WSS) |

## 4. Le cœur

| Bloc | Rôle |
|---|---|
| Boucle de simulation + horloge | Tick fixe, temps de jeu accéléré, jour/nuit, météo, saisons |
| ECS | Entités, composants (santé, mana, faim, énergie…), systèmes, effets temporaires (buffs, poisons, recharges) |
| Persistance | Sauvegarde continue SQLite, reprise exacte après redémarrage |
| Cartes Tiled | Calques, collisions, zones nommées, portes / téléportation, recherche de chemin |
| PNJ scriptables | Routines, besoins, réactions, dialogues en Lua ; remplacent les rôles vacants |
| Événements (façon RPG Maker) | Déclencheurs, conditions, interrupteurs/variables, dialogues |
| Système d'actions | Toutes les actions passent par lui ; validées par le serveur ; conditions (ex. permis requis) ; liste exposée aux clients |
| Inventaires & conteneurs | Sac, coffres, emplacements d'équipement |
| Monnaie & transactions | Transferts atomiques, journal de toutes les transactions, anti-duplication, puits de monnaie |
| Propriété | Qui possède quel objet, lieu, terrain ; transferts par transaction |
| Documents officiels | Actes, baux, permis, identité : registre infalsifiable (émetteur, dates) |
| Bus d'événements + tags | Communication entre modules sans dépendance directe |
| Chargeur de modules | Manifestes, dépendances, hooks, activation/désactivation par l'admin |

## 5. Les modules

### Règles d'indépendance

- **Aucun appel direct entre modules.** Ils communiquent par le **bus d'événements** et
  agissent via les **actions du cœur**.
- **Tags plutôt que références** : une recette demande « un objet avec le tag
  `outil:hache` », pas « la hache du module Forgeron ».
- **Dépendances déclarées dans le manifeste** : `requires` (obligatoire, à éviter) et
  `optional` (« si présent, je l'utilise »).
- **Chaque module possède ses données** (préfixe de tables / son dossier) et ne touche
  jamais celles des autres.
- **Les concepts partagés descendent dans le cœur** (monnaie, propriété, documents…).
- **Désactiver ≠ supprimer** : un module désactivé est mis en sommeil, ses données sont
  conservées.
- **Réglages par module** exposés dans l'administration.
- **Test** : le serveur doit démarrer avec chaque module seul, et avec tous.

### Structure d'un module

```
modules/<nom>/
  module.json      → id, nom, version, requires, optional, réglages
  objets.json      → objets déclarés par le module
  recettes.json    → recettes de crafting
  actions.lua      → nouvelles actions
  hooks.lua        → réactions aux événements (tick, aube, action…)
  dialogues.json
  assets/          → graphismes propres au module
```

### Liste des modules prévus

**Gameplay** : Combat (PvP/PvE) · Équipement · Crafting · Immobilier (achat, vente,
location entre joueurs et PNJ, via actes et baux) · Ferme & cultures · Métiers · Récolte
(bois, cueillette, minerai, pêche) · Élevage · Magie · Alchimie · Commerce PNJ · Hôtel des
ventes · Échanges entre joueurs · Boutiques de joueurs (objets et services, vendeur PNJ en
l'absence du propriétaire) · Papiers & permis.

**Société & services publics** : Mairie · Banque · Police · Justice & prison · Hôpital ·
Crime & illégalité (vol, cambriolage, agression, contrebande, marché noir ; témoins et
preuves) · Réputation & factions · Politique · Courrier & contrats · Transport ·
Événements mondiaux · Gazette du monde (Ollama ou joueurs journalistes).

Tous les modules et métiers sont **activables/désactivables** par l'administration.

## 6. Outils d'édition

| Outil | Quand | Rôle |
|---|---|---|
| Tiled | Dès le départ | Peindre les cartes ; types perso : porte, coffre, spawn PNJ, zone, événement… |
| VS Code + schémas JSON | Dès le départ | Objets, recettes, PNJ, dialogues avec autocomplétion |
| Éditeur de données web | Ensuite (admin) | Formulaires, dialogues et événements visuels, aperçu des sprites |
| Éditeur de PNJ scriptable | Ensuite (admin) | Personnalité, emploi du temps, besoins, réactions, scripts Lua testés en direct |
| Mode créateur en jeu | Plus tard | Poser PNJ, coffres, arbres, événements dans le monde vivant |

## 7. Bots Ollama (optionnel, en dernier)

- Un bot est un **joueur à part entière** (compte, protocole), indiscernable pour le serveur.
- Matériel cible : **CPU uniquement, 8 Go de RAM** → petit modèle (1 à 4 milliards de
  paramètres, quantifié Q4), 1 bot à la fois (2 maximum).
- Deux étages : **réflexes codés** (instantanés : fuir, manger, suivre un chemin, combat)
  et **réflexion Ollama** rare (planification, rencontres, événements).
- Requêtes courtes : perception résumée, 5 à 10 actions possibles, réponse imposée en JSON,
  contexte de 2 000 à 4 000 tokens, mémoire en résumés texte.
- De préférence sur une autre machine ou un LXC limité en CPU.

## 8. Ordre de construction

| # | Étape | État |
|---|---|---|
| 1 | Cœur Go : horloge, boucle, ECS, SQLite | terminé (PR #1) |
| 2 | Cartes Tiled, types perso, collisions, chemins | terminé (PR #2) |
| 3 | Protocole + client Phaser | terminé (PR #3 et #4) |
| 4 | Actions + événements | terminé (PR #5) |
| 5 | Inventaires, monnaie, propriété, chargeur de modules | terminé : 5a modules (PR #6), 5b objets et inventaires (PR #7), 5c monnaie et propriétés (PR #8), 5d notaire et actes (PR #9) |
| 6 | Équipement, crafting, récolte, élevage, alchimie | terminé : 6a récolte et artisanat (PR #10), 6b ferme et élevage (PR #11), 6c équipement, alchimie et effets (PR #12), retouches 6d (PR #13) |
| 7 | Combat, magie, économie, immobilier, société | terminé : 7a combat (PR #14), 7b magie (PR #15), 7c économie entre joueurs (PR #16), 7d immobilier entre joueurs (PR #17), 7e société (PR #18) |
| 8 | Administration, éditeurs de données et de PNJ | terminé : 8a administration et modération (PR #19), 8b éditeur de données web (PR #20), 8c PNJ nommés et console Lua (PR #21), 8d API publique pour un site (PR #22) |
| 9 | Mode créateur en jeu | terminé : 9a objets des cartes (PR #23), 9b peinture des tuiles (PR #24), 9c événements et dialogues écrits en jeu (PR #25) |
| 10 | Bots Ollama (optionnel) | **annulé** (décision du 11/12/2026) |
| 11 | Tâches reportées | en cours : 11a cible et niveaux (PR #26), 11b combat entre joueurs et partage en groupe (PR #27), 11c objets au sol et obstacles dynamiques (PR #28), 11d banque et coffre de guilde (PR #29), 11e donjons (PR #30), 11f saisons et météo (PR #31), 11g identité et permis (PR #32), 11h besoins des PNJ (PR #33), 11i rôle créateur, portes et propriétés en jeu (PR #34), 11j notaire au-delà de 8 biens, sauvegarde incrémentale, HTTPS (branche `etape-11j-notaire-sauvegarde-https`) ; reste : sprites LPC |

### Étape 1 — ce qui existe

- `internal/clock` : tick fixe, temps de jeu en **millisecondes entières** (chaque tick
  ajoute un nombre entier de ms), échelle réglable à chaud (`SetTimeScale`, 0 = temps
  figé), jour/nuit en 4 périodes (nuit, aube, jour, crépuscule) avec luminosité 0→1.
- `internal/ecs` : entités (identifiants jamais réutilisés), composants = structures Go
  enregistrées sous un **nom stable** (celui écrit en base), parcours `Each` / `Each2`
  par identifiant croissant, instantanés JSON, **composants dormants**.
- `internal/sim` : boucle à tick fixe, systèmes exécutés dans l'ordre d'ajout, sauvegarde
  périodique dans une goroutine à part, sauvegarde sur demande (`RequestSave`),
  sauvegarde finale à l'arrêt (SIGINT / SIGTERM).
- `internal/persistence` : interface `Store` (Load / Save / Close) indépendante de la
  base ; `sqlitestore` : SQLite WAL via `modernc.org/sqlite`, migrations numérotées
  (`PRAGMA user_version`), lecture seule possible pendant que le serveur tourne.
- `internal/config` (JSON), `internal/logging` (`log/slog`, texte ou JSON, fichier
  optionnel), `internal/testworld` (monde de démonstration provisoire).
- `cmd/moteurrp2d` : `-config`, `-etat`, `-version`. `deploy/moteurrp2d.service` :
  exemple systemd pour le LXC.
- Tests : horloge, ECS, SQLite, configuration, boucle ; test clé : un monde sauvegardé
  puis repris évolue **exactement** comme un monde jamais arrêté ; test de bout en bout
  de l'exécutable (démarrage, arrêt par signal, reprise).

### Étape 2 — ce qui existe

- `internal/tilemap` : lecture des cartes Tiled **JSON (.tmj)**, tilesets intégrés ou
  externes (.tsj, .tsx), calques en groupes, données CSV ou base64 (zlib, gzip).
  Cartes orthogonales non infinies.
- Collisions : tuiles avec la propriété `bloquant`, calque nommé `collisions`, objets
  `obstacle`. Une case est couverte par un objet si son centre est dans la forme
  (rectangle, ellipse, polygone ; un point couvre sa case).
- **Types personnalisés** définis dans le code (`tilemap/types.go`, source unique) :
  `porte`, `point`, `zone`, `obstacle`, `coffre`, `apparition_pnj`, `evenement`, plus
  l'énumération `declencheur`. Le fichier projet Tiled
  `monde/moteurrp2d.tiled-project` en est **généré** (`-projet-tiled`) ; un test vérifie
  qu'il est à jour. Les valeurs par défaut sont appliquées côté serveur (Tiled n'écrit
  pas les propriétés inchangées).
- Validation complète au chargement, toutes les erreurs d'un coup : propriétés
  obligatoires, types, valeurs d'énumération, noms uniques, portes vers une carte et un
  point existants, portes qui se chevauchent ; avertissements pour les classes inconnues
  et les points d'arrivée bloqués ou posés sur une porte.
- **Recherche de chemin** A* : 8 directions, coûts 10/14, sans couper les coins,
  déterministe, limite de cases examinées (≈ 2 ms pour un chemin difficile sur 100×100).
- `internal/core` : composants du cœur `core.position` (carte + coordonnées continues en
  cases) et `core.trajet` (chemin restant + vitesse en cases par **seconde réelle** :
  on marche à la même vitesse quelle que soit l'accélération du temps de jeu), système
  `core.deplacement`.
- Monde de test : les villageois apparaissent aux objets `apparition_pnj` et se
  promènent en calculant leur chemin.
- Cartes de test `monde/cartes/village.tmj` et `maison.tmj` reliées par des portes,
  tileset provisoire `monde/tilesets/base.png` (8 tuiles dessinées pour l'occasion).
- Commande `-verifier-cartes`. Guide de dessin : [`docs/CARTES.md`](CARTES.md).

### Étape 3 — ce qui existe

- `internal/accounts` : comptes (nom unique sans tenir compte de la casse, mot de passe
  PBKDF2-SHA256 600 000 itérations + sel), inscription libre réglable. Table `comptes`
  (migration 2).
- `internal/protocol` + [`docs/PROTOCOLE.md`](PROTOCOLE.md) : protocole v2 (`connexion`,
  `choisir_personnage`, `creer_personnage`, `changer_personnage`, `deplacer`, `marcher`,
  `ping` / `compte`, `bienvenue`, `carte`, `etat`, `erreur`, `pong`).
- **Plusieurs personnages par compte** (maximum `comptes.personnages_max`, 3 par défaut,
  qui passera dans l'administration à l'étape 8) ; un seul en jeu à la fois ; noms de
  personnages uniques dans le monde.
- `internal/netserver` : entrée publique HTTP (client, `/ws`, `/api/cartes/{nom}`,
  `/monde/…`). Le réseau ne touche jamais le monde : file de commandes vidée au début
  de chaque tick (`reseau.entrees`), état envoyé à la fin (`reseau.sorties`). Protections :
  taille et débit des messages, client lent déconnecté, une connexion par compte.
- Composants du cœur ajoutés : `core.nom`, `core.apparence` (sprite + variante),
  `core.joueur` (compte), `core.connecte` (retiré au démarrage) ; `core.trajet` gagne
  une direction (marche au clavier, glissement le long des murs).
- Le personnage d'un joueur est une entité persistante : il reste dans le monde,
  invisible, quand le joueur est déconnecté.
- `tilemap.ClientJSON` : carte prête pour Phaser (tilesets externes intégrés, images en
  URL, données décodées, propriétés des objets retirées).
- `client/` : client Phaser **3.90** sans outil de construction (modules JS natifs),
  intégré à l'exécutable (`go:embed`) ou servi depuis un dossier
  (`reseau.dossier_client`). Écrans compte puis personnages ; en jeu : carte, entités
  lissées, clic pour aller, voile de nuit, heure.
- **Interface** : barre de menu (Personnage, Inventaire, Carte, Options, Aide) avec
  touches rapides ; panneaux ; mini-carte ; Échap ferme le panneau ou ouvre les
  options. **Touches réglables** (AZERTY par défaut, préréglage QWERTY), mémorisées dans
  le navigateur. Le clavier est géré par le client (pas par Phaser) et ignoré pendant
  la saisie dans un champ.
- **Smartphone** : joystick tactile (8 directions), boutons de zoom, toucher pour aller,
  menu en icônes et panneaux en bas sur petit écran, pas de zoom du navigateur, zones
  sûres (encoches) respectées.
- Personnages provisoires (ronds de couleur) en attendant les sprites LPC.
- Tests : réseau de bout en bout (connexion, personnages multiples, déplacement, deux
  joueurs, double connexion, refus, routes HTTP) ; client vérifié dans Chrome sans écran,
  sur ordinateur et en émulation de téléphone.

### Étape 4 — ce qui existe

- `internal/events` + [`docs/EVENEMENTS.md`](EVENEMENTS.md) : événements façon RPG Maker
  en **JSON** (`monde/evenements/<nom>.json`) : `message`, `choix`, `si` / `alors` /
  `sinon`, `interrupteur`, `variable`, `teleporter` ; conditions sur interrupteur,
  variable ou période ; portée personnage ou monde ; textes avec `{joueur}`, `{pnj}`,
  `{heure}`, `{var:…}`, `{monde:…}`. Validation complète au démarrage et dans
  `-verifier-cartes` (y compris les objets Tiled dont le `script` n'existe pas).
  Interpréteur pas à pas qui attend le joueur à chaque message ou choix.
- `core.memoire` (interrupteurs et variables par personnage ; ceux du monde sur une
  entité `core.monde`), `core.dialogue` (parler à une entité lance un événement) :
  sauvegardés avec le monde.
- `internal/gameplay` : **système d'actions**. Le serveur calcule les actions possibles
  autour du personnage (examiner un objet `evenement`, ouvrir un `coffre`, franchir une
  `porte`, parler à un PNJ) et les envoie au joueur ; une action n'est exécutée que si
  elle figure dans cette liste. **Déclencheurs** : action, contact (entrée dans une case,
  portes comprises), automatique (arrivée sur la carte ou connexion), `une_fois` par
  personnage. Pas de déplacement pendant un dialogue.
- Protocole **v3** : `actions`, `action`, `dialogue`, `dialogue_suite`, `fin_dialogue`.
- Client : boutons d'action en bas de l'écran (au-dessus du joystick sur téléphone),
  touche **E** / Espace pour la première action, boîte de dialogue (clic, E, Espace ou
  Entrée pour continuer ; 1 à 9 ou clic pour choisir).
- Démonstration : panneau de la place (compteur, choix, téléportation), villageois qui
  parlent (mémoire du personnage, compteur commun au monde, autre réplique la nuit),
  dalle gravée (contact), accueil dans la maison (automatique, une fois).

### Étape 5a — ce qui existe

- `internal/bus` : **bus d'événements** synchrone, dans la boucle (ordre reproductible),
  abonnés protégés (un abonné qui plante n'arrête rien), cascades limitées. Événements
  du cœur : `nouveau_jour`, `nouvelle_heure`, `periode`, `joueur_entre`, `joueur_sort`,
  `action`.
- `internal/modules` + [`docs/MODULES.md`](MODULES.md) : **chargeur de modules**
  (`modules/<id>/module.json` + `*.lua`) ; dépendances `requires` / `optional`, ordre de
  chargement, cycles détectés ; réglages typés (défaut dans le manifeste, valeur dans la
  configuration) ; **un interpréteur Lua isolé par module** (gopher-lua), sans accès aux
  fichiers ni au système, appels limités à 0,2 s ; API `jeu.*` ; données propres au
  module (`core.donnees_modules`, conservées quand le module est désactivé).
- Activation par la configuration (`modules.actifs`) ; **rechargement à chaud** sur SIGHUP
  (`systemctl reload`) : modules et événements, tout ou rien.
- Événements : commande `{"lua": "module.nom"}` et condition `{"lua": …}` ; une
  référence à un module absent est un avertissement (commande sautée, condition fausse),
  pour que le serveur démarre avec n'importe quelle combinaison de modules.
- Protocole : message `notification` ; client : notifications empilées.
- Modules d'exemple : `accueil` (visites, bienvenue, annonce aux autres joueurs, commande
  et condition pour le registre de la maison) et `cloches` (heures, aube, crépuscule,
  événement `cloches`, dépendance optionnelle à `accueil`).
- Test d'architecture : chaque module du dépôt seul, et tous ensemble, se chargent avec
  les événements du dépôt sans erreur.

### Étape 5b — ce qui existe

- `internal/items` : objets **déclarés par les modules** (`objets.json`), identifiés
  `module.objet` ; tags (`outil:hache`, `cle:maison`…), piles, emplacement d'équipement,
  utilisable / consommable ; catalogue rechargé avec les modules. Opérations
  d'inventaire : ajout avec empilement, retrait tout ou rien, ajout atomique de
  plusieurs piles, recherche par tag.
- Composants `core.inventaire` (cases), `core.equipement` (9 emplacements),
  `core.conteneur` (coffre de carte). Chaque personnage a un sac (24 cases par défaut)
  et un équipement ; les coffres deviennent des entités à leur première ouverture, avec
  leur `contenu` prévu dans Tiled : tout est sauvegardé avec le monde.
- Coffres verrouillés : s'ouvrent avec un objet portant le tag `cle` (« objet requis »).
  Fermés automatiquement quand le joueur s'éloigne.
- Opérations du joueur : utiliser, équiper (échange avec l'objet porté), déséquiper,
  jeter, ranger (fusion ou échange), prendre, déposer. Événements du bus
  `objet_utilise`, `objet_jete`, `coffre_ouvert`.
- Événements : commandes `donner`, `retirer` ; conditions `objet` (avec `min`) et `tag`.
  API Lua : `jeu.objet`, `jeu.donner`, `jeu.retirer`, `jeu.compter`, `jeu.a_tag`.
- Protocole **v4** : `objets` (catalogue), `inventaire`, `conteneur`, `conteneur_ferme`,
  `objet`. Client : panneau Inventaire (sac, détail de l'objet, équipement) et fenêtre
  du coffre, utilisables au doigt.
- Module `base` : pomme, pain, hache, pioche, chapeau, clé de la maison, lettre ; la
  lettre se trouve sous la dalle gravée, la clé dans le coffre de la place, le coffre de
  la maison est verrouillé.

### Étape 5c — ce qui existe

- `internal/economy` : **grand livre**. Soldes (`core.bourse`) modifiés uniquement par
  des transactions atomiques et numérotées : création (source), puits, transfert ;
  découvert refusé. **Journal** (table `transactions`, migration 3) écrit dans la même
  transaction SQLite que le monde, en ajout seul, idempotent (une sauvegarde rejouée
  n'écrit rien en double) ; numérotation reprise après redémarrage. Masse monétaire
  vérifiable (création − puits). Commande `-transactions N`.
- Argent de départ (réglable) donné une seule fois par personnage.
- **Propriétés** : objet Tiled `propriete` (`type` maison / terrain_agricole /
  terrain_constructible, `prix`, `loyer`, `carte_interieure` pour une maison) ; une
  entité par bien (`core.propriete` + `core.titre` : propriétaire, locataire, prix,
  loyer). Actions : consulter, **acheter** et **louer** à la commune (avec
  confirmation), rendre ; **loyers prélevés chaque jour de jeu à minuit** (vers le
  propriétaire, ou le puits si c'est la commune) ; impayé = fin de location.
- **Objets posés** (`core.objet_pose`) : le propriétaire ou le locataire pose et ramasse
  à volonté les objets `posable` sur son bien (case voisine), selon les tags autorisés
  par type (`proprietes.tags_autorises`). Visibles de tous, sauvegardés ; à la fin d'une
  location, ils reviennent dans le sac du locataire.
- Événements : commandes `payer` (arrête l'événement si l'argent manque) et `recevoir`,
  condition `argent`. Lua : `jeu.solde`, `jeu.crediter`, `jeu.debiter`,
  `jeu.transferer`. Bus : `propriete_achetee`, `propriete_louee`, `location_terminee`,
  `objet_pose`, `objet_ramasse`.
- Protocole **v5** (solde et biens dans `inventaire`, opération `poser`). Client : solde
  dans l'en-tête, biens dans le panneau Personnage, bouton « Poser » puis choix de la
  case, objets posés affichés, contours et noms des biens sur la carte.
- Démonstration : maison du forgeron (500 / 20 par jour), champ de l'est (150 / 5),
  parcelle du nord (250 / 10) ; étal du marché (chaise, lit, fleurs, lanterne,
  graines, clôtures, cabane) ; 50 pièces sous la dalle gravée.

### Étape 5d — ce qui existe (notaire et actes, demandé après la 5c)

- **Registre des actes** (documents officiels du §4) : `core.document` (acte de
  propriété, bail) avec numéro (identifiant d'entité, jamais réutilisé), bien,
  propriétaire, locataire, prix ou loyer, notaire émetteur, jour, statut (en vigueur,
  remplacé, résilié) et motif de fin. **Le registre fait foi** ; la copie papier est un
  objet du cœur (`core.acte_propriete`, `core.bail`) qui porte le numéro (`ref` de la
  case) : la lire affiche l'acte tel qu'il est au registre, un numéro inconnu est un
  faux. Copies non empilables, déplacées telles quelles (coffres compris).
- **PNJ notaire** créé depuis un objet Tiled `apparition_pnj` (`pnj` = `notaire`), avec
  un menu construit selon la situation du joueur : acheter à la commune, louer (à la
  commune ou à un joueur), mettre un bien en location (loyer saisi par le joueur),
  retirer une offre, mes actes (lire, copie à 5 pièces, résilier un bail).
- **Location entre joueurs** : offre du propriétaire (`core.titre.offre_location`), bail
  établi en deux exemplaires, premier jour payé à la signature puis chaque nuit **au
  propriétaire** ; résiliation par l'une ou l'autre partie, ou fin pour impayé, inscrite
  au registre.
- Les achats et locations établissent toujours un acte ; les biens possédés ou loués
  avant la 5d reçoivent un acte de régularisation au démarrage.
- Événements : commande `saisie` (le joueur tape un nombre). Bus : `acte_etabli`.
- Réglage `proprietes.via_notaire` (vrai par défaut) : sur le bien, seul « Consulter »
  reste ; sinon, boutons directs comme en 5c.
- Protocole **v6** (`saisie` dans `dialogue`, `ref` dans les cases). Client : champ de
  saisie dans les dialogues, bouton « Lire » des documents, apparence du notaire.

### Étape 6a — ce qui existe (récolte et artisanat)

- **Ressources** : classe Tiled `ressource` (produit, quantité, tag d'outil, stock,
  repousse en heures de jeu, verbe du bouton, icône). État dans `core.ressource`, créé à
  la première récolte et remis à neuf à la lecture une fois l'heure de repousse passée
  (pas de système qui tourne). L'outil se cherche par tag dans le sac ou l'équipement.
- **Postes de travail** : classe Tiled `poste` (poste public, par exemple l'établi
  communal) ou objet posé portant le tag (un établi chez soi), à une case au plus.
  Action « Travailler » qui ouvre le panneau Artisanat.
- **Recettes** déclarées par les modules (`recettes.json`, chargées après tous les
  objets) : ingrédients par objet ou par tag, outils (tags, non consommés), poste.
  Fabrication **atomique** sur une copie du sac (ingrédients + place pour le résultat),
  sinon rien ne change. Recette dont un objet manque (module absent) : écartée avec un
  avertissement.
- Bus : `ressource_recoltee`, `objet_fabrique`. Protocole **v7** (`fabriquer`,
  `recettes` envoyées quand elles changent, avec ce qui manque).
- Module de démonstration `artisanat` : bois, pierre, planche, poisson, établi, canne à
  pêche ; 8 recettes (planches, établi, canne, hache, pioche, chaise, clôture, cabane).
  Village : arbres (hache), branches mortes et éboulis (à la main), rocher (pioche),
  étang (canne à pêche), établi communal près du notaire.
- Client : panneau Artisanat (touche F, bouton 🔨), filtre « Réalisables », icônes des
  ressources et postes sur la carte.

### Étape 6b — ce qui existe (ferme et élevage)

- **Cultures et animaux déclarés par les modules** (`ferme.json`, chargé après les
  objets) : culture = graine, produit, quantité, graines rendues, heures de croissance,
  icônes des stades, arrosage ; animal = objet, icône, nourriture (tag), produit,
  heures de production, stock maximal.
- **Semer / installer** : on « pose » la graine ou l'animal sur un terrain agricole
  (mêmes règles que les objets posés : propriétaire ou locataire, tags autorisés). Le
  cœur crée alors une entité `core.culture` ou `core.animal` au lieu d'un objet posé.
- `jeu.ferme` (système) : une culture pousse en heures de jeu, seulement si elle a été
  arrosée depuis moins d'un jour quand elle le demande (outil de tag `outil:arrosoir`) ;
  un animal nourri depuis moins d'un jour avance vers sa production, qui s'accumule
  jusqu'au stock maximal ; il se promène case par case sans quitter son terrain.
- Actions (propriétaire ou locataire seulement) : récolter, arroser, arracher (avec le
  pourcentage de pousse) ; nourrir (prend un objet du tag dans le sac), collecter,
  reprendre l'animal. Fin de location : les animaux reviennent dans le sac du locataire,
  ses cultures sont perdues.
- Bus : `culture_semee`, `culture_recoltee`, `animal_installe`, `animal_nourri`,
  `production_collectee`. Sprite `icone:<emoji>` pour les cultures et les animaux.
- Module **ferme** : graines de carotte et de blé, carotte, blé, grain, arrosoir, poule,
  mouton, œuf, laine ; cultures carottes, blé et fleurs (avec `base.graines`) ; poule
  (grain → œufs) et mouton (blé ou carottes → laine) ; recettes grain, pain, arrosoir.
  Étal de la fermière au village (achat de graines et de bêtes, vente d'œufs et de
  laine).
- Client : « Semer » / « Installer » au lieu de « Poser », icônes qui changent avec la
  pousse, barre d'actions masquée pendant qu'on choisit la case (smartphone).

### Étape 6c — ce qui existe (équipement, alchimie, effets temporaires)

- **Caractéristiques** : base réglable (`personnages.caracteristiques` : vie_max,
  vitesse, force, defense, recolte…) + bonus des objets équipés (`bonus` dans
  objets.json) + bonus des effets actifs. Le cœur utilise `vie_max`, `vitesse`
  (multiplie la vitesse de marche) et `recolte` (objets en plus par récolte) ; les
  autres (force, defense, magie…) sont affichées et serviront au combat (étape 7).
- **Vie** (`core.vie`) : soins et dégâts bornés entre 1 et le maximum — personne ne
  meurt avant l'étape du combat.
- **Effets temporaires** déclarés par les modules (`effets.json`) : durée en minutes
  de jeu, bonus, vie par heure (poison, régénération), tags. `core.effets` garde la fin
  de chaque effet ; un effet relancé repart pour toute sa durée (pas de cumul).
- **Objets utilisables** : `soin`, `effet`, `guerit` (retire les effets d'un tag),
  `recharge_minutes` (`core.recharges`, par type d'objet). Nourriture qui soigne.
- `jeu.effets` (système) : fin des effets (notification), vie par heure, vitesse de
  marche des personnages.
- Bus : `effet_debut`, `effet_fin`. Protocole : message `personnage` (vie,
  caractéristiques, effets et temps restant), `effets` dans `objets`, `bonus`, `soin`,
  `effet`, `guerit`, `recharge_minutes` dans les définitions d'objets.
- Module **alchimie** : herbe médicinale, champignon tacheté (empoisonne cru), alambic,
  potions de soin, de rapidité, de vigueur, antidote ; effets rapidité, vigueur,
  régénération, empoisonnement ; herbes, champignons et alambic de l'herboriste au
  village. Module **equipement** : tunique, bottes, gants, amulette (laine, planches,
  pierre, potion). Bonus sur la hache, la pioche, le chapeau ; soin sur la nourriture.
- Client : jauge de vie et icônes des effets dans le bandeau, caractéristiques et
  effets dans le panneau Personnage, ce que fait chaque objet dans l'inventaire et
  l'équipement. Sur smartphone, le bandeau passe sous la barre de menu.

### Étape 6d — retouches demandées après la 6c

- Panneau Artisanat par **poste** : « Travailler » à un établi ou un alambic n'affiche
  que les recettes de ce poste (le tag du poste est envoyé dans l'action) ; onglets
  « À la main » et un par poste à portée. Les établis et alambics posés par les joueurs
  proposent aussi « Travailler ».
- **Ressources épuisées visibles** : propriétés Tiled `icone_epuisee` et
  `masquer_epuisee` (vrai par défaut : l'icône et le décor sous l'objet disparaissent).
  Message `ressources` (objets épuisés de la carte). Arbres du village : souche 🪵.

### Étape 7a — ce qui existe (combat contre les monstres)

- **Monstres** déclarés par les modules (`monstres.json` : vie, attaque, défense,
  vitesse, rayon d'agression, recharge, argent, butin) et placés par des objets Tiled
  `zone_monstres` (monstre, nombre, minutes de réapparition).
- `jeu.monstres` (système) : apparition et remplacement, promenade dans la zone,
  poursuite du personnage le plus proche (agressifs) ou de celui qui l'a frappé,
  abandon à 4 cases hors de la zone, coups à recharge.
- **Coup d'un personnage** : action « Attaquer » (en tête de liste : la touche
  d'interaction frappe), recharge `combat.recharge_attaque_s`, dégâts
  `degats_base` + force, ±20 %, moins la défense, au moins 1.
- **Défaite** : vie à 0 → réveil au point de réapparition avec la moitié de sa vie,
  perte de `perte_argent_pct` % de son argent (sortie de l'économie), dialogue fermé.
  Le poison seul ne tue toujours pas.
- **Butin** dans le sac du vainqueur (plus de l'argent créé). Bus : `monstre_tue`,
  `joueur_mort`. Protocole : `vie` (en %) dans les entités blessées, message `combat`.
- Module **bestiaire** : lapin (gibier), loup et sanglier (agressifs), viande, viande
  grillée, fourrure, défense de sanglier ; épée de bois, bouclier et armure de cuir dans
  `equipement`. Village : garenne, lisière aux loups, bauge.
- Client : monstres (icône, nom, jauge de vie), dégâts qui s'envolent, jauge de vie des
  personnages blessés. Smartphone : boutons d'action sur deux colonnes, personnage
  montré un peu plus haut que le centre.

### Étape 7b — ce qui existe (magie)

- **Mana** (`core.mana`) : caractéristiques `mana_max`, `mana_regen` (par heure de jeu),
  `magie` (dégâts en plus) ; potion de mana (`mana` dans objets.json).
- **Sorts** déclarés par les modules (`sorts.json`) : coût, recharge en secondes
  réelles, cible `soi` (soin, effet, guérison) ou `monstre` (le plus proche à portée,
  dégâts + magie − défense ; le monstre riposte). **Grimoire** (`core.grimoire`) : sorts
  appris en utilisant un objet `apprend` (parchemin).
- Protocole : `lancer` (C→S), `sort_lance` (recharge), `combat` avec `icone` et `soin`,
  `mana`/`mana_max`/`sorts` dans `personnage`, catalogue des sorts dans `objets`.
  Bus : `sort_appris`, `sort_lance`.
- Module **magie** : boule de feu, éclair, soin, protection (effet +3 défense),
  purification ; parchemins, potion de mana (alambic), bâton de mage ; échoppe du mage
  au village (événement).
- Client : jauge de mana, barre de sorts (touches 1 à 5, réglables ; recharge
  animée ; coût), projectile du sort et halo, soins en vert, sorts connus dans le
  panneau Personnage.

### Étape 7c — ce qui existe (économie entre joueurs)

- **Échange** entre deux joueurs proches (3 cases) : demande (30 s pour répondre),
  offres d'objets et de pièces de chaque côté, validation des deux (toute
  modification l'annule), exécution tout ou rien (objets encore là, place dans les
  sacs, argent par le grand livre). Fermé si l'un s'éloigne ou part. Sert aussi à
  donner ou à payer.
- **Étals** : un objet `posable` de tag `commerce`, posé sur son bien, reçoit un
  `core.boutique` ; son propriétaire y met des objets au prix choisi, retire, change les
  prix ; les autres achètent, l'argent va directement au vendeur (même absent), qui est
  prévenu s'il est en jeu. Un étal garni ne se ramasse pas ; en fin de location, il
  revient avec ses articles s'il y a la place.
- Les copies d'actes (objets avec référence au registre) ne s'échangent ni ne se
  vendent.
- Bus : `echange_conclu`, `achat_etal`. Protocole : `echange`, `boutique`,
  `boutique_fermee`.
- Module **commerce** : étal de marchand (établi, ou 50 pièces au marché).
- Client : fenêtres Échange et Étal (gestion ou achat).

### Étape 7d — ce qui existe (immobilier entre joueurs)

- **Vente entre joueurs chez le notaire** : le propriétaire fixe un prix (saisie) et
  choisit l'acheteur (tous, ou un joueur en jeu, prévenu) ; l'offre se retire. L'achat
  paie le vendeur par le grand livre, change le titre, établit un acte « acquis de X
  pour N pièces » (l'ancien est remplacé). Un bail en cours continue : il est réétabli
  au nom du nouveau bailleur (copies au locataire et au nouveau propriétaire), les
  loyers suivants vont à ce dernier. Les objets posés, cultures et animaux du vendeur
  lui reviennent (`evict`, commun avec la fin de bail).
- **Baux d'un joueur à conditions** : durée en jours (0 : sans terme) et caution,
  saisies avec le loyer. À la signature : premier loyer + caution, déposée chez le
  notaire (sa bourse sert de séquestre). Au terme (nouveau jour après le dernier jour
  inclus), le bail prend fin et la caution revient au locataire ; en cas d'impayé, elle
  revient au bailleur ; résiliation par le locataire : rendue. Le bailleur ne peut pas
  résilier un bail à durée fixe avant son terme. Les baux de la commune restent sans
  durée ni caution.
- Acte et bail affichent vendeur, durée, caution. Menu du notaire : « Acheter un bien »
  regroupe commune et particuliers ; « Vendre un de mes biens », « Retirer une offre de
  vente ». Bus : `bien_vendu`.

### Étape 7e — ce qui existe (société)

- **Discussion** : canaux local (rayon réglable, bulle au-dessus du personnage), monde
  (désactivable), groupe, guilde, privé (par nom, casse ignorée) ; texte nettoyé
  (caractères de contrôle, espaces), 200 caractères, anti-flood (5 messages puis un
  toutes les 2 s). Tout est écrit dans le journal du serveur (« discussion ») pour la
  modération ; événement `parole` sur le bus.
- **Groupes** (en mémoire, le temps de la session) : invitation (action près d'un
  joueur ou panneau Société), chef qui invite, exclut, passe la main ; taille
  maximale ; un joueur qui se déconnecte quitte son groupe. Le panneau montre la vie
  et la carte des membres.
- **Guildes** (sauvegardées : entité `core.guilde`, composant `core.membre` sur chaque
  personnage) : fondation payante (pièces retirées), rangs chef / officier / membre,
  invitations (chef et officiers, sans condition de distance), exclusion d'un rang
  inférieur, promotion et rétrogradation par le chef (promouvoir un officier lui cède
  la direction), départ (le plus gradé reprend la direction ; une guilde vide
  disparaît). Le nom de la guilde s'affiche sous celui du personnage.
- Invitations : une par genre, valables 60 s.
- Client : journal de discussion en bas à gauche (Entrée pour parler, raccourcis
  /m /g /gu /c /l ; sur smartphone, bouton 💬 avec pastille de non-lu), panneau Société
  (touche G), bandeau d'invitation.

### Étape 8a — ce qui existe (administration et modération)

- **Rôles des comptes** (migration 4 : `role`, `banni_jusqua`, `motif_ban`) : joueur,
  modérateur, administrateur. Premier administrateur : `-role "Nom=admin"` en ligne de
  commande. Un compte banni ne peut plus se connecter (message avec date et motif,
  après vérification du mot de passe).
- **Administration web** (`internal/admin`, page dans `admin/`) sur un port privé
  (`administration.adresse`, `127.0.0.1:8081` par défaut) : connexion avec un compte du
  jeu modérateur ou admin (jamais de création de compte), cookie de session
  `HttpOnly` + `SameSite=Strict`, en-tête `X-Admin` exigé (anti-CSRF), CSP stricte,
  essais ralentis. Toute action sur le monde passe par une file exécutée au début d'un
  tick (système `administration`).
- Onglets : tableau de bord (joueurs, heure, masse monétaire, avertissements),
  joueurs en jeu (expulser, rendre muet ; admin : donner objets et pièces,
  téléporter), comptes (recherche, bannir pour N jours ou définitivement, lever ;
  admin : rôles), discussion (300 dernières lignes, annonce), économie (transactions),
  modules (activer, réglages : réécrit `config.json` et recharge à chaud), journal du
  serveur (500 dernières lignes, `logging.Recent`). On ne touche jamais à un compte de
  rôle égal ou supérieur, ni au sien.
- **Modération en jeu** : `core.muet` (sauvegardé, en temps réel), expulsion (message
  fatal puis fermeture), commandes `/annonce`, `/expulser`, `/muet`, `/parole`. Bus :
  `moderation`. Tout est écrit dans le journal du serveur.

### Étape 8b — ce qui existe (éditeur de données web)

- Onglet **Données** de l'administration (administrateurs) : choix du module et du
  fichier (`module.json`, objets, recettes, effets, sorts, monstres, ferme ; un fichier
  absent se crée), liste des entrées (icône, identifiant, nom), formulaire par entrée
  (texte, nombres, cases, listes séparées par des virgules, JSON pour les champs
  composés, listes de choix tirées du catalogue chargé : objets, effets, sorts,
  emplacements), ajouter / dupliquer / supprimer. Les champs inconnus du formulaire
  sont conservés ; les champs vides sont omis.
- **Événements et dialogues** : éditeur JSON avec aperçu lisible (messages, choix et
  options, conditions alors / sinon, saisies, autres commandes) ; création et
  suppression.
- Création d'un module (inactif, `module.json` minimal).
- **Écriture sûre** : chaque enregistrement est essayé sur une copie des dossiers
  (modules actifs + le module modifié, puis événements) ; erreur → rien n'est écrit et
  le message est montré ; sinon l'ancienne version est archivée dans
  `historique-editeur/` (à côté de la base, hors des dossiers chargés), le fichier est
  remplacé atomiquement (ordre des clés conservé) et le serveur recharge à chaud. Les
  avertissements (objet d'un module absent…) sont affichés.

### Étape 8c — ce qui existe (PNJ nommés, éditeur de PNJ, console Lua)

- **PNJ nommés** déclarés par les modules dans `pnj.json` (`items.NPCDef` : nom,
  apparence — sprite villageois/notaire ou emoji —, dialogue, répliques, vitesse,
  emploi du temps), placés par un objet `apparition_pnj` dont `pnj` vaut `module.id`.
  Composant `core.PNJ` (définition, carte et objet d'apparition, plage en cours, étape
  de patrouille), sauvegardé ; `InitNPCs` crée ceux qui manquent (au démarrage, et le
  système les recherche toutes les 5 s : un PNJ ajouté par rechargement apparaît).
- Système `jeu.pnj` : selon l'heure, plage de l'emploi du temps — `rester`, `flaner`
  (dans une zone ou à 4 cases d'un point), `patrouiller` (lieux en boucle), `dormir`
  (« Parler à » répond qu'il dort) ; déplacement par A* vers un `point` ou une case
  libre d'une `zone`. Réplique en début de plage, répliques spontanées quand un joueur
  passe à 3 cases (bulle et canal local, 1 à 2 minutes d'intervalle). Événement
  `pnj_activite`. Nom, apparence et vitesse suivent la définition rechargée.
- Vérifications (démarrage, `-verifier-cartes`, éditeur) : PNJ inconnu d'une
  apparition, lieu absent de la carte, événement de dialogue introuvable.
- Module d'exemple **habitants** : Bertrand le forgeron (forge, soupe sur la place,
  dort chez lui ; commande Lua `habitants.travail` selon l'heure), Odon le garde
  (ronde de jour, garde de nuit ; `habitants.controle` compte les contrôles), Minou le
  chat. Événements `bertrand` et `odon` ; points de ronde et `devant_forge` sur le
  village.
- Administration, onglet **PNJ & Lua** : PNJ vivants (position, activité, lieu),
  « Faire parler », « Ramener » ; définitions non placées signalées. `pnj.json` dans
  l'onglet Données (formulaire). **Console Lua** (`modules.RunConsole`) : bac à sable
  neuf ou interpréteur d'un module, API `jeu` complète sur le monde réel, `moi`, sortie
  de `print`, valeurs renvoyées (tables comprises), 1 s au plus, journalisée.
- L'éditeur lit désormais les fichiers tels quels : l'ordre des clés est gardé à
  l'aller comme au retour.

### Étape 8d — ce qui existe (API publique pour un site)

- Paquet `internal/publicapi` : sous `/api/v1/` sur le port du jeu (méthodes GET et
  OPTIONS seulement), `statut`, `joueurs`, `guildes`, `guildes/{nom}`, `classements`,
  `classements/{id}`. Le système `api.publique` recalcule toutes les pages JSON dans
  la boucle toutes les `rafraichir_s` secondes ; les requêtes lisent cette copie sous
  verrou (aucun accès au monde, aucune file d'attente vers la boucle). CORS
  configurable, `Cache-Control`, 503 avant la première mise à jour.
- Rien de privé : ni compte, ni position, ni inventaire ; liste des joueurs en ligne
  désactivable ; comptes de l'équipe exclus (`exclure_comptes`).
- Composant `core.Exploits` (monstres vaincus, défaites, objets fabriqués,
  ressources récoltées, sorts lancés), tenu par le cœur, sauvegardé : base des
  classements avec la fortune, les biens possédés et la taille des guildes.
- `exemples/site/index.html` : page autonome qui lit l'API (essayée sur une autre
  origine que le jeu, ordinateur et smartphone). Documentation : `docs/API.md`.

### Étape 9a — ce qui existe (mode créateur : objets des cartes)

- **En jeu, pour les administrateurs** (bouton 🏗️, touche K) : calque qui montre
  tous les objets de la carte (contour coloré par classe, icône, nom, même les
  invisibles : points, zones, événements), panneau à gauche (en bas sur
  smartphone) avec modes « Choisir », « Marcher », « Poser ». Formulaire généré
  depuis les classes Tiled (`tilemap.Classes`) : nom, case et taille, propriétés
  typées (cases à cocher, nombres, listes, textes avec suggestions : objets,
  outils, clés, postes, monstres, PNJ nommés, événements). Déplacer (toucher la
  carte), dupliquer, supprimer ; liste des objets avec recherche.
- Classes modifiables : coffre, ressource, événement, PNJ nommé (`apparition_pnj`
  vers `module.id`), poste, point, zone, obstacle, zone de monstres. Portes et
  propriétés restent dans Tiled (liens entre cartes, actes) ; ellipses et polygones
  se déplacent seulement.
- **Écriture** (`tilemap.ApplyEdit`) : le .tmj est relu en JSON ordonné (ordre des
  clés et champs inconnus gardés, mêmes octets hors de la modification), l'objet
  est écrit comme le ferait Tiled (propriétés égales au défaut omises, `propertytype`
  des énumérations), la carte est rechargée sur une copie d'essai puis vérifiée avec
  les données du jeu (objet, monstre, PNJ, événement connus ; coffre verrouillé avec
  clé…) ; l'ancienne version part dans `historique-cartes/` (à côté de la base), le
  fichier est remplacé atomiquement. `Atlas.Replace` (verrou) remplace la carte.
- **Monde vivant** : `syncMap` retire les monstres d'une zone supprimée, les PNJ
  d'une apparition supprimée, l'état des ressources et coffres supprimés ; un coffre
  qui contient encore des objets ne se supprime pas ; un PNJ nommé posé apparaît
  aussitôt, une zone de monstres se peuple. Tous les joueurs de la carte la
  rechargent (`carte_modifiee`). Événement de bus `carte_modifiee`, journal.

### Étape 9b — ce qui existe (peinture des tuiles en jeu)

- Mode « 🖌️ Tuiles » du créateur : choix du calque (les calques cachés, comme
  `collisions`, s'affichent en transparence pendant qu'on les peint), outils
  pinceau, gomme, rectangle, remplissage (zone contiguë de la même tuile) et pipette ;
  palette tirée des tilesets de la carte (tuiles infranchissables marquées ⛔) ;
  annulation des 50 derniers coups.
- `tilemap.PaintTiles` : calque CSV/tableau ou base64 non compressé (un calque
  compressé est refusé avec la marche à suivre), GID vérifié contre les tilesets,
  10 000 cases au plus par opération ; même écriture sûre que les objets (JSON
  ordonné, essai de chargement, remplacement atomique) ; renvoie les cases changées
  et leur état précédent. Les collisions sont recalculées (carte rechargée).
- Archive dans `historique-cartes/` au plus une fois toutes les 10 minutes par
  carte pendant qu'on peint (chaque coup réécrit le fichier).
- Message `tuiles` à tous les joueurs : ceux de la carte la mettent à jour sans
  rechargement, les autres corrigent leur copie en cache ; le peintre reçoit
  l'état précédent pour annuler.

### Étape 9c — ce qui existe (événements écrits depuis le jeu)

- Mode « 📜 Scripts » du créateur et bouton « Écrire le script » d'un objet
  Événement : éditeur en blocs (`client/js/scripts.js`) de toutes les commandes et
  conditions, imbrication des choix et si/alors/sinon, monter/descendre/dupliquer/
  supprimer, suggestions (objets, cartes et leurs points, commandes et conditions
  Lua), vue JSON ; plein écran sur smartphone.
- Serveur : `events.Decode` (JSON strict), `events.Check` (mêmes vérifications qu'au
  chargement, erreurs et avertissements), `Library.With` (nouvelle bibliothèque avec
  l'événement remplacé, l'ancienne n'est pas touchée), `events.Save` (fichier
  existant ou `<nom>.json`, mise en forme, archive, remplacement atomique). Essai :
  l'événement est lancé tel quel sur le créateur. Utilisations listées (objets des
  cartes, dialogues de PNJ). Les créateurs reçoivent la liste des événements à jour.
- Messages jusqu'à 64 Kio pour les administrateurs (limite relevée à la connexion ou
  au changement de rôle), 4 Kio pour les autres.

### Étape 11a — ce qui existe (cible et niveaux)

- **Cible** : toucher un monstre (ou Tab : le plus proche, puis le suivant) le prend
  pour cible (`cibler` → `cible`) ; cercle rouge sous lui, cadre avec nom, niveau et
  vie ; il passe en tête des actions (la touche d'interaction le frappe, ou s'en
  approche s'il est loin) ; les sorts offensifs le visent (refus s'il est hors de
  portée), sinon le plus proche comme avant. Cible tombée ou partie : oubliée.
- **Expérience et niveaux** (`core.Niveau`, config `progression`) : l'expérience d'un
  monstre (`experience`, ou vie/4 + attaque + défense) est réduite face à un monstre
  de niveau inférieur et accrue face à un plus fort ; à chaque niveau, bonus de
  caractéristiques (`bonus_niveau`), vie et mana pleines, « Niveau N ! » au-dessus du
  personnage, événement `niveau`. Barre d'expérience dans le HUD, niveau dans la
  fiche. Objets (`niveau` : équiper, utiliser) et sorts (`niveau` : apprendre)
  peuvent demander un niveau. Monstres et personnages montrent leur niveau.
- Données : lapin 1, loup 3, sanglier 5 ; l'éclair demande le niveau 3. Classement
  public « niveaux ».

### Étape 11b — ce qui existe (combat entre joueurs, partage en groupe)

- `combat.jcj` : `zones` (objets Tiled `zone_jcj`, rectangle ; prévenu en y entrant
  et en sortant), `partout` ou `jamais` ; `jcj_niveau_min` (3) pour attaquer comme
  pour être attaqué ; pas entre membres d'un groupe, ni d'une guilde sauf
  `jcj_guilde`. Coups et sorts passent par `strike` (monstre ou personnage) ;
  l'attaqué prend son agresseur pour cible. Vaincu par un joueur : la part d'argent
  perdue (`perte_argent_pct`) va au vainqueur ; compteur `victoires_jcj`, événement
  `victoire_jcj`. Toucher un autre joueur le prend pour cible.
- Groupe : les membres présents sur la carte à moins de `societe.rayon_partage`
  cases (20) partagent l'argent (reste à celui qui abat), l'expérience (+10 % par
  membre en plus, divisée également) et, avec `partage_butin` = `hasard`, chaque objet
  du butin va à un membre tiré au sort (`vainqueur` : tout à celui qui abat).
- Village : une arène (`zone_jcj`, 2..7 × 22..25). Classe ajoutée au projet Tiled et
  au mode créateur.

### Étape 11c — ce qui existe (objets au sol, collisions dynamiques)

- **Objets au sol** (`core.AuSol`) : « Jeter au sol » pose la pile aux pieds du
  personnage (fusionnée avec une pile identique de la case) ; tout le monde voit
  l'icône et peut « Ramasser » (action `ramasser`, à 1,5 case, ce qui tient dans le
  sac) ; disparition après `inventaires.duree_au_sol_minutes` (120 minutes de jeu).
  Le butin qui ne tient pas dans le sac tombe là où le monstre est mort. Les
  documents (actes) ne se jettent pas.
- **Collisions dynamiques** : `tilemap.Overlay` (cases bloquées / libérées en plus de
  la carte), gardée quand la carte est remplacée ; `Walkable` en tient compte,
  `StaticWalkable` non. Le système `jeu.sol` (deux fois par seconde) bloque les cases
  des objets posés `bloquant` (le lit) et des ressources `bloquant` ; une ressource
  `bloquant` épuisée et masquée libère sa case, même si la tuile dessous bloque (arbre
  abattu). Village : chêne, hêtre, vieux pin et rocher sont bloquants.

### Étape 11d — ce qui existe (banque et coffre de guilde)

- Objet Tiled `banque` (guichet, icône 🏦) : actions « Mon compte » et « Coffre de
  la guilde X » (membres). Compte et coffre sont des `core.Conteneur` `Banque`
  (`Titulaire` ou `Guilde`), les mêmes à tous les guichets, avec objets
  (`taille_banque` 48, `taille_coffre_guilde` 60) et argent (`core.Bourse`, mouvements
  par le registre : dépôt/retrait journalisés comme transferts). Opérations
  `deposer_argent` / `retirer_argent` ; le panneau du coffre montre l'argent.
- Coffre de guilde : tout membre dépose ; retirer (objets ou argent) demande le rang
  `societe.retrait_coffre_guilde` (`officier` : chef et officiers ; `membre` : tous).
  Un personnage qui quitte la guilde ou s'éloigne du guichet voit le coffre se fermer.
- Village : « Banque du village » (17,13).

### Étape 11e — ce qui existe (donjons)

- Porte `niveau_min` : niveau requis pour passer (entrée de donjon).
- Coffre `personnel` : un exemplaire par personnage (`core.Conteneur.Titulaire`),
  rempli de `contenu`, et de nouveau toutes les `reappro_heures` heures de jeu
  (`Rempli`) : le trésor du donjon n'est pas raflé par le premier venu.
- Monstre `boss` : sa chute est annoncée à toute la carte (`boss_vaincu`).
- Module **donjon** et carte **crypte** (30 × 20, trois salles) : entrée gardée au
  niveau 3 à l'est du village (38,17), squelettes (niv. 4) dans l'ossuaire,
  chauves-souris (niv. 2), la Liche (boss niv. 8, réapparition 4 h) dans le tombeau,
  « Trésor d'Aldebert » personnel quotidien (élixirs, poussière d'âme), plaque
  (événement `plaque_crypte`). Butin : os, poussière d'âme, épée runique (niv. 5),
  amulette de la Liche (niv. 6).
- Pas d'instances (une copie de la carte par groupe) : la crypte est partagée ; les
  trésors personnels et les boss à longue réapparition jouent ce rôle.

### Étape 11f — ce qui existe (saisons et météo)

- `core.Ciel` (saison, temps, fin du temps actuel), sauvegardé avec le monde.
  Saison calculée du jour de jeu : printemps, été, automne, hiver, chacune de
  `meteo.jours_par_saison` jours.
- Système `jeu.ciel` : à l'échéance, tire le temps suivant selon la saison (clair,
  nuageux, pluie, orage, brouillard, neige — la neige seulement en hiver) pour 2 à 8 h
  de jeu ; annonce les changements de saison et de temps (événements `saison`, `meteo`).
- Effets dehors seulement (cartes sans la propriété `interieur`) : neige et orage
  ralentissent la marche ; la pluie arrose les cultures ; la saison règle la vitesse
  de pousse (printemps rapide, hiver très lent) ; une culture peut lister ses `saisons` (semis
  refusé hors saison, la graine est rendue).
- Conditions d'événement `saison` et `meteo` ; Lua `jeu.heure()` rend aussi saison et
  temps, `jeu.meteo([temps[, heures]])` lit ou impose le temps (console admin).
- Client : l'heure du HUD montre la saison et le temps ; teinte de saison, nuages,
  brouillard, pluie, neige et éclairs d'orage dessinés au-dessus de la carte, sauf à
  l'intérieur (maison, crypte).
- Protocole : `heure` porte `saison` et `meteo` ; l'API publique `/api/v1/statut` aussi.

### Étape 11g — ce qui existe (identité et permis)

- Deux papiers de plus au registre (`core.document`) : **pièce d'identité** (gratuite,
  une par personnage ; la lire montre nom, niveau et guilde actuels) et **permis**
  (`titulaire`, `permis`, `expire` : dernier jour valable, 0 = sans limite). Copies
  papier `core.piece_identite` 🪪 et `core.permis` 📃, comme les actes.
- Permis déclarés par les modules (`permis.json` : nom, prix, durée, niveau minimal).
  Fournis : licence d'armurier (équipement : bouclier, armure de cuir), permis de chasse
  (bestiaire : 7 jours, pour le sanglier).
- Notaire : entrée « Papiers et permis » (établir sa pièce d'identité, demander ou
  renouveler un permis, lire ou recopier ses papiers). Pas de permis sans pièce
  d'identité.
- Exigences : champ `permis` des recettes (affiché dans l'artisanat) et des monstres ;
  propriété `permis` des portes et ressources Tiled ; condition d'événement `permis` ;
  Lua `jeu.permis`, `jeu.donner_permis`, `jeu.retirer_permis` (retrait par un
  administrateur depuis la console). Événement `permis_delivre`.

### Étape 11h — ce qui existe (besoins des PNJ)

- `besoins` des PNJ nommés (`pnj.json`) : niveau 0 → 100 qui monte avec le temps de
  jeu ; au seuil, le PNJ quitte son emploi du temps pour aller le combler (lieu,
  activité, durée), puis y revient. Le sommeil passe avant ; une activité de l'emploi
  du temps peut combler un besoin (`satisfait_par` : dormir repose).
- Les joueurs peuvent combler un besoin en offrant un objet du bon tag (action
  `offrir`). Événement `pnj_besoin`, condition de dialogue `besoin`, Lua `jeu.besoin`.
- Contenu : Bertrand a faim (nourriture ; il glisse deux pièces de pourboire,
  `hooks.lua`) et se fatigue, Odon a soif (fruit), Minou réclame de la viande.
- Administration : colonne « Besoins » et besoin en cours dans l'onglet PNJ.

### Étape 11i — ce qui existe (rôle créateur, portes et propriétés en jeu)

- Rôle de compte **`createur`** (`accounts.CanCreate`) : mode créateur en jeu (objets,
  tuiles, scripts) sans modération ni interface d'administration ; les administrateurs
  le gardent. Choix du rôle dans l'onglet Comptes et par `-role "Nom=createur"`.
- **Portes** modifiables en jeu : carte et point cibles vérifiés (points de la carte
  cible proposés dans le formulaire), `niveau_min`, `permis`. Un point qui sert
  d'arrivée à une porte ne peut être supprimé ni renommé (le démarrage échouerait).
- **Propriétés** modifiables en jeu : type, prix, loyer, carte intérieure vérifiés ;
  un bien posé crée son entité (à vendre ou à louer aussitôt), le prix et le loyer d'un
  bien de la commune suivent la carte ; un bien vendu ou loué ne se supprime pas.

### Étape 11j — ce qui existe (notaire paginé, sauvegarde incrémentale, HTTPS)

- **Notaire** : plus de limite à 8 biens ; les listes (acheter, louer, vendre, actes,
  permis, papiers, acheteurs) se découpent en pages de 7 avec « Suivants ▸ (n de
  plus) » (`pages`), dans la limite de 9 options par choix.
- **Sauvegarde incrémentale** (`sqlitestore`) : la base garde l'empreinte
  (`maphash`) de chaque composant écrit ou chargé ; une sauvegarde n'écrit que les
  entités et composants ajoutés, modifiés ou supprimés, toujours dans une seule
  transaction. Première sauvegarde d'une base non chargée : complète. Le journal
  indique `écrits`, `supprimés`, `complète` (`persistence.SaveReporter`).
- **HTTPS** natif (`reseau.https`) : certificat PEM relu quand il change, ou
  Let's Encrypt automatique (`autocert`, défi TLS-ALPN sur 443 ou HTTP-01 via la
  redirection) ; redirection HTTP → HTTPS facultative. HTTP/1.1 seulement (WebSocket).
  L'administration reste en HTTP sur son port privé.

### Reporté à plus tard (prévu au §4, non fait aux étapes 1 à 5)

- ~~Météo et saisons~~ : fait à l'étape 11f.
- Bus d'événements + tags : avec le chargeur de modules (étape 5). Pour l'instant les
  changements de période et de jour sont seulement journalisés.
- ~~Sauvegarde incrémentale~~ : fait à l'étape 11j.
- Rechargement à chaud des cartes (aujourd'hui : au démarrage) : avec l'administration.
- Passage d'une porte (téléportation) : c'est une action, étape 4 ; les données sont prêtes.
- Chemins entre cartes (passer par les portes) et évitement entre entités.
- Modèles d'objets Tiled (templates) et objets tournés.
- Envoi des seules différences d'état et limitation au champ de vision (aujourd'hui :
  toute la carte à chaque tick, suffisant pour de petites cartes).
- Sprites LPC (personnages en calques, animations de marche).
- API HTTP + WebSocket public en lecture seule pour le site.
- ~~HTTPS~~ : natif à l'étape 11j (un relais reste possible).
- ~~Conditions « permis requis » sur les actions~~ : fait à l'étape 11g.
- **Vente** d'un bien entre joueurs, baux à durée fixe, préavis, caution : module
  Immobilier, étape 7. Transferts d'argent entre joueurs (don, paiement) : étape 7.
- ~~Permis et pièces d'identité dans le registre~~ (11g) ; ~~menus du notaire de plus
  de 8 biens~~ (11j).
- Société : banque et coffre de guilde, terres de guilde, partage du butin en groupe,
  sourdine et signalement, canal commerce, emotes.
- Combat entre joueurs (zones, consentement, prison), objets au sol, expérience et
  niveaux, monstres sur d'autres cartes (donjons), ciblage manuel, sorts de zone,
  écoles de magie et apprentissage auprès d'un maître.
- Saisons pour les cultures, maladies, mort des bêtes non nourries, reproduction ;
  animaux qui suivent le joueur ; vol de récoltes (module crime).
- Objets posés **bloquants** (une cabane qui empêche de passer) : nécessite des
  collisions dynamiques dans la recherche de chemin.
- Objets posés au sol (aujourd'hui « jeter » détruit l'objet) ; poids et encombrement ;
  objets uniques avec données propres (durabilité, inscription).
- Commande `attendre` et événements « en parallèle » (PNJ qui se déplacent selon un
  script).

## 9. Journal des décisions

- 2026-12-10 — Architecture validée (Whiteboard « Moteur jeu RP 2D – architecture »).
- 2026-12-10 — Serveur en Go plutôt que Node.js ; modules en JSON + Lua.
- 2026-12-10 — SQLite au départ ; le site passe par l'API du serveur (un seul écrivain).
- 2026-12-10 — Propriété et documents officiels intégrés au cœur pour limiter les dépendances.
- 2026-12-10 — Bots Ollama : option de fin de projet, joueurs à part entière, CPU 8 Go.
- 2026-12-10 — Graphismes : LPC au départ.
- 2026-12-10 — Étape 1 : **Go 1.26** minimum (exigé par `modernc.org/sqlite` v1.64).
- 2026-12-10 — Temps de jeu en ms entières et parcours des entités dans un ordre stable :
  la simulation est déterministe, une reprise retombe exactement au même état.
- 2026-12-10 — Pas de rattrapage du temps hors ligne : après un arrêt, le monde reprend à
  l'instant sauvegardé (le serveur est censé tourner 24 h/24). Rattrapage possible plus
  tard si besoin.
- 2026-12-10 — Sauvegarde complète en une seule transaction (tout ou rien) ; base dans
  `meta` (tick, temps de jeu, prochain identifiant), `entites`, `composants` (JSON).
- 2026-12-10 — Composants dormants : les données d'un composant dont le type n'est pas
  chargé (module désactivé) sont conservées et resauvegardées telles quelles, puis
  réveillées à la réactivation (« désactiver ≠ supprimer »).
- 2026-12-10 — Une donnée sauvegardée qui ne correspond plus à son composant (champ
  inconnu) bloque le démarrage au lieu d'être perdue en silence.
- 2026-12-10 — Un système qui plante est journalisé et le monde continue. Au-delà d'une
  seconde de retard, les ticks manqués sont abandonnés plutôt que rattrapés d'un coup.
- 2026-12-10 — Configuration en JSON (aucune dépendance), clés en français. Code : noms
  en anglais (convention Go), commentaires, journaux et messages en français.
- 2026-12-10 — Étape 2 : cartes en **JSON (.tmj)** uniquement ; les .tmx sont ignorés avec
  un avertissement. Le nom de fichier est le nom de la carte.
- 2026-12-10 — Types personnalisés Tiled définis dans le code Go ; le fichier projet Tiled
  est généré (une seule source de vérité, conforme au principe 6).
- 2026-12-10 — Coordonnées : cases entières, (0, 0) en haut à gauche ; positions
  continues en cases, le centre de la case (x, y) étant (x+0,5 ; y+0,5).
- 2026-12-10 — Déplacements en temps réel (cases par seconde réelle), besoins en temps de
  jeu (par heure de jeu).
- 2026-12-10 — Une carte invalide empêche le démarrage (mieux qu'un monde à moitié chargé).
- 2026-12-10 — Étape 3 : WebSocket avec `github.com/coder/websocket`. Phaser **3.90** (dernière
  version 3, bien connue) plutôt que la 4 ; client en modules JS natifs, sans npm ni
  outil de construction, embarqué dans l'exécutable.
- 2026-12-10 — Le client web et le WebSocket de jeu partagent le même port (par défaut
  8080) ; l'administration aura son port privé à part (étape 8).
- 2026-12-10 — Inscription libre par défaut : le premier `connexion` avec un nom libre
  crée le compte (réglable : `comptes.inscription_libre`).
- 2026-12-10 — Compte ≠ personnage : un compte a plusieurs personnages (maximum réglable),
  un seul en jeu à la fois (protocole v2).
- 2026-12-10 — Le clavier est géré par le client web lui-même (Phaser n'intercepte plus
  les touches, ce qui bloquait la saisie de Z, Q, S, D) ; les touches sont réglables et
  identifiées par la lettre imprimée (AZERTY comme QWERTY).
- 2026-12-10 — Le jeu doit rester jouable sur smartphone : chaque écran est vérifié aussi
  en émulation mobile.
- 2026-12-10 — Les joueurs sont des entités persistantes du monde ; « connecté » n'est
  pas persistant.
- 2026-12-10 — Étape 4 : événements en **listes de commandes JSON** façon RPG Maker
  (éditables à la main, puis par un éditeur visuel ; Lua s'y branchera à l'étape 5),
  plutôt que des scripts Lua dès maintenant.
- 2026-12-10 — Interrupteurs et variables : du personnage par défaut, du monde avec
  `"portee": "monde"` ; stockés dans l'ECS (donc sauvegardés avec le monde).
- 2026-12-10 — Les actions sont calculées par le serveur et proposées au client ; le
  client ne peut demander qu'une action de cette liste (pas de triche, et des boutons
  tout prêts pour le téléphone).
- 2026-12-10 — Les portes se franchissent au contact ; un état d'événement en cours n'est
  pas sauvegardé (un redémarrage pendant un dialogue l'abandonne).
- 2026-12-10 — Étape 5 découpée en trois PR : 5a chargeur de modules, 5b objets et
  inventaires, 5c monnaie, transactions et propriété.
- 2026-12-10 — Un interpréteur Lua par module (isolation, désactivation propre) ; pas
  d'accès fichiers/système ; délai maximal par appel.
- 2026-12-10 — Activation des modules par `config.json` en attendant l'administration ;
  rechargement à chaud par SIGHUP.
- 2026-12-10 — Données des modules : un composant unique `core.donnees_modules` rangé par
  identifiant de module (chaque module ne voit que les siennes).
- 2026-12-10 — Référence à un module absent dans un événement = avertissement, pas erreur.
- 2026-12-10 — Étape 5b : objets identifiés `module.objet` et décrits par des tags ;
  icônes en emoji en attendant les graphismes.
- 2026-12-10 — Les coffres des cartes deviennent des entités à la première ouverture
  (contenu de départ dans Tiled), donc sauvegardés comme le reste du monde.
- 2026-12-10 — Un objet d'un module désactivé est conservé (inutilisable) plutôt que
  supprimé.
- 2026-12-10 — Étape 5c : journal de la monnaie dans la base, écrit avec le monde dans
  une seule transaction ; idempotent par numéro de transaction.
- 2026-12-10 — Trois types de propriété demandés : maison (toute la carte intérieure),
  terrain agricole, terrain constructible ; propriétaire et locataire y posent et
  ramassent librement les objets autorisés pour le type (réglable).
- 2026-12-10 — Achat et location à la commune dès maintenant ; entre joueurs à l'étape 7.
- 2026-12-10 — Étape 5d : achat et location chez un PNJ notaire qui établit des actes
  officiels ; location de son bien à un autre joueur ; le registre fait foi, la copie
  papier n'est qu'une référence (pas de falsification possible).
- 2026-12-10 — Étape 6 découpée : 6a récolte et artisanat, 6b ferme et élevage, 6c
  équipement, alchimie et effets temporaires.
- 2026-12-10 — Recettes et ressources désignent outils, postes et ingrédients par
  **tags** (« n'importe quel bois », « une hache ») : un module peut ajouter une hache en
  fer sans toucher aux recettes existantes.
- 2026-12-10 — Repousse des ressources calculée à la lecture (heure de jeu stockée), pas
  par un système à chaque tick ; l'état d'une ressource n'existe qu'après sa première
  récolte.
- 2026-12-10 — Postes de travail publics (objet Tiled `poste`) en plus des établis
  posés : un joueur sans propriété peut fabriquer au village.
- 2026-12-10 — Étape 6b : semer et installer un animal réutilisent « poser » (mêmes
  droits, mêmes règles de tags) ; cultures et animaux sont des entités à part entière,
  pas des objets posés. Seuls le propriétaire et le locataire du terrain récoltent
  (le vol de récolte relèvera du module crime).
- 2026-12-10 — Arrosage et repas valent un jour de jeu : pas de mort des plantes ni des
  bêtes pour l'instant (elles attendent), pour ne pas punir les joueurs absents.
- 2026-12-10 — Étape 6c : caractéristiques = base + équipement + effets, recalculées
  à la demande (pas stockées) ; la vie seule est stockée. Pas de mort avant le combat
  (vie minimale 1). Effets non cumulables : les relancer prolonge.
- 2026-12-10 — L'alchimie n'est pas un système à part : ce sont des recettes à un
  poste « alambic » qui produisent des objets à effet.
- 2026-12-10 — Une ressource épuisée garde ses collisions (le décor est seulement caché
  chez le client) : les collisions dynamiques viendront avec les objets bloquants.
- 2026-12-10 — Étape 7 découpée : 7a combat, 7b magie, 7c économie entre joueurs, 7d
  immobilier entre joueurs, 7e société.
- 2026-12-10 — Combat 7a : contre les monstres seulement (pas de combat entre joueurs
  pour l'instant) ; tomber ne fait perdre qu'un peu d'argent (réglable), jamais les
  objets ; le butin va dans le sac (pas d'objets au sol). Les monstres réapparus après
  un redémarrage du serveur reviennent aussitôt.
- 2026-12-10 — Magie 7b : la recharge des sorts est en secondes réelles (combat), les
  autres durées en temps de jeu ; un sort offensif vise le monstre le plus proche
  (pas de ciblage manuel pour l'instant) ; recharges non sauvegardées.
- 2026-12-10 — Économie 7c : un seul mécanisme d'échange sert au don, au paiement et
  au troc ; pas de commande de don séparée. Les étals vendent même vendeur absent.
- 2026-12-11 — Bots Ollama (étape 10) annulés. Étape 11 : toutes les tâches
  reportées, découpées en 11a à 11j (une PR chacune).
- 2026-12-11 — 11j : sauvegarde incrémentale par comparaison d'empreintes dans la
  base plutôt qu'un suivi des modifications dans l'ECS (aucun système à instrumenter,
  impossible d'oublier une écriture) ; l'instantané reste complet, seules les
  écritures disque diminuent. HTTPS natif en plus du relais, pour un serveur seul sur
  une machine ; Let's Encrypt par `golang.org/x/crypto/acme/autocert` (première
  dépendance hors SQLite, WebSocket et Lua). Pagination du notaire dans les menus
  existants (pages imbriquées) plutôt qu'un nouvel écran.
- 2026-12-11 — Rôle créateur 11i : rôle à part, hors de l'échelle de modération (un
  créateur ne modère pas, un modérateur ne construit pas) ; les portes et propriétés,
  laissées à Tiled en 9a, s'éditent en jeu avec les gardes qui manquaient (point
  d'arrivée protégé, bien vendu protégé).
- 2026-12-11 — Besoins des PNJ 11h : quelques besoins déclarés par PNJ plutôt
  qu'un modèle complet (faim, soif, sommeil pour tous) ; ils interrompent l'emploi du
  temps mais jamais le sommeil, et les joueurs peuvent les combler (lien social simple
  avec les habitants). Pas d'économie du PNJ (il ne paie pas son repas).
- 2026-12-11 — Identité et permis 11g : le registre fait foi (comme pour les actes) ;
  porter la copie n'est pas exigé, ce qui évite qu'un sac plein ou un vol retire un
  droit. Se défendre contre un gibier protégé reste permis. Retrait d'un permis par la
  console Lua plutôt qu'un écran d'administration dédié.
- 2026-12-11 — Saisons et météo 11f : un seul ciel pour tout le monde (pas de météo
  par carte ou par région) ; seules les cartes marquées `interieur` y échappent. Le
  temps est tiré au hasard selon la saison, donc imprévisible ; les tests le coupent
  (`meteo.active` faux) pour rester reproductibles.
- 2026-12-11 — Donjons 11e : carte partagée plutôt qu'instanciée (le monde
  persistant reste un seul monde ; les instances demanderaient de dupliquer cartes,
  monstres et événements par groupe). Trésors personnels pour l'équité.
- 2026-12-11 — JcJ 11b : par zones par défaut (le reste du monde reste sûr), avec un
  niveau minimal contre l'acharnement sur les débutants ; l'argent perdu revient au
  vainqueur plutôt que d'être détruit.
- 2026-12-11 — Niveaux 11a : un seul niveau par personnage, gagné au combat ;
  courbe géométrique simple et bonus fixes par niveau, réglables dans la
  configuration plutôt qu'un système de classes.
- 2026-12-11 — Mode créateur 9a : les objets posés en jeu sont écrits dans les
  fichiers Tiled (source unique, versionnée, rouvrable dans Tiled) plutôt que
  stockés dans la base à côté de la carte. Réservé aux administrateurs (pas de
  rôle « créateur » séparé pour l'instant). Les portes et propriétés restent dans
  Tiled. Étape 9 découpée : 9a objets des cartes ; à venir 9b peinture des tuiles,
  9c événements et dialogues écrits depuis le jeu.
- 2026-12-11 — API publique 8d : servie par le port du jeu (rien de plus à ouvrir sur
  Internet), en lecture seule, depuis une copie recalculée périodiquement dans la
  boucle plutôt qu'à chaque requête : coût fixe quel que soit le trafic du site, pas
  de risque pour la simulation. Pas de clé d'accès : seules des données publiques
  sont exposées. Versionnée (`/api/v1/`) pour pouvoir évoluer sans casser les sites.
- 2026-12-11 — PNJ 8c : PNJ nommés dans les modules (`pnj.json`), placés sur les cartes
  par Tiled comme le reste ; emploi du temps par plages horaires et lieux nommés
  (points, zones) plutôt qu'un script Lua par PNJ — les réactions particulières passent
  par les dialogues, les commandes Lua et l'événement `pnj_activite`. Pas de « besoins »
  (faim, sommeil) simulés pour l'instant : les villageois du monde de test les gardent.
  La console Lua tourne dans la boucle (monde réel, 1 s au plus), réservée aux
  administrateurs, plutôt qu'une copie du monde : c'est ce qu'on veut tester.
- 2026-12-11 — Étape 8 découpée : 8a administration et modération, 8b éditeur de
  données web, 8c éditeur de PNJ, 8d API publique pour un site.
- 2026-12-11 — Éditeur 8b : formulaires pour les champs simples, JSON pour les champs
  composés et les événements (avec aperçu), plutôt qu'un éditeur visuel complet de
  dialogues ; la validation est celle du serveur (rechargement à blanc), une seule
  source de vérité.
- 2026-12-11 — Administration 8a : mêmes comptes que le jeu (un rôle en plus), pas de
  compte d'administration séparé ; port privé à part, jamais exposé ; la page est
  embarquée comme le client. Les modules activés depuis l'administration sont écrits
  dans `config.json` (source unique de la configuration).
- 2026-12-11 — Société 7e : les groupes ne survivent pas à un redémarrage (ils durent
  une session de jeu), les guildes si. Pas encore de modération (sourdine,
  signalement) : elle viendra avec l'administration (étape 8), le journal du serveur
  garde déjà tout.
- 2026-12-11 — Immobilier 7d : la caution est gardée par le notaire (séquestre
  traçable dans le grand livre, pas de pièces qui disparaissent) ; un bien vendu garde
  son locataire ; seul le locataire peut quitter un bail à durée fixe avant son terme.
- 2026-12-10 — L'état envoyé est complet (toute la carte), sans différences : simple et
  robuste ; à optimiser quand les cartes ou le nombre de joueurs grossiront.
