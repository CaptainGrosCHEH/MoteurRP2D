# Prompt de démarrage — à coller dans une nouvelle conversation

Copie tout le texte entre les deux lignes ci-dessous comme premier message.

---

Bonjour. Je lance un projet de jeu vidéo avec ton aide : **MoteurRP2D**, un moteur de jeu de
rôle 2D multijoueur, médiéval-fantastique, jouable dans le navigateur, avec un monde
persistant qui vit en continu et un gameplay entièrement modulaire.

**Le dépôt GitHub :** https://github.com/CaptainGrosCHEH/MoteurRP2D

Toute l'architecture a déjà été réfléchie et validée dans une conversation précédente.
Elle est décrite dans **`docs/ARCHITECTURE.md`** dans le dépôt (je te joins aussi le
fichier). **Lis-le entièrement avant toute chose** : c'est le document de référence, à
relire au début de chaque session, et à tenir à jour (tableau d'avancement + journal des
décisions) à la fin de chaque étape.

**Résumé des choix arrêtés :**
- Serveur en **Go** (un seul exécutable, déployé dans un LXC Proxmox), organisé en **ECS**.
- Monde en mémoire, sauvegardé dans **SQLite** (WAL), derrière une couche d'accès qui
  permettra MariaDB plus tard.
- **Modules en JSON + Lua** (gopher-lua), rechargeables à chaud, chacun activable ou non
  depuis l'administration, et **le plus indépendants possible** (bus d'événements, tags,
  dépendances déclarées, aucun appel direct entre modules).
- Client **Phaser** dans le navigateur, cartes **Tiled**, graphismes **LPC**.
- Un seul protocole **WebSocket** pour tous les joueurs ; API HTTP + WebSocket public pour
  le site ; **administration** (web + CLI) sur un port privé LAN.
- **Bots Ollama** en toute fin de projet, en option : joueurs à part entière,
  indiscernables pour le serveur, sur CPU avec 8 Go de RAM.

**Sur moi :** je suis responsable informatique ; j'utilise déjà Go, PHP, SQLite et
Proxmox (LXC) sur d'autres projets. Je dessinerai les cartes dans Tiled et je testerai en
jeu réel.

**Comment je veux travailler :**
- Pour les tests et dépannages : du **pas à pas**, une étape à la fois.
- À la fin de chaque étape terminée (pas à chaque réponse), **rappelle-moi la liste de ce
  qui reste à faire**.
- Tu codes, tu testes dans ton environnement, puis tu pousses dans le dépôt (une branche
  par étape, avec une pull request que je valide).

**On commence par l'étape 1 : le cœur en Go.**
- Module Go : `github.com/CaptainGrosCHEH/MoteurRP2D`.
- Contenu attendu : horloge de jeu (tick fixe, temps accéléré réglable, jour/nuit), boucle
  de simulation, ECS minimal (entités, composants, systèmes), persistance SQLite (pilote
  sans CGO, par exemple `modernc.org/sqlite`) avec sauvegarde périodique et reprise exacte
  après redémarrage, fichier de configuration, journaux, arrêt propre.
- Avec des tests automatiques, et un exécutable qui démarre, fait vivre un monde de test
  (quelques entités qui évoluent dans le temps) et le retrouve intact après un
  redémarrage.
- Mets à jour `docs/ARCHITECTURE.md` à la fin de l'étape.

Si mon compte GitHub n'est pas encore relié, dis-le-moi et prépare le travail en
attendant.

---
