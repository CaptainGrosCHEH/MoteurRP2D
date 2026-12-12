// Point d'entrée du client : écrans (compte, personnages), interface en jeu
// (menu, panneaux, touches, joystick tactile) et jeu Phaser.

import { Connexion } from "./net.js";
import { SceneMonde } from "./monde.js";
import { ACTIONS, Touches, TOUCHE_ECHAP, nomTouche } from "./touches.js";
import { Inventaire, verbePose, nomCarac, texteEffet, duree } from "./inventaire.js";
import { Artisanat } from "./artisanat.js";
import { Commerce } from "./commerce.js";
import { Societe } from "./societe.js";
import { Createur } from "./createur.js";
import { EditeurScript } from "./scripts.js";

const $ = (id) => document.getElementById(id);

const scene = new SceneMonde();
new Phaser.Game({
  type: Phaser.AUTO,
  parent: "jeu",
  backgroundColor: "#000000",
  pixelArt: true,
  // Le clavier est géré ici (et non par Phaser) pour ne jamais gêner la
  // saisie dans les champs.
  input: { keyboard: false },
  scale: { mode: Phaser.Scale.RESIZE, width: "100%", height: "100%" },
  scene: [scene],
});

const touches = new Touches();
const tactile = window.matchMedia("(pointer: coarse)").matches;

let connexion = null;
let compte = null; // dernier message « compte »
let moi = null; // { entite, nom }
let heure = null;
let derniereErreurFatale = "";
let actionsPossibles = []; // dernier message « actions »
let fiche = null; // dernier message « personnage » (vie, caractéristiques, effets)

// --- Sorts : barre en bas à droite, touches 1 à 5 ---

const recharges = new Map(); // sort → { fin, duree } (ms, horloge du navigateur)
let sortsAffiches = "";

function lancerSort(n) {
  const id = fiche?.sorts?.[n];
  if (id) connexion?.send({ type: "lancer", sort: id });
}

function afficherSorts() {
  const zone = $("sorts");
  const connus = fiche?.sorts ?? [];
  const cle = JSON.stringify([connus, fiche?.mana, [...inventaire.sorts?.keys?.() ?? []].length]);
  if (cle === sortsAffiches) return;
  sortsAffiches = cle;
  zone.replaceChildren();
  connus.slice(0, 5).forEach((id, i) => {
    const s = inventaire.sort(id);
    const b = document.createElement("button");
    b.type = "button";
    b.dataset.sort = id;
    b.title = `${s.nom} — ${inventaire.texteSort(s)}${s.description ? "\n" + s.description : ""}`;
    b.textContent = s.icone;
    b.classList.toggle("trop-cher", (fiche?.mana ?? 0) < s.mana);
    const cout = document.createElement("span");
    cout.className = "cout";
    cout.textContent = s.mana;
    const k = document.createElement("kbd");
    k.textContent = touches.raccourci(`sort${i + 1}`) === "—" ? "" : touches.raccourci(`sort${i + 1}`);
    const voile = document.createElement("span");
    voile.className = "recharge";
    b.append(cout, k, voile);
    b.addEventListener("click", () => lancerSort(i));
    zone.append(b);
  });
  zone.hidden = connus.length === 0;
  animerRecharges();
}

// Voile de recharge qui descend sur les boutons de sorts.
let animation = null;
function animerRecharges() {
  if (animation) return;
  const pas = () => {
    const maintenant = performance.now();
    let encore = false;
    for (const b of $("sorts").querySelectorAll("button")) {
      const r = recharges.get(b.dataset.sort);
      const reste = r ? Math.max(0, r.fin - maintenant) : 0;
      b.querySelector(".recharge").style.height = `${r ? (100 * reste) / r.duree : 0}%`;
      if (reste > 0) encore = true;
    }
    animation = encore ? requestAnimationFrame(pas) : null;
  };
  animation = requestAnimationFrame(pas);
}

// Vie et effets en cours, dans le bandeau en haut à gauche.
function afficherVie() {
  if (!fiche) return;
  const part = Math.max(0, Math.min(1, fiche.vie / fiche.vie_max));
  $("hud-vie-barre").style.width = `${Math.round(part * 100)}%`;
  $("hud-vie-barre").classList.toggle("faible", part < 0.3);
  $("hud-vie-texte").textContent = `${fiche.vie} / ${fiche.vie_max}`;
  $("hud-mana").hidden = !fiche.sorts?.length;
  $("hud-mana-barre").style.width = `${Math.round(Math.max(0, Math.min(1, fiche.mana / Math.max(fiche.mana_max, 1))) * 100)}%`;
  $("hud-mana-texte").textContent = `${fiche.mana} / ${fiche.mana_max}`;
  $("hud-niveau").textContent = `Niv. ${fiche.niveau ?? 1}`;
  $("hud-xp").title = fiche.xp_suivant ? `Expérience : ${fiche.xp} / ${fiche.xp_suivant}` : "Niveau maximal";
  $("hud-xp-barre").style.width = fiche.xp_suivant ? `${Math.round(100 * Math.min(1, fiche.xp / fiche.xp_suivant))}%` : "100%";
  const zone = $("hud-effets");
  zone.replaceChildren();
  for (const a of fiche.effets) {
    const e = inventaire.effet(a.id);
    const s = document.createElement("span");
    s.textContent = e.icone || "✨";
    s.title = `${e.nom} — encore ${duree(a.reste_minutes)}`;
    zone.append(s);
  }
}
// --- Cible ---
let cible = 0;
function choisirCible(id) {
  connexion?.send({ type: "cibler", cible: id ? `entite:${id}` : "" });
}
scene.surCibleEntite = (id) => choisirCible(id === cible ? 0 : id);
function afficherCible(etat) {
  const e = cible && etat?.entites.find((x) => x.id === cible);
  $("cible").hidden = !e;
  if (!e) return;
  $("cible-nom").textContent = `${e.nom ?? "?"}${e.niveau ? ` · niv. ${e.niveau}` : ""}`;
  $("cible-barre").style.width = `${e.vie ?? 100}%`;
}
$("cible-fermer").addEventListener("click", () => choisirCible(0));

