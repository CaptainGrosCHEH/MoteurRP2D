# API publique (lecture seule)

Pour afficher l'état du monde sur un site : statut du serveur, personnages en ligne,
guildes, classements. L'API est servie **sur le port du jeu** (`reseau.adresse`), sous
`/api/v1/`, en JSON UTF-8. Elle ne fait que lire : aucune action, aucune donnée de
compte (ni mot de passe, ni nom de compte, ni position des personnages).

Les données sont recalculées dans la boucle du monde toutes les `rafraichir_s`
secondes (10 par défaut) et servies depuis cette copie : une requête ne ralentit pas
le jeu, et les réponses portent `Cache-Control: public, max-age=…`. Juste après le
démarrage, avant la première mise à jour, l'API répond `503` avec `Retry-After`.

## Configuration

```json
"api_publique": {
  "active": true,
  "nom_serveur": "MoteurRP2D",
  "rafraichir_s": 10,
  "liste_joueurs": true,
  "taille_classements": 10,
  "origines": "*",
  "exclure_comptes": ["Aldric"]
}
```

| Clé | Rôle |
|---|---|
| `active` | `false` : pas d'API (404) |
| `nom_serveur` | Nom renvoyé par `/statut` |
| `liste_joueurs` | `false` : `/joueurs` répond 404 (seul le nombre reste public) |
| `taille_classements` | Entrées par classement (1 à 100) |
| `origines` | En-tête CORS `Access-Control-Allow-Origin` : `*` (tout site), `https://mon-site.fr`, ou vide (pas d'en-tête : seul un site sur la même adresse, ou un serveur, peut lire) |
| `exclure_comptes` | Comptes absents des listes, guildes et classements (l'équipe) |

## Chemins

| Chemin | Contenu |
|---|---|
| `/api/v1/` | Version et liste des chemins |
| `/api/v1/statut` | `nom`, `version`, `en_ligne`, `demarre_le`, `mis_a_jour_le`, `joueurs_en_ligne`, `personnages`, `guildes`, `jour`, `heure` (« 14:05 »), `periode` (nuit, aube, jour, crépuscule), `saison`, `meteo`, `modules` |
| `/api/v1/joueurs` | Personnages en ligne : `[{nom, guilde}]`, par nom |
| `/api/v1/guildes` | `[{nom, fondee_jour, chef, nombre, en_ligne, membres: [{nom, rang, en_ligne}]}]`, des plus grandes aux plus petites |
| `/api/v1/guildes/{nom}` | Une guilde (nom sans tenir compte des majuscules, espaces encodés `%20`) |
| `/api/v1/classements` | Tous les classements : `[{id, libelle, unite, entrees: [{rang, nom, guilde, valeur}]}]` |
| `/api/v1/classements/{id}` | Un classement |

Classements (`id`) : `niveaux` (niveau du personnage), `fortune` (pièces), `proprietaires` (biens possédés), `chasseurs`
(monstres vaincus), `artisans` (objets fabriqués), `recolteurs` (ressources récoltées),
`mages` (sorts lancés), `guildes` (membres). Seuls les personnages qui ont une valeur
supérieure à zéro y figurent ; les ex æquo partagent le même rang. Les compteurs
(`core.Exploits`) sont tenus par le cœur depuis l'étape 8d : ce qui s'est passé avant
n'est pas compté.

## Exemple de site

`exemples/site/index.html` : une page autonome (aucune dépendance) qui affiche tout
cela et se met à jour toutes les 15 secondes. Ouvrez-la avec l'adresse du serveur :
`index.html?api=http://mon-serveur:8080`, ou changez la constante `API` dans le
fichier, puis déposez-la sur n'importe quel hébergement.

```sh
curl http://TESTRP:8080/api/v1/statut
```
