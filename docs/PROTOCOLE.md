# Protocole de jeu — version 8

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

1. Le client ouvre le WebSocket et envoie **`connexion`** (compte + mot de passe) dans
   les 20 secondes.
2. Le serveur répond **`compte`** (liste des personnages du compte) ou **`erreur`**
   (fatale, puis fermeture).
3. Le client envoie **`choisir_personnage`** ou **`creer_personnage`** ; le serveur
   répond **`bienvenue`** (ou `erreur` non fatale : nom pris, maximum atteint…).
4. Le serveur envoie **`carte`** (puis à chaque changement de carte) et **`etat`** à
   chaque tick (10 fois par seconde par défaut).
5. Le serveur envoie **`actions`** quand la liste des actions possibles change (objets
   et personnages à portée).
6. Le client envoie **`deplacer`**, **`marcher`**, **`action`**, **`ping`** quand il veut,
   et **`changer_personnage`** pour revenir à l'étape 2.
7. Pendant un événement, le serveur envoie **`dialogue`** (message ou choix) ; le client
   répond **`dialogue_suite`** ; **`fin_dialogue`** clôt l'événement. Le personnage ne
   peut pas se déplacer pendant un dialogue.

Un compte peut avoir plusieurs personnages (`comptes.personnages_max`), un seul en jeu à
la fois. Une seconde connexion au même compte remplace la première (qui reçoit une
erreur fatale). Quand le joueur se déconnecte ou change de personnage, le personnage
reste dans le monde mais devient invisible ; il le retrouve ensuite.

Les noms de comptes et de personnages ne tiennent pas compte de la casse (« Aldric » et
« aldric » sont le même nom). Les noms de personnages sont uniques dans tout le monde.

## Client → serveur