const inventaire = new Inventaire((msg) => connexion?.send(msg));
const artisanat = new Artisanat((msg) => connexion?.send(msg), inventaire);
const commerce = new Commerce((msg) => connexion?.send(msg), inventaire);
const societe = new Societe((msg) => connexion?.send(msg), $);
societe.surBulle = (id, texte) => scene?.bulle(id, texte);
$("bouton-discussion").addEventListener("click", () => {
  const ouverte = $("discussion").classList.toggle("ouverte");
  $("bouton-discussion").classList.remove("non-lu");
  if (ouverte) $("discussion-journal").scrollTop = 1e9;
});
const createur = new Createur(scene, (m) => connexion?.send(m), $, afficherMessage);
createur.surChange = () => majBoutonsMenu();
createur.scripts = new EditeurScript((m) => connexion?.send(m), () => createur.suggestions, afficherMessage);
scene.iconeObjet = (id) => inventaire.def(id).icone || "▪";

// Mode « poser » : le prochain clic sur la carte choisit la case.
function modePose(caseSac, def) {
  fermerPanneau();
  const bandeau = $("mode-pose");
  bandeau.replaceChildren();
  const texte = document.createElement("span");
  texte.textContent = `Touchez une case voisine — ${verbePose(def)} : ${def.icone ?? ""} ${def.nom}`;
  const annuler = document.createElement("button");
  annuler.textContent = "Annuler";
  annuler.addEventListener("click", quitterModePose);
  bandeau.append(texte, annuler);
  bandeau.hidden = false;
  $("actions").hidden = true; // libère la vue autour du personnage (smartphone)
  scene.surClicCase = (x, y) => {
    connexion?.send({ type: "objet", operation: "poser", case: caseSac, x, y });
    quitterModePose();
  };
}
function quitterModePose() {
  scene.surClicCase = null;
  createur.appliquerMode();
  $("mode-pose").hidden = true;
  afficherActions(actionsPossibles);
}
inventaire.surPoser = modePose;
let dialogueOuvert = null; // dernier message « dialogue », ou null

// --- Écrans ---

function montrer(ecran) {
  $("ecran-connexion").hidden = ecran !== "connexion";
  $("ecran-personnages").hidden = ecran !== "personnages";
  $("interface").hidden = ecran !== "jeu";
  if (ecran !== "jeu") {
    fermerPanneau();
    arreterMarche();
    fermerDialogue();
    afficherActions([]);
    quitterModePose();
  }
}

// Messages courts empilés (au plus 4 à la fois), effacés après 5 secondes.
function afficherMessage(texte, sorte = "erreur") {
  const zone = $("messages");
  const m = document.createElement("div");
  m.className = `message ${sorte}`;
  m.textContent = texte;
  zone.append(m);
  while (zone.children.length > 4) zone.firstElementChild.remove();
  setTimeout(() => m.remove(), 5000);
}

const deux = (n) => String(n).padStart(2, "0");

// --- Connexion ---

