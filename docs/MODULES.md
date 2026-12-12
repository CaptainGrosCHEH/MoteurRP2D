# Écrire un module

Tout le gameplay arrive par des **modules** : un dossier par module dans `modules/`,
avec un manifeste JSON et des scripts **Lua**. Chaque module tourne dans son propre
interpréteur Lua, isolé des autres.

```
modules/<id>/
  module.json   identité, dépendances, réglages
  objets.json   objets déclarés par le module (facultatif)
  hooks.lua     réactions aux événements du monde (tous les .lua sont chargés,
                par ordre alphabétique)
```

## Activer, désactiver, régler

Dans `config.json` (l'administration prendra le relais à l'étape 8) :

```json
"modules": {
  "dossier": "modules",
  "actifs": ["accueil", "cloches"],
  "reglages": {
    "cloches": {"heure_debut": 7, "heure_fin": 21}
  }
}
```

- `./moteurrp2d -modules` liste les modules disponibles, leur état et leurs réglages.
- `./moteurrp2d -verifier-cartes` charge aussi les modules actifs et signale les erreurs.
- **Rechargement à chaud** : `systemctl reload moteurrp2d` (ou `kill -HUP <pid>`) relit
  la section `modules` de la configuration, recharge les modules et les événements,
  **sans arrêter le monde**. En cas d'erreur, l'ancienne version reste en place.
- **Désactiver n'est pas supprimer** : les données d'un module désactivé restent dans la
  sauvegarde et réapparaissent quand on le réactive.

## module.json

```json
{
  "id": "cloches",
  "nom": "Cloches du village",
  "version": "1.0.0",
  "description": "Les cloches sonnent les heures pendant la journée.",
  "requires": [],
  "optional": ["accueil"],
  "reglages": {
    "heure_debut": {"type": "nombre", "defaut": 7, "description": "première heure sonnée"}
  }
}
```

- `id` : minuscules, chiffres et `_` ; c'est aussi le nom du dossier.
- `requires` : modules **obligatoires** (à éviter : un module doit pouvoir vivre seul).
- `optional` : modules utilisés **s'ils sont actifs** (`jeu.actif("accueil")`).
- `reglages` : types `nombre`, `texte`, `booleen`.

## objets.json

```json
{
  "objets": [
    {"id": "pomme", "nom": "Pomme", "icone": "🍎", "description": "Croquante.",
     "tags": ["nourriture", "fruit"], "pile_max": 20, "consommable": true},
    {"id": "hache", "nom": "Hache", "icone": "🪓",
     "tags": ["outil:hache"], "emplacement": "main_droite"}
  ]
}
```

| Champ | Rôle |
|---|---|
| `id` | Court ; l'objet s'appelle ensuite `<module>.<id>` (ici `base.pomme`) |
| `nom`, `description`, `icone` | Affichage (l'icône est un emoji en attendant les graphismes) |
| `tags` | Ce que l'objet **est** : `nourriture`, `outil:hache`, `cle:maison`… Les règles s'appuient sur les tags, pas sur les identifiants. |
| `pile_max` | Nombre par case (1 par défaut : non empilable) |
| `emplacement` | S'équipe : `tete`, `cou`, `torse`, `mains`, `jambes`, `pieds`, `main_droite`, `main_gauche`, `anneau` |
| `utilisable` | Propose « Utiliser » (publie `objet_utilise`) |
| `posable` | Peut être posé sur une propriété (selon ses tags et le type de bien). Avec le tag `commerce`, l'objet posé devient un **étal** où son propriétaire met des objets en vente. |
| `consommable` | Utilisable, et disparaît quand on l'utilise |
| `bonus` | Caractéristiques ajoutées tant que l'objet est équipé : `{"defense": 2, "vitesse": 0.2}` (vitesse : 0,2 = +20 %) |
| `soin` | Points de vie rendus quand on l'utilise (négatif : perdus) |
| `effet` | Effet temporaire lancé quand on l'utilise (`alchimie.rapidite`) |
| `guerit` | Tags des effets retirés quand on l'utilise (`["poison"]`) |
| `niveau` | Niveau du personnage requis pour l'équiper ou l'utiliser |
| `bloquant` | Posé sur une propriété, il bloque le passage (lit, armoire…) |
| `recharge_minutes` | Minutes de jeu avant de pouvoir réutiliser un objet du même type |
| `mana` | Mana rendu quand on l'utilise |
| `apprend` | Sort appris quand on l'utilise (`magie.boule_feu`) ; l'objet n'est pas consommé si le sort est déjà connu. Un tag `parchemin` fait afficher « Lire ». |

Caractéristiques connues du cœur : `vie_max`, `vitesse` (multiplie la vitesse de
marche), `recolte` (objets en plus à chaque récolte), `mana_max`, `mana_regen` (par
heure de jeu), `magie` (dégâts en plus des sorts). Les autres (`force`, `defense`,
`magie`…) sont libres : affichées, et utilisées par le combat plus tard.

Un objet d'un module désactivé reste dans les sacs et les coffres (affiché « objet
inconnu », inutilisable) et redevient normal quand le module est réactivé.