| type | champs | effet |
|---|---|---|
| `connexion` | `compte`, `mot_de_passe` | Ouvre la session. Un nom de compte libre crée le compte si l'inscription est libre. Nom : 3 à 20 caractères (lettres, chiffres, espace, `-`, `'`) ; mot de passe : 6 caractères au moins. |
| `choisir_personnage` | `id` | Entrer dans le monde avec ce personnage du compte. |
| `creer_personnage` | `nom` | Créer un personnage (mêmes règles de nom) et entrer dans le monde. |
| `changer_personnage` | — | Quitter le monde et revenir à la liste (`compte`). |
| `deplacer` | `x`, `y` (case) | Aller à cette case par le plus court chemin. Ignoré si inaccessible. |
| `marcher` | `dx`, `dy` (-1, 0 ou 1) | Marcher dans cette direction, case par case ; `0, 0` = s'arrêter (au centre de la case). |
| `action` | `action`, `cible` | Exécuter une action reçue dans `actions` (valeurs renvoyées telles quelles). Refusée si elle n'est plus possible. |
| `dialogue_suite` | `choix` | Continuer après un message, ou choisir une option (numéro à partir de 0). |
| `objet` | `operation`, `case`, `vers`, `emplacement`, `quantite` | Opérations : `utiliser` (case du sac ; pour un document : le lire), `equiper` (case), `desequiper` (emplacement), `jeter` (case, quantite ; tout par défaut : posé au sol), `ranger` (case → vers, dans le sac), `prendre` (case du coffre ouvert → sac), `deposer` (case du sac → coffre ouvert), `poser` (case du sac → case `x`, `y` de la carte, voisine du personnage, sur un bien dont il est propriétaire ou locataire), `fermer_conteneur`, `deposer_argent` / `retirer_argent` (quantite : pièces, compte ou coffre de guilde ouvert à la banque). |
| `fabriquer` | `recette` | Fabriquer la recette (identifiant reçu dans `recettes`). En cas d'impossibilité, le serveur répond par une `notification` qui dit ce qui manque. |
| `echange` | `operation`, `cible`, `case`, `quantite`, `montant`, `article` | Échange entre joueurs : `proposer` (cible = `entite:N`, joueur à 3 cases au plus), `accepter` / `refuser` (demande reçue), `offrir` (case du sac, quantité ; tout par défaut), `retirer` (numéro dans son offre), `argent` (montant), `valider`, `annuler`. Toute modification annule les validations ; l'échange se fait quand les deux ont validé. Les copies d'actes ne s'échangent pas. |
| `boutique` | `operation`, `case`, `quantite`, `prix`, `article` | Étal ouvert (action `boutique`) : le vendeur `ajouter` (case, quantité, prix à l'unité), `retirer` (article), `prix` (article, prix) ; un autre joueur `acheter` (article, quantité) ; `fermer`. |
| `dire` | `canal`, `texte`, `a` | Parler (un texte commençant par « / » est une commande de modération, réservée aux modérateurs et administrateurs : `/annonce`, `/expulser`, `/muet`, `/parole`) : `local` (joueurs à `societe.rayon_local` cases), `monde`, `groupe`, `guilde`, `prive` (`a` = nom du personnage, casse ignorée). 200 caractères au plus ; 5 messages d'affilée puis un toutes les 2 secondes. |
| `groupe` | `operation`, `cible` | `inviter` (cible `entite:N`), `accepter`, `refuser`, `quitter`, `exclure` et `chef` (cible ; chef du groupe seulement). Les groupes ne sont pas sauvegardés. |
| `guilde` | `operation`, `cible`, `nom` | `fonder` (nom, 3 à 30 caractères, prix `societe.cout_guilde`), `inviter` (chef ou officier), `accepter`, `refuser`, `quitter`, `exclure` (rang inférieur), `promouvoir` / `retrograder` (chef ; promouvoir un officier lui cède la direction). |
| `cibler` | `cible` (`entite:N`, vide : aucune) | Choisir sa cible (un monstre de sa carte). Réponse : `cible`. |
| `lancer` | `sort` | Lancer un sort connu (voir `sorts` dans `personnage`). Refusé en silence pendant sa recharge ; notification si le mana manque ou si aucune cible n'est à portée. |
| `ping` | `n` | Le serveur répond `pong` avec le même `n`. |
| `createur` | `createur` {`op`, `objet`, `classe`, `nom`, `x`, `y`, `w`, `h`, `deplacer`, `proprietes`} | Mode créateur (administrateurs) : `ouvrir`, `fermer`, `ajouter` (classe, nom, case, taille, propriétés), `modifier` (objet, nom, propriétés ; `deplacer` : nouvelle case et taille), `supprimer` (objet), `peindre` (`couche` ; `sorte` : `cases` avec `tuiles` [[x, y, gid]] — 250 cases par message au plus —, `rectangle` avec `x`, `y`, `w`, `h`, `tuile`, `remplissage` avec `x`, `y`, `tuile` ; gid 0 : effacer). `script_lire`, `script_ecrire`, `script_tester` (`script` : nom de l'événement, `contenu` : {"commandes": [...]}). Positions en cases. Réponse : `createur` (`tuiles` pour une peinture, `script` pour un événement). Un administrateur peut envoyer des messages de 64 Kio (4 Kio pour les autres). |

## Serveur → client

| type | champs |
|---|---|
| `compte` | `version_protocole`, `compte`, `nouveau` (compte créé à l'instant), `personnages` [{`id`, `nom`, `carte`}], `max` |
| `bienvenue` | `entite` (mon personnage), `nom`, `role` (joueur, createur, moderateur, admin) |
| `carte` | `nom`, `url` (carte au format Tiled JSON, tilesets intégrés, images sous `/monde/…`) |
| `etat` | `tick`, `heure` {`jour`, `heure`, `minute`, `periode`, `lumiere` 0→1, `saison`, `meteo`}, `entites` [{`id`, `nom`, `sprite`, `variante`, `x`, `y`, `joueur`, `vie` (en %, seulement si blessé), `guilde` (nom), `niveau` (personnage, ou monstre au niveau connu)}] |
| `cible` | `entite` : cible choisie (0 : aucune — refusée, tombée ou partie) |
| `niveau` | `entite`, `niveau` : un personnage de la carte passe un niveau |
| `actions` | `liste` [{`id` (examiner, ouvrir, parler, franchir, consulter, acheter, louer, rendre, ramasser, attaquer, echanger, inviter_groupe, boutique, recolter, travailler, cueillir, arroser, arracher, nourrir, collecter, reprendre — `travailler` : le client ouvre aussi son panneau Artisanat, sur les recettes du poste `poste` donné dans l'action), `libelle`, `cible`}] |
| `dialogue` | `nom` (qui parle, facultatif), `texte`, `choix` (liste vide pour un simple message), `saisie` {`min`, `max`} (facultatif : le joueur tape un nombre, renvoyé dans `choix` de `dialogue_suite`) |
| `combat` | `source`, `cible`, `degats`, `mort`, `soin`, `icone` (sort) : un coup porté ou un sort lancé sur la carte |
| `echange` | `etat` (demande, attente, ouvert, ferme), `autre` {`id`, `nom`}, `mien` et `sien` {`objets`, `argent`, `valide`}, `raison` (fermé) |
| `boutique` | `cible`, `nom`, `vendeur`, `gerant` (c'est le sien), `articles` [{`objet`, `quantite`, `prix`, `ref`}] — à l'ouverture et quand il change |
| `boutique_fermee` | — : étal fermé (ou joueur trop loin) |
| `parole` | `canal` (local, monde, groupe, guilde, prive, systeme), `de`, `de_id`, `a` (privé), `texte` |
| `invitation` | `genre` (groupe, guilde), `de`, `guilde` — à accepter ou refuser (60 s) |
| `groupe` | `chef`, `membres` [{`id`, `nom`, `vie`, `vie_max`, `carte`}] (vide : aucun groupe) |
| `guilde` | `nom` (vide : aucune), `rang`, `jour`, `membres` [{`id`, `nom`, `rang`, `en_ligne`}], `cout` |
| `en_ligne` | `joueurs` [{`id`, `nom`}] — personnages en jeu |
| `sort_lance` | `sort`, `recharge_s` : le sort est parti ; le client affiche sa recharge |
| `ressources` | `carte`, `epuisees` [numéros des objets Tiled `ressource` épuisés] — à l'arrivée sur une carte et quand la liste change |
| `fin_dialogue` | — |
| `notification` | `texte` : message court à afficher quelques secondes (envoyé par exemple par un module) |
| `objets` | `liste` [{`id`, `nom`, `description`, `icone`, `tags`, `pile_max`, `emplacement`, `utilisable`, `posable`, `bonus`, `soin`, `effet`, `guerit`, `recharge_minutes`, `mana`, `apprend`}], `effets` [{`id`, `nom`, `icone`, `description`, `duree_minutes`, `bonus`, `par_heure`}], `sorts` [{`id`, `nom`, `icone`, `description`, `mana`, `recharge_s`, `cible`, `portee`, `degats`, `soin`, `effet`, `guerit`}] : catalogue (à la connexion et après un rechargement des modules) |
| `personnage` | `vie`, `vie_max`, `mana`, `mana_max`, `caracteristiques` {nom: valeur}, `effets` [{`id`, `reste_minutes`}], `sorts` (identifiants des sorts connus), `niveau`, `xp`, `xp_suivant` (0 au niveau maximal) — envoyé quand il change |
| `inventaire` | `sac` [{`objet`, `quantite`, `ref`} ou {} pour une case vide ; `ref` : numéro au registre pour une copie de document (acte, bail, pièce d'identité, permis)], `equipement` {emplacement: {`objet`, `quantite`}}, `emplacements` (liste), `solde` (pièces), `proprietes` [{`nom`, `type`, `role`, `loyer`}] — envoyé quand il change |
| `recettes` | `liste` [{`id`, `nom`, `resultat`, `quantite`, `ingredients` [{`objet` ou `tag`, `quantite`, `possede`}], `outils` [{`tag`, `ok`}], `poste` (tag, facultatif), `poste_ok`, `possible`}] — envoyé quand il change (sac, poste à portée…) |
| `conteneur` | `cible`, `nom`, `cases` : coffre ouvert (à l'ouverture et quand il change) ; à la banque : `banque`, `argent`, `retrait` (le personnage peut retirer) |
| `conteneur_ferme` | — : coffre fermé (ou joueur trop loin) |
| `erreur` | `message`, `fatale` (le serveur ferme ensuite la connexion) |
| `pong` | `n` |
| `createur` | `actif`, `carte`, `objets` [{`id`, `classe`, `nom`, `forme` (point, rectangle, ellipse, polygone), `x`, `y`, `w`, `h` (cases), `proprietes`, `modifiable`}], `classes` [{`nom`, `aide`, `couleur`, `nom_obligatoire`, `point`, `membres` [{`nom`, `type`, `valeurs`, `defaut`, `obligatoire`, `aide`, `suggestions`}]}] et `suggestions` {clé: valeurs} (à l'ouverture), `selection` (objet créé ou modifié), `message`, `erreur` — à l'ouverture, au changement de carte et après chaque opération |
| `carte_modifiee` | `carte` : la carte a été modifiée en jeu ; le client la recharge (`/api/cartes/{nom}`) |
| `script` | `nom`, `existe`, `contenu` (le fichier), `utilisations` (objets des cartes, dialogues de PNJ), `avertissements`, `message`, `erreur` : réponse aux opérations `script_*` du créateur |
| `tuiles` | `carte`, `couche`, `cases` [[x, y, gid]] : tuiles repeintes en jeu (envoyé à tous ; le client met à jour sa copie de la carte), `avant` (au peintre seulement : état précédent, pour annuler) |

Un objet posé apparaît dans `etat` avec `sprite` = `objet:<identifiant>` (le client
l'affiche avec l'icône du catalogue) ; une culture ou un animal avec `sprite` =
`icone:<emoji>` (l'emoji change quand la culture pousse) ; un monstre avec `sprite` =
`monstre:<emoji>`.

Les positions `x`, `y` sont en cases (le centre de la case 3 est 3,5). `etat` contient
toutes les entités visibles de la carte du joueur (pas des différences).

## Exemple

```
→ {"type":"connexion","compte":"perceval","mot_de_passe":"graal123"}
← {"type":"compte","version_protocole":7,"compte":"perceval","nouveau":true,"personnages":[],"max":3}
→ {"type":"creer_personnage","nom":"Perceval"}
← {"type":"bienvenue","entite":6,"nom":"Perceval"}
← {"type":"carte","nom":"village","url":"/api/cartes/village"}
← {"type":"etat","tick":812,"heure":{"jour":1,"heure":8,"minute":2,"periode":"jour","lumiere":1},
   "entites":[{"id":6,"nom":"Perceval","sprite":"joueur","x":20.5,"y":15.5,"joueur":true}, …]}
→ {"type":"deplacer","x":20,"y":14}
← {"type":"actions","liste":[{"id":"examiner","libelle":"Examiner « panneau »","cible":"objet:village:7"}]}
→ {"type":"action","action":"examiner","cible":"objet:village:7"}
← {"type":"dialogue","nom":"Panneau","texte":"« Bienvenue au village ! »","choix":[]}
→ {"type":"dialogue_suite"}
← {"type":"fin_dialogue"}
```

## Routes HTTP

| Route | Contenu |
|---|---|
| `/` | Client web |
| `/ws` | WebSocket de jeu |
| `/api/cartes/{nom}` | Carte prête pour le client |
| `/monde/…` | Images des tilesets (dossier `cartes.ressources`) |