$("ecran-connexion").addEventListener("submit", (ev) => {
  ev.preventDefault();
  $("erreur-connexion").textContent = "";
  const bouton = ev.target.querySelector("button");
  bouton.disabled = true;
  derniereErreurFatale = "";

  const c = new Connexion();
  connexion = c;
  c.on("compte", (msg) => {
    compte = msg;
    moi = null;
    scene.vider();
    afficherPersonnages();
    montrer("personnages");
  });
  c.on("bienvenue", (msg) => {
    moi = msg;
    // Mode créateur : bouton pour les administrateurs seulement.
    $("menu").querySelector('[data-action="createur"]').hidden = msg.role !== "admin" && msg.role !== "createur";
    createur.recevoir({ actif: false });
    $("hud-nom").textContent = msg.nom;
    scene.setConnexion(c);
    scene.setMoi(msg.entite);
    societe.moi = msg.entite;
    document.activeElement?.blur();
    montrer("jeu");
  });
  c.on("carte", (msg) => {
    scene.chargerCarte(msg.nom, msg.url).catch((e) => afficherMessage(`Carte indisponible : ${e.message}`));
  });
  c.on("etat", (msg) => {
    heure = msg.heure;
    if (cible) afficherCible(msg);
    const saisons = { printemps: "🌸 printemps", ete: "☀️ été", automne: "🍂 automne", hiver: "❄️ hiver" };
    const temps = { clair: "", nuageux: "☁️", pluie: "🌧️", orage: "⛈️", neige: "🌨️", brouillard: "🌫️" };
    $("hud-heure").textContent = `Jour ${heure.jour} — ${deux(heure.heure)}:${deux(heure.minute)} (${heure.periode})`;
    $("hud-heure").title = heure.saison ? `${saisons[heure.saison] ?? heure.saison}${heure.meteo ? ` · ${heure.meteo}` : ""}` : "";
    if (heure.saison) $("hud-heure").textContent += ` · ${saisons[heure.saison] ?? ""} ${temps[heure.meteo] ?? ""}`;
    scene.appliquerEtat(msg);
    if (panneauOuvert === "personnage") rafraichirPersonnage();
  });
  c.on("actions", (msg) => afficherActions(msg.liste));
  c.on("dialogue", afficherDialogue);
  c.on("fin_dialogue", (msg) => {
    fermerDialogue(msg);
    createur.scripts.essaiTermine();
  });
  c.on("script", (msg) => createur.scripts.recevoir(msg));
  c.on("notification", (msg) => afficherMessage(msg.texte, "info"));
  c.on("objets", (msg) => {
    inventaire.definirCatalogue(msg.liste, msg.effets ?? [], msg.sorts ?? []);
    afficherSorts();
    rafraichirPanneau();
  });
  c.on("inventaire", (msg) => {
    inventaire.definir(msg);
    $("hud-solde").textContent = `💰 ${msg.solde} pièces`;
    rafraichirPanneau();
    if (panneauOuvert === "personnage") rafraichirPersonnage();
  });
  c.on("personnage", (msg) => {
    fiche = msg;
    afficherVie();
    afficherSorts();
    if (panneauOuvert === "personnage") rafraichirPersonnage();
  });
  c.on("ressources", (msg) => scene.appliquerRessources(msg));
  c.on("cible", (msg) => {
    cible = msg.entite;
    scene.marquerCible(cible);
    afficherCible(scene.dernierEtat);
  });
  c.on("niveau", (msg) => scene.afficherNiveau(msg.entite, msg.niveau));
  c.on("createur", (msg) => createur.recevoir(msg));
  c.on("tuiles", (msg) => createur.tuilesRecues(msg));
  c.on("carte_modifiee", (msg) => {
    scene.rechargerCarte(msg.carte).catch((e) => afficherMessage(`Carte indisponible : ${e.message}`));
  });
  c.on("parole", (msg) => societe.ajouter(msg));
  c.on("invitation", (msg) => societe.inviter(msg));
  c.on("groupe", (msg) => {
    societe.groupe = msg;
    if (panneauOuvert === "societe") rafraichirPanneau();
  });
  c.on("guilde", (msg) => {
    societe.guilde = msg;
    if (panneauOuvert === "societe") rafraichirPanneau();
  });
  c.on("en_ligne", (msg) => {
    societe.enLigne = msg.joueurs;
    if (panneauOuvert === "societe") rafraichirPanneau();
  });
  c.on("echange", (msg) => {
    if (msg.etat === "ferme") {
      commerce.echange = null;
      if (msg.raison) afficherMessage(msg.raison, "info");
      if (panneauOuvert === "echange") fermerPanneau(false);
      return;
    }
    const nouveau = !commerce.echange || commerce.echange.etat !== msg.etat;
    commerce.echange = msg;
    PANNEAUX.echange.titre = `Échange avec ${msg.autre.nom}`;
    if (panneauOuvert === "echange" && !nouveau) rafraichirPanneau();
    else ouvrirPanneau("echange", true);
  });
  c.on("boutique", (msg) => {
    commerce.boutique = msg;
    PANNEAUX.boutique.titre = msg.gerant ? `Mon étal — ${msg.nom}` : `Étal de ${msg.vendeur}`;
    if (panneauOuvert === "boutique") rafraichirPanneau();
    else ouvrirPanneau("boutique", true);
  });
  c.on("boutique_fermee", () => {
    commerce.boutique = null;
    if (panneauOuvert === "boutique") fermerPanneau(false);
  });
  c.on("combat", (msg) => scene.afficherCoup(msg));
  c.on("sort_lance", (msg) => {
    recharges.set(msg.sort, { fin: performance.now() + msg.recharge_s * 1000, duree: msg.recharge_s * 1000 });
    animerRecharges();
  });
  c.on("recettes", (msg) => {
    artisanat.definir(msg.liste);
    if (panneauOuvert === "artisanat") rafraichirPanneau();
  });
  c.on("conteneur", (msg) => {
    inventaire.coffre = msg;
    PANNEAUX.coffre.titre = msg.banque ? `🏦 ${msg.nom}` : `Coffre « ${msg.nom} »`;
    if (panneauOuvert === "coffre") rafraichirPanneau();
    else ouvrirPanneau("coffre");
  });
  c.on("conteneur_ferme", () => {
    inventaire.coffre = null;
    if (panneauOuvert === "coffre") fermerPanneau(false);
  });
  c.on("erreur", (msg) => {
    if (msg.fatale) derniereErreurFatale = msg.message;
    else if (!$("ecran-personnages").hidden) $("erreur-personnages").textContent = msg.message;
    else afficherMessage(msg.message);
  });
  c.on("fermeture", () => {
    if (connexion !== c) return;
    connexion = null;
    compte = null;
    moi = null;
    scene.vider();
    montrer("connexion");
    bouton.disabled = false;
    $("erreur-connexion").textContent = derniereErreurFatale || "Connexion au serveur perdue.";
  });
  c.open($("compte").value.trim(), $("mdp").value);
});