## recettes.json

```json
{
  "recettes": [
    {"id": "planches", "nom": "Scier des planches", "resultat": "artisanat.planche", "quantite": 2,
     "ingredients": [{"objet": "artisanat.bois", "quantite": 1}], "poste": "poste:etabli"},
    {"id": "cloture", "nom": "Clôture", "resultat": "base.cloture", "quantite": 2,
     "ingredients": [{"tag": "materiau:bois", "quantite": 2}]},
    {"id": "chaise", "nom": "Chaise", "resultat": "base.chaise",
     "ingredients": [{"objet": "artisanat.planche", "quantite": 3}],
     "outils": ["outil:hache"], "poste": "poste:etabli"}
  ]
}
```

| Champ | Rôle |
|---|---|
| `id` | Court ; la recette s'appelle ensuite `<module>.<id>` |
| `nom` | Affiché dans le panneau Artisanat |
| `resultat`, `quantite` | Objet fabriqué (de n'importe quel module actif) et nombre (1 par défaut) |
| `ingredients` | Consommés. Chacun : soit `objet` (identifiant précis), soit `tag` (n'importe quel objet qui le porte) ; `quantite` (1 par défaut) |
| `outils` | Tags d'objets à avoir dans le sac ou équipés ; non consommés |
| `poste` | Tag d'un poste de travail à une case au plus : objet posé (un établi chez soi) ou objet Tiled `poste` (établi communal) |
| `permis` | Permis exigé (`module.id`, voir `permis.json`) ; la recette est impossible sans lui |

Les recettes s'affichent dans l'ordre du fichier. Une recette qui utilise l'objet d'un
module absent est écartée avec un avertissement (visible avec `-verifier-cartes`). La
fabrication est atomique : s'il manque un ingrédient ou la place pour le résultat,
rien ne change.

## effets.json

```json
{
  "effets": [
    {"id": "rapidite", "nom": "Rapidité", "icone": "⚡", "description": "Vous marchez bien plus vite.",
     "duree_minutes": 120, "bonus": {"vitesse": 0.5}},
    {"id": "poison", "nom": "Empoisonnement", "icone": "🤢", "duree_minutes": 180,
     "par_heure": {"vie": -8}, "tags": ["poison"]}
  ]
}
```

`duree_minutes` : en minutes de jeu. `bonus` : comme pour les objets. `par_heure` : seule
`vie` est reconnue (positive : régénération, négative : poison). `tags` : pour `guerit`.
Un effet déjà actif qu'on relance repart pour toute sa durée (pas de cumul).

## sorts.json

```json
{
  "sorts": [
    {"id": "boule_feu", "nom": "Boule de feu", "icone": "🔥", "mana": 10, "recharge_s": 2,
     "cible": "monstre", "portee": 5, "degats": 8},
    {"id": "soin", "nom": "Soin", "icone": "💚", "mana": 15, "recharge_s": 4, "cible": "soi", "soin": 25}
  ]
}
```

| Champ | Rôle |
|---|---|
| `mana`, `recharge_s` | Coût ; secondes (réelles) avant de relancer (1 par défaut) |
| `cible` | `monstre` : le plus proche à `portee` cases (5 par défaut), qui subit `degats` + magie ± 20 % − défense ; `soi` : le lanceur |
| `soin`, `effet`, `guerit` | Pour un sort sur soi : vie rendue, effet temporaire (effets.json), tags d'effets retirés |

Un sort s'apprend en utilisant un objet dont `apprend` le désigne (parchemin) ; un sort
avec `niveau` demande ce niveau pour être appris. Les cinq
premiers sorts connus vont dans la barre de sorts (touches 1 à 5).

## monstres.json

```json
{
  "monstres": [
    {"id": "loup", "nom": "Loup", "icone": "🐺", "vie": 30, "attaque": 5, "defense": 1, "vitesse": 2.2,
     "aggro": 4, "recharge": 1.5, "argent": 3,
     "butin": [{"objet": "bestiaire.viande", "min": 1, "max": 2}, {"objet": "bestiaire.fourrure", "chance": 60}]}
  ]
}
```

| Champ | Rôle |
|---|---|
| `vie`, `attaque`, `defense` | Points de vie ; dégâts d'un coup (0 : ne se défend pas, comme le lapin) ; retirée des dégâts reçus |
| `vitesse` | Cases par seconde (2 par défaut) |
| `aggro` | Rayon (cases) où il attaque de lui-même ; 0 : seulement si on l'attaque |
| `recharge` | Secondes entre deux coups (1,5 par défaut) |
| `argent`, `butin` | Gagnés par celui qui l'abat ; butin : `objet`, `min`/`max` (1), `chance` en % (100) |
| `niveau` | Niveau affiché ; l'expérience gagnée baisse de 15 % par niveau d'écart sous celui du personnage (10 % au moins) et monte d'autant au-dessus (150 % au plus) |
| `experience` | Expérience de base gagnée en l'abattant (par défaut : vie/4 + attaque + défense) |
| `boss` | Sa chute est annoncée à tous les joueurs de la carte (événement `boss_vaincu`) |
| `permis` | Permis exigé pour l'attaquer (gros gibier : `bestiaire.chasse`) ; se défendre quand il vous poursuit reste permis |

Dégâts d'un coup : (attaque, ou `combat.degats_base` + force pour un personnage) à ±20 %,
moins la défense de la cible, au moins 1. Les monstres sont placés sur les cartes par
des objets Tiled `zone_monstres`.

## ferme.json

```json
{
  "cultures": [
    {"id": "carotte", "nom": "Carottes", "graine": "ferme.graines_carotte", "produit": "ferme.carotte",
     "quantite": 3, "graines_rendues": 1, "croissance_heures": 12, "etapes": ["🌱", "🌿", "🥕"], "arrosage": true,
     "saisons": ["printemps", "ete", "automne"]}
  ],
  "animaux": [
    {"id": "poule", "nom": "Poule", "objet": "ferme.poule", "icone": "🐔", "nourriture": "aliment:volaille",
     "produit": "ferme.oeuf", "quantite": 1, "production_heures": 8, "stock_max": 3}
  ]
}
```

| Champ (culture) | Rôle |
|---|---|
| `graine` | Objet à semer : il doit être `posable` et porter un tag autorisé sur les terrains agricoles (`agricole`). Un tag `graine` fait afficher « Semer ». |
| `produit`, `quantite` | Ce que donne la récolte (1 par défaut) |
| `graines_rendues` | Graines rendues en plus à la récolte (0 par défaut) |
| `croissance_heures` | Heures de jeu jusqu'à maturité |
| `etapes` | Icônes des stades (au moins deux ; la dernière = mûre) |
| `arrosage` | La culture ne pousse que si elle a été arrosée depuis moins d'un jour (objet de tag `outil:arrosoir`) ; la pluie arrose aussi |
| `saisons` | Saisons où l'on peut semer (toutes si absent). La saison règle aussi la vitesse de pousse : printemps ×1,2, été ×1, automne ×0,8, hiver ×0,25 |

| Champ (animal) | Rôle |
|---|---|
| `objet` | Objet à installer (`posable`, tag `agricole` ; un tag `elevage` fait afficher « Installer ») ; rendu quand on reprend l'animal |
| `icone` | Affichage sur la carte |
| `nourriture` | Tag de ce qu'il mange ; nourri, il produit pendant un jour de jeu |
| `produit`, `quantite`, `production_heures` | Production toutes les N heures (nourri) |
| `stock_max` | Production accumulée au plus avant collecte (3 × quantité par défaut) |

## permis.json

```json
{
  "permis": [
    {"id": "armurier", "nom": "Licence d'armurier", "icone": "🛡️", "description": "Autorise à fabriquer boucliers et armures.",
     "prix": 40, "duree_jours": 0, "niveau_min": 2}
  ]
}
```

Un permis se demande au notaire (« Papiers et permis »), pièce d'identité exigée
(gratuite, établie au même endroit). Il est inscrit au **registre**, qui fait foi : la
copie papier (`core.permis`) se lit mais n'est pas nécessaire pour être en règle.
`prix` : payé à la commune ; `duree_jours` : 0 = sans limite, sinon on le renouvelle à
l'échéance ; `niveau_min` : niveau du personnage requis. Exiger un permis : champ
`permis` d'une recette ou d'un monstre, propriété `permis` d'une porte ou d'une
ressource Tiled, condition `{"permis": "…"}` d'un événement, `jeu.permis` en Lua.

## pnj.json

PNJ **nommés** (un forgeron, un garde…), placés sur une carte par un objet Tiled
`apparition_pnj` dont `pnj` vaut `module.id`.

```json
{
  "pnj": [
    {"id": "bertrand", "nom": "Bertrand", "apparence": "villageois", "variante": 3,
     "dialogue": "bertrand", "vitesse": 2.2,
     "repliques": ["Bien le bonjour !", "Ah, mes pauvres reins…"],
     "emploi_du_temps": [
       {"de": 7, "a": 12, "activite": "rester", "lieu": "devant_forge", "replique": "Au travail !"},
       {"de": 12, "a": 14, "activite": "flaner", "lieu": "place du village"},
       {"de": 22, "a": 7, "activite": "dormir", "lieu": "sortie_maison"}
     ]},
    {"id": "odon", "nom": "Odon", "apparence": "💂", "dialogue": "odon",
     "emploi_du_temps": [
       {"de": 6, "a": 22, "activite": "patrouiller", "lieux": ["ronde_nord", "ronde_est", "ronde_sud"]}
     ]}
  ]
}
```

| Champ | Rôle |
|---|---|
| `nom`, `apparence` | Nom affiché ; `villageois` (avec `variante` : teinte), `notaire`, ou un emoji |
| `dialogue` | Événement lancé quand on lui parle (vide : on ne peut pas lui parler) |
| `repliques` | Phrases dites (bulle, canal local) quand un joueur passe à 3 cases ; au plus une toutes les 1 à 2 minutes |
| `vitesse` | Cases par seconde (2,5 par défaut) |
| `emploi_du_temps` | Plages `de` → `a` (heures de jeu, `a` exclu ; 22 → 7 passe minuit). Hors de toute plage, il flâne autour de son lieu d'apparition |

Activités d'une plage : `rester` (va au `lieu` et y reste), `flaner` (se promène dans
la zone `lieu`, ou à 4 cases du point), `patrouiller` (va d'un lieu de `lieux` au
suivant, en boucle), `dormir` (va au `lieu` ; si on lui parle, il dort). Un `lieu` est
un `point` ou une `zone` de la carte où il apparaît ; vide : son lieu d'apparition.
`replique` est dite en commençant la plage. Le nom, l'apparence, la vitesse et
l'emploi du temps modifiés s'appliquent au rechargement à chaud ; un PNJ ajouté
apparaît dans les 5 secondes si son objet `apparition_pnj` existe.

### Besoins

```json
"besoins": [
  {"id": "faim", "nom": "Faim", "hausse_par_heure": 6, "seuil": 75, "activite": "flaner", "lieu": "place du village",
   "duree_heures": 1, "replique": "J'ai l'estomac dans les talons…", "objet_tag": "nourriture", "merci": "Oh, merci !"},
  {"id": "fatigue", "nom": "Fatigue", "hausse_par_heure": 4, "seuil": 95, "lieu": "sortie_maison",
   "duree_heures": 2, "satisfait_par": "dormir"}
]
```

Chaque besoin a un niveau de 0 à 100 qui monte de `hausse_par_heure` par heure de jeu.
Au `seuil` (70 par défaut), le PNJ quitte son emploi du temps (sauf s'il dort), dit
`replique`, va au `lieu` avec l'`activite` (`rester` par défaut, ou `flaner`) et y passe
`duree_heures` (1 par défaut) : le besoin retombe à 0 et il reprend son emploi du
temps. `satisfait_par` : activité de l'emploi du temps qui le fait baisser (dormir
repose). `objet_tag` : dès la moitié du seuil, un joueur proche qui a un objet portant
ce tag voit « Offrir … à … » ; le besoin est comblé et le PNJ dit `merci`. Événement
`pnj_besoin` (`etat` : urgent ou comble, `par` : le joueur) ; condition de dialogue
`{"besoin": "faim", "min": 60}` ; Lua `jeu.besoin(pnj, besoin[, valeur])`. Le niveau
des besoins se voit dans l'onglet « PNJ & Lua » de l'administration.

## Règles d'indépendance

- Un module **n'appelle jamais** un autre module : il publie (`jeu.emettre`) et écoute
  (`jeu.on`) des événements sur le bus.
- Il range ses données avec `jeu.donnee` : elles sont **à lui seul**.
- Le serveur doit démarrer avec **chaque module seul**, et avec tous (un test le vérifie
  pour les modules du dépôt).

## L'API Lua (`jeu`)

| Fonction | Rôle |
|---|---|
| `jeu.on(nom, function(donnees) … end)` | S'abonner à un événement du bus |
| `jeu.emettre(nom, {…})` | Publier un événement (le champ `source` est ajouté) |
| `jeu.commande(nom, function(entite, args) … end)` | Commande pour les événements : `{"lua": "<module>.<nom>", "args": {…}}`. Si elle renvoie un texte, il s'affiche. |
| `jeu.condition(nom, function(entite, args) … end)` | Condition pour les événements : `{"si": {"lua": "<module>.<nom>"}, …}` |
| `jeu.reglage(cle)` | Valeur d'un réglage du module |
| `jeu.heure()` | `{jour, heure, minute, periode, lumiere, saison, meteo}` |
| `jeu.besoin(pnj, besoin[, valeur])` | Niveau (0 à 100) d'un besoin d'un PNJ nommé, `nil` s'il ne l'a pas ; avec une valeur, le fixe |
| `jeu.permis(entite, permis)` | Vrai si le personnage a ce permis en vigueur (`identite` : sa pièce d'identité) |
| `jeu.donner_permis(entite, permis[, jours])` | Délivre un permis (gratuit, sans pièce d'identité : récompense de quête) ; renvoie son numéro |
| `jeu.retirer_permis(entite, permis[, motif])` | Retire le permis au registre (statut « résilié ») ; renvoie le nombre retiré |
| `jeu.meteo([temps[, heures]])` | Temps actuel ; avec un temps, l'impose pour `heures` heures de jeu (2 par défaut) |
| `jeu.nom(entite)`, `jeu.position(entite)` | Nom ; `{carte, x, y}` ou `nil` |
| `jeu.joueurs()` | Liste des personnages en jeu |
| `jeu.notifier(entite, texte)`, `jeu.annoncer(texte)` | Message court à un joueur, à tous |
| `jeu.interrupteur(entite, nom [, valeur])` | Interrupteur du personnage (`0` = du monde) |
| `jeu.variable(entite, nom [, valeur])` | Variable du personnage (`0` = du monde) |
| `jeu.donnee(entite, cle [, valeur])` | Donnée propre au module (`0` = globale ; `nil` efface) |
| `jeu.actif(id)` | Un autre module est-il actif ? |
| `jeu.objet(id)` | Définition d'un objet (`{id, nom, tags, …}`) ou `nil` |
| `jeu.donner(entite, objet, n)` | Ajoute au sac ; renvoie le nombre qui n'a pas tenu |
| `jeu.retirer(entite, objet, n)` | Retire du sac (tout ou rien) ; renvoie vrai si fait |
| `jeu.compter(entite, objet)` | Nombre d'exemplaires dans le sac |
| `jeu.a_tag(entite, tag)` | Le sac ou l'équipement contient un objet portant ce tag |
| `jeu.solde(entite)` | Argent de l'entité |
| `jeu.crediter(entite, n, motif)` | Crée de la monnaie (récompense) ; renvoie vrai si fait |
| `jeu.debiter(entite, n, motif)` | Fait payer (vers le puits) ; renvoie faux s'il n'a pas assez |
| `jeu.transferer(de, vers, n, motif)` | De l'un à l'autre ; renvoie faux s'il n'a pas assez |
| `jeu.journal(…)`, `print(…)` | Écrire dans le journal du serveur |
| `jeu.module` | Identifiant du module |

Toute opération sur l'argent passe par le grand livre et est inscrite au journal (le
motif est préfixé par le nom du module).

Les fonctions qui touchent au monde ne marchent que pendant un événement (abonnement,
commande, condition), pas au chargement du script.

## Événements du cœur

| Nom | Données |
|---|---|
| `nouveau_jour` | `jour` |
| `nouvelle_heure` | `jour`, `heure` |
| `periode` | `periode` : nuit, aube, jour, crépuscule |
| `saison` | `saison` : printemps, ete, automne, hiver |
| `meteo` | `meteo`, `saison` — le temps vient de changer |
| `pnj_besoin` | `pnj`, `nom`, `besoin`, `etat` (urgent, comble), `par` (joueur qui l'a comblé, 0 sinon) |
| `permis_delivre` | `entite`, `permis` (`identite` pour la pièce d'identité), `numero` |
| `joueur_entre` | `entite`, `nom`, `compte` |
| `joueur_sort` | `entite`, `nom` |
| `action` | `entite`, `action` (examiner, ouvrir, parler, franchir, recolter, travailler, attaquer…), `cible` |
| `objet_utilise` | `entite`, `objet`, `tags` |
| `objet_jete` | `entite`, `objet`, `quantite` |
| `coffre_ouvert` | `entite`, `carte`, `coffre` |
| `propriete_achetee` | `entite`, `propriete`, `prix` |
| `propriete_louee` | `entite`, `propriete`, `loyer` |
| `location_terminee` | `entite`, `propriete`, `raison` |
| `objet_pose`, `objet_ramasse` | `entite`, `objet`, `propriete` |
| `acte_etabli` | `numero`, `type` (acte_propriete, bail), `propriete` |
| `ressource_recoltee` | `entite`, `objet`, `quantite`, `ressource` (nom de l'objet Tiled) |
| `objet_fabrique` | `entite`, `recette`, `objet`, `quantite` |
| `culture_semee` | `entite`, `culture`, `propriete` |
| `culture_recoltee` | `entite`, `culture`, `objet`, `quantite` |
| `animal_installe` | `entite`, `animal`, `propriete` |
| `animal_nourri` | `entite`, `animal`, `objet` |
| `production_collectee` | `entite`, `animal`, `objet`, `quantite` |
| `effet_debut` | `entite`, `effet` |
| `parole` | `entite`, `canal`, `texte` (pour un module de modération ou un PNJ qui écoute) |
| `guilde_fondee`, `guilde_rejointe` | `entite`, `guilde` |
| `bien_vendu` | `vendeur`, `acheteur`, `propriete`, `prix` (vente entre joueurs) |
| `echange_conclu` | `a`, `b` (les deux joueurs) |
| `achat_etal` | `acheteur`, `vendeur`, `objet`, `quantite`, `prix` (total) |
| `sort_appris` | `entite`, `sort` |
| `sort_lance` | `entite`, `sort`, `cible` (monstre visé, 0 pour soi) |
| `monstre_tue` | `entite` (vainqueur), `monstre`, `carte` |
| `joueur_mort` | `entite`, `par` (nom du monstre), `perte` (pièces) |
| `effet_fin` | `entite`, `effet`, `raison` (fin, gueri) |
| `pnj_activite` | `pnj` (`module.id`), `nom`, `activite`, `lieu` — un PNJ nommé change de plage d'emploi du temps |

Les modules peuvent publier leurs propres événements (par exemple `cloches`).

## Sécurité

- Pas d'accès aux fichiers ni au système : seules les bibliothèques `string`, `table`,
  `math` et les fonctions de base sans chargement de fichier sont disponibles.
- Un appel qui dure plus de 0,2 seconde est interrompu ; une erreur Lua est journalisée
  sans arrêter le monde ni les autres modules.
- La **console Lua** de l'administration (administrateurs seulement) exécute un extrait
  dans le même bac à sable, 1 seconde au plus, sur le monde réel. Dans l'interpréteur
  d'un module, elle voit ses variables globales (une `local` du script ne l'est pas).
  Ce qu'elle déclare (`jeu.commande`, `jeu.condition`, `jeu.on`) dans le bac à sable
  disparaît après l'exécution.

## Exemple

`modules/accueil/hooks.lua` :

```lua
jeu.on("joueur_entre", function(d)
  local visites = (jeu.donnee(d.entite, "visites") or 0) + 1
  jeu.donnee(d.entite, "visites", visites)
  jeu.notifier(d.entite, "Bienvenue, " .. d.nom .. " ! (visite n° " .. visites .. ")")
end)

jeu.commande("visites", function(entite, args)
  return "Le registre indique " .. (jeu.donnee(entite, "visites") or 0) .. " visite(s)."
end)
```
