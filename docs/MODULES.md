# Écrire un module

Tout le gameplay arrive par des **modules** : un dossier par module dans `modules/`,
avec un manifeste JSON et des scripts **Lua**. Chaque module tourne dans son propre
interpréteur Lua, isolé des autres.

```
modules/<id>/
  module.json   identité, dépendances, réglages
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
| `jeu.heure()` | `{jour, heure, minute, periode, lumiere}` |
| `jeu.nom(entite)`, `jeu.position(entite)` | Nom ; `{carte, x, y}` ou `nil` |
| `jeu.joueurs()` | Liste des personnages en jeu |
| `jeu.notifier(entite, texte)`, `jeu.annoncer(texte)` | Message court à un joueur, à tous |
| `jeu.interrupteur(entite, nom [, valeur])` | Interrupteur du personnage (`0` = du monde) |
| `jeu.variable(entite, nom [, valeur])` | Variable du personnage (`0` = du monde) |
| `jeu.donnee(entite, cle [, valeur])` | Donnée propre au module (`0` = globale ; `nil` efface) |
| `jeu.actif(id)` | Un autre module est-il actif ? |
| `jeu.journal(…)`, `print(…)` | Écrire dans le journal du serveur |
| `jeu.module` | Identifiant du module |

Les fonctions qui touchent au monde ne marchent que pendant un événement (abonnement,
commande, condition), pas au chargement du script.

## Événements du cœur

| Nom | Données |
|---|---|
| `nouveau_jour` | `jour` |
| `nouvelle_heure` | `jour`, `heure` |
| `periode` | `periode` : nuit, aube, jour, crépuscule |
| `joueur_entre` | `entite`, `nom`, `compte` |
| `joueur_sort` | `entite`, `nom` |
| `action` | `entite`, `action` (examiner, ouvrir, parler, franchir), `cible` |

Les modules peuvent publier leurs propres événements (par exemple `cloches`).

## Sécurité

- Pas d'accès aux fichiers ni au système : seules les bibliothèques `string`, `table`,
  `math` et les fonctions de base sans chargement de fichier sont disponibles.
- Un appel qui dure plus de 0,2 seconde est interrompu ; une erreur Lua est journalisée
  sans arrêter le monde ni les autres modules.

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