function deconnecter() {
  derniereErreurFatale = "Déconnecté.";
  connexion?.close();
}
$("deconnexion-liste").addEventListener("click", deconnecter);

// --- Personnages ---

function afficherPersonnages() {
  $("titre-compte").textContent = `Compte ${compte.compte}${compte.nouveau ? " (nouveau)" : ""}`;
  $("erreur-personnages").textContent = "";
  const liste = $("liste-personnages");
  liste.replaceChildren();
  for (const p of compte.personnages) {
    const li = document.createElement("li");
    const b = document.createElement("button");
    b.type = "button";
    b.innerHTML = `<strong></strong><span class="lieu"></span>`;
    b.querySelector("strong").textContent = p.nom;
    b.querySelector(".lieu").textContent = p.carte;
    b.addEventListener("click", () => connexion?.send({ type: "choisir_personnage", id: p.id }));
    li.append(b);
    liste.append(li);
  }
  const restant = compte.max - compte.personnages.length;
  $("creer-personnage").hidden = restant <= 0;
  $("places").textContent = restant > 0
    ? `${compte.personnages.length} personnage(s) sur ${compte.max}.`
    : `Nombre maximal de personnages atteint (${compte.max}).`;
  if (compte.personnages.length === 0) $("nom-personnage").focus();
}

$("creer-personnage").addEventListener("submit", (ev) => {
  ev.preventDefault();
  $("erreur-personnages").textContent = "";
  connexion?.send({ type: "creer_personnage", nom: $("nom-personnage").value.trim() });
  $("nom-personnage").value = "";
});

// --- Actions possibles et dialogues ---

function afficherActions(liste) {
  actionsPossibles = liste;
  const zone = $("actions");
  zone.replaceChildren();
  liste.forEach((a, i) => {
    const b = document.createElement("button");
    b.textContent = a.libelle;
    if (i === 0) {
      const k = document.createElement("kbd");
      k.textContent = touches.raccourci("interagir");
      b.append(k);
    }
    b.addEventListener("click", () => agir(a));
    zone.append(b);
  });
  zone.hidden = dialogueOuvert !== null || liste.length === 0 || scene.surClicCase != null;
}

function agir(a) {
  connexion?.send({ type: "action", action: a.id, cible: a.cible });
  // Travailler à un établi : ouvre le panneau Artisanat.
  if (a.id === "travailler") {
    artisanat.poste = a.poste || null;
    if (panneauOuvert === "artisanat") rafraichirPanneau();
    else ouvrirPanneau("artisanat");
  }
}

function afficherDialogue(msg) {
  dialogueOuvert = msg;
  arreterMarche();
  $("dialogue-nom").textContent = msg.nom ?? "";
  $("dialogue-texte").textContent = msg.texte;
  const zone = $("dialogue-choix");
  zone.replaceChildren();
  msg.choix.forEach((texte, i) => {
    const b = document.createElement("button");
    b.textContent = `${i + 1}. ${texte}`;
    b.addEventListener("click", (ev) => {
      ev.stopPropagation();
      repondre(i);
    });
    zone.append(b);
  });
  const saisie = $("dialogue-saisie");
  saisie.hidden = !msg.saisie;
  if (msg.saisie) {
    const champ = $("dialogue-nombre");
    champ.min = msg.saisie.min;
    champ.max = msg.saisie.max;
    champ.value = "";
    setTimeout(() => champ.focus(), 0);
  }
  $("dialogue-suite").hidden = msg.choix.length > 0 || !!msg.saisie;
  $("dialogue").hidden = false;
  $("actions").hidden = true;
}

function fermerDialogue() {
  dialogueOuvert = null;
  $("dialogue").hidden = true;
  $("actions").hidden = actionsPossibles.length === 0;
}

function repondre(choix) {
  if (!dialogueOuvert) return;
  connexion?.send({ type: "dialogue_suite", choix });
}

// Clic sur la boîte : suite (sauf s'il faut choisir ou saisir).
$("dialogue").addEventListener("click", (ev) => {
  if (ev.target.closest("#dialogue-saisie")) return;
  if (dialogueOuvert && dialogueOuvert.choix.length === 0 && !dialogueOuvert.saisie) repondre(0);
});
$("dialogue-saisie").addEventListener("submit", (ev) => {
  ev.preventDefault();
  const n = Number($("dialogue-nombre").value);
  if (!Number.isInteger(n)) return;
  $("dialogue-nombre").blur();
  repondre(n);
});

// --- Panneaux ---

let panneauOuvert = null;
let captureTouche = null; // { id, emplacement, bouton } pendant un réglage

const PANNEAUX = {
  personnage: { titre: "Personnage", remplir: rafraichirPersonnage },
  inventaire: { titre: "Inventaire", remplir: (c) => inventaire.remplirInventaire(c) },
  coffre: { titre: "Coffre", remplir: (c) => inventaire.remplirCoffre(c) },
  artisanat: { titre: "Artisanat", remplir: (c) => artisanat.remplir(c) },
  echange: { titre: "Échange", remplir: (c) => commerce.remplirEchange(c) },
  societe: { titre: "Société", remplir: (c) => societe.remplir(c) },
  boutique: { titre: "Étal", remplir: (c) => commerce.remplirBoutique(c) },
  options: { titre: "Options", remplir: remplirOptions },
  aide: { titre: "Aide", remplir: remplirAide },
};

function ouvrirPanneau(id, forcer = false) {
  if (panneauOuvert === id) {
    if (!forcer) return fermerPanneau();
    $("panneau-titre").textContent = PANNEAUX[id].titre;
    PANNEAUX[id].remplir($("panneau-contenu"));
    return;
  }
  if (panneauOuvert) fermerPanneau();
  panneauOuvert = id;
  captureTouche = null;
  $("panneau-titre").textContent = PANNEAUX[id].titre;
  PANNEAUX[id].remplir($("panneau-contenu"));
  $("panneau").hidden = false;
  majBoutonsMenu();
}

// Redessine le panneau ouvert (après une mise à jour reçue du serveur).
function rafraichirPanneau() {
  if (["inventaire", "coffre", "artisanat", "echange", "boutique", "societe"].includes(panneauOuvert)) {
    PANNEAUX[panneauOuvert].remplir($("panneau-contenu"));
  }
}

function fermerPanneau(prevenirServeur = true) {
  // Fermer la fenêtre du coffre ferme le coffre côté serveur.
  if (panneauOuvert === "coffre" && prevenirServeur && inventaire.coffre) {
    connexion?.send({ type: "objet", operation: "fermer_conteneur" });
    inventaire.coffre = null;
  }
  // Fermer la fenêtre d'échange l'annule ; celle de l'étal le ferme.
  if (panneauOuvert === "echange" && prevenirServeur && commerce.echange) {
    connexion?.send({ type: "echange", operation: commerce.echange.etat === "demande" ? "refuser" : "annuler" });
    commerce.echange = null;
  }
  if (panneauOuvert === "boutique" && prevenirServeur && commerce.boutique) {
    connexion?.send({ type: "boutique", operation: "fermer" });
    commerce.boutique = null;
  }
  if (panneauOuvert === "inventaire") {
    inventaire.selection = null;
    inventaire.deplacement = false;
  }
  panneauOuvert = null;
  captureTouche = null;
  $("panneau").hidden = true;
  majBoutonsMenu();
}
$("panneau-fermer").addEventListener("click", () => fermerPanneau());

function majBoutonsMenu() {
  for (const b of document.querySelectorAll("#menu button")) {
    const a = b.dataset.action;
    b.classList.toggle("actif", a === panneauOuvert || (a === "carte" && scene.miniCarteVoulue) || (a === "createur" && createur.actif));
    b.querySelector("kbd").textContent = touches.raccourci(a) === "—" ? "" : touches.raccourci(a);
  }
}

function rafraichirPersonnage(c = $("panneau-contenu")) {
  const pos = scene.maPosition();
  const h = heure ? `Jour ${heure.jour}, ${deux(heure.heure)}:${deux(heure.minute)}` : "—";
  c.innerHTML = `
    <table>
      <tr><td>Nom</td><td id="p-nom"></td></tr>
      <tr><td>Compte</td><td id="p-compte"></td></tr>
      <tr><td>Carte</td><td id="p-carte"></td></tr>
      <tr><td>Position</td><td id="p-pos"></td></tr>
      <tr><td>Heure du monde</td><td id="p-heure"></td></tr>
      <tr><td>Argent</td><td id="p-solde"></td></tr>
      <tr><td>Niveau</td><td id="p-niveau"></td></tr>
    </table>
    <h3>Caractéristiques</h3>
    <table id="p-carac"></table>
    <h3>Sorts connus</h3>
    <ul class="liste-biens" id="p-sorts"></ul>
    <h3>Effets en cours</h3>
    <ul class="liste-biens" id="p-effets"></ul>
    <h3>Biens</h3>
    <ul class="liste-biens" id="p-biens"></ul>`;
  const carac = c.querySelector("#p-carac");
  if (fiche) {
    const ligne = (a, b) => {
      const tr = document.createElement("tr");
      const td1 = document.createElement("td"), td2 = document.createElement("td");
      td1.textContent = a;
      td2.textContent = b;
      tr.append(td1, td2);
      carac.append(tr);
    };
    ligne("Vie", `${fiche.vie} / ${fiche.vie_max}`);
    for (const [k, v] of Object.entries(fiche.caracteristiques).sort()) {
      if (k === "vie_max") continue;
      ligne(nomCarac(k), k === "vitesse" ? `${Math.round(v * 100)} %` : `${Math.round(v * 10) / 10}`);
    }
    const ls = c.querySelector("#p-sorts");
    if (!fiche.sorts?.length) ls.innerHTML = "<li>Aucun : les parchemins s'achètent chez le mage.</li>";
    for (const id of fiche.sorts ?? []) {
      const s = inventaire.sort(id);
      const li = document.createElement("li");
      li.textContent = `${s.icone} ${s.nom} — ${inventaire.texteSort(s)}`;
      li.title = s.description ?? "";
      ls.append(li);
    }
    const fx = c.querySelector("#p-effets");
    if (fiche.effets.length === 0) fx.innerHTML = "<li>Aucun.</li>";
    for (const a of fiche.effets) {
      const e = inventaire.effet(a.id);
      const li = document.createElement("li");
      const quoi = texteEffet(e);
      li.textContent = `${e.icone ?? ""} ${e.nom} — encore ${duree(a.reste_minutes)}${quoi ? " (" + quoi + ")" : ""}`;
      li.title = e.description ?? "";
      fx.append(li);
    }
  }
  c.querySelector("#p-nom").textContent = moi?.nom ?? "";
  c.querySelector("#p-compte").textContent = compte?.compte ?? "";
  c.querySelector("#p-carte").textContent = pos?.carte ?? "";
  c.querySelector("#p-pos").textContent = pos ? `${pos.x} ; ${pos.y}` : "";
  c.querySelector("#p-heure").textContent = h;
  c.querySelector("#p-solde").textContent = `${inventaire.solde} pièces`;
  c.querySelector("#p-niveau").textContent = fiche ? `${fiche.niveau}${fiche.xp_suivant ? ` (expérience ${fiche.xp} / ${fiche.xp_suivant})` : " (maximal)"}` : "—";
  const types = { maison: "maison", terrain_agricole: "terrain agricole", terrain_constructible: "terrain constructible" };
  const biens = c.querySelector("#p-biens");
  if (inventaire.proprietes.length === 0) biens.innerHTML = "<li>Aucun.</li>";
  for (const b of inventaire.proprietes) {
    const li = document.createElement("li");
    li.textContent = `${b.nom} — ${types[b.type] ?? b.type}, ${b.role}${b.loyer ? ` (${b.loyer} pièces/jour)` : ""}`;
    biens.append(li);
  }
}

function remplirAide(c) {
  const lignes = ACTIONS.map((a) => {
    const t = touches.correspondances[a.id].filter((x) => x).map(nomTouche).join(" ou ") || "—";
    return `<tr><td>${a.libelle}</td><td>${t}</td></tr>`;
  }).join("");
  c.innerHTML = `
    <h3>Se déplacer</h3>
    <p>Cliquer (ou toucher) une case pour y aller.${tactile ? " Utiliser le joystick en bas à gauche pour marcher." : ""}</p>
    <h3>Agir</h3>
    <p>Près d'un panneau, d'un coffre, d'une porte ou d'un villageois, des boutons apparaissent en bas de l'écran. ${touches.raccourci("interagir")} déclenche le premier. Dans un dialogue : ${touches.raccourci("interagir")}, Entrée ou un clic pour continuer, 1 à 9 pour choisir.</p>
    <h3>Récolter et fabriquer</h3>
    <p>Près d'un arbre, d'un rocher ou de l'étang, un bouton permet de récolter (certaines ressources demandent un outil : hache, pioche, canne à pêche). Une ressource épuisée repousse avec le temps. Sur votre terrain agricole, semez des graines (arrosez-les chaque jour) et installez des animaux (nourrissez-les pour qu'ils produisent). Le panneau Artisanat (${touches.raccourci("artisanat")}) liste les recettes et ce qu'il vous manque ; certaines se font près d'un établi ou d'un alambic.</p>
    <h3>Combat</h3>
    <p>Lapins, loups et sangliers vivent autour du village. Près d'une bête, « Attaquer » (ou ${touches.raccourci("interagir")}) porte un coup ; la force (arme) augmente les dégâts, la défense (armure) les réduit. Loups et sangliers attaquent d'eux-mêmes si l'on s'approche. Si votre vie tombe à zéro, vous vous réveillez au village en perdant un peu d'argent. Le butin va directement dans votre sac.</p>
    <h3>Magie</h3>
    <p>Les parchemins (échoppe du mage, près de la place) apprennent des sorts : utilisez-les depuis le sac. Vos sorts apparaissent en bas à droite ; touches 1 à 5. Une boule de feu vise la bête la plus proche à portée. Le mana (jauge bleue) revient avec le temps ou avec une potion de mana ; le bâton de mage renforce vos sorts.</p>
    <h3>Échanger et vendre</h3>
    <p>Près d'un autre joueur, « Échanger avec… » ouvre une fenêtre où chacun met des objets et des pièces ; l'échange se fait quand les deux ont validé (une modification annule les validations). Un étal de marchand posé chez vous permet de vendre vos objets au prix choisi, même en votre absence.</p>
    <h3>Discussion, groupes et guildes</h3>
    <p>Entrée pour parler (sur smartphone : bouton 💬). Canaux : local (joueurs proches, avec une bulle), monde, groupe, guilde, privé. Raccourcis : /m Nom message (privé), /g (groupe), /gu (guilde), /c (monde), /l (local). Le panneau Société (${touches.raccourci("societe")}) montre votre groupe, votre guilde et les joueurs en ligne, pour les inviter ou leur écrire. Fonder une guilde coûte des pièces ; ses chefs et officiers invitent, le chef nomme les officiers.</p>
    <h3>Biens et notaire</h3>
    <p>Le notaire (Maître Gaspard, près de la place) tient le registre : achat à la commune ou à un autre joueur, location, mise en vente de vos biens (à tous ou à un joueur précis), mise en location avec une durée et une caution. La caution est gardée par le notaire : elle revient au locataire à la fin du bail, ou au bailleur si le loyer n'est pas payé. Un bien vendu garde son locataire ; vos objets posés vous reviennent.</p>
    <h3>Vie, équipement et potions</h3>
    <p>Votre vie s'affiche en haut à gauche, avec les effets en cours (potion, poison…). Les objets équipés améliorent vos caractéristiques (panneau Personnage). La nourriture et les potions soignent ; certaines potions ne se reprennent qu'après un temps de recharge. Attention aux champignons crus !</p>
    <h3>Touches</h3>
    <table>${lignes}<tr><td>Fermer le panneau / Options</td><td>Échap</td></tr></table>
    <p class="note">Les touches se règlent dans Options.</p>`;
}

function remplirOptions(c) {
  const lignes = ACTIONS.map((a) => `
    <tr><td>${a.libelle}</td><td>
      <button class="touche" data-id="${a.id}" data-emplacement="0"></button>
      <button class="touche" data-id="${a.id}" data-emplacement="1"></button>
    </td></tr>`).join("");
  c.innerHTML = `
    <h3>Affichage</h3>
    <label>Zoom <input type="range" id="o-zoom" min="0.5" max="4" step="0.1"></label>
    <label><input type="checkbox" id="o-joystick"> Joystick tactile</label>
    <h3>Personnage</h3>
    <div class="boutons">
      <button class="secondaire" id="o-changer">Changer de personnage</button>
      <button class="secondaire" id="o-deconnexion">Se déconnecter</button>
    </div>
    <details ${tactile ? "" : "open"}><summary>Touches du clavier</summary>
    <div class="boutons">
      <button class="secondaire" id="o-azerty">Clavier AZERTY</button>
      <button class="secondaire" id="o-qwerty">Clavier QWERTY</button>
    </div>
    <p class="note">Cliquer sur une touche puis appuyer sur la nouvelle (Échap : annuler, Retour arrière : effacer).</p>
    <table>${lignes}</table></details>`;

  const zoom = c.querySelector("#o-zoom");
  zoom.value = scene.cameras.main.zoom;
  zoom.addEventListener("input", () => scene.definirZoom(Number(zoom.value)));
  const joy = c.querySelector("#o-joystick");
  joy.checked = !$("joystick").hidden;
  joy.addEventListener("change", () => afficherJoystick(joy.checked));
  c.querySelector("#o-changer").addEventListener("click", () => connexion?.send({ type: "changer_personnage" }));
  c.querySelector("#o-deconnexion").addEventListener("click", deconnecter);
  c.querySelector("#o-azerty").addEventListener("click", () => { touches.appliquerDisposition("azerty"); remplirOptions(c); majBoutonsMenu(); });
  c.querySelector("#o-qwerty").addEventListener("click", () => { touches.appliquerDisposition("qwerty"); remplirOptions(c); majBoutonsMenu(); });
  for (const b of c.querySelectorAll(".touche")) {
    b.textContent = nomTouche(touches.correspondances[b.dataset.id][b.dataset.emplacement]);
    b.addEventListener("click", () => {
      for (const x of c.querySelectorAll(".touche.attente")) x.classList.remove("attente");
      captureTouche = { id: b.dataset.id, emplacement: Number(b.dataset.emplacement), bouton: b };
      b.classList.add("attente");
      b.textContent = "…";
    });
  }
}

scene.surZoom = (z) => {
  const r = document.getElementById("o-zoom");
  if (r) r.value = z;
};

// --- Actions (clavier, boutons du menu, boutons de zoom) ---

function executer(action) {
  switch (action) {
    case "cible": {
      // Monstre suivant parmi les proches (du plus proche au plus loin).
      const proches = scene.monstresProches(10);
      if (!proches.length) { afficherMessage("Aucun monstre à proximité."); break; }
      const i = proches.indexOf(cible);
      choisirCible(proches[(i + 1) % proches.length]);
      break;
    }
    case "interagir":
      if (dialogueOuvert) {
        if (dialogueOuvert.choix.length === 0 && !dialogueOuvert.saisie) repondre(0);
      } else if (cible && !actionsPossibles.some((x) => x.cible === `entite:${cible}`)) {
        // Cible hors de portée : on s'en approche.
        const e = scene.dernierEtat?.entites.find((x) => x.id === cible);
        if (e) connexion?.send({ type: "deplacer", x: Math.floor(e.x), y: Math.floor(e.y) });
      } else if (actionsPossibles.length > 0) {
        agir(actionsPossibles[0]);
      }
      break;
    case "sort1":
    case "sort2":
    case "sort3":
    case "sort4":
    case "sort5":
      lancerSort(Number(action.slice(4)) - 1);
      break;
    case "discussion":
      $("discussion").classList.add("ouverte");
      $("bouton-discussion").classList.remove("non-lu");
      $("discussion-saisie").focus();
      break;
    case "societe":
      ouvrirPanneau(action);
      break;
    case "artisanat":
      artisanat.verifierPoste();
      ouvrirPanneau(action);
      break;
    case "personnage":
    case "inventaire":
    case "options":
    case "aide":
      ouvrirPanneau(action);
      break;
    case "createur":
      if (moi?.role === "admin" || moi?.role === "createur") createur.basculer();
      break;
    case "carte":
      scene.basculerMiniCarte();
      majBoutonsMenu();
      break;
    case "zoom_plus":
      scene.zoomer(1.2);
      break;
    case "zoom_moins":
      scene.zoomer(1 / 1.2);
      break;
  }
}

for (const b of document.querySelectorAll("#menu button, #zoom button")) {
  b.addEventListener("click", () => executer(b.dataset.action));
}

// --- Clavier ---

const enfoncees = new Set();
let directionClavier = { dx: 0, dy: 0 };
let directionJoystick = { dx: 0, dy: 0 };
let directionEnvoyee = { dx: 0, dy: 0 };

function envoyerDirection() {
  const d = directionJoystick.dx || directionJoystick.dy ? directionJoystick : directionClavier;
  if (d.dx === directionEnvoyee.dx && d.dy === directionEnvoyee.dy) return;
  directionEnvoyee = { ...d };
  connexion?.send({ type: "marcher", dx: d.dx, dy: d.dy });
}

function majDirectionClavier() {
  const actif = (id) => touches.correspondances[id].some((t) => t && enfoncees.has(t));
  directionClavier = {
    dx: (actif("droite") ? 1 : 0) - (actif("gauche") ? 1 : 0),
    dy: (actif("bas") ? 1 : 0) - (actif("haut") ? 1 : 0),
  };
  envoyerDirection();
}

function arreterMarche() {
  enfoncees.clear();
  directionClavier = { dx: 0, dy: 0 };
  directionJoystick = { dx: 0, dy: 0 };
  envoyerDirection();
}

const enSaisie = (ev) => ["INPUT", "TEXTAREA", "SELECT"].includes(ev.target?.tagName);

window.addEventListener("keydown", (ev) => {
  if ($("interface").hidden || enSaisie(ev)) return; // laisser écrire dans les champs
  const t = ev.key.toLowerCase();

  // Réglage d'une touche en cours.
  if (captureTouche) {
    ev.preventDefault();
    const { id, emplacement } = captureTouche;
    captureTouche = null;
    if (t === TOUCHE_ECHAP) {
      // annulé
    } else if (t === "backspace" || t === "delete") {
      touches.affecter(id, emplacement, "");
    } else {
      touches.affecter(id, emplacement, t);
    }
    remplirOptions($("panneau-contenu"));
    majBoutonsMenu();
    return;
  }

  // Pendant un dialogue : chiffres pour choisir, Entrée pour continuer.
  if (dialogueOuvert) {
    const n = Number(t);
    if (dialogueOuvert.choix.length > 0 && n >= 1 && n <= dialogueOuvert.choix.length) {
      ev.preventDefault();
      repondre(n - 1);
      return;
    }
    if (t === "enter" && dialogueOuvert.choix.length === 0 && !dialogueOuvert.saisie) {
      ev.preventDefault();
      repondre(0);
      return;
    }
  }

  if (t === TOUCHE_ECHAP && createur.actif && (createur.brouillon || createur.mode !== "choisir") && $("mode-pose").hidden) {
    ev.preventDefault();
    createur.annuler();
    return;
  }
  if (t === TOUCHE_ECHAP && !$("mode-pose").hidden) {
    ev.preventDefault();
    quitterModePose();
    return;
  }
  if (t === TOUCHE_ECHAP) {
    ev.preventDefault();
    if (panneauOuvert) fermerPanneau();
    else ouvrirPanneau("options");
    return;
  }
  const action = touches.action(t);
  if (!action) return;
  ev.preventDefault();
  if (["haut", "bas", "gauche", "droite"].includes(action)) {
    if (dialogueOuvert) return;
    enfoncees.add(t);
    majDirectionClavier();
  } else if (!ev.repeat) {
    executer(action);
  }
});

window.addEventListener("keyup", (ev) => {
  const t = ev.key.toLowerCase();
  if (enfoncees.delete(t)) majDirectionClavier();
});
// Fenêtre qui perd le focus : on s'arrête (sinon la touche resterait « enfoncée »).
window.addEventListener("blur", arreterMarche);

// --- Joystick tactile ---

const joystick = $("joystick");
const pouce = $("joystick-bouton");

function afficherJoystick(oui) {
  joystick.hidden = !oui;
  try {
    localStorage.setItem("moteurrp2d.joystick", oui ? "1" : "0");
  } catch {}
}

let prefJoystick = null;
try {
  prefJoystick = localStorage.getItem("moteurrp2d.joystick");
} catch {}
afficherJoystick(prefJoystick === null ? tactile : prefJoystick === "1");

let doigt = null;
function suivreJoystick(ev) {
  const r = joystick.getBoundingClientRect();
  const cx = r.left + r.width / 2, cy = r.top + r.height / 2;
  let dx = ev.clientX - cx, dy = ev.clientY - cy;
  const rayon = r.width / 2;
  const dist = Math.hypot(dx, dy);
  if (dist > rayon) {
    dx = (dx / dist) * rayon;
    dy = (dy / dist) * rayon;
  }
  pouce.style.transform = `translate(${dx}px, ${dy}px)`;
  // Zone morte au centre, puis 8 directions.
  let d = { dx: 0, dy: 0 };
  if (dist > rayon * 0.25) {
    const angle = Math.atan2(dy, dx);
    const secteur = Math.round(angle / (Math.PI / 4));
    const dirs = [[1, 0], [1, 1], [0, 1], [-1, 1], [-1, 0], [-1, -1], [0, -1], [1, -1]];
    const [x, y] = dirs[(secteur + 8) % 8];
    d = { dx: x, dy: y };
  }
  directionJoystick = d;
  envoyerDirection();
}
joystick.addEventListener("pointerdown", (ev) => {
  doigt = ev.pointerId;
  joystick.setPointerCapture(ev.pointerId);
  suivreJoystick(ev);
});
joystick.addEventListener("pointermove", (ev) => {
  if (ev.pointerId === doigt) suivreJoystick(ev);
});
const lacher = (ev) => {
  if (ev.pointerId !== doigt) return;
  doigt = null;
  pouce.style.transform = "";
  directionJoystick = { dx: 0, dy: 0 };
  envoyerDirection();
};
joystick.addEventListener("pointerup", lacher);
joystick.addEventListener("pointercancel", lacher);

majBoutonsMenu();
